package anthropic

import (
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/protocol"
	"easycode/internal/provider"
)

type editPhase uint8

const (
	editObject editPhase = iota
	editKey
	editKeyText
	editColon
	editValue
	editValueText
	editBoolean
	editSeparator
	editClosed
)

type editField uint8

const (
	editPath editField = 1 << iota
	editOld
	editNew
	editAll
)

// editDraft 只观察 Edit 顶层字段。跨帧保留位置、标量和转义状态，正式调用仍由目录解码。
type editDraft struct {
	view                     provider.PatchDraft
	phase                    editPhase
	seen, field              editField
	oldLine                  bool
	pos, start, end, decoded int
	escape                   editEscape
	literal                  string
}

func newEditDraft(index uint32) *editDraft {
	return &editDraft{view: provider.PatchDraft{Index: index, RemoveFirst: true}}
}

func (r *streamReducer) observeEdit(state *blockState, stage protocol.PatchDraftStage) (*protocol.Event, error) {
	d := r.edits[state]
	if d == nil {
		return nil, nil
	}
	input := state.content.String()
	if !d.view.Invalid() && !d.advance(input) {
		d.view.Withdraw()
	}
	return r.patchPublisher.Snapshot(&d.view, input, stage, time.Now(), decodeEditText)
}

func (d *editDraft) advance(input string) bool {
	for d.pos < len(input) {
		c, n := utf8.DecodeRuneInString(input[d.pos:])
		d.pos += n
		switch d.phase {
		case editKeyText, editValueText:
			if !d.stringRune(input, c) {
				return false
			}
		case editBoolean:
			if c != rune(d.literal[0]) {
				return false
			}
			d.literal = d.literal[1:]
			if d.literal == "" {
				d.phase = editSeparator
			}
		default:
			if !d.token(c) {
				return false
			}
		}
	}
	return true
}

func (d *editDraft) token(c rune) bool {
	switch c {
	case ' ', '\t', '\n', '\r':
		return true
	}
	switch d.phase {
	case editObject:
		d.phase = editKey
		return c == '{'
	case editKey:
		d.phase = editKeyText
		d.resetLine()
		return c == '"'
	case editColon:
		d.phase = editValue
		return c == ':'
	case editValue:
		if d.field == editAll {
			d.phase = editBoolean
			switch c {
			case 't':
				d.literal = "rue"
			case 'f':
				d.literal = "alse"
			default:
				return false
			}
			return true
		}
		d.phase = editValueText
		d.resetLine()
		return c == '"'
	case editSeparator:
		if c == '}' {
			d.phase = editClosed
			const required = editPath | editOld | editNew
			return d.seen&required == required
		}
		d.phase = editKey
		return c == ','
	default:
		return false
	}
}

func (d *editDraft) resetLine() {
	d.start, d.end, d.decoded = d.pos, d.pos, 0
}

func (d *editDraft) stringRune(input string, c rune) bool {
	if c == '"' && d.escape == (editEscape{}) {
		return d.closeString(input)
	}
	const maxKeyBytes = len("replace_all")
	if d.phase == editKeyText && d.pos-d.start > 6*maxKeyBytes {
		return false
	}
	scalar, complete, valid := d.escape.consume(c)
	if !complete || !valid {
		return valid
	}
	if scalar == 0 {
		return false
	}
	if d.phase == editValueText && d.field != editPath && scalar == '\n' {
		d.finishLine()
		d.resetLine()
		return true
	}
	d.decoded += utf8.RuneLen(scalar)
	switch {
	case d.phase == editKeyText:
		return d.decoded <= maxKeyBytes
	case d.field == editPath:
		return d.decoded <= protocol.MaxPatchDraftPathBytes
	case d.decoded <= protocol.MaxPatchDraftLineBytes:
		d.end = d.pos
	}
	return true
}

func (d *editDraft) closeString(input string) bool {
	end := d.pos - 1
	if d.phase == editKeyText {
		key, err := decodeEditText(input[d.start:end])
		if err != nil {
			return false
		}
		switch key {
		case "file_path":
			d.field = editPath
		case "old_string":
			d.field = editOld
		case "new_string":
			d.field = editNew
		case "replace_all":
			d.field = editAll
		default:
			return false
		}
		if d.seen&d.field != 0 {
			return false
		}
		d.seen |= d.field
		d.phase = editColon
		return true
	}

	d.phase = editSeparator
	if d.field == editPath {
		path, err := decodeEditText(input[d.start:end])
		if err != nil || !protocol.ValidPatchDraftPath(path) {
			return false
		}
		d.view.Target(d.start, end)
	} else if d.start < end {
		d.finishLine()
	} else if d.field == editOld && !d.oldLine {
		// 末行为空时，只有此前已确认过换行的旧串才非空。
		return false
	}
	return true
}

func (d *editDraft) finishLine() {
	kind := protocol.PatchDraftRemove
	if d.field == editNew {
		kind = protocol.PatchDraftAdd
	} else {
		d.oldLine = true
	}
	d.view.Line(kind, d.start, d.end, d.decoded > protocol.MaxPatchDraftLineBytes)
}

// decodeEditText 的输入已按解码长度限制，起止位置均为完整标量边界。
func decodeEditText(raw string) (string, error) {
	if !strings.ContainsRune(raw, '\\') {
		return raw, nil
	}
	quoted := make([]byte, len(raw)+2)
	quoted[0], quoted[len(quoted)-1] = '"', '"'
	copy(quoted[1:], raw)
	var value string
	err := codec.Unmarshal(quoted, &value)
	return value, err
}

type editEscape struct {
	slash       bool
	digits      int
	value, high rune
}

// consume 区分未结束的转义与非法字符，代理项只有配对后才计入长度。
func (e *editEscape) consume(c rune) (scalar rune, complete, valid bool) {
	if e.digits > 0 {
		var digit rune
		switch {
		case c >= '0' && c <= '9':
			digit = c - '0'
		case c >= 'a' && c <= 'f':
			digit = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			digit = c - 'A' + 10
		default:
			return 0, false, false
		}
		e.value = e.value*16 + digit
		e.digits--
		if e.digits != 0 {
			return 0, false, true
		}
		value := e.value
		e.value = 0
		if e.high != 0 {
			pair := utf16.DecodeRune(e.high, value)
			e.high = 0
			return pair, true, pair != utf8.RuneError
		}
		if value >= 0xd800 && value <= 0xdbff {
			e.high = value
			return 0, false, true
		}
		return value, true, !utf16.IsSurrogate(value)
	}
	if e.slash {
		e.slash = false
		if c == 'u' {
			e.digits = 4
			return 0, false, true
		}
		if e.high != 0 {
			return 0, false, false
		}
		switch c {
		case 'n':
			return '\n', true, true
		case 'b', 'f', 'r', 't', '"', '\\', '/':
			// 非换行的短转义都占一个字节，提取原文时由 codec 解码。
			return c, true, true
		default:
			return 0, false, false
		}
	}
	if c == '\\' {
		e.slash = true
		return 0, false, true
	}
	return c, true, e.high == 0 && c >= ' '
}
