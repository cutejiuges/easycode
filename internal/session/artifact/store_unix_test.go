//go:build darwin || linux

package artifact

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func testLayout(t *testing.T) (*Layout, string) {
	t.Helper()
	_, w, s := layoutDirectories(t)
	l, err := OpenLayout(context.Background(), s, w, []string{w}, []string{w})
	requireOK(t, err)
	t.Cleanup(func() { _ = l.Close() })
	return l, filepath.Join(s, "artifacts")
}

func openTestStore(t *testing.T, l *Layout, thread domain.ThreadID) *Store {
	t.Helper()
	store, err := Open(t.Context(), l, thread)
	requireOK(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func testStore(t *testing.T) (*Store, string) {
	l, root := testLayout(t)
	return openTestStore(t, l, "018f1d8a-7b5c-7def-8123-456789abcdef"), root
}

func quotaStores(t *testing.T) (*Store, *Store, string) {
	l, root := testLayout(t)
	return openTestStore(t, l, "018f1d8a-7b5c-7def-8123-456789abcdee"), openTestStore(t, l, "018f1d8a-7b5c-7def-8123-456789abcdef"), root
}

func TestSharedRootInitialization(t *testing.T) {
	l, _ := testLayout(t)
	var first *Store
	second, err := openStore(t.Context(), l, "018f1d8a-7b5c-7def-8123-456789abcdef", func(parent *os.File) error {
		// 后建者已观察到缺失，先让另一线程完成真实创建。
		first = openTestStore(t, l, "018f1d8a-7b5c-7def-8123-456789abcdee")
		err := createArtifactRoot(parent)
		if err != unix.EEXIST {
			t.Fatalf("missed creation conflict: %v", err)
		}
		return err
	}, syncArtifactDirectory)
	requireOK(t, err)
	defer second.Close()
	if first == nil || !sameDirectory(first.root, second.root) || sameDirectory(first.thread, second.thread) {
		t.Fatal("expected one shared root and separate thread directories")
	}
	requireOK(t, first.Close())
	requireOK(t, startCapture(t, second).Close())

	// 首次打开就可见的根也可能尚未同步。
	rejected, err := openStore(t.Context(), l, first.threadID, createArtifactRoot, func(parent *os.File) error {
		if parent != l.storage {
			t.Fatal("wrong sync target")
		}
		return unix.EIO
	})
	if rejected != nil || !errors.Is(err, unix.EIO) {
		t.Fatal("accepted a visible root without confirming its parent", err)
	}
}

func TestInterruptedPreparation(t *testing.T) {
	a, b, root := quotaStores(t)
	id, _ := tool.GenerateInvocationID()
	dir := filepath.Join(root, string(a.threadID), string(id))
	requireOK(t, os.Mkdir(dir, 0700))
	item := filepath.Join(dir, "reservation.pending")
	check := func(want error) {
		t.Helper()
		next, _ := tool.GenerateInvocationID()
		c, err := b.StartText(t.Context(), next, tool.CapabilityGrep)
		requireOK(t, c.Close())
		if !errors.Is(err, want) {
			t.Errorf("admission: %v, want %v", err, want)
		}
	}
	check(nil)
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("empty invocation mutated", err)
	}
	if _, err := a.Start(t.Context(), id); !errors.Is(err, tool.ArtifactReadUnavailable) {
		t.Fatal("reused invocation", err)
	}
	for _, data := range []string{"", "{", searchReservation().wire, strings.TrimSuffix(mcpReservation().wire, "\n"), commandReservation().wire + "!"} {
		requireOK(t, os.WriteFile(item, []byte(data), 0600))
		if strings.HasSuffix(data, "!") {
			check(tool.ArtifactReadUnavailable)
		} else {
			check(nil)
		}
		if got, err := os.ReadFile(item); err != nil || string(got) != data {
			t.Fatal("preparation mutated", err)
		}
	}
	requireOK(t, os.Rename(item, filepath.Join(dir, "reservation")))
	check(tool.ArtifactReadUnavailable)
	requireOK(t, os.WriteFile(filepath.Join(dir, "reservation"), []byte(searchReservation().wire), 0600))
	check(nil)
	requireOK(t, os.WriteFile(item, nil, 0600))
	check(tool.ArtifactReadUnavailable)
	requireOK(t, os.Remove(filepath.Join(dir, "reservation")))
	lock, err := os.Open(item)
	requireOK(t, err)
	// 准备项排在读取上限之后，前两个输出已足以确认损坏。
	read := func(int) ([]string, error) {
		return []string{strings.Repeat("a", 32), strings.Repeat("b", 32)}, nil
	}
	if _, err := outputNames(read, reservationState{name: pendingName, file: lock}); err != tool.ArtifactReadCorrupt {
		t.Errorf("excess entries hid corrupt preparation: %v", err)
	}
	requireOK(t, unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB))
	check(tool.ArtifactReadUnavailable)
	requireOK(t, lock.Close())
	requireOK(t, a.Clean(t.Context(), nil))
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("unreferenced preparation not cleaned")
	}
}

func startCapture(t *testing.T, s *Store) *Capture {
	t.Helper()
	id, err := tool.GenerateInvocationID()
	requireOK(t, err)
	c, err := s.Start(context.Background(), id)
	requireOK(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

type failingCaptureFile struct {
	captureFile
	writeErr, syncErr error
	closes            *int
	short             bool
}

func (f failingCaptureFile) Write(data []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	if f.short {
		return f.captureFile.Write(data[:len(data)/2])
	}
	return f.captureFile.Write(data)
}
func (f failingCaptureFile) Close() error {
	err := f.captureFile.Close()
	if f.closes != nil {
		(*f.closes)++
		return io.ErrClosedPipe
	}
	return err
}

func (f failingCaptureFile) Sync() error {
	if f.syncErr != nil {
		return f.syncErr
	}
	return f.captureFile.Sync()
}

func TestReservationRollbackKeepsUnrelatedAllocationsAvailable(t *testing.T) {
	s, root := testStore(t)
	id, _ := tool.GenerateInvocationID()
	dir, err := openChildDirectory(s.thread, string(id), true)
	requireOK(t, err)
	c := &Capture{owner: s, invocation: id, directory: dir}
	defer c.Close()
	c.reservation, err = openObject(dir, "reservation", unix.O_RDWR|unix.O_CREAT|unix.O_EXCL)
	requireOK(t, err)
	if _, err := c.reservation.WriteString("{"); err != nil {
		t.Fatal(err)
	}
	requireOK(t, c.rollbackReservation(reservationName))
	if _, err := os.Stat(filepath.Join(root, string(s.threadID), string(id))); !os.IsNotExist(err) {
		t.Fatal("partial reservation still occupies the storage root", err)
	}
	startCapture(t, s)
	// 最后一次同步时预留丢失，不能打开任何数据流。
	id, _ = tool.GenerateInvocationID()
	invocation := filepath.Join(root, string(s.threadID), string(id))
	s.syncDirectory = func(f *os.File) error {
		if f == s.thread {
			requireOK(t, os.Remove(filepath.Join(invocation, "reservation")))
		}
		return f.Sync()
	}
	if capture, err := s.Start(t.Context(), id); !errors.Is(err, tool.ArtifactReadUnavailable) {
		_ = capture.Close()
		t.Fatal("capture accepted after reservation loss", err)
	}
	if entries, err := os.ReadDir(invocation); err != nil || len(entries) != 0 {
		t.Fatal("unreserved streams", entries, err)
	}
	// 已发布但尚未完成目录同步，创建者只能撤销仍属于自己的预留。
	id, _ = tool.GenerateInvocationID()
	dir, err = openChildDirectory(s.thread, string(id), true)
	requireOK(t, err)
	bad := &Capture{owner: s, invocation: id, directory: dir, publish: publishObject, syncDirectory: func(*os.File) error { return unix.EIO }}
	defer bad.Close()
	name, err := bad.reserve(commandReservation())
	if name != reservationName || err == nil {
		t.Fatal("unconfirmed reservation accepted")
	}
	path := filepath.Join(root, string(s.threadID), string(id), name)
	requireOK(t, os.Remove(path))
	requireOK(t, os.WriteFile(path, []byte("other"), 0600))
	if bad.rollbackReservation(name) == nil {
		t.Fatal("removed replacement")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "other" {
		t.Fatal("replacement changed")
	}
}

func TestCaptureFailureDoesNotStopDraining(t *testing.T) {
	for _, mode := range []string{"short", "write", "enospc", "sync"} {
		t.Run(mode, func(t *testing.T) {
			s, _ := testStore(t)
			c := startCapture(t, s)
			_, _ = c.WriteStdout([]byte("prefix"))
			f := failingCaptureFile{captureFile: c.stdout.file, short: mode == "short"}
			if mode == "write" {
				f.writeErr = io.ErrClosedPipe
			}
			if mode == "enospc" {
				f.writeErr = unix.ENOSPC
			}
			if mode == "sync" {
				f.syncErr = io.ErrClosedPipe
			}
			c.stdout.file = f
			for i := 0; i < 3; i++ {
				if n, err := c.WriteStdout([]byte("tail")); err != nil || n != 4 {
					t.Fatalf("pipe interrupted: %d %v", n, err)
				}
			}
			out, _ := c.Finish(true, true, true)
			if mode == "sync" {
				if out.Status() != tool.ArtifactUnavailable {
					t.Fatal("Sync failure published reference")
				}
			} else {
				if out.Status() != tool.ArtifactPartial || out.Reason() != "write_failed" {
					t.Fatal("write failure not reported")
				}
				d, _ := out.Descriptor()
				if d.ObservedBytes() != 18 {
					t.Fatal("lost drain count")
				}
			}
		})
	}
}

func TestCaptureCleanupSurvivesReturn(t *testing.T) {
	for _, mode := range []string{"sync", "inline", "abort", "published", "partial"} {
		t.Run(mode, func(t *testing.T) {
			s, root := testStore(t)
			c := startCapture(t, s)
			closes := 0
			f := failingCaptureFile{captureFile: c.stdout.file, closes: &closes}
			if mode == "sync" {
				f.syncErr = io.ErrClosedPipe
			}
			if mode == "partial" {
				f.short = true
			}
			if mode != "published" {
				c.stdout.file = f
			}
			_, _ = c.WriteStdout([]byte("data"))
			_, _ = c.WriteStderr([]byte("kept"))
			if mode != "abort" {
				out, other := c.Finish(true, true, mode != "inline")
				switch mode {
				case "sync", "partial":
					reason := map[string]string{"sync": "sync_failed", "partial": "storage_unavailable"}[mode]
					if out.Status() != tool.ArtifactUnavailable || out.Reason() != reason {
						t.Errorf("wrong saving decision: %v %s", out.Status(), out.Reason())
					}
				case "inline":
					if out.Status() != tool.ArtifactNotNeeded {
						t.Fatal("inline output required storage")
					}
				}
				if mode != "inline" && other.Status() != tool.ArtifactComplete {
					t.Fatal("lost other stream")
				}
			}
			if mode == "published" {
				_ = c.directory.Close()
			}
			err := c.Close()
			final := s.Close()
			if mode != "published" && closes != 1 {
				t.Errorf("data closed %d times", closes)
			}
			if (err == nil) != (mode == "partial") || c.Close() != err || final != err || s.Close() != final {
				t.Errorf("capture=%v store=%v", err, final)
			}
			if mode == "partial" || mode == "published" {
				data, err := os.ReadFile(filepath.Join(root, string(c.thread), string(c.invocation), string(c.stderr.id)))
				if err != nil || string(data) != "kept" {
					t.Fatal("published sibling was lost")
				}
			}
		})
	}
}

func TestDiscardFailureKeepsSavedPeer(t *testing.T) {
	for _, mode := range []string{"unlink", "replaced", "detached", "peer-permissions"} {
		s, root := testStore(t)
		c := startCapture(t, s)
		path := filepath.Join(root, string(c.thread), string(c.invocation), string(c.stdout.id)+".stage")
		wantAttempts, wantPeer := 1, tool.ArtifactComplete
		switch mode {
		case "replaced":
			requireOK(t, os.Rename(path, path+".moved"))
			requireOK(t, os.WriteFile(path, []byte("replacement"), 0600))
			wantAttempts = 0
		case "detached":
			requireOK(t, os.Rename(root, root+".moved"))
			c.publish = func(*os.File, string, string) error {
				t.Fatal("published into detached root")
				return nil
			}
			wantAttempts, wantPeer = 0, tool.ArtifactUnavailable
		case "peer-permissions":
			c.syncDirectory = func(dir *os.File) error {
				requireOK(t, dir.Sync())
				requireOK(t, os.Chmod(filepath.Join(filepath.Dir(path), string(c.stderr.id)), 0644))
				return nil
			}
			wantPeer = tool.ArtifactUnavailable
		}
		attempts := 0
		c.unlinkStage = func(int, string, int) error {
			attempts++
			return unix.EACCES
		}
		_, _ = c.WriteStderr([]byte("kept"))
		out, peer := c.Finish(true, true, true)
		if out.Status() != tool.ArtifactNotNeeded || peer.Status() != wantPeer {
			t.Fatalf("%s: unexpected saving decisions %s, %s", mode, out.Status(), peer.Status())
		}
		err, final := c.Close(), s.Close()
		if err != errArtifactClose || final != err || c.Close() != err || s.Close() != final || attempts != wantAttempts {
			t.Fatalf("%s: attempts=%d capture=%v store=%v", mode, attempts, err, final)
		}
		if mode == "replaced" {
			data, err := os.ReadFile(path)
			requireOK(t, err)
			if string(data) != "replacement" {
				t.Fatal("replacement changed")
			}
			_, err = os.Stat(path + ".moved")
			requireOK(t, err)
		}
	}
}

func TestCaptureRequiresEOFForCompleteStorage(t *testing.T) {
	for _, text := range []string{"", "prefix"} {
		s, _ := testStore(t)
		c := startCapture(t, s)
		_, _ = c.WriteStdout([]byte(text))
		out, stderr := c.Finish(false, true, true)
		if stderr.Status() != tool.ArtifactNotNeeded {
			t.Fatal("confirmed empty stream was not omitted")
		}
		if text == "" {
			if out.Status() != tool.ArtifactUnavailable {
				t.Fatal("unconfirmed empty stream claimed complete")
			}
			continue
		}
		d, ok := out.Descriptor()
		if !ok || out.Status() != tool.ArtifactPartial || d.Complete() || out.Reason() != "output_incomplete" {
			t.Fatal("unconfirmed prefix claimed complete")
		}
		input, _ := tool.NewReadArtifactInput(d.ID(), 0, 65536)
		page, err := s.Read(context.Background(), d, input)
		if err != nil || !page.EOF() || page.SourceComplete() || page.Text() != text {
			t.Fatal("stored EOF confused with source EOF")
		}
	}
}

func TestArtifactRejectsObjectSymlinksAndHardlinks(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			s, root := testStore(t)
			c := startCapture(t, s)
			_, _ = c.WriteStdout([]byte("abc"))
			out, _ := c.Finish(true, true, true)
			d, _ := out.Descriptor()
			_ = c.Close()
			path := filepath.Join(root, string(s.threadID), string(c.invocation), string(d.ID()))
			outside := filepath.Join(t.TempDir(), "outside")
			requireOK(t, os.WriteFile(outside, []byte("abc"), 0o600))
			if kind == "symlink" {
				requireOK(t, os.Remove(path))
				requireOK(t, os.Symlink(outside, path))
			} else {
				requireOK(t, os.Link(path, outside+"-alias"))
			}
			input, _ := tool.NewReadArtifactInput(d.ID(), 0, 3)
			s.rootBudget = 0
			next, _ := tool.GenerateInvocationID()
			if _, err := s.Start(t.Context(), next); !errors.Is(err, tool.ArtifactReadUnavailable) {
				t.Fatal("unsafe quota entry", err)
			}
			if p, err := s.Read(context.Background(), d, input); err == nil || p.Text() != "" {
				t.Fatal("unsafe object read")
			}
			body, err := os.ReadFile(outside)
			if err != nil || !strings.EqualFold(string(body), "abc") {
				t.Fatal("outside bytes changed")
			}
		})
	}
}

func TestQuotaBatchBoundary(t *testing.T) {
	for _, end := range []error{io.EOF, unix.EIO, context.Canceled} {
		ctx, cancel := context.WithCancel(t.Context())
		reads, visited := 0, ""
		read := func(n int) ([]string, error) {
			reads++
			if n <= 0 || reads > 2 {
				t.Fatal("unbounded quota scan")
			}
			if reads == 1 {
				return []string{"a"}, nil
			}
			if end == context.Canceled {
				cancel()
				return []string{"b"}, io.EOF
			}
			return []string{"b"}, end
		}
		err := walkQuotaNames(ctx, read, func(name string) error {
			visited += name
			return nil
		})
		cancel()
		if end == io.EOF {
			if err != nil || visited != "ab" {
				t.Fatal("lost final entry", visited, err)
			}
		} else if err != end || visited != "a" {
			t.Fatal("accepted incomplete batch", visited, err)
		}
		if end == context.Canceled {
			continue
		}
		// 唯一性复核不能漏掉短批后的第二个名称，也不能采纳读错前的部分结果。
		reads = 0
		names, err := invocationNames(read, 1)
		if end == io.EOF {
			if err != nil || len(names) != 2 || names[0] != "a" || names[1] != "b" {
				t.Fatal("lost excess entry", names, err)
			}
		} else if err != end || len(names) != 0 {
			t.Fatal("accepted partial invocation", names, err)
		}
	}
}

func TestQuotaCancellationWithinThread(t *testing.T) {
	s, _ := testStore(t)
	for range 2 {
		requireOK(t, startCapture(t, s).Close())
	}
	probe, err := openObject(s.root, "accounting", unix.O_RDWR)
	requireOK(t, err)
	defer probe.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	original := s.openQuota
	s.openQuota = func(dir *os.File, name string) (*os.File, error) {
		if ctx.Err() != nil || name != reservationName {
			t.Fatal("quota scan continued after cancellation")
		}
		cancel()
		if err := unix.Flock(int(probe.Fd()), unix.LOCK_EX|unix.LOCK_NB); !errors.Is(err, unix.EWOULDBLOCK) {
			t.Fatal("accounting lock released during probe", err)
		}
		return original(dir, name)
	}
	id, _ := tool.GenerateInvocationID()
	s.rootBudget = 0
	if capture, err := s.Start(ctx, id); capture != nil || err != context.Canceled {
		t.Fatal("quota hid cancellation", err)
	}
	requireOK(t, unix.Flock(int(probe.Fd()), unix.LOCK_EX|unix.LOCK_NB))
	requireOK(t, unix.Flock(int(probe.Fd()), unix.LOCK_UN))
	// 同一身份可成功接收一次，证明中断没有留下调用目录或耗尽下一轮游标。
	s.openQuota, s.rootBudget = original, tool.ArtifactRootBytes
	capture, err := s.Start(t.Context(), id)
	requireOK(t, err)
	requireOK(t, capture.Close())
}

func TestQuotaExcessBeforeStageRetry(t *testing.T) {
	a, b, root := quotaStores(t)
	id, _ := tool.GenerateInvocationID()
	c, err := a.StartText(t.Context(), id, tool.CapabilityGrep)
	requireOK(t, err)
	defer c.Close()
	extra := filepath.Join(root, string(a.threadID), string(id), "0123456789abcdef0123456789abcdef.stage")
	requireOK(t, os.WriteFile(extra, nil, 0600))
	// 单流预留出现两个独立暂存。无论枚举顺序如何，先尝试打开的那个都会消失。
	removed := false
	b.openQuota = func(dir *os.File, name string) (*os.File, error) {
		if !removed && strings.HasSuffix(name, ".stage") {
			requireOK(t, unix.Unlinkat(int(dir.Fd()), name, 0))
			removed = true
		}
		return openQuotaObject(dir, name)
	}
	next, _ := tool.GenerateInvocationID()
	capture, err := b.Start(t.Context(), next)
	requireOK(t, capture.Close())
	if err != tool.ArtifactReadUnavailable || removed {
		t.Fatal("stage retry hid an excess stream", err)
	}
}

func TestQuotaAtPublication(t *testing.T) {
	for _, mode := range []string{"release", "publish", "publish-tight", "discard"} {
		t.Run(mode, func(t *testing.T) {
			a, b, root := quotaStores(t)
			id, _ := tool.GenerateInvocationID()
			c, err := a.StartText(t.Context(), id, tool.CapabilityGrep)
			requireOK(t, err)
			defer c.Close()
			_ = c.WriteText("abc")
			original := b.openQuota
			finished := false
			b.openQuota = func(dir *os.File, name string) (*os.File, error) {
				if !finished && (mode == "release" && name == "reservation" || mode != "release" && strings.HasSuffix(name, ".stage")) {
					finished = true
					_ = c.WriteText("def")
					saving := c.Finish(true, mode != "discard")
					if saving.Status() == tool.ArtifactUnavailable || c.Close() != nil {
						t.Fatal("producer failed", saving.Status())
					}
				}
				return original(dir, name)
			}
			probe := func(s *Store, want error) {
				t.Helper()
				next, _ := tool.GenerateInvocationID()
				capture, err := s.Start(t.Context(), next)
				requireOK(t, capture.Close())
				if !errors.Is(err, want) {
					t.Errorf("quota admission: got %v want %v", err, want)
				}
			}
			b.threadBudget = tool.ArtifactInvocationBytes
			b.rootBudget = tool.ArtifactInvocationBytes + tool.ArtifactStreamBytes
			switch mode {
			case "release":
				b.rootBudget = tool.ArtifactInvocationBytes + 3
				probe(b, tool.ArtifactQuotaExceeded)
			case "publish-tight":
				// 发布发生在探测后。该轮计整笔，下一轮只计发布的六字节。
				b.rootBudget--
				probe(b, tool.ArtifactQuotaExceeded)
				b.rootBudget = tool.ArtifactInvocationBytes + 6
				probe(b, nil)
			default:
				probe(b, nil)
			}
			if !finished {
				t.Fatal("missed interleaving")
			}
			path := filepath.Join(root, string(a.threadID), string(id), string(c.storage.stdout.id))
			data, err := os.ReadFile(path)
			if mode == "discard" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatal("discarded object retained")
				}
				return
			}
			if err != nil || string(data) != "abcdef" {
				t.Fatal("published bytes changed", err)
			}
			if mode == "release" {
				a.threadBudget = tool.ArtifactInvocationBytes + 5
				b.rootBudget = a.threadBudget
				probe(b, tool.ArtifactQuotaExceeded)
				probe(a, tool.ArtifactQuotaExceeded)
				a.threadBudget++
				b.rootBudget++
				probe(b, nil)
				probe(a, nil)
				// 已打开的成品在计量前被同名替换，不能沿用旧长度批准临界申请。
				b.openQuota = func(dir *os.File, name string) (*os.File, error) {
					f, err := original(dir, name)
					if err == nil && name == filepath.Base(path) {
						requireOK(t, os.Remove(path))
						requireOK(t, os.WriteFile(path, []byte("changed"), 0600))
					}
					return f, err
				}
				probe(b, tool.ArtifactReadUnavailable)
			}
		})
	}
}
