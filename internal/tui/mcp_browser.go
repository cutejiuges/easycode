package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"

	tea "github.com/charmbracelet/bubbletea"
)

type mcpHost interface {
	LoadMCPView(context.Context) (protocol.MCPView, error)
	ManageMCP(context.Context, protocol.Command) (protocol.MCPReceipt, error)
}

type mcpPage uint8

const (
	mcpServers mcpPage = iota
	mcpDetails
	mcpTools
	mcpDefinition
	mcpConfirm
)

type mcpBrowser struct {
	progress                            protocol.MCPPreparation
	open, filtering, yes, previous      bool
	page                                mcpPage
	view                                protocol.MCPView
	server, program, tool, scroll, seen int
	filter, notice                      string
	checked                             map[uint16]bool
	serial                              uint64
	pending                             *operationHandle
	cancelling                          bool
	action                              protocol.MCPAction
}

type mcpReply struct {
	handle  *operationHandle
	receipt protocol.MCPReceipt
	view    protocol.MCPView
	err     error
}

type mcpTick uint64

func (b *mcpBrowser) retire() {
	if b.pending != nil {
		b.pending.revoke()
	}
	*b = mcpBrowser{serial: b.serial + 1}
}
func (m Model) openMCP() (tea.Model, tea.Cmd) {
	m.mcp.open = true
	return m.mcpRequest("")
}
func (b *mcpBrowser) current() protocol.MCPServer {
	if b.server >= 0 && b.server < len(b.view.Servers) {
		return b.view.Servers[b.server]
	}
	return protocol.MCPServer{}
}

// 复用只需要运行时。详情和按键按同一份副本状态决定是否允许下载、更新或采集。
func (b mcpBrowser) localActions(s protocol.MCPServer) (pkg protocol.MCPPackage, enter protocol.MCPAction, update bool) {
	if !s.Package {
		return pkg, protocol.MCPCollect, false
	}
	installer := s.Programs[b.program].Installer != ""
	if s.Selected == "" && s.Pending == "" {
		if installer {
			enter = protocol.MCPReviewDownload
		}
		return pkg, enter, false
	}
	pkg = s.PreparedCopy
	if s.Pending == "" || b.previous {
		pkg = s.CurrentCopy
	}
	if !pkg.Invalid {
		enter = protocol.MCPCollect
	}
	return pkg, enter, installer
}

func (m Model) mcpRequest(action protocol.MCPAction) (tea.Model, tea.Cmd) {
	b := &m.mcp
	host, ok := m.session.(mcpHost)
	if !ok || b.pending != nil {
		return m, nil
	}
	var cmd protocol.Command
	b.notice = ""
	id := protocol.RequestID(fmt.Sprintf("mcp-%d", b.serial+1))
	if action != "" {
		if b.view.Busy || m.controlBusy() || m.queue.blocksHookManagement() || m.workMode.mode == domain.WorkModePlan && !(protocol.MCPControl{Action: action}).ReadOnlyPlanAction() {
			b.notice = "Read only · wait for idle chat in normal mode"
			return m, nil
		}
		s := b.current()
		c := protocol.MCPControl{Activation: b.view.Activation, Expected: b.view.Generation, Server: s.Ref, Action: action}
		switch action {
		case protocol.MCPReviewDownload, protocol.MCPReviewUpdate, protocol.MCPCollect:
			if b.program >= len(s.Programs) {
				b.notice = "No eligible local runtime"
				return m, nil
			}
			c.Program = s.Programs[b.program].Ref
			c.Previous = b.previous && action == protocol.MCPCollect
		case protocol.MCPReviewShare:
			for i := range s.Tools {
				if b.checked[uint16(i)] {
					c.Items = append(c.Items, uint16(i))
				}
			}
			if _, a, r := b.usage(); a > 256<<10 || r > 256<<10 {
				b.notice = "Selection exceeds 256 KiB · reduce tools"
				return m, nil
			}
			if total := b.view.Shared - s.Shared + len(c.Items); len(c.Items) == 0 || total > 64 {
				b.notice = "Select at least one tool · global limit 64"
				return m, nil
			}
		case protocol.MCPShare, protocol.MCPDownload, protocol.MCPUpdate, protocol.MCPConnect, protocol.MCPDiscard:
			c.Confirmation = b.view.Review.Ref
			c.Server = b.view.Review.Server
		}
		var err error
		cmd, err = protocol.NewManageMCPCommand(id, c)
		if err != nil {
			b.notice = "Selection expired · reload"
			return m, nil
		}
	}
	// 只有实际发起新请求才替换轮询代次。本地拒绝仍需等待后台命令结算或清单失效。
	b.serial++
	h := &operationHandle{}
	b.pending, b.action = h, action
	b.progress = protocol.MCPPreparation{}
	run := m.operation(h, func(ctx context.Context) tea.Msg {
		reply := mcpReply{handle: h}
		if action != "" {
			reply.receipt, reply.err = host.ManageMCP(ctx, cmd)
			if reply.err == nil && (reply.receipt.RequestID != id || reply.receipt.Action != action || reply.receipt.Generation != cmd.MCPControl().Expected+1) {
				reply.err = context.Canceled
			}
		}
		view, err := host.LoadMCPView(ctx)
		reply.view = view
		if reply.err == nil {
			reply.err = err
		}
		return reply
	}, mcpReply{handle: h, err: context.Canceled})
	if action == protocol.MCPDownload || action == protocol.MCPUpdate {
		return m, tea.Batch(run, m.mcpNextTick())
	}
	return m, run
}

func (m Model) receiveMCP(reply mcpReply) (tea.Model, tea.Cmd) {
	b := &m.mcp
	if !b.open || b.pending != reply.handle {
		return m, nil
	}
	prev := b.current()
	action, cancelled := b.action, b.cancelling
	b.pending, b.action, b.cancelling = nil, "", false
	if reply.view.Activation != "" {
		b.view = reply.view
		b.server = max(0, slices.IndexFunc(b.view.Servers, func(s protocol.MCPServer) bool { return s.Ref == prev.Ref }))
	}
	s := b.current()
	if prev.Ref != "" && s.Ref != prev.Ref {
		b.page = mcpServers
		b.checked = nil
		b.program = 0
	}
	if b.program >= len(s.Programs) {
		b.program = 0
	}
	if s.Selected == "" || s.Pending == "" {
		b.previous = false
	}
	if s.Stale || action != "" {
		b.checked = nil
		b.filter = ""
		b.filtering = false
		if b.page != mcpServers {
			b.page = mcpDetails
		}
	}
	b.yes, b.scroll, b.seen = false, 0, 0
	if reply.err != nil {
		b.notice = "MCP · " + safeComposerText(reply.err.Error())
		if reply.view.Activation == "" && action != "" {
			return m.mcpRequest("")
		}
	} else if b.view.Review.Ref != "" {
		b.server = slices.IndexFunc(b.view.Servers, func(s protocol.MCPServer) bool { return s.Ref == b.view.Review.Server })
		if b.server < 0 || b.current().Stale || action == "" || cancelled {
			b.server = max(0, b.server)
			b.page = mcpServers
			if !b.view.Busy && !m.controlBusy() && !m.queue.blocksHookManagement() {
				return m.mcpRequest(protocol.MCPDiscard)
			}
		} else {
			b.page = mcpConfirm
		}
	} else if action == protocol.MCPRefresh || action == protocol.MCPConnect {
		b.page = mcpDetails
	} else if action == protocol.MCPDownload || action == protocol.MCPUpdate {
		b.previous = false
		b.notice = "Prepared · review local snapshot to connect"
	}
	return m, m.mcpNextTick()
}

func (m Model) mcpNextTick() tea.Cmd {
	serial := m.mcp.serial
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return mcpTick(serial) })
}

func (m Model) pollMCP(t mcpTick) (tea.Model, tea.Cmd) {
	b := &m.mcp
	if !b.open || uint64(t) != b.serial {
		return m, nil
	}
	if b.pending != nil {
		select {
		case report, ok := <-b.view.Review.Progress:
			if !ok {
				return m, nil
			}
			b.progress = report
		default:
		}
		return m, m.mcpNextTick()
	}
	if m.focus() != focusMCP {
		b.page = mcpServers
		b.checked = nil
		b.yes = false
		b.filtering = false
	}
	if !m.controlBusy() && m.focus() == focusMCP {
		// 后台命令有独立的状态订阅。结算前只保留草稿，不反复加载服务与工具链。
		if b.view.Busy && m.commands.activeID() != "" {
			return m, m.mcpNextTick()
		}
		if b.view.Busy {
			return m.mcpRequest("")
		}
		if b.view.Review.Ref != "" && b.page != mcpConfirm && !m.queue.blocksHookManagement() {
			return m.mcpRequest(protocol.MCPDiscard)
		}
		for _, s := range b.view.Servers {
			if s.Stale || s.Changed == nil {
				continue
			}
			select {
			case <-s.Changed:
				return m.mcpRequest("")
			default:
			}
		}
	}
	return m, m.mcpNextTick()
}

func (b mcpBrowser) visible() []uint16 {
	var result []uint16
	for index, row := range b.current().Tools {
		if strings.Contains(strings.ToLower(row.Name), strings.ToLower(b.filter)) {
			result = append(result, uint16(index))
		}
	}
	return result
}

func (b *mcpBrowser) startSelection() {
	b.checked = make(map[uint16]bool)
	for i, row := range b.current().Tools {
		if row.Shared {
			b.checked[uint16(i)] = true
		}
	}
	b.page, b.tool, b.filter = mcpTools, 0, ""
}

func (m Model) handleMCPKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	b := &m.mcp
	if key.Paste || key.Alt {
		b.yes = false
		return m, nil
	}
	esc := key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC
	if b.pending != nil {
		if esc {
			b.cancelling = true
			b.pending.revoke()
			b.notice = "Cancelling · waiting for cleanup"
		}
		return m, nil
	}
	s := b.current()
	b.notice = ""
	if s.Changed != nil && !s.Stale && !esc {
		select {
		case <-s.Changed:
			return m.mcpRequest("")
		default:
		}
	}
	if b.filtering {
		switch key.Type {
		case tea.KeyEnter:
			b.filtering = false
		case tea.KeyEsc, tea.KeyCtrlC:
			b.filtering = false
			b.filter = ""
		case tea.KeyBackspace:
			if b.filter != "" {
				runes := []rune(b.filter)
				b.filter = string(runes[:len(runes)-1])
			}
		case tea.KeyRunes:
			if len(b.filter) < 128 {
				b.filter += string(key.Runes)
			}
		}
		b.tool = 0
		return m, nil
	}
	if esc {
		b.scroll = 0
		switch b.page {
		case mcpConfirm:
			return m.mcpRequest(protocol.MCPDiscard)
		case mcpDefinition:
			b.page = mcpTools
		case mcpTools:
			b.checked = nil
			b.page = mcpDetails
		case mcpDetails:
			b.page = mcpServers
		default:
			b.retire()
		}
		return m, nil
	}
	step := max(1, m.heightOrDefault()-7)
	dir := 0
	switch key.Type {
	case tea.KeyUp:
		dir = -1
	case tea.KeyDown:
		dir = 1
	case tea.KeyPgUp:
		dir = -step
	case tea.KeyPgDown:
		dir = step
	}
	if key.Type == tea.KeyHome {
		b.scroll = 0
	}
	if dir != 0 && (b.page == mcpDetails || b.page == mcpDefinition) {
		lines, _ := b.detailLines(m.widthOrDefault())
		b.scroll = scrollLines(key.Type, b.scroll, len(lines), m.heightOrDefault()-5)
		return m, nil
	}
	switch b.page {
	case mcpServers:
		if key.String() == "r" {
			return m.mcpRequest("")
		}
		if len(b.view.Servers) > 0 {
			b.server = max(0, min(len(b.view.Servers)-1, b.server+dir))
			if key.Type == tea.KeyEnter {
				b.page, b.scroll, b.program, b.previous = mcpDetails, 0, 0, false
			}
		}
	case mcpDetails:
		if s.Connected {
			if s.Disconnected && key.String() != "x" {
				b.notice = "Disconnect before reconnecting"
				return m, nil
			}
			switch key.String() {
			case "r":
				return m.mcpRequest(protocol.MCPRefresh)
			case "x":
				return m.mcpRequest(protocol.MCPDisconnect)
			case "u":
				return m.mcpRequest(protocol.MCPRevoke)
			case "s", "enter":
				if !s.Stale {
					b.startSelection()
				}
			}
		} else if s.Problem == "" && len(s.Programs) > 0 {
			_, enter, update := b.localActions(s)
			switch key.String() {
			case "tab":
				b.program = (b.program + 1) % len(s.Programs)
			case "p":
				if s.Selected != "" && s.Pending != "" {
					b.previous = !b.previous
				}
			case "u":
				if update {
					return m.mcpRequest(protocol.MCPReviewUpdate)
				}
			case "enter":
				if enter != "" {
					return m.mcpRequest(enter)
				}
			}
		}
	case mcpTools:
		visible := b.visible()
		b.tool = max(0, min(len(visible)-1, b.tool+dir))
		switch key.String() {
		case "/":
			b.filtering = true
		case "a":
			for i, row := range s.Tools {
				if row.Disabled == "" {
					b.checked[uint16(i)] = true
				}
			}
		case "n":
			clear(b.checked)
		case "s":
			return m.mcpRequest(protocol.MCPReviewShare)
		case "d":
			if len(visible) > 0 {
				b.page, b.scroll = mcpDefinition, 0
			}
		case " ", "enter":
			if len(visible) > 0 {
				i := visible[b.tool]
				if key.Type == tea.KeyEnter {
					if b.checked[i] {
						return m.mcpRequest(protocol.MCPReviewShare)
					}
					b.page, b.scroll = mcpDefinition, 0
				} else if s.Tools[i].Disabled == "" {
					b.checked[i] = !b.checked[i]
				}
			}
		}
	case mcpConfirm:
		lines, h := m.mcpReviewLines()
		if h == 0 {
			return m, nil
		}
		b.scroll = scrollLines(key.Type, b.scroll, len(lines), h)

		if key.Type == tea.KeyLeft || key.Type == tea.KeyRight || key.Type == tea.KeyTab {
			b.yes = !b.yes
		}
		if key.Type == tea.KeyEnter {
			if !b.yes {
				return m.mcpRequest(protocol.MCPDiscard)
			}
			if b.seen < len(lines) {
				b.scroll = min(b.seen, max(0, len(lines)-h))
				b.notice = "Read all details before confirming"
				return m, nil
			}
			return m.mcpRequest(b.view.Review.Action)
		}
	}
	return m, nil
}
