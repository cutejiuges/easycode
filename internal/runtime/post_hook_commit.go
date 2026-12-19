package runtime

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// appendPostFacts 在 Sync 后安装宿主快照，再对该批次发布唯一刷新事件。
func (tg *toolGroup) appendPostFacts(ctx context.Context, turn domain.TurnID, state *postHookCall, phase protocol.PostHookPhase, drafts []session.RecordDraft) error {
	r := tg.session
	records, err := r.commitHookFacts(ctx, drafts)
	call := tg.toolCalls[tool.InvocationID(state.plan.InvocationID)]
	if phase == protocol.PostHookPlanned && (err == nil || len(records) > 0 || r.journal.Poisoned()) {
		// 写入确认或结果不确定时保留计划的票据所有权，即使后续投影失败。
		call.post = state
	}
	if err != nil {
		return err
	}
	if !receiptsAfter(records, len(drafts), tg.lastSequence()) {
		r.poisoned.Store(true)
		return fault.New(fault.CodeSessionWrite, "post hook commit has no durable sequence")
	}
	sequence := records[len(records)-1].Sequence
	state.detailSequence = sequence
	snapshot := state.history.Clone()
	switch phase {
	case protocol.PostHookPlanned:
		snapshot.Plan = state.plan.Clone()
		snapshot.PlanSequence = sequence
	case protocol.PostHookStarted:
		id, _ := domain.NewPostHookRunIdentity(state.plan, state.event(), len(state.finished))
		snapshot.Started = &id
		snapshot.StartedSequence = sequence
	case protocol.PostHookFinished:
		snapshot.Finished = append([]domain.HookFinished(nil), state.finished...)
		snapshot.Started = nil
		snapshot.StartedSequence = 0
	case protocol.PostHookCompleted:
		snapshot.Finished = append([]domain.HookFinished(nil), state.finished...)
		snapshot.Started = nil
		snapshot.StartedSequence = 0
		terminal, decodeErr := session.DecodeToolPostHookCompleted(session.Record{EventKind: drafts[len(drafts)-1].EventKind(), Payload: drafts[len(drafts)-1].PayloadBytes()})
		if decodeErr != nil {
			r.poisoned.Store(true)
			return decodeErr
		}
		snapshot.Terminal = &terminal
		snapshot.TerminalSequence = sequence
	}
	state.history = snapshot.Clone()
	if r.hookHistory != nil {
		if err := r.hookHistory.PostHooksCommitted(tool.InvocationID(state.plan.InvocationID), sequence, snapshot); err != nil {
			r.poisoned.Store(true)
			return err
		}
	}
	if tg.emit != nil {
		event, err := protocol.NewPostHookCommitted(protocol.PostHookCommittedPayload{InvocationID: state.plan.InvocationID, PlanDigest: state.plan.Digest, DetailSequence: sequence, Phase: phase})
		if err != nil {
			r.poisoned.Store(true)
			return err
		}
		tg.emit(r.decorate(event, turn))
	}
	return nil
}
