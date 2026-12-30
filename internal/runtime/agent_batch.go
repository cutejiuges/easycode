package runtime

import (
	"context"
	"errors"
	"sync"
	"time"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/subagent"
	"easycode/internal/tool"
)

// agentCandidate 仅包含分组所需的不可变输入。试算不创建子身份或外部资源。
type agentCandidate struct {
	inv     tool.Invocation
	profile contextplan.ProviderProfile
	config  session.AgentConfig
	cost    uint64
}

func (g *toolGroup) agentCandidate(inv tool.Invocation) (agentCandidate, error) {
	input, _ := inv.Agent()
	r := g.session
	p, err := g.turn.op.profile.ForAgent(input.Role, r.budget)
	if err != nil {
		return agentCandidate{}, err
	}
	cfg, cost, err := agentConfig(r, p, input.Prompt)
	return agentCandidate{inv: inv, profile: p, config: cfg, cost: cost}, err
}

func agentFailure(inv tool.Invocation, code string) tool.InvocationResult {
	return tool.NewInvocationErrorResult(inv, tool.AgentStatus(code), code, tool.AgentFailure(code))
}

// executeAgents 返回本批实际处理区间的右边界，供调度器只取消尚未处理的后缀。
func (g *toolGroup) executeAgents(ctx context.Context, turn domain.TurnID, index int) (int, error) {
	end := index + 1
	call, err := g.exclusivePosition(turn, g.ordered[index].original)
	if err != nil {
		return end, err
	}
	if call.resultSequence != 0 {
		_, _, err = call.cachedResult()
		return end, err
	}
	allowance, err := g.resultAllowance(call.original)
	if err != nil {
		return end, err
	}
	reject := func(code string) (int, error) {
		result := agentFailure(call.original, code)
		return index + 1, errors.Join(g.persistToolResult(context.WithoutCancel(ctx), turn, &result), ctx.Err())
	}
	if ctx.Err() != nil {
		return reject("cancelled")
	}
	if g.resultBudget.BodyExhausted() {
		return reject("result_budget_exceeded")
	}
	r := g.session
	if r.agentHost == nil || g.turn == nil {
		return reject("subagent_limit_exceeded")
	}
	var candidates [2]agentCandidate
	candidates[0], err = g.agentCandidate(call.original)
	if err != nil {
		return reject("subagent_inference_unsupported")
	}
	if end < len(g.ordered) && g.ordered[end].original.Capability() == tool.CapabilityAgent && g.resultBudget.CanPairAgents() {
		next, err := g.exclusivePosition(turn, g.ordered[end].original)
		if err != nil {
			return end, err
		}
		if next.resultSequence == 0 {
			peer, err := g.agentCandidate(next.original)
			if err == nil && r.tree.CanPair(g.turn.agentBudget, candidates[0].cost, peer.cost) {
				candidates[1] = peer
				end++
			}
		}
	}
	var positions [2]subagent.Position
	for i, c := range g.ordered[index:end] {
		id, e := domain.GenerateThreadID()
		if e != nil || id == r.rootID {
			return end, errors.New("invalid subagent identity")
		}
		positions[i] = subagent.Position{Ready: c.readySequence, Child: id}
	}
	slots := r.tree.Reserve(g.turn.agentBudget, r.threadID, time.Now(), positions[:end-index]...)
	if len(slots) == 0 {
		return reject("subagent_limit_exceeded")
	}
	if len(g.ordered) == 1 && g.turn.op.profile.WorkMode() == domain.WorkModeDefault && r.agents.canOffer() {
		call.running = true
		defer func() { call.running = false }()
		if err := g.runSingle(ctx, call, candidates[0], slots[0], allowance); err != nil {
			return end, fault.Wrap(fault.CodeSessionWrite, "subagent handoff failed", err)
		}
		return end, ctx.Err()
	}
	for i, slot := range slots {
		defer slot.Release()
		c := g.ordered[index+i]
		c.running = true
		defer func() { c.running = false }()
	}
	count, err := g.runAgents(ctx, g.ordered[index:end], candidates[:len(slots)], slots, allowance)
	if err != nil {
		return index + count, fault.Wrap(fault.CodeSessionWrite, "subagent completion could not be confirmed", err)
	}
	return index + count, ctx.Err()
}

// admitAgent 只由父提交者调用。启动投影失败也必须归还已接收位置的取消收尾责任。
func (g *toolGroup) admitAgent(ctx context.Context, control subagent.ExecutionControl, c *toolExecutionCall, plan agentCandidate, sealed <-chan struct{}, slot *subagent.Reservation, allowance int) (*agentRun, error) {
	inv := plan.inv
	input, _ := inv.Agent()
	link := domain.AgentLink{Child: slot.Child(), Role: input.Role, Input: input.Digest(), Config: plan.config.Digest(), Allowance: allowance}
	c.agent = &session.AgentOrigin{
		Root: g.session.rootID, Parent: c.origin, Invocation: inv.InvocationID(),
		Call: inv.ProviderCallID(), Link: link, Config: plan.config,
	}
	admitted, err := g.admitToolExecution(ctx, c.origin.TurnID, inv)
	if !admitted {
		return nil, err
	}
	var event protocol.Event
	if err == nil && g.emit != nil {
		event, err = g.toolStarted(c.origin.TurnID, inv)
	}
	if err == nil {
		control.Invocation = string(inv.InvocationID())
	} else {
		control = subagent.ExecutionControl{}
	}
	if !slot.Confirm(sealed, control) {
		return nil, errors.New("subagent reservation lost")
	}
	if err == nil && g.emit != nil {
		g.emit(event)
		err = g.session.requireExecution()
	}
	return &agentRun{slot: slot, start: slot.Start(), trace: session.AgentTrace{Origin: *c.agent}, observeParent: g.session.observe}, err
}

type agentDelivery struct {
	index  int
	result tool.InvocationResult
	err    error
}

// runAgents 先逐项确认 started，再派发私有执行。父取消只中断执行，致命错误另行撤销提交权。
func (g *toolGroup) runAgents(ctx context.Context, calls []*toolExecutionCall, plans []agentCandidate, slots []*subagent.Reservation, allowance int) (int, error) {
	r := g.session
	execution, cancel := context.WithCancel(ctx)
	defer cancel()
	commit, seal := context.WithCancel(context.WithoutCancel(ctx))
	defer seal()
	abort := func() {
		seal()
		r.blockExecution()
		cancel()
	}
	var runs [2]*agentRun
	var children [2]context.Context
	var releaseDeadline [2]context.CancelFunc
	var failure error
	n := len(calls)
	for i, c := range calls {
		child, stop := context.WithDeadlineCause(execution, slots[i].Deadline(), errAgentTimeout)
		children[i], releaseDeadline[i] = child, stop
		runs[i], failure = g.admitAgent(child, subagent.ExecutionControl{Done: child.Done(), Cancel: stop}, c, plans[i], commit.Done(), slots[i], allowance)
		if failure != nil {
			abort()
			break
		}
		if runs[i] == nil {
			stop()
			if i == 0 && ctx.Err() == nil {
				n = 1
			}
			break
		}
	}
	done := make(chan agentDelivery, n)
	progress := make(chan protocol.AgentProgress, 2)
	var workers sync.WaitGroup
	for i, run := range runs[:n] {
		plan := plans[i]
		if run == nil {
			done <- agentDelivery{index: i, result: agentFailure(plan.inv, "cancelled")}
			continue
		}
		run.abort = abort
		run.report = func(p protocol.AgentProgress) {
			select {
			case progress <- p:
			default:
			}
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			result, err := r.executeReservedAgent(children[i], run, plan, releaseDeadline[i])
			done <- agentDelivery{index: i, result: result, err: err}
		}()
	}
	err := g.collectAgents(commit, execution, calls[:n], done, progress, abort)
	workers.Wait()
	close(done)
	close(progress)
	return n, errors.Join(failure, err)
}

// collectAgents 收到连续前缀就提交。等待提示是可撤销的发送分支，不占用有序交付通道。
func (g *toolGroup) collectAgents(commit, execution context.Context, calls []*toolExecutionCall, done <-chan agentDelivery, progress <-chan protocol.AgentProgress, abort func()) error {
	var results [2]tool.InvocationResult
	var pending chan<- runtimePublication
	var waiting runtimePublication
	var failure error
	stop := execution.Done()
	turn := calls[0].origin.TurnID
	cursor := 0
	for remaining := len(calls); remaining > 0; {
		// 等待提示只可能属于后项。前项已交回或正在停止时，优先收尾。
		if pending != nil && (len(done) != 0 || execution.Err() != nil) {
			pending = nil
		}
		select {
		case <-stop:
			stop, pending = nil, nil
		case pending <- waiting:
			pending = nil
		case p := <-progress:
			// 普通快照可能滞留在通道中，不能在可靠终态之后重新占用进度窗口。
			if execution.Err() == nil && g.emit != nil && g.toolCalls[tool.InvocationID(p.InvocationID)].resultSequence == 0 {
				if event, err := protocol.NewAgentProgress(p); err == nil {
					g.emit(g.session.decorate(event, turn))
				}
			}
		case d := <-done:
			remaining--
			if d.err != nil {
				pending = nil
				failure = errors.Join(failure, d.err)
				continue
			}
			if commit.Err() != nil || failure != nil {
				continue
			}
			results[d.index] = d.result
			if d.index > cursor && execution.Err() == nil && g.turn.op.progress != nil {
				if a := d.result.AgentResult(); a.Receipt != nil {
					p := protocol.AgentProgress{InvocationID: string(d.result.InvocationID()), Child: a.Receipt.Child, Role: a.Role, Sequence: a.Receipt.Sequence, Phase: protocol.AgentAwaitingDelivery, Stats: a.Receipt.Stats}
					if event, err := protocol.NewAgentProgress(p); err == nil {
						waiting = runtimePublication{event: g.session.decorate(event, turn)}
						pending = g.turn.op.progress
					}
				}
				continue
			}
			pending = nil
			for cursor < len(calls) && results[cursor].InvocationID() != "" && commit.Err() == nil {
				if err := g.deliverAgent(commit, calls[cursor], &results[cursor]); err != nil {
					abort()
					failure = err
					break
				}
				cursor++
			}
		}
	}
	if failure == nil && cursor != len(calls) {
		return errors.New("subagent delivery interrupted")
	}
	return failure
}

func (g *toolGroup) deliverAgent(ctx context.Context, call *toolExecutionCall, result *tool.InvocationResult) error {
	if err := g.session.requireExecution(); err != nil {
		return err
	}
	if result.AgentResult().Receipt == nil && result.Status() != tool.ResultBackgrounded {
		return g.persistToolResult(ctx, call.origin.TurnID, result)
	}
	ticket, err := g.resultBudget.Reserve(tool.CapabilityAgent, false)
	if err != nil || ticket.BaseAllowance() != result.Budget().Allowance() {
		return errors.New("subagent budget changed")
	}
	call.ticket = ticket
	return g.appendFrozenResult(ctx, call.origin.TurnID, result)
}
