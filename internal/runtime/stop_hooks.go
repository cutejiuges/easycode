package runtime

import (
	"context"
	"errors"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/session"
)

// stopTurnBudget 只属于一个 turn worker，工具及续轮都不能重置它。
type stopTurnBudget struct {
	continuations uint8
	feedbackBytes int
	remaining     time.Duration
}

type stopCheck struct {
	state        session.ReplayedStop
	declarations []domain.HookDeclaration
	hookExecutionConfig
}

func (r *Runtime) completionCheck(sample domain.AssistantSampleReference, budget stopTurnBudget) (*stopCheck, error) {
	execution := r.captureHookExecution()
	if execution.runner == nil {
		return nil, nil
	}
	ds, matchErr := execution.snapshot.StopChecks()
	if matchErr == nil && len(ds) == 0 {
		return nil, nil
	}
	var plan domain.StopPlan
	var err error
	if matchErr != nil {
		code := domain.HookConfigInvalid
		if errors.Is(matchErr, domain.HookMatchLimit) {
			code = domain.HookMatchLimit
		}
		plan, err = domain.NewUnavailableStopPlan(sample, budget.continuations, code)
	} else {
		refs := make([]domain.HookReference, len(ds))
		for i, d := range ds {
			refs[i] = d.Reference
		}
		plan, err = domain.NewStopChecksPlan(sample, budget.continuations, refs)
	}
	if err != nil {
		return nil, err
	}
	return &stopCheck{state: session.ReplayedStop{Plan: plan}, declarations: ds, hookExecutionConfig: execution}, nil
}

func (batch *sampleBatch) commitStopSample(ctx context.Context, turn domain.TurnID, check *stopCheck) error {
	r := batch.op.session
	planned, err := session.NewTurnStopHookPlannedDraft(check.state.Plan)
	if err != nil {
		return err
	}
	batch.drafts = append(batch.drafts, planned)
	records, err := batch.commitSampleBatch(context.WithoutCancel(ctx), "persist completion sample failed")
	if err != nil {
		return err
	}
	if r.toolHistory != nil {
		if err := r.toolHistory.NativeCommitted(records[0].Sequence, nil); err != nil {
			r.blockExecution()
			return err
		}
	}
	batch.emitSampleCommit(turn, records[0].Sequence)
	check.state.PlanSequence, check.state.DetailSequence = records[2].Sequence, records[2].Sequence
	return batch.op.publishStop(turn, check.state, protocol.StopHookPlanned)
}

// stopOutcome 只表达已写入并通过必要投影的业务结论。设施错误单独返回。
type stopOutcome struct {
	disposition domain.StopDisposition
	terminal    protocol.Event
	usage       domain.SampleUsage
	failure     error
}

// decideStop 与恢复共用，保存实际结果和决定，不发送回合终态。
func (op *operation) decideStop(ctx context.Context, check *stopCheck, disposition domain.StopDisposition, code domain.HookCode, origin domain.HookOrigin, source domain.StopDecisionSource, prefix []session.RecordDraft, feedback domain.StopFeedback, usages []domain.SampleUsage) (stopOutcome, error) {
	r := op.session
	p := check.state.Plan
	d, err := domain.NewStopDecision(p, disposition, code, origin, source, check.state.Finished, feedback)
	if err != nil {
		return stopOutcome{}, err
	}
	draft, err := session.NewTurnStopHookDecidedDraft(d)
	if err != nil {
		return stopOutcome{}, err
	}
	drafts := append(prefix, draft)
	var terminal protocol.Event
	var turnUsage domain.SampleUsage
	var failure error
	if disposition == domain.StopPassed {
		turnUsage, err = domain.AggregateSampleUsage(usages)
		if err != nil {
			return stopOutcome{}, err
		}
		terminal, err = protocol.NewTurnCompleted(turnUsage)
		if err != nil {
			return stopOutcome{}, err
		}
		complete, err := session.NewTurnCompletedDraft(p.Sample().TurnID)
		if err != nil {
			return stopOutcome{}, err
		}
		drafts = append(drafts, complete)
	} else if disposition != domain.StopContinued {
		cancelled := disposition == domain.StopCancelled
		failed, err := session.NewTurnFailedDraft(p.Sample().TurnID, session.TurnFailedPayload{Code: string(code), Message: "Completion check stopped: " + string(code), Cancelled: cancelled})
		if err != nil {
			return stopOutcome{}, err
		}
		drafts = append(drafts, failed)
		terminal, err = protocol.NewTurnFailed(string(code), "Completion check stopped: "+string(code), cancelled)
		if err != nil {
			return stopOutcome{}, err
		}
		failure = fault.New(fault.Code(code), "Completion check stopped: "+string(code))
	}
	writeCtx := context.WithoutCancel(ctx)
	if disposition == domain.StopContinued || disposition == domain.StopPassed {
		writeCtx = ctx
	}
	records, err := r.commitHookFacts(writeCtx, drafts)
	if err != nil && writeCtx.Err() != nil && errors.Is(err, writeCtx.Err()) && !r.executionBlocked.Load() {
		return op.decideStop(context.WithoutCancel(ctx), check, domain.StopCancelled, domain.HookCancelled, origin, source, prefix, domain.StopFeedback{}, usages)
	}
	if err != nil {
		return stopOutcome{}, err
	}
	check.state.Started, check.state.StartedSequence = nil, 0
	check.state.Decision = &d
	check.state.DecisionSequence = records[len(prefix)].Sequence
	check.state.DetailSequence = records[len(records)-1].Sequence
	if err := op.publishStop(p.Sample().TurnID, check.state, protocol.StopHookDecided); err != nil {
		return stopOutcome{}, err
	}
	return stopOutcome{disposition: disposition, terminal: terminal, usage: turnUsage, failure: failure}, nil
}

func (op *operation) finishOnlineStop(ctx context.Context, check *stopCheck, disposition domain.StopDisposition, code domain.HookCode, origin domain.HookOrigin, source domain.StopDecisionSource, prefix []session.RecordDraft, feedback domain.StopFeedback, usages []domain.SampleUsage) (stopOutcome, error) {
	outcome, err := op.decideStop(ctx, check, disposition, code, origin, source, prefix, feedback, usages)
	if err != nil || outcome.disposition == domain.StopContinued {
		return outcome, err
	}
	if outcome.disposition == domain.StopPassed {
		op.publishTurnUsage(outcome.usage)
	}
	op.emit(op.session.decorate(outcome.terminal, check.state.Plan.Sample().TurnID))
	return outcome, nil
}

func (op *operation) runStopCheck(ctx context.Context, check *stopCheck, budget *stopTurnBudget, usages []domain.SampleUsage) (stopOutcome, error) {
	r := op.session
	p := check.state.Plan
	finishPlan := func(disposition domain.StopDisposition, code domain.HookCode) (stopOutcome, error) {
		return op.finishOnlineStop(ctx, check, disposition, code, domain.HookOriginExecution, domain.NewStopPlanSource(), nil, domain.StopFeedback{}, usages)
	}
	if ctx.Err() != nil {
		return finishPlan(domain.StopCancelled, domain.HookCancelled)
	}
	if p.Kind() == domain.StopPlanUnavailable {
		return finishPlan(domain.StopError, p.UnavailableCode())
	}
	if !r.interactiveApprovals {
		return finishPlan(domain.StopBlocked, domain.HookTrustRequired)
	}
	if code := check.preflight(ctx); code != domain.HookOK {
		if ctx.Err() != nil {
			return finishPlan(domain.StopCancelled, domain.HookCancelled)
		}
		return finishPlan(domain.StopError, code)
	}
	text, err := r.conversation.ProjectAssistantSample(p.Sample())
	if err != nil {
		return finishPlan(domain.StopError, domain.HookInputLimit)
	}
	stopInput, err := domain.NewStopInput(r.sessionID, r.threadID, p.Sample(), check.workspace, budget.continuations > 0, text.Text())
	if err != nil {
		return finishPlan(domain.StopError, domain.HookInputLimit)
	}
	input, err := domain.NewStopHookInput(stopInput)
	if err != nil {
		return finishPlan(domain.StopError, domain.HookInputLimit)
	}
	if budget.remaining <= 0 {
		return finishPlan(domain.StopError, domain.HookExecutionBudgetExhausted)
	}
	// 全部声明先授权，避免前面的脚本在后面的拒绝之前产生副作用。
	for ordinal, declaration := range check.declarations {
		code, err := r.trustHook(ctx, op.emit, p.Sample().TurnID, p.Target(), p.Digest(), declaration)
		if err != nil && r.executionUnavailable() {
			return stopOutcome{}, err
		}
		if ctx.Err() != nil || code == domain.HookCancelled {
			return finishPlan(domain.StopCancelled, domain.HookCancelled)
		}
		if err != nil || code != domain.HookOK {
			source, _ := domain.NewStopHookSource(ordinal)
			return op.finishOnlineStop(ctx, check, domain.StopBlocked, domain.HookTrustDenied, domain.HookOriginExecution, source, nil, domain.StopFeedback{}, usages)
		}
	}
	for ordinal, declaration := range check.declarations {
		if ctx.Err() != nil {
			return finishPlan(domain.StopCancelled, domain.HookCancelled)
		}
		if budget.remaining <= 0 {
			return finishPlan(domain.StopError, domain.HookExecutionBudgetExhausted)
		}
		id, _ := domain.NewStopHookRunIdentity(p, ordinal)
		started, err := session.NewHookExecutionStartedDraft(p.Sample().TurnID, id)
		if err != nil {
			return stopOutcome{}, err
		}
		records, err := r.commitHookFacts(ctx, []session.RecordDraft{started})
		if err != nil {
			if !r.executionBlocked.Load() && ctx.Err() != nil {
				return finishPlan(domain.StopCancelled, domain.HookCancelled)
			}
			return stopOutcome{}, err
		}
		check.state.Started, check.state.StartedSequence = &id, records[0].Sequence
		check.state.DetailSequence = records[0].Sequence
		if err := op.publishStop(p.Sample().TurnID, check.state, protocol.StopHookStarted); err != nil {
			return stopOutcome{}, err
		}
		r.emitHookActivity(op.emit, p.Sample().TurnID, protocol.HookActivityPayload{Target: p.Target(), PlanDigest: p.Digest(), Reference: declaration.Reference, State: "checking", Code: domain.HookOK})
		reportCheck, err := r.beginSynchronousCheck(id, declaration)
		if err != nil {
			return stopOutcome{}, err
		}
		execution, left := check.runTimedHook(ctx, budget.remaining, id, declaration, input)
		budget.remaining = left
		result := execution.Result
		finished, err := domain.NewEmptyHookFinished(result, declaration.Reference)
		if err != nil {
			return stopOutcome{}, err
		}
		draft, err := session.NewHookExecutionFinishedDraft(p.Sample().TurnID, finished)
		if err != nil {
			return stopOutcome{}, err
		}
		check.state.Finished = append(check.state.Finished, finished)
		check.state.Started, check.state.StartedSequence = nil, 0
		publishResult := func() {
			reportCheck(result)
			r.emitHookActivity(op.emit, p.Sample().TurnID, protocol.HookActivityPayload{Target: p.Target(), PlanDigest: p.Digest(), Reference: declaration.Reference, State: protocol.HookActivityState(result.Status), Code: result.Code, StdoutBytes: result.StdoutBytes, StderrBytes: result.StderrBytes})
		}
		if result.Status == domain.HookContinue && ordinal+1 < len(check.declarations) && ctx.Err() == nil {
			records, err := r.commitHookFacts(context.WithoutCancel(ctx), []session.RecordDraft{draft})
			if err != nil {
				return stopOutcome{}, err
			}
			check.state.DetailSequence = records[0].Sequence
			publishResult()
			if err := op.publishStop(p.Sample().TurnID, check.state, protocol.StopHookFinished); err != nil {
				return stopOutcome{}, err
			}
			continue
		}
		disposition, code, source := domain.StopPassed, domain.HookOK, domain.NewStopPlanSource()
		var feedback domain.StopFeedback
		if result.Status != domain.HookContinue {
			source, _ = domain.NewStopHookSource(ordinal)
		}
		switch result.Status {
		case domain.HookContinue:
		case domain.HookBlock:
			disposition, code = domain.StopBlocked, domain.HookDenied
			if !execution.Feedback.Empty() {
				switch {
				case budget.continuations >= domain.MaxStopContinuations:
					code = domain.HookStopLimitExceeded
				case p.Sample().SampleIndex+1 >= maxSamplesPerTurn:
					code = domain.HookSampleLimitExceeded
				default:
					feedback, err = domain.NewStopFeedback(result, declaration.Reference, execution.Feedback)
					if err != nil {
						disposition, code = domain.StopError, domain.HookFeedbackBudgetExceeded
					} else if budget.feedbackBytes+feedback.Bytes > domain.MaxTurnStopFeedbackBytes {
						disposition, code = domain.StopError, domain.HookFeedbackBudgetExceeded
					} else if r.preencodeStopFeedback(feedback) != nil {
						disposition, code = domain.StopError, domain.HookFeedbackEncodingFailed
					} else {
						disposition = domain.StopContinued
					}
				}
			}
		case domain.HookUncertain:
			disposition, code = domain.StopUncertain, domain.HookOutcomeUncertain
		case domain.HookCancel:
			disposition, code = domain.StopCancelled, domain.HookCancelled
		default:
			disposition, code = domain.StopError, result.Code
		}
		// 取消不改写已观察到的命令结果，但在接纳 continued 之前关闭交付意图。
		if ctx.Err() != nil && (result.Status == domain.HookContinue || result.Status == domain.HookBlock || result.Status == domain.HookCancel) {
			disposition, code = domain.StopCancelled, domain.HookCancelled
			if result.Status == domain.HookContinue {
				source = domain.NewStopPlanSource()
			}
		}
		if disposition != domain.StopContinued {
			feedback = domain.StopFeedback{}
		}
		outcome, err := op.finishOnlineStop(ctx, check, disposition, code, domain.HookOriginExecution, source, []session.RecordDraft{draft}, feedback, usages)
		if err == nil || check.state.Decision != nil {
			publishResult()
		}
		if outcome.disposition == domain.StopContinued {
			budget.continuations++
			budget.feedbackBytes += feedback.Bytes
		}
		return outcome, err
	}
	return stopOutcome{}, domain.HookConfigInvalid
}

func (r *Runtime) preencodeStopFeedback(feedback domain.StopFeedback) error {
	encoder := r.providerOperations.stopEncoding
	envelope, err := encoder.EncodeStopFeedback(feedback)
	if err != nil {
		return err
	}
	draft, err := session.NewProviderNativeCommitDraft(feedbackSampleTurn(feedback), session.NativeCommitPayload{Provider: envelope.Family(), Wire: envelope.Wire(), Payload: envelope.Payload()})
	if err != nil {
		return err
	}
	return session.ValidateDraftBatchSize([]session.RecordDraft{draft})
}

func feedbackSampleTurn(feedback domain.StopFeedback) domain.TurnID {
	sample, _ := feedback.Identity.Target.AssistantSample()
	return sample.TurnID
}
