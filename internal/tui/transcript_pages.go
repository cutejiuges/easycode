package tui

import (
	"slices"

	"easycode/internal/protocol"
)

const transcriptPageLimit = 4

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
	switch key.kind {
	case transcriptListPage:
		return b.mainListPinned && key == b.mainListKey || b.listPinned && key == b.listKey
	case transcriptBodyPage:
		if key.mainBody() && key.cursor == b.anchorCursor && b.anchorCursor.Valid() {
			return true
		}
	}
	return b.page != nil && key == b.page.key
}

// slot 只探测，不提前回收。自动补读与预取还必须避开正在阅读的正文。
func (b *transcriptBrowser) slot(key transcriptPageKey, explicit bool) int {
	if !b.cache.full() {
		return len(b.cache)
	}
	for i, p := range b.cache {
		if p.key == key {
			return i
		}
	}
	fallback := -1
	for i, p := range b.cache {
		if b.protected(p.key) {
			continue
		}
		if !p.key.mainBody() || !slices.Contains(b.visibleCursors, p.key.cursor) {
			return i
		}
		if explicit && fallback < 0 {
			fallback = i
		}
	}
	return fallback
}

func (b *transcriptBrowser) install(p cachedTranscriptPage, explicit bool) bool {
	i := b.slot(p.key, explicit)
	if i < 0 {
		return false
	}
	pages := make(transcriptPages, 0, transcriptPageLimit)
	for j, old := range b.cache {
		if j != i && old.key != p.key {
			pages = append(pages, old)
		}
	}
	b.cache = append(pages, p)
	return true
}

func (b *transcriptBrowser) discard(matches func(cachedTranscriptPage) bool) {
	var kept transcriptPages
	for i, p := range b.cache {
		if !matches(p) {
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

// 缓存命中沿用首次读取的附加内容可用性，显示时按当前预算重新计算折叠提示。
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
