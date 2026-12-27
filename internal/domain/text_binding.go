package domain

import (
	"cmp"
	"errors"
	"math"
	"slices"
)

// MaxTextRanges 限制单次采样的展示映射规模。
const MaxTextRanges = 1024

type TextLocation string

const (
	TextNone        TextLocation = "none"
	TextExact       TextLocation = "exact"
	TextUnavailable TextLocation = "unavailable"
)

// TextRange 将实际发布的 UTF-8 字节半开区间映射到原生助手项内的正文偏移。
type TextRange struct {
	LiveStart uint64 `json:"live_start"`
	LiveEnd   uint64 `json:"live_end"`
	Item      uint32 `json:"item"`
	TextStart uint64 `json:"text_start"`
}

// TextPresentation 只在进程内传递，不保存正文、哈希或供应商标识。
type TextPresentation struct {
	State     TextLocation `json:"state"`
	LiveBytes uint64       `json:"live_bytes"`
	Ranges    []TextRange  `json:"ranges"`
}

// UnlocatedText 为无增量或不可精确定位的输出创建显式空表。
func UnlocatedText(size uint64) TextPresentation {
	v := TextPresentation{State: TextNone, LiveBytes: size, Ranges: []TextRange{}}
	if size > 0 {
		v.State = TextUnavailable
	}
	return v
}

func (v TextPresentation) validate(items uint32, reasoning map[uint32]bool) error {
	invalid := errors.New("invalid sample text ranges")
	if v.Ranges == nil || len(v.Ranges) > MaxTextRanges {
		return invalid
	}
	if v.State != TextExact {
		if len(v.Ranges) != 0 || v.State != UnlocatedText(v.LiveBytes).State {
			return invalid
		}
		return nil
	}
	var at uint64
	for _, r := range v.Ranges {
		if r.LiveStart != at || r.LiveEnd <= at || r.Item >= items || reasoning[r.Item] || r.TextStart > math.MaxUint64-(r.LiveEnd-at) {
			return invalid
		}
		at = r.LiveEnd
	}
	if at == 0 || at != v.LiveBytes {
		return invalid
	}
	ordered := slices.Clone(v.Ranges)
	slices.SortFunc(ordered, func(a, b TextRange) int {
		if a.Item == b.Item {
			return cmp.Compare(a.TextStart, b.TextStart)
		}
		return cmp.Compare(a.Item, b.Item)
	})
	for i := 1; i < len(ordered); i++ {
		a, b := ordered[i-1], ordered[i]
		if a.Item == b.Item && b.TextStart < a.TextStart+(a.LiveEnd-a.LiveStart) {
			return invalid
		}
	}
	return nil
}

// Prefix 仅在取消抑制尾部时裁掉尚未发布的映射。
func (v TextPresentation) Prefix(size uint64) TextPresentation {
	if size == 0 || v.State != TextExact {
		return UnlocatedText(size)
	}
	p := TextPresentation{State: TextExact, LiveBytes: size}
	for _, r := range v.Ranges {
		if r.LiveStart >= size {
			break
		}
		r.LiveEnd = min(r.LiveEnd, size)
		p.Ranges = append(p.Ranges, r)
	}
	return p
}

// Locate 只接受实际发布的字节位置，段交界归右段。
func (v TextPresentation) Locate(offset uint64) (uint64, uint64, bool) {
	for _, r := range v.Ranges {
		if offset >= r.LiveStart && offset < r.LiveEnd {
			return uint64(r.Item), r.TextStart + (offset - r.LiveStart), true
		}
	}
	return 0, 0, false
}
