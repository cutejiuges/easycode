package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

// toolActivityState 只保留活动工具的瞬态状态；终态后删除，由宿主历史查询提供冻结结果。
type toolActivityState struct {
	agentSeq uint64
	agent    *agentControl
	activity protocol.ToolActivityPayload
}

// toolGroup 只合并相邻且没有额外状态的成功读取，异常或检查形成独立块。
func toolGroup(a transcriptMessage) bool {
	return a.activity != nil && a.saving == "" && a.notes == (protocol.TranscriptResultNotes{}) && !a.activity.Truncated && a.hook == nil && a.activity.Status == "success" && (a.activity.Tool == protocol.ToolRead || a.activity.Tool == protocol.ToolGlob || a.activity.Tool == protocol.ToolGrep)
}

func toolColor(a protocol.ToolActivityPayload) string {
	switch a.Status {
	case "success":
		if a.ExitKnown && a.ExitCode != 0 {
			return "1;31"
		}
		return "32"
	case "waiting", "running", "backgrounded":
		return "2"
	case "cancelled", "denied":
		return "1;33"
	default:
		if a.Code == "timed_out" {
			return "1;33"
		}
		return "1;31"
	}
}

func readCount(group []transcriptMessage) string {
	files := make(map[string]struct{})
	searches := 0
	for _, m := range group {
		if m.activity.Tool == protocol.ToolRead {
			files[m.activity.Target] = struct{}{}
		} else {
			searches++
		}
	}
	var parts []string
	if n := len(files); n == 1 {
		parts = append(parts, "Read 1 file")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("Read %d files", n))
	}
	if searches == 1 {
		if len(parts) == 0 {
			return "Searched once"
		}
		parts = append(parts, "1 search")
	} else if searches > 1 {
		parts = append(parts, fmt.Sprintf("%d searches", searches))
	}
	return strings.Join(parts, " · ")
}

func toolStatus(m transcriptMessage) string {
	a := m.activity
	if a.Tool == protocol.ToolMCP {
		switch a.Code {
		case "mcp_definition_changed":
			return "Selection expired · Not sent"
		case "mcp_unavailable":
			return "Offline · Not sent"
		case "approval_denied":
			return "Declined"
		case "mcp_content_unsupported", "mcp_result_withheld":
			return "Responded · Result withheld"
		case "outcome_uncertain":
			return "Outcome uncertain · Check service"
		case "mcp_tool_error", "mcp_rpc_error":
			return "Service error"
		}
	}
	var labels []string
	if m.approval == protocol.ApprovalAllowOnce {
		labels = append(labels, "Allowed once")
	}
	if a.Status != "success" || a.Tool == protocol.ToolShell {
		labels = append(labels, activityOutcome(*a))
	}
	switch a.Code {
	case "", "ok", "user_backgrounded", "background_interrupted", "approval_denied", "user_aborted", "timed_out", "cancelled":
	default:
		labels = append(labels, a.Code)
	}
	title := strings.Join(labels, " · ")
	if h := m.hook; h != nil && h.State != "continue" {
		label := string(h.State)
		if h.Reference.Event.Post() {
			switch h.State {
			case protocol.HookActivityCompleted:
				label = "checks passed"
				if h.Code != domain.HookOK {
					label = "checks failed"
				}
			case protocol.HookActivitySkipped:
				label = "checks skipped"
			case protocol.HookActivityChecking:
				label = "checking"
			default:
				label = "checks " + label
			}
		} else {
			label = "check " + label
		}
		if title != "" {
			title += " · "
		}
		title += label
	}

	return title
}

// 先按宽度安排状态和目标，再给每一行独立着色。避免长命令把拒绝和非零退出推到屏外。
func toolHeader(group []transcriptMessage, width int, color, expanded bool) []string {
	m := group[0]
	a := *m.activity
	marker := roleMarker(color, "+", "◆")
	failure := a.Status == "success" && a.ExitKnown && a.ExitCode != 0 || a.Status != "success" && a.Status != "backgrounded" && hasToolResult(a)
	if failure {
		marker = "! "
	}
	if width < 3 {
		marker = ""
	}
	indent := strings.Repeat(" ", ansi.StringWidth(marker))
	space := max(1, width-len(indent))
	tone := toolColor(a)
	marker = styled(color, tone, marker)
	summary := strings.NewReplacer("\t", "\\t", "\n", " ↵ ").Replace(commandDisplayText(a.Summary))
	if a.Tool == protocol.ToolAgent {
		label := agentLabel(a.Target, m.agentNumber)
		title := styled(color, "1", label) + "(" + truncateRunes(summary, max(1, space-len(label)-2)) + ")"
		details := append([]string{m.agentOutcome(a)}, agentDetails(a)...)
		if hasToolResult(a) {
			details = append(details, "Ctrl+O")
		}
		rows := []string{truncateRunes(marker+title, width)}
		for _, row := range agentRows(details, space) {
			rows = append(rows, truncateRunes(indent+styled(color, tone, row), width))
		}
		return rows
	}
	if toolGroup(m) {
		label := readCount(group)
		if !expanded && len(group) == 1 && ansi.StringWidth(label+"  "+summary) <= space {
			label = styled(color, "1", label) + "  " + summary
		} else {
			label = styled(color, "1", label)
		}
		return []string{truncateRunes(marker+label, width)}
	}
	name := string(a.Tool)
	status := toolStatus(m)
	suffix := ""
	if status != "" {
		suffix = " · " + styled(color, tone, status)
	}
	action := styled(color, "1", name)
	// 展开时完整命令或文件目标已独占正文，标题只保留动作与结果。
	bodyShowsInput := expanded && (a.Tool == protocol.ToolShell && m.command != "" || (a.Tool == protocol.ToolWrite || a.Tool == protocol.ToolPatch || a.Tool == protocol.ToolRead) && a.Target != "")
	label := action
	if !bodyShowsInput {
		label += "(" + summary + ")"
	}
	if ansi.StringWidth(label+suffix) <= space {
		return []string{marker + label + suffix}
	}
	// 正常命令仍保留 Shell(命令) 的入口。异常优先保留状态。
	var lines []string
	if !bodyShowsInput && status != "" && (!failure && a.Status == "success" && space >= ansi.StringWidth(name+"(…)") && ansi.StringWidth(status) <= space) {
		lines = []string{marker + action + "(" + truncateRunes(summary, space-ansi.StringWidth(name)-2) + ")", indent + styled(color, tone, status)}
	} else {
		title := name
		if status != "" {
			title += " · " + status
		}
		for i, row := range wrapApprovalDiff(title, space) {
			prefix := indent
			if i == 0 {
				prefix = marker
			}
			if strings.HasPrefix(row, name) {
				row = action + styled(color, tone, row[len(name):])
			} else {
				row = styled(color, tone, row)
			}
			lines = append(lines, prefix+row)
		}
		if bodyShowsInput {
			return lines
		}
		rows := wrapApprovalDiff(summary, space)
		if a.Tool == protocol.ToolShell && len(rows) > 1 {
			rows = []string{truncateRunes(summary, space)}
		}
		for _, row := range rows {
			lines = append(lines, indent+row)
		}
	}
	return lines
}

func renderTools(group []transcriptMessage, width int, color bool) []string {
	return presentToolGroup(group, width, color, false)
}

func presentToolGroup(group []transcriptMessage, width int, color, expanded bool) []string {
	lines := toolHeader(group, width, color, expanded)
	message := group[0]
	if toolGroup(message) {
		if expanded {
			for _, item := range group {
				lines = append(lines, inlineText(string(item.activity.Tool)+"  "+item.activity.Summary, width, color, "1")...)
				lines = append(lines, previewLines(item, width, color, true)...)
				if item.previewMore {
					lines = append(lines, foldMore(width, color))
				}
				if len(lines) > maxFoldRows {
					break
				}
			}
		}
		return lines
	}
	if expanded {
		a := message.activity
		if a.Tool == protocol.ToolShell {
			dir := a.Workdir
			if dir == "" {
				dir = "."
			}
			scope := "In " + dir
			if a.ElapsedMillis > 0 {
				scope += fmt.Sprintf(" · %d ms", a.ElapsedMillis)
			}
			lines = append(lines, inlineText(scope, width, color, "2")...)
			if message.command != "" {
				lines = append(lines, inlineText("$ "+message.command, width, color, "36")...)
				if message.commandMore {
					lines = append(lines, foldMore(width, color))
				}
			}
		} else if a.Target != "" && a.Tool != protocol.ToolReadArtifact && a.Tool != protocol.ToolAgent {
			lines = append(lines, inlineText("Target  "+a.Target, width, color, "2")...)
		}
	}
	if h := message.hook; h != nil {
		if h.Reference.Event == domain.HookPreToolUse && h.PreInput.Kind() != protocol.PreInputNone {
			label := "Saved candidate · not selected · tool not admitted"
			if h.PreInput.Kind() == protocol.PreInputSelected {
				label = "Effective input selected · ordinary permission applies"
				if message.admitted {
					label = "Effective input selected · execution attempt admitted"
				}
			}
			if h.PreInput.Kind() == protocol.PreInputRejected {
				label = "Candidate rejected · tool not executed"
			}
			lines = append(lines, wrapApprovalDiff("  "+label+" · Ctrl+O: original and candidates", width)...)
		}
		if h.Reference.Event.Post() && (h.State == protocol.HookActivityCompleted || h.State == protocol.HookActivitySkipped) {
			lines = append(lines, wrapApprovalDiff("  "+string(h.Reference.Event)+" checks: "+string(h.Code)+" · Ctrl+O: details", width)...)
		} else {
			lines = append(lines, wrapApprovalDiff(fmt.Sprintf("  %s check %s:%s · %s · timeout %ds · stdout %d bytes · stderr %d bytes", h.Reference.Event, h.Reference.Source, h.Reference.ID, h.State, h.Reference.TimeoutSeconds, h.StdoutBytes, h.StderrBytes), width)...)
			if h.State != "checking" {
				lines = append(lines, wrapApprovalDiff("  Raw hook output was not recorded.", width)...)
			}
		}
	}

	a := message.activity
	if expanded || message.hook != nil || a.Status != "success" || a.ExitKnown && a.ExitCode != 0 || a.StderrBytes > 0 || a.Truncated || message.saving != "" {
		lines = append(lines, previewLines(message, width, color, expanded)...)
	}
	if message.previewMore && message.activity.Status != "denied" && message.activity.Code != "user_aborted" {
		lines = append(lines, foldMore(width, color))
	}
	var notices []string
	if message.saving != "" {
		notices = append(notices, message.saving)
	}
	if note := resultVisibility(message.notes, message.activity.Truncated); note != "" {
		notices = append(notices, note)
	}
	if message.notes.CoverageIncomplete {
		notices = append(notices, "Search range was limited")
	}
	if message.notes.SummaryOnly {
		notices = append(notices, "Summary only · no saved diff")
	}
	for _, notice := range notices {
		for _, row := range wrapApprovalDiff("  "+notice, width) {
			lines = append(lines, styled(color, "33", row))
		}
	}
	return lines
}

func savingNotice(outputs ...protocol.ToolOutputSummary) string {
	partial, unavailable := false, false
	for _, output := range outputs {
		partial = partial || output.Status == "partial"
		unavailable = unavailable || output.Status == "unavailable"
	}
	if partial && unavailable {
		return "Saved output: partial prefix; some output unavailable"
	}
	if partial {
		return "Saved output: partial prefix"
	}
	if unavailable {
		return "Saved output unavailable"
	}
	return ""
}

func resultVisibility(notes protocol.TranscriptResultNotes, truncated bool) string {
	if notes.CommandSequence != 0 {
		if truncated {
			return "Local result only · Preview shortened"
		}
		return "Local result only"
	}
	if truncated || notes.ModelShortened {
		return "Model saw a shortened result"
	}
	return ""
}
