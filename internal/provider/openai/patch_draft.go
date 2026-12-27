package openai

import (
	"strings"
	"time"
	"unicode/utf8"

	"easycode/internal/protocol"
	"easycode/internal/provider"
)

const (
	patchBegin  = "*** Begin Patch"
	patchAdd    = "*** Add File: "
	patchTarget = "*** Update File: "
	patchHunk   = "@@"
	patchEnd    = "*** End Patch"
)

type patchPhase uint8

const (
	expectBegin patchPhase = iota
	expectTarget
	expectHunk
	inHunk
	inAdd
	afterEnd
)

// patchDraft 不持有原文。scanned 只推进新增字节，start 指向未闭合行。
type patchDraft struct {
	view                 provider.PatchDraft
	phase                patchPhase
	start, scanned       int
	hasOld, changed, add bool
}

func newPatchDraft(index uint32) *patchDraft {
	return &patchDraft{view: provider.PatchDraft{Index: index}}
}

func (r *responsesStreamReducer) observePatch(state *toolCallState) (reducerResult, error) {
	d := r.patches[state]
	if d == nil {
		return reducerResult{}, nil
	}
	input := state.input.String()
	if !d.view.Invalid() && !d.advance(input, state.inputDone) {
		d.view.Withdraw()
	}
	event, err := r.publishPatch(d, input, protocol.PatchDraftGenerating)
	return reducerResult{semantic: event}, err
}

func (r *responsesStreamReducer) publishPatch(d *patchDraft, input string, stage protocol.PatchDraftStage) (*protocol.Event, error) {
	return r.patchPublisher.Snapshot(&d.view, input, stage, time.Now(), nil)
}

func (d *patchDraft) advance(input string, done bool) bool {
	if strings.ContainsAny(input[d.scanned:], "\r\x00") {
		return false
	}
	for d.scanned < len(input) {
		i := strings.IndexByte(input[d.scanned:], '\n')
		if i < 0 {
			d.scanned = len(input)
			break
		}
		end := d.scanned + i
		if !d.line(input[d.start:end]) {
			return false
		}
		d.start, d.scanned = end+1, end+1
	}
	tail := input[d.start:]
	if done {
		return (d.phase == afterEnd && tail == "") || (tail == patchEnd && d.line(tail))
	}
	return tail == "" || d.possiblePrefix(tail)
}

// possiblePrefix 只检查固定长度的标记。头部不可能补全时当帧撤下已展示内容。
func (d *patchDraft) possiblePrefix(line string) bool {
	switch d.phase {
	case expectBegin:
		return strings.HasPrefix(patchBegin, line)
	case expectTarget:
		for _, head := range [...]string{patchTarget, patchAdd} {
			if strings.HasPrefix(head, line) || len(line) <= len(head)+protocol.MaxPatchDraftPathBytes && strings.HasPrefix(line, head) {
				return true
			}
		}
		return false
	case inAdd:
		return line[0] == '+' || d.changed && strings.HasPrefix(patchEnd, line)
	case expectHunk:
		return strings.HasPrefix(patchHunk, line)
	case inHunk:
		switch line[0] {
		case '+', '-', ' ':
			return true
		}
		return d.hasOld && d.changed && (strings.HasPrefix(patchHunk, line) || strings.HasPrefix(patchEnd, line))
	default:
		return false
	}
}

func (d *patchDraft) line(line string) bool {
	switch d.phase {
	case expectBegin:
		d.phase = expectTarget
		return line == patchBegin
	case expectTarget:
		head := patchTarget
		d.phase = expectHunk
		if strings.HasPrefix(line, patchAdd) {
			d.phase = inAdd
			head = patchAdd
			d.add = true
		}
		path, ok := strings.CutPrefix(line, head)
		if !ok || len(path) > protocol.MaxPatchDraftPathBytes || strings.TrimSpace(path) != path || !protocol.ValidPatchDraftPath(path) {
			return false
		}
		d.view.Target(d.start+len(head), d.start+len(line))
		return true
	case expectHunk:
		d.phase = inHunk
		return line == patchHunk
	case inAdd:
		if line == patchEnd {
			d.phase = afterEnd
			return d.changed
		}
		if !strings.HasPrefix(line, "+") {
			return false
		}
	case afterEnd:
		return !d.add && line == ""
	}
	if line == patchHunk || line == patchEnd {
		if !d.changed || !d.hasOld {
			return false
		}
		if line == patchEnd {
			d.phase = afterEnd
		} else {
			d.hasOld, d.changed = false, false
			d.view.Gap()
		}
		return true
	}
	if line == "" {
		return false
	}
	var kind protocol.PatchDraftLineKind
	switch line[0] {
	case ' ':
		d.hasOld = true
		d.view.Gap()
		return true
	case '-':
		d.hasOld = true
		kind = protocol.PatchDraftRemove
	case '+':
		kind = protocol.PatchDraftAdd
	default:
		return false
	}
	d.changed = true
	// 外层帧已经验证 UTF-8，最大回退三个字节即可对齐标量边界。
	end := min(len(line), 1+protocol.MaxPatchDraftLineBytes)
	for end < len(line) && !utf8.RuneStart(line[end]) {
		end--
	}
	d.view.Line(kind, d.start+1, d.start+end, end < len(line))
	return true
}
