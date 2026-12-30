package tui

import (
	"context"
	"fmt"

	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

// panelQuery 只关联当前挂载中最后一次面板查询。请求身份同时隔离迟到的错误和回执。
type panelQuery struct {
	handle              *operationHandle
	accepted            bool
	generation          uint64
	id                  protocol.RequestID
	kind                protocol.CommandKind
	operationGeneration uint64
}

type panelQueryFailedMsg struct {
	id  protocol.RequestID
	err error
}

func (q panelQuery) isInspection() bool {
	return q.kind == protocol.CommandQueryContext || q.kind == protocol.CommandQueryCache
}

func (m *Model) cancelInspectionQuery() {
	if !m.panelQuery.isInspection() {
		return
	}
	if !m.panelQuery.accepted && m.queue.pending != nil && m.queue.pendingContext == m.panelQuery.kind {
		m.restoreComposer(*m.queue.pending)
		m.queue.pending = nil
		m.queue.pendingContext = ""
		m.refreshState()
	}
	m.panelQuery.clear()
}

// 已接纳的快照不能截走新操作的取消键。审批等临时遮挡仍允许原查询结算。
func (m *Model) retireSupersededInspection() {
	q := &m.panelQuery
	if !q.accepted || !q.isInspection() {
		return
	}
	switch m.focus() {
	case focusComposer:
		if !m.queue.changing() && m.workMode.pending == nil {
			return
		}
	case focusCommands, focusWorkspaceDiff, focusPlugins, focusTasks, focusTranscript, focusTitle, focusPlanReview, focusRecalledSend, focusPromptSearch:
	default:
		return
	}
	// 只撤销展示，保留迟到的上下文对推理设置的权威观测。
	if q.kind == protocol.CommandQueryContext {
		m.inspection.retiredContext = q.id
	}
	q.clear()
}

func (q *panelQuery) clear() {
	if q.handle != nil {
		q.handle.revoke()
	}
	*q = panelQuery{generation: q.generation}
}

// 面板共用同一条 Outputs 流，异步调用只上报未能交付的错误。
func (model *Model) startPanelQuery(kind protocol.CommandKind, query func(context.Context, protocol.RequestID) (protocol.CommandResult, error)) tea.Cmd {
	model.panelQuery.clear()
	handle := &operationHandle{}
	generation := model.panelQuery.generation + 1
	id := protocol.RequestID(fmt.Sprintf("tui-panel-%d", generation))
	model.panelQuery = panelQuery{handle: handle, generation: generation, id: id, kind: kind, operationGeneration: model.effort.operationGeneration}
	return model.operation(handle, func(ctx context.Context) tea.Msg {
		if _, err := query(ctx, id); err != nil {
			return panelQueryFailedMsg{id: id, err: err}
		}
		return nil
	}, panelQueryFailedMsg{id: id, err: context.Canceled})
}
