package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"easycode/internal/app"
	"easycode/internal/fault"
	"easycode/internal/headless"
)

// 单次入口拥有管道适配的完整生命周期，包括应用退出后的最后一次报告。
func runSingleCommand(ctx context.Context, options app.Options, arguments []string, terminal bool, stderr io.Writer) (code int) {
	var pipes singlePipes
	diagnostic := pipes.diagnostic(ctx, options.Output, stderr)
	defer func() {
		if pipes.finish(diagnostic, code == 0) != nil && code == 0 {
			code = 1
		}
	}()

	prompt, err := headless.ResolvePrompt(arguments, pipes.input(ctx, options.Input), terminal)
	if err != nil {
		var inputError *headless.InputError
		if errors.As(err, &inputError) && inputError.Kind == headless.InputErrorUsage {
			_, _ = fmt.Fprintf(diagnostic, "error: %s: %s\n", fault.CodeInvalidInput, err)
			return 2
		}
		_, _ = fmt.Fprintf(diagnostic, "error: %s: %s\n", fault.CodeInputRead, err)
		return 1
	}
	options.Prompt = prompt
	if ctx.Err() == nil {
		options.Output, err = pipes.output(ctx, options.Output)
		if err != nil {
			_, _ = fmt.Fprintf(diagnostic, "error: %s: configure output failed\n", fault.CodeOutput)
			return 1
		}
	}
	if ctx.Err() != nil {
		_, _ = fmt.Fprintf(diagnostic, "error: %s: turn was cancelled\n", fault.CodeUserCancelled)
		return 1
	}
	return renderOutcome(app.Run(ctx, options), options.Mode, options.Output, diagnostic)
}

func (p *singlePipes) diagnostic(ctx context.Context, stdout, stderr io.Writer) io.Writer {
	file, ok := stderr.(*os.File)
	if !ok {
		return stderr
	}
	info, err := file.Stat()
	if err != nil {
		return io.Discard
	}
	pipe := info.Mode()&os.ModeNamedPipe != 0
	if !pipe && !info.Mode().IsRegular() {
		return stderr
	}
	// 2>&1 的描述符可能不同。管道和普通文件都不能在终态后混入诊断。
	if other, ok := stdout.(*os.File); ok {
		output, err := other.Stat()
		if err != nil || os.SameFile(info, output) {
			return io.Discard
		}
	}
	if !pipe {
		return stderr
	}
	stream, err := p.borrowPipe(ctx, file, os.O_WRONLY)
	if err != nil {
		return io.Discard
	}
	return stream
}
