//go:build darwin || linux

package mcp

import (
	"golang.org/x/sys/unix"
	"os"
)

func validConfigFile(f *os.File, private bool) bool {
	var st unix.Stat_t
	if unix.Fstat(int(f.Fd()), &st) != nil {
		return false
	}
	return st.Mode&unix.S_IFMT == unix.S_IFREG && int(st.Uid) == os.Geteuid() && st.Nlink == 1 &&
		st.Mode&0022 == 0 && (!private || st.Mode&0077 == 0)
}
