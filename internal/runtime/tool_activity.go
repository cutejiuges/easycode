package runtime

import (
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

func activityForInvocation(invocation tool.Invocation) protocol.ToolActivityPayload {
	return tool.ProjectActivity(invocation)
}

func (tg *toolGroup) toolStarted(turn domain.TurnID, invocation tool.Invocation) (protocol.Event, error) {
	p := activityForInvocation(invocation)
	p.Status = "running"
	if p.Tool == protocol.ToolAgent {
		p.AgentChild = tg.toolCalls[invocation.InvocationID()].agent.Link.Child
	}
	event, err := protocol.NewToolStarted(p)
	if err != nil {
		tg.session.blockExecution()
		return protocol.Event{}, err
	}
	return tg.session.decorate(event, turn), nil
}

// notifyToolResult 只在 result Sync 成功后发布；进度永远不能替代此终态。
func (tg *toolGroup) notifyToolResult(turn domain.TurnID, result tool.InvocationResult, sequence uint64, evidence tool.InputResultEvidence) error {
	runtime := tg.session
	if err := tg.installTaskProgress(turn, result, sequence); err != nil {
		return err
	}
	if runtime.toolHistory != nil {
		if err := runtime.toolHistory.ToolResult(sequence, result, evidence); err != nil {
			runtime.blockExecution()
			return err
		}
	}
	if tg.emit == nil {
		return nil
	}
	// 与历史投影共用已核对的输入选择，拒绝时展示原始调用，放行时展示生效输入。
	invocation, err := evidence.Selection().ResultInvocation()
	if err != nil {
		runtime.blockExecution()
		return err
	}
	p := activityForInvocation(invocation)
	p.Status, p.Code = string(result.Status()), result.Code()
	if receipt := result.AgentResult().Receipt; receipt != nil {
		p.AgentStats = &receipt.Stats
	}
	if result.Capability() == tool.CapabilityRead {
		p.Target = result.ReadMetadata().RelativePath()
	}
	if result.Capability() == tool.CapabilityExec {
		m := result.ExecMetadata()
		p.ElapsedMillis = m.DurationMillis()
		p.StdoutBytes = m.Stdout().ObservedBytes()
		p.StderrBytes = m.Stderr().ObservedBytes()
		p.ExitCode, p.ExitKnown = m.ExitCode()
		p.Truncated = m.OutputTruncated()
	} else {
		p.Truncated = result.Budget().Reason() == tool.BudgetShortened
	}
	preview := tool.ActivityText(result.Preview().Text(), 4096)
	if result.Capability() == tool.CapabilityQuestion {
		preview = tool.QuestionResultSummary(result)
	}
	if result.Capability() == tool.CapabilitySkill {
		preview = tool.SkillResultSummary(result)
	}
	terminal := protocol.ToolTerminalPayload{ToolActivityPayload: p, ResultPreview: preview}
	switch result.Capability() {
	case tool.CapabilityMCP:
		terminal.MCP = tool.ProjectOutputSaving(result.MCPMetadata().Saving, 0)
	case tool.CapabilityExec:
		m := result.ExecMetadata()
		terminal.Stdout = tool.ProjectOutputSaving(m.StdoutSaving(), m.Stdout().ObservedBytes())
		terminal.Stderr = tool.ProjectOutputSaving(m.StderrSaving(), m.Stderr().ObservedBytes())
	case tool.CapabilityGlob, tool.CapabilityGrep:
		terminal.Search = tool.ProjectOutputSaving(result.SearchSaving(), 0)
	}
	event, err := protocol.NewToolTerminal(terminal)
	if err != nil {
		return err
	}
	tg.emit(runtime.decorate(event, turn))
	return nil
}
