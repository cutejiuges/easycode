package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rivo/uniseg"
)

// 选择器沿用完整提示，输入搜索只有一行且最窄为 20 列。
type queryNotice struct {
	detail, brief string
}

// 两种搜索只共享单行查询的输入规则，各自决定何时重新匹配。
func appendQuery(query string, key tea.KeyMsg) (string, queryNotice) {
	runes := key.Runes
	if key.Type == tea.KeySpace {
		runes = []rune{' '}
	}
	// 在构造字符串前按码点拒绝整次超限粘贴，不改变已有选择。
	if len(runes) > 256-utf8.RuneCountInString(query) {
		return query, queryNotice{"Search is limited to 256 Unicode characters", "Limit 256 characters"}
	}
	var text strings.Builder
	text.WriteString(query)
	for _, r := range runes {
		if key.Paste && (r == '\r' || r == '\n' || r == '\t') {
			r = ' '
		}
		if !utf8.ValidRune(r) || unicode.IsControl(r) {
			return query, queryNotice{"Search contains invalid characters", "Invalid character"}
		}
		text.WriteRune(r)
	}
	return text.String(), queryNotice{}
}

func deleteQueryGrapheme(query string) string {
	g := uniseg.NewGraphemes(query)
	end := 0
	for g.Next() {
		end, _ = g.Positions()
	}
	return query[:end]
}
