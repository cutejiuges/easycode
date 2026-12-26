package transport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"resty.dev/v3"
)

const openingTimeout = 5 * time.Minute

var errOpeningTimeout = errors.New("streaming request opening timed out")

// 登记贯穿建立和读取。注销先于输出关闭，完成计数晚于输出关闭。
type streamLifetime struct {
	client    *Client
	cancel    context.CancelFunc
	openUntil time.Time
	probe     *HTTPProbe
}

func (client *Client) track(ctx context.Context) (context.Context, *streamLifetime, error) {
	// 调用者的取消信号可能先于派生流关闭，接纳和交接都直接观察调用者。
	done := ctx.Done()
	streamCtx, cancel := context.WithCancel(ctx)
	client.mu.Lock()
	select {
	case <-done:
		client.mu.Unlock()
		cancel()
		return nil, nil, ctx.Err()
	default:
	}
	if client.closed {
		client.mu.Unlock()
		cancel()
		return nil, nil, errors.New("transport is closed")
	}
	life := &streamLifetime{client: client, cancel: cancel, openUntil: time.Now().Add(openingTimeout)}
	client.active[life] = struct{}{}
	client.work.Add(1)
	client.mu.Unlock()
	return streamCtx, life, nil
}

func (life *streamLifetime) open(ctx context.Context, cancelRequest context.CancelFunc,
	request *resty.Request, method, endpoint string,
) (*resty.Response, error) {
	client := life.client
	done := ctx.Done()
	deadline, limited := ctx.Deadline()
	var decided, callerEnded bool
	var failure error
	// 发送前、计时回调与响应交接共用这一处裁决。回调迟到时仍检查单调时钟。
	decide := func(final bool, result error) (bool, error) {
		client.mu.Lock()
		defer client.mu.Unlock()
		if decided {
			return false, failure
		}
		now := time.Now()
		select {
		case <-done:
			callerEnded = true
			failure = context.Canceled
		default:
			switch {
			case limited && !deadline.After(life.openUntil) && !now.Before(deadline):
				failure = context.DeadlineExceeded
			case client.closed:
				failure = context.Canceled
			case !now.Before(life.openUntil):
				failure = errOpeningTimeout
			case final:
				failure = result
			default:
				return false, nil
			}
		}
		decided = true
		return true, failure
	}
	callbackDone := make(chan struct{})
	timer := client.afterFunc(time.Until(life.openUntil), func() {
		defer close(callbackDone)
		if won, _ := decide(true, errOpeningTimeout); won {
			cancelRequest()
		}
	})
	var response *resty.Response
	_, err := decide(false, nil)
	if err == nil {
		response, err = request.Execute(method, endpoint)
		_, err = decide(true, life.openingError(response, err))
	}
	if !timer.Stop() {
		<-callbackDone
	}
	// 仅由调用者的 Done 决胜时才在锁外取原始原因，后到的期限不得改写客户端关闭。
	if callerEnded {
		err = ctx.Err()
	}
	return response, err
}

// HTTP 客户端的错误文本可能含有无法解析的跳转地址。保留错误判定，隐藏原文。
type requestError struct{ cause error }

func (e *requestError) Error() string { return "open streaming request failed" }
func (e *requestError) Unwrap() error { return e.cause }

func (life *streamLifetime) openingError(response *resty.Response, err error) error {
	switch {
	case err != nil:
		return &requestError{cause: err}
	case response == nil || response.Body == nil:
		return errors.New("open streaming request: response body is unavailable")
	case response.StatusCode() < http.StatusOK || response.StatusCode() >= http.StatusMultipleChoices:
		return fmt.Errorf("streaming request failed with HTTP status %d", response.StatusCode())
	case life.probe != nil && life.probe.rejected:
		return errProbeResponse
	default:
		return nil
	}
}

func (life *streamLifetime) unregister(closeErr error) {
	life.cancel()
	client := life.client
	client.mu.Lock()
	delete(client.active, life)
	if (client.closed && closeErr != nil) || (life.probe != nil && (closeErr != nil || life.probe.closeFailed)) {
		client.bodyCloseFailed = true
	}
	client.mu.Unlock()
}

// BeginClose 停止接纳和交接，发出取消。调用方仍须用 Close 等待最终清理。
func (client *Client) BeginClose() {
	client.mu.Lock()
	if client.closed {
		client.mu.Unlock()
		return
	}
	client.closed = true
	client.work.Add(1)
	cancels := make([]context.CancelFunc, 0, len(client.active))
	for life := range client.active {
		cancels = append(cancels, life.cancel)
	}
	client.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	client.work.Done()
}

// Close 等待所有已接纳请求完成清理，只释放一次私有连接池。
func (client *Client) Close() error {
	client.BeginClose()
	client.mu.Lock()
	if done := client.closeDone; done != nil {
		client.mu.Unlock()
		<-done
		return client.closeErr
	}
	client.closeDone = make(chan struct{})
	client.mu.Unlock()

	client.work.Wait()
	client.http.Client().CloseIdleConnections()
	client.closeErr = client.http.Close()
	if client.bodyCloseFailed {
		client.closeErr = errors.Join(client.closeErr, errors.New("close streaming response body failed"))
	}
	close(client.closeDone)
	return client.closeErr
}
