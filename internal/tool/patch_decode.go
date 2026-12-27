package tool

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"

	"easycode/internal/codec"
)

type fileProblem struct {
	reason     RejectionReason
	capability CapabilityID
}

func (p fileProblem) Error() string { return string(p.reason) }

// IsCorrectable 只认可完整解码产生的封闭文件参数错误。
func IsCorrectable(err error) bool { _, ok := err.(fileProblem); return ok }

func filePathCandidate(path string) (string, RejectionReason) {
	if strings.HasPrefix(path, "./") && len(path) <= maxSearchPathBytes && !strings.ContainsFunc(path, unicode.IsControl) {
		rest := path[2:]
		if validateWritePath(rest) == nil {
			return rest, reasonPath
		}
	}
	return path, ""
}

func createCall(id ProviderCallID, source FacadeID, path, text string, reason RejectionReason) (ReadyCall, error) {
	input, err := NewCreateInput(source, path, text)
	if err != nil {
		return ReadyCall{}, err
	}
	if reason != "" {
		return ReadyCall{}, fileProblem{reason, CapabilityWrite}
	}
	return NewWriteReadyCall(id, input)
}

func decodeEdit(id ProviderCallID, data []byte) (ReadyCall, error) {
	if len(data) > MaxPatchInputBytes {
		return ReadyCall{}, hintSize
	}
	var w struct {
		Path string `json:"file_path"`
		Old  string `json:"old_string"`
		New  string `json:"new_string"`
		All  bool   `json:"replace_all"`
	}
	if err := codec.DecodeObject(data, &w, "file_path", "old_string", "new_string"); err != nil {
		return ReadyCall{}, hintObject
	}
	path, reason := filePathCandidate(w.Path)
	if path == "" || hasDrivePrefix(path) || validateSearchPath(path) != nil || strings.ContainsFunc(path, unicode.IsControl) {
		return ReadyCall{}, hintWrite
	}
	if strings.ContainsRune(w.Old, 0) || strings.ContainsRune(w.New, 0) {
		return ReadyCall{}, hintContent
	}
	if w.Old == "" {
		if w.All {
			reason = firstReason(reason, reasonAll)
		}
		if w.New == "" {
			reason = firstReason(reason, reasonSame)
		}
		return createCall(id, FacadeAnthropicEdit, path, w.New, reason)
	}
	if w.Old == w.New {
		reason = firstReason(reason, reasonSame)
	}
	if reason != "" {
		return ReadyCall{}, fileProblem{reason, CapabilityPatch}
	}
	r, err := NewPatchReplacement(w.Old, w.New, w.All)
	if err != nil {
		return ReadyCall{}, err
	}
	return updateCall(id, WireStructured, path, []PatchReplacement{r})
}

func updateCall(id ProviderCallID, wire ProviderWireKind, path string, changes []PatchReplacement) (ReadyCall, error) {
	input, err := NewPatchInput(path, changes)
	if err != nil {
		return ReadyCall{}, hintHunk
	}
	return NewPatchReadyCall(id, wire, input)
}

const (
	patchBegin  = "*** Begin Patch"
	patchEnd    = "*** End Patch"
	patchAdd    = "*** Add File: "
	patchUpdate = "*** Update File: "
)

// decodePatch 完整消费单文件操作。定位信息不丢弃，未验证完所有块前不得返回纠错。
func decodePatch(id ProviderCallID, data []byte) (ReadyCall, error) {
	if len(data) > MaxPatchInputBytes {
		return ReadyCall{}, hintSize
	}
	if !utf8.Valid(data) || bytes.ContainsAny(data, "\r\x00") {
		return ReadyCall{}, hintPatch
	}
	text := strings.TrimSuffix(string(data), "\n")
	begin, rest, ok := strings.Cut(text, "\n")
	if !ok || begin != patchBegin {
		return ReadyCall{}, hintPatch
	}
	head, body, ok := strings.Cut(rest, "\n")
	if !ok {
		return ReadyCall{}, hintEnd
	}
	add := strings.HasPrefix(head, patchAdd)
	if !add && !strings.HasPrefix(head, patchUpdate) {
		return ReadyCall{}, hintPatch
	}
	path := strings.TrimPrefix(head, patchUpdate)
	if add {
		path = strings.TrimPrefix(head, patchAdd)
	}
	if path == "" || path != strings.TrimSpace(path) {
		return ReadyCall{}, hintWrite
	}
	path, reason := filePathCandidate(path)
	if path == "" || hasDrivePrefix(path) || validateSearchPath(path) != nil || strings.ContainsFunc(path, unicode.IsControl) {
		return ReadyCall{}, hintWrite
	}
	if !add {
		body = strings.TrimRight(body, "\n")
	}
	body, ok = strings.CutSuffix(body, "\n"+patchEnd)
	if !ok {
		return ReadyCall{}, hintEnd
	}
	if add {
		var content strings.Builder
		for line := range strings.SplitSeq(body, "\n") {
			if !strings.HasPrefix(line, "+") {
				return ReadyCall{}, hintAdd
			}
			content.WriteString(line[1:])
			content.WriteByte('\n')
		}
		return createCall(id, FacadeOpenAIPatch, path, content.String(), reason)
	}
	return decodeUpdate(id, path, body, reason)
}

func decodeUpdate(id ProviderCallID, path, body string, reason RejectionReason) (ReadyCall, error) {
	var old, next strings.Builder
	var changes []PatchReplacement
	size := len(path)
	seen := make(map[PatchReplacement]bool)
	changed, started := false, false
	finish := func() error {
		if !changed || len(changes) >= MaxPatchReplacements {
			return hintHunk
		}
		r := PatchReplacement{oldText: old.String(), newText: next.String(), lineBased: true}
		size += old.Len() + next.Len()
		if size > MaxPatchInputBytes {
			return hintSize
		}
		if seen[r] {
			return hintHunk
		}
		seen[r] = true
		if old.Len() == 0 {
			reason = firstReason(reason, reasonBase)
		} else if r.oldText == r.newText {
			reason = firstReason(reason, reasonSame)
		}
		changes = append(changes, r)
		old.Reset()
		next.Reset()
		changed = false
		return nil
	}
	for line := range strings.SplitSeq(body, "\n") {
		if line == "@@" || strings.HasPrefix(line, "@@ ") {
			if started {
				if err := finish(); err != nil {
					return ReadyCall{}, err
				}
			}
			started = true
			if line != "@@" {
				if strings.TrimSpace(line[3:]) == "" {
					return ReadyCall{}, hintHunk
				}
				reason = firstReason(reason, reasonContext)
			}
			continue
		}
		if !started || line == "" || !strings.ContainsRune(" +-", rune(line[0])) {
			return ReadyCall{}, hintHunk
		}
		if line[0] != '+' {
			old.WriteString(line[1:])
			old.WriteByte('\n')
		}
		if line[0] != '-' {
			next.WriteString(line[1:])
			next.WriteByte('\n')
		}
		changed = changed || line[0] != ' '
	}
	if err := finish(); err != nil {
		return ReadyCall{}, err
	}
	if reason != "" {
		return ReadyCall{}, fileProblem{reason, CapabilityPatch}
	}
	return updateCall(id, WireCustomFreeform, path, changes)
}
