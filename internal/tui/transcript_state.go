package tui

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

// mainTranscript 持有最新五十个逻辑项；未提交增量与查询快照分开拥有。
type mainTranscript struct {
	initialReady       bool
	hydrationEpoch     uint64
	awaitingProjection bool
	hydrating          bool
	hydrationCancel    context.CancelFunc
	attempted          map[protocol.TranscriptCursor]hydrationState
	handoff            []string
	generation         uint64
	sequence           uint64
	checkpoint         uint64
	request            *operationHandle
	through            uint64
	items              []transcriptMessage
}
type mainTranscriptReply struct {
	generation uint64
	page       protocol.TranscriptListPage
	err        error
}

func (model Model) initialTranscriptQuery() tea.Cmd {
	if model.history.main.initialReady {
		return nil
	}
	return model.queryMainTranscript()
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
	model.history.prepareMarkdownView(model.widthOrDefault(), model.transcriptHeight(), model.planReview.open, model.state == stateStreaming)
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
		case domain.TranscriptCompaction, domain.TranscriptAssistant, domain.TranscriptCall, domain.TranscriptUser, domain.TranscriptHook:
		default:
			return false
		}
	}
	return true
}

func (model Model) queryMainTranscript() tea.Cmd {
	queries, thread := model.history.browser.queries, model.history.browser.thread
	handle, generation, through := model.history.main.request, model.history.main.generation, model.history.main.through
	if queries == nil || handle == nil {
		return nil
	}
	return model.operation(handle, func(ctx context.Context) tea.Msg {
		page, err := queries.ListTranscript(ctx, mainTranscriptQuery(thread, through))
		return mainTranscriptReply{generation: generation, page: page, err: err}
	}, mainTranscriptReply{generation: generation, err: context.Canceled})
}

func (main *mainTranscript) invalidate() {
	if main.request != nil {
		main.request.revoke()
		main.request = nil
	}
	main.resetHydration()
	main.generation++
	main.awaitingProjection = false
	main.handoff = nil
}

// replaceMain 同时替换首屏或提交读取与补读。压缩读取最新页，不剥离当前回合的临时内容。
func (model Model) replaceMain(through uint64) (tea.Model, tea.Cmd) {
	model.history.main.invalidate()
	model.history.main.through = through
	model.history.main.request = &operationHandle{}
	var list *detailRead
	if through != 0 {
		model.history.main.sequence = through
		list = model.history.refreshDetailList()
		start, end := model.history.reading.visibleRange(len(model.history.markdown.lines), model.transcriptHeight())
		model.history.main.handoff = append([]string(nil), model.history.markdown.lines[start:end]...)
		model.history.transcript = nil
		model.history.assistantItem = -1
		model.history.toolItems = nil
		model.history.toolClosed = nil
		model.history.toolActivities = nil
	}
	return model, tea.Batch(model.queryMainTranscript(), model.readDetail(list))
}

func (model Model) receiveMainTranscript(reply mainTranscriptReply) (tea.Model, tea.Cmd) {
	model.history.main.request.revoke()
	model.history.main.request = nil
	if reply.err != nil || !validMainPage(reply.page, model.history.main.through) {
		model.history.main.handoff = nil
		model.errorSummary = "History refresh failed"
		return model, nil
	}
	model.history = model.history.applyMainTranscript(reply.page)
	if model.history.main.through == 0 {
		read := model.history.refreshDetailList()
		return model, model.readDetail(read)
	}
	return model, nil
}

func (model transcriptState) applyMainTranscript(page protocol.TranscriptListPage) transcriptState {
	model.main.request = nil
	messages := make([]transcriptMessage, 0, len(page.Items))
	for i := len(page.Items) - 1; i >= 0; i-- {
		item := page.Items[i]
		message := transcriptMessage{text: item.Text, cursor: item.Cursor, more: item.More}
		switch item.Kind {
		case domain.TranscriptCompaction:
			// 查询最新页可能同时带回后续样本。只有实际 checkpoint 能截断旧提交。
			model.main.checkpoint = item.Cursor.Sequence
			messages = messages[:0]
			message.role = "Compaction"
		case domain.TranscriptUser:
			message.role = "User"
			message.text += fileSummaryText(item.Files)
		case domain.TranscriptHook:
			message.role = "Hook"
		case domain.TranscriptAssistant:
			message.role = "Assistant"
		case domain.TranscriptCall:
			message.admitted = item.ExecutionAdmitted
			activity := item.Activity
			message.activity = &activity
			if item.PreHook != nil {
				summary := *item.PreHook
				message.hook = &summary
			}
			if item.PostHook != nil {
				summary := *item.PostHook
				message.hook = &summary
			}
			message.preview = item.Preview
			message.saving = savingNotice(item.Stdout, item.Stderr, item.Search)
		}
		messages = append(messages, message)
	}
	through := model.main.through
	if through == 0 && len(page.Items) > 0 {
		through = page.Items[0].Cursor.Sequence
	}
	model.browser.mainListKey = transcriptPageKey{mode: protocol.TranscriptMain, kind: transcriptListPage, through: through}
	model.browser.mainListPinned = true
	model.browser.install(cachedTranscriptPage{key: model.browser.mainListKey, list: page}, true)
	model.main.items = messages
	model.main.awaitingProjection = true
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
		if message.activity != nil {
			if i, ok := indices[message.activity.InvocationID]; ok {
				messages[i] = message
				continue
			}
		}
		messages = append(messages, message)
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
	nextTextID     uint64
	reading        transcriptViewport
	markdown       markdownViewCache
	main           mainTranscript
	browser        transcriptBrowser
	reasoning      activeReasoning
	transcript     []transcriptMessage
	assistantItem  int
	preInputs      map[string]protocol.HookActivityPayload
	postHooks      map[string]protocol.PostHookCommittedPayload
	toolItems      map[string]int
	toolClosed     map[string]bool
	toolActivities map[string]toolActivityState
	detailOpen     bool
	detailScroll   int
}
