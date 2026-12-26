package tui

import tea "github.com/charmbracelet/bubbletea"

// 先按当前尺寸收紧原锚点，使读到末尾或扩宽终端后仍可立即向上滚动。
func scrollLines(key tea.KeyType, scroll, count, height int) int {
	height = max(1, height)
	last := max(0, count-height)
	scroll = min(scroll, last)
	switch key {
	case tea.KeyUp:
		scroll--
	case tea.KeyDown:
		scroll++
	case tea.KeyPgUp:
		scroll -= height
	case tea.KeyPgDown:
		scroll += height
	}
	return min(last, max(0, scroll))
}

// visibleLines 返回滚动区域内的可见行，固定选项与提示由调用者另行渲染。
func visibleLines(lines []string, scroll, height int) []string {
	scroll = min(max(0, scroll), max(0, len(lines)-height))
	return lines[scroll:min(len(lines), scroll+height)]
}
