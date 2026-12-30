package tui

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

type promptSnippet struct {
	before, hit, after string
}

// 先围绕匹配截取有界原文，再按字素扩展命中范围。展示副本绝不用于回填。
func promptExcerpt(text string, offset, size int) promptSnippet {
	const limit = 2 << 10
	start := max(0, min(offset-(limit-size)/2, len(text)-limit))
	end := min(len(text), start+limit)
	for !utf8.RuneStart(text[start]) {
		start++
	}
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end--
	}
	var before, hit, after strings.Builder
	if start > 0 {
		before.WriteString("…")
	}
	state := -1
	for pos := start; pos < end; {
		cluster, _, next := nextComposerCluster(text[pos:end], state)
		stop := pos + len(cluster)
		cut := pos == start && start > 0 || stop == end && end < len(text)
		switch {
		case stop <= offset:
			if !cut {
				before.WriteString(promptCluster(cluster))
			}
		case pos >= offset+size:
			if !cut {
				after.WriteString(promptCluster(cluster))
			}
		case cut:
			// 超长组合字素在片段边界不完整，只展示与查询相交的码点。
			for _, r := range text[max(pos, offset):min(stop, offset+size)] {
				fmt.Fprintf(&hit, "%U", r)
			}
		default:
			hit.WriteString(promptCluster(cluster))
		}
		pos, state = stop, next
	}
	if end < len(text) {
		after.WriteString("…")
	}
	mark := hit.String()
	// 超宽命中可能只显示最前面的一段空白，裁剪前先标出这段前缀。
	if rest := strings.TrimLeftFunc(mark, unicode.IsSpace); len(rest) < len(mark) {
		prefix := mark[:len(mark)-len(rest)]
		mark = strings.Repeat("·", utf8.RuneCountInString(prefix)) + rest
	}
	return promptSnippet{before.String(), mark, after.String()}
}

func promptCluster(cluster string) string {
	switch cluster {
	case "\n":
		return "↵\n"
	case "\t":
		return "⇥"
	}
	if strings.ContainsFunc(cluster, queryEscape) {
		return pickerSafe(cluster, len(cluster))
	}
	shown, _ := displayComposerCluster(cluster, 0)
	return shown
}

func (s promptSnippet) summary(width int) string {
	left := strings.ReplaceAll(s.before, "\n", "")
	right := strings.ReplaceAll(s.after, "\n", "")
	// 即使命中本身很长也给两侧的省略号各留一列。
	mark := "[" + truncateRunes(s.hit, width-4) + "]"
	space := width - ansi.StringWidth(mark)
	before := ansi.StringWidth(left)
	budget := min(before, max(space/2, space-ansi.StringWidth(right)))
	if before > budget {
		// 片段已经转义，直接跳过超宽的完整字素，避免为每行分配一份字素表。
		g := uniseg.NewGraphemes(left)
		for before >= budget && g.Next() {
			before -= g.Width()
		}
		_, start := g.Positions()
		left = "…" + left[start:]
	}
	return left + mark + truncateRunes(right, space-ansi.StringWidth(left))
}

func (s promptSnippet) preview(width, rows int) []string {
	if rows < 2 {
		return nil
	}
	text := s.before + "[" + s.hit + "]" + s.after
	lines := wrapPicker(text, width-2)
	if len(lines) <= 1 {
		return nil
	}
	if len(lines) <= rows {
		return lines
	}
	at := len(wrapPicker(s.before, width-2)) - 1
	start := max(0, min(at-(rows-1)/2, len(lines)-rows))
	if start > 0 {
		lines[start] = "…" + lines[start]
	}
	if start+rows < len(lines) {
		lines[start+rows-1] += "…"
	}
	return lines[start : start+rows]
}
