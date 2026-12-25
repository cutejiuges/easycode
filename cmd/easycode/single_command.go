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
	// stdin 和 stderr 可能共享双向套接字。读完输入后才能切换写端的非阻塞位。
	prompt, err := headless.ResolvePrompt(arguments, pipes.input(ctx, options.Input), terminal)
	diagnostic, diagnosticErr := pipes.output(ctx, independentDiagnostic(options.Output, stderr))
	if diagnosticErr != nil {
		// 成功路径不依赖诊断端。需要报告输入错误时仍须区分借入失败与主动抑制。
		diagnostic = io.Discard
	}
	defer func() {
		if pipes.finish(diagnostic, code == 0) != nil && code == 0 {
			code = 1
		}
	}()

	if err != nil {
		if diagnosticErr != nil {
			return 1
		}
		var inputError *headless.InputError
		if errors.As(err, &inputError) && inputError.Kind == headless.InputErrorUsage {
			message := fmt.Sprintf("error: %s: %s. See easycode --help.\n", fault.CodeInvalidInput, err)
			return writeText(diagnostic, message, 2)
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

func independentDiagnostic(stdout, stderr io.Writer) io.Writer {
	file, ok := stderr.(*os.File)
	if !ok {
		return stderr
	}
	info, err := file.Stat()
	if err != nil {
		return io.Discard
	}
	if info.Mode()&(os.ModeNamedPipe|os.ModeSocket) == 0 && !info.Mode().IsRegular() {
		return stderr
	}
	// 2>&1 复制的描述符仍指向同一管道、套接字端点或普通文件。
	if other, ok := stdout.(*os.File); ok {
		output, err := other.Stat()
		if err != nil || os.SameFile(info, output) {
			return io.Discard
		}
	}
	return stderr
}
