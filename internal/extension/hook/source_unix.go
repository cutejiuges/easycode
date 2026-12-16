//go:build darwin || linux

package hook

import (
	"golang.org/x/sys/unix"
	"os"
)

// privateSource 不能确认实际用户独占时仅关闭委托资格。
func privateSource(f *os.File) bool {
	var s unix.Stat_t
	return unix.Fstat(int(f.Fd()), &s) == nil && s.Nlink == 1 && uint64(s.Uid) == uint64(os.Geteuid())
}
