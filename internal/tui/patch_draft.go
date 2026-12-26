package tui

import (
	"fmt"
	"strings"

	"easycode/internal/protocol"
	"github.com/charmbracelet/x/ansi"
)

// 停止时立即释放可见文字，顺序状态仍由真实采样结算。
type patchDraft struct {
	stream  protocol.PatchDraftStreamState
	preview *patchPreview
}

func (m *Model) projectPatchDraft(event protocol.Event) {
	if m.outputs == nil || !m.scope.valid() || !m.activeTurnID.Valid() || m.activeTurnScope != m.scope {
		return
	}
	p, err := protocol.DecodePatchDraftUpdated(event)
	if err == nil && p.SampleIndex < m.history.sampleIndex {
		return
	}
	before := m.transcriptHeight()
	draft := &m.history.patch
	if err != nil || event.TurnID != m.activeTurnID || !m.matchesChatScope(event) ||
		p.SampleIndex != m.history.sampleIndex || draft.stream.Accept(p) != nil {
		m.errorSummary = "stream_protocol_error: invalid patch draft"
	} else if m.turnStop == nil {
		draft.preview = newPatchPreview(p, m.widthOrDefault())
	}
	m.history.syncVisibleBodies(before, m.transcriptHeight())
}

type patchPreview struct {
	label, progress, path string
	lines                 []patchPreviewLine
	waiting, truncated    bool

	width    int
	title    string
	showPath bool
}

type patchPreviewLine struct {
	text string
	end  int
	sign byte
	gap  bool
}

// 只持有转义后的文字和当前列宽下的边界，不引用事件或历次裁剪结果。
func newPatchPreview(p protocol.PatchDraftUpdatedPayload, width int) *patchPreview {
	d := &patchPreview{
		label:     fmt.Sprintf("Draft %d · ", p.DraftIndex+1),
		waiting:   p.Stage == protocol.PatchDraftCollected,
		path:      pickerSafe(p.Path, protocol.MaxPatchDraftPathBytes),
		truncated: p.Truncated,
		lines:     make([]patchPreviewLine, len(p.Lines)),
	}
	if p.ReceivedBytes < 1024 {
		d.progress = fmt.Sprintf(" · %d B", p.ReceivedBytes)
	} else {
		d.progress = fmt.Sprintf(" · %.1f KiB", float64(p.ReceivedBytes)/1024)
	}
	for i, line := range p.Lines {
		text := strings.ReplaceAll(line.Text, "\u2028", "\\u2028")
		text = strings.ReplaceAll(text, "\u2029", "\\u2029")
		row := patchPreviewLine{text: safeComposerText(text), sign: '+', gap: line.GapBefore}
		if line.Kind == protocol.PatchDraftRemove {
			row.sign = '-'
		}
		d.lines[i] = row
	}
	d.fit(width)
	return d
}

func (d *patchPreview) fit(width int) {
	if width == d.width {
		return
	}
	d.width = width
	d.title, d.showPath = d.heading(width)
	if !d.showPath {
		return
	}
	for i := range d.lines {
		line := &d.lines[i]
		// 左侧始终保留六列，间隔与方向符号不属于不可信正文。
		line.end = len(line.text)
		if ansi.StringWidth(line.text) > width-6 {
			line.end = len(ansi.Truncate(line.text, width-7, ""))
		}
	}
}

func (d *patchPreview) heading(width int) (string, bool) {
	stage, brief := "Generating", "Generating"
	if d.waiting {
		stage, brief = "Waiting for response to finish", "Waiting"
	}
	short := d.label + brief
	labels := []string{"  Patch · " + d.label + stage + d.progress, short + d.progress}
	pathWidth := ansi.StringWidth(d.path) + 3
	title := ""
	for _, label := range labels {
		cells := ansi.StringWidth(label)
		if d.path != "" && cells+pathWidth <= width {
			return label, true
		}
		if title == "" && cells <= width {
			title = label
		}
	}
	if title == "" && ansi.StringWidth(short) <= width {
		return short, false
	}
	return title, false
}

func (m Model) allocatePatchRows(layout *chatAuxiliaryLayout) {
	d := m.history.patch.preview
	if d == nil || d.title == "" || m.editor.composer.height <= maxCompactChatHeight ||
		m.focus() != focusComposer || m.history.reading.detached || m.turnStop != nil {
		return
	}
	// 仅活跃的思考提示可以让位，保留等待保存和失败状态。
	borrow := m.reasoningStatus() != "" && m.history.reasoning.stream.Complete() != nil
	budget := layout.transcriptRows - 1
	if borrow {
		budget++
	}
	if budget < 1 {
		return
	}
	layout.borrowThinking = borrow
	rows := 1
	if d.showPath {
		rows += len(d.lines)
		if d.truncated {
			rows++
		}
	}
	layout.patchRows = min(rows, budget)
	layout.transcriptRows = budget + 1 - layout.patchRows
}

func (d *patchPreview) render(view *strings.Builder, rows int, color bool) {
	view.WriteString(d.title)
	if d.showPath {
		view.WriteString(" · ")
		view.WriteString(d.path)
	}
	view.WriteByte('\n')
	if rows == 1 {
		return
	}
	count := rows - 1
	excerpt := d.truncated || count < len(d.lines)
	if excerpt {
		count--
	}
	for _, line := range d.lines[:count] {
		prefix := "    "
		if line.gap {
			prefix = "  … "
		}
		text := prefix + string(line.sign) + " " + line.text[:line.end]
		if line.end < len(line.text) {
			text += "…"
		}
		if color {
			text = diffColor(line.sign, text)
		}
		view.WriteString(text)
		view.WriteByte('\n')
	}
	if excerpt {
		view.WriteString("    … excerpt\n")
	}
}
