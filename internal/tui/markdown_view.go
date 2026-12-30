package tui

import (
	"slices"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/protocol"
)

type markdownViewKey struct {
	thinking   bool
	planReview bool
	reasoning  reasoningKey
	cursor     protocol.TranscriptCursor
	generation uint64
	local      uint64
}

type markdownViewEntry struct {
	key    markdownViewKey
	source string
	stream markdownStream
	final  bool
	layout markdownLayout
	width  int
	color  bool
}

// markdownViewCache 在 Update 内准备展示，View 不改变解析器或缓存。
type markdownViewCache struct {
	externalBytes int
	parser        markdownParser
	entries       []markdownViewEntry
	color         bool
	lines         []string
}

func newMarkdownViewCache() markdownViewCache { return markdownViewCache{parser: newMarkdownParser()} }

func (c *markdownViewCache) prepare(key markdownViewKey, source string, width int, final bool) []markdownRow {
	index := -1
	for i := range c.entries {
		if c.entries[i].key == key {
			index = i
			break
		}
	}
	if index < 0 {
		if len(c.entries) == 4 {
			copy(c.entries, c.entries[1:])
			c.entries = c.entries[:3]
		}
		c.entries = append(c.entries, markdownViewEntry{key: key})
		index = len(c.entries) - 1
	}
	entry := &c.entries[index]
	changed := entry.source != source || entry.final != final
	if changed {
		if !strings.HasPrefix(source, entry.source) {
			entry.stream = markdownStream{}
		}
		cost := c.cost()
		c.parser.availableBytes = max(0, markdownMemoryLimit-cost.bytes)
		entry.stream.advance(&c.parser, source, final, max(0, markdownNodeLimit-cost.nodes))
		entry.source = source
		entry.final = final
	}
	if !changed && entry.layout.failure {
		return markdownLayoutRows(entry.layout, source, width)
	}
	if changed || entry.width != width || entry.color != c.color {
		entry.layout = markdownLayout{}
		available := (markdownMemoryLimit - c.cost().bytes) / 2
		if available <= 0 {
			entry.layout = markdownLayout{failure: true}
		} else {
			entry.layout = entry.stream.layoutBudget(width, c.color, available, max(0, markdownNodeLimit-c.cost().nodes+entry.stream.cost().nodes))
		}
		entry.width = width
		entry.color = c.color
	}
	if cost := c.cost(); cost.nodes > markdownNodeLimit || cost.bytes > markdownMemoryLimit {
		entry.stream = markdownStream{}
		entry.layout = markdownLayout{failure: true}
	}
	return markdownLayoutRows(entry.layout, source, width)
}

// 主线和详情只读排版行。降级节选也保留源位置，不能用失败布局的行号反查。
func markdownLayoutRows(layout markdownLayout, source string, width int) []markdownRow {
	if !layout.failure {
		return layout.rows
	}
	if len(source) > 512 {
		source = source[:512]
		for !utf8.ValidString(source) {
			source = source[:len(source)-1]
		}
	}
	return markdownRawRows(source, width, "Markdown unavailable · display budget · Ctrl+O/r for raw text")
}

func (m *Model) prepareChatRows() {
	m.history.background = m.background.activity()
	m.history.prepareMarkdownView(m.widthOrDefault(), m.transcriptHeight(), m.planReview.open, m.state == stateStreaming, m.liveThinking())
}

func (model *transcriptState) prepareMarkdownView(screenWidth, viewportHeight int, planOpen, streaming bool, live *reasoningPreview) {
	if model.holdScreen(viewportHeight) {
		return
	}
	previousBytes := cap(model.markdown.lines)*16 + cap(model.reading.anchors)*int(unsafe.Sizeof(transcriptAnchor{}))
	for _, line := range model.markdown.lines {
		previousBytes += len(line)
	}
	model.markdown.lines = nil
	model.markdown.externalBytes = cap(model.main.handoff) * int(unsafe.Sizeof(transcriptHandoffRow{}))
	for _, row := range model.main.handoff {
		model.markdown.externalBytes += len(row.text)
	}
	model.markdown.externalBytes += cap(model.browser.markdown.rows) * 24
	for _, row := range model.browser.markdown.rows {
		model.markdown.externalBytes += len(row.text)
	}
	baseExternal := model.markdown.externalBytes
	model.markdown.externalBytes += previousBytes
	messages := model.visibleTranscript()
	if page, ok := model.browser.cache.lookup(model.browser.bodyRange); ok && page.key.kind == transcriptBodyPage {
		for i := range messages {
			m := &messages[i]
			if m.cursor == page.key.cursor {
				m.text = page.body.Text
				m.more = false
				m.rangeText = true
				m.sourceStart = int(page.body.Offset)
				if page.body.NextOffset < page.body.TotalBytes {
					messages = messages[:i+1]
				}
				if page.body.Offset > 0 {
					messages = messages[i:]
				}
				break
			}
		}
	}
	if model.main.handoff != nil {
		messages = model.transcript
	}
	// 先固定本窗口的四份派生文档，避免逐项 LRU 使长历史每帧全部重解析。
	selected := make(map[markdownViewKey]bool)
	if planOpen {
		selected[markdownViewKey{planReview: true}] = true
	}
	if model.detailOpen && model.browser.hasMarkdownDetail() {
		selected[markdownViewKey{cursor: model.browser.items[model.browser.selected].Cursor, reasoning: model.browser.items[model.browser.selected].temporary}] = true
	}
	keyFor := func(index int, message transcriptMessage) markdownViewKey {
		key := markdownViewKey{cursor: message.cursor}
		if !key.cursor.Valid() {
			key.local = message.local
			if key.local == 0 {
				key.generation = model.main.generation + 1
				key.local = uint64(index + 1)
			}
		}
		return key
	}
	// 只有可排版的完整回答参与选择。节选仍保留阅读位置和原文提示。
	candidates := make(map[markdownViewKey]bool)
	preferred := model.reading.anchor.key
	for i, message := range messages {
		if message.role != "Assistant" || message.activity != nil || message.excerpt || message.rangeText {
			continue
		}
		if _, complete := model.assistantBody(message); !complete {
			continue
		}
		key := keyFor(i, message)
		candidates[key] = false
		// 跟随时新回答可能还没有上一帧的可见行，优先于旧排版。
		if !model.reading.detached {
			preferred = key
		}
	}
	if _, ok := candidates[preferred]; ok {
		selected[preferred] = true
	}
	for _, anchor := range model.reading.visibleAnchors(viewportHeight) {
		if _, ok := candidates[anchor.key]; ok {
			candidates[anchor.key] = true
			if model.reading.detached && len(selected) < 4 {
				selected[anchor.key] = true
			}
		}
	}
	for _, entry := range model.markdown.entries {
		if candidates[entry.key] && len(selected) < 4 {
			selected[entry.key] = true
		}
	}
	// 可见回答刚补齐时还没有派生文档，先于屏外回答分配排版名额。
	for _, visible := range []bool{true, false} {
		for i := len(messages) - 1; i >= 0 && len(selected) < 4; i-- {
			key := keyFor(i, messages[i])
			if onScreen, ok := candidates[key]; ok && onScreen == visible {
				selected[key] = true
			}
		}
	}
	retained := model.markdown.entries[:0]
	for _, entry := range model.markdown.entries {
		if selected[entry.key] {
			retained = append(retained, entry)
		}
	}
	clear(model.markdown.entries[len(retained):])
	model.markdown.entries = retained
	// 每条助手消息独立准备；工具仍通过既有 presenter 处理。
	var lines []string
	var anchors []transcriptAnchor
	for _, row := range model.main.handoff {
		lines = append(lines, row.text)
		anchors = append(anchors, row.anchor)
	}
	color := model.markdown.color
	var regions []foldRegion
	emitThought := func(key foldKey, host markdownViewKey, label, body string, more bool) {
		host.thinking = true
		rows := model.folds.thought(key, label, body, more, screenWidth, color)
		regions = append(regions, foldRegion{key, len(lines), len(lines) + len(rows)})
		for i, line := range rows {
			lines = append(lines, line)
			anchors = append(anchors, transcriptAnchor{key: host, subline: i})
		}
	}
	for index := 0; index < len(messages); index++ {
		message := messages[index]
		if t := message.thinking; t != nil {
			emitThought(foldKey{cursor: t.Cursor}, keyFor(index, message), "Thought · "+reasoningSourceLabel(t.Source)+" · saved", t.Text, t.More)
		}
		if message.activity != nil {
			last := index
			if toolGroup(message) {
				for last+1 < len(messages) && messages[last+1].thinking == nil && toolGroup(messages[last+1]) && messages[last+1].prompt.Cursor == message.prompt.Cursor {
					last++
				}
			}
			key := foldKey{call: message.activity.InvocationID}
			if a := model.background; a != nil && a.Target.Invocation == key.call {
				messages[index].background = a
			}
			rows := model.folds.tools(key, messages[index:last+1], screenWidth, color)
			if screenWidth >= 24 && message.agentNumber != 0 && !hasToolResult(*message.activity) && !liveAgentPair(messages, index-1) && !liveAgentPair(messages, index) {
				rows = append(rows, styled(color, "2", "  Ctrl+O · Details"))
			}
			if screenWidth >= 24 && liveAgentPair(messages, index) {
				rows = append([]string{styled(color, "1", "2 agents") + "  " + styled(color, "2", "(Ctrl+O)")}, rows...)
			}
			if key.call != "" {
				regions = append(regions, foldRegion{key, len(lines), len(lines) + len(rows)})
			}
			for i, line := range rows {
				if i == 0 && toolGroup(message) {
					suffix := ""
					if index == 0 && model.main.older {
						suffix += " · ↑ more"
					}
					if last == len(messages)-1 && model.main.newer {
						suffix += " · ↓ more"
					}
					if suffix != "" {
						line = truncateRunes(line, screenWidth-ansi.StringWidth(suffix)) + truncateRunes(suffix, screenWidth)
					}
				}
				lines = append(lines, line)
				anchors = append(anchors, transcriptAnchor{key: keyFor(index, message), through: messages[last].cursor, invocation: message.activity.InvocationID, subline: i})
			}
			index = last
			continue
		}
		style := styleMessage(message, screenWidth, color)
		width := max(1, screenWidth-len(style.indent))
		if message.role != "Assistant" || message.rangeText {
			key := keyFor(index, message)
			firstLine := true
			raw := message.text
			if message.role != "Assistant" && message.role != "User" {
				raw = message.role + ": " + raw
			}
			emit := func(offset int, s string) {
				if len(anchors) > 0 && anchors[len(anchors)-1].key == key {
					anchors[len(anchors)-1].end = message.sourceStart + offset
				}
				lines = append(lines, style.line(s, firstLine))
				firstLine = false
				anchors = append(anchors, transcriptAnchor{key: key, inputID: message.inputID, source: message.sourceStart + offset, end: message.sourceStart + len(raw)})
			}
			if message.rangeText || len(raw) > 4096 {
				anchor := model.reading.rawAnchor(key, message.sourceStart)
				limit := max(256, viewportHeight*4)
				rows, first, count := rawWindow(raw, width, len(raw)*6+1, limit+1, anchor, limit/2)
				if first > 0 && len(rows) > 0 {
					firstLine = false
				}
				end := len(raw)
				if first+len(rows) < count {
					end = rows[len(rows)-1].source
					rows = rows[:len(rows)-1]
				}

				for _, r := range rows {
					emit(r.source, r.text)
				}
				if len(rows) > 0 {
					anchors[len(anchors)-1].end = message.sourceStart + end
				}
			} else {
				walkMarkdownRaw(raw, width, func(int, int) bool { return true }, emit)
			}
			if message.more {
				lines = append(lines, truncateRunes("  … Ctrl+O for full text", screenWidth))
				anchors = append(anchors, transcriptAnchor{key: key, source: message.sourceStart + len(raw)})
			}
			continue
		}
		key := keyFor(index, message)
		model.markdown.lines = lines
		model.markdown.externalBytes = baseExternal + previousBytes + cap(anchors)*int(unsafe.Sizeof(transcriptAnchor{}))
		var body []markdownRow
		text, complete := model.assistantBody(message)
		if !complete || message.excerpt || !selected[key] {
			for i, entry := range model.markdown.entries {
				if entry.key == key {
					model.markdown.entries = append(model.markdown.entries[:i:i], model.markdown.entries[i+1:]...)
					break
				}
			}
			notice := "Text excerpt · Ctrl+O for full text"
			switch model.main.attempted[message.cursor] {
			case hydrationFailed:
				notice = "Body unavailable · Ctrl+O to retry"
			case hydrationPaged:
				notice = "Paged text excerpt · Ctrl+O for full text"
			case hydrationUnrequested, hydrationSinglePage:
				if message.more && model.browser.cache.full() {
					notice = "Text excerpt · display cache budget · Ctrl+O for full text"
				}
			}
			if complete && !selected[key] {
				notice = "Markdown collapsed · display budget · Ctrl+O for full text"
			}
			if message.excerpt {
				notice = "Streaming excerpt · Ctrl+O after commit"
			}
			excerpt := message.text
			if len(excerpt) > 512 && !message.excerpt {
				excerpt = excerpt[:512]
				for !utf8.ValidString(excerpt) {
					excerpt = excerpt[:len(excerpt)-1]
				}
			}
			if message.excerpt {
				remaining := markdownMemoryLimit - model.markdown.cost().bytes
				height := max(viewportHeight, (remaining-6*len(excerpt))/192)
				anchor := model.reading.rawAnchor(key, message.sourceStart)
				var first int
				body, first, _ = rawWindow(excerpt, width, len(excerpt)*6+1, height, anchor, height/2)
				if first > 0 {
					notice = "Streaming excerpt · display budget · Ctrl+O after commit"
				}
				body = append([]markdownRow{{text: notice}}, body...)
			} else {
				body = markdownRawRows(excerpt, width, notice)
				if complete && !selected[key] && len(body) <= 4 && excerpt == text {
					body = body[1:]
				} else if complete && !selected[key] && len(body) > 4 {
					body = body[:4]
				}
			}
		} else {
			body = model.markdown.prepare(key, text, width, !streaming || message.cursor.Valid() || index != len(messages)-1)
		}
		// 派生行已就绪，组合前另行预留主线字符串、锚点及两个数组可能增长的容量。
		rowCount := len(body) + 1
		projection := rowCount*len(style.indent) + len(style.first) + 16
		if len(lines)+rowCount > cap(lines) {
			projection += max(2*cap(lines), len(lines)+rowCount) * 16
		}
		if len(anchors)+rowCount > cap(anchors) {
			projection += max(2*cap(anchors), len(anchors)+rowCount) * int(unsafe.Sizeof(transcriptAnchor{}))
		}
		for _, row := range body {
			projection += len(row.text)
		}
		if projection > markdownMemoryLimit-model.markdown.cost().bytes && len(body) > 2 {
			body = []markdownRow{{text: "Display budget · Ctrl+O for text"}, body[1]}
		}
		if message.unfinished {
			lines = append(lines, "● Assistant (unfinished)")
			anchors = append(anchors, transcriptAnchor{key: key, source: message.sourceStart})
		}
		for i, row := range body {
			if i > 0 {
				anchors[len(anchors)-1].end = message.sourceStart + row.source
			}
			lines = append(lines, style.line(row.text, i == 0))
			anchors = append(anchors, transcriptAnchor{key: key, source: message.sourceStart + row.source, end: message.sourceStart + len(text), subline: i})
		}
	}
	if p := live; p != nil {
		emitThought(foldKey{temp: p.key}, markdownViewKey{reasoning: p.key}, model.reasoning.status+" · "+reasoningSourceLabel(p.source), p.text, p.offset > 0)
	}
	model.folds.install(regions, model.main.handoff == nil && !model.main.awaitingProjection && model.main.request == nil)
	model.markdown.lines = lines
	model.markdown.externalBytes = baseExternal + cap(anchors)*int(unsafe.Sizeof(transcriptAnchor{}))
	if model.main.handoff != nil && model.reading.detached {
		model.reading.anchors = anchors
		model.reading.scroll = 0
	} else {
		model.reading.restore(anchors)
	}
	model.protectVisibleBodies(viewportHeight)
}

// 阅读位置可以落在任意消息上，正文保护只适用于主线能直接使用的回答。
func (model *transcriptState) protectVisibleBodies(viewportHeight int) {
	model.browser.anchorCursor = protocol.TranscriptCursor{}
	model.browser.visibleCursors = nil
	visible := model.reading.visibleAnchors(viewportHeight)
	for _, item := range model.main.items {
		if !item.needsBody() || model.main.attempted[item.cursor] == hydrationPaged {
			continue
		}
		if item.cursor == model.reading.anchor.key.cursor {
			model.browser.anchorCursor = item.cursor
		}
		if slices.ContainsFunc(visible, func(a transcriptAnchor) bool { return a.key.cursor == item.cursor }) {
			model.browser.visibleCursors = append(model.browser.visibleCursors, item.cursor)
		}
	}
}

// WithMarkdownColor 由宿主显式注入样式选择，不读取环境或探测终端。
func (model Model) WithMarkdownColor(enabled bool) Model {
	model.history.markdown.color = enabled
	model.prepareChatRows()
	return model
}

func markdownRawRows(source string, width int, notice string) []markdownRow {
	renderer := markdownRenderer{width: max(1, width), limit: markdownMemoryLimit}
	renderer.add(source, 0, "")
	renderer.flush("")
	rows := renderer.layout.rows
	if notice != "" {
		rows = append([]markdownRow{{text: notice}}, rows...)
	}
	if renderer.layout.failure {
		rows = append(rows, markdownRow{text: "Display excerpt · resize or open raw text"})
	}
	return rows
}
