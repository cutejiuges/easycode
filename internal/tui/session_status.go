package tui

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

const (
	statusCommandName = "status"
	usageCommandName  = "usage"
)

func isStatusSlash(head string) bool {
	return head == "/"+statusCommandName || head == "/"+usageCommandName
}

type statusSession interface {
	QueryStatus(context.Context, protocol.RequestID) (protocol.CommandResult, error)
}

const (
	statusPage = iota
	usagePage
	statusPageCount
)

type statusPhase uint8

const (
	statusClosed statusPhase = iota
	statusWaiting
	statusAccepted
	statusReady
	statusFailed
)

// sessionStatusPanel 保留打开时的视图与一份只读快照。编辑框留在原位，由焦点隔离输入。
type sessionStatusPanel struct {
	phase     statusPhase
	profile   mountedProfile
	modelOnly bool
	title     string
	anchor    transcriptAnchor
	snapshot  *protocol.StatusSnapshotPayload
	page      int
	scroll    [statusPageCount]int
	rows      [statusPageCount][]string
}

func (model Model) openStatusPanel(head string) (tea.Model, tea.Cmd) {
	if model.compaction.stop != nil {
		model.errorSummary = "session_busy: waiting for compaction cleanup"
		return model, nil
	}
	target, ok := model.session.(statusSession)
	if !ok || model.outputs == nil || !model.scope.valid() {
		model.errorSummary = "invalid_command: session status is unavailable"
		return model, nil
	}
	if original, _ := domain.SplitInputHead(model.editor.composer.text); original == head || head == "/"+modelCommandName {
		model.editor.composer.clear()
	}
	model.statusPanel = sessionStatusPanel{phase: statusWaiting, profile: model.profile, modelOnly: head == "/"+modelCommandName, title: string(model.title.value), anchor: model.history.reading.anchor}
	if head == "/"+usageCommandName {
		model.statusPanel.page = usagePage
	}
	model.errorSummary = ""
	cmd := model.startPanelQuery(protocol.CommandQueryStatus, target.QueryStatus)
	return model, cmd
}

func (model *Model) failStatusQuery(id protocol.RequestID) {
	if model.statusPanel.phase == statusWaiting && id == model.panelQuery.id {
		model.statusPanel.phase = statusFailed
		model.panelQuery.clear()
	}
}

func (model *Model) projectStatusResult(result protocol.CommandResult) bool {
	if model.statusPanel.phase != statusWaiting || result.RequestID() != model.panelQuery.id {
		return false
	}
	if result.Status() == protocol.CommandStatusRejected {
		model.failStatusQuery(result.RequestID())
		return true
	}
	model.statusPanel.phase = statusAccepted
	return true
}

func (model *Model) projectStatusSnapshot(event protocol.Event) {
	payload, err := protocol.DecodeStatusSnapshot(event)
	model.panelQuery.clear()
	if err != nil {
		model.statusPanel.phase = statusFailed
		return
	}
	model.statusPanel.phase, model.statusPanel.snapshot = statusReady, &payload
	model.statusPanel.resize(model.version, model.scope, model.widthOrDefault(), model.heightOrDefault())
}

func (model *Model) closeStatusPanel() {
	if model.statusPanel.phase == statusClosed {
		return
	}
	if model.history.reading.detached {
		model.history.reading.anchor = model.statusPanel.anchor
		model.history.reading.restore(model.history.reading.anchors)
	}
	model.statusPanel = sessionStatusPanel{}
	model.panelQuery.clear()
}

func (model Model) statusCanCancel() bool {
	return model.turnStop == nil && model.compaction.stop == nil && model.hasActiveOperation()
}

func (model Model) handleStatusKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Paste || key.Alt {
		return model, nil
	}
	if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
		model.closeStatusPanel()
		// 只取消此刻已发布的操作。无目标时不能触发退出或延迟中断。
		if key.Type == tea.KeyCtrlC && model.statusCanCancel() {
			return model.handleCancelKey()
		}
		return model, nil
	}
	model.statusPanel.navigate(key, model.statusPanel.bodyRows(model.heightOrDefault()))
	return model, nil
}
func (panel *sessionStatusPanel) navigate(key tea.KeyMsg, step int) {
	page := panel.page
	offset := panel.scroll[page]

	limit := max(0, len(panel.rows[page])-step)
	switch key.Type {
	case tea.KeyTab, tea.KeyShiftTab, tea.KeyLeft, tea.KeyRight:
		if !panel.modelOnly {
			panel.page = (page + 1) % statusPageCount
		}
	case tea.KeyUp:
		offset--
	case tea.KeyDown:
		offset++
	case tea.KeyPgUp:
		offset -= step
	case tea.KeyPgDown:
		offset += step
	case tea.KeyHome:
		offset = 0
	case tea.KeyEnd:
		offset = limit
	}
	panel.scroll[page] = min(limit, max(0, offset))

}
