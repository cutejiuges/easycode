package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

const modelCommandName = "model"

// mountedProfile 只描述当前挂载的选择，不持有候选或连接配置。
type mountedProfile struct {
	name, source, wire string
	explicit           bool
}

func (p mountedProfile) label() string {
	if p.name == "" {
		return "Single target"
	}
	return p.name + " (" + p.source + ")"
}

func (c PickerConfig) mounted() mountedProfile {
	return mountedProfile{name: c.Profile, source: c.ProfileSource, wire: c.Wire, explicit: c.ExplicitConfig}
}

// submitModel 用可见补全的首词和原参数分派。提交或取消前不改写草稿。
func (m Model) submitModel(argument string) (tea.Model, tea.Cmd) {
	m.editor.completion.suppress(completionCancelled)
	m.editor.suppressFiles(completionCancelled)
	name := strings.TrimSpace(argument)
	if name != "current" && m.handoffBusy() || !m.chatComposerEditable() {
		m.errorSummary = "session_busy: finish the current work or handle pending inputs, then retry"
		return m, nil
	}
	if name == "current" || name == m.profile.name {
		return m.openStatusPanel("/" + modelCommandName)
	}
	if !m.handoffEnabled || m.profile.name == "" {
		m.errorSummary = "invalid_command: use /model current or select a configured profile"
		return m, nil
	}
	m.handoffIntent = &chatHandoffIntent{source: m.history.browser.thread, operation: PickerSelectModel, profile: name, draft: m.editor.composer}
	return m, nil
}
