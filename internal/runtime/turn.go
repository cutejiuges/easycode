package runtime

import (
	"context"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/subagent"
	"easycode/internal/tool"
)

// turnRun 的生存期从接纳到所有续轮退出。只有本次 worker 能推进它。
type turnRun struct {
	agentBudget    *subagent.Turn
	op             *operation
	id             domain.TurnID
	control        turnInputControl
	skills         []domain.SkillAttachment
	resultBudget   *tool.ResultBudget
	identities     tool.TurnCallIDs
	usages         []domain.SampleUsage
	index          uint32
	promptBudget   time.Duration
	stopBudget     stopTurnBudget
	asyncContinued bool
	corrected      bool
	correcting     bool
}

func (op *operation) runTurn(ctx context.Context, inputs []domain.UserInput, control turnInputControl) (resultErr error) {
	r := op.session
	if err := r.validateTurnRequest(ctx, op.emit); err != nil {
		return err
	}
	if !r.active.CompareAndSwap(false, true) {
		return fault.New(fault.CodeTurnFailed, "conversation already has an active turn")
	}
	defer r.active.Store(false)
	r.markSkillsStarted()
	defer func() { r.releaseFailedContinuation(ctx, resultErr) }()
	defer r.clearTurnObservations()
	id, err := r.beginTurn(ctx, op.emit)
	if err != nil {
		return err
	}
	tr := turnRun{agentBudget: &subagent.Turn{},
		op: op, id: id, control: control,
		resultBudget: tool.NewResultBudget(),
		usages:       make([]domain.SampleUsage, 0, maxSamplesPerTurn),
		promptBudget: 30 * time.Second,
		stopBudget:   stopTurnBudget{remaining: 30 * time.Second},
	}
	if err := tr.acceptInputs(ctx, inputs); err != nil {
		return tr.fail(ctx, err, nil)
	}
	return tr.runSamples(ctx)
}

func (tr *turnRun) fail(ctx context.Context, cause error, presentation *samplePresentationState) error {
	if a := tr.op.session.agent; a != nil {
		a.cause = context.Cause(ctx)
	}
	return tr.op.session.failTurn(context.WithoutCancel(ctx), tr.op.emit, tr.id, cause, presentation)
}

// acceptInputs 只在首轮和已配对的工具组之后进入。Stop 纠正仍与冻结反馈共同提交。
func (tr *turnRun) acceptInputs(ctx context.Context, inputs []domain.UserInput) error {
	r, emit := tr.op.session, tr.op.emit
	if r.agent != nil {
		if tr.index != 0 {
			return ctx.Err()
		}
		res := tr.commitInputs(ctx, inputs)
		if res.err != nil {
			return res.err
		}
		r.agent.observe(ctx, domain.HookSubagentStart, "")
		return ctx.Err()
	}
	if _, err := tr.op.narrowCatalog(ctx, true); err != nil {
		return err
	}
	inputs, rejected, err := r.checkPromptSubmissions(ctx, emit, tr.id, tr.index, inputs, tr.control, &tr.promptBudget)
	if err != nil {
		return err
	}
	if tr.index == 0 && rejected != "" && len(inputs) == 0 {
		return promptSubmitFailure(rejected)
	}
	// 当前摘要会替换整个活动窗口。纠错必须携带刚提交的原生配对，继续使用正常的请求预算检查。
	var prepareErr error
	if !tr.correcting {
		prepareErr = tr.op.prepareAutomaticSample(ctx, tr.id, tr.index, inputs, emit)
	}
	if prepareErr != nil {
		if tr.control != nil && len(inputs) > 0 {
			reason := protocol.InputReasonFailed
			if ctx.Err() != nil {
				reason = protocol.InputReasonCancelled
			}
			tr.control.resolve(tr.id, inputs, protocol.InputReturned, reason)
		}
		return prepareErr
	}
	var result inputCommitResult
	if tr.index == 0 {
		source := r.sessionStartSource
		result = tr.commitInitialInputs(ctx, inputs)
		if result.err != nil {
			return result.err
		}
		if result.committed && source != "" {
			if err := r.dispatchSessionStart(ctx, domain.SessionStartTarget{Source: source, TurnID: tr.id}); err != nil {
				return err
			}
		}
	} else if len(inputs) == 0 {
		return tr.op.commitAsyncAfterTools(ctx, tr.id, tr.index)
	} else {
		result = tr.commitInputs(ctx, inputs)
		if result.err != nil && !result.preflightRejected {
			return result.err
		}
	}
	if result.committed {
		return r.dispatchPromptChecks(ctx, tr.id, tr.index, inputs)
	}
	return nil
}

func (tr *turnRun) canContinue() bool {
	if tr.op.session.agent != nil {
		return tr.index+1 < domain.MaxAgentSamples && tr.identities.Count() < domain.MaxAgentCalls
	}
	return tr.index+1 < maxSamplesPerTurn && tr.identities.Count() < maxToolCallsPerTurn
}

type sampleAction uint8

const (
	sampleComplete sampleAction = iota
	sampleTools
	sampleRejected
	sampleStop
	sampleAsync
)

type sampleResult struct {
	action sampleAction
	group  *toolGroup
	check  *stopCheck
}

func (tr *turnRun) runSamples(ctx context.Context) error {
	r, emit := tr.op.session, tr.op.emit
	ordinary := true
	for tr.index < maxSamplesPerTurn {
		if err := r.collectCommand(ctx, false); err != nil {
			return tr.fail(ctx, err, nil)
		}
		batch := sampleBatch{op: tr.op, correcting: tr.correcting, ordinary: ordinary}
		tr.correcting = false
		step, err := tr.sampleOnce(ctx, &batch)
		if err != nil {
			return tr.fail(ctx, err, batch.presentation)
		}
		ordinary = step.action == sampleTools
		wasActive := tr.stopBudget.continuations > 0
		switch step.action {
		case sampleComplete:
			if r.agent != nil {
				return nil
			}
			return r.dispatchStop(ctx, tr.id, tr.index, wasActive)
		case sampleAsync:
			tr.asyncContinued = true
			if ctx.Err() != nil {
				return tr.fail(ctx, ctx.Err(), nil)
			}
		case sampleStop:
			outcome, err := tr.op.runStopCheck(ctx, step.check, &tr.stopBudget, tr.usages)
			if err != nil {
				// 计划已提交，设施失败时只能保留现场，不能越过它写普通终态。
				r.blockExecution()
				r.emitFailure(emit, tr.id, err, nil)
				return err
			}
			if outcome.disposition != domain.StopContinued {
				if !r.executionBlocked.Load() {
					if err := r.dispatchStop(ctx, tr.id, tr.index, wasActive); err != nil {
						return err
					}
				}
				return outcome.failure
			}
			if _, err := tr.op.narrowCatalog(ctx, true); err != nil {
				return tr.fail(ctx, err, nil)
			}
			if err := tr.deliverStopContinuation(ctx, step.check); err != nil {
				return tr.fail(ctx, err, nil)
			}
			if err := r.dispatchStop(ctx, tr.id, tr.index, wasActive); err != nil {
				return tr.fail(ctx, err, nil)
			}
		case sampleRejected, sampleTools:
			if step.action == sampleRejected {
				if tr.corrected {
					return tr.fail(ctx, fault.New(fault.CodeTurnFailed, "file_correction_exhausted"), nil)
				}
				tr.corrected, tr.correcting = true, true
			} else if err := tr.executeCalls(ctx, step.group); err != nil {
				return err
			}
			if !tr.canContinue() {
				if r.agent != nil {
					return tr.fail(ctx, errAgentBudget, nil)
				}
				return tr.fail(ctx, fault.New(fault.CodeTurnFailed, "tool_loop_limit_exceeded"), nil)
			}
			tr.index++
			if err := tr.afterTools(ctx); err != nil {
				return tr.fail(ctx, err, nil)
			}
			continue
		}
		tr.index++
	}
	return tr.fail(ctx, fault.New(fault.CodeTurnFailed, "tool_loop_limit_exceeded"), nil)
}

func (tr *turnRun) afterTools(ctx context.Context) error {
	if tr.op.session.executionUnavailable() {
		return fault.New(fault.CodeSessionWrite, "session cannot continue")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var inputs []domain.UserInput
	if tr.control != nil {
		claimed, err := tr.control.claim(ctx, tr.id, tr.index)
		if err != nil {
			return err
		}
		inputs = claimed
	}
	return tr.acceptInputs(ctx, inputs)
}

// sampleOnce 独占流移交的一个候选。请求观察只覆盖本次采样，后续执行错误不再改变它。
func (tr *turnRun) sampleOnce(ctx context.Context, batch *sampleBatch) (next sampleResult, resultErr error) {
	batch.startSamplePresentation(tr.index)
	terminal, request, err := batch.runProviderSample(ctx, tr.id, tr.index)
	defer func() {
		if resultErr == nil {
			return
		}
		if ctx.Err() != nil {
			request.fail(ctx, "cancelled")
		} else {
			request.fail(ctx, "local_error")
		}
	}()
	if err != nil {
		return next, err
	}
	if terminal.Kind() != provider.StreamEventCompleted {
		return next, streamFailure(terminal)
	}
	sample := terminal.PreparedSample()
	defer discardPreparedSample(sample)
	ready, usage, err := inspectPreparedSample(sample)
	if err != nil {
		return next, err
	}
	if err := batch.prepareSamplePresentation(sample); err != nil {
		return next, err
	}
	batch.sample, batch.usage = sample, usage
	rejected, output, err := sample.Rejection(tr.op.session.tools.Policy)
	if err != nil {
		return next, fault.New(fault.CodeTurnFailed, "tool call is denied")
	}
	if tr.op.session.agent != nil {
		if len(rejected) != 0 {
			return next, fault.New(fault.CodeTurnFailed, "subagent tool batch rejected")
		}
		if tr.identities.Count()+len(ready) > domain.MaxAgentCalls {
			return next, errAgentBudget
		}
		for _, c := range ready {
			if !c.Capability().AgentRead() {
				return next, fault.New(fault.CodeTurnFailed, "unsupported subagent tool")
			}
		}
	}
	if tr.identities.Count()+len(ready)+len(rejected) > maxToolCallsPerTurn {
		return next, fault.New(fault.CodeTurnFailed, "tool_loop_limit_exceeded")
	}
	if len(rejected) > 0 {
		next.action = sampleRejected
		err = tr.commitRejectedSample(ctx, batch, rejected, output)
	} else if len(ready) > 0 {
		next.action = sampleTools
		next.group, err = tr.commitCallSample(ctx, batch, ready)
	} else {
		if err := batch.prepare(tr.id, 1); err != nil {
			return next, err
		}
		next, err = tr.commitAnswer(ctx, batch)
	}
	if err != nil {
		return next, err
	}
	tr.usages = append(tr.usages, usage)
	request.complete(ctx, usage)
	return next, nil
}

func (tr *turnRun) commitAnswer(ctx context.Context, batch *sampleBatch) (sampleResult, error) {
	if tr.op.session.agent != nil {
		return sampleResult{action: sampleComplete}, batch.commitFinalSample(ctx, tr.id, append(tr.usages, batch.usage))
	}
	if !tr.asyncContinued && tr.canContinue() {
		continued, err := tr.op.commitAsyncContinuation(ctx, tr.id, tr.index+1, batch)
		if err != nil || continued {
			return sampleResult{action: sampleAsync}, err
		}
	}
	check, err := tr.op.session.completionCheck(domain.AssistantSampleReference{TurnID: tr.id, SampleIndex: tr.index}, tr.stopBudget)
	if err != nil {
		return sampleResult{}, err
	}
	if check != nil {
		return sampleResult{action: sampleStop, check: check}, batch.commitStopSample(ctx, tr.id, check)
	}
	return sampleResult{action: sampleComplete}, batch.commitFinalSample(ctx, tr.id, append(tr.usages, batch.usage))
}

func (tr *turnRun) executeCalls(ctx context.Context, group *toolGroup) error {
	r := tr.op.session
	decision := group.run(ctx, tr.id)
	switch decision.action {
	case continuePairedTurn:
		return nil
	case failPairedTurn:
		return tr.fail(ctx, decision.cause, nil)
	case sealUncertainTurn:
		if !r.journal.Poisoned() {
			if err := r.appendFailedToolTurn(context.WithoutCancel(ctx), tr.id, true); err != nil {
				decision.cause = err
			}
		}
	}
	// 保留前缀和专用封存都只能通知一次，不能再进入普通失败路径。
	r.emitFailure(tr.op.emit, tr.id, decision.cause, nil)
	return decision.cause
}
