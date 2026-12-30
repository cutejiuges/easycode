package tui

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

const commandsName = "ps"

func commandsSupported() bool { return runtime.GOOS == "darwin" || linuxCommandsSupported() }

func linuxCommandsSupported() bool {
	return runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")
}
func isCommandsName(name string) bool  { return name == commandsName && commandsSupported() }
func isCommandsSlash(head string) bool { return head == "/"+commandsName && commandsSupported() }

type interactiveControls interface {
	ControlCommand(context.Context, protocol.Command) (protocol.CommandResult, error)
}

type commandQueries interface {
	ListCommands(context.Context, protocol.CommandQuery) (protocol.CommandPage, error)
}

type commandPanel struct {
	notices []string
	showing uint64

	queries                                    commandQueries
	watch, pending                             protocol.RequestID
	sequence, cursor                           uint64
	update                                     protocol.CommandUpdatePayload
	shown                                      commandFrame
	tick                                       protocol.ShellTarget
	elapsed                                    int64
	observed                                   time.Time
	request                                    *operationHandle
	rows                                       []protocol.CommandRow
	open, detail, confirm, stop, dirty, failed bool
	accepted, tmux, blurred                    bool
	selected, scroll, confirmScroll            int
	notice                                     string
}

type commandFrame struct {
	target               protocol.ShellTarget
	panel, confirm, stop bool
}
type commandReply struct {
	handle *operationHandle
	query  protocol.CommandQuery
	page   protocol.CommandPage
	err    error
}
type commandNoticeExpired struct{ sequence uint64 }
type commandTick struct {
	target protocol.ShellTarget
	at     time.Time
}
type commandFailed struct{ id protocol.RequestID }

func (v *commandPanel) reset() {
	if v.request != nil {
		v.request.revoke()
	}
	*v = commandPanel{sequence: v.sequence + 1}
}

// WithCommandControl 由交互宿主在转录和线程身份安装后绑定。
func (m Model) WithCommandControl(tmux bool) Model {
	m.background.reset()
	if queries, ok := m.history.browser.queries.(agentQueries); ok && m.scope.valid() && m.outputs != nil {
		if _, enabled := m.session.(interactiveControls); enabled {
			m.background.queries, m.background.tmux = queries, tmux
			m.background.watch = protocol.RequestID(fmt.Sprintf("tui-agent-watch-%d", m.background.sequence))
		}
	}
	v := &m.commands
	v.reset()
	queries, ok := m.history.browser.queries.(commandQueries)
	if _, enabled := m.session.(interactiveControls); ok && enabled && commandsSupported() && m.scope.valid() && m.outputs != nil {
		v.queries, v.tmux = queries, tmux
		v.watch = protocol.RequestID(fmt.Sprintf("tui-commands-%d", v.sequence))
	}
	return m
}

func (m Model) watchCommands() tea.Cmd {
	if m.commands.watch == "" {
		return nil
	}
	cmd, err := protocol.NewWatchCommandsCommand(m.commands.watch)
	if err != nil {
		return nil
	}
	return m.deliverCommand(cmd)
}

func (m Model) deliverCommand(c protocol.Command) tea.Cmd {
	host := m.session.(interactiveControls)
	failure := commandFailed{c.RequestID()}
	return m.operation(nil, func(ctx context.Context) tea.Msg {
		if _, err := host.ControlCommand(ctx, c); err != nil {
			return failure
		}
		return nil
	}, failure)
}

func (m Model) sendShellControl(stop bool) (tea.Model, tea.Cmd) {
	v := &m.commands
	a := v.update.Current
	if a == nil || v.pending != "" || v.blurred || v.shown != (commandFrame{target: a.Target, panel: stop, confirm: stop, stop: stop}) {
		return m, nil
	}
	v.sequence++
	id := protocol.RequestID(fmt.Sprintf("tui-command-%d", v.sequence))
	build := protocol.NewBackgroundExecCommand
	if stop {
		build = protocol.NewStopBackgroundExecCommand
	}
	cmd, err := build(id, a.Target)
	if err != nil {
		return m, nil
	}
	v.pending = id
	v.confirm, v.stop = false, false
	return m, m.deliverCommand(cmd)
}

func (v *commandPanel) reject(id protocol.RequestID) {
	if v.pending == id {
		v.pending = ""
		v.notice = "Command changed · Check /ps"
	}
	if v.watch == id {
		v.accepted = false
	}
}

func (v *commandPanel) resolve(result protocol.CommandResult) {
	id := result.RequestID()
	if result.Status() != protocol.CommandStatusAccepted {
		v.reject(id)
		return
	}
	switch id {
	case v.watch:
		v.accepted = true
	case v.pending:
		// 等待同一有序流的确认快照，期间不接受重复按键。
		if result.CommandKind() == protocol.CommandStopBackgroundExec {
			v.notice = "Stop requested"
		}
	}
}
func (v *commandPanel) activeID() string {
	if a := v.update.Current; a != nil && a.Phase != protocol.ShellOffered && a.Phase != protocol.ShellTransferring {
		return a.Target.Invocation
	}
	return ""
}

func (v *commandPanel) project(id protocol.RequestID, event protocol.Event) bool {
	if id != v.watch || !v.accepted {
		return false
	}
	p, err := protocol.DecodeCommandUpdate(event)
	if err != nil || p.Revision <= v.update.Revision || p.Finished < v.update.Finished {
		return false
	}
	if v.update.Revision == 0 {
		// 订阅首帧是历史基线，已有结论只在列表中展示。
		v.cursor = p.Finished
	}
	old, a := v.update.Current, p.Current
	changed := old == nil || a == nil || old.Target != a.Target || old.Phase != a.Phase
	if changed {
		v.pending, v.notice = "", ""
		v.confirm, v.stop = false, false
		v.dirty = v.dirty || v.open
		if old == nil || a == nil || old.Target != a.Target {
			v.elapsed = 0
			v.scroll = 0
		}
	}
	if a != nil {
		v.elapsed = max(v.elapsed, a.Progress.ElapsedMillis)
		v.observed = time.Now()
	}
	if p.Finished > v.update.Finished {
		v.failed = false
		v.dirty = true
	}
	v.update = p
	return true
}

func (m *Model) openCommands(head, remainder string) {
	v := &m.commands
	m.editor.completion.suppress(completionDismissed)
	switch {
	case strings.TrimSpace(remainder) != "":
		m.errorSummary = "invalid_command: /ps does not accept arguments"
	case !m.chatComposerEditable() || m.planReview.waiting() || m.handoffIntent != nil || m.compaction.stop != nil:
		m.errorSummary = "session_busy: command review is unavailable while transitioning"
	case v.queries == nil || !v.accepted:
		m.errorSummary = "invalid_command: command review is unavailable"
	default:
		m.errorSummary = ""
		m.effort.clearFeedback()
		if isCommandsSlash(head) {
			m.editor.composer.clear()
		}
		v.open, v.dirty, v.failed = true, true, false
		v.selected, v.scroll = 0, 0
	}
}

func (m Model) commandNoticeVisible() bool {
	v := &m.commands
	return len(v.notices) > 0 && !v.blurred && m.focus() == focusComposer && m.auxiliaryLayout(m.editor.candidateRows()).commandNotice
}

func (m *Model) scheduleCommands() tea.Cmd {
	v := &m.commands
	if !v.accepted {
		return nil
	}
	if m.focus() != focusCommands {
		v.confirm, v.stop = false, false
	}
	var tick tea.Cmd
	if a := v.update.Current; a != nil && a.Phase != protocol.ShellSaving && v.tick != a.Target {
		v.tick = a.Target
		tick = tea.Tick(time.Second, func(at time.Time) tea.Msg { return commandTick{a.Target, at} })
	}
	// 只给布局中实际可见的结论计时，焦点和可用行数改变后重新核对。
	if v.showing == 0 && m.commandNoticeVisible() {
		v.sequence++
		v.showing = v.sequence
		n := v.showing
		tick = tea.Batch(tick, tea.Tick(4*time.Second, func(time.Time) tea.Msg { return commandNoticeExpired{n} }))
	}
	if len(v.notices) == protocol.RecentCommands && !v.open {
		return tick
	}
	if v.request != nil || !v.dirty || !v.open && v.update.Finished <= v.cursor {
		return tick
	}
	q := protocol.CommandQuery{ThreadID: m.scope.threadID, Active: v.activeID(), After: v.cursor, Through: v.update.Finished}
	if len(v.notices) == protocol.RecentCommands {
		q.After = q.Through
	}
	handle, queries := &operationHandle{}, v.queries
	v.request, v.dirty = handle, false
	read := m.operation(handle, func(ctx context.Context) tea.Msg {
		page, err := queries.ListCommands(ctx, q)
		return commandReply{handle, q, page, err}
	}, commandReply{handle: handle, err: context.Canceled})
	return tea.Batch(tick, read)
}

func (v *commandPanel) selection() protocol.CommandRow {
	if v.selected >= len(v.rows) {
		return protocol.CommandRow{}
	}
	return v.rows[v.selected]
}

func (m *Model) receiveCommands(reply commandReply) tea.Cmd {
	v := &m.commands
	if reply.handle != v.request || v.request == nil {
		return nil
	}
	v.request = nil
	current := reply.query.Active == v.activeID() && reply.query.Through == v.update.Finished
	if !current {
		v.dirty = true
	}
	if reply.err != nil {
		if !current {
			return nil
		}
		v.failed = true
		v.confirm, v.stop = false, false
		return nil
	}
	v.failed = false
	var read *detailRead
	before := v.cursor
	for _, row := range reply.page.Notices {
		if len(v.notices) == protocol.RecentCommands {
			break
		}
		if row.Call.CommandSequence <= v.cursor || row.Call.CommandSequence > reply.query.Through {
			continue
		}
		v.cursor = row.Call.CommandSequence
		v.notice = ""
		v.notices = append(v.notices, commandConclusion(row.Call.Activity))
		if next := m.installBackgroundResult(row.Call); next != nil {
			read = next
		}
	}
	if v.cursor < v.update.Finished && len(reply.page.Notices) > 0 && len(v.notices) < protocol.RecentCommands {
		v.dirty = true
	}
	// 查询开始后执行刚好结束时，待新快照携带结算序号再换行，不能把选择移给邻项。
	if v.open && current && (reply.query.Active == "" || len(reply.page.Rows) != 0 && reply.page.Rows[0].Call.Activity.InvocationID == reply.query.Active) {
		prev := v.selection()
		v.rows = reply.page.Rows
		v.selected = 0
		found := false
		for i, row := range v.rows {
			if row.Call.Activity.InvocationID == prev.Call.Activity.InvocationID {
				v.selected, found = i, true
				if v.detail && prev.Call.CommandSequence == 0 && row.Call.CommandSequence != 0 {
					read = m.history.enterToolDetail(row.Call)
				}
				break
			}
		}
		if !found {
			m.leaveCommandDetail()
		}
	}
	// 结算不产生新的原生提交。已在途的主线页可能仍是回执，重新读取原范围。
	if main := &m.history.main; before != v.cursor && main.request != nil {
		main.retireRequest()
		main.generation++
		main.request = &operationHandle{}
		return tea.Batch(m.readDetail(read), m.queryMainTranscript(main.through == 0))
	}
	return m.readDetail(read)
}

// 迟到结论只替换原调用，不移动阅读位置或当前审阅回合。
func (m *Model) installBackgroundResult(call protocol.TranscriptListItem) *detailRead {
	h := &m.history
	id := call.Activity.InvocationID
	for _, rows := range [][]transcriptMessage{h.transcript, h.main.items} {
		for i := range rows {
			msg := &rows[i]
			if msg.activity != nil && msg.activity.InvocationID == id && msg.notes.ResultSequence() <= call.ResultSequence() {
				msg.activity = &call.Activity
				msg.preview, msg.previewMore, msg.notes = call.Preview, call.PreviewMore, call.TranscriptResultNotes
				msg.saving = savingNotice(call.Stdout, call.Stderr)
			}
		}
	}
	b := &h.browser
	item, selected := b.currentCall(id)
	cursor, confirmed := b.pruneCallLists(id, item, func(x protocol.TranscriptListItem) bool {
		if call.Agent != nil {
			return x.ResultSequence() >= call.ResultSequence()
		}
		return x.Activity == call.Activity && x.ResultSequence() == call.ResultSequence()
	})
	if item != nil && confirmed && call.Agent != nil {
		return nil
	}
	b.invalidateSource(id, protocol.TranscriptResult, false)
	if h.review.open {
		if h.review.turn == call.TurnID {
			h.review.dirty = true
		}
		return nil
	}
	if item != nil {
		*item = call
		if selected && b.detail && b.source == protocol.TranscriptResult {
			b.invalidate()
			if call.Agent == nil {
				b.offset, b.previous = 0, nil
			} else {
				b.resumeScroll = h.detailScroll
			}
			return h.loadTranscriptDetail()
		}
	}
	if m.commands.open {
		return nil
	}
	return h.refreshChangedList(cursor)
}
