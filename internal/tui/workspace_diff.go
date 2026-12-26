package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

const diffCommandName = "diff"

// WorkspaceDiffQueries 由活动聊天宿主绑定工作区与进程寿命，不能按任意路径读取。
type WorkspaceDiffQueries interface {
	List(context.Context, domain.GitDiffList) (domain.GitDiffList, error)
	Detail(context.Context, domain.GitDiffSelection) (domain.GitDiffDetail, error)
}

type diffPosition struct {
	selected, top int
}

// workspaceDiff 的列表只随显式查询替换，不跟随回合、工具进度或转录分页。
type workspaceDiff struct {
	queries WorkspaceDiffQueries
	open    bool
	anchor  transcriptAnchor
	request *diffRequest

	list      domain.GitDiffList
	source    domain.GitDiffSource
	positions [domain.GitConflicts + 1]diffPosition
	page      []string
	stale     bool
	message   string
	detail    bool
	preview   diffPreview
}

type diffQueryPhase uint8

const (
	diffReadList diffQueryPhase = iota
	diffReadDetail
	diffRefreshList
	diffRefreshDetail
)

// 列表查询没有选择。详情的选择绑定本次观察，在请求存续期间不允许改变。
type diffRequest struct {
	handle    operationHandle
	scope     chatScope
	selection domain.GitDiffSelection
	refresh   bool
}

type diffReply struct {
	request *diffRequest
	list    domain.GitDiffList
	detail  domain.GitDiffDetail
	err     error
}

// WithWorkspaceDiffQueries 即使在同一线程内重绑，也必须撤销上一次打开的全部读取。
func (m Model) WithWorkspaceDiffQueries(queries WorkspaceDiffQueries) Model {
	m.closeWorkspaceDiff()
	m.diff.queries = queries
	return m
}

func (m Model) openWorkspaceDiff(head, remainder string) (tea.Model, tea.Cmd) {
	s := &m.editor.completion
	if s.rows > 0 {
		// 在值快照上完整校验替换。缩写、拒绝和超限均不修改原有回顾位置。
		draft := m.editor.composer
		if err := draft.complete(s.target, s.selectedCandidate()); err != nil {
			m.errorSummary = "invalid_input: " + err.Error()
			s.layout(m.widthOrDefault(), m.completionSpace())
			return m, nil
		}
	}
	s.suppress(completionDismissed)
	switch {
	case strings.TrimSpace(remainder) != "":
		m.errorSummary = "invalid_command: /diff does not accept arguments"
	case !m.chatComposerEditable() || m.planReview.waiting() || m.handoffIntent != nil || m.compaction.stop != nil:
		m.errorSummary = "session_busy: workspace review is unavailable while transitioning"
	case m.diff.queries == nil || m.operations == nil || !m.scope.valid() || m.outputs == nil:
		m.errorSummary = "invalid_command: workspace review is unavailable"
	default:
		m.errorSummary = ""
		m.effort.clearFeedback()
		if head == "/"+diffCommandName {
			m.editor.composer.clear()
		}
		if q := &m.panelQuery; q.accepted && (q.kind == protocol.CommandQueryContext || q.kind == protocol.CommandQueryCache) {
			// 只撤掉旧展示意图。已接纳的上下文查询仍可提供权威的设置观测。
			if q.kind == protocol.CommandQueryContext {
				m.inspection.retiredContext = q.id
			}
			q.clear()
		}
		m.diff.open, m.diff.anchor = true, m.history.reading.anchor
		cmd := m.queryWorkspaceDiff(diffReadList)
		return m, cmd
	}
	return m, nil
}

func (d *workspaceDiff) cancel() {
	if d.request != nil {
		d.request.handle.revoke()
		d.request = nil
	}
}

// 列表被替换、失效或面板退出时撤销选择。仅取消刷新仍须允许查看原列表。
func (d *workspaceDiff) releaseList() {
	if d.list != nil {
		d.list.Retire()
		d.list = nil
	}
}

func (m *Model) closeWorkspaceDiff() {
	d := &m.diff
	if !d.open {
		return
	}
	d.cancel()
	d.releaseList()
	if v := &m.history.reading; v.detached {
		v.anchor = d.anchor
		v.restore(v.anchors)
	}
	*d = workspaceDiff{queries: d.queries}
}

// 每次调度生成唯一请求，期限包括延迟调度和宿主等待时间。命令不捕获整个聊天状态。
func (m *Model) queryWorkspaceDiff(phase diffQueryPhase) tea.Cmd {
	d := &m.diff
	d.cancel()
	request := &diffRequest{scope: m.scope, refresh: phase == diffRefreshList || phase == diffRefreshDetail}
	detail := phase == diffReadDetail || phase == diffRefreshDetail
	if detail {
		request.selection = domain.GitDiffSelection{List: d.list, Source: d.source, Index: d.position().selected}
	}
	d.request = request
	q, prior, deadline := d.queries, d.list, time.Now().Add(domain.GitDiffTimeout)
	return m.operation(&request.handle, func(parent context.Context) tea.Msg {
		ctx, cancel := context.WithDeadline(parent, deadline)
		defer cancel()
		reply := diffReply{request: request}
		if err := ctx.Err(); err != nil {
			reply.err = err
		} else if detail {
			reply.detail, reply.err = q.Detail(ctx, request.selection)
		} else {
			reply.list, reply.err = q.List(ctx, prior)
		}
		return reply
	}, diffReply{request: request, err: context.Canceled})
}

func (m Model) receiveWorkspaceDiff(reply diffReply) (tea.Model, tea.Cmd) {
	d := &m.diff
	// 关闭、改选、换列表或重绑都先作废旧请求，即使再次进入同一条目也不能复用。
	if !d.open || d.request == nil || d.request != reply.request || d.request.scope != m.scope {
		return m, nil
	}
	sel := d.request.selection
	d.request = nil
	if reply.err != nil {
		d.fail(sel.List != nil, reply.err)
	} else if sel.List != nil {
		d.preview.install(reply.detail)
	} else if d.installList(reply.list) {
		m.prepareWorkspaceDiff()
		cmd := m.queryWorkspaceDiff(diffRefreshDetail)
		return m, cmd
	}
	m.prepareWorkspaceDiff()
	return m, nil
}

func (d *workspaceDiff) fail(detail bool, err error) {
	var reason domain.GitDiffFailure
	switch {
	case errors.As(err, &reason):
	case errors.Is(err, context.DeadlineExceeded):
		reason = domain.GitTimedOut
	default:
		reason = domain.GitQueryFailed
	}
	switch reason {
	case domain.GitNotRepository, domain.GitUnsupported, domain.GitScopeLost, domain.GitCleanupFailed:
		d.releaseList()
		*d = workspaceDiff{queries: d.queries, open: true, anchor: d.anchor}
	case domain.GitFileChanged, domain.GitPreviewFailed, domain.GitObjectMissing, domain.GitTimedOut, domain.GitQueryFailed:
		if detail {
			d.preview = diffPreview{failure: reason.Error()}
			return
		}
	default:
		reason = domain.GitQueryFailed
	}
	d.stale = d.list != nil
	d.message = reason.Error()
}

func (d *workspaceDiff) position() *diffPosition { return &d.positions[d.source] }

func (d *workspaceDiff) lastSource() domain.GitDiffSource {
	if d.list.Count(domain.GitConflicts) > 0 {
		return domain.GitConflicts
	}
	return domain.GitUntracked
}

// installList 只能在相同来源内按原始路径恢复身份。缺项时最近位置仅用于列表选择。
func (d *workspaceDiff) installList(next domain.GitDiffList) bool {
	d.stale, d.message = false, ""
	found := false
	var first domain.GitDiffSource
	haveFirst := false
	for source := domain.GitUnstaged; source <= domain.GitConflicts; source++ {
		p := &d.positions[source]
		n := next.Count(source)
		if n == 0 {
			*p = diffPosition{}
			continue
		}
		if !haveFirst {
			first, haveFirst = source, true
		}
		if d.list != nil && d.list.Count(source) > 0 {
			path := d.list.Page(source, p.selected)[0].Path
			if index := next.Find(source, path); index >= 0 {
				p.selected = index
				if source == d.source {
					found = true
				}
			} else {
				p.selected = min(p.selected, n-1)
			}
		}
	}
	if d.list == nil || next.Count(d.source) == 0 {
		d.source = first
	}
	d.releaseList()
	d.list = next
	if !d.detail {
		return false
	}
	if !found {
		d.detail, d.preview = false, diffPreview{}
		d.message = "Entry left this source."
		if next.Partial() {
			d.message = "Entry not confirmed."
		}
		return false
	}
	// 列表已更新，旧正文只保留恢复阅读位置所需的单行证据。
	d.preview = diffPreview{bookmark: d.preview.readingPosition()}
	return true
}

func (m Model) handleWorkspaceDiffKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Paste || key.Alt {
		return m, nil
	}
	d := &m.diff
	switch {
	case key.Type == tea.KeyCtrlC:
		m.closeWorkspaceDiff()
		if m.statusCanCancel() {
			return m.handleCancelKey()
		}
	case d.detail && (key.Type == tea.KeyEsc || key.Type == tea.KeyLeft):
		d.cancel()
		d.detail, d.preview = false, diffPreview{}
		m.prepareWorkspaceDiff()
	case key.Type == tea.KeyEsc:
		m.closeWorkspaceDiff()
	case m.diffRows() == 0:
		return m, nil
	case key.Type == tea.KeyRunes && len(key.Runes) == 1 && key.Runes[0] == 'r':
		cmd := m.queryWorkspaceDiff(diffRefreshList)
		return m, cmd
	case d.request == nil && d.list != nil:
		if d.detail {
			d.preview.scroll(key.Type, m.diffRows())
		} else if key.Type == tea.KeyEnter && !d.stale && d.list.Count(d.source) > 0 {
			d.detail, d.message = true, ""
			m.prepareWorkspaceDiff()
			cmd := m.queryWorkspaceDiff(diffReadDetail)
			return m, cmd
		} else {
			d.move(key.Type, m.diffRows(), m.widthOrDefault())
		}
	}
	return m, nil
}

func (d *workspaceDiff) move(key tea.KeyType, rows, width int) {
	p, count := d.position(), d.list.Count(d.source)
	switch key {
	case tea.KeyLeft:
		if d.source > domain.GitUnstaged {
			d.source--
		}
	case tea.KeyRight:
		if d.source < d.lastSource() {
			d.source++
		}
	case tea.KeyHome:
		p.selected = 0
	case tea.KeyEnd:
		p.selected = count - 1
	case tea.KeyUp:
		p.selected--
	case tea.KeyDown:
		p.selected++
	case tea.KeyPgUp:
		p.selected -= rows
	case tea.KeyPgDown:
		p.selected += rows
	default:
		return
	}
	d.fit(rows, width)
}
