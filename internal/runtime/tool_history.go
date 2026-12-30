package runtime

import (
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// ToolHistoryObserver 接收已成功 Sync 且已 finalize 的事实，消费者仅更新内存投影。
type ToolHistoryObserver interface {
	AgentFinished(session.AgentSettlement) error
	AgentDelivered(tool.InvocationID, uint64) error
	CommandFinished(uint64, session.CommandOutcome) error
	NativeCommitted(uint64, []session.ToolHistoryEntry) error
	RejectedBatchCommitted(uint64, uint64, session.ToolBatchRejectedPayload) error
	ToolStarted(tool.InvocationID, tool.ExecutionAdmission) error
	ToolResult(uint64, tool.InvocationResult, tool.InputResultEvidence) error
}

func (runtime *Runtime) emitTranscriptCommit(emit Emitter, turnID domain.TurnID, sequence uint64) {
	if emit == nil {
		return
	}
	event, err := protocol.NewInputTranscriptCommitted(sequence)
	if err == nil {
		emit(runtime.decorate(event, turnID))
	}
}

// CompactionHistoryObserver 只在成功 Sync 和安装之后更新内存摘要边界。
type CompactionHistoryObserver interface {
	CompactionCommitted(uint64, domain.CompactionID, domain.ContextSummary) error
}

// HookHistoryObserver 只接收已 Sync 的统计及显式授权反馈，不持有命令、原始双流或信任状态。
type HookHistoryObserver interface {
	PreHooksCommitted(tool.Invocation, uint64, session.ReplayedHookGate) error
	PostHooksCommitted(tool.InvocationID, uint64, session.ReplayedPostHooks) error
}
