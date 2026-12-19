package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/protocol"
)

// detailRead 只描述一次已选中的读取，执行和取消归当前挂载。
type detailRead struct {
	handle     *operationHandle
	generation uint64
	key        transcriptPageKey
	extras     []transcriptPageKey
}

func (model Model) readDetail(read *detailRead) tea.Cmd {
	if read == nil {
		return nil
	}
	generation, key, extras, handle := read.generation, read.key, read.extras, read.handle
	queries, thread := model.history.browser.queries, model.history.browser.thread
	invocation := key.invocation
	refused := transcriptReply{generation: generation, page: cachedTranscriptPage{key: key}, err: context.Canceled}
	return model.operation(handle, func(ctx context.Context) tea.Msg {
		reply := transcriptReply{generation: generation, page: cachedTranscriptPage{key: key}}
		switch key.kind {
		case transcriptListPage:
			reply.page.list, reply.err = queries.ListTranscript(ctx, protocol.TranscriptListQuery{Mode: key.mode, ThreadID: thread, Before: key.cursor, Newer: key.backward, Through: key.through, Limit: 50})
		case transcriptBodyPage:
			var stopTarget *protocol.StopHookQueryTarget
			if key.source == protocol.TranscriptStopHooks {
				stopTarget = &protocol.StopHookQueryTarget{Target: key.stopTarget, PlanDigest: key.stopPlanDigest}
			}
			reply.page.body, reply.err = queries.ReadTranscriptBody(ctx, protocol.TranscriptBodyQuery{StopHook: stopTarget, ThreadID: thread, Cursor: key.cursor, Source: key.source, DetailSequence: key.detailSequence, Offset: key.offset, Backward: key.backward, Limit: 64 << 10})
		case transcriptOutputPage:
			reply.page.output, reply.err = queries.ReadToolOutput(ctx, protocol.ToolOutputQuery{ThreadID: thread, InvocationID: invocation, Stream: key.stream, Offset: key.offset, Backward: key.backward, Limit: 64 << 10})
		}
		if reply.err != nil {
			return reply
		}
		for _, extra := range extras {
			if ctx.Err() != nil {
				break
			}
			page := cachedTranscriptPage{key: extra}
			var err error
			if extra.kind == transcriptBodyPage {
				page.body, err = queries.ReadTranscriptBody(ctx, protocol.TranscriptBodyQuery{ThreadID: thread, Cursor: extra.cursor, Source: extra.source, Limit: 64 << 10})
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
			reply.page.extras = append(reply.page.extras, extra)
			reply.extras = append(reply.extras, page)
		}
		return reply
	}, refused)
}
