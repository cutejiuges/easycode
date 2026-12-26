package transport

import (
	"io"
	"sync"
)

// closeGate 只在锁内选出唯一关闭者。阻塞关闭、回调与其他调用方的等待均在锁外。
type closeGate struct {
	elect sync.Once
	done  chan struct{}
}

func (gate *closeGate) run(release func()) {
	owner := false
	gate.elect.Do(func() {
		gate.done = make(chan struct{})
		owner = true
	})
	if !owner {
		<-gate.done
		return
	}
	release()
	close(gate.done)
}

// 解压器和 WebSocket 库都可能自行关闭原始响应体并丢弃错误。
// 关闭时序仍由原来的使用方决定，重复关闭等待同一次结果。
type observedBody struct {
	io.ReadCloser
	record func(error)
	gate   closeGate
	err    error
}

func observeClose(body io.ReadCloser, record func(error)) *observedBody {
	return &observedBody{ReadCloser: body, record: record}
}

func (b *observedBody) Close() error {
	b.gate.run(func() {
		b.err = b.ReadCloser.Close()
		b.record(b.err)
	})
	return b.err
}
