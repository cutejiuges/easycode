package tui

import (
	"slices"

	"easycode/internal/protocol"
)

const transcriptPageLimit = 4

type transcriptPagePriority uint8

const (
	pageOptional transcriptPagePriority = iota
	pageFollowing
	pageRequired
)

// transcriptPages 是单次挂载的唯一查询页集合。所有写入先检查保护关系再发布新切片。
type transcriptPages []cachedTranscriptPage

func (p transcriptPages) full() bool { return len(p) >= transcriptPageLimit }
func (p transcriptPages) lookup(key transcriptPageKey) (cachedTranscriptPage, bool) {
	for i := range p {
		if p[i].key == key && !p[i].stale {
			return p[i], true
		}
	}
	return cachedTranscriptPage{}, false
}

// 主线只取正文首页。后续分片随详情选择保护，不能把同一游标的所有页都固定在缓存里。
func (key transcriptPageKey) mainBody() bool {
	return key.kind == transcriptBodyPage && key.source == protocol.TranscriptText && !key.backward && key.offset == 0
}

func (b *transcriptBrowser) protected(key transcriptPageKey) bool {
	if key.kind == transcriptBodyPage && key == b.bodyRange {
		return true
	}
	switch key.kind {
	case transcriptReviewPage:
		return true
	case transcriptListPage:
		return b.mainListPinned && key == b.mainListKey || b.listPinned && key == b.listKey
	case transcriptBodyPage:
		if key.mainBody() && key.cursor == b.anchorCursor && b.anchorCursor.Valid() {
			return true
		}
	}
	return b.page != nil && key == b.page.key
}

func (b *transcriptBrowser) visibleBody(key transcriptPageKey) bool {
	return key.mainBody() && slices.Contains(b.visibleCursors, key.cursor)
}

// 为结果本身预留一页，再按展示顺序保留输入、保存流。发起和交付时分别核对当前窗口。
func (b *transcriptBrowser) resultExtras(keys []transcriptPageKey) []transcriptPageKey {
	if len(keys) == 0 {
		return nil
	}
	free := transcriptPageLimit - 1
	for _, page := range b.cache {
		if b.protected(page.key) || b.visibleBody(page.key) {
			free--
		}
	}
	return keys[:max(0, min(free, len(keys)))]
}

// slot 只探测，不提前回收。附加页的优先级只影响本次选择。
func (b *transcriptBrowser) slot(key transcriptPageKey, priority transcriptPagePriority, keep ...transcriptPageKey) int {
	// 主线只有一个当前窗口。即使缓存未满，也用新快照替换旧窗口。
	for i, p := range b.cache {
		if p.key == key || key.kind == transcriptListPage && p.key.kind == transcriptListPage && key.mode == protocol.TranscriptMain && p.key.mode == protocol.TranscriptMain {
			return i
		}
	}
	input, displayed := b.displayedInput()
	// 两个列表和已展示的输入之外，最后一页留给正在读取的结果。
	if displayed && b.loading && key.mainBody() && priority != pageRequired {
		return -1
	}
	if !b.cache.full() {
		return len(b.cache)
	}
	for i, p := range b.cache {
		if p.key.kind == transcriptAdjacentPage {
			return i
		}
	}
	if key.kind == transcriptAdjacentPage {
		return -1
	}
	fallback := -1
	for i, p := range b.cache {
		if b.protected(p.key) || slices.Contains(keep, p.key) {
			continue
		}
		// 迟到的补读不能挤走当前结果展示的输入。必要页面也只在没有其他空位时折叠它。
		if displayed && p.key == input.key {
			if priority == pageRequired {
				fallback = i
			}
			continue
		}
		if !b.visibleBody(p.key) {
			return i
		}
		if priority == pageRequired && fallback < 0 {
			fallback = i
		}
		// 找不到可回收的离屏页时，只有更早的可见正文能给新回答让位。
		if priority == pageFollowing && p.key.cursor.Before(key.cursor) && (fallback < 0 || p.key.cursor.Before(b.cache[fallback].key.cursor)) {
			fallback = i
		}
	}
	return fallback
}

func (b *transcriptBrowser) install(p cachedTranscriptPage, priority transcriptPagePriority, keep ...transcriptPageKey) bool {
	i := b.slot(p.key, priority, keep...)
	if i < 0 {
		return false
	}
	pages := make(transcriptPages, 0, transcriptPageLimit)
	input := -1
	for j, old := range b.cache {
		if j == i {
			continue
		}
		if old.key.source == protocol.TranscriptInput && slices.Contains(p.extras, old.key) {
			input = len(pages)
		}
		// 仅在匹配的首页确实入缓存后解除预取失败。之后逐出只表示预算不足。
		if slices.Contains(old.extras, p.key) {
			if p.key.kind == transcriptBodyPage {
				old.inputUnavailable = false
			} else {
				old.unavailable = false
			}
		}
		pages = append(pages, old)
	}
	// 复用的输入和新预取的输入一样排在结果后，下一次进入检查时先回收结果。
	if input >= 0 {
		pages[input], p = p, pages[input]
	}
	b.cache = append(pages, p)
	return true
}

func (b *transcriptBrowser) discard(matches func(cachedTranscriptPage) bool) {
	var kept transcriptPages
	for i, p := range b.cache {
		if !matches(p) || p.key.kind == transcriptListPage && p.key.mode == protocol.TranscriptMain && p.key == b.mainListKey {
			if kept != nil {
				kept = append(kept, p)
			}
			continue
		}
		if kept == nil {
			kept = make(transcriptPages, i, transcriptPageLimit)
			copy(kept, b.cache[:i])
		}
		if b.page != nil && b.page.key == p.key {
			b.page = nil
			b.markdown = transcriptMarkdownDetail{}
		}
		// 当前列表的有效投影仍占用一个名额，旧查询内容不能再次命中。
		if p.key.kind == transcriptListPage && b.protected(p.key) {
			kept = append(kept, cachedTranscriptPage{key: p.key, stale: true})
		}
		if p.key == b.listKey && b.listPinned {
			b.listDirty = true
		}
	}
	if kept != nil {
		b.cache = kept
	}
}

// 读取失败和因预算未保留是两种不同状态，渲染时只查当前缓存。
func (b *transcriptBrowser) detailNotice() string {
	if b.errorText != "" || b.page == nil {
		return b.errorText
	}
	if b.page.inputUnavailable {
		return "Command input unavailable"
	}
	if b.page.unavailable {
		return "Saved output unavailable"
	}
	for _, key := range b.page.extras {
		if _, ok := b.cache.lookup(key); !ok {
			return "Some detail content collapsed: display cache budget"
		}
	}
	return ""
}
