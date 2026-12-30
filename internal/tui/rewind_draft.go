package tui

import (
	"strings"

	"easycode/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// recalledDraft 将重填的首词意图随编辑快照保存，普通草稿使用零值。
type recalledDraft struct {
	head     string
	intent   domain.InputSkillIntent
	unedited bool
}

func (draft *recalledDraft) edited(text string) {
	draft.unedited = false
	if draft.head != "" {
		head, _ := domain.SplitInputHead(text)
		if draft.head != head {
			*draft = recalledDraft{}
		}
	}
}

func historicalInputIntent(hasSkill bool) domain.InputSkillIntent {
	if hasSkill {
		return domain.InputSkillRequired
	}
	return domain.InputSkillLiteral
}

func inputIntentHead(text string) string {
	head, _ := domain.SplitInputHead(text)
	if strings.HasPrefix(head, "/") || strings.HasPrefix(head, "$") {
		return head
	}
	return ""
}

func protectInputHead(text string, intent domain.InputSkillIntent) recalledDraft {
	if intent != domain.InputSkillDefault {
		if head := inputIntentHead(text); head != "" {
			return recalledDraft{head: strings.Clone(head), intent: intent}
		}
	}
	return recalledDraft{}
}

func (m *editorState) installRewindDraft(draft RewindDraft) error {
	if err := domain.ValidateUserText(draft.Text); err != nil {
		return err
	}
	protection := protectInputHead(draft.Text, historicalInputIntent(draft.HasSkill))
	protection.unedited = true
	return m.restoreHistoricalInput(draft.Text, protection)
}

// 历史分支和搜索共用整稿替换。旧文件目标的偏移只对替换前的正文有效。
func (m *editorState) restoreHistoricalInput(text string, protection recalledDraft) error {
	if err := m.composer.replace(0, len(m.composer.text), text); err != nil {
		return err
	}
	m.composer.rewind = protection
	m.files.valid = false
	m.suppressPastedCandidates()
	m.search = promptSearch{}
	return nil
}

const rewindSendLabel = "Send unchanged"

func (m *editorState) confirmRecalled(key tea.KeyMsg, fits bool) bool {
	if key.Paste || key.Alt || key.Type == tea.KeyCtrlJ {
		return false
	}
	switch key.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		m.recalledSend = rewindBrowsing
	case tea.KeyEnter:
		send := m.recalledSend == rewindProceed && fits
		m.recalledSend = rewindBrowsing
		return send
	default:
		if fits {
			m.recalledSend.key(key.Type)
		}
	}
	return false
}

func (m Model) recalledSendFits() bool {
	return m.widthOrDefault() >= len("> "+rewindSendLabel) && m.heightOrDefault() >= 4
}

func (m Model) renderRecalledSend() string {
	width, height := m.widthOrDefault(), m.heightOrDefault()
	if !m.recalledSendFits() {
		return pickerWrapped("> Back\nResize to send unchanged", width, height, 0)
	}
	lines := []string{"Send this prompt without editing?", ansi.Truncate(pickerSafe(m.editor.composer.text, 160), width, "…")}
	lines = append(lines, m.editor.recalledSend.actions(rewindSendLabel)...)
	if len(lines) < height {
		lines = append(lines, "↑↓ choose · Enter confirm · Esc back")
	}
	return fitPickerLines(lines, width)
}
