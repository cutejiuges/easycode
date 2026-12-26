package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	GitDiffPageSize     = 50
	GitDiffTimeout      = 5 * time.Second
	GitDiffPreviewBytes = 256 << 10
)

// GitDiffSource 标识一组有方向的比较，同一路径可同时属于不同来源。
type GitDiffSource uint8

const (
	GitUnstaged GitDiffSource = iota
	GitStaged
	GitUntracked
	GitConflicts
)

// GitDiffList 在内存中投影不可变观察，部分结果的数量是已观察下界。
// 由实际安装列表的消费者退役旧选择，查询返回本身不改变其他列表的可用性。
type GitDiffList interface {
	Count(GitDiffSource) int
	Page(source GitDiffSource, start int) []GitDiffEntry
	Find(source GitDiffSource, path string) int
	Partial() bool
	Retire()
}

// GitDiffEntry 保持工作区相对路径的原始字节，仅在展示时转义。
type GitDiffEntry struct {
	Path, Status string
}

// GitDiffSelection 按观察和来源定位，不能提供任意文件名或对象编号。
type GitDiffSelection struct {
	List   GitDiffList
	Source GitDiffSource
	Index  int
}

// GitDiffDetail 的提示说明仅有元数据的原因，行数统计来自实际文本比较。
type GitDiffDetail struct {
	OldMode, NewMode, Notice string
	Added, Removed           int
	Truncated                bool
	Lines                    []GitDiffLine
}

// GitDiffLine 保留变更行类型和两侧行号，缺失侧为零。正文已转义，不包含操作符。
type GitDiffLine struct {
	Kind     byte
	Old, New int
	Text     string
}

// GitDiffFailure 仅承载固定的本地提示，避免传递进程诊断和敏感路径。
type GitDiffFailure string

const (
	GitNotRepository GitDiffFailure = "Not a Git repository."
	GitUnsupported   GitDiffFailure = "Read-only Git review is unavailable on this system."
	GitScopeLost     GitDiffFailure = "Cannot verify Git workspace access."
	GitQueryFailed   GitDiffFailure = "Could not read Git changes."
	GitTimedOut      GitDiffFailure = "Git review timed out."
	GitCleanupFailed GitDiffFailure = "Could not confirm Git process cleanup."
	GitFileChanged   GitDiffFailure = "This file changed during review. Press r to refresh."
	GitObjectMissing GitDiffFailure = "The required Git object is missing locally."
	GitPreviewFailed GitDiffFailure = "Could not load a reliable preview."
)

func (failure GitDiffFailure) Error() string { return string(failure) }

// GitDiffEscape 区分非法原始字节、控制字符和字面转义，保证预览计量与显示一致。
func GitDiffEscape(text string) string {
	var out strings.Builder
	start := 0
	for i, r := range text {
		invalid := r == utf8.RuneError && !strings.HasPrefix(text[i:], "\uFFFD")
		if !invalid && r != '\\' && !unicode.IsControl(r) && r != '\u2028' && r != '\u2029' && !unicode.Is(unicode.Bidi_Control, r) {
			continue
		}
		out.WriteString(text[start:i])
		switch {
		case invalid:
			fmt.Fprintf(&out, "\\x%02x", text[i])
			start = i + 1
		case r == '\\':
			out.WriteString("\\\\")
			start = i + 1
		case r == '\r':
			out.WriteString("\\r")
			start = i + 1
		default:
			fmt.Fprintf(&out, "\\u%04x", r)
			start = i + utf8.RuneLen(r)
		}
	}
	if start == 0 {
		return text
	}
	out.WriteString(text[start:])
	return out.String()
}
