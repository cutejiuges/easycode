package tui

import (
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

func (h *transcriptState) startTurn() {
	h.sampleIndex = 0
	h.agentStarts = [domain.MaxAgentStarts]string{}
	h.uncertainToolNotice = ""
	h.folds.selected = foldKey{}
	h.sampleStartID = h.nextTextID
	h.main.liveBytes = 0
	h.livePrompt = protocol.TranscriptPrompt{}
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
	h.mapLiveText(payload)
	if text := payload.Sample.Text; text.State == domain.TextExact && text.LiveBytes > 64<<10 && text.LiveBytes == uint64(h.main.liveBytes) {
		if item, _, ok := text.Locate(text.LiveBytes - 1); ok {
			h.main.liveTail = protocol.TranscriptCursor{Sequence: payload.Sequence, Item: item}
		}
	}
	if payload.Sample.Text.LiveBytes == 0 && payload.Sample.ItemCount > uint32(len(payload.Sample.Bindings)) {
		h.reading.changed(transcriptAnchor{})
	}
	h.sampleIndex++
	h.sampleStartID = h.nextTextID
	h.main.liveBytes = 0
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
	if committed := payload.Resolution.Committed; committed != nil {
		before := h.reading.anchor
		h.mapLiveText(*committed)
		if before.key.local != 0 && h.reading.anchor.key.cursor.Valid() {
			h.reading.committedPosition = h.reading.anchor
			h.reading.anchor = before
			h.reading.notice = "Saved · display refresh failed · Ctrl+O"
		}
	} else if h.reading.detached && h.reading.anchor.key.local != 0 {
		h.reading.notice = "Exact position unavailable"
	}
	return h.resolveReasoning(*payload.Resolution)
}

func (h *transcriptState) appendInput(payload protocol.UserInputCommittedPayload) {
	text := payload.Text

	if payload.Skill != nil {
		text += "\nSkill loaded: " + payload.Skill.Name + " (" + payload.Skill.Source.ID() + ")"
	}
	text += fileSummaryText(payload.Files)
	h.nextTextID++
	h.transcript = append(h.transcript, transcriptMessage{role: "User", local: h.nextTextID, inputID: payload.InputID, text: text})
	h.reading.changed(transcriptAnchor{key: markdownViewKey{local: h.nextTextID}, inputID: payload.InputID})
	h.assistantItem = -1
}

func (h *transcriptState) appendDelta(payload protocol.AssistantTextDeltaPayload) {
	if h.assistantItem < 0 {
		h.nextTextID++
		h.transcript = append(h.transcript, transcriptMessage{role: "Assistant", local: h.nextTextID, sourceStart: h.main.liveBytes})
		h.assistantItem = len(h.transcript) - 1
	}
	item := &h.transcript[h.assistantItem]
	h.reading.changed(transcriptAnchor{key: markdownViewKey{local: item.local}, source: h.main.liveBytes})
	h.main.liveBytes += len(payload.Text)
	item.excerpt = item.excerpt || len(item.text)+len(payload.Text) > 64<<10
	total := len(item.text) + len(payload.Text)
	item.text = appendProvisionalText(item.text, payload.Text)
	item.sourceStart += total - len(item.text)
}

// 退出画面替换整个转录。保留已有的副作用提醒，按启动顺序列出仍缺少父结果的项。
func (h *transcriptState) controlClosedNotice() string {
	notice := h.uncertainToolNotice
	if notice == "" {
		notice = "Conversation control closed unexpectedly"
	}
	for i, id := range h.agentStarts {
		if live := h.toolActivities[id]; live.agent != nil && !hasToolResult(live.activity) {
			notice += "\n" + agentLabel(live.activity.Target, i+1) + " · Result not confirmed"
		}
	}
	return notice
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
func (m *Model) applyTool(event protocol.Event) (*detailRead, string) {
	h := &m.history
	var terminalPayload protocol.ToolTerminalPayload
	var payload protocol.ToolActivityPayload
	var err error
	if event.Kind == protocol.EventToolTerminal {
		terminalPayload, err = protocol.DecodeToolTerminal(event)
		payload = terminalPayload.ToolActivityPayload
	} else {
		payload, err = protocol.DecodeToolActivity(event)
	}
	if err != nil || event.TurnID != m.activeTurnID || h.toolClosed[payload.InvocationID] {
		return nil, "stream_protocol_error: invalid command activity"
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
		h.nextTextID++
		h.transcript = append(h.transcript, transcriptMessage{role: "Command", local: h.nextTextID})
	} else if event.Kind == protocol.EventToolReady || (event.Kind == protocol.EventToolStarted && h.toolActivities[payload.InvocationID].activity.Status != "waiting") {
		return nil, "stream_protocol_error: duplicate command start"
	}
	if event.Kind == protocol.EventToolTerminal {
		h.toolClosed[payload.InvocationID] = true
		// 历史换页和同组后续取消都不能覆盖已确认的核实提醒。
		if payload.Status == string(tool.ResultOutcomeUncertain) {
			switch payload.Tool {
			case protocol.ToolMCP:
				h.uncertainToolNotice = "MCP outcome is uncertain. Verify effects before retrying."
			case protocol.ToolShell:
				_, h.uncertainToolNotice = commandFailure(payload)
			}
		}
	}
	if h.reading.detached && (h.transcript[index].activity == nil || *h.transcript[index].activity != payload) {
		h.reading.activityChanged = true
	}
	h.transcript[index].activity = &payload
	if event.Kind == protocol.EventToolStarted {
		h.transcript[index].admitted = true
	}
	if event.Kind == protocol.EventToolTerminal {
		if a := h.toolActivities[payload.InvocationID].agent; a != nil {
			h.settleAgentRow(index, a)
		}
		h.transcript[index].preview = terminalPayload.ResultPreview
		h.transcript[index].saving = savingNotice(terminalPayload.Stdout.Summary, terminalPayload.Stderr.Summary, terminalPayload.Search.Summary, terminalPayload.MCP.Summary)
	}
	if h.toolActivities == nil {
		h.toolActivities = make(map[string]toolActivityState)
	}
	if event.Kind == protocol.EventToolTerminal {
		delete(h.toolActivities, payload.InvocationID)
	} else {
		live := toolActivityState{activity: payload}
		if event.Kind == protocol.EventToolStarted && payload.Tool == protocol.ToolAgent {
			live.agent = h.startAgent(event, payload, &h.transcript[index])
		}
		h.toolActivities[payload.InvocationID] = live
	}
	if event.Kind == protocol.EventToolTerminal || event.Kind == protocol.EventToolStarted {
		m.observeCommand(payload)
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
		if item != nil && payload.Tool == protocol.ToolAgent && event.Kind == protocol.EventToolStarted {
			h.observeAgentResult(*item)
		}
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
				item.Stdout, item.Stderr, item.Search, item.MCP = terminalPayload.Stdout.Summary, terminalPayload.Stderr.Summary, terminalPayload.Search.Summary, terminalPayload.MCP.Summary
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

func (h *transcriptState) mapLiveText(payload protocol.TranscriptCommittedPayload) {
	if !h.reading.detached {
		return
	}
	for _, target := range []*transcriptAnchor{&h.reading.anchor, &h.reading.unread} {
		if target.key.local == 0 || target.invocation != "" || target.inputID.Valid() || target.key.local <= h.sampleStartID {
			continue
		}
		item, offset, ok := payload.Sample.Text.Locate(uint64(target.source))
		if !ok {
			if target == &h.reading.unread {
				h.reading.unread = transcriptAnchor{}
			} else {
				h.reading.notice = "Exact position unavailable"
			}
			continue
		}
		target.key = markdownViewKey{cursor: protocol.TranscriptCursor{Sequence: payload.Sequence, Item: item}}
		target.source = int(offset)
		if h.detailOpen && h.browser.waitingForEntry && !h.browser.detail && target == &h.reading.anchor {
			h.browser.waitingForEntry = false
			h.browser.listDirty = true
			h.browser.selection = reasoningKey{}
			h.browser.entryCursor = target.key.cursor
			h.browser.entrySource = target.key.cursor
			h.browser.entryOffset = int(offset)
		}
	}
}
