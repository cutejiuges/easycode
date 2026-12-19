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
			continue
		}
		switch event.Kind() {
		case provider.StreamEventSemantic:
			semantic := event.Semantic()
			if semantic.Kind == protocol.EventAssistantReasoning {
				bound, err := batch.bindReasoning(semantic)
				if err != nil {
					firstErr = fault.Wrap(fault.CodeStreamProtocol, "provider reasoning is invalid", err)
					cancel()
					continue
				}
				payload, _ := protocol.DecodeAssistantReasoning(bound)
				if ctx.Err() == nil || payload.Stage != protocol.ReasoningDelta {
					emit(runtime.decorate(bound, turnID))
				}
			} else if ctx.Err() == nil {
				emit(runtime.decorate(semantic, turnID))
			}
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
	providerInput, plan, err := batch.op.planTurnInput()
	if err != nil {
		return provider.StreamEvent{}, nil, err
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
	if err := request.enter(ctx); err != nil {
		return provider.StreamEvent{}, request, err
	}
	streamContext, cancelStream := context.WithCancel(ctx)
	stream, err := runtime.conversation.Stream(streamContext, providerInput)
	var terminal provider.StreamEvent
	switch {
	case err != nil:
	case stream == nil:
		err = fault.New(fault.CodeStreamProtocol, "provider returned a nil stream")
	default:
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
