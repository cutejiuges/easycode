package tui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// promptSearch 只借用打开时已发布的召回窗口，预览和查询都不修改编辑器正文。
// 代次为零表示未打开。结果按最近到最早排列，切片发布后不再原地修改。
type promptSearch struct {
	revision       uint64
	entries        []historyEntry
	candidates     []promptCandidate
	matches        []promptMatch
	selected       int
	query, failure string
}

type promptCandidate struct {
	entry  int
	folded string
}

type promptMatch struct {
	entry, offset int
}

func (e *editorState) openPromptSearch() {
	e.search = promptSearch{revision: 1, entries: e.composer.history.entries}
	e.completion.suppress(completionModal)
	e.suppressFiles(completionModal)
}

// replace 会清空普通召回游标，先保留同文草稿已有的保护，再取历史意图。
func (c composer) promptProtection(entry historyEntry) recalledDraft {
	saved := c.history.saved
	if saved.text == entry.text && saved.rewind.unedited {
		return saved.rewind
	}
	if c.text == entry.text && c.rewind != (recalledDraft{}) {
		return c.rewind
	}
	if saved.text == entry.text && saved.rewind != (recalledDraft{}) {
		return saved.rewind
	}
	return protectInputHead(entry.text, entry.intent)
}

func (e *editorState) acceptPrompt() error {
	s := &e.search
	entry := s.entries[s.matches[s.selected].entry]
	return e.restoreHistoricalInput(entry.text, e.composer.promptProtection(entry))
}

func (s *promptSearch) edit(key tea.KeyMsg) {
	var query, failure string
	switch key.Type {
	case tea.KeyRunes, tea.KeySpace:
		var notice queryNotice
		query, notice = appendQuery(s.query, key)
		failure = notice.brief
	case tea.KeyBackspace, tea.KeyCtrlH:
		if s.query == "" {
			return
		}
		query = deleteQueryGrapheme(s.query)
	case tea.KeyCtrlU:
		query = ""
	default:
		return
	}
	if query == s.query && failure == s.failure {
		return
	}
	s.failure = failure
	s.revision++
	if query == s.query {
		return
	}
	s.query, s.selected, s.matches = query, 0, nil
	if query == "" {
		return
	}
	if s.candidates == nil {
		s.candidates = promptCandidates(s.entries)
	}
	needle := foldPromptASCII(query)
	for _, c := range s.candidates {
		if at := strings.Index(c.folded, needle); at >= 0 {
			s.matches = append(s.matches, promptMatch{c.entry, at})
		}
	}
}

func (s *promptSearch) move(delta int) {
	next := s.selected + delta
	if next >= 0 && next < len(s.matches) {
		s.selected = next
		s.revision++
	}
}

func promptCandidates(entries []historyEntry) []promptCandidate {
	seen := make(map[string]struct{}, len(entries))
	out := make([]promptCandidate, 0, len(entries))
	for i, entry := range slices.Backward(entries) {
		if _, ok := seen[entry.text]; ok {
			continue
		}
		seen[entry.text] = struct{}{}
		out = append(out, promptCandidate{i, foldPromptASCII(entry.text)})
	}
	return out
}

// 只折叠 ASCII，匹配位置可直接定位原文字节。没有大写字母时共享原文。
func foldPromptASCII(text string) string {
	for i := 0; i < len(text); i++ {
		if text[i] < 'A' || text[i] > 'Z' {
			continue
		}
		var folded strings.Builder
		folded.Grow(len(text))
		folded.WriteString(text[:i])
		for ; i < len(text); i++ {
			c := text[i]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			folded.WriteByte(c)
		}
		return folded.String()
	}
	return text
}
