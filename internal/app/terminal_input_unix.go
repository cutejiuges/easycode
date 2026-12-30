//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package app

import (
	"bytes"
	"io"
	"os"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"
)

type terminalReader struct{ *os.File }

func terminalInput(input io.Reader, output io.Writer) (io.Reader, bool) {
	in, ok := input.(*os.File)
	out, tty := output.(term.File)
	if !ok || !tty || os.Getenv("TERM") == "dumb" || !term.IsTerminal(in.Fd()) || !term.IsTerminal(out.Fd()) {
		return input, false
	}
	return &terminalReader{in}, true
}

// Bubble Tea 只识别位于本次读取末尾的焦点报告。每步最多取一份报告的长度，
// 遇到未闭合前缀逐字节补齐。后续键留在原描述符，取消读者仍可轮询，粘贴由原解析器消费。
func (r *terminalReader) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	const focusSize = len("\x1b[O")
	limit := max(1, len(dst)-48)
	step := min(focusSize, limit)
	n, err := r.File.Read(dst[:step])
	if err != nil || n == 0 || n < step && !partialReport(dst[:n]) {
		return n, err
	}
	deadline := time.Now().Add(45 * time.Millisecond)
	for n < len(dst) {
		if bytes.HasSuffix(dst[:n], []byte("\x1b[O")) || bytes.HasSuffix(dst[:n], []byte("\x1b[I")) {
			break
		}
		// 完整键只合并描述符内已有的字节，沿用 45 毫秒上限等待分片。
		timeout := 0
		if partialReport(dst[:n]) {
			timeout = int(time.Until(deadline).Milliseconds())
			if timeout <= 0 {
				break
			}
			step = 1
		} else {
			if n >= limit {
				break
			}
			step = min(focusSize, limit-n)
		}
		ready, pollErr := unix.Poll([]unix.PollFd{{Fd: int32(r.Fd()), Events: unix.POLLIN}}, timeout)
		if pollErr != nil || ready != 1 {
			break
		}
		k, readErr := r.File.Read(dst[n : n+step])
		n += k
		if readErr != nil || k == 0 {
			break
		}
	}
	return n, nil
}

func partialReport(data []byte) bool {
	if i := bytes.LastIndexByte(data, 27); i >= 0 {
		tail := data[i:]
		if len(tail) == 1 || string(tail) == "\x1b[" {
			return true
		}
		if bytes.HasPrefix(tail, []byte("\x1b[M")) {
			return len(tail) < 6
		}
		if bytes.HasPrefix(tail, []byte("\x1b[<")) && len(tail) < 40 {
			for _, b := range tail[3:] {
				if b != ';' && (b < '0' || b > '9') {
					return false
				}
			}
			return true
		}
		if len(tail) < 6 && bytes.HasPrefix([]byte("\x1b[200~"), tail) {
			return true
		}
	}
	for i := len(data) - 1; i >= 0 && i >= len(data)-utf8.UTFMax; i-- {
		if utf8.RuneStart(data[i]) {
			return !utf8.FullRune(data[i:])
		}
	}
	return false
}
