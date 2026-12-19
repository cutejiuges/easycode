package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type hookEntrySource interface {
	HookEntries() []domain.HookListEntry
}

type hookManager interface {
	HookView() protocol.HookView
	ManageHooks(context.Context, protocol.Command) (protocol.HookReceipt, error)
}

// hookRequest 只保留提交时构造的命令和原有撤销句柄。
type hookRequest struct {
	command protocol.Command
	handle  operationHandle
}

type hookRefreshMsg struct{ epoch uint64 }
type hookResultMsg struct {
	receipt protocol.HookReceipt
	err     error
}

func (m *Model) updatePluginHooks() {
	if len(m.directory.plugins.entries) != 0 {
		m.directory.plugins.updateHookCounts(m.hooks.pluginCounts())
	}
}

func (m Model) openHooks(plugin string) (tea.Model, tea.Cmd) {
	host, _ := m.session.(hookManager)
	static, _ := m.session.(hookEntrySource)
	updated, tick := m.hooks.begin(plugin, host, static)
	if updated {
		m.updatePluginHooks()
	}
	return m, tick
}

func (m Model) refreshHooks(msg hookRefreshMsg) (tea.Model, tea.Cmd) {
	host, _ := m.session.(hookManager)
	updated, tick := m.hooks.refresh(msg.epoch, host)
	if updated {
		m.updatePluginHooks()
	}
	return m, tick
}

func (m Model) hookLayout() hookLayout {
	_, managed := m.session.(hookManager)
	return hookLayout{
		width: m.widthOrDefault(), height: m.heightOrDefault(),
		managed: managed,
		blocked: m.controlBusy() || m.queue.blocksHookManagement(),
	}
}

func (m Model) handleHooksKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	result := m.hooks.handleKey(key, m.hookLayout())
	if result.plugin != "" {
		m.directory.returnFromHooks(result.plugin, m.hooks.pluginEvents(result.plugin))
	}
	if result.stop && m.hasActiveOperation() {
		return m.handleCancelKey()
	}
	if result.request == nil {
		return m, nil
	}
	host := m.session.(hookManager)
	command := result.request.command
	failed := protocol.HookReceipt{RequestID: command.RequestID(), Expected: command.HookControl().Expected}
	return m, m.operation(&result.request.handle, func(ctx context.Context) tea.Msg {
		receipt, err := host.ManageHooks(ctx, command)
		return hookResultMsg{receipt, err}
	}, hookResultMsg{failed, context.Canceled})
}

func (m Model) receiveHookResult(msg hookResultMsg) (tea.Model, tea.Cmd) {
	if m.hooks.settle(msg) && m.hooks.install(m.session.(hookManager).HookView()) {
		m.updatePluginHooks()
	}
	return m, nil
}
