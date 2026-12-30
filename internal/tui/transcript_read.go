package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

// detailRead 只描述一次已选中的读取，执行和取消归当前挂载。
type detailRead struct {
	handle     *operationHandle
	generation uint64
	key        transcriptPageKey
	extras     []transcriptPageKey
}

// 正文和预取从同一个缓存键生成查询，确保读取的输入与列表展示的来源一致。
func (key transcriptPageKey) bodyQuery(thread domain.ThreadID) protocol.TranscriptBodyQuery {
	query := protocol.TranscriptBodyQuery{
		ThreadID: thread, Cursor: key.cursor, Source: key.source, DetailSequence: key.detailSequence,
		Offset: key.offset, Backward: key.backward, Limit: 64 << 10,
		OriginalInput: key.source == protocol.TranscriptInput && key.originalInput,
	}
	if key.source == protocol.TranscriptStopHooks {
		query.StopHook = &protocol.StopHookQueryTarget{Target: key.stopTarget, PlanDigest: key.stopPlanDigest}
	}
	return query
}

func (model Model) readDetail(read *detailRead) tea.Cmd {
	if read == nil {
		return nil
	}
	generation, key, extras, handle := read.generation, read.key, read.extras, read.handle
	queries, thread := model.history.browser.queries, model.history.browser.thread
	// 在 UI 线程确定缺页，异步读取不持有缓存或已命中的正文。
	var missing []transcriptPageKey
	for _, extra := range model.history.browser.resultExtras(extras) {
		if _, ok := model.history.browser.cache.lookup(extra); !ok {
			missing = append(missing, extra)
		}
	}
	invocation := key.invocation
	refused := transcriptReply{generation: generation, page: cachedTranscriptPage{key: key}, err: context.Canceled}
	return model.operation(handle, func(ctx context.Context) tea.Msg {
		reply := transcriptReply{generation: generation, page: cachedTranscriptPage{key: key}}
		switch key.kind {
		case transcriptListPage:
			reply.page.list, reply.err = queries.ListTranscript(ctx, protocol.TranscriptListQuery{Agent: key.invocation, Mode: key.mode, ThreadID: thread, Before: key.cursor, Newer: key.backward, Through: key.through, Limit: 50})
		case transcriptBodyPage:
			reply.page.body, reply.err = queries.ReadTranscriptBody(ctx, key.bodyQuery(thread))
		case transcriptOutputPage:
			reply.page.output, reply.err = queries.ReadToolOutput(ctx, protocol.ToolOutputQuery{ThreadID: thread, InvocationID: invocation, Stream: key.stream, Offset: key.offset, Backward: key.backward, Limit: 64 << 10})
		}
		if reply.err != nil {
			return reply
		}
		// 失败或被预算折叠时也保留关联，供后续显式读取核对。
		reply.page.extras = extras
		for _, extra := range missing {
			if ctx.Err() != nil {
				break
			}
			page := cachedTranscriptPage{key: extra}
			var err error
			if extra.kind == transcriptBodyPage {
				page.body, err = queries.ReadTranscriptBody(ctx, extra.bodyQuery(thread))
			} else {
				page.output, err = queries.ReadToolOutput(ctx, protocol.ToolOutputQuery{ThreadID: thread, InvocationID: extra.invocation, Stream: extra.stream, Limit: 64 << 10})
			}
			if err != nil || !page.validDetail() {
				if extra.kind == transcriptBodyPage {
					reply.page.inputUnavailable = true
				} else {
					reply.page.unavailable = true
				}
				continue
			}
			reply.extras = append(reply.extras, page)
		}
		return reply
	}, refused)
}
