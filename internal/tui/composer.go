package tui

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"easycode/internal/protocol"
)

// composer 的布局和历史切片发布后不可变，值复制即为独立的编辑快照。
type composer struct {
	revision      uint64
	text          string
	cursor        int
	preferred     int
	top           int
	width, height int
	layout        *composerLayout
	history       composerHistory
	rewind        recalledDraft
}

func newComposer() composer {
	c := composer{preferred: -1, width: 80, height: 24}
	c.relayout()
	return c
}

func normalizeComposerText(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

func (c *composer) replace(start, end int, inserted string) error {
	inserted = normalizeComposerText(inserted)
	if !utf8.ValidString(inserted) {
		return fmt.Errorf("input is not valid UTF-8")
	}
	if len(c.text)-(end-start)+len(inserted) > protocol.MaxInputBytes {
		return fmt.Errorf("input exceeds %d bytes", protocol.MaxInputBytes)
	}
	if start == end && inserted == "" {
		return nil
	}
	c.revision++
	changed := c.text[start:end] != inserted
	c.text = c.text[:start] + inserted + c.text[end:]
	if changed {
		c.rewind.edited(c.text)
	}
	c.cursor = start + len(inserted)
	c.preferred = -1
	c.history.endNavigation()
	c.relayout()
	// 插入的组合字符可与相邻字素合并，向右归位到新的合法边界。
	index := sort.Search(len(c.layout.points), func(i int) bool { return int(c.layout.points[i].offset) >= c.cursor })
	c.cursor = int(c.layout.points[index].offset)
	c.reveal()
	return nil
}

func (c *composer) resize(width, height int) {
	c.width, c.height = max(1, width), max(1, height)
	c.preferred = -1
	c.relayout()
}

func (c *composer) relayout() {
	width := max(1, c.width-3)
	if c.layout == nil || c.layout.source != c.text || c.layout.width != width {
		c.layout = buildComposerLayout(c.text, width)
	}
	c.reveal()
}

func (c composer) pointIndex() int {
	return sort.Search(len(c.layout.points), func(i int) bool { return int(c.layout.points[i].offset) >= c.cursor })
}

func (c composer) rowIndex() int {
	point := c.pointIndex()
	return sort.Search(len(c.layout.rows), func(i int) bool { return c.layout.rows[i].last > point })
}

func (c composer) visibleRows() int { return min(8, max(1, c.height-4)) }

func (c *composer) reveal() {
	c.revealRows(c.visibleRows())
}
func (c *composer) revealRows(rows int) {
	row := c.rowIndex()
	c.top = min(c.top, row)
	c.top = max(c.top, row-rows+1)
	c.top = max(0, min(c.top, len(c.layout.rows)-rows))
}

func (c *composer) moveTo(offset int) {
	c.cursor = offset
	c.preferred = -1
	c.reveal()
}

func (c *composer) horizontal(delta int) {
	index := min(max(0, c.pointIndex()+delta), len(c.layout.points)-1)
	c.moveTo(int(c.layout.points[index].offset))
}

func (c *composer) vertical(delta int) {
	row := c.rowIndex()
	target := row + delta
	if target < 0 || target >= len(c.layout.rows) {
		c.recall(delta)
		return
	}
	if c.preferred < 0 {
		c.preferred = int(c.layout.points[c.pointIndex()].column)
	}
	line := c.layout.rows[target]
	index := line.first
	for index+1 < line.last && int(c.layout.points[index+1].column) <= c.preferred {
		index++
	}
	c.cursor = int(c.layout.points[index].offset)
	c.reveal()
}

func (c *composer) erase(backward bool) error {
	index := c.pointIndex()
	if backward {
		if index == 0 {
			return nil
		}
		return c.replace(int(c.layout.points[index-1].offset), c.cursor, "")
	}
	if index+1 == len(c.layout.points) {
		return nil
	}
	return c.replace(c.cursor, int(c.layout.points[index+1].offset), "")
}

func (c *composer) clear() {
	c.revision++
	c.text = ""
	c.cursor = 0
	c.top = 0
	c.preferred = -1
	c.rewind = recalledDraft{}
	c.history.endNavigation()
	c.relayout()
}

// restoreComposer 恢复草稿内容与光标，布局始终使用当前终端尺寸。
func (model *Model) restoreComposer(draft composer) {
	model.editor.restore(draft, model.widthOrDefault(), model.heightOrDefault())
	model.effort.clearFeedback()
}

func (model *editorState) restore(draft composer, width, height int) {
	model.search = promptSearch{}
	model.composer = draft
	if draft.width != width || draft.height != height {
		model.composer.resize(width, height)
	}
	// 编辑序号属于各自的草稿快照，恢复不能复用另一快照的解析缓存。
	model.completion.parsed = false
	model.cancelFileSession()
	model.files.valid = false
	model.files.parsed = false
}

// editorState 持有草稿、召回意图和互斥的历史搜索与补全状态。
type editorState struct {
	search       promptSearch
	completion   completionState
	files        fileCompletionState
	recalledSend rewindChoice
	composer     composer
}
