package runtime

import (
	"context"
	"errors"
	"fmt"

	"easycode/internal/codec"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// turnInputControl 由 loop owner 串行决定领取和最终输入归属。
type turnInputControl interface {
	claim(context.Context, domain.TurnID, uint32) ([]domain.UserInput, error)
	filter(domain.TurnID, []domain.UserInput, []promptSubmitRejection) bool
	resolve(domain.TurnID, []domain.UserInput, protocol.InputState, protocol.InputReason)
}

type inputCommitResult struct {
	committed         bool
	preflightRejected bool
	err               error
}

func inputAssociation(turnID domain.TurnID, index uint32, inputs []domain.UserInput) (domain.InputAssociation, error) {
	ids := make([]domain.InputID, len(inputs))
	for i, input := range inputs {
		ids[i] = input.ID()
	}
	placement := domain.InputInitial
	if index > 0 {
		placement = domain.InputSteering
	}
	return domain.NewInputAssociation(turnID, placement, index, ids)
}

func inputCommitDrafts(a domain.InputAssociation, envelope provider.NativeCommitEnvelope) ([]session.RecordDraft, error) {
	fact, err := session.NewTurnInputsCommittedDraft(a)
	if err != nil {
		return nil, err
	}
	native, err := session.NewProviderNativeCommitDraft(a.TurnID(), session.NativeCommitPayload{Provider: envelope.Family(), Wire: envelope.Wire(), Payload: envelope.Payload()})
	if err != nil {
		return nil, err
	}
	drafts := []session.RecordDraft{fact, native}
	if err := session.ValidateDraftBatchSize(drafts); err != nil {
		return nil, err
	}
	return drafts, nil
}

func (runtime *Runtime) inputEncodingFits(a domain.InputAssociation, inputs []domain.UserInput) bool {
	if _, err := runtime.prepareInputEvents(a.TurnID(), inputs); err != nil {
		return false
	}
	encoder := runtime.providerOperations.inputEncoding
	envelope, err := encoder.EncodeUserInputs(a, inputs)
	if err != nil {
		return false
	}
	_, err = inputCommitDrafts(a, envelope)
	return err == nil
}

// preparedInputCommit 持有已经通过请求、记录和展示预检的一次输入提交。
type preparedInputCommit struct {
	change interface {
		Finalize() error
		Discard() error
		Finalized() bool
	}
	drafts       []session.RecordDraft
	events       []protocol.Event
	revision     uint64
	previewAsync previewAsync
	index        uint32
}

func (commit preparedInputCommit) discard() error {
	if commit.change != nil && !commit.change.Finalized() {
		return commit.change.Discard()
	}
	return nil
}

func (op *operation) prepareInputCommit(turnID domain.TurnID, index uint32, inputs []domain.UserInput) (commit preparedInputCommit, resultErr error) {
	runtime := op.session
	a, err := inputAssociation(turnID, index, inputs)
	if err != nil {
		return commit, err
	}
	preparer := runtime.providerOperations.userInputs
	prepared, err := preparer.PrepareUserInputs(a, inputs)
	if err != nil {
		return commit, fault.New(fault.CodeTurnFailed, "user input preparation failed")
	}
	commit.change = prepared
	commit.index = index
	commit.previewAsync = prepared.PreviewAsync
	defer func() {
		if resultErr != nil {
			_ = commit.discard()
		}
	}()
	envelope, err := prepared.Envelope()
	if err != nil {
		return commit, err
	}
	commit.drafts, err = inputCommitDrafts(a, envelope)
	if err != nil {
		return commit, fault.New(fault.CodeTurnFailed, "input encoding limit exceeded")
	}
	history, footprint, err := prepared.Preview()
	if err != nil {
		return commit, err
	}
	sampling, _, err := op.planHistory(history, footprint)
	if err != nil {
		return commit, err
	}
	if err := prepared.CheckRequest(sampling); err != nil {
		return commit, fault.New(fault.CodeProviderRequest, "input request preflight failed")
	}
	commit.events, err = runtime.prepareInputEvents(turnID, inputs)
	if err != nil {
		return commit, fault.New(fault.CodeInvalidInput, "input view encoding failed")
	}
	return commit, nil
}

func (tr *turnRun) commitInputs(ctx context.Context, inputs []domain.UserInput) inputCommitResult {
	resolve := resolveInputCommit(tr.control, tr.id, inputs)
	if ctx.Err() != nil {
		resolve(protocol.InputReturned, protocol.InputReasonCancelled)
		return inputCommitResult{err: ctx.Err()}
	}
	commit, err := tr.op.prepareInputCommit(tr.id, tr.index, inputs)
	if err != nil {
		resolve(protocol.InputReturned, protocol.InputReasonPreflight)
		return inputCommitResult{preflightRejected: true, err: err}
	}
	return tr.commitPreparedInputs(ctx, inputs, resolve, commit, nil)
}

func resolveInputCommit(control turnInputControl, turnID domain.TurnID, inputs []domain.UserInput) func(protocol.InputState, protocol.InputReason) {
	return func(state protocol.InputState, reason protocol.InputReason) {
		if control != nil {
			control.resolve(turnID, inputs, state, reason)
		}
	}
}

func (tr *turnRun) commitPreparedInputs(ctx context.Context, inputs []domain.UserInput, resolve func(protocol.InputState, protocol.InputReason), commit preparedInputCommit, attempt *sessionStartAttempt) inputCommitResult {
	turnID, emit := tr.id, tr.op.emit
	runtime := tr.op.session
	defer func() { _ = commit.discard() }()
	var records []session.Record
	var err error
	if attempt == nil {
		err = runtime.drainHookWork(ctx)
	}
	var selection asyncSelection
	if err == nil {
		placement := domain.AsyncInitial
		if commit.index > 0 {
			placement = domain.AsyncAfterTools
		}
		selection, err = tr.op.selectAsync(ctx, turnID, commit.index, placement, commit.drafts, commit.previewAsync)
		if selection.change != nil {
			commit.change, commit.drafts, commit.revision = selection.change, selection.drafts, selection.revision
		}
	}
	if err == nil {
		records, err = runtime.journal.AppendBatch(ctx, commit.drafts)
	}
	if err != nil {
		if runtime.journal.Poisoned() {
			runtime.blockExecution()
			resolve(protocol.InputUncertain, protocol.InputReasonUncertain)
		} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			resolve(protocol.InputReturned, protocol.InputReasonCancelled)
			if attempt != nil {
				attempt.cancel()
				if closeErr := runtime.closeSessionStart(ctx, emit, *attempt); closeErr != nil && !errors.Is(closeErr, ctx.Err()) {
					return inputCommitResult{err: closeErr}
				}
			}
		} else {
			resolve(protocol.InputReturned, protocol.InputReasonFailed)
			if attempt != nil {
				runtime.blockExecution()
			}
		}
		return inputCommitResult{err: fault.Wrap(fault.CodeSessionWrite, "persist user input failed", err)}
	}
	runtime.resolveHookFeedback(selection.items, true)
	if err := commit.change.Finalize(); err != nil || len(records) != len(commit.drafts) {
		runtime.blockExecution()
		resolve(protocol.InputUncertain, protocol.InputReasonUncertain)
		return inputCommitResult{err: fault.New(fault.CodeSessionWrite, "finalize user input failed")}
	}
	last := records[len(records)-1].Sequence
	if attempt != nil {
		err = runtime.sessionStartCommitted(emit, *attempt, nativeSequences(records), commit.revision)
	} else if selection.change != nil && runtime.nativeBatchHistory != nil {
		err = runtime.nativeBatchHistory.NativeBatchCommitted(nativeSequences(records))
	} else if runtime.toolHistory != nil {
		err = runtime.toolHistory.NativeCommitted(last, nil)
	}
	if err != nil {
		runtime.blockExecution()
		resolve(protocol.InputUncertain, protocol.InputReasonUncertain)
		return inputCommitResult{err: err}
	}
	for i, input := range inputs {
		if a, ok := input.SkillAttachment(); ok {
			tr.skills = append(tr.skills, a)
		}
		emit(commit.events[i])
	}
	runtime.emitTranscriptCommit(emit, turnID, last)
	resolve(protocol.InputCommitted, "")
	return inputCommitResult{committed: true}
}

// prepareInputEvents 在 writer 接收前冻结并验证最终展示事件，提交后只发布已验证值。
func (runtime *Runtime) prepareInputEvents(turnID domain.TurnID, inputs []domain.UserInput) ([]protocol.Event, error) {
	if runtime.userInputCommitted == nil {
		return nil, fmt.Errorf("input event factory is unavailable")
	}
	events := make([]protocol.Event, 0, len(inputs))
	for _, input := range inputs {
		event, err := runtime.userInputCommitted(input)
		if err != nil {
			return nil, err
		}
		if event.Kind != protocol.EventUserInputCommitted {
			return nil, fmt.Errorf("input event kind mismatch")
		}
		event.Payload = append([]byte(nil), event.Payload...)
		event = runtime.decorate(event, turnID)
		if err := event.Validate(); err != nil {
			return nil, err
		}
		payload, err := protocol.DecodeUserInputCommitted(event)
		if err != nil {
			return nil, err
		}
		summary, err := domain.NewFileSummary(input.FileAttachments())
		if err != nil {
			return nil, err
		}
		skill, hasSkill := input.SkillAttachment()
		if payload.InputID != input.ID() || payload.Text != input.Text() || !payload.Files.Equal(summary) || (payload.Skill != nil) != hasSkill || hasSkill && *payload.Skill != skill {
			return nil, fmt.Errorf("input event does not match frozen input")
		}
		if _, err := codec.MarshalCanonical(event, session.MaxRecordBytes); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

func (op *operation) planHistory(view domain.ActiveContextView, footprint domain.NativeHistoryFootprint) (provider.TurnInput, contextplan.ContextPlan, error) {
	runtime := op.session
	plan, err := runtime.planCatalogWindow(op.profile, op.sampleCatalog(), view, footprint)
	if err != nil {
		return provider.TurnInput{}, contextplan.ContextPlan{}, fault.New(fault.CodeTurnFailed, "context planning failed")
	}
	if plan.Decision().State() == contextplan.BudgetOverLimit {
		total, _ := plan.TotalEstimate().Tokens()
		limit, _ := plan.Decision().EffectiveLimit()
		return provider.TurnInput{}, contextplan.ContextPlan{}, fault.New(fault.CodeContextLimitExceeded, fmt.Sprintf("estimated context tokens %d exceed effective input limit %d", total, limit))
	}
	sampling, err := runtime.samplingWithCatalog(op.profile, op.sampleCatalog())
	return sampling, plan, err
}

// samplingInput 读取当前操作冻结的普通采样来源。

func (runtime *Runtime) toolCatalogFor(mode domain.WorkMode) tool.CatalogSnapshot {
	if mode == domain.WorkModePlan {
		return runtime.planToolCatalog
	}
	return runtime.toolCatalog
}

func (runtime *Runtime) samplingInputFor(profile contextplan.ProviderProfile) (provider.TurnInput, error) {
	return runtime.samplingWithCatalog(profile, runtime.toolCatalogFor(profile.WorkMode()))
}

func (runtime *Runtime) samplingWithCatalog(profile contextplan.ProviderProfile, catalog tool.CatalogSnapshot) (provider.TurnInput, error) {
	sampling, err := provider.NewSamplingInput(profile.InferenceSettings())
	if err != nil {
		return provider.TurnInput{}, err
	}
	sampling, err = sampling.WithProjectInstructions(runtime.projectInstructions)
	if err != nil {
		return provider.TurnInput{}, err
	}
	mode := profile.WorkMode()

	if role := profile.AgentRole(); role != "" {
		return sampling.WithAgentCatalog(role, catalog)
	}
	if mode == domain.WorkModePlan {
		sampling, err = sampling.WithPlanMode(catalog)
	} else {
		sampling, err = sampling.WithToolCatalog(catalog)
	}
	if err != nil {
		return provider.TurnInput{}, err
	}
	return sampling.WithSkillCatalog(runtime.skillCatalog)
}
