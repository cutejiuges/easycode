//go:build darwin || (linux && (amd64 || arm64) && linux_sandbox)

package builtin

import (
	"context"
	"os"
	"testing"

	"easycode/internal/tool"
)

func TestMain(m *testing.M) {
	if handled, err := RunCommandChild(os.Args[1:]); handled {
		if err != nil {
			os.Exit(125)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// testCommandOutputStore 在既有执行器测试中显式模拟存储不可用。
type testCommandOutputStore struct{}

func (testCommandOutputStore) StartCapture(context.Context, tool.InvocationID) (tool.CommandOutputCapture, error) {
	return nil, tool.ArtifactReadUnavailable
}
