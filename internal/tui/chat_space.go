package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

const (
	maxCompactChatHeight = 5
	shortcutColumnWidth  = 24
)

func renderedChatRows(value string) int {
	if value == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(value, "\n"), "\n") + 1
}

func (m Model) composerChatRows() int { return m.editor.composer.inputRows() + 2 }

func (m editorState) candidateRows() int { return m.completion.rows + m.files.rows }

func (m Model) shortcutsAvailable() bool {
	_, space := m.chatSpace()
	return m.heightOrDefault() >= 6 && (len(m.queue.inputs) == 0 || m.heightOrDefault() >= 9) && space >= 2 && m.widthOrDefault() >= shortcutColumnWidth && m.editor.composer.text == "" && m.helpEligible()
}

// chatSpace 只扣不可让位的行。候选可用性不依赖上一次选中结果。
func (m Model) chatSpace() (inputLayout, int) {
	h := m.heightOrDefault()
	left := h - 1
	if h >= 3 && m.workModeLabel() != "" {
		left--
	}
	if h > 5 {
		left--
	}
	if m.errorSummary != "" || m.title.status() != "" {
		left--
	}
	q, space := m.queue.layoutInputs(max(0, min(4, left)), m.chatComposerEditable())
	left -= min(4, left) - space
	return q, max(0, left-1)
}

type chatAuxiliaryLayout struct {
	agentOffer                                          protocol.BackgroundTarget
	agentNotice                                         *agentNotice
	offer, commandNotice                                bool
	readingLine                                         string
	latest, question                                    screenArea
	prompt                                              protocol.TranscriptCursor
	marker                                              int
	space                                               int
	transcriptRows, effortRows, shortcutRows, patchRows int
	borrowThinking, shortcutHint                        bool
	inputs                                              inputLayout
	taskLines, header, notifications                    []string
	activity, action, status                            string
	topRule, bottomRule                                 bool
	editorRows, caretX, caretY                          int
	body                                                screenArea
}

func (m Model) feedbackLines() []string {
	w := m.widthOrDefault()
	var lines []string
	add := func(s string) {
		if s != "" {
			lines = append(lines, strings.Split(strings.TrimSuffix(s, "\n"), "\n")...)
		}
	}
	if msg := m.errorSummary; msg != "" {
		code := ""
		if m.failureCode != "" && msg == m.failureCode+": "+m.failureMessage {
			msg, code = m.failureMessage, m.failureCode
		}
		text := strings.Split(ansi.Wrap(safeComposerText(msg), max(1, w-2), ""), "\n")
		for i, s := range text {
			if i >= 5 {
				break
			}
			if i == 0 {
				add("! " + s)
			} else {
				add("  " + s)
			}
		}
		if code != "" && len(text) <= 5 {
			add("  " + code)
		}
	} else {
		add(m.selectionStatus())
	}
	add(m.history.excerptLabel())
	add(m.title.status())
	add(m.promptHookStatus())
	add(m.sessionStartStatus)
	add(m.stopStatus)
	add(m.history.reasoning.notice)
	if s := m.compactionMessage(); s != "" {
		add(ansi.Hardwrap(s, w, true))
	}

	return lines
}

func (m Model) activityLine() string {
	switch {
	case m.turnStop != nil:
		return "Cancelling — waiting for cleanup"
	case m.correctingInput && m.activeTurnID.Valid():
		return "Asking model to correct input…"
	case m.planReview.starting != "":
		return "Starting plan implementation…"
	case m.reasoningStatus() != "":
		color := m.history.markdown.color
		return styled(color, "2;3", roleMarker(color, "?", "∴")+m.reasoningStatus())
	case m.promptHookActivity != nil || m.compactionMessage() != "" || m.errorSummary != "":
		return ""
	case m.activeTurnID.Valid() || m.state == stateStreaming:
		text := "* Working"
		if m.history.markdown.color {
			text = "✳ Working"
		}
		if len(m.history.toolActivities) > 1 {
			text += fmt.Sprintf(" · %d tools", len(m.history.toolActivities))
		}
		if !m.queue.hasQueuedInput() && m.editor.candidateRows() == 0 && m.help.surface != helpShortcuts && m.chatComposerEditable() && m.activeTurnID.Valid() && m.widthOrDefault() >= 32 {
			text += "    Esc interrupt"
		}
		return text
	case m.queue.pending != nil:
		return "Submitting · Esc cancel"
	}
	return ""
}

// auxiliaryLayout 由同一行预算决定可见正文、控件和真实插入位置。
func (m Model) auxiliaryLayout(completionRows int) chatAuxiliaryLayout {
	h, w := m.heightOrDefault(), m.widthOrDefault()
	c := m.editor.composer
	q, space := m.chatSpace()
	a := chatAuxiliaryLayout{space: space, inputs: q, editorRows: 1, shortcutHint: m.shortcutsAvailable()}
	left := h - 1 - q.visible - completionRows
	if q.summary {
		left--
	}
	if left > 0 && m.workModeLabel() != "" {
		a.status = strings.TrimSuffix(m.composerStatusView("", false), "\n")
		left--
	}
	compact := h <= 5 || w < 24
	if !compact && left > 0 {
		left--
		a.action = " "
	}
	if m.help.surface == helpShortcuts && a.shortcutHint {
		a.shortcutRows = min(6, space, max(0, left))
		left -= a.shortcutRows
	}
	if left > 0 && (m.history.reading.detached || m.history.main.move.handle != nil || m.history.reading.notice != "") {
		a.readingLine, a.latest = m.readingControl(w)
		left--
	}
	if left > 0 {
		a.notifications, a.offer, a.commandNotice = m.commandLines(w, left)
		left -= len(a.notifications)
	}
	if left > 0 {
		line, notice := m.backgroundLine(w)
		if line != "" {
			a.notifications = append(a.notifications, line)
			a.agentNotice = notice
			left--
		}
	}
	lines := m.feedbackLines()
	take := min(len(lines), max(0, left))
	if take > 0 {
		a.notifications = append(a.notifications, lines[:take]...)
		left -= take
	}
	if s := m.handoffStatus(); s != "" && left > 0 {
		rows := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
		a.header = append(a.header, rows[:min(left, len(rows))]...)
		left -= len(a.header)
	}
	inlineThinking := m.liveThinking() != nil && !m.history.reading.detached
	if activity := m.activityLine(); activity != "" && left > 0 && !inlineThinking {
		a.activity = activity
		left--
	}
	if left > 0 {
		extra := min(7, len(c.layout.rows)-1, max(0, left-1))
		if w < 4 || h == 1 {
			extra = 0
		}
		a.editorRows += extra
		left -= extra
	}
	if s := m.noticeText(); s != "" && left > 0 {
		a.header = append(a.header, s)
		left--
	}
	if title := m.title.line(); title != "" && left > 0 {
		a.header = append(a.header, strings.TrimSuffix(title, "\n"))
		left--
	}
	if p := m.history.currentPrompt(); p.Cursor.Valid() && left > 1 && !compact && len(a.header) == 0 {
		label := "[Ctrl+↑ question]"
		if w < 44 {
			label = "^↑"
		}
		text := strings.Join(strings.Fields(safeComposerText(p.Text)), " ")
		if strings.TrimSpace(text) == "" {
			text = "Question"
		}
		title := ansi.Truncate(roleMarker(m.history.markdown.color, ">", "›")+text, w-ansi.StringWidth(label)-1, "…") + " " + label
		a.prompt = p.Cursor
		a.question = screenArea{0, len(a.header), ansi.StringWidth(title), len(a.header) + 1}
		a.header = append(a.header, title)
		left--
	}
	if !compact && left > 1 && len(a.header) == 0 {
		label := "EasyCode"
		if w >= 40 {
			label += " " + m.version
		}
		a.header = append(a.header, label)
		left--
	}
	if a.readingLine == "" && !compact && left > 1 && (completionRows == 0 || h >= 12) {
		a.topRule = true
		left--
	}
	if w >= 40 && h >= 12 && left > 1 {
		a.bottomRule = true
		left--
	}
	a.effortRows = min(len(m.effort.notice), 6, max(0, left-1))
	left -= a.effortRows
	if a.effortRows > 0 {
		a.notifications = append(append([]string{}, a.notifications...), m.effort.notice[:a.effortRows]...)
	}
	a.taskLines = m.tasks.taskInlineLines(max(0, left-1), completionRows, w, h)
	if len(a.taskLines) > 0 && a.status != "" {
		a.status = strings.TrimSuffix(m.composerStatusView("", true), "\n")
	}
	a.transcriptRows = max(0, left-len(a.taskLines))
	m.allocatePatchRows(&a)
	if a.borrowThinking {
		a.activity = ""
	}
	if a.prompt.Valid() {
		for _, anchor := range m.history.reading.visibleAnchors(a.transcriptRows) {
			if anchor.key.cursor == a.prompt {
				a.prompt = protocol.TranscriptCursor{}
				a.question = screenArea{}
				a.header[0] = "EasyCode"
				break
			}
		}
	}
	a.body = screenArea{0, len(a.header), w, len(a.header) + a.transcriptRows}
	a.marker = -1
	if a.transcriptRows > 1 && w >= 24 {
		a.marker = m.history.unreadLine(a.transcriptRows - 1)
		if a.marker >= 0 {
			a.transcriptRows--
		}
	}
	if a.latest.right > 0 {
		a.latest.top = a.body.bottom + a.patchRows + len(a.notifications)
		a.latest.bottom = a.latest.top + 1
	}
	c.revealRows(a.editorRows)
	a.caretY = h - a.editorRows + c.rowIndex() - c.top
	if a.status != "" {
		a.caretY--
	}
	if a.action != "" {
		a.caretY--
		a.action = m.chatAction(a, c)
		if target, hint := m.agentShortcut(a); hint != "" {
			a.action, a.agentOffer = hint, target
		}
	}
	if a.bottomRule {
		a.caretY--
	}
	a.caretX = int(c.layout.points[c.pointIndex()].column)
	if w >= 4 {
		a.caretX += 2
	}
	return a
}

func (m Model) chatAction(a chatAuxiliaryLayout, c composer) string {
	w := m.widthOrDefault()
	var parts []string
	add := func(s string) {
		if s != "" && ansi.StringWidth(strings.Join(append(parts, s), "  ")) <= w {
			parts = append(parts, s)
		}
	}
	if !m.chatComposerEditable() {
		return " "
	}
	selecting := m.editor.candidateRows() > 0
	switch {
	case a.shortcutRows > 0:
		add("Esc close | /help")
	case selecting:
		if m.editor.completion.rows > 0 && m.editor.completion.selectedCandidate().id.kind == completionBuiltin {
			add("Enter run")
		} else {
			add("Enter accept")
		}
		add("Esc close")
	default:
		if strings.TrimSpace(c.text) != "" {
			head, _ := domain.SplitInputHead(c.text)
			_, newline := c.newlineStart(tea.KeyMsg{Type: tea.KeyEnter})
			switch {
			case isCreationSlash(head) && m.handoffOnEnter(head, newline):
				add("Enter create")
			case newline:
				add("Enter newline")
			case c.rewind.unedited:
				add("Enter review")
			case (m.activeTurnID.Valid() || m.state == stateStreaming) &&
				(c.rewind.intent != domain.InputSkillDefault || !strings.HasPrefix(head, "/")):
				add("Enter queue")
			case strings.HasPrefix(head, "/"):
				add("Enter submit")
			default:
				add("Enter send")
			}
		}
	}
	if a.inputs.queued && !selecting && !a.inputs.returned && c.text != "" && a.shortcutRows == 0 {
		add("Esc edit queued")
	} else if a.shortcutRows == 0 && (a.inputs.returned || a.inputs.queued && !selecting) {
		hint := a.inputs.hint(w, a.shortcutRows > 0, selecting, c.text == "")
		if ansi.StringWidth(hint)+ansi.StringWidth(strings.Join(parts, "  "))+2 > w {
			parts = nil
		}
		add(hint)
	}
	if a.shortcutRows == 0 && !selecting {
		if a.editorRows < len(c.layout.rows) {
			add(fmt.Sprintf("Lines %d-%d/%d", c.top+1, c.top+a.editorRows, len(c.layout.rows)))
		}
		if a.shortcutHint {
			if w < 40 && a.inputs.queued && !a.inputs.returned {
				parts = []string{"Up/Esc edit", "? help"}
			} else if w < 40 && len(parts) == 0 {
				add("? help | Ctrl+J newline")
			} else {
				add("? for shortcuts")
			}
		}
		if m.editor.completion.valid && m.editor.completion.suppression == completionDismissed && len(m.editor.completion.matches) > 0 {
			add("Tab reopen")
		}
		if w >= 40 || len(parts) == 0 {
			add("Ctrl+J newline")
		}
		if len(m.history.markdown.lines) > a.transcriptRows || m.history.main.older || m.history.hasPagedText() {
			add("PgUp history")
		}
		if m.mouseSupported {
			if m.mouseEnabled {
				add("Ctrl+] select")
			} else {
				add("Ctrl+] mouse")
			}
		}
		folds := m.visibleFolds(a)
		if len(folds) > 0 {
			target := folds[len(folds)-1].key
			for _, r := range folds {
				if r.key == m.history.folds.selected {
					target = r.key
					break
				}
			}
			if m.history.folds.open[target] {
				add("Ctrl+Y collapse")
			} else {
				add("Ctrl+Y expand")
			}
		}
		add("Ctrl+O details")
		if len(folds) > 1 {
			add("Alt+↑↓ select")
		}
	}
	if len(parts) == 0 {
		return " "
	}
	return strings.Join(parts, "  ")
}
