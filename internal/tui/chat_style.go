package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

// 只对已净化的显示片段添加样式，换行和后续控件不继承属性。
func styled(color bool, code, text string) string {
	if !color || text == "" || code == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func roleMarker(color bool, ordinary, symbol string) string {
	if color && ansi.StringWidth(symbol) == 1 {
		return symbol + " "
	}
	return ordinary + " "
}

// 消息标记不占独立的滚动行。先为首行和悬挂缩进预留相同列数再排版。
type messageStyle struct {
	first, indent, body string
	color               bool
}

func styleMessage(m transcriptMessage, w int, color bool) messageStyle {
	s := messageStyle{color: color}
	if w < 3 {
		return s
	}
	switch m.role {
	case "User":
		s.first = styled(color, "1;36", roleMarker(color, ">", "›"))
		s.body = "1"
	case "Assistant":
		switch m.presentation {
		case domain.AssistantProgress:
			s.first = styled(color, "36", roleMarker(color, "~", "·"))
			s.body = "2"
		case domain.AssistantAnswer:
			marker := "= "
			if w >= 48 && !m.rangeText {
				marker = roleMarker(color, "*", "●") + "Answer  "
			}
			s.first = styled(color, "1;36", marker)
		default:
			s.first = roleMarker(color, "*", "●")
		}
	default:
		s.first = styled(color, "1;33", "! ")
	}
	s.indent = strings.Repeat(" ", ansi.StringWidth(s.first))
	return s
}

func (s messageStyle) line(text string, first bool) string {
	if !first {
		return s.indent + text
	}
	// Markdown 已经分段着色时保留内部字重和代码颜色。
	if !strings.Contains(text, "\x1b") {
		text = styled(s.color, s.body, text)
	}
	return s.first + text
}

func sourceLabel(item protocol.TranscriptListItem) string {
	if item.Kind == domain.TranscriptNotRun {
		return "Not run"
	}
	switch item.Presentation {
	case domain.AssistantProgress:
		return "Progress"
	case domain.AssistantAnswer:
		return "Answer"
	}
	return string(item.Kind)
}

func detailStyle(item protocol.TranscriptListItem) string {
	switch item.Kind {
	case domain.TranscriptReasoning:
		return "2;3"
	case domain.TranscriptUser:
		return "1;36"
	case domain.TranscriptAssistant:
		switch item.Presentation {
		case domain.AssistantProgress:
			return "36"
		case domain.AssistantAnswer:
			return "1;36"
		}
	case domain.TranscriptCall:
		return toolColor(item.Activity)
	}
	return ""
}
