package tui

import (
	"context"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

const changesCommandName = "changes"

type turnChangeQueries interface {
	ListTurnChanges(context.Context, protocol.TurnChangeQuery) (protocol.TurnChangePage, error)
}

// turnReview 的范围跟随已确认开始的回合。只有首条本地输入安装后才能查询。
type turnReview struct {
	queries              turnChangeQueries
	turn                 domain.TurnID
	readable             bool
	open, switched       bool
	anchor               transcriptAnchor
	start, selected, top int
	pinned               bool
	page                 *protocol.TurnChangePage
	request              *operationHandle
	dirty, failed        bool
	reloadDetail         bool
}

type changeReply struct {
	request *operationHandle
	page    protocol.TurnChangePage
	err     error
}

// WithTurnReview 只启用当前转录宿主实际提供的审阅能力。
func (m Model) WithTurnReview(latest domain.TurnID) Model {
	m.closeChanges()
	h := &m.history
	queries, _ := h.browser.queries.(turnChangeQueries)
	h.review = turnReview{queries: queries, turn: latest, readable: latest.Valid()}
	return m
}

func (m *Model) openChanges(head, remainder string) {
	r := &m.history.review
	m.editor.completion.suppress(completionDismissed)
	switch {
	case strings.TrimSpace(remainder) != "":
		m.errorSummary = "invalid_command: /changes does not accept arguments"
	case !m.chatComposerEditable() || m.planReview.waiting() || m.handoffIntent != nil || m.compaction.stop != nil:
		m.errorSummary = "session_busy: change review is unavailable while transitioning"
	case r.queries == nil || !m.history.browser.thread.Valid():
		m.errorSummary = "invalid_command: change review is unavailable"
	default:
		m.errorSummary = ""
		m.effort.clearFeedback()
		if head == "/"+changesCommandName {
			m.editor.composer.clear()
		}
		r.anchor = m.history.reading.anchor
		r.open = true
		r.dirty = r.readable
	}
}

func (r *turnReview) cancel() {
	if r.request != nil {
		r.request.revoke()
		r.request = nil
	}
	r.dirty = false
}

func (r *turnReview) pin() {
	if r.open && r.page != nil && len(r.page.Items) > 0 {
		r.pinned = true
	}
}

func (h *transcriptState) releaseChanges() {
	r := &h.review
	r.cancel()
	if h.detailOpen {
		h.leaveChangeDetail()
	}
	h.browser.discard(func(page cachedTranscriptPage) bool { return page.key.kind == transcriptReviewPage })
	r.page = nil
	r.failed = false
	r.top, r.selected = 0, 0
}

func (h *transcriptState) beginReviewTurn(turn domain.TurnID) {
	r := &h.review
	if r.open {
		h.releaseChanges()
	}
	*r = turnReview{queries: r.queries, turn: turn, open: r.open, switched: r.open, anchor: r.anchor}
}

func (m *Model) closeChanges() {
	h := &m.history
	r := &h.review
	if !r.open {
		return
	}
	h.releaseChanges()
	if h.reading.detached {
		h.reading.anchor = r.anchor
		h.reading.restore(h.reading.anchors)
	}
	*r = turnReview{queries: r.queries, turn: r.turn, readable: r.readable}
}

// 请求句柄同时标识挂载内的一代读取。相同目标只合并通知，不取消已取得的中间页。
func (m *Model) scheduleChanges() tea.Cmd {
	r := &m.history.review
	if !r.open || !r.readable || !r.dirty || r.request != nil || r.queries == nil {
		return nil
	}
	request := &operationHandle{}
	r.dirty = false
	r.request = request
	query := protocol.TurnChangeQuery{ThreadID: m.history.browser.thread, TurnID: r.turn, Start: r.start}
	queries := r.queries
	return m.operation(request, func(ctx context.Context) tea.Msg {
		page, err := queries.ListTurnChanges(ctx, query)
		return changeReply{request, page, err}
	}, changeReply{request: request, err: context.Canceled})
}

func (m *Model) acceptChanges(reply changeReply) bool {
	h := &m.history
	r := &h.review
	if !r.open || r.request == nil || reply.request != r.request {
		return false
	}
	r.request = nil
	p := &reply.page
	target := protocol.TurnChangeQuery{ThreadID: h.browser.thread, TurnID: r.turn, Start: r.start}
	if reply.err != nil || p.Query != target || p.Validate() != nil || !r.keepsSelection(p) {
		r.failed = true
		if h.detailOpen {
			h.leaveChangeDetail()
		}
		return true
	}
	if !r.pinned && p.Total > r.start+protocol.TurnChangePageSize {
		h.changePage((p.Total-1)/protocol.TurnChangePageSize*protocol.TurnChangePageSize, false)
		return true
	}
	slot := cachedTranscriptPage{key: transcriptPageKey{kind: transcriptReviewPage}, changes: p}
	if !h.browser.install(slot, pageRequired) {
		r.failed = true
		return true
	}
	if r.page == nil && r.start > 0 && r.start+r.selected+1 == p.Total {
		r.pinned = false
	}
	r.page = slot.changes
	r.failed = false
	if !r.pinned {
		r.selected = max(0, len(p.Items)-1)
	}
	r.fit(m.changeRows())
	if h.detailOpen {
		h.updateChangeDetail(p.Items[r.selected].Call)
	}
	return true
}

// 同一页的已发布调用只会追加，固定项还必须与原生锚点和调用身份一致。
func (r *turnReview) keepsSelection(p *protocol.TurnChangePage) bool {
	if r.page == nil {
		return !r.pinned || r.selected < len(p.Items)
	}
	if p.Total < r.page.Total || p.FileOperations < r.page.FileOperations || p.Paths < r.page.Paths || p.Commands < r.page.Commands {
		return false
	}
	if r.pinned && len(r.page.Items) > 0 {
		old, next := r.page.Items[r.selected].Call, p.Items[r.selected].Call
		return old.Cursor == next.Cursor && old.Activity.InvocationID == next.Activity.InvocationID
	}
	return true
}

func (h *transcriptState) changePage(start int, pin bool) {
	h.releaseChanges()
	r := &h.review
	r.start, r.pinned, r.dirty = start, pin, true
}

func (r *turnReview) fit(rows int) {
	if rows > 0 {
		r.top = max(0, min(r.top, r.selected))
		r.top = max(r.top, r.selected-rows+1)
	}
}
