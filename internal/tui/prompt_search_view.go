package tui

import (
	"fmt"
	"strings"

	"easycode/internal/protocol"
	"github.com/charmbracelet/x/ansi"
)

type promptLayout struct {
	search                      promptSearch
	width, height, rows         int
	query, notice               string
	caretX, caretY              int
	editable, selectable, color bool
}

// 尺寸与选择资格不依赖上次 View。底部两行固定为查询和动作，避免改词时移动输入法锚点。
func (m Model) promptLayout() promptLayout {
	// 编辑器已区分初始估排和实际缩至零的窗口，后者不能回退到 80×24。
	w, h := m.editor.composer.width, m.editor.composer.height
	s := m.editor.search
	p := promptLayout{search: s, width: w, height: h, color: m.history.markdown.color}
	if w < 20 || h < 5 {
		return p
	}
	p.editable = m.turnStop == nil && m.compaction.stop == nil
	p.selectable = p.editable && len(s.matches) != 0
	query := s.query
	if query != "" {
		// 孤立组合字符不能附着在提示符上。普通字素和转义继续按选择器规则裁剪。
		first, _, _ := nextComposerCluster(query, -1)
		if ansi.StringWidth(first) == 0 && !strings.ContainsFunc(first, queryEscape) {
			query = "◌" + query
		}
	}
	p.query = "Find > " + queryTail(query, w-8)
	p.caretX, p.caretY = ansi.StringWidth(p.query), h-2
	switch {
	case !p.editable:
		p.notice = "Stopping..."
	case m.selectionNotice != "":
		p.notice = m.selectionNotice
	case s.failure != "":
		p.notice = s.failure
	case m.queue.firstInput(protocol.InputReturned) >= 0:
		p.notice = "Returned · Esc then Ctrl+R"
		if w < 26 {
			p.notice = "Returned Esc→Ctrl+R"
		}
	}
	p.rows = min(5, max(1, len(s.matches)), h-4)
	return p
}

func (p promptLayout) actions() string {
	switch {
	case !p.selectable:
		return "Esc cancel"
	case p.width >= 57:
		return "Ctrl+R/↑ older   ↓ newer   Enter/Tab edit   Esc cancel"
	case p.width >= 27:
		return "↑↓ find  Enter edit  Esc"
	default:
		return "Enter edit  Esc back"
	}
}

func (p promptLayout) view(hardwareCaret bool) string {
	if p.rows == 0 {
		return truncateRunes("Esc back · Resize to search", p.width)
	}
	s := p.search
	header := "Session inputs"
	if p.width >= 38 {
		header = "Search inputs · This session"
	} else if p.width < 24 {
		header = "Session"
	}
	rows := make([]string, p.rows)
	var preview []string
	switch {
	case len(s.entries) == 0:
		rows[0] = "No history yet"
	case s.query == "":
		rows[0] = "Type to search"
	case len(s.matches) == 0:
		rows[0] = "No matching inputs"
	default:
		header += fmt.Sprintf("  %d/%d", s.selected+1, len(s.matches))
		first := max(0, s.selected-p.rows+1)
		for i, match := range s.matches[first : first+p.rows] {
			snippet := promptExcerpt(s.entries[match.entry].text, match.offset, len(s.query))
			line := snippet.summary(p.width - 2)
			if first+i == s.selected {
				rows[p.rows-1-i] = styled(p.color, "1;36", "> "+line)
				preview = snippet.preview(p.width, min(6, p.height-p.rows-6))
			} else {
				rows[p.rows-1-i] = "  " + line
			}
		}
	}
	lines := []string{styled(p.color, "1", header)}
	if len(preview) != 0 {
		lines = append(lines, "")
		lines = append(lines, preview...)
	}
	if len(lines)+len(rows)+3 < p.height {
		lines = append(lines, "")
	}
	lines = append(lines, rows...)
	query := p.query
	if !hardwareCaret && p.editable {
		query += "|"
	}
	lines = append(lines, p.notice, query, p.actions())
	return strings.Repeat("\n", p.height-len(lines)) + fitPickerLines(lines, p.width)
}
