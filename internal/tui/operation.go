package tui

import (
	"context"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
)

// OperationSource 在当前命令运行期间借出独立的取消范围。仅在未调用回调时返回错误。
type OperationSource interface {
	RunOperation(func(context.Context, context.CancelFunc)) error
}

// operationHandle 连接按键与延迟执行的命令。这里只传递撤销意图，归还由宿主负责。
type operationHandle struct {
	mu      sync.Mutex
	stopped bool
	cancel  context.CancelFunc
}

func (h *operationHandle) revoke() {
	h.mu.Lock()
	h.stopped = true
	cancel := h.cancel
	h.cancel = nil
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (h *operationHandle) bind(cancel context.CancelFunc) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped || h.cancel != nil {
		return false
	}
	h.cancel = cancel
	return true
}

// operation 不捕获可继续变化的界面。即使命令延迟到宿主退出，也会返回原请求的失败消息。
func (m Model) operation(h *operationHandle, work func(context.Context) tea.Msg, refused tea.Msg) tea.Cmd {
	source := m.operations
	return func() tea.Msg {
		if source == nil {
			return refused
		}
		result := refused
		err := source.RunOperation(func(ctx context.Context, cancel context.CancelFunc) {
			if h != nil {
				if !h.bind(cancel) {
					return
				}
				defer h.revoke()
			}
			if ctx.Err() == nil {
				result = work(ctx)
			}
		})
		if err != nil {
			return refused
		}
		return result
	}
}

func (n *reminder) revoke() {
	if n.delivery != nil {
		n.delivery.revoke()
		n.delivery = nil
	}
}
func (m *Model) revokeDecision() {
	if m.approval != nil && m.approval.delivery != nil {
		m.approval.delivery.revoke()
		m.approval.delivery = nil
	}
	if m.question != nil && m.question.delivery != nil {
		m.question.delivery.revoke()
	}
	if m.hookTrust != nil && m.hookTrust.delivery != nil {
		m.hookTrust.delivery.revoke()
	}
}

// clearTurnStop 在终态或停止交付失败时撤销尚未执行的命令。自动压缩共享所属回合的目标。
func (m *Model) clearTurnStop() {
	if m.turnStop != nil {
		m.turnStop.revoke()
		if m.compaction.stop == m.turnStop {
			m.compaction.stop = nil
		}
		m.turnStop = nil
	}
}

// retireOperations 只结束界面等待，不把尚未确认的交付当作已拒绝。
func (m *Model) retireOperations() {
	m.editor.search = promptSearch{}
	m.retireAgentControls()
	m.outputs = nil
	m.history.patch = patchDraft{}
	m.revokeDecision()
	m.reminder.revoke()
	m.panelQuery.clear()
	if m.inspection.contextPanel != nil {
		m.inspection.close()
	}
	m.statusLine = statusLineView{}
	m.tasks.endQuery()
	if m.queue.pendingCancel != nil {
		m.queue.pendingCancel()
		m.queue.pendingCancel = nil
	}
	m.mcp.retire()
	m.hooks.retire()
	m.effort.retire()
	m.queue.pending, m.queue.retracting = nil, nil
	m.queue.pendingContext, m.activeRequest, m.interruptNext = "", "", false
	m.clearTurnStop()
	*m = m.WithWorkspaceDiffQueries(nil)
	m.history.review.cancel()
	m.history.review.queries = nil
	m.history.browser.invalidate()
	m.history.main.invalidate()
	m.history.browser.queries = nil
	m.operations = nil
}
