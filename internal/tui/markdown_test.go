package tui

import (
	"testing"
)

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
