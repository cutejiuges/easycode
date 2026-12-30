package runtime

import (
	"context"
	"errors"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/tool"
)

func (op *operation) planTurnInput() (provider.TurnInput, contextplan.ContextPlan, error) {
	runtime := op.session
	view, footprint, err := runtime.conversation.ProjectContextWindow()
	if err != nil {
		return provider.TurnInput{}, contextplan.ContextPlan{}, err
	}
	return op.planHistory(view, footprint)
}

func (state *samplePresentationState) bindPatchDraft(event protocol.Event, mode domain.WorkMode) (protocol.Event, error) {
	if mode == domain.WorkModePlan && !tool.PlanModeAllows(tool.CapabilityPatch) {
		return protocol.Event{}, errors.New("patch drafts are not allowed in plan mode")
	}
	bound, payload, err := protocol.BindPatchDraftSample(event, state.index)
	if err != nil {
		return protocol.Event{}, err
	}
	if err := state.patchDrafts.Accept(payload); err != nil {
		return protocol.Event{}, err
	}
	return bound, nil
}

func (batch *sampleBatch) consumeProviderStream(
	ctx context.Context,
	cancel context.CancelFunc,
	stream provider.StreamEvents,
	emit Emitter,
	turnID domain.TurnID,
) (provider.StreamEvent, error) {
	runtime := batch.op.session
	var terminal provider.StreamEvent
	terminalSeen := false
	var firstErr error

	for event := range stream {
		if firstErr != nil {
			if event.Kind() == provider.StreamEventCompleted {
				discardPreparedSample(event.PreparedSample())
			}
			continue
		}
		if err := event.Validate(); err != nil {
			firstErr = fault.Wrap(fault.CodeStreamProtocol, "provider emitted an invalid stream event", err)
			cancel()
			continue
		}
		if terminalSeen {
			if event.Kind() == provider.StreamEventCompleted {
				discardPreparedSample(event.PreparedSample())
			}
			firstErr = fault.New(fault.CodeStreamProtocol, "provider emitted an event after terminal")
			cancel()
			continue
		}
		if event.Kind().Terminal() {
			terminal = event
			terminalSeen = true
			if event.Kind() == provider.StreamEventCompleted {
				// 先接管成功终态，顺序错误时仍由下方统一丢弃候选。
				if err := batch.presentation.patchDrafts.Complete(); err != nil {
					firstErr = fault.Wrap(fault.CodeStreamProtocol, "provider patch draft is incomplete", err)
					cancel()
				}
			}
			continue
		}
		semantic := event.Semantic()
		keepOnCancel := false
		switch semantic.Kind {
		case protocol.EventAssistantReasoning:
			bound, err := batch.bindReasoning(semantic)
			if err != nil {
				firstErr = fault.Wrap(fault.CodeStreamProtocol, "provider reasoning is invalid", err)
				cancel()
				continue
			}
			payload, _ := protocol.DecodeAssistantReasoning(bound)
			keepOnCancel = payload.Stage != protocol.ReasoningDelta
			semantic = bound
		case protocol.EventPatchDraftUpdated:
			bound, err := batch.presentation.bindPatchDraft(semantic, batch.op.profile.WorkMode())
			if err != nil {
				firstErr = fault.Wrap(fault.CodeStreamProtocol, "provider patch draft is invalid", err)
				cancel()
				continue
			}
			semantic = bound
		}
		deliver := ctx.Err() == nil || keepOnCancel
		if semantic.Kind == protocol.EventAssistantTextDelta {
			p, err := protocol.DecodeAssistantTextDelta(semantic)
			if err != nil || batch.presentation == nil {
				firstErr = fault.New(fault.CodeStreamProtocol, "invalid text sample")
				cancel()
				continue
			}
			batch.presentation.received += uint64(len(p.Text))
			if deliver {
				batch.presentation.delivered += uint64(len(p.Text))
			}
		}
		if deliver {
			emit(runtime.decorate(semantic, turnID))
		}
	}

	if firstErr != nil {
		discardPreparedSample(terminal.PreparedSample())
		return provider.StreamEvent{}, firstErr
	}
	if !terminalSeen {
		return provider.StreamEvent{}, fault.Wrap(fault.CodeStreamProtocol, "provider stream closed before terminal", errSampleStreamClosed)
	}
	return terminal, nil
}

func (batch *sampleBatch) runProviderSample(ctx context.Context, turnID domain.TurnID, index uint32) (provider.StreamEvent, *modelAttempt, error) {
	runtime := batch.op.session
	if _, e := batch.op.narrowCatalog(ctx, true); e != nil {
		return provider.StreamEvent{}, nil, e
	}
	providerInput, plan, err := batch.op.planTurnInput()
	if err != nil {
		return provider.StreamEvent{}, nil, err
	}
	if batch.ordinary && runtime.agent == nil && batch.op.profile.WorkMode() == domain.WorkModeDefault {
		if err := runtime.collectAgent(ctx, false); err != nil {
			return provider.StreamEvent{}, nil, err
		}
		if report := runtime.agents.report(); report != nil {
			providerInput, plan, err = batch.op.deliverAgentReport(ctx, *report, domain.AssistantSampleReference{TurnID: turnID, SampleIndex: index}, providerInput, plan)
			if err != nil {
				return provider.StreamEvent{}, nil, err
			}
		}
	}
	batch.sources, err = runtime.freezeCacheSources(plan)
	if err != nil {
		return provider.StreamEvent{}, nil, err
	}
	if err := runtime.drainHookWork(ctx); err != nil {
		return provider.StreamEvent{}, nil, err
	}
	if runtime.executionUnavailable() {
		return provider.StreamEvent{}, nil, fault.New(fault.CodeSessionWrite, "session cannot continue")
	}
	request := batch.op.beginModelAttempt(ctx, domain.HookObservation{Kind: "sampling", TurnID: turnID, Sample: &index}, plan.TotalEstimate())
	for {
		changed, e := batch.op.narrowCatalog(ctx, false)
		if e != nil {
			return provider.StreamEvent{}, request, e
		}
		if !changed {
			break
		}
		providerInput, plan, err = batch.op.planTurnInput()
		if err != nil {
			return provider.StreamEvent{}, request, err
		}
		batch.sources, err = runtime.freezeCacheSources(plan)
		if err != nil {
			return provider.StreamEvent{}, request, err
		}
	}
	if err := request.enter(ctx); err != nil {
		return provider.StreamEvent{}, request, err
	}
	if child := runtime.agent; child != nil {
		input, ok := plan.TotalEstimate().Tokens()
		if !ok || !child.slot.Charge(ctx, input, batch.op.profile.InferenceSettings().MaxOutputTokens()) {
			return provider.StreamEvent{}, request, errAgentBudget
		}
	}
	streamContext, cancelStream := context.WithCancel(ctx)
	stream, err := runtime.conversation.Stream(streamContext, providerInput)
	var terminal provider.StreamEvent
	switch {
	case err != nil:
	case stream == nil:
		err = fault.New(fault.CodeStreamProtocol, "provider returned a nil stream")
	default:
		if batch.correcting && ctx.Err() == nil {
			if event, buildErr := protocol.NewFileCorrectionStarted(index); buildErr == nil {
				batch.op.emit(runtime.decorate(event, turnID))
			}
		}
		terminal, err = batch.consumeProviderStream(ctx, cancelStream, stream, batch.op.emit, turnID)
	}
	request.endNetwork()
	cancelStream()
	if err != nil {
		request.sampleFailed(ctx, err, terminal)
	} else if terminal.Kind() != provider.StreamEventCompleted {
		request.sampleFailed(ctx, terminal.Error(), terminal)
	}
	return terminal, request, err
}

func streamFailure(terminal provider.StreamEvent) error {
	switch terminal.Kind() {
	case provider.StreamEventCancelled:
		err := terminal.Error()
		if err == nil || errors.Is(err, context.Canceled) {
			err = fault.Wrap(fault.CodeUserCancelled, "turn was cancelled", context.Canceled)
		}
		return err
	case provider.StreamEventFailed:
		err := terminal.Error()
		if err == nil {
			err = fault.New(fault.CodeProviderRequest, "provider request failed")
		}
		return err
	default:
		failure := fault.New(fault.CodeStreamProtocol, "provider terminal is invalid")
		return failure
	}
}

func inspectPreparedSample(sample *provider.PreparedSample) ([]tool.ReadyCall, domain.SampleUsage, error) {
	if _, err := sample.Receipt(); err != nil {
		return nil, domain.SampleUsage{}, fault.Wrap(fault.CodeStreamProtocol, "provider request receipt is invalid", err)
	}
	if sample == nil || sample.Finalized() {
		return nil, domain.SampleUsage{}, fault.New(fault.CodeStreamProtocol, "provider completed without a fresh prepared sample")
	}
	ready, err := sample.ReadyCalls()
	if err != nil {
		return nil, domain.SampleUsage{}, fault.Wrap(fault.CodeStreamProtocol, "provider prepared calls are invalid", err)
	}
	usage, err := sample.Usage()
	if err != nil {
		return nil, domain.SampleUsage{}, fault.Wrap(fault.CodeStreamProtocol, "provider prepared usage is invalid", err)
	}
	return ready, usage, nil
}

func discardPreparedSample(sample *provider.PreparedSample) {
	if sample != nil && !sample.Finalized() {
		_ = sample.Discard()
	}
}
