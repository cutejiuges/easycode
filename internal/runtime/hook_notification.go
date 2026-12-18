package runtime

import (
	"context"
	"time"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

// NotificationEnabled 只检查当前启用的匹配声明。提醒文字与脚本结果无关。
func (s *ChatSession) NotificationEnabled(kind string) bool {
	if !s.runtime.interactiveApprovals {
		return false
	}
	snapshot := s.runtime.captureHookExecution().snapshot
	for _, d := range snapshot.Declarations() {
		if d.Scope.MatchesObservation(domain.HookNotification, kind) {
			return true
		}
	}
	return false
}

// NotifyHook 将终端确认的等待身份交还控制循环复核，不向脚本传递界面内容。
func (s *ChatSession) NotifyHook(turn domain.TurnID, kind, id string, elapsed time.Duration) {
	select {
	case s.loop.notices <- domain.HookObservation{Event: domain.HookNotification, TurnID: turn, NotificationType: kind, WaitID: id, WaitMillis: elapsed.Milliseconds()}:
	case <-s.stop:
	case <-s.loop.done:
	}
}

func (state *agentLoopRunState) acceptNotice(ctx context.Context, o domain.HookObservation) {
	r := state.loop.runtime
	if state.resumePermit != nil || state.mode != loopModeAccepting || state.noticeDone != nil || !r.observationEnabled(domain.HookNotification) {
		return
	}
	if o.NotificationType == "idle_prompt" {
		if state.active != nil || state.compaction != nil || len(state.queue) > 0 || state.lastIdle != o.TurnID || o.WaitID != string(o.TurnID) {
			return
		}
		state.lastIdle = ""
	} else if state.active == nil || state.active.turnID != o.TurnID || state.active.worker.cancelRequested {
		return
	}
	if !r.noticeCurrent(&o) {
		return
	}
	state.noticeDone = make(chan struct{})
	ctx, cancel := context.WithCancel(ctx)
	state.cancelNotice = cancel
	go func(done chan struct{}) {
		defer close(done)
		defer cancel()
		r.observe(ctx, o)
	}(state.noticeDone)
}
func (r *Runtime) noticeCurrent(o *domain.HookObservation) bool {
	switch o.NotificationType {
	case "permission_prompt":
		r.approvals.mu.Lock()
		a := r.approvals.active
		ok := a != nil && a.request.TurnID() == o.TurnID && a.resolution.outcome == "" && string(a.request.RequestID()) == o.WaitID
		var capability tool.CapabilityID
		if ok {
			capability = a.request.Capability()
		}
		r.approvals.mu.Unlock()
		if !ok {
			return false
		}
		o.ToolName = r.hookToolName(capability)
		return o.ToolName != ""
	case "question_prompt":
		r.questions.mu.Lock()
		defer r.questions.mu.Unlock()
		q := r.questions.active
		return q != nil && !q.received && !q.closed && q.turnID == o.TurnID && string(q.request.RequestID) == o.WaitID
	case "idle_prompt":
		return !r.active.Load()
	}
	return false
}
func (state *agentLoopRunState) revokeNotice() {
	if state.cancelNotice != nil {
		state.cancelNotice()
	}
}
func (state *agentLoopRunState) closeNotice() {
	if state.noticeDone != nil {
		state.cancelNotice()
		<-state.noticeDone
		state.noticeDone = nil
		state.cancelNotice = nil
	}
}
