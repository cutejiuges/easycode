package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/protocol"
)

// contextPanel 只保存本次打开时的展示内容和当前宽度的排版，滚动不再计算整份清单。
type contextPanel struct {
	overview             []string
	paths                []string
	truncated            bool
	width                int
	lines                []string
	groupStart, groupEnd int
}

func (model *inspectionView) openContext(payload protocol.ContextSnapshotPayload, paths []string, truncated bool, width int) {
	model.close()
	// 宿主已交付独立切片。只在接收时转义一次，缩放时始终从完整路径重排。
	for i, path := range paths {
		paths[i] = strconv.Quote(path)
	}
	panel := contextPanel{overview: model.contextOverview(payload), paths: paths, truncated: truncated}
	model.contextPanel = panel.layout(width)
}

func (model inspectionView) contextOverview(payload protocol.ContextSnapshotPayload) []string {
	lines := []string{"Context · committed snapshot", fmt.Sprintf("Model: %s · revision %d · %s", safeComposerText(payload.Model), payload.Revision, payload.Activity), ""}
	lines = append(lines, model.inferenceLines()...)
	lines = append(lines, effortSummary(payload.Effort)...)
	lines = append(lines, fmt.Sprintf("Selection revision: %d", payload.Effort.SelectionRevision))
	if payload.Effort.Active != nil {
		lines = append(lines, fmt.Sprintf("Captured revision: %d", payload.Effort.Active.SelectionRevision()))
	}
	allowed := make([]string, len(payload.Effort.AllowedLevels))
	for i, level := range payload.Effort.AllowedLevels {
		allowed[i] = string(level)
	}
	lines = append(lines, "Locally allowed levels: "+strings.Join(allowed, " "), "Captured configuration; transmission not implied")
	lines = append(lines, "")
	for _, source := range payload.Sources {
		lines = append(lines, strings.ReplaceAll(source.Kind, "_", " ")+": "+formatContextEstimate(source.Estimate)+" tokens ("+string(source.Estimate.State)+")")
	}
	lines = append(lines, "", "Total: "+formatContextEstimate(payload.Total)+" tokens · "+payload.Total.Method)
	if payload.WindowConfigured {
		lines = append(lines, fmt.Sprintf("Window: %d · output reserve: %d · safety: %d", payload.Window, payload.ReservedOutput, payload.SafetyMargin))
		lines = append(lines, panelInputLimit(protocol.NewStatusWindowPayload(payload.ContextMetricsPayload)))
	} else {
		lines = append(lines, "Context window not configured")
	}
	auto := "Auto compact: " + payload.AutoCompactionState
	if payload.AutoCompactionReason != "" {
		auto += " (" + payload.AutoCompactionReason + ")"
	}
	if payload.AutoCompactionThreshold != nil {
		auto += fmt.Sprintf(" at %d tokens", *payload.AutoCompactionThreshold)
	}
	lines = append(lines, auto, "Budget: "+payload.BudgetState, fmt.Sprintf("Cache: %s · key %s · %s", payload.CachePolicy.Anthropic, payload.CachePolicy.Key, payload.CachePolicy.Transport))
	return lines
}

func (p contextPanel) instructionSummary() string {
	count := len(p.paths)
	unit, status := "files", "complete"
	if count == 1 {
		unit = "file"
	}
	if p.truncated {
		status = "truncated by byte limit"
	} else if count == 0 {
		status = "none loaded"
	}
	return fmt.Sprintf("%d %s · %s", count, unit, status)
}

// layout 为新宽度创建独立行，避免修改 Bubble Tea 上一帧持有的切片。
func (p contextPanel) layout(width int) *contextPanel {
	p.width = width
	p.lines = make([]string, 0, len(p.overview)+4+len(p.paths))
	appendText := func(line string) {
		for _, part := range strings.Split(ansi.Hardwrap(line, width, true), "\n") {
			p.lines = append(p.lines, strings.TrimRight(ansi.Truncate(part, width, ""), " "))
		}
	}
	for _, line := range p.overview {
		appendText(line)
	}
	p.lines = append(p.lines, "")
	p.groupStart = len(p.lines)
	appendText("Project instructions · frozen for this process")
	appendText("Paths relative to project root")
	appendText(p.instructionSummary())
	p.groupEnd = len(p.lines)
	for i, path := range p.paths {
		p.appendPath(i+1, path)
	}
	return &p
}

func (p *contextPanel) appendPath(number int, path string) {
	prefix := fmt.Sprintf("  %d. ", number)
	columns := ansi.StringWidth(prefix)
	available := p.width - columns
	if available <= 0 {
		return
	}
	parts := strings.Split(ansi.Hardwrap(path, available, true), "\n")
	// 单个字素也可能超过剩余列宽。暂隐整个条目，避免残缺路径被当成真实来源。
	for _, part := range parts {
		if ansi.StringWidth(part) > available {
			return
		}
	}
	p.lines = append(p.lines, prefix+parts[0])
	if len(parts) > 1 {
		continuation := "  |" + strings.Repeat(" ", columns-3)
		for _, part := range parts[1:] {
			p.lines = append(p.lines, continuation+part)
		}
	}
}

func (model inspectionView) renderContextPanel(width, height int) string {
	p := model.contextPanel
	capacity := height - 1
	start := min(model.contextScroll, max(0, len(p.lines)-capacity))
	end := min(len(p.lines), start+capacity)
	footer := "Esc: close"
	if capacity > 0 && len(p.lines) > capacity {
		footer += " · ↑/↓ PgUp/PgDn: scroll"
		if end < p.groupEnd || start > p.groupStart && p.truncated {
			hint := " · Project instructions"
			if end < p.groupEnd {
				hint += " ↓"
			}
			if p.truncated {
				hint += " · truncated"
			}
			if ansi.StringWidth(footer+hint) <= width {
				footer += hint
			}
		}
	}
	rendered := append(p.lines[start:end:end], ansi.Truncate(footer, width, ""))
	return strings.Join(rendered, "\n")
}
