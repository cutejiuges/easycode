package tui

import (
	"slices"
	"strings"
	"unicode/utf8"

	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// 开合状态只属于当前聊天。工具按调用身份联动，思考从真实临时块升级为原生游标。
type foldKey struct {
	call   string
	cursor protocol.TranscriptCursor
	temp   reasoningKey
}

type foldRegion struct {
	key        foldKey
	first, end int
}

type foldState struct {
	open     map[foldKey]bool
	selected foldKey
	rows     []foldRegion
	revision uint64
}

const maxFoldRows = 128

// 所有命中使用同一套视口偏移，未读分隔行不对应可操作内容。
func (m Model) visibleFolds(a chatAuxiliaryLayout) []foldRegion {
	h := &m.history
	if h.main.handoff != nil || h.reading.frozen != nil || h.reading.paused || h.main.move.handle != nil || m.help.surface == helpShortcuts || m.editor.candidateRows() > 0 || m.widthOrDefault() < 6 || a.transcriptRows == 0 {
		return nil
	}
	start, end := h.reading.visibleRange(len(h.markdown.lines), a.transcriptRows)
	rows := h.folds.rows
	for len(rows) > 0 && rows[0].end <= start {
		rows = rows[1:]
	}
	for len(rows) > 0 && rows[len(rows)-1].first >= end {
		rows = rows[:len(rows)-1]
	}
	return rows
}

// 只将用户明确选中且仍在视口内的项交给详情，不把默认热键目标当成阅读锚点。
func (m Model) selectedFoldCursor() protocol.TranscriptCursor {
	h := &m.history
	if !h.detailOpen && h.folds.selected != (foldKey{}) {
		for _, region := range m.visibleFolds(m.auxiliaryLayout(m.editor.candidateRows())) {
			if region.key != h.folds.selected {
				continue
			}
			if region.key.call != "" {
				return h.reading.anchors[region.first].key.cursor
			}
			return region.key.cursor
		}
	}
	return protocol.TranscriptCursor{}
}

func (m Model) pointerFold(x, y int) (foldRegion, bool) {
	if m.focus() != focusComposer {
		return foldRegion{}, false
	}
	a := m.auxiliaryLayout(m.editor.candidateRows())
	if !a.body.contains(x, y) {
		return foldRegion{}, false
	}
	h := &m.history
	start, _ := h.reading.visibleRange(len(h.markdown.lines), a.transcriptRows)
	row := start + y - a.body.top
	if a.marker >= 0 && row >= a.marker {
		if row == a.marker {
			return foldRegion{}, false
		}
		row--
	}
	for _, r := range m.visibleFolds(a) {
		if r.first == row && x < ansi.StringWidth(h.markdown.lines[row]) {
			return r, true
		}
	}
	return foldRegion{}, false
}

func (m *Model) foldKeypress(k tea.KeyMsg) bool {
	if k.Paste || !(k.Type == tea.KeyCtrlY && !k.Alt || k.Alt && (k.Type == tea.KeyUp || k.Type == tea.KeyDown)) {
		return false
	}
	rows := m.visibleFolds(m.auxiliaryLayout(m.editor.candidateRows()))
	if len(rows) == 0 {
		return true
	}
	i := slices.IndexFunc(rows, func(r foldRegion) bool { return r.key == m.history.folds.selected })
	switch {
	case k.Type == tea.KeyDown:
		i = (i + 1) % len(rows)
	case i < 0:
		i = len(rows) - 1
	case k.Type == tea.KeyUp:
		i = (i + len(rows) - 1) % len(rows)
	}
	m.selectFold(rows[i], k.Type == tea.KeyCtrlY)
	return true
}

func (m *Model) selectFold(r foldRegion, toggle bool) {
	h := &m.history
	s := &h.folds
	s.selected = r.key
	if toggle {
		if s.open == nil {
			s.open = make(map[foldKey]bool)
		}
		if s.open[r.key] {
			delete(s.open, r.key)
		} else {
			s.open[r.key] = true
		}
	}
	s.revision++
	height := m.transcriptHeight()
	m.prepareChatRows()
	start, end := h.reading.visibleRange(len(h.markdown.lines), height)
	// 长结果展开时把标题留在屏内。此时沿用正常回翻和回到底部操作。
	for _, region := range s.rows {
		if region.key == r.key && (region.first < start || region.first >= end) {
			h.reading.setTop(region.first)
			h.protectVisibleBodies(m.transcriptHeight())
			break
		}
	}
}

func (s *foldState) install(rows []foldRegion, prune bool) {
	if !slices.Equal(s.rows, rows) {
		s.revision++
		s.rows = rows
	}
	if !prune {
		return
	}
	for k := range s.open {
		if !s.contains(k) {
			delete(s.open, k)
		}
	}
	if !s.contains(s.selected) {
		s.selected = foldKey{}
	}
}

func (s foldState) contains(k foldKey) bool {
	return slices.ContainsFunc(s.rows, func(r foldRegion) bool { return r.key == k })
}

func (s *foldState) commit(temp reasoningKey, cursor protocol.TranscriptCursor) {
	old, next := foldKey{temp: temp}, foldKey{cursor: cursor}
	if s.selected == old {
		s.selected = next
	}
	if s.open[old] {
		delete(s.open, old)
		s.open[next] = true
	}
}

func (m *Model) liveThinking() *reasoningPreview {
	h := &m.history
	if m.reasoningStatus() == "" || h.main.newer || h.reasoning.failed || h.main.handoff != nil || m.approval != nil || m.question != nil || m.hookTrust != nil || h.patch.preview != nil {
		return nil
	}
	for i := len(h.reasoning.items) - 1; i >= 0; i-- {
		p := &h.reasoning.items[i]
		if p.text != "" && !p.cursor.Valid() {
			return p
		}
	}
	return nil
}

func foldMore(width int, color bool) string {
	return styled(color, "2", truncateRunes("  … More in Ctrl+O", width))
}

func inlineText(text string, width int, color bool, tone string) []string {
	text = strings.ReplaceAll(commandDisplayText(text), "\t", "    ")
	rows := wrapApprovalDiff(strings.TrimSuffix(text, "\n"), max(1, width-4))
	for i, s := range rows {
		rows[i] = styled(color, tone, truncateRunes("    "+s, width))
	}
	return rows
}

func (s foldState) decorate(k foldKey, rows []string, width int, color bool) []string {
	arrow := roleMarker(color, "+", "▸")
	if s.open[k] {
		arrow = roleMarker(color, "-", "▾")
	}
	if k == s.selected {
		if !color {
			arrow = "[" + arrow[:1] + "] "
		}
		arrow = styled(color, "1;7;36", arrow)
	} else {
		if !color {
			arrow = "  " + arrow
		}
		arrow = styled(color, "2", arrow)
	}
	rows[0] = truncateRunes(arrow+rows[0], width)
	if len(rows) > maxFoldRows {
		rows = rows[:maxFoldRows]
		rows[len(rows)-1] = foldMore(width, color)
	}
	return rows
}

func (s foldState) thought(k foldKey, label, body string, more bool, width int, color bool) []string {
	rows := []string{styled(color, "2;3", label)}
	if s.open[k] {
		if len(body) > 4096 {
			body = body[:4096]
			for !utf8.ValidString(body) {
				body = body[:len(body)-1]
			}
			more = true
		}
		rows = append(rows, inlineText(body, width, color, "2;3")...)
		if more {
			rows = append(rows, foldMore(width, color))
		}
	}
	return s.decorate(k, rows, width, color)
}

func (s foldState) tools(k foldKey, group []transcriptMessage, width int, color bool) []string {
	if width < 6 || k.call == "" {
		return renderTools(group, width, color)
	}
	inset := 2
	if !color {
		inset = 4
	}
	rows := presentToolGroup(group, width-inset, color, s.open[k])
	if !color {
		rows[0] = strings.TrimPrefix(rows[0], "+ ")
	}
	for i := 1; i < len(rows); i++ {
		rows[i] = strings.Repeat(" ", inset) + rows[i]
	}
	return s.decorate(k, rows, width, color)
}
