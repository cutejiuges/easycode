package tui

import (
	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func (m Model) agentShortcut(layout chatAuxiliaryLayout) (protocol.BackgroundTarget, string) {
	v := &m.background
	a := v.update.Current
	var none protocol.BackgroundTarget
	c := m.editor.composer
	if !v.accepted || v.pending != "" || a == nil || a.Phase != protocol.BackgroundAgentOffered || m.commands.blurred || m.turnStop != nil || m.focus() != focusComposer || !m.chatComposerEditable() || m.handoffIntent != nil || m.workMode.pending != nil || m.activeTurnScope != m.scope || a.Target.Turn != m.activeTurnID || m.mouseSupported && !m.mouseEnabled || c.text != "" || c.history.browsing || m.history.folds.selected != (foldKey{}) {
		return none, ""
	}
	if shell := m.commands.update.Current; shell != nil && shell.Phase == protocol.ShellOffered {
		return none, ""
	}
	t := a.Target
	live := m.history.toolActivities[t.Invocation]
	if live.agent == nil || live.agent.target.Child != t.Child || live.agent.request != "" || live.activity.Status != "running" || m.history.toolClosed[t.Invocation] {
		return none, ""
	}
	row := m.history.transcript[m.history.toolItems[t.Invocation]]
	if !row.agentStop.eligible() {
		return none, ""
	}
	hint := "Ctrl+B to run in background"
	if v.tmux {
		hint = "Ctrl+B Ctrl+B to background (tmux default)"
	}
	if ansi.StringWidth(hint) > m.width {
		return none, ""
	}
	for _, region := range m.visibleFolds(layout) {
		if region.key.call == t.Invocation {
			start, end := m.history.reading.visibleRange(len(m.history.markdown.lines), layout.transcriptRows)
			if region.first >= start && region.first < end {
				return t, hint
			}
		}
	}
	return none, ""
}

func (v *backgroundPanel) activity() *protocol.BackgroundAgentActivity {
	a := v.update.Current
	if a == nil || v.uncertain {
		return nil
	}
	if a.Phase == protocol.BackgroundAgentOffered {
		if v.pending == "" {
			return nil
		}
		moving := *a
		moving.Phase = protocol.BackgroundAgentTransferring
		return &moving
	}
	return a
}

func agentPhase(a *protocol.BackgroundAgentActivity) string {
	switch a.Phase {
	case protocol.BackgroundAgentTransferring:
		return "Moving to background…"
	case protocol.BackgroundAgentRunning:
		return "Running in background"
	case protocol.BackgroundAgentStopping:
		return "Stop requested"
	case protocol.BackgroundAgentDraining:
		return "Finishing"
	case protocol.BackgroundAgentSaving:
		return "Saving"
	case protocol.BackgroundAgentPending:
		if a.Limited {
			return "Pending · context limit · try /compact"
		}
		return "Pending delivery"
	}
	return ""
}

func agentConclusion(p *protocol.AgentHistory) string {
	return agentOutcome(protocol.ToolActivityPayload{Status: p.Status, Code: p.Code, Truncated: p.Truncated, AgentStats: p.Stats}, "")
}

func (row transcriptMessage) agentPresentation(a protocol.ToolActivityPayload) (string, string, protocol.ToolActivityPayload) {
	p := row.notes.Agent
	if p != nil && p.Finished != 0 {
		delivery := "Pending delivery"
		switch {
		case p.Delivered != 0:
			delivery = "Added to context"
		case p.HistoryOnly:
			delivery = "History only"
		case row.background != nil && row.background.Limited:
			delivery = "Pending · context limit"
		}
		a.AgentStats = p.Stats
		return domain.AgentReference(p.Started) + " " + a.Target, agentConclusion(p) + " · " + delivery, a
	}
	if bg := row.background; bg != nil {
		if bg.Stats != nil {
			a.AgentStats = bg.Stats
		}
		return domain.AgentReference(bg.Target.Started) + " " + a.Target, agentPhase(bg), a
	}
	if p != nil {
		return domain.AgentReference(p.Started) + " " + a.Target, "Handoff receipt", a
	}
	return agentLabel(a.Target, row.agentNumber), row.agentOutcome(a), a
}

func (m Model) backgroundLine(width int) (string, *agentNotice) {
	v := &m.background
	a := v.activity()
	if a != nil && a.Waiting {
		action := "inspect"
		if a.Phase == protocol.BackgroundAgentRunning && v.pending == "" {
			action += " or stop"
		}
		return truncateRunes("Waiting for "+domain.AgentReference(a.Target.Started)+" · Ctrl+O to "+action, width), nil
	}
	if v.notice != nil && !m.commands.blurred && m.focus() == focusComposer && m.help.surface != helpShortcuts && m.editor.candidateRows() == 0 {
		if ansi.StringWidth(v.notice.line) <= width {
			return v.notice.line, v.notice
		}
	}
	if v.failed {
		return truncateRunes("Agent history unavailable · Ctrl+O", width), nil
	}
	if v.feedback != "" {
		return truncateRunes(v.feedback, width), nil
	}
	if a != nil {
		return truncateRunes(domain.AgentReference(a.Target.Started)+" · Ctrl+O · "+agentPhase(a), width), nil
	}
	return "", nil
}
