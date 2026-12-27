//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package app

import "io"

// 未验证报告与取消读者的平台保留键盘输入和可见插入点。
func terminalInput(input io.Reader, _ io.Writer) (io.Reader, bool) { return input, false }
