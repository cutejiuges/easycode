//go:build darwin || linux

package builtin

import (
	"os"
	"path/filepath"
	"testing"

	"easycode/internal/domain"
)

// 每次都先读到稳定内容，再替换路径，单靠原描述符的前后检查无法察觉这类变更。
func TestGitDiskSampleRebindsParentAndFile(t *testing.T) {
	root := t.TempDir()
	workspace := openFixtureWorkspace(t, root)
	defer workspace.Close()
	dir := filepath.Join(root, "dir")
	path := filepath.Join(dir, "file")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	writeBuiltinFixture(t, path, []byte("old"), 0600)
	other := filepath.Join(root, "other")
	writeBuiltinFixture(t, other, []byte("new"), 0600)
	check := func(replace func() error) {
		t.Helper()
		var sample gitDiskSample
		if text, notice, err := sample.read(t.Context(), workspace, "dir/file"); err != nil || notice != "" || len(text) != 3 {
			t.Fatal("unexpected read", err, notice)
		}
		if err := replace(); err != nil {
			t.Fatal(err)
		}
		if err := sample.confirm(t.Context(), workspace, "dir/file"); err != domain.GitFileChanged {
			t.Fatal("stale content survived replacement", err)
		}
	}
	check(func() error { return os.Rename(other, path) })
	check(func() error {
		if err := os.Rename(path, other); err != nil {
			return err
		}
		return os.Symlink(other, path)
	})
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(other, path); err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(root, "replacement")
	if err := os.Mkdir(replacement, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(other, filepath.Join(replacement, "file")); err != nil {
		t.Fatal(err)
	}
	check(func() error {
		if err := os.Rename(dir, filepath.Join(root, "held")); err != nil {
			return err
		}
		return os.Rename(replacement, dir)
	})
}
