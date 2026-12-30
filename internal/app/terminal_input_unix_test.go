//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package app

import (
	"io"
	"os"
	"testing"
)

// 同一次写入模拟终端把失焦与回车合并。报告后的键必须留给下一轮读取。
func TestTerminalFocusBeforeEnter(t *testing.T) {
	in, out, err := os.Pipe()
	requireNoError(t, err)
	defer in.Close()
	_, err = io.WriteString(out, "\x1b[O\r\x1b[I\x1b[C\r")
	requireNoError(t, out.Close())
	requireNoError(t, err)
	reader := &terminalReader{in}
	var buf [256]byte
	for _, want := range []string{"\x1b[O", "\r\x1b[I", "\x1b[C\r"} {
		n, err := reader.Read(buf[:])
		requireNoError(t, err)
		if got := string(buf[:n]); got != want {
			t.Fatalf("read %q, want %q", got, want)
		}
	}
}
