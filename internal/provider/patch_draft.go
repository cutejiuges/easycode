package provider

import (
	"time"

	"easycode/internal/protocol"
)

// PatchDraftPublisher 在同一次普通采样的所有 Patch 间共享普通进度的发布间隔。
type PatchDraftPublisher struct {
	last time.Time
}

// PatchDraft 只记录本次调用在原生累加器中的位置，不持有输入或已发快照。
// RemoveFirst 适用于字段顺序任意、展示时先旧后新的结构化替换。
type PatchDraft struct {
	Index       uint32
	RemoveFirst bool

	pathStart, pathEnd int
	lines              [2 * protocol.MaxPatchDraftLinesPerKind]draftLine
	count              int
	nextGap            bool
	truncated          bool
	invalid            bool
	published          bool
	lastBytes          int
	last               draftProgress
}

type draftLine struct {
	kind       protocol.PatchDraftLineKind
	start, end int
	gap        bool
}

type draftProgress struct {
	nonempty, target, remove, add, truncated bool
}

// Target 标记已经确认且符合展示规则的完整路径。
func (d *PatchDraft) Target(start, end int) {
	d.pathStart, d.pathEnd = start, end
}

// Withdraw 永久放弃内容，仍可依据原生累加器报告进度。
func (d *PatchDraft) Withdraw() { d.invalid = true }

// Invalid 表示此项无需继续扫描。
func (d *PatchDraft) Invalid() bool { return d.invalid }

// Gap 在下一条修改行之前标记省略的上下文或区块边界。
func (d *PatchDraft) Gap() { d.nextGap = d.count != 0 }

// Line 接受一条已确认行的有界前缀。每个方向保留首行和最近两行。
func (d *PatchDraft) Line(kind protocol.PatchDraftLineKind, start, end int, clipped bool) {
	lines := d.lines[:d.count]
	matches, second := 0, 0
	for i, line := range lines {
		if line.kind == kind {
			matches++
			if matches == 2 {
				second = i
			}
		}
	}
	if matches == protocol.MaxPatchDraftLinesPerKind {
		copy(lines[second:], lines[second+1:])
		lines[second].gap = true
		d.count--
		d.truncated = true
	}
	pos := d.count
	if d.RemoveFirst && kind == protocol.PatchDraftRemove {
		for pos > 0 && d.lines[pos-1].kind == protocol.PatchDraftAdd {
			d.lines[pos] = d.lines[pos-1]
			pos--
		}
	}
	d.lines[pos] = draftLine{kind: kind, start: start, end: end, gap: d.nextGap}
	d.count++
	d.truncated = d.truncated || d.nextGap || clipped
	d.nextGap = false
}

func (d *PatchDraft) progress(received int) draftProgress {
	next := draftProgress{nonempty: received > 0}
	if d.invalid || d.pathEnd == 0 {
		return next
	}
	next.target, next.truncated = true, d.truncated
	for _, line := range d.lines[:d.count] {
		next.remove = next.remove || line.kind == protocol.PatchDraftRemove
		next.add = next.add || line.kind == protocol.PatchDraftAdd
	}
	return next
}

// Snapshot 按原生帧合并。首次进展、失效和收齐立即交付，其余变更由新字节推进。
// 只有确定发布时才截取文字，调用方的解码器只接收已确认的有界范围。
func (p *PatchDraftPublisher) Snapshot(d *PatchDraft, input string, stage protocol.PatchDraftStage, now time.Time, decode func(string) (string, error)) (*protocol.Event, error) {
	next := d.progress(len(input))
	if d.published && stage == protocol.PatchDraftGenerating && next == d.last &&
		(len(input) == d.lastBytes || now.Sub(p.last) < 200*time.Millisecond) {
		return nil, nil
	}

	payload := protocol.PatchDraftUpdatedPayload{
		DraftIndex: d.Index, ReceivedBytes: len(input), Stage: stage,
		Lines: []protocol.PatchDraftLine{}, Truncated: next.truncated,
	}
	if next.target && !d.extract(&payload, input, decode) {
		d.Withdraw()
		next = d.progress(len(input))
		payload.Truncated = false
	}
	event, err := protocol.NewPatchDraftUpdated(payload)
	if err != nil {
		return nil, err
	}
	d.published, d.lastBytes, d.last, p.last = true, len(input), next, now
	return &event, nil
}

func (d *PatchDraft) extract(payload *protocol.PatchDraftUpdatedPayload, input string, decode func(string) (string, error)) bool {
	path := input[d.pathStart:d.pathEnd]
	lines := make([]protocol.PatchDraftLine, d.count)
	var err error
	if decode != nil {
		path, err = decode(path)
		if err != nil {
			return false
		}
	}
	for i, line := range d.lines[:d.count] {
		text := input[line.start:line.end]
		if decode != nil {
			text, err = decode(text)
			if err != nil {
				return false
			}
		}
		lines[i] = protocol.PatchDraftLine{Kind: line.kind, Text: text, GapBefore: line.gap}
	}
	payload.Path, payload.Lines = path, lines
	return true
}
