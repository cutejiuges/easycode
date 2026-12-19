package tui

import (
	"fmt"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func savedContextTitle(item protocol.TranscriptListItem) string {
	switch item.Kind {
	case domain.TranscriptSessionStartContext:
		return "SessionStart (" + string(item.SessionStartSource) + ") · Saved model context"
	case domain.TranscriptPromptContext, domain.TranscriptAsyncHookContext:
		return item.Text
	}
	return ""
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
				text = string(item.Activity.Tool) + " · " + item.Activity.Status + " · " + item.Activity.Summary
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
		title = string(item.Activity.Tool) + " · " + item.Activity.Status
		if item.Activity.ExitKnown {
			title += fmt.Sprintf(" · exit=%d", item.Activity.ExitCode)
		}
	}
	b.errorText = b.detailNotice()
	body := item.Preview
	if b.page != nil {
		body = b.page.body.Text
		if b.stream != "" {
			body = b.page.output.Text
		}
	}
	if item.Activity.Tool == protocol.ToolShell && b.stream == "" && b.source == protocol.TranscriptResult && b.offset == 0 {
		inputKey := transcriptPageKey{invocation: item.Activity.InvocationID, kind: transcriptBodyPage, cursor: item.Cursor, source: protocol.TranscriptInput}
		if cached, ok := b.cache.lookup(inputKey); ok {
			body = cached.body.Text + "\n\n" + body
		}
	}
	if item.Activity.Tool == protocol.ToolShell && b.stream == "" && b.source == protocol.TranscriptInput && item.Activity.Status == "running" {
		activity := item.Activity
		if live, ok := model.toolActivities[activity.InvocationID]; ok {
			activity = live.activity
		}
		if activity.Recent != "" {
			body += "\n\n" + activity.Recent
		}
	}
	var lines []string
	if (item.Kind == domain.TranscriptAssistant || item.Kind == domain.TranscriptReasoning) && b.source != protocol.TranscriptStopHooks && b.page != nil {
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
	if b.markdown.notice != "" {
		headers = append(headers, b.markdown.notice)
	}
	if item.Activity.Tool == protocol.ToolShell {
		activity := item.Activity
		if live, ok := model.toolActivities[activity.InvocationID]; ok {
			activity = live.activity
		}
		workdir := activity.Workdir
		if workdir == "" {
			workdir = "."
		}
		headers = append(headers, "Workdir: "+commandDisplayText(workdir), fmt.Sprintf("Elapsed: %d ms", activity.ElapsedMillis), fmt.Sprintf("stdout: %d bytes; stderr: %d bytes", activity.StdoutBytes, activity.StderrBytes))
	}
	if item.ModelShortened {
		headers = append(headers, "Model saw a shortened result")
	}
	if item.CoverageIncomplete {
		headers = append(headers, "Search range was limited")
	}
	if item.SummaryOnly {
		headers = append(headers, "Historical change summary; no saved diff")
	}
	summary := item.Search
	if b.stream == protocol.ToolStdout {
		summary = item.Stdout
	} else if b.stream == protocol.ToolStderr {
		summary = item.Stderr
	}
	if summary.Readable {
		headers = append(headers, savedOutputDescription(summary))
	} else if summary.Status == "unavailable" {
		headers = append(headers, "Saved output unavailable")
	}
	if b.page != nil && b.stream != "" && b.page.output.StoredEOF {
		headers = append(headers, "End of saved content")
	}
	if b.loading {
		headers = append(headers, "Loading…")
	}
	if b.errorText != "" {
		if item.Kind == domain.TranscriptReasoning {
			headers = append(headers, b.errorText)
		} else {
			headers = append(headers, b.errorText+" · ← returns to model result")
		}
	}
	for i := range headers {
		headers[i] = truncateRunes(headers[i], width)
	}
	navigation := "←/→: input/result/saved · PgUp/PgDn: page"
	if origin := inheritedOutputOrigin(item.TranscriptListItem); savedContextTitle(item.TranscriptListItem) != "" {
		navigation = "↑/↓: scroll · PgUp/PgDn: page"
	} else if origin.Valid() {
		navigation = "←/→: input/result · PgUp/PgDn: page"
		if b.source == protocol.TranscriptResult && b.offset == 0 {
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
	visible = max(1, screenHeight-len(headers)-2)
	scroll := min(model.detailScroll-b.markdown.first, max(0, len(lines)-visible))
	return strings.Join(headers, "\n") + "\n" + strings.Join(lines[scroll:min(len(lines), scroll+visible)], "\n") + "\n" + truncateRunes(navigation, width) + "\n" + truncateRunes("Esc: transcript · Ctrl+O: close", width) + "\n"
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
	status := "partial prefix"
	if summary.Complete {
		status = "complete"
	}
	return fmt.Sprintf("Saved %d bytes · %s", summary.SavedBytes, status)
}
