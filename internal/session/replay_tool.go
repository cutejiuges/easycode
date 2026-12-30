package session

import (
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

func (c *replayCursor) acceptToolFact(batch []Record) error {
	active := c.active
	if active != nil && active.cancelledWait && batch[0].EventKind != EventToolCallResult {
		return replayCorrupt("tool work after cancelled wait")
	}
	switch batch[0].EventKind {
	case EventToolPostHookPlanned, EventToolPostHookCompleted, EventToolHookGatePlanned, EventHookExecutionStarted, EventHookExecutionFinished, EventToolHookGateDecided:
		if active == nil {
			return replayCorrupt("hook facts outside active turn")
		}
		return active.acceptHookBatch(batch)
	case EventToolExecutionStarted:
		if active == nil || len(batch) != 1 || batch[0].TurnID != active.turnID {
			return replayCorrupt("tool_execution_started placement is invalid")
		}
		return c.acceptStarted(batch[0])
	case EventToolApprovalDecided:
		if active == nil || !batchHasTurn(batch, active.turnID) || (len(batch) != 1 && len(batch) != 2) {
			return replayCorrupt("tool approval placement is invalid")
		}
		return active.acceptApproval(batch)
	case EventToolCallResult:
		if active == nil || (len(batch) != 1 && (len(batch) != 2 || batch[1].EventKind != EventToolPostHookCompleted)) || !batchHasTurn(batch, active.turnID) {
			return replayCorrupt("tool_call_result placement is invalid")
		}
		if err := active.acceptResult(batch[0]); err != nil {
			return err
		}
		if len(batch) == 2 {
			return active.acceptPostHookBatch(batch[1:])
		}
	default:
		return replayCorrupt("session record placement is invalid")
	}
	return nil
}

func acceptToolOutputs(plan *replayAccumulator, active *activeReplayTurn, record Record) error {
	if active.position.phase != awaitingToolOutputs {
		return replayCorrupt("tool output commit placement is invalid")
	}
	for _, call := range active.position.calls {
		if !callComplete(call) {
			return replayCorrupt("tool output commit appears before all results")
		}
	}
	state := ToolOutputsPaired
	var outputs []tool.ModelOutput
	if plan.projectHistory {
		outputs = make([]tool.ModelOutput, len(active.position.calls))
	}
	for i, call := range active.position.calls {
		evidence, evidenceErr := call.InputResultEvidence()
		if evidenceErr != nil {
			return replayCorrupt("invalid input result evidence")
		}
		var feedback []domain.FrozenHookFeedback
		if call.PostHooks != nil {
			feedback = call.PostHooks.Feedback()
		}
		var output tool.ModelOutput
		var err error
		if call.PostHooks != nil {
			var selection tool.PostHookSelection
			selection, err = call.PostHooks.Selection(call)
			if err == nil {
				output, err = tool.NewPostModelOutput(call.Result, evidence, selection, feedback)
			}
		} else {
			output, err = tool.NewModelOutput(call.Result, evidence)
		}
		if err != nil {
			return replayCorrupt("invalid model output evidence")
		}
		if call.OutcomeUncertain() {
			state = ToolOutputsPairedUncertain
		}
		if plan.projectHistory {
			outputs[i] = output
		}
	}
	commit, err := DecodeNativeCommitPayload(record)
	if err != nil || (commit.Async != nil || commit.Agent != nil) {
		return replayCorrupt("provider native commit payload is invalid")
	}
	plan.recordNative(NativeCommitRecord{
		ToolOutputs: outputs, Sequence: record.Sequence, TurnID: active.turnID, Role: domain.NativeCommitToolOutputs, Commit: commit,
	})
	if plan.command.call != nil {
		plan.command.paired = true
	}
	if plan.agent.pending() {
		plan.agent.paired = true
	}
	active.position = replayPosition{phase: pairedToolOutputs, outputs: state, closeOnly: active.position.closeOnly}
	active.lastSequence = record.Sequence
	return nil
}

func (c *replayCursor) acceptStarted(record Record) error {
	active := c.active
	if active.position.phase != awaitingToolOutputs {
		return replayCorrupt("tool_execution_started has no pending call")
	}
	payload, err := DecodeToolExecutionStartedPayload(record)
	if err != nil {
		return replayCorrupt("tool_execution_started payload is invalid")
	}
	for index := range active.position.calls {
		call := &active.position.calls[index]
		if call.Invocation.InvocationID() != payload.InvocationID {
			continue
		}
		if active.workspaceBlocks(call) {
			return replayCorrupt("mutation overlaps background work")
		}
		if call.State != ReplayedToolCallReady || call.Hooks != nil && (call.Hooks.Decision == nil || call.Hooks.Decision.Status != domain.HookContinue) {
			return replayCorrupt("tool execution order is invalid")
		}
		if call.Invocation.Capability().Exclusive() {
			if call.Invocation.Capability().RequiresApproval() && (call.ApprovalSequence == 0 || (call.ApprovalOutcome != tool.ApprovalOutcomeAllowOnce && call.ApprovalOutcome != tool.ApprovalOutcomeAllowSession && call.ApprovalOutcome != tool.ApprovalOutcomeAllowFromSession)) {
				return replayCorrupt("exclusive execution started without approval")
			}
			if payload.Agent != nil {
				call.Agent = *payload.Agent
			}
			paired, e := exclusiveStart(active.position.calls, index, record.Sequence)
			if e != nil {
				return e
			}
			if paired && !active.budget.CanPairAgents() {
				return replayCorrupt("insufficient subagent preview budget")
			}
		} else if err := validateReadStartOrder(active.position.calls, index, record.Sequence); err != nil {
			return replayCorrupt(err.Error())
		}
		if (payload.Agent != nil) != (call.Invocation.Capability() == tool.CapabilityAgent) {
			return replayCorrupt("agent start mismatch")
		}
		if payload.Agent != nil {
			allowance, e := active.budget.Allowance(tool.CapabilityAgent)
			if e != nil || active.budget.BodyExhausted() || !call.matchesAgent() || call.Agent.Allowance != allowance || active.agentStarts >= domain.MaxAgentStarts {
				return replayCorrupt("invalid agent admission")
			}
			if !c.claimThread(call.Agent.Child) {
				return replayCorrupt("repeated subagent identity")
			}
			active.agentStarts++
		}
		call.State = ReplayedToolCallStarted
		call.StartedSequence = record.Sequence
		active.lastSequence = record.Sequence
		return nil
	}
	return replayCorrupt("tool_execution_started is duplicated")
}

// validateReadStartOrder 约束同一只读段先完成全部准入，已收口的独占调用划分相邻段。
func validateReadStartOrder(calls []ReplayedToolCall, index int, sequence uint64) error {
	for previous := index - 1; previous >= 0; previous-- {
		prior := calls[previous]
		if prior.Invocation.Capability().Exclusive() {
			if completed := callCompletionSequence(prior); completed == 0 || completed >= sequence {
				return fmt.Errorf("read execution crossed an unfinished exclusive call")
			}
			break
		}
		if prior.StartedSequence == 0 || prior.StartedSequence >= sequence {
			return fmt.Errorf("read execution order is invalid")
		}
		if prior.ResultSequence != 0 && prior.ResultSequence <= sequence {
			return fmt.Errorf("read result preceded group admission")
		}
	}
	return nil
}

func (active *activeReplayTurn) acceptApproval(batch []Record) error {
	payload, err := DecodeToolApprovalDecidedPayload(batch[0])
	if err != nil {
		return replayCorrupt("tool approval payload is invalid")
	}
	for index := range active.position.calls {
		call := &active.position.calls[index]
		if call.Invocation.InvocationID() != payload.InvocationID {
			continue
		}
		if active.agent.pending() || active.command != nil && active.command.call != nil {
			return replayCorrupt("approval overlaps background work")
		}
		if !call.Invocation.Capability().RequiresApproval() || call.State != ReplayedToolCallReady || call.ApprovalSequence != 0 || call.Hooks != nil && (call.Hooks.Decision == nil || call.Hooks.Decision.Status != domain.HookContinue) {
			return replayCorrupt("tool approval does not match a pending exclusive call")
		}
		effective, effectiveErr := call.ResultInvocation()
		if effectiveErr != nil {
			return replayCorrupt("approval has no selected input")
		}
		if v, ok := effective.MCP(); ok {
			allowance, e := active.budget.Allowance(tool.CapabilityMCP)
			target, fp, err := v.Approval(allowance)
			if e != nil || active.budget.BodyExhausted() || err != nil || payload.Metadata.MCP == nil || *payload.Metadata.MCP != target || payload.Fingerprint != fp {
				return replayCorrupt("MCP approval differs from frozen candidate")
			}
			if payload.Outcome != tool.ApprovalOutcomeAllowOnce {
				if len(batch) != 2 {
					return replayCorrupt("MCP decision lacks matching result")
				}
				result, err := DecodeToolCallResultPayload(batch[1])
				code := "approval_denied"
				if payload.Source == ApprovalSourceMCPInvalidation {
					code = "mcp_definition_changed"
				} else if payload.Outcome == tool.ApprovalOutcomeAbort {
					code = "user_aborted"
				}
				if err != nil || result.Code != code {
					return replayCorrupt("MCP decision and result disagree")
				}
			}
		} else {
			metadata, err := NewApprovalMetadata(effective)
			if err != nil || payload.Metadata.RelativePath == nil || *metadata.RelativePath != *payload.Metadata.RelativePath || metadata.Capability != payload.Metadata.Capability || metadata.TimeoutMillis != payload.Metadata.TimeoutMillis {
				return replayCorrupt("tool approval metadata does not match invocation")
			}
		}
		if call.Invocation.Capability() == tool.CapabilityExec && (payload.Source == ApprovalSourcePolicy || payload.Source == ApprovalSourceSessionGrant) {
			return replayCorrupt("Exec approval source is invalid")
		}
		if call.Invocation.Capability() == tool.CapabilityExec && (payload.Outcome == tool.ApprovalOutcomeAllowSession || payload.Outcome == tool.ApprovalOutcomeAllowFromSession) {
			return replayCorrupt("Exec cannot use session approval")
		}
		for previous := 0; previous < index; previous++ {
			if !callComplete(active.position.calls[previous]) {
				return replayCorrupt("tool approval crossed an unfinished call")
			}
		}
		if call.Invocation.Capability().SupportsToolHooks() {
			if err := active.runs.tools[string(payload.InvocationID)].acceptDecision(*call, payload); err != nil {
				return err
			}
		}
		if payload.Hook != nil && payload.Outcome == tool.ApprovalOutcomeDeny {
			if len(batch) != 2 {
				return replayCorrupt("permission denial lacks result")
			}
			result, err := DecodeToolCallResultPayload(batch[1])
			if err != nil || result.Code != string(payload.Hook.Code) {
				return replayCorrupt("permission denial result mismatch")
			}
		}
		call.ApprovalSequence = batch[0].Sequence
		call.ApprovalOutcome = payload.Outcome
		call.CandidateFingerprint = payload.Fingerprint
		active.lastSequence = batch[len(batch)-1].Sequence
		allowed := payload.Outcome == tool.ApprovalOutcomeAllowOnce || payload.Outcome == tool.ApprovalOutcomeAllowSession || payload.Outcome == tool.ApprovalOutcomeAllowFromSession
		if allowed {
			if len(batch) != 1 {
				return replayCorrupt("allow approval batch is invalid")
			}
			return nil
		}
		if len(batch) != 2 || batch[1].EventKind != EventToolCallResult {
			return replayCorrupt("denied approval must share its result batch")
		}
		return active.acceptResult(batch[1])
	}
	return replayCorrupt("tool approval invocation is unknown")
}

func (active *activeReplayTurn) acceptResult(record Record) error {
	if active.position.phase != awaitingToolOutputs {
		return replayCorrupt("tool_call_result has no pending call")
	}
	payload, err := DecodeToolCallResultPayload(record)
	if err != nil {
		return replayCorrupt("tool_call_result payload is invalid")
	}
	for index := range active.position.calls {
		call := &active.position.calls[index]
		if call.State == ReplayedToolCallResult {
			if !callComplete(*call) {
				return replayCorrupt("tool result crossed unfinished post hooks")
			}
			continue
		}
		if call.Invocation.InvocationID() != payload.InvocationID {
			return replayCorrupt("tool result order is invalid")
		}
		effective, effectiveErr := call.ResultInvocation()
		if effectiveErr != nil {
			return replayCorrupt("result has no input selection")
		}
		result, decodeErr := payload.Domain(effective)
		if decodeErr != nil {
			return replayCorrupt("tool_call_result does not match ready call")
		}
		// 冲突调用还在等后台委派，只允许取消这项及全部未准入后缀。
		if active.cancelledWait || active.agent.pending() && call.Invocation.Capability().WaitsForWorkspace() {
			if call.State != ReplayedToolCallReady || result.Status() != tool.ResultCancelled {
				return replayCorrupt("invalid result during cancelled wait")
			}
			active.cancelledWait = true
		}
		proofCall := *call
		proofCall.Result = result
		evidence, proofErr := proofCall.InputResultEvidence()
		if proofErr != nil {
			return replayCorrupt("tool result input evidence is invalid")
		}
		if call.Hooks != nil && call.Hooks.Decision == nil {
			return replayCorrupt("tool result preceded hook decision")
		}
		if call.Hooks != nil && call.Hooks.Decision.Status != domain.HookContinue && !validHookDeniedResult(*call, result) {
			return replayCorrupt("tool result differs from hook decision")
		}
		if call.State == ReplayedToolCallReady {
			// 恢复计划只持有最后一组调用，保留结果提交前的预算状态。
			call.preStartBudgetExhausted = active.budget.BodyExhausted()
			if call.Invocation.Capability().Exclusive() {
				if call.ApprovalSequence == 0 && !validExclusiveUnapprovedResult(*call, result) {
					return replayCorrupt("exclusive result before approval is invalid")
				}
				if call.ApprovalSequence != 0 && (call.ApprovalOutcome == tool.ApprovalOutcomeAllowOnce || call.ApprovalOutcome == tool.ApprovalOutcomeAllowSession || call.ApprovalOutcome == tool.ApprovalOutcomeAllowFromSession) {
					if !validAllowedBeforeStartResult(result) {
						return replayCorrupt("allowed tool result appears before execution start")
					}
				}
				if call.ApprovalSequence != 0 && call.ApprovalOutcome == tool.ApprovalOutcomeDeny && result.Status() != tool.ResultDenied {
					return replayCorrupt("denied exclusive result is invalid")
				}
				if call.ApprovalSequence != 0 && call.ApprovalOutcome == tool.ApprovalOutcomeAbort && result.Status() != tool.ResultCancelled {
					return replayCorrupt("aborted exclusive result is invalid")
				}
			} else if result.Status() != tool.ResultCancelled && (!call.preStartBudgetExhausted || !isBoundedBudgetRejection(result)) {
				return replayCorrupt("tool result before execution start is invalid")
			}
		}
		if call.State != ReplayedToolCallReady && call.State != ReplayedToolCallStarted {
			return replayCorrupt("tool result order is invalid")
		}
		if active.budget == nil {
			return replayCorrupt("tool result has no budget owner")
		}
		hasPre := call.Hooks != nil && domain.ModelFeedbackCount(call.Hooks.Plan.Hooks) > 0 && result.Budget().Reason() != tool.BudgetRecovery
		if call.PostHooks != nil || hasPre {
			var post *domain.PostHookPlan
			ticket := active.budgetTicket
			if call.PostHooks != nil {
				post = &call.PostHooks.Plan
			} else {
				ticket, err = active.budget.Reserve(result.Capability(), true)
				if err != nil {
					return replayCorrupt("pre feedback reservation failed")
				}
			}
			if ticket == nil || evidence.ValidatePreBudget(result, ticket.Reservation(), post) != nil || ticket.CommitBase(result.Budget()) != nil || result.PreFeedbackBytes() > 0 && ticket.CommitFeedback(record.Sequence, result.PreFeedbackBytes()) != nil {
				return replayCorrupt("tool hook result budget mismatch")
			}
			if post == nil && ticket.Close() != nil {
				return replayCorrupt("pre feedback closure failed")
			}
		} else {
			allowance, err := active.budget.Allowance(result.Capability())
			if err != nil {
				return replayCorrupt("invalid result budget admission")
			}
			if result.Status() == tool.ResultBackgrounded && result.Budget().Allowance() != allowance {
				return replayCorrupt("handoff budget mismatch")
			}
			if result.Capability() == tool.CapabilityAgent && (!call.validAgentSettlement(result) ||
				result.Budget().Reason() != tool.BudgetRecovery && result.Budget().Allowance() != allowance) {
				return replayCorrupt("invalid agent settlement")
			}
			if result.Capability() == tool.CapabilityMCP && !validMCPSettlement(*call, result, allowance, active.budget.BodyExhausted()) {
				return replayCorrupt("MCP result differs from admission")
			}
			accounting, err := tool.NewResultBudgetMetadata(allowance, result.Budget().ActualBytes(), result.Budget().Reason())
			if err != nil || active.budget.Commit(result.Capability(), accounting) != nil {
				return replayCorrupt("tool results exceed shared budget")
			}
		}
		if result.Status() == tool.ResultBackgrounded && result.Capability() == tool.CapabilityAgent {
			if active.agent == nil || active.agent.call != nil || len(active.position.calls) != 1 || call.State != ReplayedToolCallStarted || call.Hooks != nil || call.PostHooks != nil || call.ApprovalSequence != 0 || hasPre {
				return replayCorrupt("invalid subagent handoff")
			}
			*active.agent = agentLedger{call: call, source: BackgroundAgent{Parent: call.Origin, Invocation: call.Invocation, Link: call.Agent, Started: call.StartedSequence, Receipt: record.Sequence}}
		} else if result.Status() == tool.ResultBackgrounded {
			if active.command == nil || active.command.call != nil || index != len(active.position.calls)-1 || call.State != ReplayedToolCallStarted || call.ApprovalOutcome != tool.ApprovalOutcomeAllowOnce || call.PostHooks != nil || hasPre {
				return replayCorrupt("invalid background handoff")
			}
			exec, ok := effective.Exec()
			allowance, err := tool.InputRewriteBodyAllowance(evidence.Selection(), result.Budget().Allowance())
			if err != nil || !ok {
				return replayCorrupt("invalid command allowance")
			}
			*active.command = commandLedger{call: call, command: BackgroundCommand{TurnID: active.turnID, Receipt: record.Sequence, Invocation: exec, Allowance: allowance}}
		}
		call.State = ReplayedToolCallResult
		call.ResultSequence = record.Sequence
		call.Result = result
		if result.Capability().SupportsToolHooks() {
			f := active.runs.tools[string(result.InvocationID())]
			if f.request != "" && !f.decided {
				if result.Status() != tool.ResultCancelled || result.Code() != "session_interrupted_before_approval" || len(f.checks) > 0 && f.checks[len(f.checks)-1].Result == nil {
					return replayCorrupt("permission check skipped approval")
				}
			}
			route, err := tool.SelectPostHookRoute(result, evidence.Admission())
			if err != nil {
				return replayCorrupt("invalid background post route")
			}
			f.route = route
		}
		active.artifacts.accept(result)
		if active.taskProgress != nil {
			active.taskProgress.accept(*call)
		}
		active.lastSequence = record.Sequence
		return nil
	}
	return replayCorrupt("tool_call_result is duplicated")
}

// MCP 只有接纳后的不确定性或明确的中断缺口可以使用恢复预留。
func validMCPSettlement(call ReplayedToolCall, result tool.InvocationResult, allowance int, exhausted bool) bool {
	reason := result.Budget().Reason()
	if reason == tool.BudgetRecovery {
		return result.Budget().Allowance() == tool.SafetyResultBytes && (result.Code() == "session_interrupted_before_approval" && call.State == ReplayedToolCallReady && call.ApprovalSequence == 0 ||
			result.Code() == "session_interrupted_before_execution" && call.State == ReplayedToolCallReady && call.ApprovalSequence != 0 ||
			result.Code() == "outcome_uncertain" && call.State == ReplayedToolCallStarted)
	}
	if result.Budget().Allowance() != allowance {
		return false
	}
	if result.Status() == tool.ResultSuccess {
		m := result.MCPMetadata()
		if m.Bytes > allowance {
			return reason == tool.BudgetShortened && m.Saving.Status() != tool.ArtifactNotNeeded
		}
		return reason == tool.BudgetPreserved && m.Saving.Status() == tool.ArtifactNotNeeded
	}
	switch result.Code() {
	case "session_interrupted_before_approval", "session_interrupted_before_execution":
		return false
	case "result_budget_exceeded":
		return exhausted && call.State == ReplayedToolCallReady && isBoundedBudgetRejection(result)
	case "mcp_tool_error", "mcp_rpc_error", "mcp_content_unsupported", "mcp_result_withheld", "mcp_cancelled_before_send", "outcome_uncertain", "invalid_tool_result":
		return call.State == ReplayedToolCallStarted
	case "user_aborted", "approval_denied", "cancelled", "cancelled_before_execution":
		return call.State == ReplayedToolCallReady
	default:
		return result.Code() == "mcp_unavailable" || result.Code() == "mcp_definition_changed"
	}
}

func validAllowedBeforeStartResult(result tool.InvocationResult) bool {
	if result.Status() != tool.ResultCancelled {
		return false
	}
	return result.Code() == "session_interrupted_before_execution" || result.Code() == "cancelled_before_execution"
}

func validExclusiveUnapprovedResult(call ReplayedToolCall, result tool.InvocationResult) bool {
	if result.Status() == tool.ResultError || result.Status() == tool.ResultCancelled || result.Status() == tool.ResultDenied && result.Code() == string(domain.HookTrustRequired) && call.Invocation.Capability().RequiresApproval() || validPostTrustResult(call, result) || validHookDeniedResult(call, result) {
		return true
	}
	switch call.Invocation.Capability() {
	case tool.CapabilityQuestion:
		return result.Status() == tool.ResultDenied
	case tool.CapabilityAgent:
		return result.Status() == tool.ResultDenied
	case tool.CapabilityTaskProgress:
		return result.Status() == tool.ResultDenied && result.Code() == "permission_denied"
	case tool.CapabilityWrite:
		return result.Status() == tool.ResultConflict
	default:
		return false
	}
}

func isBoundedBudgetRejection(result tool.InvocationResult) bool {
	return result.Status() == tool.ResultError && result.Code() == "result_budget_exceeded" && result.Budget().ActualBytes() <= tool.SafetyResultBytes
}
