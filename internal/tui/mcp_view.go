package tui

import (
	"fmt"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

func mcpLabel(a protocol.MCPAction) string {
	switch a {
	case protocol.MCPDownload:
		return "Download and prepare"
	case protocol.MCPUpdate:
		return "Update dependencies"
	case protocol.MCPCollect:
		return "Prepare snapshot"
	case protocol.MCPConnect:
		return "Connect"
	case protocol.MCPShare:
		return "Share tools"
	case protocol.MCPRefresh:
		return "Refresh tools"
	case protocol.MCPDisconnect, protocol.MCPDiscard:
		return "Release resources"
	case protocol.MCPRevoke:
		return "Unshare tools"
	default:
		return "Review local configuration"
	}
}

func mcpState(s protocol.MCPServer) string {
	switch {
	case s.Disconnected:
		return "Unavailable · disconnect and reconnect"
	case s.Stale:
		return "Expired · refresh or disconnect"
	case s.Connected:
		return fmt.Sprintf("Connected · %d tools · %d shared", len(s.Tools), s.Shared)
	case s.Problem != "":
		return s.Problem
	case s.Pending != "" && s.PreparedCopy.Invalid:
		return "Prepared copy missing or damaged"
	case s.Pending != "":
		return "Ready to connect · review required"
	case s.Selected != "" && s.CurrentCopy.Invalid:
		return "Current copy missing or damaged"
	case s.Selected != "":
		return "Available offline"
	case s.Package:
		return "Download required"
	default:
		return "Disconnected"
	}
}

func (m Model) mcpReviewHeight() int {
	if m.widthOrDefault() < 28 {
		return 0
	}
	return max(0, m.heightOrDefault()-5)
}

func (m Model) mcpReviewLines() ([]string, int) {
	v := m.mcp.view
	rows := []string{mcpLabel(v.Review.Action) + " · " + m.mcp.current().Name}
	if v.Review.Action == protocol.MCPShare {
		rows = append(rows, "Send the selected tool names, descriptions and schemas to "+v.Target+". Each call needs your approval.")
	}
	rows = append(rows, v.Review.Details...)
	return hookLines(rows, m.widthOrDefault()), m.mcpReviewHeight()
}

func (b mcpBrowser) details() ([]string, string) {
	s := b.current()
	lines := []string{s.Source + " · " + s.Name + " · " + mcpState(s), "Command " + s.Command}
	for i, arg := range s.Arguments {
		lines = append(lines, fmt.Sprintf("  [%d] %q", i, arg))
	}
	if s.ScriptRoot != "" {
		lines = append(lines, "Code "+s.ScriptRoot)
	}
	if s.ReadRoot != "" {
		lines = append(lines, "Read "+s.ReadRoot+" · Captured at connect. Reconnect to update.")
	}
	if s.ReadRoot == "" {
		lines = append(lines, "No workspace access")
	}
	if s.Disconnected {
		return append(lines, "Connection or source expired. Disconnect to remove the old snapshot."), "x disconnect"
	}
	if s.Connected {
		lines = append(lines, "Enter  Share tools · r  Refresh tools only", "u  Unshare · x  Disconnect and unmount", "Disconnect and reconnect to capture new files. Unsharing or disconnecting leaves past inputs and results in model history.")
		if len(s.Changes) > 0 {
			lines = append(lines, "Changes since last discovery")
			lines = append(lines, s.Changes...)
		}
		return lines, "Enter tools · r refresh · x disconnect"
	}
	if s.Problem != "" || len(s.Programs) == 0 {
		tip := "Check configuration, permissions and local runtime."
		switch s.Problem {
		case "unsupported_launch_form":
			tip = "Use a supported direct entry. Home scripts require user configuration."
		case "conflicting_mcp_declarations":
			tip = "Choose distinct names for user and project servers."
		case "invalid_package_cache":
			tip = "Check the private cache and verify local permissions before preparing again."
		}
		return append(lines, tip), "Esc back"
	}
	p := s.Programs[b.program]
	lines = append(lines, fmt.Sprintf("Runtime %d/%d · %s", b.program+1, len(s.Programs), p.Path))
	if len(s.Programs) > 1 {
		lines = append(lines, "Tab  Next installed runtime or installer")
	}
	pkg, enter, update := b.localActions(s)
	if s.Package {
		installer := "uv"
		if s.Command == "npx" {
			installer = "npm"
			lines = append(lines, "npm solves and installs offline via the host · direct Node.js entry")
		} else {
			lines = append(lines, "uv selects local wheels offline · direct Python entry")
		}
		if p.Installer != "" {
			lines = append(lines, "Installer "+p.Installer)
		} else {
			lines = append(lines, "Installer missing · To prepare packages, restart with "+installer+" on PATH.")
		}
		if s.Selected != "" || s.Pending != "" {
			if pkg.Invalid {
				lines = append(lines, "Copy missing or damaged")
			} else {
				lines = append(lines, "Offline reuse", fmt.Sprintf("Locked %s · Distributions %d", pkg.Release, pkg.Count), "Entry "+pkg.Entry)
			}
			if update {
				lines = append(lines, "u  Review dependency update")
			}
			if s.Selected != "" {
				lines = append(lines, "Current "+s.Selected)
			}
			if s.Pending != "" {
				lines = append(lines, "Prepared "+s.Pending)
			}
			if s.Pending != "" && s.Selected != "" {
				choice := "prepared"
				if b.previous {
					choice = "current"
				}
				lines = append(lines, "p  Switch copy · using "+choice)
			}
		}
	}
	switch enter {
	case "":
		return lines, "Esc back"
	case protocol.MCPReviewDownload:
		return lines, "Enter " + mcpLabel(protocol.MCPDownload)
	}
	lines = append(lines, "Collection reads local code and authorized files only. No service starts during collection.", "Read-only view · up to 4096 entries and 64 MiB per source · 2 GiB shared space. Released on disconnect.", "No network for service · all calls require approval.")
	return lines, "Enter " + mcpLabel(enter)
}

func (b mcpBrowser) usage() (count, messages, responses int) {
	messages, responses = b.view.MessagesBytes, b.view.ResponsesBytes
	s := b.current()
	for i, row := range s.Tools {
		delta := 0
		if b.checked[uint16(i)] {
			count++
			delta++
		}
		if row.Shared {
			delta--
		}
		messages += delta * row.MessagesBytes
		responses += delta * row.ResponsesBytes
	}
	switch {
	case b.view.Shared-s.Shared+count == 0:
		return 0, 0, 0
	case b.view.Shared == 0:
		messages += tool.MCPEnvelopeBytes
		responses += tool.MCPEnvelopeBytes
	}
	return
}

func (b mcpBrowser) detailLines(width int) ([]string, string) {
	if b.page == mcpDetails {
		lines, hint := b.details()
		return hookLines(lines, width), hint
	}
	visible := b.visible()
	if b.tool >= len(visible) {
		return nil, "PgUp/PgDn read"
	}
	row := b.current().Tools[visible[b.tool]]
	lines := []string{row.Name + " → " + row.ModelName, row.Description, row.Disabled, "Input", row.Input, "Output", row.Output}
	return hookLines(lines, width), "PgUp/PgDn read"
}

func (m Model) renderMCP() string {
	b := m.mcp
	w, h := m.widthOrDefault(), m.heightOrDefault()
	v, s := b.view, b.current()
	title := "MCP · Local servers"
	if m.workMode.mode == domain.WorkModePlan {
		title += " · Plan · view, unshare or disconnect"
	} else if m.commands.activeID() != "" {
		title += " · Busy · Read only until background command finishes · /ps"
	} else if v.Busy || m.hasActiveOperation() {
		title += " · Busy"
	}
	notice := b.notice
	var lines []string
	hint := "Enter details · r reload"
	scroll := b.scroll
	room := max(1, h-5)
	switch {
	case b.pending != nil:
		lines = []string{mcpLabel(b.action) + "…"}
		switch b.action {
		case protocol.MCPDownload, protocol.MCPUpdate:
			phase := "Checking local toolchain"
			switch b.progress.Phase {
			case protocol.MCPResolving:
				phase = "Resolving and downloading"
			case protocol.MCPInstalling:
				phase = "Installing offline"
			case protocol.MCPVerifying:
				phase = "Verifying installed files"
			}
			lines = append(lines, phase, fmt.Sprintf("%d requests · %d KiB received", b.progress.Requests, b.progress.Bytes>>10), "Only host can download · tools and service offline")
		case protocol.MCPConnect:
			lines = append(lines, "Starting isolated process and discovering tools")
		case protocol.MCPDisconnect, protocol.MCPDiscard:
			lines = append(lines, "Waiting for cleanup")
		}
		hint = "Esc cancel · waiting for cleanup"
	case !v.Supported:
		lines = []string{"Local MCP requires macOS. Saved tool results remain available in history."}
		hint = "Esc back"
	case b.page == mcpConfirm:
		lines, room = m.mcpReviewLines()
		if room == 0 {
			return truncateRunes("Resize to review · Esc back", w)
		}
		choice := "› Cancel    Allow"
		if b.yes {
			choice = "  Cancel  › Allow"
		}
		hint = choice + " · Tab choose · Enter"
		notice = fmt.Sprintf("%d–%d/%d · PgUp/PgDn", min(scroll+1, len(lines)), min(len(lines), scroll+room), len(lines)) + " " + notice
	case b.page == mcpDetails || b.page == mcpDefinition:
		lines, hint = b.detailLines(w)
	case b.page == mcpTools:
		visible := b.visible()
		count, a, r := b.usage()
		if notice == "" {
			notice = fmt.Sprintf("Messages %d/262144 B · Responses %d/262144 B", a, r)
		}
		title = fmt.Sprintf("MCP · %s · %d/%d selected · %d/64 total", s.Name, count, len(s.Tools), v.Shared-s.Shared+count)
		if b.filtering || b.filter != "" && b.notice == "" {
			notice = "Filter /" + b.filter + " · Enter finish"
		}
		for i, index := range visible {
			item := s.Tools[index]
			mark := "[ ]"
			if item.Disabled != "" {
				mark = "[-]"
			} else if b.checked[index] {
				mark = "[x]"
			}
			if i == b.tool {
				mark = "› " + mark
			} else {
				mark = "  " + mark
			}
			line := mark + " " + item.Name
			if item.Disabled != "" {
				line += " · " + item.Disabled
			} else if item.Narrowed {
				line += " · narrowed"
			}
			lines = append(lines, truncateRunes(line, w))
		}
		scroll = max(0, b.tool-room/2)
		hint = "Space toggle · d details · / filter · a all eligible · n none · s review"
		if len(lines) == 0 {
			lines = []string{"No matching tools"}
		}
	default:
		lines = append(lines, v.Problems...)
		for i, item := range v.Servers {
			prefix := "  "
			if i == b.server {
				prefix = "› "
			}
			lines = append(lines, truncateRunes(prefix+item.Name+" · "+item.Source+" · "+mcpState(item), w))
		}
		scroll = max(0, len(v.Problems)+b.server-room/2)
		if len(v.Servers) == 0 {
			lines = append(lines, hookLines([]string{"No local servers configured.", "User     ~/.config/easycode/mcp.json", "Project  .easycode/mcp.json"}, w)...)
		}
		if notice == "" {
			notice = fmt.Sprintf("%d/64 shared · Messages %d B · Responses %d B", v.Shared, v.MessagesBytes, v.ResponsesBytes)
		}
	}
	rows := []string{styled(m.history.markdown.color, "1;36", truncateRunes(title, w)), truncateRunes(safeComposerText(notice), w)}
	rows = append(rows, visibleLines(lines, scroll, max(1, room))...)
	rows = append(rows, truncateRunes(hint, w), truncateRunes("↑↓ move · PgUp/PgDn read · Esc back", w))
	return strings.Join(rows[:min(h, len(rows))], "\n")
}

func (m *Model) applyMCPProgress(event protocol.Event) {
	p, err := protocol.DecodeMCPCallProgress(event)
	h := &m.history
	i, ok := h.toolItems[p.InvocationID]
	if err != nil || event.TurnID != m.activeTurnID || !ok || i >= len(h.transcript) || h.toolClosed[p.InvocationID] {
		return
	}
	a := h.transcript[i].activity
	if a == nil || a.Tool != protocol.ToolMCP || a.Status != "running" {
		return
	}
	updated := *a
	updated.Summary = fmt.Sprintf("%s · %g", a.Target, p.Value)
	if p.Total > 0 {
		updated.Summary += fmt.Sprintf("/%g", p.Total)
	}
	h.transcript[i].activity = &updated
	h.reading.activityChanged = true
}
