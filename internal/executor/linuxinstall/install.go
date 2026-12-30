// Package linuxinstall 只发布调用者当前运行的 Linux 程序。
package linuxinstall

// Result 区分提交前拒绝和发布后无法确认的目标。
type Result uint8

const (
	Refused Result = iota
	Unsupported
	Occupied
	AlreadyInstalled
	Installed
	Unknown
)
