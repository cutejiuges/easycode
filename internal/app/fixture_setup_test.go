package app

import (
	"context"
	"os"
	"strconv"
	"testing"

	"easycode/internal/config"
	"easycode/internal/headless"
	chatRuntime "easycode/internal/runtime"
)

// requireNoError 复用端到端夹具的成功前置条件，业务拒绝与故障断言留在各场景中。
func requireNoError(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// readAppTestFile 只读取调用方指定的 fixture 或事实文件，不修复或重写内容。
func readAppTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	requireNoError(t, err)
	return data
}

func writeAppTestFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	requireNoError(t, os.WriteFile(path, data, mode))
}

// mustOpenChatResources 只复用成功装配；关闭时点和资源所有权仍由用例明确控制。
func mustOpenChatResources(t *testing.T, ctx context.Context, cfg config.Config, root, thread, workspace string) *chatResources {
	t.Helper()
	resources, err := openChatResources(ctx, cfg, root, thread, workspace)
	requireNoError(t, err)
	return resources
}

func mustOpenChatResourcesWithHooks(t *testing.T, ctx context.Context, cfg config.Config, paths dataPaths, thread string, continueSession bool, workspace string, hooks chatResourceHooks) *chatResources {
	t.Helper()
	resources, err := openChatResourcesWithHooks(ctx, ctx, headless.ModeInteractive, &cfg, paths, thread, continueSession, workspace, hooks)
	requireNoError(t, err)
	return resources
}

func mustStartTUIControlSession(t *testing.T, ctx context.Context, resources *chatResources) *chatRuntime.ChatSession {
	t.Helper()
	requireNoError(t, resources.session.StartInteractive(ctx))
	return resources.session
}

func closeAppTestResources(t *testing.T, resources *chatResources) {
	t.Helper()
	requireNoError(t, resources.close(context.Background()))
}

// openTerminalAck 只接管脚本传入的文件描述符；关闭仍由原终端用例负责。
func openTerminalAck(t *testing.T, variable, name string) *os.File {
	t.Helper()
	fd, err := strconv.Atoi(os.Getenv(variable))
	requireNoError(t, err)
	return os.NewFile(uintptr(fd), name)
}
