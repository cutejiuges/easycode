package tui

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

type agentQueries interface {
	NextAgentResult(context.Context, domain.ThreadID, uint64, uint64) (protocol.TranscriptListItem, error)
}

// backgroundPanel 将交接、结算查询和已显示游标分开。控制资格只来自有序观察。
type backgroundPanel struct {
	queries                           agentQueries
	watch, pending                    protocol.RequestID
	accepted, tmux, failed, uncertain bool
	sequence, cursor, refresh         uint64
	shown                             protocol.BackgroundTarget
	update                            protocol.BackgroundAgentUpdatePayload
	request                           *operationHandle
	notice                            *agentNotice
	timing                            bool
	feedback                          string
}

// agentNotice 每次展示独立持有写完凭据。撤销快捷键或覆盖下一帧不能撤销已显示的通知。
type agentNotice struct {
	sequence uint64
	line     string
	painted  atomic.Bool
}

type agentResultReply struct {
	handle  *operationHandle
	refresh uint64
	item    protocol.TranscriptListItem
	err     error
}

type backgroundFailure struct {
	id      protocol.RequestID
	unknown bool
}

func (v *backgroundPanel) reset() {
	if v.request != nil {
		v.request.revoke()
	}
	*v = backgroundPanel{sequence: v.sequence + 1}
}

func (m Model) watchAgents() tea.Cmd {
	if m.background.watch == "" {
		return nil
	}
	c, err := protocol.NewWatchBackgroundAgentCommand(m.background.watch)
	if err != nil {
		return nil
	}
	return m.deliverCommand(c)
}

func (m *Model) sendAgentControl(t protocol.BackgroundTarget, stop bool) tea.Cmd {
	v := &m.background
	a := v.update.Current
	if !v.accepted || a == nil || a.Target != t || v.pending != "" || m.commands.blurred {
		return nil
	}
	build := protocol.NewBackgroundAgentCommand
	if stop {
		if a.Phase != protocol.BackgroundAgentRunning {
			return nil
		}
		build = protocol.NewStopBackgroundAgentCommand
	} else if a.Phase != protocol.BackgroundAgentOffered || v.shown != t {
		return nil
	}
	v.sequence++
	id := protocol.RequestID(fmt.Sprintf("tui-agent-control-%d", v.sequence))
	c, err := build(id, t)
	if err != nil {
		return nil
	}
	m.agents.dismiss()
	v.pending, v.feedback = id, ""
	host := m.session.(interactiveControls)
	return m.operation(nil, func(ctx context.Context) tea.Msg {
		_, err := host.ControlCommand(ctx, c)
		if err != nil {
			return backgroundFailure{id, fault.Project(err).Code != fault.CodeUserCancelled}
		}
		return nil
	}, backgroundFailure{id: id})
}

func (v *backgroundPanel) failure(f backgroundFailure) {
	if f.id != v.pending {
		return
	}
	if f.unknown {
		v.uncertain, v.feedback = true, "Agent request unconfirmed · Ctrl+O"
	} else {
		v.pending, v.feedback = "", "Agent request not sent"
	}
}

func (v *backgroundPanel) resolve(result protocol.CommandResult) {
	accepted := result.Status() == protocol.CommandStatusAccepted
	switch result.RequestID() {
	case v.watch:
		v.accepted = accepted
	case v.pending:
		if !accepted {
			v.pending, v.feedback = "", "Agent changed · Ctrl+O"
			v.update.Current = nil
		}
	}
}

func (v *backgroundPanel) project(id protocol.RequestID, e protocol.Event) bool {
	if id != v.watch || !v.accepted {
		return false
	}
	p, err := protocol.DecodeBackgroundAgentUpdate(e)
	prev := v.update
	if err != nil || p.Revision <= prev.Revision || p.Finished < prev.Finished || prev.Revision != 0 && p.Activation != prev.Activation {
		return false
	}
	if prev.Revision == 0 {
		v.cursor = p.Finished
	}
	old, a := prev.Current, p.Current
	if old == nil || a == nil || a.Target != old.Target || a.Phase != old.Phase {
		v.pending, v.feedback, v.uncertain = "", "", false
		if old != nil && old.Phase == protocol.BackgroundAgentPending {
			// 已发布的结算仍可能在等通知。重新读取时不能推进已显示位置。
			v.refresh = prev.Finished
		}
	}
	v.update = p
	v.failed = false
	return true
}

func (v *backgroundPanel) activeID() string {
	if a := v.update.Current; a != nil && a.Phase != protocol.BackgroundAgentOffered && a.Phase != protocol.BackgroundAgentTransferring {
		return a.Target.Invocation
	}
	return ""
}

// 只有终端完整写出过的通知才能在被遮挡或到期时消费。未写出的提示仍等下一次展示。
func (v *backgroundPanel) finishNotice() bool {
	if v.notice == nil || !v.notice.painted.Load() {
		return false
	}
	v.cursor, v.notice, v.timing = v.notice.sequence, nil, false
	return true
}

// 同时只保留一项通知，画面有足够空间时才启动计时。
func (m *Model) scheduleAgents() tea.Cmd {
	v := &m.background
	if !v.accepted {
		return nil
	}
	var timer tea.Cmd
	if v.notice != nil && !v.timing && m.focus() == focusComposer && m.auxiliaryLayout(m.editor.candidateRows()).agentNotice != nil {
		tick := v.notice
		v.timing = true
		timer = tea.Tick(4*time.Second, func(time.Time) tea.Msg { return tick })
	}
	if v.request != nil || v.failed || v.refresh == 0 && (v.notice != nil || v.cursor >= v.update.Finished) {
		return timer
	}
	after, through := v.cursor, v.update.Finished
	refresh := v.refresh
	if refresh != 0 {
		after, through = refresh-1, refresh
	}
	h, q, thread := &operationHandle{}, v.queries, m.scope.threadID
	v.request = h
	read := m.operation(h, func(ctx context.Context) tea.Msg {
		item, err := q.NextAgentResult(ctx, thread, after, through)
		return agentResultReply{h, refresh, item, err}
	}, agentResultReply{handle: h, err: context.Canceled})
	return tea.Batch(timer, read)
}

func (m *Model) receiveAgentResult(r agentResultReply) tea.Cmd {
	v := &m.background
	if v.request != r.handle {
		return nil
	}
	v.request = nil
	item := r.item
	a := item.Agent
	if r.err != nil || a == nil || item.Validate() != nil || a.Finished == 0 || a.Finished > v.update.Finished || a.HistoryOnly {
		v.failed = true
		return nil
	}
	if r.refresh == 0 {
		if a.Finished <= v.cursor {
			return nil
		}
		v.notice = &agentNotice{
			sequence: a.Finished,
			line:     domain.AgentReference(a.Started) + " " + item.Activity.Target + " · " + agentConclusion(a) + " · Ctrl+O",
		}
	} else if v.refresh == r.refresh {
		v.refresh = 0
	}
	read := m.installBackgroundResult(item)
	if main := &m.history.main; main.request != nil {
		main.retireRequest()
		main.generation++
		main.request = &operationHandle{}
		return tea.Batch(m.readDetail(read), m.queryMainTranscript(main.through == 0))
	}
	return m.readDetail(read)
}
