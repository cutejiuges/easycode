//go:build darwin || linux

package artifact

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"easycode/internal/tool"
)

func TestArtifactQuotaChild(t *testing.T) {
	if os.Getenv("EASYCODE_ARTIFACT_TEST_CHILD") != "1" {
		return
	}
	l, err := OpenLayout(context.Background(), os.Getenv("EASYCODE_ARTIFACT_TEST_ROOT"), os.Getenv("EASYCODE_ARTIFACT_TEST_WORKSPACE"), nil, nil)
	requireOK(t, err)
	defer func() { _ = l.Close() }()
	s := openTestStore(t, l, "018f1d8a-7b5c-7def-8123-456789abcdee")
	s.rootBudget = tool.ArtifactInvocationBytes + 3
	id, _ := tool.GenerateInvocationID()
	if os.Getenv("EASYCODE_ARTIFACT_TEST_SOURCE") == "search" {
		c, err := s.StartText(context.Background(), id, tool.CapabilityGrep)
		requireOK(t, err)
		defer func() { _ = c.Close() }()
		requireOK(t, c.WriteText("abc"))
	} else {
		c, err := s.Start(context.Background(), id)
		requireOK(t, err)
		defer func() { _ = c.Close() }()
		_, _ = c.WriteStdout([]byte("abc"))
	}
	fmt.Println("reserved")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestQuotaCoordinatesRealProcessAndCrash(t *testing.T) {
	for _, source := range []string{"command", "search"} {
		t.Run(source, func(t *testing.T) { testQuotaProcess(t, source) })
	}
}

func testQuotaProcess(t *testing.T, source string) {
	l, artifacts := testLayout(t)
	s := openTestStore(t, l, "018f1d8a-7b5c-7def-8123-456789abcdef")
	root, w := l.storagePath, l.workspacePath
	s.rootBudget = tool.ArtifactInvocationBytes + 3
	cmd := exec.Command(os.Args[0], "-test.run=^TestArtifactQuotaChild$")
	cmd.Env = append(os.Environ(), "EASYCODE_ARTIFACT_TEST_CHILD=1", "EASYCODE_ARTIFACT_TEST_SOURCE="+source, "EASYCODE_ARTIFACT_TEST_ROOT="+root, "EASYCODE_ARTIFACT_TEST_WORKSPACE="+w)
	out, err := cmd.StdoutPipe()
	requireOK(t, err)
	in, err := cmd.StdinPipe()
	requireOK(t, err)
	requireOK(t, cmd.Start())
	waited := false
	defer func() {
		_ = in.Close()
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || line != "reserved\n" {
		t.Fatalf("child reservation: %q %v", line, err)
	}
	id, _ := tool.GenerateInvocationID()
	if c, err := s.Start(t.Context(), id); !errors.Is(err, tool.ArtifactQuotaExceeded) {
		_ = c.Close()
		t.Fatal("competing reservation", err)
	}
	if _, err := os.Stat(filepath.Join(artifacts, string(s.threadID), string(id))); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rejected invocation created", err)
	}
	requireOK(t, cmd.Process.Kill())
	_ = cmd.Wait()
	waited = true
	total, _, err := s.usage(context.Background())
	if err != nil || total != 3 {
		t.Fatalf("crash accounting: %d %v", total, err)
	}
	c, err := s.Start(context.Background(), id)
	requireOK(t, err)
	requireOK(t, c.Close())
}
