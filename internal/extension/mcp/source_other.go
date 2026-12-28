//go:build !darwin && !linux

package mcp

import "os"

func validConfigFile(*os.File, bool) bool { return false }
