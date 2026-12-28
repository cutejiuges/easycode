package runtime

import (
	"context"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

// executeMCP 沿用独占调用的两个提交门。目录只用于查找本次请求持有的对象。
func (tg *toolGroup) executeMCP(ctx context.Context, emit Emitter, turn domain.TurnID, inv tool.Invocation, limit int) (tool.InvocationResult, bool, error) {
	r := tg.session
	stop := func(status tool.ResultStatus, code, message string) (tool.InvocationResult, bool, error) {
		result := tool.NewInvocationErrorResult(inv, status, code, message)
		err := tg.persistToolResult(context.WithoutCancel(ctx), turn, &result)
		return result, false, err
	}
	if tg.resultBudget.BodyExhausted() {
		return stop(tool.ResultError, "result_budget_exceeded", "MCP not sent. Turn result budget exhausted.")
	}
	v, _ := inv.MCP()
	input := v.Input()
	binding, ok := tg.catalog.MCPFor(input)
	if !ok || !r.interactiveApprovals {
		return stop(tool.ResultError, "mcp_unavailable", "MCP service unavailable. No call sent.")
	}
	dispatcher := binding.Dispatcher()
	err := dispatcher.Recheck(ctx)
	if ctx.Err() != nil {
		return stop(tool.ResultCancelled, "cancelled_before_execution", "MCP cancelled before execution.")
	}
	if err != nil || invalidMCP(dispatcher.Invalidated()) {
		return stop(tool.ResultError, "mcp_definition_changed", "MCP selection expired. No call sent.")
	}
	id, err := r.newApprovalRequestID()
	if err != nil {
		return tool.InvocationResult{}, false, fault.New(fault.CodeTurnFailed, "approval identity generation failed")
	}
	request, err := tool.NewMCPApprovalRequest(id, r.sessionID, r.threadID, turn, v, limit)
	if err != nil {
		return tool.InvocationResult{}, false, err
	}
	return tg.executeWithApproval(ctx, emit, request, inv, tool.PolicyAsk, "MCP", exclusiveAction{execute: func(ctx context.Context) tool.InvocationResult {
		if ctx.Err() != nil {
			return v.Finish(ctx, tool.MCPReply{Failure: tool.MCPBeforeSend}, limit, nil)
		}
		progress := mcpProgress{now: time.Now, send: func(p protocol.MCPCallProgress) {
			if e, err := protocol.NewMCPCallProgress(p); err == nil {
				emit(r.decorate(e, turn))
			}
		}, id: string(inv.InvocationID())}
		reply := dispatcher.Call(ctx, input, progress.observe)
		return v.Finish(context.WithoutCancel(ctx), reply, limit, r.textOutputStore)
	}})
}

// RPC 读取协程合并样本，调用协程负责有节制地投影。终态之后不再排队补送进度。
type mcpProgress struct {
	now  func() time.Time
	send func(protocol.MCPCallProgress)
	id   string
	last time.Time
}

func (p *mcpProgress) observe(v tool.MCPProgress) {
	now := p.now()
	if !p.last.IsZero() && now.Sub(p.last) < 100*time.Millisecond {
		return
	}
	p.last = now
	p.send(protocol.MCPCallProgress{InvocationID: p.id, Value: v.Value, Total: v.Total})
}
