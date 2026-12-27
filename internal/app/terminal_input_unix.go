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

// Bubble Tea 将不足 256 字节的读取当成事件边界。预留报告尾部空间，
// 只短暂等待未闭合的前缀，完整粘贴仍由原解析器消费，取消读者仍持有文件描述符。
func (r *terminalReader) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	n, err := r.File.Read(dst[:max(1, len(dst)-48)])
	if err != nil || n == 0 {
		return n, err
	}
	deadline := time.Now().Add(45 * time.Millisecond)
	for n < len(dst) && partialReport(dst[:n]) {
		timeout := time.Until(deadline).Milliseconds()
		if timeout <= 0 {
			break
		}
		ready, pollErr := unix.Poll([]unix.PollFd{{Fd: int32(r.Fd()), Events: unix.POLLIN}}, int(timeout))
		if pollErr != nil || ready != 1 {
			break
		}
		k, readErr := r.File.Read(dst[n : n+1])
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
