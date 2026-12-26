package tui

import (
	"bytes"
	"io"
	"strconv"
	"sync/atomic"
)

// Bubble Tea 会把一次刷新间隔内的多次 View 合并成最后一帧。确认只认终端
// 实际写完的页。内部 APC 标记不占列宽，写终端之前剥离，不解析可见文案。
const (
	modelPagePrefix = "\x1b_easycode:model:"
	modelPageEnd    = "\x1b\\"
)

// modelPresentation 的序号只由 Update 推进，输出边界只登记已完成的写入。
type modelPresentation struct {
	page  uint64
	shown *atomic.Uint64
}

func (p modelPresentation) stamp() string {
	// 标记位于首行。渲染器高度不足时从顶部裁行，缺少首行的帧无法解锁。
	return modelPagePrefix + strconv.FormatUint(p.page, 10) + modelPageEnd
}

type modelPageWriter struct {
	target io.Writer
	shown  *atomic.Uint64
}

// ModelPageOutput 对接当前会话选择器的唯一终端输出。
func (m StartupModel) ModelPageOutput(target io.Writer) io.Writer {
	return modelPageWriter{target: target, shown: m.presentation.shown}
}

func (w modelPageWriter) Write(p []byte) (int, error) {
	before, tagged, found := bytes.Cut(p, []byte(modelPagePrefix))
	if !found {
		return w.target.Write(p)
	}
	digits, after, complete := bytes.Cut(tagged, []byte(modelPageEnd))
	page, err := strconv.ParseUint(string(digits), 10, 64)
	if !complete || err != nil || page == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	frame := append(before[:len(before):len(before)], after...)
	n, err := w.target.Write(frame)
	if err != nil || n != len(frame) {
		return n, err
	}
	w.shown.Store(page)
	return len(p), nil
}
