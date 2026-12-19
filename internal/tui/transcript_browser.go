package tui

import (
	"context"
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type transcriptPageKind uint8

const (
	transcriptListPage transcriptPageKind = iota
	transcriptBodyPage
	transcriptOutputPage
)

type transcriptPageKey struct {
	invocation     string
	stopTarget     domain.HookTarget
	stopPlanDigest string
	mode           protocol.TranscriptListMode
	detailSequence uint64
	through        uint64
	backward       bool
	kind           transcriptPageKind
	cursor         protocol.TranscriptCursor
	source         protocol.TranscriptBodySource
	stream         protocol.ToolOutputSource
	offset         uint64
}

type cachedTranscriptPage struct {
	stale            bool
	inputUnavailable bool
	unavailable      bool
	extras           []transcriptPageKey
	key              transcriptPageKey
	list             protocol.TranscriptListPage
	body             protocol.TranscriptBodyPage
	output           protocol.ToolOutputPage
}

type transcriptReply struct {
	extras     []cachedTranscriptPage
	generation uint64
	page       cachedTranscriptPage
	err        error
}

// transcriptDetailPosition 保存当前偏移和回退到前页所需的偏移。
type transcriptDetailPosition struct {
	offset   uint64
	previous []uint64
}

type transcriptBrowser struct {
	preferLive         bool
	mainListKey        transcriptPageKey
	mainListPinned     bool
	listKey            transcriptPageKey
	listPinned         bool
	entryCursor        protocol.TranscriptCursor
	markdown           transcriptMarkdownDetail
	anchorCursor       protocol.TranscriptCursor
	visibleCursors     []protocol.TranscriptCursor
	positions          [9]transcriptDetailPosition
	queries            protocol.TranscriptQueries
	thread             domain.ThreadID
	generation         uint64
	cancel             context.CancelFunc
	items              []transcriptDetailItem
	selected           int
	before, nextBefore protocol.TranscriptCursor
	detail             bool
	source             protocol.TranscriptBodySource
	stream             protocol.ToolOutputSource
	offset             uint64
	previous           []uint64
	page               *cachedTranscriptPage
	cache              transcriptPages
	requested          transcriptPageKey
	listDirty          bool
	selection          reasoningKey
	loading            bool
	errorText          string

	sessionStartThrough uint64
}

// WithTranscriptQueries 只装配宿主端口，首个查询通过 Init 或按键命令显式执行。
func (model Model) WithTranscriptQueries(thread domain.ThreadID, queries protocol.TranscriptQueries) Model {
	if model.scope.valid() && model.scope.threadID != thread {
		thread, queries = "", nil
	}
	h := &model.history
	h.browser.invalidate()
	h.main.invalidate()
	color := h.markdown.color
	generation, mainGeneration := h.browser.generation, h.main.generation
	if h.browser.thread.Valid() {
		*h = transcriptState{assistantItem: -1}
	}
	h.detailOpen, h.detailScroll = false, 0
	h.markdown = newMarkdownViewCache()
	h.markdown.color = color
	h.browser = transcriptBrowser{thread: thread, queries: queries, generation: generation}
	h.main = mainTranscript{generation: mainGeneration}
	if queries != nil {
		model.history.main.request = &operationHandle{}
	}
	return model
}

func (b *transcriptBrowser) invalidate() {
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	b.generation++
	b.loading = false
	b.requested = transcriptPageKey{}
	b.errorText = ""
}
func (model *transcriptState) openTranscriptBrowser() *detailRead {
	model.browser.invalidate()
	model.detailOpen = !model.detailOpen
	model.browser.listPinned = false
	model.browser.listDirty = false
	model.main.resetHydration()
	model.detailScroll = 0
	if !model.detailOpen {
		model.browser.page = nil
		model.browser.markdown = transcriptMarkdownDetail{}
		model.browser.items = nil
		return nil
	}
	model.browser.detail = false
	model.browser.entryCursor = protocol.TranscriptCursor{}
	if model.reading.detached {
		model.browser.entryCursor = model.reading.anchor.key.cursor
	}
	model.browser.preferLive = !model.browser.entryCursor.Valid()
	return model.loadTranscriptPage(transcriptPageKey{mode: protocol.TranscriptDetail, kind: transcriptListPage, through: model.detailThrough()})
}

func (h *transcriptState) detailThrough() uint64 {
	return max(h.main.sequence, h.browser.mainListKey.through, h.browser.sessionStartThrough)
}

// refreshSessionStartTranscript 按真实关闭序号更新详情上界，保留已阅读的正文与锚点。
func (model *transcriptState) refreshSessionStartTranscript(sequence uint64) *detailRead {
	model.browser.sessionStartThrough = max(model.browser.sessionStartThrough, sequence)
	return model.refreshDetailList()
}

// refreshDetailList 只在列表可见时推进查询范围。正文保持独立，返回列表再追上最新边界。
func (model *transcriptState) refreshDetailList() *detailRead {
	b := &model.browser
	if !model.detailOpen || b.detail || b.queries == nil {
		return nil
	}
	key := b.currentList()
	through := model.detailThrough()
	if !b.listDirty && key.through >= through {
		return nil
	}
	if !b.entryCursor.Valid() && b.selected < len(b.items) {
		b.entryCursor = b.items[b.selected].Cursor
	}
	key.through = max(key.through, through)
	return model.loadTranscriptPage(key)
}

func (model *transcriptState) loadTranscriptPage(key transcriptPageKey) *detailRead {
	b := &model.browser
	if key.kind == transcriptOutputPage && b.selected < len(b.items) && inheritedOutputOrigin(b.items[b.selected].TranscriptListItem).Valid() {
		return nil
	}
	b.invalidate()
	b.page = nil
	b.markdown = transcriptMarkdownDetail{}
	model.detailScroll = 0
	if b.queries == nil {
		b.errorText = "Transcript unavailable"
		return nil
	}
	if key.kind == transcriptListPage {
		if b.selected >= 0 && b.selected < len(b.items) {
			current := b.items[b.selected]
			if !b.entryCursor.Valid() {
				b.entryCursor = current.Cursor
			}
			b.selection = current.temporary
		}
		b.detail = false
	}
	b.loading = true
	b.requested = key
	if cached, ok := b.cache.lookup(key); ok {
		model.receiveTranscriptPage(transcriptReply{generation: b.generation, page: cached})
		return nil
	}
	handle := &operationHandle{}
	b.cancel = handle.revoke
	read := &detailRead{generation: b.generation, key: key, handle: handle}
	if key.kind == transcriptBodyPage && key.source == protocol.TranscriptResult && key.offset == 0 && b.selected < len(b.items) {
		item := b.items[b.selected].TranscriptListItem
		if item.Activity.Tool == protocol.ToolShell {
			read.extras = append(read.extras, transcriptPageKey{kind: transcriptBodyPage, cursor: key.cursor, invocation: key.invocation, source: protocol.TranscriptInput})
			if !inheritedOutputOrigin(item).Valid() && (item.Stdout.Readable || item.Stderr.Readable) {
				stream := protocol.ToolStdout
				if !item.Stdout.Readable {
					stream = protocol.ToolStderr
				}
				read.extras = append(read.extras, transcriptPageKey{kind: transcriptOutputPage, cursor: key.cursor, invocation: key.invocation, source: key.source, stream: stream})
			}
		}
	}
	return read
}

func (b *transcriptBrowser) currentList() transcriptPageKey {
	if (b.loading || !b.listPinned) && b.requested.mode == protocol.TranscriptDetail {
		return b.requested
	}
	return b.listKey
}

func (model *transcriptState) receiveTranscriptPage(reply transcriptReply) bool {
	b := &model.browser
	p := reply.page
	if !model.detailOpen || !b.loading || reply.generation != b.generation || p.key != b.requested {
		return false
	}
	b.loading = false
	b.cancel = nil
	b.page = nil
	b.markdown = transcriptMarkdownDetail{}
	if reply.err != nil {
		b.errorText = "Content unavailable"
		if p.key.kind == transcriptOutputPage {
			b.errorText = "Saved output unavailable"
		}
		return true
	}
	if p.key.kind == transcriptListPage {
		if !validDetailList(p.list, p.key) {
			b.errorText = "Invalid transcript page"
			return true
		}
		old, pinned := b.listKey, b.listPinned
		b.listKey, b.listPinned = p.key, true
		if !b.install(p, true) {
			b.listKey, b.listPinned = old, pinned
			b.errorText = "Display cache budget"
			return true
		}
		b.before, b.nextBefore = p.key.cursor, p.list.NextBefore
		b.listDirty = false
		b.items = detailItems(p.list.Items)
		b.selected = 0
		for i, item := range b.items {
			if item.Cursor == b.entryCursor {
				b.selected = i
				break
			}
		}
		b.entryCursor = protocol.TranscriptCursor{}
		model.mergeLiveReasoning()
		if b.selection.live {
			for i, item := range b.items {
				if item.temporary == b.selection {
					b.selected = i
					break
				}
			}
		}
		b.selection = reasoningKey{}
		return true
	}
	if !b.matchesDetail(p.key) || !p.validDetail() {
		b.errorText = "Invalid transcript body"
		if p.key.kind == transcriptOutputPage {
			b.errorText = "Invalid saved output page"
		}
		return true
	}
	if !b.install(p, true) {
		b.errorText = "Display cache budget"
		return true
	}
	if !p.key.backward && p.key.offset > b.offset {
		if len(b.previous) == 4 {
			b.previous = b.previous[1:]
		}
		b.previous = append(b.previous, b.offset)
	} else if p.key.offset < b.offset && len(b.previous) > 0 {
		b.previous = b.previous[:len(b.previous)-1]
	}
	b.offset = p.body.Offset
	if p.key.kind == transcriptOutputPage {
		b.offset = p.output.Offset
	}
	b.page = &p
	for _, extra := range reply.extras {
		if !slices.Contains(p.extras, extra.key) || !extra.validDetail() {
			continue
		}
		b.install(extra, false)
	}
	model.mergeLiveReasoning()
	return true
}

func validDetailList(page protocol.TranscriptListPage, key transcriptPageKey) bool {
	if page.Validate() != nil || key.mode != protocol.TranscriptDetail {
		return false
	}
	for _, item := range page.Items {
		if key.through != 0 && item.Cursor.Sequence > key.through {
			return false
		}
		if key.cursor.Valid() && (key.backward && !key.cursor.Before(item.Cursor) || !key.backward && !item.Cursor.Before(key.cursor)) {
			return false
		}
	}
	return true
}

func (p cachedTranscriptPage) validDetail() bool {
	key := p.key
	start, end := p.body.Offset, p.body.NextOffset
	switch key.kind {
	case transcriptBodyPage:
		if p.body.Validate() != nil || p.body.DetailSequence != key.detailSequence {
			return false
		}
	case transcriptOutputPage:
		if p.output.Validate() != nil {
			return false
		}
		start, end = p.output.Offset, p.output.NextOffset
	default:
		return false
	}
	if key.backward {
		return end == key.offset
	}
	return start == key.offset
}

func (model *transcriptState) loadTranscriptDetail() *detailRead {
	b := &model.browser
	if b.selected < 0 || b.selected >= len(b.items) {
		return nil
	}
	if model.reasoningPreviewForItem(b.items[b.selected]) != nil {
		b.invalidate()
		model.prepareLiveReasoningPage()
		return nil
	}
	if b.items[b.selected].Reasoning != nil && b.items[b.selected].Reasoning.Availability == domain.ReasoningUnavailable {
		b.page = nil
		b.errorText = "Reasoning text unavailable"
		return nil
	}
	return model.loadTranscriptPage(b.detailKey(false))
}
func (b *transcriptBrowser) matchesDetail(key transcriptPageKey) bool {
	if !b.detail || b.selected >= len(b.items) {
		return false
	}
	current := b.detailKey(key.backward)
	current.offset = key.offset
	return current == key
}

func (b *transcriptBrowser) detailKey(backward bool) transcriptPageKey {
	key := transcriptPageKey{invocation: b.items[b.selected].Activity.InvocationID, kind: transcriptBodyPage, cursor: b.items[b.selected].Cursor, source: b.source, offset: b.offset, backward: backward}
	if b.stream != "" {
		// 保存的输出只属于调用和流，从输入或检查切换过来仍复用同一页。
		key.kind, key.stream, key.source = transcriptOutputPage, b.stream, protocol.TranscriptResult
		return key
	}
	if b.source == protocol.TranscriptStopHooks {
		if stop := b.items[b.selected].StopHook; stop != nil {
			key.detailSequence = stop.DetailSequence
			key.stopTarget = stop.Target
			key.stopPlanDigest = stop.PlanDigest
		}
	}
	if b.source == protocol.TranscriptPostHooks {
		key.detailSequence = b.items[b.selected].DetailSequence
	}
	if b.source == protocol.TranscriptPreHooks && b.items[b.selected].PreHook != nil {
		key.detailSequence = b.items[b.selected].PreHook.PreInput.Sequence()
	}
	return key
}

func detailPositionIndex(source protocol.TranscriptBodySource, stream protocol.ToolOutputSource) int {
	switch stream {
	case protocol.ToolStdout:
		return 3
	case protocol.ToolStderr:
		return 4
	case protocol.ToolSearchResult:
		return 5
	}
	switch source {
	case protocol.TranscriptInput:
		return 1
	case protocol.TranscriptStopHooks:
		return 7
	case protocol.TranscriptPreHooks:
		return 8
	case protocol.TranscriptPostHooks:
		return 6
	case protocol.TranscriptResult:
		return 2
	default:
		return 0
	}
}

func (b *transcriptBrowser) switchDetail(source protocol.TranscriptBodySource, stream protocol.ToolOutputSource) {
	b.positions[detailPositionIndex(b.source, b.stream)] = transcriptDetailPosition{b.offset, append([]uint64(nil), b.previous...)}
	b.source, b.stream = source, stream
	position := b.positions[detailPositionIndex(source, stream)]
	b.offset, b.previous = position.offset, append([]uint64(nil), position.previous...)
}

// resetHookDetail 同时丢弃非当前来源的旧分页位置，仅在正在阅读该检查时重读。
func (h *transcriptState) resetHookDetail(source protocol.TranscriptBodySource) *detailRead {
	b := &h.browser
	b.positions[detailPositionIndex(source, "")] = transcriptDetailPosition{}
	if b.source != source || b.stream != "" {
		return nil
	}
	b.offset, b.previous = 0, nil
	return h.loadTranscriptDetail()
}

func (model *transcriptState) handleTranscriptBrowserKey(key tea.KeyMsg) *detailRead {
	b := &model.browser

	if key.Type == tea.KeyEsc {
		b.invalidate()
		if b.detail {
			b.detail = false
			b.page = nil
			b.markdown = transcriptMarkdownDetail{}
			return model.refreshDetailList()
		} else {
			model.detailOpen = false
			b.listPinned = false
			b.items = nil
		}
		return nil
	}
	if !b.detail {
		if b.loading || b.listDirty || b.errorText != "" {
			return nil
		}
		switch key.Type {
		case tea.KeyUp:
			b.selected = max(0, b.selected-1)
		case tea.KeyDown:
			b.selected = min(max(0, len(b.items)-1), b.selected+1)
		case tea.KeyPgDown:
			if b.nextBefore.Valid() {
				return model.loadTranscriptPage(transcriptPageKey{mode: protocol.TranscriptDetail, kind: transcriptListPage, cursor: b.nextBefore, through: b.listKey.through})
			}
		case tea.KeyPgUp:
			if b.before.Valid() && len(b.items) > 0 {
				return model.loadTranscriptPage(transcriptPageKey{mode: protocol.TranscriptDetail, kind: transcriptListPage, cursor: b.items[0].Cursor, backward: true, through: b.listKey.through})
			}
		case tea.KeyEnter:
			if len(b.items) > 0 {
				item := b.items[b.selected]

				b.detail = true
				b.markdown = transcriptMarkdownDetail{}
				b.positions = [9]transcriptDetailPosition{}
				b.stream = ""
				b.offset = 0
				b.previous = nil
				b.source = protocol.TranscriptText
				if item.Kind == domain.TranscriptCall {
					b.source = protocol.TranscriptResult
					if item.Activity.Status == "waiting" || item.Activity.Status == "running" {
						b.source = protocol.TranscriptInput
					}
				}
				return model.loadTranscriptDetail()
			}
		}
		return nil
	}
	item := b.items[b.selected]
	if key.Type == tea.KeyRunes && string(key.Runes) == "r" && (item.Kind == domain.TranscriptAssistant || item.Kind == domain.TranscriptReasoning) && b.source != protocol.TranscriptStopHooks && b.page != nil && b.page.body.Offset == 0 && b.page.body.NextOffset == b.page.body.TotalBytes {
		b.markdown.raw = !b.markdown.raw
		b.markdown.preserveAnchor = true
		return nil
	}
	switch key.Type {
	case tea.KeyTab:
		if item.Activity.Tool == protocol.ToolShell && !inheritedOutputOrigin(item.TranscriptListItem).Valid() {
			stream := protocol.ToolStdout
			if b.stream == "" || b.stream == protocol.ToolStdout {
				stream = protocol.ToolStderr
			}
			b.switchDetail(b.source, stream)
			return model.loadTranscriptDetail()
		}
	case tea.KeyRight:
		if item.StopHook != nil && item.Kind != domain.TranscriptCall {
			b.switchDetail(protocol.TranscriptStopHooks, "")
			return model.loadTranscriptDetail()
		}
		if item.Kind == domain.TranscriptCall {
			if b.source == protocol.TranscriptInput && b.stream == "" && item.PreHook != nil {
				b.switchDetail(protocol.TranscriptPreHooks, "")
			} else if (b.source == protocol.TranscriptInput || b.source == protocol.TranscriptPreHooks) && b.stream == "" {
				b.switchDetail(protocol.TranscriptResult, "")
			} else if b.source == protocol.TranscriptResult && b.stream == "" && item.DetailSequence > 0 && (item.PreHook == nil || item.PostHook != nil || item.DetailSequence > item.PreHook.PreInput.Sequence()) {
				b.switchDetail(protocol.TranscriptPostHooks, "")
			} else if item.Search.Readable {
				b.switchDetail(b.source, protocol.ToolSearchResult)
			} else if item.Stdout.Readable {
				b.switchDetail(b.source, protocol.ToolStdout)
			}
			return model.loadTranscriptDetail()
		}
	case tea.KeyLeft:
		if item.StopHook != nil && item.Kind != domain.TranscriptCall {
			b.switchDetail(protocol.TranscriptText, "")
			return model.loadTranscriptDetail()
		}
		if item.Kind == domain.TranscriptCall {
			if b.stream != "" || b.source == protocol.TranscriptPostHooks {
				b.switchDetail(protocol.TranscriptResult, "")
			} else if b.source == protocol.TranscriptResult && item.PreHook != nil {
				b.switchDetail(protocol.TranscriptPreHooks, "")
			} else {
				b.switchDetail(protocol.TranscriptInput, "")
			}
			return model.loadTranscriptDetail()
		}
	case tea.KeyPgDown:
		if model.reasoningPreviewForItem(item) != nil {
			return nil
		}
		if b.page != nil {
			next, total := b.page.body.NextOffset, b.page.body.TotalBytes
			if b.stream != "" {
				next, total = b.page.output.NextOffset, b.page.output.StoredBytes
			}
			if next < total {
				key := b.detailKey(false)
				key.offset = next
				return model.loadTranscriptPage(key)
			}
		}
	case tea.KeyPgUp:
		if model.reasoningPreviewForItem(item) != nil {
			return nil
		}
		if b.offset > 0 {
			if len(b.previous) == 0 {
				pageKey := b.detailKey(true)
				return model.loadTranscriptPage(pageKey)
			}
			key := b.detailKey(false)
			key.offset = b.previous[len(b.previous)-1]
			return model.loadTranscriptPage(key)
		}
	case tea.KeyUp:
		b.markdown.anchorKnown = false
		model.detailScroll = max(0, model.detailScroll-1)
	case tea.KeyDown:
		b.markdown.anchorKnown = false
		model.detailScroll++
	}
	return nil
}

// 工具与检查更新时，即使页面已关闭也要失效快照。读取中的列表尚无已知成员。
func (b *transcriptBrowser) invalidateCall(id string, source protocol.TranscriptBodySource, firstPre bool) {
	b.discard(func(p cachedTranscriptPage) bool {
		for _, item := range p.list.Items {
			if item.Activity.InvocationID == id {
				return true
			}
		}
		return p.key.invocation == id && (p.key.source == source || firstPre && p.key.source == protocol.TranscriptInput)
	})
}
func (model *transcriptState) refreshChangedList() *detailRead {
	b := &model.browser
	if !model.detailOpen || b.detail || !b.loading && !b.listDirty {
		return nil
	}
	return model.loadTranscriptPage(b.currentList())
}
