package app

import (
	"context"
	"errors"
)

// 会话的唯一清理方持有尚未执行的 Provider 关闭。运行中的依赖引用保持不变。
type chatShutdown struct {
	resources *chatResources
	provider  providerResource
}

func (resources *chatResources) claimShutdown() *chatShutdown {
	resources.closeMu.Lock()
	if done := resources.closeDone; done != nil {
		resources.closeMu.Unlock()
		<-done
		return nil
	}
	resources.closeDone = make(chan struct{})
	resources.closeMu.Unlock()
	return &chatShutdown{resources: resources, provider: resources.provider}
}

func (resources *chatResources) close(ctx context.Context) error {
	if resources == nil {
		return nil
	}
	owner := resources.claimShutdown()
	if owner == nil {
		return resources.closeErr
	}
	return owner.finish(ctx, nil)
}

func (owner *chatShutdown) closeProvider() error {
	if owner.provider == nil {
		return nil
	}
	pending := owner.provider
	owner.provider = nil
	return pending.Close()
}

func (resources *chatResources) stopPreparing() {
	if resources.fileSource != nil {
		resources.fileSource.BeginClose()
	}
}

func (owner *chatShutdown) shutdownSession(ctx context.Context) error {
	session := owner.resources.session
	if session == nil {
		return nil
	}
	err := session.Shutdown(ctx)
	if ctx.Err() == nil || !errors.Is(err, ctx.Err()) {
		return err
	}
	// 等待失败与控制退出可能并发。仅在仍运行时升级，始终取回最终运行结果。
	select {
	case <-session.Done():
	default:
		err = errors.Join(err, owner.closeProvider())
	}
	return errors.Join(err, session.Shutdown(context.Background()))
}

func (owner *chatShutdown) finish(ctx context.Context, earlier error) error {
	r := owner.resources
	if r.operations != nil {
		r.operations.stop()
	}
	if r.cancelLifetime != nil {
		r.cancelLifetime()
	}
	r.stopPreparing()
	result := errors.Join(earlier, owner.shutdownSession(ctx))
	if r.operations != nil {
		<-r.operations.done
	}
	if r.closeMCP != nil {
		result = errors.Join(result, r.closeMCP())
	}
	if r.fileSource != nil {
		result = errors.Join(result, waitForCleanup(ctx, r.fileSource.Close))
	}
	if r.pluginSources != nil {
		result = errors.Join(result, waitForCleanup(ctx, r.pluginSources.Close))
	}
	if r.transcriptQueries != nil {
		result = errors.Join(result, r.transcriptQueries.Close())
	}
	if r.artifactStore != nil {
		result = errors.Join(result, r.artifactStore.Close())
	}
	result = errors.Join(result, owner.closeProvider())
	if r.writer != nil {
		result = errors.Join(result, finishManagedJournal(ctx, r.writer).err())
	}
	if !r.sharedRoots {
		result = errors.Join(result, r.roots.close())
	}
	r.closeErr = includeDeadline(ctx, result)
	close(r.closeDone)
	return r.closeErr
}
