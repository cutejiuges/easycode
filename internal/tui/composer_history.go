package tui

import (
	"slices"
	"strings"
	"unicode/utf8"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type composerDraft struct {
	text   string
	cursor int
	rewind recalledDraft
}

type historyEntry struct {
	text   string
	intent domain.InputSkillIntent
	// 仅给默认分派的交互首词关联提交事实。普通上下键仍按接纳时的默认规则处理。
	admitted domain.InputID
}

type composerHistory struct {
	entries  []historyEntry
	bytes    int
	browsing bool
	index    int
	saved    composerDraft
}

func (h *composerHistory) endNavigation() {
	h.browsing = false
	h.index = 0
	h.saved = composerDraft{}
}

func (h *composerHistory) add(text string) {
	h.appendEntry(historyEntry{text: text}, false)
}

func (h *composerHistory) admit(draft composer, id domain.InputID) {
	entry := historyEntry{text: draft.text, intent: draft.rewind.intent}
	if entry.intent == domain.InputSkillDefault && inputIntentHead(entry.text) != "" {
		entry.admitted = id
	}
	h.appendEntry(entry, false)
}

func (h *composerHistory) appendEntry(entry historyEntry, keepNavigation bool) {
	// 编辑器快照按值复制，写入前与正被浏览或等待确认的快照分离。
	entries := make([]historyEntry, len(h.entries), len(h.entries)+1)
	copy(entries, h.entries)
	h.entries = entries
	h.record(entry, keepNavigation)
}

func (h *composerHistory) record(entry historyEntry, keepNavigation bool) {
	text := normalizeComposerText(entry.text)
	if len(text) > protocol.MaxInputBytes || !utf8.ValidString(text) || strings.TrimSpace(text) == "" {
		return
	}
	if !keepNavigation {
		h.endNavigation()
	}
	entry.text = text
	if n := len(h.entries); n > 0 && h.entries[n-1].text == text {
		h.entries[n-1] = entry
		return
	}
	h.entries = append(h.entries, entry)
	h.bytes += len(text)
	for len(h.entries) > 100 || h.bytes > 8<<20 {
		h.bytes -= len(h.entries[0].text)
		h.entries[0] = historyEntry{}
		h.entries = h.entries[1:]
		if h.browsing {
			// 浏览项已淘汰时，下翻从剩余窗口的最早一条继续。
			h.index = max(-1, h.index-1)
		}
	}
}

// 旧线程的召回窗口不能在待定输入结算时重新装回编辑器。
func (m *Model) clearInputHistory() {
	m.editor.composer.history = composerHistory{}
	m.queue.updateDraftHistory(func(h *composerHistory) { *h = composerHistory{} })
}

func (m *Model) confirmPromptIntent(input protocol.UserInputCommittedPayload) {
	intent := historicalInputIntent(input.Skill != nil)
	if m.editor.composer.history.confirmIntent(input.InputID, intent) {
		m.queue.updateDraftHistory(func(h *composerHistory) { h.confirmIntent(input.InputID, intent) })
	}
}

// confirmIntent 不按正文反查，同文折叠后的旧提交没有资格覆盖最近一次接纳。
func (h *composerHistory) confirmIntent(id domain.InputID, intent domain.InputSkillIntent) bool {
	for i, entry := range h.entries {
		if entry.admitted == id {
			h.entries = slices.Clone(h.entries)
			h.entries[i].intent = intent
			return true
		}
	}
	return false
}

func (e historyEntry) recallProtection() recalledDraft {
	if e.admitted != "" || e.intent == domain.InputSkillDefault {
		return recalledDraft{}
	}
	head, _ := domain.SplitInputHead(e.text)
	if isFreshSlash(head) || head == "/"+diffCommandName || isCommandsSlash(head) || head == "/"+modelCommandName {
		return recalledDraft{head: head, intent: e.intent}
	}
	return recalledDraft{}
}

// WithInputHistory 一次分离召回列表，批量载入时不为每条历史输入复制整个窗口。
func (model Model) WithInputHistory(history domain.SemanticHistoryView) Model {
	model.editor.search = promptSearch{}
	h := &model.editor.composer.history
	h.entries = slices.Clone(h.entries)
	for _, turn := range history.Turns {
		for _, message := range turn.Messages {
			if message.Role == domain.SemanticUser {
				h.record(historyEntry{text: message.Text, intent: historicalInputIntent(message.HasSkill)}, false)
			}
		}
	}
	return model
}

func (c *composer) recall(delta int) {
	h := &c.history
	if len(h.entries) == 0 {
		return
	}
	if !h.browsing {
		if delta > 0 {
			return
		}
		h.saved = composerDraft{c.text, c.cursor, c.rewind}
		h.index = len(h.entries)
		h.browsing = true
	}
	target := h.index + delta
	if target < 0 {
		return
	}
	if target == len(h.entries) {
		c.text, c.cursor = h.saved.text, h.saved.cursor
		c.rewind = h.saved.rewind
		h.endNavigation()
	} else {
		h.index = target
		entry := h.entries[target]
		c.text = entry.text
		c.cursor = len(c.text)
		if c.text == h.saved.text && h.saved.rewind != (recalledDraft{}) {
			c.rewind = h.saved.rewind
		} else {
			c.rewind = entry.recallProtection()
		}
	}
	c.revision++
	c.preferred = -1
	c.relayout()
	if h.browsing && delta < 0 {
		c.cursor = int(c.layout.points[c.layout.rows[0].last-1].offset)
	}
	c.reveal()
}
