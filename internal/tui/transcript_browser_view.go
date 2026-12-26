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
	case domain.TranscriptImportedSummary, domain.TranscriptPromptContext, domain.TranscriptAsyncHookContext:
		return item.Text
	}
	return ""
}

// 实时活动只补充 Ctrl+O 尚无终态的调用。审阅与已确认结果始终使用快照。
func (model *transcriptState) displayedActivity(item transcriptDetailItem) protocol.ToolActivityPayload {
	a := item.Activity
	if !model.review.open && !hasToolResult(a) {
		if live := model.toolActivities[a.InvocationID].activity; live.Status == "running" {
			return live
		}
	}
	return a
}

func (model *transcriptState) transcriptToolTitle(item transcriptDetailItem) string {
	a := model.displayedActivity(item)
	status := a.Status
	if status == "waiting" && item.ExecutionAdmitted {
		status = "admitted"
	}
	return string(a.Tool) + " · " + status
}

func (model *transcriptState) renderTranscriptBrowser(screenWidth, screenHeight int, cancelling bool) string {
	b := model.browser
	width, visible := max(8, screenWidth-4), max(1, screenHeight-8)
	if !b.detail {
		lines := []string{"Transcript"}
		if cancelling {
			lines = append(lines, "Cancelling — waiting for cleanup")
		}
		start := max(0, b.selected-visible+1)
		for i := start; i < min(len(b.items), start+visible); i++ {
			item := b.items[i]
			marker := "  "
			if i == b.selected {
				marker = "> "
			}
			text := string(item.Kind) + ": " + item.Text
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
			lines = append(lines, truncateRunes(marker+commandDisplayText(strings.ReplaceAll(text, "\n", " ")), width))
		}
		if b.loading {
			lines = append(lines, "Loading…")
		} else if len(b.items) == 0 {
			lines = append(lines, "No conversation history")
		}
		if b.errorText != "" {
			lines = append(lines, b.errorText)
		}
		return strings.Join(lines, "\n") + "\n" + truncateRunes("↑/↓: select · Enter: details · PgUp/PgDn: page", width) + "\n" + truncateRunes("Ctrl+O/Esc: close", width) + "\n"
	}
	if b.selected >= len(b.items) {
		return "Details unavailable\n"
	}
	item := b.items[b.selected]
	title := string(item.Kind)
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
		if item.Activity.ExitKnown {
			title += fmt.Sprintf(" · exit=%d", item.Activity.ExitCode)
		}
	}
	lines := model.transcriptDetailLines(screenWidth, screenHeight, title, "Esc: transcript · Ctrl+O: close")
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
			notice += " · ← returns to model result"
		}
		lines = append(lines, notice)
	}
	if b.markdown.notice != "" {
		lines = append(lines, b.markdown.notice)
	}
	return lines
}

// 两个入口只提供各自的标题和返回提示。正文、保存输出和分页共用同一布局。
func (model *transcriptState) transcriptDetailLines(screenWidth, screenHeight int, title, back string) []string {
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
	if b.pendingResult() {
		body = "Result not confirmed"
	} else if input, ok := b.displayedInput(); ok {
		body = input.body.Text + "\n\n" + body
	}
	activity := model.displayedActivity(item)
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

	headers := append([]string{title}, b.detailNotices()...)
	headerLimit := max(1, screenHeight-3)
	if b.page == nil && !resultStart && body == "" {
		// 读取其他来源时没有结果预览，空行可以容纳读取状态和已确认的限制。
		lines = nil
		headerLimit = max(1, screenHeight-2)
	}
	var limits []string
	if item.ModelShortened {
		limits = append(limits, "Model saw a shortened result")
	}
	if item.CoverageIncomplete {
		limits = append(limits, "Search range was limited")
	}
	if item.SummaryOnly {
		limits = append(limits, "Historical change summary; no saved diff")
	}

	// 短屏合并保存状态与分页说明，给结果限制留出空间。
	summary := item.Search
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
			}{{"stdout", item.Stdout}, {"stderr", item.Stderr}, {"search", item.Search}} {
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
	return append(result, truncateRunes(navigation, width), truncateRunes(back, width))
}

func inheritedOutputOrigin(item protocol.TranscriptListItem) domain.ThreadID {
	for _, stream := range [...]protocol.ToolOutputSummary{item.Stdout, item.Stderr, item.Search} {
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
