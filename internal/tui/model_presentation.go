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
	target   io.Writer
	shown    *atomic.Uint64
	exchange *terminalExchange
	parked   int
}

// ModelPageOutput 对接当前会话选择器的唯一终端输出。
func (m StartupModel) ModelPageOutput(target io.Writer) io.Writer {
	return &modelPageWriter{target: target, shown: m.presentation.shown, exchange: m.terminal.exchange}
}

func peelStamp(p []byte, prefix string) ([]byte, uint64, error) {
	before, tagged, found := bytes.Cut(p, []byte(prefix))
	if !found {
		return p, 0, nil
	}
	digits, after, complete := bytes.Cut(tagged, []byte(modelPageEnd))
	serial, err := strconv.ParseUint(string(digits), 10, 64)
	if !complete || err != nil || serial == 0 || bytes.Contains(after, []byte("\x1b_easycode:")) {
		return nil, 0, io.ErrUnexpectedEOF
	}
	return append(before[:len(before):len(before)], after...), serial, nil
}

// 模式开关和光标显示控制不参与绘制。清行、退出和弹层要先还原末行基准。
func (w *modelPageWriter) Write(p []byte) (int, error) {
	if bytes.HasPrefix(p, []byte("\x1b[?")) && !bytes.ContainsAny(p, "\r\n") && !bytes.Contains(p, []byte("\x1b_")) {
		return w.writeAll(p, len(p))
	}
	data, page, err := peelStamp(p, modelPagePrefix)
	if err != nil {
		return w.failed(err)
	}
	data, serial, err := peelStamp(data, chatFramePrefix)
	if err != nil || bytes.Contains(data, []byte("\x1b_easycode")) {
		return w.failed(io.ErrUnexpectedEOF)
	}
	var frame *terminalFrame
	if w.exchange != nil {
		frame = w.exchange.planned.Load()
		if frame == nil || serial < frame.stableSince || serial > frame.serial || serial == 0 {
			frame = nil
		} else if frame.serial != serial {
			painted := *frame
			painted.serial = serial
			frame = &painted
		}
	}
	if w.parked > 0 {
		row := w.parked
		if frame != nil && row != frame.height {
			row = 1
		}
		data = append([]byte("\x1b[?25l\x1b["+strconv.Itoa(row)+";1H"), data...)
		w.parked = 0
	}
	if frame != nil && frame.caret {
		data = append(data[:len(data):len(data)], "\x1b["+strconv.Itoa(frame.y+1)+";"+strconv.Itoa(frame.x+1)+"H\x1b[?25h"...)
		w.parked = frame.height
	}
	n, err := w.writeAll(data, len(p))
	if err != nil {
		return n, err
	}
	if frame != nil && frame.agentNotice != nil {
		frame.agentNotice.painted.Store(true)
	}
	if page > 0 {
		w.shown.Store(page)
	}
	if w.exchange != nil {
		w.exchange.shown.Store(frame)
	}
	return n, nil
}

func (w *modelPageWriter) failed(err error) (int, error) {
	if w.exchange != nil {
		w.exchange.shown.Store(nil)
	}
	w.shown.Store(0)
	return 0, err
}

func (w *modelPageWriter) writeAll(data []byte, original int) (int, error) {
	n, err := w.target.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return w.failed(err)
	}
	return original, nil
}
