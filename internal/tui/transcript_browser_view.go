package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func savedContextTitle(item protocol.TranscriptListItem) string {
	switch item.Kind {
	case domain.TranscriptSessionStartContext:
		return "SessionStart (" + string(item.SessionStartSource) + ") · Saved model context"
	case domain.TranscriptImportedSummary, domain.TranscriptPromptContext, domain.TranscriptAsyncHookContext, domain.TranscriptAgentReport:
		return item.Text
	}
	return ""
}

// 实时活动只补充 Ctrl+O 尚无终态的调用。审阅与已确认结果始终使用快照。
func (model *transcriptState) displayedActivity(item transcriptDetailItem) protocol.ToolActivityPayload {
	a := item.Activity
	if !model.review.open && !hasToolResult(a) {
		if live := model.toolActivities[a.InvocationID].activity; live.Status == "running" || live.Tool == protocol.ToolAgent && hasToolResult(live) {
			return live
		}
	}
	return a
}

func (model *transcriptState) transcriptToolTitle(item transcriptDetailItem) string {
	a := model.displayedActivity(item)
	if a.Tool == protocol.ToolAgent {
		var row transcriptMessage
		i, live := model.toolItems[a.InvocationID]
		live = live && i < len(model.transcript) && !model.review.open
		if live {
			row = model.transcript[i]
		}
		if a.Status == "waiting" && item.ExecutionAdmitted {
			a.Status = "running"
		}
		row.agentNumber = model.agentNumber(a.InvocationID)
		row.notes = item.TranscriptResultNotes
		if bg := model.background; bg != nil && bg.Target.Invocation == a.InvocationID {
			row.background = bg
		}
		label, outcome, _ := row.agentPresentation(a)
		title := label + " · " + outcome
		if live && (liveAgentPair(model.transcript, i) || liveAgentPair(model.transcript, i-1)) {
			title += " · 2 agents"
		}
		return title
	}
	status := a.Status
	if a.Tool == protocol.ToolShell && hasToolResult(a) {
		status = activityOutcome(a)
	}
	if status == "waiting" && item.ExecutionAdmitted {
		status = "admitted"
	}
	return string(a.Tool) + " · " + status
}

func (model *transcriptState) renderTranscriptBrowser(screenWidth, screenHeight int, cancelling, stoppable bool) string {
	back := "Ctrl+O/Esc: close"
	if stoppable {
		back = "x stop agent · " + back
	}
	b := model.browser
	width, visible := max(1, screenWidth-4), b.listHeight(screenHeight, cancelling)
	if !b.detail {
		lines := []string{"Transcript"}
		if b.waitingForEntry {
			lines[0] = truncateRunes("Transcript · Exact position unavailable", width)
		}
		if cancelling {
			lines = append(lines, "Cancelling — waiting for cleanup")
		}
		start := b.listTop
		for i := start; i < min(len(b.items), start+visible); i++ {
			item := b.items[i]
			marker := "  "
			if i == b.selected {
				marker = "> "
			}
			text := sourceLabel(item.TranscriptListItem) + ": " + item.Text
			if item.Kind == domain.TranscriptUser && item.Files.Total() > 0 {
				text = fmt.Sprintf("user: [%d file(s)] %s", item.Files.Total(), item.Text)
			}
			if item.Kind == domain.TranscriptReasoning && item.Reasoning != nil {
				text = "Reasoning · " + reasoningSourceLabel(item.Reasoning.Source) + " · " + string(item.Reasoning.Availability)
				if item.temporary.live {
					text += " · live"
				}
			}
			if contextTitle := savedContextTitle(item.TranscriptListItem); contextTitle != "" {
				text = contextTitle
			}
			if item.Kind == domain.TranscriptCall {
				text = model.transcriptToolTitle(item) + " · " + item.Activity.Summary
			}
			tone := detailStyle(item.TranscriptListItem)
			if i == b.selected && tone == "" {
				tone = "1;36"
			}
			text = commandDisplayText(strings.NewReplacer("\n", " ", "\t", " ").Replace(text))
			lines = append(lines, styled(model.markdown.color, tone, truncateRunes(marker+text, width)))
		}
		if b.loading {
			lines = append(lines, "Loading…")
		} else if len(b.items) == 0 {
			lines = append(lines, "No conversation history")
		}
		if b.errorText != "" {
			lines = append(lines, b.errorText)
		}
		return strings.Join(lines, "\n") + "\n" + truncateRunes("↑/↓: select · Enter: details · PgUp/PgDn: page", width) + "\n" + truncateRunes(back, width) + "\n"
	}
	if b.selected >= len(b.items) {
		return "Details unavailable\n"
	}
	item := b.items[b.selected]
	title := sourceLabel(item.TranscriptListItem)
	if contextTitle := savedContextTitle(item.TranscriptListItem); contextTitle != "" {
		title = contextTitle
	}
	if item.Kind == domain.TranscriptReasoning && item.Reasoning != nil {
		title = "Reasoning · " + reasoningSourceLabel(item.Reasoning.Source)
		if cancelling {
			title += " · Cancelling — waiting for cleanup"
		} else if model.reasoningPreviewForItem(item) != nil {
			title += " · " + model.reasoning.status
		}
	}
	if item.Kind == domain.TranscriptCall {
		title = model.transcriptToolTitle(item)
		if item.Activity.ExitKnown && item.Activity.Status != "success" {
			title += fmt.Sprintf(" · exit=%d", item.Activity.ExitCode)
		}
	}
	title = styled(model.markdown.color, detailStyle(item.TranscriptListItem), title)
	back = "Esc: transcript · Ctrl+O: close"
	if stoppable {
		back = "x stop agent · Esc back · Ctrl+O"
	}
	lines := model.transcriptDetailLines(screenWidth, screenHeight, title, back)
	return strings.Join(lines, "\n")
}

// 正文排版和详情显示共用状态行，避免滚动边界与实际窗口不一致。
func (b *transcriptBrowser) detailNotices() []string {
	var lines []string
	if b.loading {
		lines = append(lines, "Loading…")
	}
	if notice := b.detailNotice(); notice != "" {
		if b.stream != "" || b.source == protocol.TranscriptPostHooks {
			notice += " · ← returns to result"
		}
		lines = append(lines, notice)
	}
	if b.markdown.notice != "" {
		lines = append(lines, b.markdown.notice)
	}
	return lines
}

// 各个入口只提供各自的标题和返回提示。正文、保存输出和分页共用同一布局。
func (model *transcriptState) transcriptDetailLines(screenWidth, screenHeight int, title, back string) []string {
	lines, _ := model.detailLayout(screenWidth, screenHeight, title, back)
	return lines
}

type detailMetrics struct{ top, count, rows, limit int }

func (model *transcriptState) detailLayout(screenWidth, screenHeight int, title, back string) ([]string, detailMetrics) {
	b := model.browser
	item := b.items[b.selected]
	width := max(8, screenWidth-4)
	resultStart := b.resultStart()
	body := ""
	if b.page != nil {
		body = b.page.body.Text
		if b.stream != "" {
			body = b.page.output.Text
		}
	} else if resultStart {
		body = item.Preview
	}
	activity := model.displayedActivity(item)
	if resultStart {
		if _, note := commandFailure(activity); note != "" {
			body = note + "\n\n" + body
		}
	}
	if b.pendingResult() {
		body = "Result not confirmed"
	} else if input, ok := b.displayedInput(); ok {
		body = input.body.Text + "\n\n" + body
	}
	if activity.Tool == protocol.ToolShell && b.stream == "" && b.source == protocol.TranscriptInput && activity.Status == "running" && activity.Recent != "" && !model.review.open {
		body += "\n\n" + activity.Recent
	}
	var lines []string
	if b.hasMarkdownDetail() {
		lines = make([]string, len(b.markdown.rows))
		for i, row := range b.markdown.rows {
			lines[i] = row.text
		}
		if b.page.body.Offset != 0 || b.page.body.NextOffset != b.page.body.TotalBytes {
			title += fmt.Sprintf(" · Raw excerpt %d–%d/%d", b.page.body.Offset, b.page.body.NextOffset, b.page.body.TotalBytes)
		} else if b.markdown.raw {
			title += " · Raw · r: Markdown"
		} else {
			title += " · Markdown · r: raw"
		}
	} else {
		lines = wrapApprovalDiff(commandDisplayText(body), width)
	}

	headers := []string{title}
	if activity.Tool == protocol.ToolAgent {
		if item.Agent != nil {
			activity.AgentStats = item.Agent.Stats
		}
		if bg := model.background; bg != nil && bg.Target.Invocation == activity.InvocationID && bg.Stats != nil {
			activity.AgentStats = bg.Stats
		}
		headers = append(headers, agentRows(agentDetails(activity), width)...)
	}
	headers = append(headers, b.detailNotices()...)
	headerLimit := max(1, screenHeight-3)
	if b.page == nil && !resultStart && body == "" {
		// 读取其他来源时没有结果预览，空行可以容纳读取状态和已确认的限制。
		lines = nil
		headerLimit = max(1, screenHeight-2)
	}
	var limits []string
	if note := resultVisibility(item.TranscriptResultNotes, item.CommandSequence != 0 && item.Activity.Truncated); note != "" {
		limits = append(limits, note)
	}
	if item.CoverageIncomplete {
		limits = append(limits, "Search range was limited")
	}
	if item.SummaryOnly {
		limits = append(limits, "Historical change summary; no saved diff")
	}

	// 短屏合并保存状态与分页说明，给结果限制留出空间。
	summary := item.Search
	if item.Activity.Tool == protocol.ToolMCP {
		summary = item.MCP
	}
	if b.stream == protocol.ToolStdout {
		summary = item.Stdout
	} else if b.stream == protocol.ToolStderr {
		summary = item.Stderr
	}
	savedPage := b.page != nil && b.stream != ""
	// 模型结果首页尚无正文时不能翻页。必要时把保存状态并入导航行，保留预览和两项限制。
	compactSaved := resultStart && b.page == nil && (summary.Readable || summary.Status == "unavailable") && len(headers)+1+len(limits) > headerLimit
	if savedPage && len(headers)+2+len(limits) > headerLimit {
		position := "More"
		if b.page.output.StoredEOF {
			position = "End"
		}
		stream := string(b.stream)
		status := " · " + summary.Status + " · " + position
		if b.stream == protocol.ToolSearchResult && ansi.StringWidth(stream+status) > width {
			stream = "search"
		}
		headers = append(headers, stream+status)
	} else if summary.Readable && !compactSaved {
		description := savedOutputDescription(summary)
		prefix := "Saved "
		if b.stream != "" {
			prefix = string(b.stream) + " · "
			description = prefix + description
		}
		if ansi.StringWidth(description) > width {
			description = prefix + savedOutputStatus(summary)
			if ansi.StringWidth(description) > width {
				description = prefix + summary.Status
			}
		}
		headers = append(headers, description)
		if savedPage {
			if b.page.output.StoredEOF {
				headers = append(headers, "End of saved content")
			} else {
				headers = append(headers, "More saved content")
			}
		}
	} else if summary.Status == "unavailable" && !compactSaved {
		headers = append(headers, "Saved output unavailable")
	}
	headers = append(headers, limits...)
	if activity.Tool == protocol.ToolShell {
		workdir := activity.Workdir
		if workdir == "" {
			workdir = "."
		}
		headers = append(headers, "Workdir: "+commandDisplayText(workdir))
		if !model.review.open || activity.ExitKnown || activity.ElapsedMillis > 0 {
			headers = append(headers, fmt.Sprintf("Elapsed: %d ms", activity.ElapsedMillis), fmt.Sprintf("stdout: %d bytes; stderr: %d bytes", activity.StdoutBytes, activity.StderrBytes))
		}
	}
	for i := range headers {
		headers[i] = truncateRunes(headers[i], width)
	}
	navigation := "↑/↓: scroll · PgUp/PgDn: page"
	if compactSaved {
		navigation = "←/→ view · Saved " + summary.Status
	} else if item.Kind == domain.TranscriptCall {
		navigation = "←/→: input/result"
		first, dual := readableOutput(item.TranscriptListItem)
		if first != "" {
			navigation += "/saved"
			if dual {
				navigation += " · Tab: stream"
			}
		}
		navigation += " · PgUp/PgDn: page"
		if dual && ansi.StringWidth(navigation) > width {
			navigation = "←/→: source · Tab: stream"
		}
	}
	if origin := inheritedOutputOrigin(item.TranscriptListItem); origin.Valid() {
		if resultStart {
			notice := "View saved output in its original session: /resume " + string(origin)
			for _, stream := range []struct {
				label   string
				summary protocol.ToolOutputSummary
			}{{"stdout", item.Stdout}, {"stderr", item.Stderr}, {"search", item.Search}, {"MCP", item.MCP}} {
				if stream.summary.SourceThreadID.Valid() {
					notice += "\n" + stream.label + ": " + savedOutputDescription(stream.summary)
				}
			}
			lines = append(wrapApprovalDiff(notice+"\n", width), lines...)
		}
	}
	headers = headers[:min(len(headers), headerLimit)]
	visible := max(1, screenHeight-len(headers)-2)
	scroll := max(0, min(model.detailScroll-b.markdown.first, len(lines)-visible))
	result := append(headers, lines[scroll:min(len(lines), scroll+visible)]...)
	limit := max(0, len(lines)-visible)
	if b.hasMarkdownDetail() && b.markdown.renderedRaw {
		limit = max(0, b.markdown.total-visible)
	}
	return append(result, truncateRunes(navigation, width), truncateRunes(back, width)), detailMetrics{len(headers), len(result) - len(headers), visible, limit}
}

func inheritedOutputOrigin(item protocol.TranscriptListItem) domain.ThreadID {
	for _, stream := range [...]protocol.ToolOutputSummary{item.Stdout, item.Stderr, item.Search, item.MCP} {
		if stream.SourceThreadID.Valid() {
			return stream.SourceThreadID
		}
	}
	return ""
}

func savedOutputDescription(summary protocol.ToolOutputSummary) string {
	return fmt.Sprintf("Saved %d bytes · %s", summary.SavedBytes, savedOutputStatus(summary))
}

func savedOutputStatus(summary protocol.ToolOutputSummary) string {
	if summary.Complete {
		return "complete"
	}
	return "partial prefix"
}

func (b transcriptBrowser) listHeight(height int, cancelling bool) int {
	height -= 3
	if cancelling {
		height--
	}
	if b.loading || len(b.items) == 0 {
		height--
	}
	if b.errorText != "" {
		height--
	}
	return max(0, height)
}
func (h *transcriptState) layoutDetail(w, height int, cancelling bool) {
	b := &h.browser
	if !h.detailOpen || h.review.open {
		return
	}
	b.rows = b.listHeight(height, cancelling)
	if b.detail {
		b.rows = max(0, height-3)
	}
	if b.rows == 0 {
		b.metrics = detailMetrics{}
		return
	}
	b.listTop = min(max(0, min(b.listTop, len(b.items)-b.rows)), b.selected)
	b.listTop = max(b.listTop, b.selected-b.rows+1)
	if !b.detail || b.selected >= len(b.items) {
		return
	}
	_, metrics := h.detailLayout(w, height, "", "")
	b.metrics = metrics
	if !b.loading {
		h.detailScroll = min(h.detailScroll, metrics.limit)
	}
}

func (h *transcriptState) detailArea(w, height int, cancelling bool) screenArea {
	b := &h.browser
	top, count := 1, min(b.rows, len(b.items)-b.listTop)
	if cancelling {
		top++
	}
	if b.detail {
		top, count = b.metrics.top, b.metrics.count
	}
	if height < 4 || b.loading || b.errorText != "" {
		return screenArea{}
	}
	return screenArea{0, top, w, min(height, top+count)}
}
