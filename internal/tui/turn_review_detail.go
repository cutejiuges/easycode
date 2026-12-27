package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/protocol"
)

// 审阅只借用转录浏览器的当前详情。列表仍由单轮查询刷新。
func (h *transcriptState) enterChangeDetail() *detailRead {
	r := &h.review
	r.pin()
	return h.enterToolDetail(r.page.Items[r.selected].Call)
}

func (h *transcriptState) enterToolDetail(call protocol.TranscriptListItem) *detailRead {
	b := &h.browser
	h.detailOpen = true
	b.items = []transcriptDetailItem{{TranscriptListItem: call}}
	b.selected = 0
	b.detail, b.listDirty = false, false
	b.invalidate()
	return h.handleTranscriptBrowserKey(tea.KeyMsg{Type: tea.KeyEnter})
}

func (h *transcriptState) leaveChangeDetail() {
	b := &h.browser
	b.invalidate()
	b.page, b.items = nil, nil
	b.markdown = transcriptMarkdownDetail{}
	b.detail, h.detailOpen, h.review.reloadDetail = false, false, false
	h.detailScroll = 0
}

// 列表读取期间可能切换了来源。安装时同时核对当前正文、预取和已离开来源的位置。
func (h *transcriptState) updateChangeDetail(call protocol.TranscriptListItem) {
	item := &h.browser.items[0]
	previous := *item
	item.TranscriptListItem = call
	if previous.ExecutionAdmitted != call.ExecutionAdmitted || previous.Activity.Status != call.Activity.Status {
		h.browser.invalidateCall(call.Activity.InvocationID, protocol.TranscriptResult, false)
		h.invalidateChangeDetail(call.Activity.InvocationID, protocol.TranscriptResult, false)
	}
	for _, source := range []protocol.TranscriptBodySource{protocol.TranscriptPreHooks, protocol.TranscriptPostHooks} {
		if previous.pageKey(source, "").detailSequence != item.pageKey(source, "").detailSequence {
			firstPre := source == protocol.TranscriptPreHooks && previous.PreHook == nil
			h.invalidateChangeDetail(call.Activity.InvocationID, source, firstPre)
		}
	}
}

// 发布快照早于发送通知。即使已退出详情或改选其他调用，仍按当前页核对。
func (r *turnReview) findCall(id string) *protocol.TranscriptListItem {
	if r.page == nil {
		return nil
	}
	for i := range r.page.Items {
		call := &r.page.Items[i].Call
		if call.Activity.InvocationID == id {
			return call
		}
	}
	return nil
}

func (h *transcriptState) reviewToolCommitted(id string, kind protocol.EventKind) {
	call := h.review.findCall(id)
	if _, confirmed := h.browser.pruneToolLists(id, call, kind); confirmed {
		return
	}
	h.browser.invalidateSource(id, protocol.TranscriptResult, false)
}

func (h *transcriptState) reviewCheckCommitted(id string, source protocol.TranscriptBodySource, sequence uint64, firstPre bool) {
	h.review.dirty = true
	b := &h.browser
	call := h.review.findCall(id)
	if _, confirmed := b.pruneCheckLists(id, call, source, sequence); confirmed {
		return
	}
	if call != nil {
		firstPre = firstPre && call.PreHook == nil
	}
	b.invalidateSource(id, source, firstPre)
	h.invalidateChangeDetail(id, source, firstPre)
}

// 调用来源变化时立即撤销受影响的正文和预取。新列表确认来源后才发起替代读取。
func (h *transcriptState) invalidateChangeDetail(id string, source protocol.TranscriptBodySource, firstPre bool) {
	b := &h.browser
	if !h.detailOpen || b.items[0].Activity.InvocationID != id {
		return
	}
	b.positions[detailPositionIndex(source, "")] = transcriptDetailPosition{}
	if firstPre {
		b.positions[detailPositionIndex(protocol.TranscriptInput, "")] = transcriptDetailPosition{}
	}
	if source == protocol.TranscriptResult {
		b.positions[detailPositionIndex(source, protocol.ToolStdout)] = transcriptDetailPosition{}
		b.positions[detailPositionIndex(source, protocol.ToolStderr)] = transcriptDetailPosition{}
	}
	matches := b.stream == "" && b.source == source || b.stream != "" && source == protocol.TranscriptResult
	if !matches && !(firstPre && b.stream == "" && (b.source == protocol.TranscriptInput || b.source == protocol.TranscriptResult && b.loading)) {
		return
	}
	b.invalidate()
	b.page = nil
	b.offset, b.previous = 0, nil
	h.review.reloadDetail = true
}

// 提交可能先于按键到达。只等待当前来源缺少的证据，不因其他调用刷新而阻塞。
func (h *transcriptState) awaitingChangeSource(key transcriptPageKey) bool {
	r := &h.review
	if !r.open || key.invocation == "" || !r.dirty && r.request == nil {
		return false
	}
	id := key.invocation
	switch key.source {
	case protocol.TranscriptPreHooks:
		return h.preInputs[id].PreInput.Sequence() > key.detailSequence
	case protocol.TranscriptPostHooks:
		return h.postHooks[id].DetailSequence > key.detailSequence
	case protocol.TranscriptInput:
		return h.preInputs[id].PreInput.Sequence() != 0 && h.browser.items[0].PreHook == nil
	}
	return false
}

func (h *transcriptState) refreshChangeDetail() *detailRead {
	r := &h.review
	if !r.reloadDetail || r.failed {
		return nil
	}
	r.reloadDetail = false
	return h.loadTranscriptDetail()
}

func (m Model) handleChangeKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Paste || key.Alt {
		return m, nil
	}
	h := &m.history
	r := &h.review
	if key.Type == tea.KeyCtrlC || key.Type == tea.KeyEsc {
		if key.Type == tea.KeyEsc && h.detailOpen {
			h.leaveChangeDetail()
			return m, nil
		}
		m.closeChanges()
		if key.Type == tea.KeyCtrlC && m.statusCanCancel() {
			return m.handleCancelKey()
		}
		return m, nil
	}
	rows := m.changeRows()
	if rows == 0 || r.failed || r.page == nil || len(r.page.Items) == 0 {
		return m, nil
	}
	if h.detailOpen {
		if rows < 5 || m.widthOrDefault() < 36 {
			return m, nil
		}
		if r.reloadDetail {
			return m, nil
		}
		read := h.handleTranscriptBrowserKey(key)
		return m, m.readDetail(read)
	}
	last := len(r.page.Items) - 1
	switch key.Type {
	case tea.KeyEnter:
		if rows < 5 || m.widthOrDefault() < 36 {
			return m, nil
		}
		read := h.enterChangeDetail()
		return m, m.readDetail(read)
	case tea.KeyUp, tea.KeyPgUp:
		if r.start > 0 && (r.selected == 0 || key.Type == tea.KeyPgUp) {
			h.changePage(r.start-protocol.TurnChangePageSize, true)
			r.selected = protocol.TurnChangePageSize - 1
			return m, nil
		}
		if key.Type == tea.KeyPgUp {
			r.selected = 0
		} else {
			r.selected = max(0, r.selected-1)
		}
	case tea.KeyDown, tea.KeyPgDown:
		if (r.selected == last || key.Type == tea.KeyPgDown) && r.start+last+1 < r.page.Total {
			h.changePage(r.start+protocol.TurnChangePageSize, key.Type == tea.KeyDown)
			return m, nil
		}
		if key.Type == tea.KeyPgDown {
			r.selected = last
		} else {
			r.selected = min(last, r.selected+1)
		}
	default:
		return m, nil
	}
	r.pinned = r.start+r.selected+1 < r.page.Total
	r.fit(rows)
	return m, nil
}
