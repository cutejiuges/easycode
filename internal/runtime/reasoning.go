package runtime

import (
	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
)

// samplePresentationState 的生命周期与当前采样一致，绝不写入 Session。
type samplePresentationState struct {
	received, delivered uint64
	index               uint32
	stream              protocol.ReasoningStreamState
	patchDrafts         protocol.PatchDraftStreamState
	resolution          protocol.SampleResolution
	presentation        domain.SamplePresentation
}

func (batch *sampleBatch) startSamplePresentation(index uint32) {
	batch.presentation = &samplePresentationState{index: index, resolution: protocol.NewUncommittedSampleResolution(index)}
}

func (batch *sampleBatch) bindReasoning(event protocol.Event) (protocol.Event, error) {
	r := batch.op.session
	if batch.presentation == nil {
		return protocol.Event{}, fault.New(fault.CodeStreamProtocol, "reasoning has no active sample")
	}
	bound, err := protocol.BindReasoningSample(event, batch.presentation.index)
	if err != nil {
		return protocol.Event{}, err
	}
	payload, err := protocol.DecodeAssistantReasoning(bound)
	if err != nil {
		return protocol.Event{}, err
	}
	if !payload.Source.MatchesProvider(r.conversation.Family()) {
		return protocol.Event{}, fault.New(fault.CodeStreamProtocol, "reasoning source does not match provider")
	}
	if err := batch.presentation.stream.Accept(payload); err != nil {
		return protocol.Event{}, err
	}
	return bound, nil
}

func (batch *sampleBatch) prepareSamplePresentation(sample *provider.PreparedSample) error {
	if batch.presentation == nil {
		return fault.New(fault.CodeStreamProtocol, "prepared sample has no presentation scope")
	}
	presentation, err := sample.Presentation()
	if err != nil {
		return err
	}
	text := presentation.Text()
	if text.LiveBytes != batch.presentation.received {
		return fault.New(fault.CodeStreamProtocol, "sample text length mismatch")
	}
	if text.LiveBytes != batch.presentation.delivered {
		presentation, err = domain.NewSamplePresentation(presentation.ItemCount(), presentation.Bindings(), text.Prefix(batch.presentation.delivered))
		if err != nil {
			return err
		}
	}
	// 先按实际推理表和最坏数字位数给失败外壳保留空间，只有展示跟踪可以让位。
	if text.State == domain.TextExact {
		encoded, encodeErr := codec.MarshalStable(presentation.Text())
		reasoning, reasonErr := codec.MarshalStable(presentation.Bindings())
		if encodeErr != nil || reasonErr != nil {
			return fault.New(fault.CodeStreamProtocol, "invalid sample presentation")
		}
		if len(encoded) > 128<<10 || len(encoded)+len(reasoning) > protocol.MaxReasoningPayloadBytes-8192 {
			presentation, err = domain.NewSamplePresentation(presentation.ItemCount(), presentation.Bindings(), domain.UnlocatedText(batch.presentation.delivered))
			if err != nil {
				return err
			}
		}
	}
	// 最大合法 Sequence 在 admission 前预检编码预算，实际 seq 只能更短。
	event, err := protocol.NewSampleTranscriptCommitted(^uint64(0), batch.presentation.index, presentation)
	if err != nil {
		return err
	}
	payload, err := protocol.DecodeTranscriptCommitted(event)
	if err != nil {
		return err
	}
	resolution, err := protocol.NewDurableSampleResolution(batch.presentation.index, ^uint64(0), presentation)
	if err != nil {
		return err
	}
	if _, err = protocol.NewTurnSampleFailed("turn_failed", "turn failed", false, resolution); err != nil {
		return err
	}
	state := batch.presentation.stream
	if err := state.Commit(*payload.Sample); err != nil {
		return err
	}
	batch.presentation.presentation = presentation
	return nil
}

func (batch *sampleBatch) sampleWriteFailed() {
	r := batch.op.session
	if batch.presentation != nil && r.journal.Poisoned() {
		batch.presentation.resolution = protocol.NewUncertainSampleResolution(batch.presentation.index)
	}
}

func (batch *sampleBatch) sampleDurable(sequence uint64) error {
	state := batch.presentation
	if state == nil {
		return fault.New(fault.CodeStreamProtocol, "durable sample has no presentation scope")
	}
	resolution, err := protocol.NewDurableSampleResolution(state.index, sequence, state.presentation)
	if err != nil {
		state.resolution = protocol.NewUncertainSampleResolution(state.index)
		return err
	}
	state.resolution = resolution
	return nil
}

func (batch *sampleBatch) emitSampleCommit(turn domain.TurnID, sequence uint64) {
	r := batch.op.session
	state := batch.presentation
	if state == nil || batch.op.emit == nil {
		return
	}
	event, err := protocol.NewSampleTranscriptCommitted(sequence, state.index, state.presentation)
	if err != nil {
		return
	}
	batch.op.emit(r.decorate(event, turn))
	batch.presentation = nil
}
