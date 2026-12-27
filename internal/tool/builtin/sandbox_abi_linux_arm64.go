package builtin

import "golang.org/x/sys/unix"

// AArch64 只需要通用调用，不接纳兼容 ABI。
func linuxABI() (uint32, []uint32) { return unix.AUDIT_ARCH_AARCH64, nil }
