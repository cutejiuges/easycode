package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func hookPurpose(event domain.HookEvent) string {
	switch event {
	case domain.HookPreToolUse:
		return "Check proposed tool input"
	case domain.HookPostToolUse:
		return "Inspect a successful tool result"
	case domain.HookPostToolUseFailure:
		return "Inspect a failed tool attempt"
	case domain.HookStop:
		return "Review the saved answer"
	case domain.HookPreCompact:
		return "Before the summary request"
	case domain.HookPostCompact:
		return "After compaction is saved"
	case domain.HookSessionStart:
		return "Open, resume or compact"
	case domain.HookUserPromptSubmit:
		return "Review a submitted prompt"
	case domain.HookPermissionRequest:
		return "Inspect a pending approval"
	case domain.HookSessionEnd:
		return "Session teardown"
	case domain.HookNotification:
		return "Waiting for your attention"
	case domain.HookStopFailure:
		return "Provider or stream failure"
	case domain.HookInterrupt:
		return "An interrupted turn"
	case domain.HookPreModelRequest:
		return "Before a provider request"
	case domain.HookPostModelRequest:
		return "After a provider request"
	}
	return ""
}

func hookMode(r domain.HookReference) string {
	if r.Async {
		return "async"
	}
	return "sync"
}

func hookDisclosure(d domain.HookDeclaration) []string {
	r := d.Reference
	var lines []string
	switch r.Event {
	case domain.HookPreToolUse:
		if r.Async {
			lines = []string{"Reads the original proposed tool input only. Later changes are not included."}
		} else {
			lines = []string{"Reads the proposed tool input. May replace complete tool parameters before ordinary permission.", "Changed candidates and execution facts are saved in Session. The effective input is disclosed with an admitted result.", "May deny, advise or require human review. Approval is separate."}
		}
	case domain.HookPostToolUse:
		lines = []string{"Runs only after the tool succeeds. Reads effective parameters and success metadata."}
	case domain.HookPostToolUseFailure:
		lines = []string{"Reads effective parameters and the failure code, including launch failures after admission. Normal nonzero command exits use PostToolUse."}
	case domain.HookStop:
		lines = []string{"Reads the saved answer before completion. Earlier tool effects are not undone."}
		if !r.Async {
			lines = append(lines, "May block completion. Authorized feedback can continue the turn.")
		}
	case domain.HookSessionStart:
		lines = []string{sessionStartHookTiming(d.Scope), "Reads the session source and activation or checkpoint metadata."}
		if !r.Async {
			return append(lines, sessionStartHookDisclosure(d)...)
		}
	case domain.HookUserPromptSubmit:
		if !r.Async {
			lines = promptSubmitHookDisclosure()
			if r.Feedback == domain.HookFeedbackModel {
				lines[len(lines)-1] = "This check can return a prompt for editing. Accepted additionalContext accompanies the prompt."
			}
		} else {
			lines = []string{"Reads the submitted text, including approved implementation text."}
		}
	case domain.HookPreCompact, domain.HookPostCompact:
		if r.Event == domain.HookPreCompact && r.Async {
			lines = []string{"Observes the summary window only. A missed slot is skipped."}
			if d.Scope.MatchesCompaction(domain.CompactionManual) {
				lines = append(lines, "Manual runs receive /compact instructions on stdin.")
			}
		} else {
			lines = compactionHookDisclosure(d, d.Scope.MatchesCompaction(domain.CompactionManual))
		}
	case domain.HookPermissionRequest:
		lines = []string{"Receives final tool input and the exact approval candidate, including file content or a diff for file changes."}
		if !r.Async {
			lines = append(lines, "Can deny or advise. Trust alone does not approve tools. Commands always require human review.")
		}
	case domain.HookSessionEnd:
		lines = []string{"Reads the reason for leaving this session. Cleanup has a shared deadline."}
	case domain.HookNotification:
		lines = []string{"Receives the reason for waiting. No prompt, question or command text."}
	case domain.HookStopFailure:
		lines = []string{"Receives the provider or stream failure category without raw error text."}
	case domain.HookInterrupt:
		lines = []string{"Receives the accepted interruption kind and turn identity."}
	case domain.HookPreModelRequest, domain.HookPostModelRequest:
		lines = []string{"Receives request metadata only. Prompt, response, headers and credentials are excluded."}
	}
	if r.Event.Observer() {
		lines = append(lines, "Observation only. Status stays in this instance and is not restored.")
	}
	if r.Async {
		lines = append(lines, "Runs in the background after pre-approval. Cannot change or block this operation.")
	}
	if r.Feedback == domain.HookFeedbackModel && r.Event != domain.HookPreCompact {
		if r.Event == domain.HookPreToolUse && !r.Async {
			lines = append(lines, "Accepted context is saved and sent with the tool output only after admission and a definite result.")
		} else if r.Async {
			lines = append(lines, "Accepted additionalContext can be sent at a later model boundary and saved in Session. It cannot wake an idle session.")
		} else {
			lines = append(lines, "Accepted feedback is sent to the provider and saved in Session.")
		}
	}
	return lines
}

func hookDescription(e domain.HookListEntry, delegating bool) []string {
	d, r := e.Declaration, e.Declaration.Reference
	lines := []string{fmt.Sprintf("Source: %s · %s [%s]", r.SourceID(), r.ID, e.State), fmt.Sprintf("%s · %s · timeout %ds · feedback: %s", r.Event, hookMode(r), r.TimeoutSeconds, r.Feedback), hookScopeLabel(d)}
	if delegating || e.Delegated {
		lines = append(lines, "Delegated file approval · one final candidate per call. No lasting tool grant.", "Inline command only. Reads protected system files and stdin. No workspace, plugin or user scripts, writes or network.")
	} else {
		lines = append(lines, "Workspace: . · read-only · network denied", "Workspace scripts can change after review.")
	}
	lines = append(lines, hookDisclosure(d)...)
	if r.Async || r.Event.Observer() {
		lines = append(lines, "Requires advance review in /hooks. Missed events are never replayed.")
	}
	return append(lines, "Command:", d.Command)
}

func (m Model) hookDetailLines() []string {
	b := m.hooks
	e := b.entries[b.selected]
	r := e.Declaration.Reference
	w := m.widthOrDefault()
	var lines []string
	if b.notice != "" {
		lines = append(lines, b.notice)
	} else if b.pending != "" {
		lines = append(lines, "Waiting for confirmation · Esc: cancel")
	}
	if e.State == "invalid" || e.State == "unsupported" {
		return hookLines(append(lines, "Hook configuration · Esc: back", "Source: "+r.SourceID(), "Unavailable: "+string(e.Code), "Repair this source or its execution environment. Press R to reload when idle."), w)
	}
	if b.activity {
		a := e.Activity
		lines = append(lines, "Latest run · Esc: back", r.SourceID()+" · "+r.ID)
		if a.Phase == "" {
			lines = append(lines, "No recorded activity in this instance.")
		} else {
			lines = append(lines, "State: "+a.Phase)
			switch a.Phase {
			case "pending":
				lines = append(lines, "Waiting for a model boundary. No request starts while idle.")
			case "delivered":
				lines = append(lines, "Context committed to native history. Provider receipt is not confirmed.")
			case "invalidated":
				lines = append(lines, "The result can no longer be delivered.")
			case "queued":
				lines = append(lines, "Waiting for an execution slot.")
			case "skipped":
				lines = append(lines, "The command did not run.")
			}
			if a.Code != "" {
				lines = append(lines, "Result: "+string(a.Code))
			}
			if a.RunID != "" && a.Phase != "skipped" && a.Phase != "queued" {
				lines = append(lines, "Run: "+a.RunID)
			}
			if a.Target != "" {
				lines = append(lines, "Target: "+a.Target)
			}
			if a.Detail != "" {
				lines = append(lines, a.Detail)
			}
			if r.Async {
				lines = append(lines, "Input was frozen at the trigger. Workspace files may have changed since then.")
			}
			if r.Event.Observer() {
				lines = append(lines, "This observation is not saved or restored.")
			}
		}
		return hookLines(lines, w)
	}
	header := "Hook details · Enter: latest run · Esc: back"
	controls := "Read only while busy"
	switch {
	case b.pending != "":
		controls = ""
	case !m.canReviewHook():
		controls = "Resize to manage"
	case !m.hooksBusy():
		controls = "R: reload"
		if e.State == "disabled" {
			controls += " · d: restore"
		} else {
			controls += " · r: reset trust · d: disable"
			if e.State != "denied" {
				controls += " · v: review"
			}
			if e.Delegated {
				controls += " · a: revoke"
			} else if e.Declaration.Delegatable && e.State == "trusted" {
				controls += " · a: delegate"
			}
		}
	}
	lines = append(lines, header)
	if controls != "" {
		lines = append(lines, controls)
	}
	if e.State == "denied" {
		lines = append(lines, "Reset this refusal before reviewing again.")
	}
	if e.Activity.Phase != "" {
		lines = append(lines, "Last run: "+e.Activity.Phase)
	}
	return hookLines(append(lines, hookDescription(e, false)...), w)
}

func (b hookBrowser) options() []string {
	switch b.action {
	case protocol.HookReviewTrust:
		return []string{"Cancel", "Trust this session", "Deny"}
	case protocol.HookDelegate:
		return []string{"Cancel", "Delegate file approval"}
	case protocol.HookRevoke:
		return []string{"Cancel", "Revoke delegation"}
	case protocol.HookDisable:
		return []string{"Cancel", "Disable for this session"}
	case protocol.HookEnable:
		return []string{"Cancel", "Restore untrusted"}
	case protocol.HookReload:
		return []string{"Cancel", "Reload hooks"}
	}
	return nil
}

func (m Model) hookConfirmationLines() []string {
	b := m.hooks
	if b.action == protocol.HookReload {
		return hookLines([]string{"Reload hook declarations?", "Re-read user, project and previously selected native plugin hook files. Skills stay unchanged.", "Changed sources lose trust, refusals, delegation, disabled state and undelivered feedback. A failed reload keeps the current configuration."}, m.widthOrDefault())
	}
	header := "Review only · No current call or input. No command will run now."
	switch b.action {
	case protocol.HookDisable:
		header = "Skip this check for the rest of this session, even when it would block an action? Its decision, delegation and pending feedback will be cleared."
	case protocol.HookEnable:
		header = "Restore this check? It will require review again."
	case protocol.HookDelegate:
		header = "Allow this trusted command to approve matching file changes without a human prompt?"
	case protocol.HookRevoke:
		header = "Revoke file approval? Ordinary trust will remain."
	}
	return hookLines(append([]string{header}, hookDescription(b.entries[b.selected], b.action == protocol.HookDelegate)...), m.widthOrDefault())
}

func (m Model) renderHookConfirmation() string {
	if !m.canReviewHook() {
		return hookPanel([]string{"Resize to review.", "Esc: cancel"}, m.widthOrDefault(), m.heightOrDefault(), 0)
	}
	footer := m.hookConfirmationFooter()
	return hookWindow(m.hookConfirmationLines(), m.hooks.reviewScroll, m.heightOrDefault()-len(footer)) + "\n" + strings.Join(footer, "\n")
}

func (m Model) hookConfirmationFooter() []string {
	b, w := m.hooks, m.widthOrDefault()
	options := b.options()
	if w < 48 {
		label := fmt.Sprintf("> %s (%d/%d)", options[b.choice], b.choice+1, len(options))
		return hookLines([]string{"Tab:pick PgDn:scroll", label}, w)
	}
	options[b.choice] = "[" + options[b.choice] + "]"
	return []string{"Tab: choose · PgUp/PgDn: scroll · Esc: cancel", strings.Join(options, " · ")}
}

func (m Model) handleHookConfirmation(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if !m.canReviewHook() || m.hooksBusy() {
		return m, nil
	}
	b := &m.hooks
	n := len(b.options())
	switch key.Type {
	case tea.KeyUp, tea.KeyLeft, tea.KeyShiftTab:
		b.choice = (b.choice + n - 1) % n
	case tea.KeyDown, tea.KeyRight, tea.KeyTab:
		b.choice = (b.choice + 1) % n
	case tea.KeyPgDown, tea.KeyPgUp:
		b.reviewScroll = scrollHookPage(key.Type, b.reviewScroll, len(m.hookConfirmationLines()), m.heightOrDefault()-len(m.hookConfirmationFooter()))
	case tea.KeyEnter:
		action := b.action
		if b.choice == 0 {
			b.clearConfirmation()
			return m, nil
		}
		if action == protocol.HookReviewTrust && b.choice == 2 {
			action = protocol.HookReviewDeny
		}
		return m.submitHookAction(action)
	}
	return m, nil
}

func (m Model) submitHookAction(action protocol.HookAction) (tea.Model, tea.Cmd) {
	b := &m.hooks
	host, ok := m.session.(hookManager)
	if !ok {
		return m, nil
	}
	control := protocol.HookControl{Expected: b.version, Action: action}
	if action != protocol.HookReload {
		control.Reference = b.entries[b.selected].Declaration.Reference
	}
	b.serial++
	command, err := protocol.NewManageHooksCommand(protocol.RequestID(fmt.Sprintf("hooks-%d", b.serial)), control)
	if err != nil {
		b.notice = "Selection expired. Reopen /hooks."
		return m, nil
	}
	handle := &operationHandle{}
	b.clearConfirmation()
	b.pending, b.cancel, b.notice = command.RequestID(), handle.revoke, ""
	b.scroll = 0
	failed := protocol.HookReceipt{RequestID: command.RequestID(), Expected: b.version}
	return m, m.operation(handle, func(ctx context.Context) tea.Msg {
		receipt, err := host.ManageHooks(ctx, command)
		return hookResultMsg{receipt, action, err}
	}, hookResultMsg{failed, action, context.Canceled})
}

func (m Model) receiveHookResult(msg hookResultMsg) (tea.Model, tea.Cmd) {
	b := &m.hooks
	if !b.open || b.pending == "" || msg.receipt.RequestID != b.pending || msg.receipt.Expected != b.version {
		return m, nil
	}
	b.pending, b.cancel = "", nil
	if msg.err != nil {
		b.notice = "No changes applied. " + safeErrorSummary(msg.err)
	} else {
		b.notice = "Updated for this session."
		if msg.action == protocol.HookReload {
			b.notice = "Hooks reloaded."
		}
	}
	if len(msg.receipt.Sources) > 0 {
		b.notice += " Sources: " + strings.Join(msg.receipt.Sources, ", ")
	}
	b.install(m.session.(hookManager).HookView())
	m.updatePluginHooks()
	return m, nil
}
