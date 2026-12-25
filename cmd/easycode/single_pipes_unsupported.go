//go:build !darwin && !linux

package main

import (
	"context"
	"io"
)

// 这些平台沿用借入端点，不取得关闭权。
type singlePipes struct{}

func (*singlePipes) input(_ context.Context, input io.Reader) io.Reader { return input }
func (*singlePipes) output(_ context.Context, output io.Writer) (io.Writer, error) {
	return output, nil
}
func (*singlePipes) finish(io.Writer, bool) error { return nil }
