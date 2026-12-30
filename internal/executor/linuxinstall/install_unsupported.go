//go:build !linux || (!amd64 && !arm64)

package linuxinstall

import "context"

// Install 在不支持的构建中不访问系统资源。
func Install(context.Context) Result { return Unsupported }
