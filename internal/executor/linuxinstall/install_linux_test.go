//go:build linux && (amd64 || arm64) && linux_sandbox

package linuxinstall

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"easycode/internal/executor/linuxfs"
)

// 与真实的普通用户和安装文件系统联合验证，临时家目录不能设在允许其他账号写入的 /tmp 下。
func TestPublishUserProgram(t *testing.T) {
	base, err := os.UserHomeDir()
	if err != nil || !OrdinaryCaller() {
		t.Fatal("requires an ordinary account", err)
	}
	home, err := os.MkdirTemp(base, ".easycode-install-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	fds := func() int {
		entries, e := os.ReadDir("/proc/self/fd")
		if e != nil {
			t.Fatal(e)
		}
		return len(entries)
	}
	name := home + layout
	bin := filepath.Dir(name)
	src, err := os.Open("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	ctx := t.Context()
	run := func(sync func(*os.File) error) Result { return publish(ctx, src, home, sync) }
	files := func() int {
		entries, e := os.ReadDir(bin)
		if e != nil {
			t.Fatal(e)
		}
		return len(entries)
	}
	before := fds()
	if run(func(*os.File) error { return os.ErrInvalid }) != Refused || files() != 0 {
		t.Fatal("published unsynced file")
	}
	cancelled, cancel := context.WithCancel(ctx)
	if publish(cancelled, src, home, func(f *os.File) error { cancel(); return f.Sync() }) != Refused || files() != 0 {
		t.Fatal("published after cancellation")
	}
	if run(func(f *os.File) error {
		if e := os.Rename(bin, bin+".old"); e != nil {
			return e
		}
		return os.Mkdir(bin, 0700)
	}) != Refused || files() != 0 {
		t.Fatal("accepted replacement directory")
	}
	if run(func(f *os.File) error {
		if f.Name() == bin {
			return os.ErrInvalid
		}
		return f.Sync()
	}) != Unknown || files() != 1 {
		t.Fatal("lost possibly committed file")
	}
	if run((*os.File).Sync) != Occupied {
		t.Fatal("overwrote different file")
	}
	if fds() != before {
		t.Fatal("leaked installation descriptors")
	}
	image, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	table, err := linuxfs.ReadMounts("self")
	if err != nil {
		t.Fatal(err)
	}
	verify := func(path string) bool {
		dir, e := OpenUserProgram(path, image, table)
		if e != nil {
			return false
		}
		dir.Close()
		return true
	}
	if !verify(name) || verify(name+".other") || publish(ctx, image, home, (*os.File).Sync) != AlreadyInstalled {
		t.Fatal("incorrect installation identity")
	}
	if os.Chmod(bin, 0777) != nil || verify(name) || os.Chmod(bin, 0700) != nil {
		t.Fatal("unsafe ancestor accepted")
	}
	if os.Link(name, home+"/link") != nil || verify(name) || os.Remove(home+"/link") != nil {
		t.Fatal("multiple links accepted")
	}
	if os.Rename(bin, bin+".moved") != nil || os.Symlink(bin+".moved", bin) != nil || verify(name) || run((*os.File).Sync) != Refused {
		t.Fatal("followed directory symlink")
	}
	if os.Remove(bin) != nil {
		t.Fatal("remove test link")
	}
	results := make(chan Result, 2)
	for range 2 {
		go func() { results <- run((*os.File).Sync) }()
	}
	a, b := <-results, <-results
	if !(a == Installed && b == Occupied || a == Occupied && b == Installed) || files() != 1 || verify(name) {
		t.Fatal("expected a single publisher", a, b)
	}
}
