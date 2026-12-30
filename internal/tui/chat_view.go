package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// View 渲染确定性的聊天投影和已准备的多行输入布局。
func (model Model) View() string {
	view := model.chatView()
	if text := model.noticeText(); text != "" && model.focus() != focusComposer && renderedChatRows(view) < model.heightOrDefault() {
		return ansi.Truncate(text, model.widthOrDefault(), "…") + "\n" + view
	}
	return view
}

func (model Model) chatView() string {
	switch model.focus() {
	case focusClosed:
		return model.renderSessionTitleClosed()
	case focusHandoffNotice:
		return model.modalWorkModeView(pickerWrapped(model.handoffNoticeText(), model.widthOrDefault(), model.heightOrDefault(), model.handoffNoticeScroll))
	case focusQuestion:
		return model.modalWorkModeView(model.renderQuestion())
	case focusHookTrust:
		return model.modalWorkModeView(model.renderHookTrust())
	case focusApproval:
		return model.conversationView()
	case focusPromptSearch:
		return model.promptLayout().view(model.hardwareCaret)
	case focusHelp:
		return model.modalWorkModeView(model.renderHelp())
	case focusCommands:
		return model.renderCommands()
	case focusChanges:
		return model.modalWorkModeView(model.renderChanges())
	case focusWorkspaceDiff:
		return model.renderWorkspaceDiff()
	case focusStatus:
		return model.modalWorkModeView(model.renderStatusPanel())
	case focusMCP:
		return model.modalWorkModeView(model.renderMCP())
	case focusHooks:
		return model.modalWorkModeView(model.hooks.render(model.hookLayout()))
	case focusSkills:
		return model.modalWorkModeView(model.renderSkills())
	case focusCache:
		return model.modalWorkModeView(model.inspection.renderCachePanel(model.widthOrDefault(), model.heightOrDefault()))
	case focusContext:
		return model.modalWorkModeView(model.inspection.renderContextPanel(model.widthOrDefault(), model.heightOrDefault()))
	case focusPlugins:
		return model.modalWorkModeView(model.renderPlugins())
	case focusTasks:
		return model.modalWorkModeView(model.tasks.renderTasksPanel(model.widthOrDefault(), model.heightOrDefault()))
	case focusTranscript:
		frame := model.agentFrame()
		if frame.confirm {
			return model.renderAgentConfirmation()
		}
		return model.modalWorkModeView(model.history.renderTranscriptBrowser(model.widthOrDefault(), model.heightOrDefault(), model.turnStop != nil, frame.selection != (agentSelection{})))
	case focusTitle:
		if model.title.editor != nil {
			return model.modalWorkModeView(model.renderSessionTitleEditor())
		}
	case focusPlanReview:
		return model.renderPlanReview()
	case focusRecalledSend:
		return model.renderRecalledSend()
	}
	return model.conversationView()
}

func (m Model) conversationView() string {
	if m.focus() == focusApproval {
		return strings.Join(m.approvalPanel().lines, "\n")
	}
	w, h := m.widthOrDefault(), m.heightOrDefault()
	a := m.auxiliaryLayout(m.editor.candidateRows())
	lines := append([]string{}, a.header...)
	start, end := m.history.reading.visibleRange(len(m.history.markdown.lines), a.transcriptRows)
	if a.marker >= start && a.marker < end {
		lines = append(lines, m.history.markdown.lines[start:a.marker]...)
		lines = append(lines, "── New since you scrolled ──")
		lines = append(lines, m.history.markdown.lines[a.marker:end]...)
	} else {
		lines = append(lines, m.history.markdown.lines[start:end]...)
	}
	if !m.estimate {
		for len(lines) < a.body.bottom {
			lines = append(lines, "")
		}
	}
	add := func(s string) {
		if s != "" {
			lines = append(lines, strings.Split(strings.TrimSuffix(s, "\n"), "\n")...)
		}
	}
	if a.patchRows > 0 {
		var b strings.Builder
		m.history.patch.preview.render(&b, a.patchRows, m.history.markdown.color)
		add(b.String())
	}
	lines = append(lines, a.notifications...)
	add(a.readingLine)
	add(a.activity)
	lines = append(lines, a.taskLines...)
	add(m.queue.renderInputs(a.inputs, w))
	add(m.editor.completion.view)
	add(m.editor.files.view)
	if a.shortcutRows > 0 {
		lines = append(lines, m.shortcutLines(a.shortcutRows)...)
	}
	color := m.history.markdown.color
	rule := ""
	if a.topRule || a.bottomRule {
		rule = strings.Repeat("-", w)
		if color {
			rule = "\x1b[2m" + strings.Repeat("─", w) + "\x1b[0m"
		}
	}
	if a.topRule {
		add(rule)
	}
	c := m.editor.composer
	c.revealRows(a.editorRows)
	editable := m.chatComposerEditable()
	for i := c.top; i < c.top+a.editorRows; i++ {
		prefix, line := "", c.layout.rows[i].display
		if w >= 4 && h > 1 {
			prefix = "  "
			if i == c.top {
				prefix = "> "
				if color {
					prefix = "\x1b[1;36m❯\x1b[0m "
				}
			}
		}
		if w < 4 || h == 1 {
			line = " "
			if editable {
				line = "|"
			}
		} else if editable && c.rowIndex() == i {
			if c.text == "" && m.editor.candidateRows() == 0 && a.shortcutRows == 0 && w >= 24 && h > 5 {
				line = "Ask EasyCode…"
				if len(m.history.markdown.lines) > 0 || m.hasActiveOperation() {
					line = "Send a follow-up…"
				}
				if color {
					line = "\x1b[2m" + line + "\x1b[0m"
				}
			}
			if !m.hardwareCaret {
				pos := int(c.layout.points[c.pointIndex()].display)
				line = line[:pos] + "|" + line[pos:]
			}
		}
		lines = append(lines, prefix+line)
	}
	if a.bottomRule {
		add(rule)
	}
	add(a.action)
	add(a.status)
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, w, "…")
	}
	return strings.Join(lines, "\n") + "\n"
}

func (model Model) selectionStatus() string {
	if model.selectionNotice == "" {
		return ""
	}
	return ansi.Hardwrap(model.selectionNotice, model.widthOrDefault(), true)
}

func truncateRunes(value string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(value, width, "…")
}
