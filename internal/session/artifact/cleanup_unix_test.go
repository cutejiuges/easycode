//go:build darwin || linux

package artifact

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

func TestCleanupPreservesCommittedReferencesAndRejectsActiveCapture(t *testing.T) {
	s, root := testStore(t)
	c := startCapture(t, s)
	_, _ = c.WriteStdout([]byte("retained"))
	out, _ := c.Finish(true, true, true)
	d, _ := out.Descriptor()
	path := filepath.Join(root, string(s.threadID), string(c.invocation), string(d.ID()))
	if err := s.Clean(context.Background(), nil); err == nil {
		t.Fatal("active capture was cleaned")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "retained" {
		t.Fatal("active object changed")
	}
	_ = c.Close()
	requireOK(t, os.Chtimes(path, time.Unix(0, 0), time.Unix(0, 0)))
	otherPath := filepath.Join(root, "018f1d8a-7b5c-7def-8123-456789abcdee", string(c.invocation), string(d.ID()))
	requireOK(t, os.MkdirAll(filepath.Dir(otherPath), 0o700))
	requireOK(t, os.WriteFile(otherPath, []byte("other thread"), 0o600))
	requireOK(t, os.WriteFile(filepath.Join(filepath.Dir(otherPath), "reservation"), []byte(commandReservation().wire), 0o600))
	orphan := startCapture(t, s)
	_, _ = orphan.WriteStdout([]byte("orphan"))
	orphanPath := filepath.Join(root, string(s.threadID), string(orphan.invocation))
	_ = orphan.Close()
	report, err := s.CleanWithReport(context.Background(), []tool.ArtifactDescriptor{d})
	if err != nil || !report.Changed || !report.Durable {
		t.Fatalf("orphan maintenance = %+v, %v", report, err)
	}
	if _, err := os.Stat(orphanPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan retained: %v", err)
	}
	input, _ := tool.NewReadArtifactInput(d.ID(), 0, 100)
	page, err := s.Read(context.Background(), d, input)
	if err != nil || page.Text() != "retained" {
		t.Fatalf("committed object lost: %v", err)
	}
	if b, err := os.ReadFile(otherPath); err != nil || string(b) != "other thread" {
		t.Fatal("cleanup changed another thread")
	}
	report, err = s.CleanWithReport(context.Background(), []tool.ArtifactDescriptor{d})
	if err != nil || report.Changed || report.Durable {
		t.Fatalf("retry without orphans = %+v, %v", report, err)
	}
	thread := filepath.Join(root, string(s.threadID))
	requireOK(t, os.Rename(thread, filepath.Join(filepath.Dir(root), "detached")))
	requireOK(t, os.Mkdir(thread, 0700))
	if report, err := s.CleanWithReport(t.Context(), nil); err == nil || report.Changed {
		t.Fatal("cleaned detached directory", report, err)
	}
	id, _ := tool.GenerateInvocationID()
	if capture, err := s.Start(t.Context(), id); !errors.Is(err, tool.ArtifactReadUnavailable) {
		_ = capture.Close()
		t.Fatal("reserved in detached directory", err)
	}
}

func TestInterruptedCleanup(t *testing.T) {
	a, b, root := quotaStores(t)
	c := startCapture(t, a)
	_, _ = c.WriteStdout([]byte("orphan"))
	requireOK(t, c.Close())
	path := filepath.Join(root, string(a.threadID), string(c.invocation), "reservation")
	// 删除后同步期间出现新对象，必须保留预留并准确报告已完成的删除。
	late := filepath.Join(filepath.Dir(path), string(c.stdout.id))
	a.syncDirectory = func(dir *os.File) error {
		requireOK(t, os.WriteFile(late, []byte("late"), 0600))
		return dir.Sync()
	}
	if report, err := a.CleanWithReport(t.Context(), nil); err == nil || !report.Changed || report.Durable {
		t.Fatal("unexpected output ignored", report, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("remaining output lost its reservation", err)
	}
	for _, present := range []bool{true, false} {
		a.syncDirectory = func(dir *os.File) error {
			_, err := os.Stat(path)
			if (err == nil) == present {
				return unix.EIO
			}
			return dir.Sync()
		}
		report, err := a.CleanWithReport(t.Context(), nil)
		if err == nil || !report.Changed || report.Durable {
			t.Fatal("incomplete cleanup", report, err)
		}
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil || present && (len(entries) != 1 || entries[0].Name() != "reservation") || !present && len(entries) != 0 {
			t.Fatal("wrong crash prefix", entries, err)
		}
		requireOK(t, startCapture(t, b).Close())
	}
	a.syncDirectory = syncArtifactDirectory
	report, err := a.CleanWithReport(t.Context(), nil)
	if err != nil || !report.Changed || !report.Durable {
		t.Fatal("cleanup retry", report, err)
	}
}
