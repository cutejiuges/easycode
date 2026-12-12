//go:build !darwin && !linux

package hook

import "os"

func privateSource(*os.File) bool { return false }
