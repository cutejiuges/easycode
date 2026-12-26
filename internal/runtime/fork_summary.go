package runtime

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
)

// forkSummaryAttempt 持有一次已开始的源端操作，直到唯一的终态和对应后台工作都已结清。
type forkSummaryAttempt struct {
	id         domain.CompactionID
	request    *modelAttempt
	generation provider.ForkSummaryResult
	code       protocol.CompactionFailureCode
}

func forkSummaryFailure(code protocol.CompactionFailureCode) ForkSummaryResult {
	return ForkSummaryResult{Code: code, Err: fault.New(fault.CodeTurnFailed, string(code))}
}

func (op *operation) runForkSummary(ctx, cleanup context.Context, id domain.CompactionID, tip session.TransferTip, admission compactionAdmission, work *forkSummaryWork) ForkSummaryResult {
	r := op.session
	if !r.active.CompareAndSwap(false, true) {
		return ForkSummaryResult{Err: fault.New(fault.CodeSessionBusy, "source session is active")}
	}
	defer r.active.Store(false)
	if err := tip.Verify(ctx); err != nil {
		if session.IsBranchSourceUnsafe(err) {
			r.blockExecution()
			return ForkSummaryResult{Err: fault.Wrap(fault.CodeSessionCorruption, "source session committed history is invalid", err)}
		}
		if ctx.Err() != nil {
			return forkSummaryFailure(protocol.CompactionFailureCancelled)
		}
		return ForkSummaryResult{Err: fault.Wrap(fault.CodeInvalidInput, "branch summary source changed", err)}
	}
	return op.generateForkSummary(ctx, cleanup, id, admission, work)
}

func (op *operation) generateForkSummary(ctx, cleanup context.Context, id domain.CompactionID, admission compactionAdmission, work *forkSummaryWork) ForkSummaryResult {
	r := op.session
	if ctx.Err() != nil || work.closing(cleanup) {
		return forkSummaryFailure(protocol.CompactionFailureCancelled)
	}
	check, rejection, err := r.planPreCompact(id, domain.ManualCompactionScope(), admission.preview)
	if err != nil || r.executionUnavailable() || r.hooks.cleanupUncertain.Load() {
		r.blockExecution()
		return forkSummaryFailure(protocol.CompactionFailureSession)
	}
	check.priorTrustOnly = true
	started, err := session.NewForkSummaryStartedDraft(id, admission.preview.Source(), check.plan)
	if err == nil {
		_, err = r.commitHookFacts(ctx, []session.RecordDraft{started})
	}
	if err != nil {
		if ctx.Err() != nil && !r.executionUnavailable() {
			return forkSummaryFailure(protocol.CompactionFailureCancelled)
		}
		r.blockExecution()
		return forkSummaryFailure(protocol.CompactionFailureSession)
	}
	op.publish(runtimePublication{threadUsage: r.threadUsage})
	attempt := forkSummaryAttempt{id: id, code: rejection}
	if rejection == "" {
		attempt.code = attempt.generate(ctx, cleanup, op, admission, check, work)
	}
	result := attempt.finish(ctx, cleanup, op, work)
	// 排空前保持前台槽位，早到的独立结束通知只能在此处结算。
	if err := r.quiesceHookWork(); err != nil || r.hooks.cleanupUncertain.Load() || attempt.code == protocol.CompactionFailureSession {
		r.blockExecution()
	}
	if r.executionUnavailable() {
		failure := forkSummaryFailure(protocol.CompactionFailureSession)
		failure.Observed = result.Observed
		return failure
	}
	return result
}

func (a *forkSummaryAttempt) generate(ctx, cleanup context.Context, op *operation, admission compactionAdmission, check preCompactCheck, work *forkSummaryWork) protocol.CompactionFailureCode {
	r, scope := op.session, domain.ManualCompactionScope()
	if len(check.declarations) != 0 || check.snapshot.HasAsync(domain.HookPreCompact) || r.observationEnabled(domain.HookPreModelRequest) {
		work.progress <- ForkSummaryChecking
	}
	if len(check.declarations) != 0 {
		outcome := r.runPreCompact(ctx, a.id, scope, admission, check, nil)
		if outcome.code != "" {
			return outcome.code
		}
		admission.preview = outcome.preview
	}
	if ctx.Err() != nil || work.closing(cleanup) {
		return protocol.CompactionFailureCancelled
	}
	if err := r.dispatchCompact(ctx, a.id, scope, "", nil); err != nil {
		if ctx.Err() != nil && !r.executionUnavailable() {
			return protocol.CompactionFailureCancelled
		}
		return protocol.CompactionFailureSession
	}
	if work.closing(cleanup) {
		return protocol.CompactionFailureCancelled
	}
	observation := domain.HookObservation{Kind: "compaction", CompactionID: a.id, Trigger: scope.Trigger}
	a.request = op.beginModelAttempt(ctx, observation, admission.preview.Estimate())
	generator := r.providerOperations.forkSummary
	source, err := generator.ForkSummarySource()
	if err != nil || source != admission.preview.Source() || r.executionUnavailable() || r.hooks.cleanupUncertain.Load() {
		return protocol.CompactionFailureSession
	}
	if work.closing(cleanup) || a.request.admit(ctx) != nil {
		return protocol.CompactionFailureCancelled
	}
	work.progress <- ForkSummaryGenerating
	network, cancel := r.compactionDeadline(ctx, summaryNetworkTimeout)
	defer cancel()
	a.generation, err = generator.RunForkSummary(network, a.id, admission.preview)
	a.request.endNetwork()
	if r.hooks.cleanupUncertain.Load() || a.generation.Observed && a.generation.Source != source {
		return protocol.CompactionFailureSession
	}
	if err != nil {
		var failure *provider.CompactionError
		if errors.As(err, &failure) && (failure.Code() == provider.CompactionBusy || failure.Code() == provider.CompactionSourceChanged) {
			return protocol.CompactionFailureSession
		}
		// Provider 在接收帧时冻结结论，排空期间的网络超时不能改写协议错误。
		return compactionErrorCode(err)
	}
	if ctx.Err() != nil || work.closing(cleanup) {
		return protocol.CompactionFailureCancelled
	}
	return ""
}

// finish 的观察依据是已经确认的终态。用户取消不影响宿主为本次收尾保留的独立期限。
func (a *forkSummaryAttempt) finish(ctx, cleanup context.Context, op *operation, work *forkSummaryWork) ForkSummaryResult {
	r := op.session
	if r.executionUnavailable() || a.commit(ctx, r) != nil {
		r.blockExecution()
		return forkSummaryFailure(protocol.CompactionFailureSession)
	}
	next := *r.threadUsage
	if a.generation.Observed {
		next.ForkSummaries.Add(a.generation.Usage)
	} else {
		next.UnavailableForkSummaries++
	}
	r.threadUsage = &next
	op.publish(runtimePublication{threadUsage: r.threadUsage, forkFinished: true})
	if !work.closing(cleanup) && !r.hooks.cleanupUncertain.Load() {
		switch a.code {
		case "":
			a.request.complete(cleanup, a.generation.Usage)
		case protocol.CompactionFailureCancelled:
			a.request.observeFailure(cleanup, "cancelled")
		case protocol.CompactionFailureRequest, protocol.CompactionFailureTimeout:
			a.request.observeFailure(cleanup, "provider_error")
		default:
			a.request.observeFailure(cleanup, "local_error")
		}
	}
	if a.code != "" {
		result := forkSummaryFailure(a.code)
		result.Observed = a.generation.Observed
		return result
	}
	return ForkSummaryResult{Summary: a.generation.Summary, Observed: true}
}

func (a *forkSummaryAttempt) commit(ctx context.Context, r *Runtime) error {
	p := session.ForkSummaryFinishedPayload{
		ID: a.id, Scope: domain.ManualCompactionScope(), Code: a.code, Outcome: session.ForkSummaryFailed, UsageState: "unavailable",
	}
	if a.generation.Observed {
		usage, err := session.NewSampleUsagePayload(a.generation.Usage)
		if err != nil {
			return err
		}
		evidence := a.generation.Provenance
		p.UsageState, p.Usage = "observed", &usage
		p.Provenance = &session.NativeCommitPayload{Provider: evidence.Family(), Wire: evidence.Wire(), Payload: evidence.Payload()}
	}
	appendTerminal := func(ctx context.Context) error {
		draft, err := session.NewForkSummaryFinishedDraft(p)
		if err != nil {
			return err
		}
		_, err = r.commitHookFacts(ctx, []session.RecordDraft{draft})
		return err
	}
	if a.code == "" {
		p.Outcome, p.SummarySHA256 = session.ForkSummaryGenerated, provider.SummarySHA256(a.generation.Summary)
		err := appendTerminal(ctx)
		if err == nil || r.executionUnavailable() || !errors.Is(err, ctx.Err()) {
			return err
		}
		// 只有 writer 明确未接收成功终态时，取消才可赢得这次提交。
		a.code, p.Code, p.SummarySHA256 = protocol.CompactionFailureCancelled, protocol.CompactionFailureCancelled, ""
	}
	if a.code == protocol.CompactionFailureCancelled {
		p.Outcome = session.ForkSummaryCancelled
	}
	return appendTerminal(context.WithoutCancel(ctx))
}
