package app

import (
	"context"
	"errors"
)

// resourceCleanup 只持有尚未交付的装配资源，所有动作共享一次逆序回滚预算。
type resourceCleanup struct {
	actions []func(context.Context) error
}

func (cleanup *resourceCleanup) add(action func() error) {
	cleanup.addContext(func(context.Context) error { return action() })
}

func (cleanup *resourceCleanup) addWait(wait func(context.Context) error) {
	cleanup.addContext(func(ctx context.Context) error { return waitForCleanup(ctx, wait) })
}

func (cleanup *resourceCleanup) addContext(action func(context.Context) error) {
	cleanup.actions = append(cleanup.actions, action)
}

func (cleanup *resourceCleanup) release() { cleanup.actions = nil }

func (cleanup *resourceCleanup) close() error {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	var result error
	for index := len(cleanup.actions) - 1; index >= 0; index-- {
		result = errors.Join(result, cleanup.actions[index](ctx))
	}
	cleanup.release()
	return includeDeadline(ctx, result)
}

// 可中断的是等待。超时后保留第一次结果，继续等待原持有者退出。
func waitForCleanup(ctx context.Context, wait func(context.Context) error) error {
	err := wait(ctx)
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return errors.Join(err, wait(context.Background()))
	}
	return err
}

func includeDeadline(ctx context.Context, err error) error {
	if ctx.Err() == context.DeadlineExceeded && !errors.Is(err, context.DeadlineExceeded) {
		return errors.Join(err, context.DeadlineExceeded)
	}
	return err
}

// 启动失败在错误链中保留回滚证据，面向用户的分类只取原始失败。
type startupFailure struct {
	primary error
	cleanup error
}

func (failure *startupFailure) Error() string   { return failure.primary.Error() }
func (failure *startupFailure) Unwrap() []error { return []error{failure.primary, failure.cleanup} }

func withCleanup(primary, cleanup error) error {
	if primary == nil {
		return cleanup
	}
	if cleanup == nil {
		return primary
	}
	return &startupFailure{primary, cleanup}
}

func primaryFailure(err error) error {
	for {
		failure, ok := err.(*startupFailure)
		if !ok {
			return err
		}
		err = failure.primary
	}
}
