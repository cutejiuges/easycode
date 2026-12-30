//go:build !linux || (!amd64 && !arm64)

package builtin

import "context"

// CheckSandbox 在不支持的构建中不创建任何资源。
func CheckSandbox(context.Context) SandboxEvidence { return SandboxEvidence{Stage: CheckUnsupported} }
