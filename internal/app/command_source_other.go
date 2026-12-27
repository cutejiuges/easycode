//go:build !linux

package app

import (
	"context"
	"os"

	"easycode/internal/config"
	"easycode/internal/session/artifact"
)

func commandSources(l *artifact.Layout, _ *config.Config, _ string) func(context.Context, *os.File) error {
	return l.CheckSource
}
