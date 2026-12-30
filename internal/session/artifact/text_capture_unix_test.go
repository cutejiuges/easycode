//go:build darwin || linux

package artifact

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"easycode/internal/tool"
)

func TestReservationRejectsOldAndAlteredShapesWithoutRepair(t *testing.T) {
	for _, wire := range []string{"33554432\n", "{\"sources\":[\"search_result\"],\"bytes\":33554432}\n", "{\"sources\":[\"stdout\"],\"bytes\":16777216}\n", "{\"sources\":[\"search_result\"],\"bytes\":0}\n"} {
		s, root := testStore(t)
		c := startCapture(t, s)
		_ = c.Close()
		path := filepath.Join(root, string(s.threadID), string(c.invocation), "reservation")
		requireOK(t, os.WriteFile(path, []byte(wire), 0600))
		id, _ := tool.GenerateInvocationID()
		if _, err := s.StartText(context.Background(), id, tool.CapabilityGrep); err == nil {
			t.Fatal("invalid reservation admitted")
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != wire {
			t.Fatal("invalid reservation mutated")
		}
	}
}

func TestTextCapturePublicationFailuresRemainUnavailable(t *testing.T) {
	for _, mode := range []string{"sync", "publish", "close", "replaced"} {
		t.Run(mode, func(t *testing.T) {
			s, root := testStore(t)
			id, _ := tool.GenerateInvocationID()
			c, err := s.StartText(context.Background(), id, tool.CapabilityGlob)
			requireOK(t, err)
			defer func() { _ = c.Close() }()
			requireOK(t, c.WriteText("file.go\n"))
			if mode == "close" {
				c.storage.stdout.file = failingCaptureFile{captureFile: c.storage.stdout.file, closes: new(int)}
				c.storage.publish = func(*os.File, string, string) error { t.Error("published after failed close"); return nil }
			} else if mode == "sync" {
				c.storage.syncDirectory = func(*os.File) error { return errors.New("injected") }
			} else if mode == "replaced" {
				c.storage.syncDirectory = func(dir *os.File) error {
					path := filepath.Join(root, string(s.threadID), string(id), string(c.storage.stdout.id))
					requireOK(t, os.Rename(path, filepath.Join(t.TempDir(), "original")))
					requireOK(t, os.WriteFile(path, []byte("fake.go\n"), 0600))
					return dir.Sync()
				}
			} else {
				c.storage.publish = func(*os.File, string, string) error { return errors.New("injected") }
			}
			saving := c.Finish(true, true)
			if _, ok := saving.Descriptor(); ok || saving.Status() != tool.ArtifactUnavailable {
				t.Fatal("failed publication exposed descriptor")
			}
			total, _, err := s.usage(context.Background())
			if err != nil || total != tool.ArtifactStreamBytes {
				t.Fatal("publication failure released live reservation")
			}
			_ = c.Close()
			total, _, err = s.usage(context.Background())
			if err != nil || total != int64(len("file.go\n")) {
				t.Fatal("failed capture accounting lost bytes")
			}
		})
	}
}

func TestSearchObjectsRejectReplacedLinksAndSameLengthCorruption(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "corrupt", "ownership"} {
		t.Run(kind, func(t *testing.T) {
			store, root := testStore(t)
			id, _ := tool.GenerateInvocationID()
			capture, err := store.StartText(context.Background(), id, tool.CapabilityGrep)
			requireOK(t, err)
			requireOK(t, capture.WriteText("original\n"))
			saving := capture.Finish(true, true)
			descriptor, ok := saving.Descriptor()
			if !ok {
				t.Fatal("missing search descriptor")
			}
			requireOK(t, capture.Close())
			path := filepath.Join(root, string(store.threadID), string(id), string(descriptor.ID()))
			input, _ := tool.NewReadArtifactInput(descriptor.ID(), 0, 100)
			switch kind {
			case "ownership":
				page, err := store.Read(t.Context(), descriptor, input)
				if err != nil || page.Text() != "original\n" {
					t.Fatal("expected a readable search result", err)
				}
				requireOK(t, os.Rename(root, root+".moved"))
				requireOK(t, os.Mkdir(root, 0700))
				read := false
				readFile := func(file *os.File) (tool.ArtifactWindow, error) {
					read = true
					return readContent(t.Context(), file, descriptor, input)
				}
				window, err := store.readOwnedWindow(t.Context(), descriptor, readFile)
				if read || err != tool.ArtifactReadUnavailable || !reflect.ValueOf(window).IsZero() {
					t.Fatal("detached root reached content read or returned a window", err)
				}
				requireOK(t, os.Remove(root))
				requireOK(t, os.Rename(root+".moved", root))

				// 保留原件的唯一链接，使长度、摘要、权限和链接数都无法区分同名替换。
				window, err = store.readOwnedWindow(t.Context(), descriptor, func(file *os.File) (tool.ArtifactWindow, error) {
					candidate, err := readFile(file)
					requireOK(t, err)
					requireOK(t, os.Rename(path, path+".moved"))
					requireOK(t, os.WriteFile(path, []byte("original\n"), 0600))
					return candidate, nil
				})
				if !read || err != tool.ArtifactReadUnavailable || !reflect.ValueOf(window).IsZero() {
					t.Fatal("swapped object returned a window", err)
				}
				return
			case "corrupt":
				requireOK(t, os.WriteFile(path, []byte("modified\n"), 0600))
			default:
				target := filepath.Join(t.TempDir(), "target")
				requireOK(t, os.WriteFile(target, []byte("original\n"), 0600))
				requireOK(t, os.Remove(path))
				if kind == "symlink" {
					err = os.Symlink(target, path)
				} else {
					err = os.Link(target, path)
				}
				requireOK(t, err)
			}
			window, err := store.ReadWindow(t.Context(), descriptor, input)
			want := tool.ArtifactReadUnavailable
			if kind == "corrupt" {
				want = tool.ArtifactReadCorrupt
			}
			if !errors.Is(err, want) || !reflect.ValueOf(window).IsZero() {
				t.Fatalf("replaced search object: %v", err)
			}
		})
	}
}

func TestMCPReservation(t *testing.T) {
	const text = "one"
	s, _ := testStore(t)
	want := int64(tool.MCPResultBytes)
	for _, complete := range []bool{true, false} {
		id, _ := tool.GenerateInvocationID()
		c, e := s.StartText(t.Context(), id, tool.CapabilityMCP)
		requireOK(t, e)
		requireOK(t, c.WriteText(text))
		total, _, err := s.usage(t.Context())
		if err != nil || total != want {
			t.Fatal("wrong live reservation", total, err)
		}
		if !complete {
			// 暂存超出 MCP 预留时，不能按搜索流的上限核验后仍只收取 1 MiB。
			requireOK(t, c.storage.stdout.file.Truncate(tool.MCPResultBytes+1))
			if _, _, err := s.usage(t.Context()); !errors.Is(err, tool.ArtifactReadCorrupt) {
				t.Errorf("accepted oversized MCP stage: %v", err)
			}
			requireOK(t, c.storage.stdout.file.Truncate(int64(len(text))))
		}
		saving := c.Finish(complete, true)
		d, ok := saving.Descriptor()
		if ok != complete || ok && (d.Stream() != tool.ArtifactMCPResult || !d.Complete()) || !ok && saving.Status() != tool.ArtifactUnavailable {
			t.Fatal("partial MCP publication")
		}
		requireOK(t, c.Close())
		// 下一笔申请只计入前一笔已经释放的实占。
		want += int64(len(text))
	}
}
