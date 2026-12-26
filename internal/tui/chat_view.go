package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
)

// View 渲染确定性的聊天投影和已准备的多行输入布局。
func (model Model) View() string {
	view := model.chatView()
	if text := model.noticeText(); text != "" {
		if model.focus() == focusComposer && model.editor.composer.height <= maxCompactChatHeight {
			// 紧凑视图可能直接从输入框开始，不能用提醒替换光标所在行。
			return model.fitChatView(text, view)
		}
		_, tail, found := strings.Cut(view, "\n")
		if found {
			return ansi.Truncate(text, model.widthOrDefault(), "…") + "\n" + tail
		}
		return ansi.Truncate(text, model.widthOrDefault(), "…")
	}
	return view
}

func (model Model) chatView() string {
	switch model.focus() {
	case focusClosed:
		return model.renderSessionTitleClosed()
	case focusHandoffNotice:
		return model.modalWorkModeView(pickerWrapped(model.handoffNoticeText(), model.widthOrDefault(), model.heightOrDefault(), model.handoffNoticeScroll))
	case focusQuestion:
		return model.modalWorkModeView(model.renderQuestion())
	case focusHookTrust:
		return model.modalWorkModeView(model.renderHookTrust())
	case focusApproval:
		return model.modalWorkModeView(model.approval.render(model.widthOrDefault(), model.heightOrDefault(), model.turnStop != nil))
	case focusHelp:
		return model.modalWorkModeView(model.renderHelp())
	case focusChanges:
		return model.modalWorkModeView(model.renderChanges())
	case focusWorkspaceDiff:
		return model.renderWorkspaceDiff()
	case focusStatus:
		return model.modalWorkModeView(model.renderStatusPanel())
	case focusHooks:
		return model.modalWorkModeView(model.hooks.render(model.hookLayout()))
	case focusSkills:
		return model.modalWorkModeView(model.renderSkills())
	case focusCache:
		return model.modalWorkModeView(model.inspection.renderCachePanel(model.widthOrDefault(), model.heightOrDefault()))
	case focusContext:
		return model.modalWorkModeView(model.inspection.renderContextPanel(model.widthOrDefault(), model.heightOrDefault()))
	case focusPlugins:
		return model.modalWorkModeView(model.renderPlugins())
	case focusTasks:
		return model.modalWorkModeView(model.tasks.renderTasksPanel(model.widthOrDefault(), model.heightOrDefault()))
	case focusTranscript:
		return model.modalWorkModeView(model.history.renderTranscriptBrowser(model.widthOrDefault(), model.heightOrDefault(), model.turnStop != nil))
	case focusTitle:
		if model.title.editor != nil {
			return model.modalWorkModeView(model.renderSessionTitleEditor())
		}
	case focusPlanReview:
		return model.renderPlanReview()
	case focusRecalledSend:
		return model.renderRecalledSend()
	}
	if model.editor.composer.height <= maxCompactChatHeight {
		status := model.title.status()
		if model.planReview.starting != "" {
			status = "Starting plan implementation…"
		}
		if status == "" && model.errorSummary != "" {
			head, _ := domain.SplitInputHead(model.editor.composer.text)
			if head == "/"+modelCommandName || head == "/"+helpCommandName || head == "/"+changesCommandName || head == "/"+diffCommandName || isStatusSlash(head) ||
				head == "/rename" || isCreationSlash(head) || head == "/"+rewindCommandName || model.workMode.enabled {
				status = "Error: " + model.errorSummary
			}
		}
		if status == "" {
			status = model.selectionStatus()
		}
		if status == "" {
			status = model.promptHookStatus()
		}
		if status == "" {
			status = model.sessionStartStatus
			if model.compaction.sessionStart.present() {
				status = model.compactionMessage()
			}
		}
		if status != "" {
			if model.creation.wrapped != "" {
				status = model.handoffStatus() + status
			}
			return model.fitChatView(status, model.composerStatusView(model.editor.composer.inputView(model.chatComposerEditable()), false))
		}
		footer := model.composerStatusView(model.editor.composer.view(model.chatComposerEditable()), false)
		if prefix := model.handoffStatus() + model.title.line(); prefix != "" {
			return model.fitChatView(prefix, footer)
		}
		return footer
	}
	var view strings.Builder
	_, _ = fmt.Fprintf(&view, "EasyCode %s\n", model.version)
	view.WriteString(model.handoffStatus())
	if line := model.title.line(); line != "" {
		view.WriteString(ansi.Truncate(line, model.widthOrDefault(), "…") + "\n")
	}
	if status := model.title.status(); status != "" {
		view.WriteString(ansi.Truncate(status, model.widthOrDefault(), "…") + "\n")
	}
	if model.turnStop != nil {
		view.WriteString("Cancelling — waiting for cleanup\n")
	}
	if model.planReview.starting != "" {
		view.WriteString("Starting plan implementation…\n")
	}
	if model.stopStatus != "" {
		view.WriteString(ansi.Truncate(model.stopStatus, model.widthOrDefault(), "…") + "\n")
	}
	if status := model.promptHookStatus(); status != "" {
		view.WriteString(ansi.Truncate(status, model.widthOrDefault(), "…") + "\n")
	}
	if model.sessionStartStatus != "" {
		view.WriteString(ansi.Truncate(model.sessionStartStatus, model.widthOrDefault(), "…") + "\n")
	}
	if status := model.compactionMessage(); status != "" {
		view.WriteString(ansi.Hardwrap(status, model.widthOrDefault(), true))
		view.WriteByte('\n')
	}
	layout := model.auxiliaryLayout(model.editor.candidateRows())
	for _, line := range model.effort.notice[:layout.effortRows] {
		view.WriteString(ansi.Truncate(line, model.widthOrDefault(), "…"))
		view.WriteByte('\n')
	}
	if model.history.reasoning.notice != "" {
		view.WriteString(ansi.Truncate(model.history.reasoning.notice, model.widthOrDefault(), "…") + "\n")
	}
	if status := model.reasoningStatus(); status != "" && !layout.borrowThinking {
		view.WriteString(ansi.Truncate(status, model.widthOrDefault(), "…") + "\n")
	}
	view.WriteString("\n")
	lines := model.history.markdown.lines
	start, end := model.history.reading.visibleRange(len(lines), layout.transcriptRows)
	lines = lines[start:end]
	if model.history.reading.notice != "" {
		view.WriteString(ansi.Truncate(model.history.reading.notice, model.widthOrDefault(), "…") + "\n")
	} else if model.history.reading.newContent {
		view.WriteString(ansi.Truncate("New content · PgDn to return to live output", model.widthOrDefault(), "…") + "\n")
	} else if model.history.reading.detached {
		view.WriteString(ansi.Truncate("Reading history · PgDn to return to live output", model.widthOrDefault(), "…") + "\n")
	}
	view.WriteString(strings.Join(lines, "\n"))
	if len(lines) > 0 {
		view.WriteByte('\n')
	}
	if layout.patchRows > 0 {
		model.history.patch.preview.render(&view, layout.patchRows, model.history.markdown.color)
	}

	if model.errorSummary != "" {
		_, _ = fmt.Fprintf(&view, "Error: %s\n", model.errorSummary)
	} else if model.selectionNotice != "" {
		view.WriteString(model.selectionStatus() + "\n")
	}
	view.WriteString("\n")
	return model.fitChatView(view.String(), model.chatFooter(layout))
}

func (model Model) selectionStatus() string {
	if model.selectionNotice == "" {
		return ""
	}
	return ansi.Hardwrap(model.selectionNotice, model.widthOrDefault(), true)
}

func truncateRunes(value string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(value, width, "…")
}
