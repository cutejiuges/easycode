package tui

import (
	"context"
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type hookSession interface {
	HookEntries() []domain.HookListEntry
	ResolveHookTrust(context.Context, domain.TurnID, protocol.HookTrustRequestedPayload, protocol.HookTrustDecision) error
}
type hookTrustOverlay struct {
	request          protocol.HookTrustRequestedPayload
	turn             domain.TurnID
	trust, submitted bool
	scroll           int
}
type hookTrustFailedMsg struct {
	request string
	turn    domain.TurnID
	target  domain.HookTarget
	err     error
}

// WithHooks 接收已完成来源读取的快照，不在构造或 View 执行 I/O。
func (m Model) WithHooks(entries []domain.HookListEntry) Model {
	m.hooks.entries = append([]domain.HookListEntry(nil), entries...)
	m.updatePluginHooks()
	return m
}
func hookPanel(lines []string, width, height, scroll int) string {
	return hookWindow(hookLines(lines, width), scroll, max(1, height))
}
func (m Model) handleHookTrustKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Paste {
		return m, nil
	}
	if key.Type == tea.KeyCtrlC {
		if _, _, ok := m.hookTrust.request.Target.Compaction(); ok {
			return m.requestCompactionCancellation()
		}
		return m.requestTurnCancellation(m.hookTrust.turn)
	}
	if m.hookTrust.submitted || m.compaction.cancelling || m.cancelling || (m.hookReviewUnavailable() && key.Type != tea.KeyEsc) {
		return m, nil
	}
	switch key.Type {
	case tea.KeyTab, tea.KeyLeft, tea.KeyRight:
		m.hookTrust.trust = !m.hookTrust.trust
	case tea.KeyUp:
		m.hookTrust.trust = true
	case tea.KeyDown:
		m.hookTrust.trust = false
	case tea.KeyPgUp, tea.KeyPgDown:
		m.hookTrust.scroll = scrollHookPage(key.Type, m.hookTrust.scroll, len(m.hookTrustLines()), m.heightOrDefault()-3)
	case tea.KeyEsc:
		m.hookTrust.trust = false
		return m, m.submitHookTrust()
	case tea.KeyEnter:
		return m, m.submitHookTrust()
	}
	return m, nil
}
func (m *Model) submitHookTrust() tea.Cmd {
	o := m.hookTrust
	target, ok := m.session.(hookSession)
	if o == nil || !ok {
		m.errorSummary = "hook_trust_unavailable: interactive trust is unavailable"
		return nil
	}
	decision := protocol.HookTrustDeny
	if o.trust {
		decision = protocol.HookTrustSession
	}
	request, turn := o.request, o.turn
	o.submitted = true
	return func() tea.Msg {
		err := target.ResolveHookTrust(context.Background(), turn, request, decision)
		if err != nil {
			return hookTrustFailedMsg{request: request.RequestID, turn: turn, target: request.Target, err: err}
		}
		return nil
	}
}
func (m Model) renderHookTrust() string {
	o := m.hookTrust
	if m.compaction.cancelling {
		return hookPanel([]string{m.compactionStatus}, m.widthOrDefault(), m.heightOrDefault(), 0)
	}
	if m.cancelling {
		return hookPanel([]string{"Cancelling — waiting for cleanup"}, m.widthOrDefault(), m.heightOrDefault(), 0)
	}
	if m.hookReviewUnavailable() {
		return hookPanel([]string{"Hook approval disabled: resize terminal to review.", "Esc: deny."}, m.widthOrDefault(), m.heightOrDefault(), 0)
	}
	w, h := m.widthOrDefault(), m.heightOrDefault()
	label, help := "Trust for this session", "PgUp/PgDn: full command · Tab/↑/↓: choose · Esc: deny"
	if w < 54 {
		help = "Tab:pick PgDn:scroll"
	}
	if w < len(label)+2 {
		label = "Trust this session"
	}
	trust, deny := "  "+label, "> Deny"
	if o.trust {
		trust, deny = "> "+label, "  Deny"
	}
	return hookWindow(m.hookTrustLines(), o.scroll, h-3) + "\n" + help + "\n" + trust + "\n" + deny
}

func (m Model) hookTrustLines() []string {
	o := m.hookTrust
	d := o.request.Declaration
	heading := "Trust this hook?"
	scope := hookScopeLabel(d)
	switch {
	case d.Reference.Event == domain.HookUserPromptSubmit:
		heading = "Trust this UserPromptSubmit hook?"
	case d.Reference.Event == domain.HookSessionStart:
		target, _ := o.request.Target.SessionStart()
		heading = "Trust this SessionStart hook?"
		trigger := "Triggered by: " + string(target.Source)
		if target.Source == domain.SessionStartCompact {
			heading = "Conversation compacted · trust this SessionStart hook?"
			trigger += " (" + string(target.Scope.Trigger) + ")"
		}
		scope = trigger + " · " + scope
	case d.Reference.Event == domain.HookPreCompact || d.Reference.Event == domain.HookPostCompact:
		_, target, _ := o.request.Target.Compaction()
		if d.Reference.Event == domain.HookPostCompact {
			heading = "Conversation compacted · trust this hook?"
		}
		scope = string(d.Reference.Event) + ": " + string(target.Trigger) + " · " + scope
	case d.Reference.Event.Tool():
		_, cap, _ := o.request.Target.ToolCall()
		scope = string(d.Reference.Event) + ": " + string(cap) + " · " + scope
	case d.Reference.Event == domain.HookStop:
		target, _ := o.request.Target.AssistantSample()
		scope = fmt.Sprintf("%s · answer %d", scope, target.SampleIndex+1)
	}
	r := d.Reference
	lines := []string{heading, scope, fmt.Sprintf("Source: %s · %s", r.SourceID(), r.ID), fmt.Sprintf("Feedback: %s · Timeout: %d seconds", r.Feedback, r.TimeoutSeconds), "Workspace: . · read-only · network denied", "Workspace scripts can change after review."}
	if r.Event.Tool() {
		lines = append(lines, "This does not approve the model's tool call.")
	}
	lines = append(lines, hookDisclosure(d)...)
	lines = append(lines, "Command:", d.Command)
	if o.submitted {
		lines = append(lines, "Waiting for confirmation")
	}
	return hookLines(lines, m.widthOrDefault())
}

func (m Model) hookReviewUnavailable() bool {
	return !m.canReviewHook()
}

func sessionStartHookTiming(scope domain.HookScope) string {
	switch scope.String() {
	case string(domain.SessionStartStartup):
		return "Runs during the first prompt in a new session."
	case string(domain.SessionStartResume):
		return "Runs during the first prompt after resuming."
	case string(domain.SessionStartCompact):
		return "Runs after compaction is saved and PostCompact checks settle."
	default:
		return "Runs during the first prompt after opening or resuming, and after successful compaction."
	}
}

func sessionStartHookDisclosure(d domain.HookDeclaration) []string {
	lines := []string{"This decision covers this declaration on later matching triggers in this session.", "Raw command output is discarded."}
	if d.Reference.Feedback == domain.HookFeedbackModel {
		lines = append(lines, "Accepted additionalContext is saved in Session and included when the active history is sent to the provider.",
			"Later summaries can retain this context.")
	}
	return lines
}

func compactionHookDisclosure(d domain.HookDeclaration, manual bool) []string {
	if d.Reference.Event == domain.HookPostCompact {
		return []string{"Runs after the new context is saved.", "The local script reads the current compaction summary on stdin.", "The exit status reports the check result. Command output is discarded."}
	}
	lines := []string{"Runs before the summary request and may block this compaction."}
	if manual {
		lines = append(lines, "The script reads the original /compact instructions on stdin.")
	}
	if d.Reference.Feedback == domain.HookFeedbackModel {
		lines = append(lines, "Accepted summary instructions go to the provider; the generated summary may retain them.")
	}
	return lines
}
func (m Model) projectHookEvent(e protocol.Event) (tea.Model, tea.Cmd) {
	if e.TurnID != m.activeTurnID {
		return m, nil
	}
	switch e.Kind {
	case protocol.EventStopHookCommitted:
		return m.projectStopHookCommit(e)
	case protocol.EventPostHookCommitted:
		return m.projectPostHookCommit(e)
	case protocol.EventHookTrustRequested:
		if m.cancelling {
			return m, nil
		}
		p, err := protocol.DecodeHookTrustRequested(e)
		if err != nil {
			m.errorSummary = "stream_protocol_error: invalid hook trust request"
			return m, interruptSession(m.session, e.TurnID)
		}
		if p.Declaration.Reference.Event == domain.HookSessionStart &&
			(m.hookTrust != nil || !m.sessionStart.acceptReview(e, p)) {
			return m, nil
		}
		if target, ok := p.Target.UserPromptSubmit(); ok && (m.hookTrust != nil || !m.acceptPromptHookEvent(e, target)) {
			return m, nil
		}
		return m.openHookTrust(e.TurnID, p)
	case protocol.EventHookTrustResolved:
		if m.cancelling {
			return m, nil
		}
		return m.projectHookTrustResolution(e)
	case protocol.EventHookActivity:
		p, err := protocol.DecodeHookActivity(e)
		if err != nil {
			m.errorSummary = "stream_protocol_error: invalid hook activity"
			return m, nil
		}
		if p.Reference.Event == domain.HookSessionStart {
			if !m.cancelling && m.hookTrust == nil && m.sessionStart.acceptActivity(e, p) {
				m.sessionStartStatus = m.sessionStart.status()
			}
			return m, nil
		}
		if target, ok := p.Target.UserPromptSubmit(); ok {
			if m.acceptPromptHookEvent(e, target) {
				m.projectPromptHookActivity(p)
			}
			return m, nil
		}
		if p.Reference.Event == domain.HookStop {
			if m.stopCommit == nil || m.stopCommit.Target != p.Target || m.stopCommit.PlanDigest != p.PlanDigest {
				return m, nil
			}
			return m, nil
		}
		if p.Reference.Event == domain.HookPreToolUse {
			if m.toolClosed[p.InvocationID()] {
				return m, nil
			}
			return m.projectPreInput(p)
		}
		index, ok := m.toolItems[p.InvocationID()]
		if !ok || index >= len(m.transcript) {
			return m, nil
		}
		if m.toolClosed[p.InvocationID()] && p.Reference.Event == domain.HookPreToolUse {
			return m, nil
		}
		if p.State == "checking" && m.toolClosed[p.InvocationID()] {
			post, ok := m.postHooks[p.InvocationID()]
			if !ok || post.Phase != protocol.PostHookStarted {
				return m, nil
			}
		}
		if p.Reference.Event.Post() {
			post, exists := m.postHooks[p.InvocationID()]
			if !exists || post.PlanDigest != p.PlanDigest {
				return m, nil
			}
			if !m.toolClosed[p.InvocationID()] {
				return m, nil
			}
			activity := m.transcript[index].activity
			if activity == nil {
				return m, nil
			}
			if p.Reference.Event == domain.HookPostToolUse && activity.Status != "success" || p.Reference.Event == domain.HookPostToolUseFailure && activity.Status != "error" && activity.Status != "conflict" {
				return m, nil
			}
		}
		m.transcript[index].hook = &p
	}
	return m, nil
}

func (m Model) openHookTrust(turn domain.TurnID, request protocol.HookTrustRequestedPayload) (tea.Model, tea.Cmd) {
	if m.approval != nil || m.question != nil || m.hookTrust != nil {
		m.errorSummary = "stream_protocol_error: overlapping hook trust request"
		if _, _, ok := request.Target.Compaction(); ok {
			return m.requestCompactionCancellation()
		}
		return m, interruptSession(m.session, turn)
	}
	m.clearEffortFeedback()
	m.hookTrust = &hookTrustOverlay{request: request, turn: turn}
	return m, nil
}

func (m Model) projectHookTrustResolution(event protocol.Event) (tea.Model, tea.Cmd) {
	p, err := protocol.DecodeHookTrustResolved(event)
	if err != nil {
		m.errorSummary = "stream_protocol_error: invalid hook trust resolution"
		return m, nil
	}
	if m.hookTrust == nil || p.RequestID != m.hookTrust.request.RequestID || p.Target != m.hookTrust.request.Target || p.PlanDigest != m.hookTrust.request.PlanDigest || p.Reference != m.hookTrust.request.Declaration.Reference {
		return m, nil
	}
	if target, ok := p.Target.UserPromptSubmit(); ok && !m.acceptPromptHookEvent(event, target) {
		return m, nil
	}
	if target, ok := p.Target.SessionStart(); ok {
		view := m.sessionStart
		if target.Source == domain.SessionStartCompact {
			view = m.compaction.sessionStart
		}
		if !view.matches(event, target, p.PlanDigest) {
			return m, nil
		}
	}
	m.hookTrust = nil
	for i := range m.hooks.entries {
		if m.hooks.entries[i].Declaration.Reference == p.Reference {
			m.hooks.entries[i].State = "denied"
			if p.Decision == protocol.HookTrustSession {
				m.hooks.entries[i].State = "trusted"
			}
		}
	}
	return m, nil
}

func hookScopeLabel(d domain.HookDeclaration) string {
	switch d.Reference.Event {
	case domain.HookStop:
		return "Scope: Turn completion"
	case domain.HookUserPromptSubmit:
		return "Scope: Each submitted prompt"
	}
	label := "Matcher: " + d.Scope.String()
	if d.Scope.String() != "*" {
		return label
	}
	switch d.Reference.Event {
	case domain.HookSessionStart:
		return label + " (startup, resume, compact)"
	case domain.HookPreCompact, domain.HookPostCompact:
		return label + " (manual, auto)"
	case domain.HookInterrupt:
		return label + " (interrupt, stop_turn)"
	case domain.HookSessionEnd:
		return label + " (exit, shutdown, resume, branch, clear)"
	case domain.HookNotification:
		return label + " (permission_prompt, question_prompt, idle_prompt)"
	case domain.HookStopFailure:
		return label + " (provider_error, stream_error)"
	case domain.HookPreModelRequest, domain.HookPostModelRequest:
		return label + " (sampling, compaction)"
	}
	return label
}
