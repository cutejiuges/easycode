package runtime

import (
	"context"

	"easycode/internal/fault"
	"easycode/internal/protocol"
)

// LoadMCPView 只读浏览不占用空闲许可，不能通过读取隐式连接或共享。
func (s *ChatSession) LoadMCPView(ctx context.Context) (protocol.MCPView, error) {
	if s.runtime.mcp == nil {
		return protocol.MCPView{}, nil
	}
	v, err := s.runtime.mcp.LoadView(ctx)
	s.mu.Lock()
	v.Busy = !s.runningLocked() || !s.interactive || s.appendAdmissions != 0 || s.workModePending || s.resumePermit != nil
	s.mu.Unlock()
	v.Busy = v.Busy || s.runtime.active.Load() || s.runtime.agents.busy() || s.runtime.commands.busy()
	return v, err
}

type mcpChange struct {
	permit  *ResumePermit
	publish func() bool
}

func (c loopCommandRequest) controlsMCP(p *ResumePermit) bool {
	return p != nil && (p.intent == mcpAdministration || p.intent == mcpRetirement) && c.command.Kind() == protocol.CommandManageMCP &&
		c.mcpChange != nil && c.mcpChange.permit == p && c.mcpChange.publish != nil && (p.intent == mcpRetirement) == c.command.MCPControl().ReadOnlyPlanAction()
}

func (s *ChatSession) ManageMCP(ctx context.Context, cmd protocol.Command) (protocol.MCPReceipt, error) {
	control := cmd.MCPControl()
	reply := protocol.MCPReceipt{RequestID: cmd.RequestID(), Action: control.Action}
	if ctx == nil || cmd.Kind() != protocol.CommandManageMCP || cmd.Validate() != nil || s.runtime.mcp == nil {
		return reply, fault.New(fault.CodeInvalidInput, "invalid MCP request")
	}
	intent := mcpAdministration
	if control.ReadOnlyPlanAction() {
		intent = mcpRetirement
	}
	permit, e := s.reserveIdle(ctx, intent)
	if e != nil {
		return reply, e
	}
	defer permit.Release(context.Background())
	err := s.runtime.mcp.Manage(ctx, control, func(publish func() bool) error {
		req := loopCommandRequest{command: cmd, hostStopped: s.stop, mcpChange: &mcpChange{permit: permit, publish: publish}}
		result, err := s.loop.submitRequest(ctx, req)
		if err != nil {
			return err
		}
		if result.Status() != protocol.CommandStatusAccepted {
			return fault.New(fault.CodeSessionBusy, "MCP operation expired")
		}
		reply.Generation = control.Expected + 1
		return nil
	})
	return reply, err
}

func (state *agentLoopRunState) manageMCP(req loopCommandRequest) {
	if !req.controlsMCP(state.resumePermit) || signalClosed(req.cancelled) || state.hostClosed(req.hostStopped) || !req.mcpChange.publish() {
		state.reject(req, protocol.ControlErrorSessionBusy, true)
		return
	}
	result, _ := protocol.NewAcceptedCommandResult(req.command, protocol.CommandDispositionResolving)
	state.emitResult(req, result)
	state.completeRequest(req.command.RequestID())
}
