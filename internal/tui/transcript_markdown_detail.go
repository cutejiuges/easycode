package tui

import (
	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type transcriptMarkdownDetail struct {
	total, first, height int
	raw                  bool
	preserveAnchor       bool
	rows                 []markdownRow
	notice               string
	sourceAnchor         int
	source               string
	width                int
	renderedRaw          bool
}

// 只有助手与推理正文使用 Markdown，工具详情不占用主线的文档名额。
func (b *transcriptBrowser) hasMarkdownDetail() bool {
	if !b.detail || b.page == nil || b.selected >= len(b.items) || b.stream != "" || b.source == protocol.TranscriptStopHooks {
		return false
	}
	kind := b.items[b.selected].Kind
	return kind == domain.TranscriptAssistant || kind == domain.TranscriptReasoning
}

func (model *transcriptState) prepareMarkdownDetail(screenWidth, screenHeight int) {
	b := &model.browser
	if !model.detailOpen || !b.hasMarkdownDetail() {
		b.markdown = transcriptMarkdownDetail{}
		return
	}
	page := b.page.body
	complete := page.Offset == 0 && page.NextOffset == page.TotalBytes
	if !b.markdown.preserveAnchor {
		b.markdown.notice = ""
	}
	sourceAnchor := b.markdown.sourceAnchor
	width := max(1, screenWidth-4)
	raw := !complete || b.markdown.raw
	changed := b.markdown.source != page.Text || b.markdown.width != width || b.markdown.renderedRaw != raw || b.markdown.rows == nil
	height := max(1, screenHeight-3-len(b.detailNotices()))
	if raw && (model.detailScroll != b.markdown.first || b.markdown.height != height || b.markdown.preserveAnchor) {
		changed = true
	}
	if changed {
		b.markdown.source = page.Text
		b.markdown.width = width
		b.markdown.renderedRaw = raw
		if raw {
			anchor := -1
			if b.markdown.preserveAnchor {
				anchor = sourceAnchor
			}
			b.markdown.rows, b.markdown.first, b.markdown.total = rawWindow(page.Text, width, model.detailScroll, height, anchor, 0)
			model.detailScroll = b.markdown.first
			b.markdown.height = height
			b.markdown.preserveAnchor = false
			if anchor < 0 && len(b.markdown.rows) > 0 {
				b.markdown.sourceAnchor = b.markdown.rows[0].source
			} else if anchor >= len(page.Text) && len(b.markdown.rows) > 0 && b.markdown.rows[len(b.markdown.rows)-1].source < anchor {
				b.markdown.sourceAnchor = b.markdown.rows[len(b.markdown.rows)-1].source
				b.markdown.notice = "Nearest visible source row"
			}
		} else {
			b.markdown.first = 0
			key := markdownViewKey{cursor: b.items[b.selected].Cursor, reasoning: b.items[b.selected].temporary}
			b.markdown.rows = model.markdown.prepare(key, page.Text, width, true)
		}
	}
	if raw {
		return
	}
	if b.markdown.preserveAnchor {
		// 节选提示和原文首行都可能对应偏移零。原行仍匹配时保留它。
		if model.detailScroll >= len(b.markdown.rows) || b.markdown.rows[model.detailScroll].source != sourceAnchor {
			model.detailScroll = 0
			for i, row := range b.markdown.rows {
				if row.source <= sourceAnchor {
					model.detailScroll = i
				}
			}
		}
		if len(b.markdown.rows) > 0 && b.markdown.rows[model.detailScroll].source != sourceAnchor {
			b.markdown.notice = "Nearest visible source row"
			height = max(1, screenHeight-3-len(b.detailNotices()))
		}
		b.markdown.preserveAnchor = false
	}
	// 先限制实际首行，再保存它的源位置。到底后的按键不能累积不可见的滚动量。
	model.detailScroll = max(0, min(model.detailScroll, len(b.markdown.rows)-height))
	if len(b.markdown.rows) > 0 {
		b.markdown.sourceAnchor = b.markdown.rows[model.detailScroll].source
	}
}
