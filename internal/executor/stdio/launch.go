package stdio

import (
	"context"
	"errors"
	"io"
	"os"
	"sync"
)

var errStart = errors.New("stdio launch failed")
var errExit = errors.New("stdio process failed")

// Program 的路径仅来自宿主已核验的运行视图，工作目录与显式读授权分开。
type Program struct {
	Path         string
	Args         []string
	Directory    string
	Files, Trees []string
	Documents    string
}

// Preparation 只用于依赖准备。常驻服务没有可写目录或子程序许可。
type Preparation struct {
	Program      Program
	Temporary    string
	Environment  []string
	Interpreters []string
}

type Process struct {
	in, out  *os.File
	stop     chan struct{}
	stopping sync.Once
	done     chan struct{}
	err      error
}

func Start(ctx context.Context, program Program) (*Process, error) {
	return start(ctx, program, nil)
}

func StartPreparation(ctx context.Context, options Preparation) (*Process, error) {
	if options.Temporary == "" || options.Program.Documents != "" {
		return nil, errStart
	}
	return start(ctx, options.Program, &options)
}

func (p *Process) Input() io.WriteCloser { return p.in }
func (p *Process) Output() io.ReadCloser { return p.out }
func (p *Process) Done() <-chan struct{} { return p.done }

// Stop 只发起退役，关闭输入解除阻塞写。读端由消费方持有至排空或主动取消。
func (p *Process) Stop() {
	p.stopping.Do(func() { close(p.stop); p.in.Close() })
}

func (p *Process) Wait(ctx context.Context) error {
	select {
	case <-p.done:
		return p.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
