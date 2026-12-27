package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestCppHighlightAndHeadingLayout(t *testing.T) {
	code := " #define VALUE \\\n 1\nbool ready = true; // 中文\nint n = 0x2AULL;\nauto s = u8R\"tag(a\"\n/*b*/)tag\";\nchar ch='\\n';\n"
	lang := codeLanguage("C++ sample")
	result := scanHighlight(code, lang, highlightLimits{128 * (len(code) + 1), markdownNodeLimit, markdownMemoryLimit, 64})
	expect := map[string]highlightKind{"#define VALUE \\\n 1": highlightProperty, "bool": highlightKeyword, "// 中文": highlightComment, "0x2AULL": highlightNumber, "u8R\"tag(a\"\n/*b*/)tag\"": highlightString, "'\\n'": highlightString}
	end := 0
	for _, token := range result.tokens {
		text := code[token.start:token.end]
		if int(token.start) != end || !utf8.ValidString(text) {
			t.Fatal(token)
		}
		if kind, ok := expect[text]; ok && kind == token.kind {
			delete(expect, text)
		}
		end = int(token.end)
	}
	if end != len(code) || len(expect) > 0 {
		t.Fatal(end, expect)
	}
	source := "# 标题 **加粗**\n\n## Next\n\n\x60\x60\x60cc\n" + code + "\x60\x60\x60\n"
	p := newMarkdownParser()
	doc := p.parse(source, markdownNodeLimit)
	layout := func(width int, color bool) []markdownRow {
		return renderMarkdownBudget(doc, width, color, markdownMemoryLimit, markdownNodeLimit).rows
	}
	plain := layout(32, false)
	if len(plain) < 3 || doc.codes.scans != 0 || !strings.HasPrefix(plain[0].text, "# 标题") {
		t.Fatal(plain)
	}
	rows := layout(32, true)
	if len(rows) != len(plain) || !strings.Contains(rows[0].text, "\x1b[1;4m") || !strings.Contains(rows[1].text, "\x1b[1;36m") {
		t.Fatal(rows)
	}
	for i, row := range rows {
		if ansi.Strip(row.text) != plain[i].text || row.source != plain[i].source || ansi.StringWidth(row.text) > 32 {
			t.Fatal(row)
		}
	}
	layout(17, true)
	if doc.codes.scans != 1 {
		t.Fatal("resize rescanned code")
	}
}

func TestMarkdownViewDoesNotParse(t *testing.T) {
	model := snapshotCompletedModel(t)
	before := model.history.markdown.parser.parses
	for range 100 {
		model.View()
	}
	if model.history.markdown.parser.parses != before {
		t.Fatal("View parsed source")
	}
}
