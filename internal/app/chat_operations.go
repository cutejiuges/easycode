package app

import (
	"context"
	"sync"
)

// chatOperations 仅把会话寿命交给已经执行的交互命令。生成命令不占用清理名额。
type chatOperations struct {
	mu          sync.Mutex
	stopped     bool
	cancel      context.CancelFunc
	callers     sync.WaitGroup
	life        chan context.Context
	sessionDone <-chan struct{}
	done        chan struct{}
}

func (r *chatResources) startOperations(ctx context.Context) *chatOperations {
	lifetime, cancel := context.WithCancel(ctx)
	o := &chatOperations{cancel: cancel, life: make(chan context.Context), sessionDone: r.session.Done(), done: make(chan struct{})}
	r.operations = o
	go o.run(lifetime)
	return o
}

// run 独占寿命交接。关闭登记后才等待，调用者无需等待界面收取消息。
func (o *chatOperations) run(ctx context.Context) {
	for ctx.Err() == nil && !signalClosed(o.sessionDone) {
		select {
		case o.life <- ctx:
			continue
		case <-o.sessionDone:
		case <-ctx.Done():
		}
		break
	}
	o.stop()
	close(o.life)
	o.callers.Wait()
	close(o.done)
}

func (o *chatOperations) stop() {
	o.mu.Lock()
	o.stopped = true
	o.mu.Unlock()
	o.cancel()
}

// RunOperation 在调用者栈上执行短操作，返回错误表示尚未进入回调。
func (o *chatOperations) RunOperation(call func(context.Context, context.CancelFunc)) error {
	if o == nil || o.life == nil {
		return context.Canceled
	}
	parent, ok := <-o.life
	if !ok {
		return context.Canceled
	}
	o.mu.Lock()
	if o.stopped {
		o.mu.Unlock()
		return context.Canceled
	}
	o.callers.Add(1)
	o.mu.Unlock()
	defer o.callers.Done()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if ctx.Err() != nil || signalClosed(o.sessionDone) {
		return context.Canceled
	}
	call(ctx, cancel)
	return nil
}
