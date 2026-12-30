package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"easycode/internal/protocol"
)

// 只在字节数和整个固定外框都吻合时省略重复页眉。分隔词可能出现在任意输出内部。
// 不从正文推断退出码、成功状态或授权结果。
func shortExecOutput(a protocol.ToolActivityPayload, preview string) (string, string, bool) {
	const header = "Exec outcome: success (ok)\nstdout:\n"
	const divider = "\nstderr:\n"
	if a.Status != "success" || a.Code != "ok" || !a.ExitKnown || a.Truncated || !strings.HasPrefix(preview, header) || a.StdoutBytes > int64(len(preview)) || a.StderrBytes > int64(len(preview)) {
		return "", "", false
	}
	end := len(header) + int(a.StdoutBytes)
	start := end + len(divider)
	tail := start + int(a.StderrBytes)
	if tail > len(preview) || preview[end:start] != divider || preview[tail:] != fmt.Sprintf("\nexit_code: %d; timed_out: false; cancelled: false\n", a.ExitCode) {
		return "", "", false
	}
	out, diag := preview[len(header):end], preview[start:tail]
	return out, diag, utf8.ValidString(out) && utf8.ValidString(diag)
}

func previewLines(m transcriptMessage, width int, color, expanded bool) []string {
	a := *m.activity
	body, diagnostic := m.preview, ""
	// 模型交接回执可在详情核对，主线只展示短状态与独立结论。
	if a.Tool == protocol.ToolAgent && a.Status == "backgrounded" && !expanded {
		return nil
	}
	// 拒绝的反馈只在授权的详情入口读取。
	if a.Status == "denied" || a.Code == "user_aborted" {
		return nil
	}
	if body == "" {
		body = a.Recent
	}
	if a.Tool == protocol.ToolShell && m.saving == "" && !m.notes.ModelShortened {
		if out, errout, ok := shortExecOutput(a, body); ok {
			body, diagnostic = out, errout
		}
	}
	prefix, indent := "", ""
	if width >= 5 {
		prefix = "  " + roleMarker(color, "-", "└")
		indent = "    "
	}
	rows := func(text string) []string {
		if text == "" {
			return nil
		}
		safe := strings.ReplaceAll(commandDisplayText(strings.TrimSuffix(text, "\n")), "\t", "    ")
		return wrapApprovalDiff(safe, max(1, width-len(indent)))
	}
	output := rows(body)
	diagStart := len(output)
	if diagnostic != "" {
		output = append(output, rows("stderr · "+diagnostic)...)
	}
	var lines []string
	// 三行内保留首尾。双流各有内容时，必须保留诊断的来源行。
	middle := 1
	if diagnostic != "" && diagStart > 1 && diagStart < len(output)-1 {
		middle = diagStart
	}
	last := -1
	for i, line := range output {
		if !expanded && len(output) > 3 && i != 0 && i != middle && i != len(output)-1 {
			continue
		}
		if last+1 != i {
			lines = append(lines, styled(color, "2", truncateRunes("  … Ctrl+O for details", width)))
		}
		last = i
		lead := indent
		if i == 0 {
			lead = prefix
		}
		tone := "2"
		if i >= diagStart {
			tone = "33"
		}
		lines = append(lines, styled(color, tone, lead+line))
	}
	return lines
}
