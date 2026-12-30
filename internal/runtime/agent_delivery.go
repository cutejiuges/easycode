package runtime

import (
	"context"
	"errors"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func (s *agentSlot) report() *session.PendingAgentReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending
}

// deliverAgentReport 在已获准采样的位置独立提交。只有新增内容单独导致的容量失败可保留原计划。
func (op *operation) deliverAgentReport(ctx context.Context, p session.PendingAgentReport, ref domain.AssistantSampleReference, base provider.TurnInput, plan contextplan.ContextPlan) (provider.TurnInput, contextplan.ContextPlan, error) {
	r := op.session
	prep := r.providerOperations.reports
	if prep == nil {
		return base, plan, errors.New("subagent context unavailable")
	}
	if err := prep.CheckAgentBase(base); err != nil {
		return base, plan, err
	}
	value, err := p.Context(ref)
	if err != nil {
		return base, plan, err
	}
	candidate, err := prep.PrepareAgentContext(value)
	var input provider.TurnInput
	var next contextplan.ContextPlan
	var drafts []session.RecordDraft
	if err == nil {
		input, next, drafts, err = op.previewAgentReport(candidate, value.Delivery)
	}
	if err != nil {
		if candidate != nil {
			if discard := candidate.Discard(); discard != nil {
				r.blockExecution()
				return base, plan, errors.Join(err, discard)
			}
		}
		if !sessionStartBudgetRejection(err) {
			return base, plan, err
		}
		r.agents.mu.Lock()
		r.agents.limited = true
		r.agents.mu.Unlock()
		signalCommand(r.agents.wake)
		return base, plan, nil
	}
	records, err := r.journal.AppendBatch(ctx, drafts)
	if err != nil {
		discard := candidate.Discard()
		if r.journal.Poisoned() || discard != nil {
			r.blockExecution()
		}
		if ctx.Err() != nil && !r.executionUnavailable() {
			return base, plan, ctx.Err()
		}
		return base, plan, fault.Wrap(fault.CodeSessionWrite, "persist subagent report failed", errors.Join(err, discard))
	}
	if !receiptsAfter(records, 1, p.Source.Finished) {
		r.blockExecution()
		return base, plan, errors.Join(errors.New("missing subagent report sequence"), candidate.Discard())
	}
	seq := records[0].Sequence
	if err = candidate.Finalize(); err == nil && r.nativeBatchHistory != nil {
		err = r.nativeBatchHistory.NativeBatchCommitted([]uint64{seq})
	}
	if err == nil && r.toolHistory != nil {
		err = r.toolHistory.AgentDelivered(tool.InvocationID(p.Source.Invocation), seq)
	}
	if err != nil {
		r.blockExecution()
		return base, plan, err
	}
	r.agents.mu.Lock()
	r.agents.pending = nil
	r.agents.limited = false
	r.agents.mu.Unlock()
	signalCommand(r.agents.wake)
	r.emitTranscriptCommit(op.emit, ref.TurnID, seq)
	return input, next, nil
}

func (op *operation) previewAgentReport(c *provider.PreparedModelContext, d domain.AgentDelivery) (provider.TurnInput, contextplan.ContextPlan, []session.RecordDraft, error) {
	input, plan, envelope, err := op.previewModelContext(c)
	if err != nil {
		return input, plan, nil, err
	}
	draft, err := session.NewProviderNativeCommitDraft(d.TurnID, session.NativeCommitPayload{Provider: envelope.Family(), Wire: envelope.Wire(), Payload: envelope.Payload(), Agent: &d})
	if err != nil {
		return input, plan, nil, err
	}
	drafts := []session.RecordDraft{draft}
	return input, plan, drafts, session.ValidateDraftBatchSize(drafts)
}

func (op *operation) previewModelContext(candidate *provider.PreparedModelContext) (provider.TurnInput, contextplan.ContextPlan, provider.NativeCommitEnvelope, error) {
	view, footprint, err := candidate.Preview()
	if err != nil {
		return provider.TurnInput{}, contextplan.ContextPlan{}, provider.NativeCommitEnvelope{}, err
	}
	sampling, plan, err := op.planHistory(view, footprint)
	if err != nil {
		return provider.TurnInput{}, contextplan.ContextPlan{}, provider.NativeCommitEnvelope{}, err
	}
	if err := candidate.CheckRequest(sampling); err != nil {
		return provider.TurnInput{}, contextplan.ContextPlan{}, provider.NativeCommitEnvelope{}, err
	}
	envelope, err := candidate.Envelope()
	if err != nil {
		return provider.TurnInput{}, contextplan.ContextPlan{}, provider.NativeCommitEnvelope{}, err
	}
	return sampling, plan, envelope, nil
}
