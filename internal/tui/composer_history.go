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
	h.addWithIntent(text, domain.InputSkillDefault)
}

func (h *composerHistory) addWithIntent(text string, intent domain.InputSkillIntent) {
	// 编辑器快照按值复制，写入前与正被浏览或等待确认的快照分离。
	entries := make([]historyEntry, len(h.entries), len(h.entries)+1)
	copy(entries, h.entries)
	h.entries = entries
	h.record(text, intent)
}

func (h *composerHistory) record(text string, intent domain.InputSkillIntent) {
	text = normalizeComposerText(text)
	if len(text) > protocol.MaxInputBytes || !utf8.ValidString(text) || strings.TrimSpace(text) == "" {
		return
	}
	h.endNavigation()
	if intent != domain.InputSkillDefault {
		head, _ := domain.SplitInputHead(text)
		if !isFreshSlash(head) && head != "/"+diffCommandName && !isCommandsSlash(head) && head != "/"+modelCommandName {
			intent = domain.InputSkillDefault
		}
	}
	if n := len(h.entries); n > 0 && h.entries[n-1].text == text {
		h.entries[n-1].intent = intent
		return
	}
	h.entries = append(h.entries, historyEntry{text: text, intent: intent})
	h.bytes += len(text)
	for len(h.entries) > 100 || h.bytes > 8<<20 {
		h.bytes -= len(h.entries[0].text)
		h.entries[0] = historyEntry{}
		h.entries = h.entries[1:]
	}
}

// WithInputHistory 一次分离召回列表，批量载入时不为每条历史输入复制整个窗口。
func (model Model) WithInputHistory(history domain.SemanticHistoryView) Model {
	h := &model.editor.composer.history
	h.entries = slices.Clone(h.entries)
	for _, turn := range history.Turns {
		for _, message := range turn.Messages {
			if message.Role == domain.SemanticUser {
				h.record(message.Text, historicalInputIntent(message.HasSkill))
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
		} else if entry.intent != domain.InputSkillDefault {
			head, _ := domain.SplitInputHead(entry.text)
			c.rewind = recalledDraft{head: head, intent: entry.intent}
		} else {
			c.rewind = recalledDraft{}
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
