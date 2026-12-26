//go:build !darwin && !linux

package builtin

import "os"

type unsupportedWorkspaceHandle struct{}
type unsupportedWorkspaceDirectory struct{}

func (unsupportedWorkspaceDirectory) interrupt() error { return errWorkspaceUnsupported }

type unsupportedWorkspaceChild struct{}

func (unsupportedWorkspaceHandle) inspectRoot() (os.FileInfo, error) {
	return nil, errWorkspaceUnsupported
}

func (unsupportedWorkspaceHandle) openPatchFile(string, workspaceHooks) (patchFile, error) {
	return nil, errWorkspaceUnsupported
}

func openWorkspaceHandle(string) (workspaceHandle, error) { return nil, errWorkspaceUnsupported }
func (unsupportedWorkspaceHandle) openFile(string, workspaceHooks, *os.FileInfo) (*os.File, error) {
	return nil, errWorkspaceUnsupported
}
func (unsupportedWorkspaceHandle) openDirectory(string, workspaceHooks) (workspaceDirectory, error) {
	return nil, errWorkspaceUnsupported
}
func (unsupportedWorkspaceHandle) close() error { return nil }
func (unsupportedWorkspaceDirectory) readEntryNames(int) ([]string, error) {
	return nil, errWorkspaceUnsupported
}
func (unsupportedWorkspaceDirectory) openChild(string, workspaceHooks) (workspaceChild, error) {
	return nil, errWorkspaceUnsupported
}
func (unsupportedWorkspaceDirectory) close() error              { return nil }
func (unsupportedWorkspaceChild) kind() workspaceNodeKind       { return workspaceNodeUnsupported }
func (unsupportedWorkspaceChild) size() int64                   { return 0 }
func (unsupportedWorkspaceChild) file() *os.File                { return nil }
func (unsupportedWorkspaceChild) directory() workspaceDirectory { return nil }
func (unsupportedWorkspaceChild) close() error                  { return nil }

func (unsupportedWorkspaceHandle) openWritePath(string, workspaceHooks) (writePath, error) {
	return nil, errWorkspaceUnsupported
}

// WorkspaceSupported 表示构建包含工作区文件操作适配，不检查运行环境。
const WorkspaceSupported = false
