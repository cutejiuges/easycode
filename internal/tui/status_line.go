package tui

import (
	"context"
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type statusWatchSession interface {
	WatchStatus(context.Context, protocol.RequestID) (protocol.CommandResult, error)
}

// statusLineView 只关联当前聊天挂载的观察，不持有面板查询或可取消的执行目标。
type statusLineView struct {
	enabled    bool
	generation uint64
	id         protocol.RequestID
	accepted   bool
	failed     bool
	current    *protocol.StatusUpdatePayload
}

type statusWatchFailed struct{ id protocol.RequestID }

func (m *Model) bindStatusLine() {
	_, supported := m.session.(statusWatchSession)
	v := statusLineView{enabled: supported && m.scope.valid() && m.outputs != nil, generation: m.statusLine.generation + 1}
	if v.enabled {
		v.id = protocol.RequestID(fmt.Sprintf("tui-watch-status-%d", v.generation))
	}
	m.statusLine = v
}

// initialStatusWatch 只由正式挂载启动。调用取消只管登记，接纳后由原输出流持续交付。
func (m Model) initialStatusWatch() tea.Cmd {
	target, ok := m.session.(statusWatchSession)
	if !ok || !m.statusLine.enabled || m.outputs == nil {
		return nil
	}
	id := m.statusLine.id
	return m.operation(nil, func(ctx context.Context) tea.Msg {
		if _, err := target.WatchStatus(ctx, id); err != nil {
			return statusWatchFailed{id}
		}
		return nil
	}, statusWatchFailed{id})
}

func (v *statusLineView) settle(id protocol.RequestID, accepted bool) {
	if v.enabled && id == v.id && !v.accepted && !v.failed {
		v.accepted, v.failed = accepted, !accepted
	}
}

func (m *Model) projectStatusUpdate(id protocol.RequestID, event protocol.Event) {
	v := &m.statusLine
	if !v.accepted || v.id != id {
		return
	}
	value, err := protocol.DecodeStatusUpdated(event)
	if err != nil {
		v.current, v.failed = nil, true
		return
	}
	if !m.effort.recordSelection(value.Effort) {
		return
	}
	v.current, v.failed = &value, false
}

// 新的操作可能在观察更新合并期间已经结束，须在确认时永久撤掉失配的旧捕获。
func (m *Model) invalidateStaleStatus() {
	v := m.statusLine.current
	if v != nil && (v.WorkMode != m.workMode.mode ||
		!m.effort.acceptsSelection(v.Effort) || !m.matchesStatusOperation(v.Effort.Active)) {
		m.statusLine.current = nil
	}
}

func (m Model) lineStatus() (protocol.StatusUpdatePayload, bool, bool) {
	v := m.statusLine
	if v.current == nil {
		return protocol.StatusUpdatePayload{}, v.enabled && !v.failed, false
	}
	return *v.current, false, true
}

func (m Model) matchesStatusOperation(active *protocol.EffortActivePayload) bool {
	switch {
	case m.activeTurnID.Valid():
		// 自动摘要仍沿用所属回合的捕获。
		return active != nil && active.TurnID() == m.activeTurnID
	case m.activeCompactionID.Valid() && m.compaction.scope.Trigger == domain.CompactionManual:
		return active != nil && active.CompactionID() == m.activeCompactionID
	case m.activeRequest != "":
		return active != nil && active.RequestID() == m.activeRequest
	case m.planReview.starting != "":
		return active != nil && active.RequestID() == m.planReview.starting
	default:
		// 终态会撤销真实的取消目标，旧捕获仍可读至控制循环发布清理后的值。
		return true
	}
}
