package tui

import (
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func (h *transcriptState) startTurn() {
	h.sampleIndex = 0
	h.patch = patchDraft{}
	h.preInputs = make(map[string]protocol.HookActivityPayload)
	h.postHooks = make(map[string]protocol.PostHookCommittedPayload)

	notice := ""
	if h.reasoning.failed {
		switch h.reasoning.disposition {
		case protocol.SampleNotCommitted:
			notice = "Previous unsaved reasoning excerpt released"
		case protocol.SampleUncertain:
			notice = "Previous uncertain reasoning excerpt released"
		case protocol.SampleDurable:
			notice = "Previous saved reasoning preview released"
		}
	}
	// 新回合只释放上轮的临时推理，已提交的选择和仍有效的在途读取归浏览器。
	b := &h.browser
	if h.detailOpen && h.reasoning.failed && b.selected < len(b.items) {
		current := b.items[b.selected]
		if b.detail && h.reasoningPreviewForItem(current) != nil {
			b.invalidate()
			b.detail = false
			b.page = nil
			b.markdown = transcriptMarkdownDetail{}
		}
		kept := b.items[:0]
		b.selected = 0
		for _, row := range b.items {
			if !row.temporary.live {
				if row.Cursor == current.Cursor {
					b.selected = len(kept)
				}
				kept = append(kept, row)
			}
		}
		b.items = kept
	}
	h.reasoning = activeReasoning{notice: notice}
}

// commitSample 只在真实采样提交后推进共享游标。取消可能抑制草稿收齐事件。
func (h *transcriptState) commitSample(payload protocol.TranscriptCommittedPayload) (*detailRead, error) {
	if payload.Origin != protocol.TranscriptCommitSample {
		return nil, nil
	}
	if payload.Sample.SampleIndex != h.sampleIndex {
		return nil, fmt.Errorf("commit sample is stale or unknown")
	}
	read, err := h.commitReasoning(payload)
	if err != nil {
		return nil, err
	}
	h.patch = patchDraft{}
	h.sampleIndex++
	return read, nil
}

func (h *transcriptState) resolveSample(payload protocol.TurnFailedPayload) error {
	if payload.Resolution == nil {
		if h.patch.stream.Pending() {
			return fmt.Errorf("patch sample is unresolved")
		}
		return h.reasoning.stream.Complete()
	}
	if payload.Resolution.SampleIndex != h.sampleIndex {
		return fmt.Errorf("failed sample is stale or unknown")
	}
	return h.resolveReasoning(*payload.Resolution)
}

func (h *transcriptState) appendInput(payload protocol.UserInputCommittedPayload) {
	text := payload.Text

	if payload.Skill != nil {
		text += "\nSkill loaded: " + payload.Skill.Name + " (" + payload.Skill.Source.ID() + ")"
	}
	text += fileSummaryText(payload.Files)
	h.transcript = append(h.transcript, transcriptMessage{role: "User", text: text})
	h.assistantItem = -1
}

func (h *transcriptState) appendDelta(payload protocol.AssistantTextDeltaPayload) {
	if h.assistantItem < 0 {
		h.nextTextID++
		h.transcript = append(h.transcript, transcriptMessage{role: "Assistant", local: h.nextTextID})
		h.assistantItem = len(h.transcript) - 1
	}
	item := &h.transcript[h.assistantItem]
	item.excerpt = item.excerpt || len(item.text)+len(payload.Text) > 64<<10
	total := len(item.text) + len(payload.Text)
	item.text = appendProvisionalText(item.text, payload.Text)
	item.sourceStart += total - len(item.text)
}

func hasToolResult(activity protocol.ToolActivityPayload) bool {
	return activity.Status != "waiting" && activity.Status != "running"
}

// 快照发布先于通知。终态覆盖启动，单独的准入只确认启动。
func (b *transcriptBrowser) pruneToolLists(id string, call *protocol.TranscriptListItem, kind protocol.EventKind) (protocol.TranscriptCursor, bool) {
	return b.pruneCallLists(id, call, func(item protocol.TranscriptListItem) bool {
		return hasToolResult(item.Activity) || kind == protocol.EventToolStarted && item.ExecutionAdmitted
	})
}

// applyTool 把实时进度留在当前投影，只有调用状态改变时才替换关联的查询。
func (h *transcriptState) applyTool(event protocol.Event, turn domain.TurnID) (*detailRead, string) {
	payload, err := protocol.DecodeToolActivity(event)
	if err != nil || event.TurnID != turn || h.toolClosed[payload.InvocationID] {
		return nil, "stream_protocol_error: invalid command activity"
	}
	var terminalPayload protocol.ToolTerminalPayload
	if event.Kind == protocol.EventToolTerminal {
		terminalPayload, err = protocol.DecodeToolTerminal(event)
		if err != nil {
			return nil, "stream_protocol_error: invalid tool terminal"
		}
	}
	if h.toolItems == nil {
		h.toolItems = make(map[string]int)
		h.toolClosed = make(map[string]bool)
	}
	index, exists := h.toolItems[payload.InvocationID]
	if !exists {
		if event.Kind != protocol.EventToolStarted && event.Kind != protocol.EventToolReady {
			return nil, "stream_protocol_error: command has not started"
		}
		index = len(h.transcript)
		h.toolItems[payload.InvocationID] = index
		h.transcript = append(h.transcript, transcriptMessage{role: "Command"})
	} else if event.Kind == protocol.EventToolReady || (event.Kind == protocol.EventToolStarted && h.toolActivities[payload.InvocationID].activity.Status != "waiting") {
		return nil, "stream_protocol_error: duplicate command start"
	}
	if event.Kind == protocol.EventToolTerminal {
		h.toolClosed[payload.InvocationID] = true
	}
	h.transcript[index].activity = &payload
	if event.Kind == protocol.EventToolStarted {
		h.transcript[index].admitted = true
	}
	if event.Kind == protocol.EventToolTerminal {
		h.transcript[index].preview = terminalPayload.ResultPreview
		h.transcript[index].saving = savingNotice(terminalPayload.Stdout.Summary, terminalPayload.Stderr.Summary, terminalPayload.Search.Summary)
	}
	if h.toolActivities == nil {
		h.toolActivities = make(map[string]toolActivityState)
	}
	if event.Kind == protocol.EventToolTerminal {
		delete(h.toolActivities, payload.InvocationID)
	} else {
		h.toolActivities[payload.InvocationID] = toolActivityState{activity: payload}
	}
	if h.review.open && event.Kind != protocol.EventToolProgress && (payload.Tool == protocol.ToolShell || payload.Tool == protocol.ToolPatch || payload.Tool == protocol.ToolWrite) {
		h.review.dirty = true
	}
	if event.Kind == protocol.EventToolStarted || event.Kind == protocol.EventToolTerminal {
		if h.review.open {
			h.reviewToolCommitted(payload.InvocationID, event.Kind)
			return nil, ""
		}
		b := &h.browser
		item, selected := b.currentCall(payload.InvocationID)
		cursor, confirmed := b.pruneToolLists(payload.InvocationID, item, event.Kind)
		if confirmed {
			return nil, ""
		}
		if item != nil {
			item.Activity = payload
			if event.Kind == protocol.EventToolStarted {
				item.ExecutionAdmitted = true
			} else {
				item.Preview = terminalPayload.ResultPreview
				item.ModelShortened = payload.Truncated
				item.Stdout, item.Stderr, item.Search = terminalPayload.Stdout.Summary, terminalPayload.Stderr.Summary, terminalPayload.Search.Summary
			}
		}
		b.invalidateSource(payload.InvocationID, protocol.TranscriptResult, false)
		if h.detailOpen && b.detail && selected && (b.source == protocol.TranscriptResult || b.stream != "") {
			b.offset, b.previous = 0, nil
			return h.loadTranscriptDetail(), ""
		}
		return h.refreshChangedList(cursor), ""
	}

	return nil, ""
}
