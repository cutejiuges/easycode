package tui

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rivo/uniseg"

	"easycode/internal/domain"
)

// 视觉行以逻辑行和行内字素起点定位。只缓存当前窗口和每半窗一个查找点。
const diffHalfWindow = 200

type diffOrigin struct {
	line, offset int
}

type diffBookmark struct {
	hunk, line domain.GitDiffLine
	offset     int
	tail       bool
}

type diffPreview struct {
	data     *domain.GitDiffDetail
	failure  string
	bookmark diffBookmark
	updated  bool

	width, height int
	top, total    int
	checkpoints   []diffOrigin
	base          int
	origins       []diffOrigin
	rows          []string
}

func (p *diffPreview) install(detail domain.GitDiffDetail) {
	// 刷新只恢复可验证的行，不因新变更块追加而跳到新末尾。
	p.bookmark.tail = false
	*p = diffPreview{data: &detail, bookmark: p.bookmark}
}

func (p *diffPreview) readingPosition() diffBookmark {
	if len(p.rows) == 0 {
		return p.bookmark
	}
	pos := p.origins[p.top-p.base]
	lines := p.data.Lines
	b := diffBookmark{line: lines[pos.line], offset: pos.offset, tail: p.top > 0 && p.top+p.height == p.total}
	for i := pos.line; i >= 0; i-- {
		if lines[i].Kind == '@' {
			b.hunk = lines[i]
			break
		}
	}
	return b
}

// resize 只在宽度或内容变化时重建稀疏索引。行号相同但内容已变不能复用旧滚动位置。
func (p *diffPreview) resize(width, height int) {
	if p.data == nil || len(p.data.Lines) == 0 {
		return
	}
	b := p.readingPosition()
	p.height = height
	if p.width != width {
		p.width = width
		p.top, p.total, p.base = 0, 0, 0
		p.checkpoints, p.origins, p.rows = nil, nil, nil
		lines := p.data.Lines
		var hunk domain.GitDiffLine
		match := -1
		for pos := (diffOrigin{}); pos.line < len(lines); pos = pos.next(lines, width) {
			if p.total%diffHalfWindow == 0 {
				p.checkpoints = append(p.checkpoints, pos)
			}
			if pos.offset == 0 && b.line.Kind != 0 {
				line := lines[pos.line]
				if line.Kind == '@' {
					hunk = line
				}
				if line == b.line && hunk == b.hunk {
					match = pos.line
				}
			}
			if match == pos.line && pos.offset <= b.offset {
				p.top = p.total
			}
			p.total++
		}
		if match < 0 && b.line.Kind != 0 {
			p.updated, b.tail = true, false
		}
		p.bookmark = diffBookmark{}
	}
	if b.tail {
		p.top = max(0, p.total-height)
	}
	p.scroll(tea.KeyNull, height)
}

func (p *diffPreview) scroll(key tea.KeyType, height int) {
	if p.total == 0 {
		return
	}
	switch key {
	case tea.KeyHome:
		p.top = 0
	case tea.KeyEnd:
		p.top = max(0, p.total-height)
	default:
		p.top = scrollLines(key, p.top, p.total, height)
	}
	end := min(p.total, p.top+height)
	if p.base <= p.top && end <= p.base+len(p.rows) {
		return
	}
	block := p.top / diffHalfWindow
	p.base = block * diffHalfWindow
	n := min(2*diffHalfWindow, p.total-p.base)
	p.origins, p.rows = make([]diffOrigin, n), make([]string, n)
	pos := p.checkpoints[block]
	for i := range n {
		p.origins[i] = pos
		next := pos.next(p.data.Lines, p.width)
		line := p.data.Lines[pos.line]
		stop := len(line.Text)
		if next.line == pos.line {
			stop = next.offset
		}
		p.rows[i] = diffPrefix(line, p.width, pos.offset != 0) + line.Text[pos.offset:stop]
		pos = next
	}
}

// 行号使用固定五列，对应单侧至多两万行。窄屏仍显示增删方向。
func diffPrefix(line domain.GitDiffLine, width int, continued bool) string {
	if line.Kind == '@' {
		return ""
	}
	marker := string(line.Kind) + " "
	if width < diffNumberWidth {
		return marker
	}
	if continued {
		return "            " + marker
	}
	return diffLineNumber(line.Old) + " " + diffLineNumber(line.New) + " " + marker
}

func diffLineNumber(n int) string {
	if n == 0 {
		return "     "
	}
	s := strconv.Itoa(n)
	return strings.Repeat(" ", 5-len(s)) + s
}

const diffNumberWidth = 52

func (pos diffOrigin) next(lines []domain.GitDiffLine, width int) diffOrigin {
	line := lines[pos.line]
	if line.Kind != '@' {
		if width >= diffNumberWidth {
			width -= 12
		}
		width -= 2
	}
	rest, state := line.Text[pos.offset:], -1
	for rest != "" {
		cluster, tail, next := nextComposerCluster(rest, state)
		cells := 1
		if len(cluster) != 1 {
			cells = uniseg.StringWidth(cluster)
		}
		if cells > width && len(rest) < len(line.Text)-pos.offset {
			return diffOrigin{line: pos.line, offset: len(line.Text) - len(rest)}
		}
		width -= cells
		rest, state = tail, next
	}
	return diffOrigin{line: pos.line + 1}
}
