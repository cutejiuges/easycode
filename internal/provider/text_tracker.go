package provider

import (
	"crypto/sha256"
	"hash"
	"unicode/utf8"

	"easycode/internal/domain"
)

// TextPart 标识本次归并中的块或内容段。ID 仅借用本次采样已有的短字符串。
type TextPart struct {
	Index, Part int
	ID          string
}

type textRun struct {
	part       TextPart
	start, end uint64
	digest     [32]byte
}

// TextTracker 只保留一个滚动摘要和每段的位置，连续增量不增加记录。
type TextTracker struct {
	size        uint64
	unavailable bool
	runs        []textRun
	current     hash.Hash
}

func (t *TextTracker) finish() {
	if t.current != nil {
		last := &t.runs[len(t.runs)-1]
		t.current.Sum(last.digest[:0])
		t.current = nil
	}
}

// Add 不能确认身份或超限时只继续计数，保留原有流接纳规则。
func (t *TextTracker) Add(part TextPart, text string) {
	before := t.size
	t.size += uint64(len(text))
	if t.unavailable || text == "" {
		return
	}
	n := len(t.runs)
	if n == 0 || t.runs[n-1].part != part {
		if n >= domain.MaxTextRanges || part.Index < 0 || part.Part < 0 || len(part.ID) > 64 {
			t.unavailable = true
			t.runs = nil
			t.current = nil
			return
		}
		t.finish()
		t.current = sha256.New()
		t.runs = append(t.runs, textRun{part: part, start: before})
	}
	t.runs[len(t.runs)-1].end = t.size
	_, _ = t.current.Write([]byte(text))
}

// Resolve 从已证实的原生身份和前序段长度取得目标，再核对该处字节。
func (t *TextTracker) Resolve(find func(TextPart) (ordinal uint32, prefix uint64, text string, ok bool)) domain.TextPresentation {
	unknown := domain.UnlocatedText(t.size)
	if t.unavailable || len(t.runs) == 0 {
		return unknown
	}
	t.finish()
	ranges := make([]domain.TextRange, 0, len(t.runs))
	offsets := make(map[TextPart]uint64, len(t.runs))
	for _, run := range t.runs {
		item, prefix, text, ok := find(run.part)
		if !ok {
			return unknown
		}
		start := offsets[run.part]
		end := start + (run.end - run.start)
		offsets[run.part] = end
		if end > uint64(len(text)) || !utf8.ValidString(text[start:end]) || sha256.Sum256([]byte(text[start:end])) != run.digest {
			return unknown
		}
		ranges = append(ranges, domain.TextRange{LiveStart: run.start, LiveEnd: run.end, Item: item, TextStart: prefix + start})
	}
	return domain.TextPresentation{State: domain.TextExact, LiveBytes: t.size, Ranges: ranges}
}
