package runtime

import (
	"context"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/tool"
)

// turnRun 的生存期从接纳到所有续轮退出。只有本次 worker 能推进它。
type turnRun struct {
	op             *operation
	id             domain.TurnID
	control        turnInputControl
	tools          toolTurnState
	identities     tool.TurnCallIDs
	invocations    map[tool.InvocationID]struct{}
	usages         []domain.SampleUsage
	index          uint32
	promptBudget   time.Duration
	stopBudget     stopTurnBudget
	asyncContinued bool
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
	tr := turnRun{
		op: op, id: id, control: control,
		tools:        toolTurnState{session: r, emit: op.emit, resultBudget: tool.NewResultBudget()},
		invocations:  make(map[tool.InvocationID]struct{}),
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
	return tr.op.session.failTurn(context.WithoutCancel(ctx), tr.op.emit, tr.id, cause, presentation)
}

// acceptInputs 只在首轮和已配对的工具组之后进入。Stop 纠正仍与冻结反馈共同提交。
func (tr *turnRun) acceptInputs(ctx context.Context, inputs []domain.UserInput) error {
	r, emit := tr.op.session, tr.op.emit
	inputs, rejected, err := r.checkPromptSubmissions(ctx, emit, tr.id, tr.index, inputs, tr.control, &tr.promptBudget)
	if err != nil {
		return err
	}
	if tr.index == 0 && rejected != "" && len(inputs) == 0 {
		return promptSubmitFailure(rejected)
	}
	if err := tr.op.prepareAutomaticSample(ctx, tr.id, tr.index, inputs, emit); err != nil {
		if tr.control != nil && len(inputs) > 0 {
			reason := protocol.InputReasonFailed
			if ctx.Err() != nil {
				reason = protocol.InputReasonCancelled
			}
			tr.control.resolve(tr.id, inputs, protocol.InputReturned, reason)
		}
		return err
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
	return tr.index+1 < maxSamplesPerTurn && tr.identities.Count() < maxToolCallsPerTurn
}

type sampleAction uint8

const (
	sampleComplete sampleAction = iota
	sampleTools
	sampleStop
	sampleAsync
)

type sampleResult struct {
	action sampleAction
	calls  []tool.Invocation
	check  *stopCheck
}

func (tr *turnRun) runSamples(ctx context.Context) error {
	r, emit := tr.op.session, tr.op.emit
	for tr.index < maxSamplesPerTurn {
		batch := sampleBatch{op: tr.op}
		step, err := tr.sampleOnce(ctx, &batch)
		if err != nil {
			return tr.fail(ctx, err, batch.presentation)
		}
		wasActive := tr.stopBudget.continuations > 0
		switch step.action {
		case sampleComplete:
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
				r.poisoned.Store(true)
				r.emitFailure(emit, tr.id, err, nil)
				return err
			}
			if outcome.disposition != domain.StopContinued {
				if !r.poisoned.Load() {
					if err := r.dispatchStop(ctx, tr.id, tr.index, wasActive); err != nil {
						return err
					}
				}
				return outcome.failure
			}
			if err := tr.deliverStopContinuation(ctx, step.check); err != nil {
				return tr.fail(ctx, err, nil)
			}
			if err := r.dispatchStop(ctx, tr.id, tr.index, wasActive); err != nil {
				return tr.fail(ctx, err, nil)
			}
		case sampleTools:
			if err := tr.executeCalls(ctx, step.calls); err != nil {
				return err
			}
			if tr.canContinue() {
				tr.index++
				if err := tr.afterTools(ctx); err != nil {
					return tr.fail(ctx, err, nil)
				}
				continue
			}
		}
		tr.index++
	}
	return tr.fail(ctx, fault.New(fault.CodeTurnFailed, "tool_loop_limit_exceeded"), nil)
}

func (tr *turnRun) afterTools(ctx context.Context) error {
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
	if len(ready) > 0 {
		if tr.identities.Count()+len(ready) > maxToolCallsPerTurn {
			return next, fault.New(fault.CodeTurnFailed, "tool_loop_limit_exceeded")
		}
		next.action = sampleTools
		next.calls, err = tr.commitCallSample(ctx, batch, ready)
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

func (tr *turnRun) executeCalls(ctx context.Context, invocations []tool.Invocation) error {
	r := tr.op.session
	results, executeErr := tr.tools.executeToolCalls(ctx, tr.id, invocations)
	if len(results) != len(invocations) {
		// 尚未配对的工具组保留给恢复，禁止写普通失败终态。
		r.poisoned.Store(true)
		if executeErr == nil {
			executeErr = fault.New(fault.CodeStreamProtocol, "tool results do not match the committed call group")
		}
		return tr.fail(ctx, executeErr, nil)
	}
	if err := tr.tools.commitToolOutputs(ctx, tr.id, results); err != nil {
		r.poisoned.Store(true)
		return tr.fail(ctx, err, nil)
	}
	if failure, confirmed := executeErr.(confirmedToolUncertainty); confirmed {
		// G03 只有整组输出安装且写入健康才允许封存不确定结果。
		var cause error = failure.cause
		if !r.journal.Poisoned() {
			if err := r.appendFailedToolTurn(context.WithoutCancel(ctx), tr.id, true); err != nil {
				cause = err
			}
		}
		r.emitFailure(tr.op.emit, tr.id, cause, nil)
		return cause
	}
	if tr.tools.resultBudget.BodyExhausted() {
		return tr.fail(ctx, fault.New(fault.CodeToolResultBudgetExceeded, "tool result budget exhausted"), nil)
	}
	if executeErr != nil {
		return tr.fail(ctx, executeErr, nil)
	}
	if ctx.Err() != nil {
		return tr.fail(ctx, fault.Wrap(fault.CodeUserCancelled, "turn was cancelled", context.Canceled), nil)
	}
	return nil
}
