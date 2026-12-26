//go:build darwin || linux

package config

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// 打开本身可能永久阻塞，子进程没有写端，超时仅用于回收失效实现。
func TestConfigFIFOWithoutWriter(t *testing.T) {
	const peer = "EASYCODE_TEST_FIFO_PATH"
	if path := os.Getenv(peer); path != "" {
		_, err := Load(Selection{Path: path})
		report, diagnostic := Inspect(Selection{Path: path})
		if err == nil || !strings.Contains(err.Error(), "regular file") || diagnostic == nil || err.Error() != diagnostic.Error() || report.Stage != CheckFile {
			t.Fatal(err, diagnostic, report)
		}
		return
	}
	path := filepath.Join(t.TempDir(), "pipe")
	if err := unix.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestConfigFIFOWithoutWriter$")
	cmd.Env = append(os.Environ(), peer+"="+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
