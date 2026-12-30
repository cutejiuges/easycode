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
	transcriptReviewPage
	transcriptAdjacentPage
)

type transcriptPageKey struct {
	invocation     string
	stopTarget     domain.HookTarget
	stopPlanDigest string
	mode           protocol.TranscriptListMode
	detailSequence uint64
	through        uint64
	backward       bool
	originalInput  bool
	kind           transcriptPageKind
	cursor, end    protocol.TranscriptCursor
	source         protocol.TranscriptBodySource
	stream         protocol.ToolOutputSource
	offset         uint64
}

type cachedTranscriptPage struct {
	moreAdjacent     bool
	changes          *protocol.TurnChangePage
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
	scroll   int
	offset   uint64
	previous []uint64
}

type transcriptBrowser struct {
	bodyRange       transcriptPageKey
	listTop         int
	entryOffset     int
	waitingForEntry bool
	rows            int
	metrics         detailMetrics
	entrySource     protocol.TranscriptCursor
	resumeScroll    int
	preferLive      bool
	mainListKey     transcriptPageKey
	mainListPinned  bool
	listKey         transcriptPageKey
	listPinned      bool
	entryCursor     protocol.TranscriptCursor
	markdown        transcriptMarkdownDetail
	anchorCursor    protocol.TranscriptCursor
	visibleCursors  []protocol.TranscriptCursor
	positions       [9]transcriptDetailPosition
	queries         protocol.TranscriptQueries
	thread          domain.ThreadID
	generation      uint64
	cancel          context.CancelFunc
	items           []transcriptDetailItem
	selected        int
	canPageUp       bool
	nextBefore      protocol.TranscriptCursor
	detail          bool
	source          protocol.TranscriptBodySource
	stream          protocol.ToolOutputSource
	offset          uint64
	previous        []uint64
	page            *cachedTranscriptPage
	cache           transcriptPages
	requested       transcriptPageKey
	listDirty       bool
	selection       reasoningKey
	loading         bool
	errorText       string

	contextThrough  uint64
	observedThrough uint64
}

// WithTranscriptQueries 只装配宿主端口，首个查询通过 Init 或按键命令显式执行。
func (model Model) WithTranscriptQueries(thread domain.ThreadID, queries protocol.TranscriptQueries) Model {
	if model.scope.valid() && model.scope.threadID != thread {
		thread, queries = "", nil
	}
	h := &model.history
	model.editor.search = promptSearch{}
	h.review.cancel()
	h.review = turnReview{}
	h.browser.invalidate()
	h.main.invalidate()
	color := h.markdown.color
	generation, mainGeneration := h.browser.generation, h.main.generation
	if h.browser.thread.Valid() {
		// 未绑定宿主身份时，转录端口是唯一线程来源，解绑时就要释放旧窗口。
		if !model.scope.valid() && h.browser.thread != thread {
			model.clearInputHistory()
		}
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
func (model *transcriptState) openTranscriptBrowser(target protocol.TranscriptCursor) *detailRead {
	return model.openAtCall(target, "")
}
func (model *transcriptState) openAtCall(target protocol.TranscriptCursor, agent string) *detailRead {
	model.browser.invalidate()
	model.main.cancelMove()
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
	model.browser.entryOffset = 0
	model.browser.listTop = 0
	model.browser.entrySource = protocol.TranscriptCursor{}
	model.browser.selection = reasoningKey{}
	if target.Valid() {
		model.browser.entryCursor, model.browser.entrySource = target, target
	} else if model.reading.detached {
		a := model.reading.anchor
		if saved := model.reading.committedPosition; saved.key.cursor.Valid() {
			a = saved
		}
		model.browser.entryCursor = a.key.cursor
		model.browser.entryOffset = a.source
		model.browser.entrySource = model.browser.entryCursor
	}
	model.browser.waitingForEntry = model.reading.detached && !model.browser.entryCursor.Valid()
	model.browser.preferLive = !model.reading.detached && !target.Valid()
	key := transcriptPageKey{mode: protocol.TranscriptDetail, kind: transcriptListPage, through: model.detailThrough()}
	if agent != "" {
		model.browser.entryCursor, model.browser.entrySource = protocol.TranscriptCursor{}, protocol.TranscriptCursor{}
		model.browser.preferLive, model.browser.waitingForEntry = false, false
		key.invocation, key.through = agent, 0
		return model.loadTranscriptPage(key)
	}
	if c := model.browser.entryCursor; c.Valid() && model.main.newer {
		upper, ok := afterCursor(c)
		if ok {
			key.cursor = upper
		}
	}
	return model.loadTranscriptPage(key)
}

func (h *transcriptState) detailThrough() uint64 {
	// 主线过滤了保存的上下文，首项不能代表详情上界。初次挂载保留最新范围。
	through := max(h.main.sequence, h.browser.contextThrough)
	if through == 0 {
		return 0
	}
	return max(through, h.browser.observedThrough)
}

// 仅按本次挂载确认的新检查点或 SessionStart 关闭序号推进上下文范围。
func (model *transcriptState) refreshContextTranscript(sequence uint64) *detailRead {
	model.browser.contextThrough = max(model.browser.contextThrough, sequence)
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
	if !b.listDirty && max(key.through, b.observedThrough) >= through {
		return nil
	}
	key.through = max(key.through, through)
	return model.loadTranscriptPage(key)
}

// 两个入口均以所选行的终态为准，确认前保留选择，不读结果及其附加页。
func (b *transcriptBrowser) pendingResult() bool {
	return b.detail && b.source == protocol.TranscriptResult && !hasToolResult(b.items[b.selected].Activity)
}

// 翻页成功前 offset 仍指向上一页。预览和命令输入只属于结果首页。
func (b *transcriptBrowser) resultStart() bool {
	if !b.detail || b.stream != "" || b.source != protocol.TranscriptResult {
		return false
	}
	if b.page == nil {
		return b.requested.offset == 0
	}
	return b.offset == 0
}

func (b *transcriptBrowser) displayedInput() (cachedTranscriptPage, bool) {
	if !b.resultStart() || b.selected >= len(b.items) || b.pendingResult() || b.items[b.selected].Activity.Tool != protocol.ToolShell {
		return cachedTranscriptPage{}, false
	}
	return b.cache.lookup(b.items[b.selected].pageKey(protocol.TranscriptInput, ""))
}

func (model *transcriptState) loadTranscriptPage(key transcriptPageKey) *detailRead {
	b := &model.browser
	if key.kind == transcriptOutputPage && b.selected < len(b.items) && inheritedOutputOrigin(b.items[b.selected].TranscriptListItem).Valid() {
		return nil
	}
	b.page = nil
	b.markdown = transcriptMarkdownDetail{}
	model.detailScroll = 0
	return model.requestTranscriptPage(key)
}

// 普通导航已清空上一页，只有同一推理块的正式读取保留实时画面直到交接。
func (model *transcriptState) requestTranscriptPage(key transcriptPageKey) *detailRead {
	b := &model.browser
	b.invalidate()
	if b.pendingResult() {
		return nil
	}
	if model.awaitingChangeSource(key) {
		model.review.reloadDetail = true
		return nil
	}
	if b.queries == nil {
		b.errorText = "Transcript unavailable"
		return nil
	}
	if key.kind == transcriptListPage {
		// 只有原范围的刷新继承当前选择。主动翻页从目标页开始，定位补查保留原游标。
		if !b.entryCursor.Valid() && b.listPinned && key.cursor == b.listKey.cursor && key.backward == b.listKey.backward && b.selected < len(b.items) {
			current := b.items[b.selected]
			b.entryCursor, b.selection = current.Cursor, current.temporary
		}
		b.detail = false
	}
	b.loading = true
	b.requested = key
	if cached, ok := b.cache.lookup(key); ok {
		read, _ := model.receiveTranscriptPage(transcriptReply{generation: b.generation, page: cached})
		return read
	}
	handle := &operationHandle{}
	b.cancel = handle.revoke
	read := &detailRead{generation: b.generation, key: key, handle: handle}
	if key.kind == transcriptBodyPage && key.source == protocol.TranscriptResult && key.offset == 0 && b.selected < len(b.items) {
		item := b.items[b.selected]
		if item.Activity.Tool == protocol.ToolShell {
			read.extras = append(read.extras, item.pageKey(protocol.TranscriptInput, ""))
			if stream, _ := readableOutput(item.TranscriptListItem); stream != "" {
				read.extras = append(read.extras, item.pageKey(protocol.TranscriptResult, stream))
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

// receiveDetailList 在安装列表前恢复阅读目标，定位期间不发布错误的首行选择。
func (model *transcriptState) receiveDetailList(p cachedTranscriptPage) *detailRead {
	b := &model.browser
	if !validDetailList(p.list, p.key) {
		b.errorText = "Invalid transcript page"
		return nil
	}
	if id := p.key.invocation; id != "" {
		if len(p.list.Items) == 0 || p.list.Items[0].Activity.InvocationID != id || p.list.Items[0].Agent == nil {
			b.errorText = "Agent unavailable"
			return nil
		}
		b.entryCursor = p.list.Items[0].Cursor
		p.key.invocation = ""
		p.key.cursor, _ = afterCursor(b.entryCursor)
	}
	if p.key.backward && len(p.list.Items) == 0 {
		// 空回复只确认到顶。保留当前位置，翻页期间失效的原列表仍须刷新。
		b.canPageUp = false
		b.entryCursor = protocol.TranscriptCursor{}
		b.selection = reasoningKey{}
		model.mergeLiveReasoning()
		return model.refreshDetailList()
	}
	selected := 0
	if !b.listPinned || b.listKey.cursor != p.key.cursor || b.listKey.backward != p.key.backward {
		b.listTop = 0
		if p.key.backward {
			selected = len(p.list.Items) - 1
		}
	}
	if target := b.entryCursor; target.Valid() {
		selected = slices.IndexFunc(p.list.Items, func(item protocol.TranscriptListItem) bool { return item.Cursor == target })
		// 即使首次打开，页外目标也必须精确重取。
		if selected < 0 {
			// Before 是严格上界。只补查一次以选中项开头的页，边界不作为条目身份。
			key := p.key
			var ok bool
			key.backward = false
			key.cursor, ok = afterCursor(target)
			if !ok || key == p.key || !key.inListRange(target) {
				b.errorText = "Selected entry unavailable"
				return nil
			}
			return model.loadTranscriptPage(key)
		}
	}
	old, pinned := b.listKey, b.listPinned
	b.listKey, b.listPinned = p.key, true
	if !b.install(p, pageRequired) {
		b.listKey, b.listPinned = old, pinned
		b.errorText = "Display cache budget"
		return nil
	}
	// 最新页可能先于同批通知到达。只记录已安装的降序详情，主线仍独立核对提交。
	if p.key.through == 0 && len(p.list.Items) > 0 {
		b.observedThrough = max(b.observedThrough, p.list.Items[0].Cursor.Sequence)
	}
	// 原页刷新保留到顶结论。换页或推进上界后才重新允许向上查询。
	if !pinned || old != p.key {
		b.canPageUp = p.key.cursor.Valid()
	}
	b.nextBefore = p.list.NextBefore
	b.listDirty = false
	b.items = detailItems(p.list.Items)
	for _, item := range p.list.Items {
		model.observeAgentResult(item)
	}
	b.selected = max(0, selected)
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
	return nil
}

func (model *transcriptState) receiveTranscriptPage(reply transcriptReply) (*detailRead, bool) {
	b := &model.browser
	p := reply.page
	if !model.detailOpen || !b.loading || reply.generation != b.generation || p.key != b.requested {
		return nil, false
	}
	b.loading = false
	b.cancel = nil
	position := b.markdown
	b.page = nil
	b.markdown = transcriptMarkdownDetail{}
	if reply.err != nil {
		if model.review.open && p.key.source == protocol.TranscriptInput && reply.err == protocol.TranscriptChanged {
			// 首次检查已发布，等列表安装新来源后再读，不重试旧查询。
			model.review.dirty = true
			return nil, true
		}
		b.errorText = "Content unavailable"
		if p.key.kind == transcriptOutputPage {
			b.errorText = "Saved output unavailable"
		}
		return nil, true
	}
	if p.key.kind == transcriptListPage {
		return model.receiveDetailList(p), true
	}
	notes, offset := p.body.TranscriptResultNotes, p.body.Offset
	if p.key.kind == transcriptOutputPage {
		notes, offset = p.output.TranscriptResultNotes, p.output.Offset
	}
	if !b.matchesDetail(p.key) || !p.validDetail() || !notes.ValidFor(b.items[b.selected].Activity.Tool) {
		b.errorText = "Invalid transcript body"
		if p.key.kind == transcriptOutputPage {
			b.errorText = "Invalid saved output page"
		}
		return nil, true
	}
	keep := b.resultExtras(p.extras)
	if !b.install(p, pageRequired, keep...) {
		b.errorText = "Display cache budget"
		return nil, true
	}
	model.main.observeBody(p)
	if !p.key.backward && p.key.offset > b.offset {
		if len(b.previous) == 4 {
			b.previous = b.previous[1:]
		}
		b.previous = append(b.previous, b.offset)
	} else if p.key.offset < b.offset && len(b.previous) > 0 {
		b.previous = b.previous[:len(b.previous)-1]
	}
	b.offset = offset
	b.page = &p
	model.detailScroll = b.resumeScroll
	b.resumeScroll = 0
	if b.source == protocol.TranscriptText && b.entrySource == p.key.cursor && b.entryOffset > 0 && offset == 0 && uint64(b.entryOffset) < p.body.NextOffset && model.detailScroll == 0 {
		b.markdown.sourceAnchor = b.entryOffset
		b.markdown.preserveAnchor = true
		b.entryOffset = 0
	}
	if position.rows != nil {
		// 命中和异步回执都只交接阅读选择，不复用实时正文的派生行。
		b.markdown = transcriptMarkdownDetail{raw: position.raw, sourceAnchor: position.sourceAnchor, preserveAnchor: true}
	}
	if p.key.source == protocol.TranscriptResult {
		// 正文和保存输出均可先于列表补齐提示，保留终态已确认的缩减信息。
		item := &b.items[b.selected]
		item.ModelShortened = item.ModelShortened || notes.ModelShortened
		item.CoverageIncomplete = item.CoverageIncomplete || notes.CoverageIncomplete
		item.SummaryOnly = item.SummaryOnly || notes.SummaryOnly
	}
	for _, extra := range reply.extras {
		if !slices.Contains(keep, extra.key) || !extra.validDetail() {
			continue
		}
		b.install(extra, pageOptional, keep...)
	}
	model.mergeLiveReasoning()
	return nil, true
}

// 这里只判断查询边界。落在范围内的调用不一定在这一页，仍须核对。
func (key transcriptPageKey) inListRange(cursor protocol.TranscriptCursor) bool {
	if key.through != 0 && cursor.Sequence > key.through {
		return false
	}
	if !key.cursor.Valid() {
		return true
	}
	if key.backward {
		return key.cursor.Before(cursor)
	}
	return cursor.Before(key.cursor)
}

func validDetailList(page protocol.TranscriptListPage, key transcriptPageKey) bool {
	if page.Validate() != nil || key.mode != protocol.TranscriptDetail {
		return false
	}
	for _, item := range page.Items {
		if !key.inListRange(item.Cursor) {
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
		if key.source != protocol.TranscriptResult && p.body.TranscriptResultNotes != (protocol.TranscriptResultNotes{}) {
			return false
		}
		if p.body.Validate() != nil || p.body.DetailSequence != key.detailSequence || key.source == protocol.TranscriptResult && p.body.ResultSequence() != key.detailSequence {
			return false
		}
	case transcriptOutputPage:
		if p.output.Validate() != nil || p.output.CommandSequence != key.detailSequence {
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
	key := b.items[b.selected].pageKey(b.source, b.stream)
	key.offset, key.backward = b.offset, backward
	return key
}

func (item transcriptDetailItem) pageKey(source protocol.TranscriptBodySource, stream protocol.ToolOutputSource) transcriptPageKey {
	key := transcriptPageKey{invocation: item.Activity.InvocationID, kind: transcriptBodyPage, cursor: item.Cursor, source: source}
	if stream != "" {
		// 保存的输出只属于调用和流，从输入或检查切换过来仍复用同一页。
		key.kind, key.stream, key.source = transcriptOutputPage, stream, protocol.TranscriptResult
		key.detailSequence = item.CommandSequence
		return key
	}
	switch source {
	case protocol.TranscriptInput:
		// 首个前置检查将输入摘要切换为原始请求，后续检查不再改变原文。
		key.originalInput = item.PreHook != nil
	case protocol.TranscriptResult:
		key.detailSequence = item.ResultSequence()
		// Shell 结果连同输入一起预取，不能命中另一个输入来源的组合。
		key.originalInput = item.Activity.Tool == protocol.ToolShell && item.PreHook != nil
	case protocol.TranscriptStopHooks:
		if stop := item.StopHook; stop != nil {
			key.detailSequence = stop.DetailSequence
			key.stopTarget = stop.Target
			key.stopPlanDigest = stop.PlanDigest
		}
	case protocol.TranscriptPostHooks:
		key.detailSequence = item.DetailSequence
	case protocol.TranscriptPreHooks:
		if item.PreHook != nil {
			key.detailSequence = item.PreHook.PreInput.Sequence()
		}
	}
	return key
}

func detailPositionIndex(source protocol.TranscriptBodySource, stream protocol.ToolOutputSource) int {
	switch stream {
	case protocol.ToolStdout:
		return 3
	case protocol.ToolStderr:
		return 4
	case protocol.ToolMCPResult, protocol.ToolSearchResult:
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

func (model *transcriptState) switchDetail(source protocol.TranscriptBodySource, stream protocol.ToolOutputSource) {
	b := &model.browser
	b.positions[detailPositionIndex(b.source, b.stream)] = transcriptDetailPosition{model.detailScroll, b.offset, append([]uint64(nil), b.previous...)}
	b.source, b.stream = source, stream
	position := b.positions[detailPositionIndex(source, stream)]
	b.resumeScroll = position.scroll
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

// 预取、方向键和提示共用首个可读流。只有两个命令流都可读时才能切换。
func readableOutput(item protocol.TranscriptListItem) (first protocol.ToolOutputSource, dual bool) {
	if inheritedOutputOrigin(item).Valid() {
		return "", false
	}
	switch {
	case item.MCP.Readable:
		return protocol.ToolMCPResult, false
	case item.Search.Readable:
		return protocol.ToolSearchResult, false
	case item.Stdout.Readable:
		return protocol.ToolStdout, item.Stderr.Readable
	case item.Stderr.Readable:
		return protocol.ToolStderr, false
	default:
		return "", false
	}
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
		case tea.KeyUp, tea.KeyDown, tea.KeyEnter:
			b.waitingForEntry = false
		}
		switch key.Type {
		case tea.KeyUp:
			b.selected = max(0, b.selected-1)
		case tea.KeyDown:
			b.selected = min(max(0, len(b.items)-1), b.selected+1)
		case tea.KeyPgUp:
			return model.scrollDetailList(-b.rows)
		case tea.KeyPgDown:
			return model.scrollDetailList(b.rows)
		case tea.KeyEnter:
			if len(b.items) > 0 {
				item := b.items[b.selected]
				b.resumeScroll = 0
				b.detail = true
				model.detailScroll = 0
				b.markdown = transcriptMarkdownDetail{}
				b.positions = [9]transcriptDetailPosition{}
				b.stream = ""
				b.offset = 0
				b.previous = nil
				b.source = protocol.TranscriptText
				if source, ok := model.mainItem(item.Cursor); ok && item.Cursor == b.entrySource && (source.textBytes > 64<<10 || item.Kind == domain.TranscriptUser) && uint64(b.entryOffset) < source.textBytes {
					b.offset = uint64(b.entryOffset)
					b.entryOffset = 0
				}
				if item.Kind == domain.TranscriptCall {
					b.source = protocol.TranscriptResult
					if !hasToolResult(item.Activity) {
						b.source = protocol.TranscriptInput
					}
				}
				return model.loadTranscriptDetail()
			}
		}
		return nil
	}
	if b.selected >= len(b.items) {
		return nil
	}
	item := b.items[b.selected]
	if !model.review.open && (b.loading || b.rows > 0 && b.metrics.rows == 0) && (key.Type == tea.KeyPgDown || key.Type == tea.KeyPgUp || key.Type == tea.KeyUp || key.Type == tea.KeyDown) && model.reasoningPreviewForItem(item) == nil {
		return nil
	}
	if key.Type == tea.KeyRunes && string(key.Runes) == "r" && b.hasMarkdownDetail() && b.page.body.Offset == 0 && b.page.body.NextOffset == b.page.body.TotalBytes {
		b.markdown.raw = !b.markdown.raw
		b.markdown.preserveAnchor = true
		return nil
	}
	switch key.Type {
	case tea.KeyTab:
		if _, dual := readableOutput(item.TranscriptListItem); dual {
			stream := protocol.ToolStdout
			if b.stream == "" || b.stream == protocol.ToolStdout {
				stream = protocol.ToolStderr
			}
			model.switchDetail(b.source, stream)
			return model.loadTranscriptDetail()
		}
	case tea.KeyRight:
		if item.StopHook != nil && item.Kind != domain.TranscriptCall {
			model.switchDetail(protocol.TranscriptStopHooks, "")
			return model.loadTranscriptDetail()
		}
		if item.Kind == domain.TranscriptCall {
			if b.source == protocol.TranscriptInput && b.stream == "" && item.PreHook != nil {
				model.switchDetail(protocol.TranscriptPreHooks, "")
			} else if (b.source == protocol.TranscriptInput || b.source == protocol.TranscriptPreHooks) && b.stream == "" {
				model.switchDetail(protocol.TranscriptResult, "")
			} else if b.source == protocol.TranscriptResult && b.stream == "" && item.DetailSequence > 0 && (item.PreHook == nil || item.PostHook != nil || item.DetailSequence > item.PreHook.PreInput.Sequence()) {
				model.switchDetail(protocol.TranscriptPostHooks, "")
			} else if first, _ := readableOutput(item.TranscriptListItem); first != "" && b.stream == "" {
				model.switchDetail(b.source, first)
			} else {
				return nil
			}
			return model.loadTranscriptDetail()
		}
	case tea.KeyLeft:
		if item.StopHook != nil && item.Kind != domain.TranscriptCall {
			model.switchDetail(protocol.TranscriptText, "")
			return model.loadTranscriptDetail()
		}
		if item.Kind == domain.TranscriptCall {
			if b.stream != "" || b.source == protocol.TranscriptPostHooks {
				model.switchDetail(protocol.TranscriptResult, "")
			} else if b.source == protocol.TranscriptResult && item.PreHook != nil {
				model.switchDetail(protocol.TranscriptPreHooks, "")
			} else {
				model.switchDetail(protocol.TranscriptInput, "")
			}
			return model.loadTranscriptDetail()
		}
	case tea.KeyDown, tea.KeyPgDown:
		if (model.review.open || b.rows == 0) && key.Type == tea.KeyDown {
			model.detailScroll++
			return nil
		}
		if !model.review.open && model.detailScroll < b.metrics.limit {
			step := 1
			if key.Type == tea.KeyPgDown {
				step = b.metrics.rows
			}
			model.detailScroll = min(b.metrics.limit, model.detailScroll+step)
			return nil
		}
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
	case tea.KeyUp, tea.KeyPgUp:
		if model.review.open && key.Type == tea.KeyUp {
			model.detailScroll = max(0, model.detailScroll-1)
			return nil
		}
		if !model.review.open && model.detailScroll > 0 {
			step := 1
			if key.Type == tea.KeyPgUp {
				step = max(1, b.metrics.rows)
			}
			model.detailScroll = max(0, model.detailScroll-step)
			return nil
		}
		if model.reasoningPreviewForItem(item) != nil {
			return nil
		}
		if b.offset > 0 {
			if !model.review.open {
				b.resumeScroll = int(^uint(0) >> 1)
			}
			if len(b.previous) == 0 {
				pageKey := b.detailKey(true)
				return model.loadTranscriptPage(pageKey)
			}
			key := b.detailKey(false)
			key.offset = b.previous[len(b.previous)-1]
			return model.loadTranscriptPage(key)
		}

	}
	return nil
}

func (b *transcriptBrowser) currentCall(id string) (*protocol.TranscriptListItem, bool) {
	for i := range b.items {
		if b.items[i].Activity.InvocationID == id {
			return &b.items[i].TranscriptListItem, i == b.selected
		}
	}
	return nil, false
}

// 前置和后置检查各自使用正文查询绑定的序号。
func (b *transcriptBrowser) pruneCheckLists(id string, call *protocol.TranscriptListItem, source protocol.TranscriptBodySource, sequence uint64) (protocol.TranscriptCursor, bool) {
	return b.pruneCallLists(id, call, func(row protocol.TranscriptListItem) bool {
		item := transcriptDetailItem{TranscriptListItem: row}
		return item.pageKey(source, "").detailSequence >= sequence
	})
}

// 淘汰过期页时保留调用位置。当前行优先，主线页只能定位，不能证明通知早于翻页。
func (b *transcriptBrowser) pruneCallLists(id string, call *protocol.TranscriptListItem, confirms func(protocol.TranscriptListItem) bool) (cursor protocol.TranscriptCursor, confirmed bool) {
	if call != nil {
		cursor, confirmed = call.Cursor, confirms(*call)
	}
	b.discard(func(p cachedTranscriptPage) bool {
		for _, item := range p.list.Items {
			if item.Activity.InvocationID == id {
				cursor = item.Cursor
				if confirms == nil || !confirms(item) {
					return true
				}
				if call == nil && p.key.mode == protocol.TranscriptDetail {
					confirmed = true
				}
				return false
			}
		}
		return false
	})
	return cursor, confirmed
}

func (b *transcriptBrowser) invalidateCall(id string, source protocol.TranscriptBodySource, firstPre bool) {
	b.pruneCallLists(id, nil, nil)
	b.invalidateSource(id, source, firstPre)
}

func (b *transcriptBrowser) invalidateSource(id string, source protocol.TranscriptBodySource, firstPre bool) {
	b.discard(func(p cachedTranscriptPage) bool {
		return p.key.invocation == id && (p.key.source == source || firstPre && p.key.source == protocol.TranscriptInput && !p.key.originalInput)
	})
}

func (model *transcriptState) refreshChangedList(changed protocol.TranscriptCursor) *detailRead {
	b := &model.browser
	if !model.detailOpen || b.detail || !b.loading && !b.listDirty {
		return nil
	}
	if b.loading && changed.Valid() && !b.requested.inListRange(changed) {
		return nil
	}
	return model.loadTranscriptPage(b.currentList())
}

func (h *transcriptState) scrollDetailList(distance int) *detailRead {
	b := &h.browser
	if b.rows == 0 || b.loading || b.listDirty || b.errorText != "" || len(b.items) == 0 {
		return nil
	}
	b.waitingForEntry = false
	top := min(max(0, len(b.items)-b.rows), max(0, b.listTop+distance))
	if top != b.listTop {
		b.listTop = top
		b.selected = max(top, min(top+b.rows-1, b.selected))
	} else if distance < 0 && b.canPageUp {
		return h.loadTranscriptPage(transcriptPageKey{mode: protocol.TranscriptDetail, kind: transcriptListPage, cursor: b.items[0].Cursor, backward: true, through: b.listKey.through})
	} else if distance > 0 && b.nextBefore.Valid() {
		return h.loadTranscriptPage(transcriptPageKey{mode: protocol.TranscriptDetail, kind: transcriptListPage, cursor: b.nextBefore, through: b.listKey.through})
	}
	return nil
}
