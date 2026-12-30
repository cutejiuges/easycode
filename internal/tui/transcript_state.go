package tui

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
	tea "github.com/charmbracelet/bubbletea"
)

// 交接只冻结可见行，保留每行的消息归属和正文位置。
type transcriptHandoffRow struct {
	text   string
	anchor transcriptAnchor
}

// mainTranscript 持有最新五十个逻辑项；未提交增量与查询快照分开拥有。
type mainTranscript struct {
	liveTail     protocol.TranscriptCursor
	older, newer bool
	move         navigation
	liveBytes    int

	initialReady       bool
	hydrationEpoch     uint64
	awaitingProjection bool
	hydrating          bool
	hydrationCancel    context.CancelFunc
	attempted          map[protocol.TranscriptCursor]hydrationState
	handoff            []transcriptHandoffRow
	generation         uint64
	sequence           uint64
	checkpoint         uint64
	request            *operationHandle
	through            uint64
	items              []transcriptMessage
}
type mainTranscriptReply struct {
	afterCompaction bool
	generation      uint64
	page            protocol.TranscriptListPage
	err             error
}

func (model Model) initialTranscriptQuery() tea.Cmd {
	if model.history.main.initialReady {
		return nil
	}
	return model.queryMainTranscript(false)
}

// LoadInitialTranscript 显式取得目标首个有界主线页，失败时不得提供可接管的模型。
func (model Model) LoadInitialTranscript(ctx context.Context) (Model, error) {
	thread := model.history.browser.thread
	if ctx == nil || ctx.Err() != nil || !model.scope.valid() || model.scope.threadID != thread || model.history.browser.queries == nil || model.outputs == nil {
		return Model{}, fmt.Errorf("resumed conversation is not ready")
	}
	page, err := model.history.browser.queries.ListTranscript(ctx, mainTranscriptQuery(thread, 0))
	if err != nil || ctx.Err() != nil || !validMainPage(page, 0) {
		return Model{}, fmt.Errorf("initial conversation history is unavailable")
	}
	model.history.main.invalidate()
	model.history = model.history.applyMainTranscript(page)
	model.history.main.initialReady = true
	model.history.main.awaitingProjection = false
	model.prepareChatRows()
	if err := ctx.Err(); err != nil {
		return Model{}, err
	}
	return model, nil
}

func mainTranscriptQuery(thread domain.ThreadID, sequence uint64) protocol.TranscriptListQuery {
	return protocol.TranscriptListQuery{Mode: protocol.TranscriptMain, ThreadID: thread, Through: sequence, Limit: 50}
}

func validMainPage(page protocol.TranscriptListPage, through uint64) bool {
	if page.Validate() != nil {
		return false
	}
	for _, item := range page.Items {
		if through != 0 && item.Cursor.Sequence > through {
			return false
		}
		switch item.Kind {
		case domain.TranscriptImportedSummary, domain.TranscriptCompaction, domain.TranscriptAssistant, domain.TranscriptCall, domain.TranscriptNotRun, domain.TranscriptUser, domain.TranscriptHook:
		default:
			return false
		}
	}
	return true
}

func (model Model) queryMainTranscript(afterCompaction bool) tea.Cmd {
	queries, thread := model.history.browser.queries, model.history.browser.thread
	handle, generation, through := model.history.main.request, model.history.main.generation, model.history.main.through
	if queries == nil || handle == nil {
		return nil
	}
	return model.operation(handle, func(ctx context.Context) tea.Msg {
		page, err := queries.ListTranscript(ctx, mainTranscriptQuery(thread, through))
		return mainTranscriptReply{generation: generation, page: page, err: err, afterCompaction: afterCompaction}
	}, mainTranscriptReply{generation: generation, err: context.Canceled})
}

func (main *mainTranscript) retireRequest() {
	if main.request != nil {
		main.request.revoke()
		main.request = nil
	}
}

func (main *mainTranscript) invalidate() {
	main.cancelMove()
	main.retireRequest()
	main.resetHydration()
	main.generation++
	main.awaitingProjection = false
	main.handoff = nil
}

// replaceMain 同时替换首屏或提交读取与补读。压缩读取最新页，不剥离当前回合的临时内容。
func (model Model) replaceMain(through uint64) (tea.Model, tea.Cmd) {
	h := &model.history
	move := h.main.move
	returning := move.handle != nil && (move.kind == latestPage || move.kind == bodyPage && move.distance == 0)
	anchor := h.reading.anchor.key.cursor
	historyWindow := h.main.older || h.main.newer || len(h.main.items) >= 50
	if h.reading.detached && through > 0 && (returning || historyWindow && anchor.Valid() && anchor.Sequence < through) {
		h.main.retireRequest()
		h.main.handoff = nil
		h.main.sequence = through
		h.retainVisibleTools()
		h.main.through = through
		h.main.newer = true
		h.reading.freeBottom = true
		h.dropNeighbor()
		h.transcript = nil
		h.assistantItem = -1
		h.toolItems = nil
		h.toolClosed = nil
		h.toolActivities = nil
		detail := model.readDetail(h.refreshDetailList())
		if returning {
			// 尾页可能已经取完，此时旧回执不能替新提交确认已读。
			latest := model.jumpHistory(latestPage, transcriptAnchor{})
			return model, tea.Batch(detail, latest)
		}
		return model, detail
	}
	model.history.main.invalidate()
	model.history.main.through = through
	model.history.main.request = &operationHandle{}
	var list *detailRead
	if through != 0 {
		model.history.main.sequence = through
		list = model.history.refreshDetailList()
		start, end := model.history.reading.visibleRange(len(model.history.markdown.lines), model.transcriptHeight())
		for i := start; i < end; i++ {
			model.history.main.handoff = append(model.history.main.handoff, transcriptHandoffRow{
				text: model.history.markdown.lines[i], anchor: model.history.reading.anchors[i],
			})
		}
		// 已解决标记仅在当前主线交接，绝不从执行结果反推授权。
		model.history.retainVisibleTools()
		model.history.transcript = nil
		model.history.assistantItem = -1
		model.history.toolItems = nil
		model.history.toolClosed = nil
		model.history.toolActivities = nil
	}
	return model, tea.Batch(model.queryMainTranscript(through == 0), model.readDetail(list))
}

func (model Model) receiveMainTranscript(reply mainTranscriptReply) (tea.Model, tea.Cmd) {
	model.history.main.retireRequest()
	if reply.err != nil || !validMainPage(reply.page, model.history.main.through) {
		model.history.main.handoff = nil
		model.errorSummary = "History refresh failed"
		return model, nil
	}
	if h := &model.history; h.reading.detached && h.reading.anchor.key.cursor.Valid() && len(reply.page.Items) > 0 && h.reading.anchor.key.cursor.Before(reply.page.Items[len(reply.page.Items)-1].Cursor) {
		h.main.handoff = nil
		h.main.newer = true
		h.reading.freeBottom = true
		return model, nil
	}
	model.history = model.history.applyMainTranscript(reply.page)
	h := &model.history
	tail := h.main.liveTail
	h.main.liveTail = protocol.TranscriptCursor{}
	if !h.reading.detached && !reply.afterCompaction && tail.Valid() && len(h.main.items) > 0 && h.main.items[len(h.main.items)-1].cursor == tail {
		if cmd, entered := model.tailBody(); entered {
			return model, cmd
		}
	}
	if h.reading.detached && h.reading.anchor.key.cursor.Valid() && !reply.afterCompaction {
		a := h.reading.anchor
		if item, ok := h.mainItem(a.key.cursor); ok {
			h.reading.frozen = nil
			if item.truncatedText && item.textBytes > 64<<10 && uint64(a.source) < item.textBytes {
				cmd, _ := model.enterRange(a, 1, false)
				return model, cmd
			}
		}
	}
	if reply.afterCompaction {
		read := model.history.refreshContextTranscript(model.history.main.checkpoint)
		return model, model.readDetail(read)
	}
	return model, nil
}

func (model transcriptState) applyMainTranscript(page protocol.TranscriptListPage) transcriptState {
	model.browser.discard(func(p cachedTranscriptPage) bool { return p.key.kind == transcriptAdjacentPage })
	model.browser.bodyRange = transcriptPageKey{}
	return model.installWindow(page, true)
}
func (model transcriptState) installWindow(page protocol.TranscriptListPage, latest bool) transcriptState {
	model.main.older = page.NextBefore.Valid()
	model.main.newer = false
	model.main.retireRequest()
	if !latest {
		model.main.handoff = nil
	}
	messages := make([]transcriptMessage, 0, len(page.Items))
	for i := len(page.Items) - 1; i >= 0; i-- {
		item := page.Items[i]
		if t := item.Thinking; t != nil && model.reading.anchor.key.thinking && model.reading.anchor.key.cursor == t.Cursor {
			model.reading.anchor.key.cursor = item.Cursor
		}
		message := transcriptMessage{thinking: item.Thinking, text: item.Text, cursor: item.Cursor, more: item.More, textBytes: item.TextBytes, prompt: item.Prompt, inputID: item.InputID}
		switch item.Kind {
		case domain.TranscriptImportedSummary:
			message.role = "Summary"
		case domain.TranscriptCompaction:
			// 查询最新页可能同时带回后续样本。只有实际 checkpoint 能截断旧提交。
			if latest {
				model.main.checkpoint = item.Cursor.Sequence
				if len(messages) > 0 {
					model.main.older = true
				}
				messages = messages[:0]
			}
			message.role = "Compaction"
		case domain.TranscriptUser:
			message.role = "User"
			message.text += fileSummaryText(item.Files)
			message.truncatedText = item.TextBytes > uint64(len(item.Text))
			message.more = message.truncatedText
		case domain.TranscriptHook:
			message.role = "Hook"
		case domain.TranscriptAssistant:
			message.role = "Assistant"
			message.presentation = item.Presentation
			message.truncatedText = item.TextBytes > uint64(len(item.Text))
			if item.TextBytes > 64<<10 {
				model.main.recordHydration(item.Cursor, hydrationPaged)
			}
		case domain.TranscriptNotRun:
			message.role = "Not run"
		case domain.TranscriptCall:
			message.admitted = item.ExecutionAdmitted
			activity := item.Activity
			message.activity = &activity
			if activity.Tool == protocol.ToolAgent {
				message.agentNumber = model.agentNumber(activity.InvocationID)
				model.observeAgentResult(item)
			}
			if item.PreHook != nil {
				summary := *item.PreHook
				message.hook = &summary
			}
			if item.PostHook != nil {
				summary := *item.PostHook
				message.hook = &summary
				message.postSequence = item.DetailSequence
			}
			if old, ok := model.mainItem(item.Cursor); ok && old.activity != nil && old.activity.InvocationID == item.Activity.InvocationID {
				// 原生游标不随本地结算推进，邻页拼接时仍可能带回同一调用的旧回执。
				if old.notes.ResultSequence() > item.ResultSequence() {
					messages = append(messages, old)
					continue
				}
				message.approval = old.approval
			}
			message.preview, message.previewMore = item.Preview, item.PreviewMore
			message.command, message.commandMore = item.Command, item.CommandMore
			message.notes = item.TranscriptResultNotes
			message.saving = savingNotice(item.Stdout, item.Stderr, item.Search, item.MCP)
		}
		if message.activity != nil && !latest {
			if prev, ok := model.mainItem(message.cursor); ok && prev.activity != nil && (hasToolResult(*prev.activity) && !hasToolResult(*message.activity) || prev.postSequence > message.postSequence) {
				message = prev
			}
		}
		messages = append(messages, message)
	}
	through := model.main.through
	if through == 0 && len(page.Items) > 0 {
		through = page.Items[0].Cursor.Sequence
	}
	key := transcriptPageKey{mode: protocol.TranscriptMain, kind: transcriptListPage, through: through}
	if len(messages) > 0 {
		key.cursor = messages[0].cursor
		key.end = messages[len(messages)-1].cursor
	}
	model.browser.mainListKey = key
	model.browser.mainListPinned = true
	model.browser.install(cachedTranscriptPage{key: model.browser.mainListKey, list: page}, pageRequired)
	for _, a := range []*transcriptAnchor{&model.reading.anchor, &model.reading.unread} {
		if a.key.local == 0 {
			continue
		}
		for _, m := range messages {
			if m.inputID.Valid() && m.inputID == a.inputID || m.activity != nil && m.activity.InvocationID == a.invocation {
				a.key = markdownViewKey{cursor: m.cursor}
				break
			}
		}
	}
	// 缺少精确定位证据时只退回本次提交的真实交界，不能永久冻结已经结束的流。
	v := &model.reading
	if latest && v.detached && v.anchor.key.local != 0 && v.anchor.key.local <= model.sampleStartID {
		v.frozen = nil
		v.notice = "Exact position unavailable"
		for _, item := range messages {
			if item.cursor.Sequence == model.main.sequence {
				v.anchor = transcriptAnchor{key: markdownViewKey{cursor: item.cursor}}
				break
			}
		}
	}
	model.main.items = messages
	if _, ok := model.mainItem(model.browser.bodyRange.cursor); !ok {
		model.browser.bodyRange = transcriptPageKey{}
	}
	if latest {
		model.livePrompt = protocol.TranscriptPrompt{}
		for i := len(messages) - 1; i >= 0; i-- {
			item := messages[i]
			if item.role == "User" && item.inputID.Valid() {
				source := page.Items[len(messages)-1-i]
				model.livePrompt = protocol.TranscriptPrompt{Cursor: item.cursor, InputID: item.inputID, TurnID: source.TurnID, Text: tool.ActivityText(source.Text, 256)}
				break
			}
			if item.prompt.Cursor.Valid() {
				model.livePrompt = item.prompt
				break
			}
		}
	}
	for cursor := range model.main.attempted {
		if len(messages) == 0 || cursor.Before(messages[0].cursor) || messages[len(messages)-1].cursor.Before(cursor) {
			delete(model.main.attempted, cursor)
		}
	}
	for _, p := range model.browser.cache {
		model.main.observeBody(p)
	}
	model.main.awaitingProjection = latest
	return model
}

func (model transcriptState) visibleTranscript() []transcriptMessage {
	messages := append([]transcriptMessage(nil), model.main.items...)
	indices := make(map[string]int)
	for i, message := range messages {
		if message.activity != nil {
			indices[message.activity.InvocationID] = i
		}
	}
	for _, message := range model.transcript {
		if model.main.newer && message.activity == nil {
			continue
		}
		if message.activity != nil {
			if i, ok := indices[message.activity.InvocationID]; ok {
				// 结果已冻结时，只有同一计划的后置检查还能独立推进。
				row := &messages[i]
				if message.approval != "" {
					row.approval = message.approval
				}
				if !hasToolResult(*row.activity) {
					message.cursor, message.prompt = row.cursor, row.prompt
					message.thinking = row.thinking
					// 只按生效选择的提交身份继承命令，等长或同前缀的摘要不能证明二者相同。
					if message.hook == nil || message.hook.PreInput.Kind() != protocol.PreInputSelected || row.hook != nil && message.hook.PreInput == row.hook.PreInput {
						message.command, message.commandMore = row.command, row.commandMore
					}
					*row = message
				} else if message.postSequence > row.postSequence && (row.postSequence == 0 ||
					row.hook.State == protocol.HookActivityChecking && row.hook.PlanDigest == message.hook.PlanDigest) {
					row.hook, row.postSequence = message.hook, message.postSequence
				}
				continue
			}
		}
		if !model.main.newer {
			messages = append(messages, message)
		}
	}
	if model.reading.detached && len(messages) > 50 {
		for i, item := range messages {
			if item.cursor.Valid() && item.cursor == model.reading.anchor.key.cursor {
				return messages[min(i, len(messages)-50):min(i+50, len(messages))]
			}
		}
	}
	return messages[max(0, len(messages)-50):]
}

// appendProvisionalText 限制尚未 durable 的显示缓存，完整正文在提交后由范围查询提供。
func appendProvisionalText(current, delta string) string {
	const limit = 64 << 10
	text := current + delta
	if len(text) <= limit {
		return text
	}
	start := len(text) - limit
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return strings.Clone(text[start:])
}

func (model Model) quitTranscript() (tea.Model, tea.Cmd) {
	model.editor.closeFileQueries()
	model.retireOperations()
	model.history.reasoning = activeReasoning{}
	model.history.browser.page = nil
	model.history.browser.items = nil
	model.history.browser.markdown = transcriptMarkdownDetail{}
	model.history.browser.queries = nil
	model.quitRequested = true
	return model, tea.Quit
}

// transcriptState 协调同一挂载的主线、实时投影、详情和阅读位置。
type transcriptState struct {
	background                *protocol.BackgroundAgentActivity
	folds                     foldState
	livePrompt                protocol.TranscriptPrompt
	nextTextID, sampleStartID uint64
	reading                   transcriptViewport
	markdown                  markdownViewCache
	main                      mainTranscript
	browser                   transcriptBrowser
	review                    turnReview
	sampleIndex               uint32
	patch                     patchDraft
	reasoning                 activeReasoning
	transcript                []transcriptMessage
	assistantItem             int
	preInputs                 map[string]protocol.HookActivityPayload
	postHooks                 map[string]protocol.PostHookCommittedPayload
	toolItems                 map[string]int
	toolClosed                map[string]bool
	uncertainToolNotice       string
	toolActivities            map[string]toolActivityState
	agentStarts               [domain.MaxAgentStarts]string
	detailOpen                bool
	detailScroll              int
}

// 历史窗口没跟随新提交时，保留在此窗口已经确认的工具终态。
func (h *transcriptState) retainVisibleTools() {
	for _, row := range h.visibleTranscript() {
		if row.activity == nil || !row.cursor.Valid() {
			continue
		}
		for i, item := range h.main.items {
			if item.cursor == row.cursor {
				h.main.items[i] = row
				break
			}
		}
	}
}
