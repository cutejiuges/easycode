package runtime

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

type postHookCall struct {
	plan           domain.PostHookPlan
	route          domain.PostHookRoute
	stopCode       domain.HookCode
	declarations   []domain.HookDeclaration
	trusted        bool
	finished       []domain.HookFinished
	terminal       *domain.PostHookTerminal
	history        session.ReplayedPostHooks
	detailSequence uint64
}

func (tg *toolTurnState) preparePostHooks(ctx context.Context, emit Emitter, turn domain.TurnID, inv tool.Invocation) (*postHookCall, domain.HookCode, error) {
	r := tg.session
	call := tg.toolCalls[inv.InvocationID()]
	ds := call.postChecks
	preSlots := 0
	if call.pre != nil {
		preSlots = domain.ModelFeedbackCount(call.pre.Plan.Hooks)
	}
	if len(ds) == 0 && preSlots == 0 {
		return nil, domain.HookOK, nil
	}
	if len(ds) > 0 && r.interactiveApprovals {
		if code := call.hookConfig.preflight(ctx); code != domain.HookOK {
			return nil, code, nil
		}
	}
	model := preSlots > 0
	for _, d := range ds {
		model = model || d.Reference.Feedback == domain.HookFeedbackModel
	}
	allowance, err := tg.resultAllowance(inv.Capability())
	if err != nil {
		return nil, domain.HookConfigInvalid, err
	}
	if tg.resultBudget == nil {
		return nil, domain.HookConfigInvalid, errors.New("post hooks require result budget owner")
	}
	ticket, err := tg.resultBudget.Reserve(inv.Capability(), model)
	if err != nil {
		return nil, domain.HookConfigInvalid, err
	}
	tg.resultTicket = ticket
	tg.resultTicketInvocation = inv.InvocationID()
	tg.resultTicketCapability = inv.Capability()
	tg.resultTicketPost = len(ds) > 0
	if len(ds) == 0 {
		return nil, domain.HookOK, nil
	}
	var branches []domain.PostHookBranch
	for _, event := range []domain.HookEvent{domain.HookPostToolUse, domain.HookPostToolUseFailure} {
		var refs []domain.HookReference
		for _, d := range ds {
			if d.Reference.Event == event {
				refs = append(refs, d.Reference)
			}
		}
		if len(refs) == 0 {
			continue
		}
		branch, err := domain.NewPostHookBranch(event, refs, max(0, ticket.Reservation()-domain.PreFeedbackMinimum(preSlots)))
		if err != nil {
			return nil, domain.HookConfigInvalid, err
		}
		branches = append(branches, branch)
	}
	plan, err := domain.NewPostHookPlan(string(inv.InvocationID()), domain.HookCapability(inv.Capability()), branches, allowance, ticket.Reservation(), preSlots)
	if err != nil {
		return nil, domain.HookConfigInvalid, err
	}
	draft, err := session.NewToolPostHookPlannedDraft(turn, plan)
	if err != nil {
		return nil, domain.HookConfigInvalid, err
	}
	state := &postHookCall{plan: plan, declarations: append([]domain.HookDeclaration(nil), ds...)}
	if err = tg.appendPostFacts(ctx, turn, state, protocol.PostHookPlanned, []session.RecordDraft{draft}); err != nil {
		if !r.poisoned.Load() && !r.journal.Poisoned() {
			if abortErr := ticket.AbortReservation(); abortErr != nil {
				return nil, domain.HookConfigInvalid, abortErr
			}
			tg.resetResultTicket()
		}
		code := domain.HookConfigInvalid
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			code = domain.HookCancelled
		}
		return nil, code, err
	}
	call.post = state
	if !r.interactiveApprovals {
		return state, domain.HookTrustRequired, nil
	}
	for _, d := range ds {
		if ctx.Err() != nil {
			return state, domain.HookCancelled, nil
		}
		code, err := r.trustHook(ctx, emit, turn, plan.Target(), plan.Digest, d)
		if err != nil {
			return state, domain.HookTrustDenied, err
		}
		if code != domain.HookOK {
			return state, code, nil
		}
	}
	state.trusted = true
	return state, domain.HookOK, nil
}

func (r *Runtime) postHookInput(turn domain.TurnID, inv tool.Invocation, result tool.InvocationResult, workspace string) (domain.HookInput, error) {
	base, err := r.hookInput(turn, inv, workspace)
	if err != nil {
		return domain.HookInput{}, err
	}
	if result.Status() == tool.ResultError || result.Status() == tool.ResultConflict {
		return domain.NewFailureHookInput(base.SessionID, base.ThreadID, base.TurnID, base.ToolUseID, base.ToolName, base.CWD, base.Input, result.Code())
	}
	var response domain.HookToolResponse
	switch result.Capability() {
	case tool.CapabilityPatch:
		m := result.PatchMetadata()
		response, err = domain.NewHookPatchResponse(domain.HookPatchMetadata{FilePath: m.RelativePath(), ReplacementCount: m.ReplacementCount(), AddedLines: m.AddedLines(), RemovedLines: m.RemovedLines()})
	case tool.CapabilityWrite:
		m := result.WriteMetadata()
		response, err = domain.NewHookWriteResponse(domain.HookWriteMetadata{FilePath: m.RelativePath(), Operation: string(m.Operation()), Bytes: int64(m.Bytes()), Lines: m.Lines(), CreatedDirectories: m.CreatedDirectories()})
	case tool.CapabilityExec:
		m := result.ExecMetadata()
		exit, known := m.ExitCode()
		response, err = domain.NewHookExecResponse(domain.HookExecMetadata{Workdir: m.Workdir(), ExitKnown: known, ExitCode: exit, StdoutBytes: m.Stdout().ObservedBytes(), StderrBytes: m.Stderr().ObservedBytes(), OutputTruncated: m.OutputTruncated(), TimedOut: m.TimedOut(), Cancelled: m.Cancelled()})
	default:
		return domain.HookInput{}, domain.HookConfigInvalid
	}
	if err != nil {
		return domain.HookInput{}, err
	}
	return domain.NewPostHookInput(base.SessionID, base.ThreadID, base.TurnID, base.ToolUseID, base.ToolName, base.CWD, base.Input, response)
}

func postFeedback(state *postHookCall) []domain.FrozenHookFeedback {
	feedback := make([]domain.FrozenHookFeedback, 0, len(state.finished)+domain.MaxHookMatches)
	for _, f := range state.finished {
		feedback = append(feedback, f.Feedback)
	}
	if state.terminal != nil {
		feedback = append(feedback, state.terminal.SuffixFeedback...)
	}
	return feedback
}
func postSuffix(state *postHookCall, code domain.HookCode, preBytes int) ([]domain.FrozenHookFeedback, error) {
	prior := postFeedback(state)
	suffix := make([]domain.FrozenHookFeedback, 0)
	for i := len(state.finished); i < len(state.branch().Hooks); i++ {
		ref := state.branch().Hooks[i]
		if ref.Feedback != domain.HookFeedbackModel {
			continue
		}
		id, _ := domain.NewPostHookRunIdentity(state.plan, state.event(), i)
		f, err := domain.NewFrozenHookFeedback(id, ref, domain.HookFeedbackCode, "", code, 1)
		if err != nil {
			return nil, err
		}
		before, err := tool.RenderPostFeedback(prior)
		if err != nil {
			return nil, err
		}
		prior = append(prior, f)
		after, err := tool.RenderPostFeedback(prior)
		if err != nil || len(after)+preBytes > state.plan.Reservation {
			return nil, errors.New("post hook suffix reservation violated")
		}
		f.BudgetDelta = len(after) - len(before)
		prior[len(prior)-1] = f
		suffix = append(suffix, f)
	}
	return suffix, nil
}

func (tg *toolTurnState) completePostHooks(ctx context.Context, turn domain.TurnID, result tool.InvocationResult, state *postHookCall, disposition domain.PostHookDisposition, code domain.HookCode, origin string, prefix []session.RecordDraft) error {
	r := tg.session
	suffix := []domain.FrozenHookFeedback{}
	if origin == "execution" && state.branch().Event.Post() && state.trusted && state.branch().Delivery == domain.HookDeliveryAvailable {
		var err error
		suffix, err = postSuffix(state, code, result.PreFeedbackBytes())
		if err != nil {
			return err
		}
	}
	feedback := append(postFeedback(state), suffix...)
	text, err := tool.RenderPostFeedback(feedback)
	if err != nil {
		return err
	}
	budget, err := domain.NewPostHookBudget(state.plan.Allowance, state.plan.Reservation, result.Budget().ActualBytes(), result.PreFeedbackBytes(), len(text))
	if err != nil {
		return err
	}
	terminal, err := domain.NewPostHookTerminal(state.plan, state.route, origin, disposition, code, len(state.finished), suffix, budget, domain.HookDigest([]byte(text)))
	if err != nil {
		return err
	}
	draft, err := session.NewToolPostHookCompletedDraft(turn, terminal)
	if err != nil {
		return err
	}
	if err = tg.appendPostFacts(context.WithoutCancel(ctx), turn, state, protocol.PostHookCompleted, append(prefix, draft)); err != nil {
		return err
	}
	if tg.resultTicket != nil {
		delta := 0
		if len(prefix) > 0 {
			delta += state.finished[len(state.finished)-1].Feedback.BudgetDelta
		}
		for _, f := range suffix {
			delta += f.BudgetDelta
		}
		if err = tg.resultTicket.CommitFeedback(state.detailSequence, delta); err != nil {
			r.poisoned.Store(true)
			return err
		}
		if err = tg.closeResultTicket(); err != nil {
			r.poisoned.Store(true)
			return err
		}
	}
	state.terminal = &terminal
	activityState := protocol.HookActivityCompleted
	switch disposition {
	case domain.PostHookSkipped:
		activityState = protocol.HookActivitySkipped
	case domain.PostHookCancelled:
		activityState = protocol.HookActivityState(domain.HookCancel)
	case domain.PostHookUncertain:
		activityState = protocol.HookActivityState(domain.HookUncertain)
	}
	branch := state.branch()
	if len(branch.Hooks) == 0 {
		return nil
	}
	ref := branch.Hooks[min(len(state.finished), len(branch.Hooks)-1)]
	if disposition == domain.PostHookCompleted && code != domain.HookOK {
		for _, f := range state.finished {
			if f.Result.Code == code {
				ref = f.Feedback.Reference
				break
			}
		}
	}
	r.emitHookActivity(tg.emit, turn, protocol.HookActivityPayload{Target: state.plan.Target(), PlanDigest: state.plan.Digest, Reference: ref, State: activityState, Code: code})
	return nil
}

// runPostHooks 只按已提交的准入和结果选择一次分支。同步与后台读取同一份冻结输入。
func (tg *toolTurnState) runPostHooks(ctx context.Context, turn domain.TurnID, inv tool.Invocation, result tool.InvocationResult) error {
	r := tg.session
	call := tg.toolCalls[inv.InvocationID()]
	post := call.post
	if post != nil && post.terminal != nil {
		return nil
	}
	route, err := tool.SelectPostHookRoute(result, call.admission)
	if err != nil {
		return err
	}
	if post != nil {
		post.route = route
	}
	event, selected := route.Event()
	cfg := call.hookConfig
	async := selected && r.interactiveApprovals && cfg.snapshot.HasAsync(event)
	var input domain.HookInput
	var inputErr error
	if selected && ctx.Err() == nil && (async || post != nil && len(post.branch().Hooks) > 0) {
		input, inputErr = r.postHookInput(turn, inv, result, cfg.workspace)
	}
	if post != nil {
		if err := tg.runSynchronousPost(ctx, turn, result, call, input, inputErr); err != nil {
			return err
		}
	}
	if !async || ctx.Err() != nil || inputErr != nil {
		return nil
	}
	target, _ := domain.NewToolHookTarget(string(inv.InvocationID()), domain.HookCapability(inv.Capability()))
	return r.dispatchAsync(ctx, cfg, target, input, nil)
}

// skipUnselectedPost 只结算已冻结的计划和预留额度，不启动同步或后台检查。
func (tg *toolTurnState) skipUnselectedPost(ctx context.Context, turn domain.TurnID, result tool.InvocationResult, state *postHookCall) error {
	code := domain.HookToolNotSuccessful
	if state.stopCode == domain.HookTrustDenied || state.stopCode == domain.HookTrustRequired {
		code = state.stopCode
	}
	return tg.completePostHooks(ctx, turn, result, state, domain.PostHookSkipped, code, "execution", nil)
}

func (tg *toolTurnState) runSynchronousPost(ctx context.Context, turn domain.TurnID, result tool.InvocationResult, call *toolExecutionCall, input domain.HookInput, inputErr error) error {
	r := tg.session
	state := call.post
	complete := func(disposition domain.PostHookDisposition, code domain.HookCode, prefix []session.RecordDraft) error {
		return tg.completePostHooks(ctx, turn, result, state, disposition, code, "execution", prefix)
	}
	if state.route == domain.PostHookRouteNone {
		return tg.skipUnselectedPost(ctx, turn, result, state)
	}
	if len(state.branch().Hooks) == 0 {
		return complete(domain.PostHookSkipped, domain.HookEventUnmatched, nil)
	}
	if !state.trusted {
		return errors.New("post hook trust is incomplete")
	}
	if ctx.Err() != nil {
		if err := complete(domain.PostHookCancelled, domain.HookCancelled, nil); err != nil {
			return err
		}
		return fault.Wrap(fault.CodeUserCancelled, "post hook cancelled", ctx.Err())
	}
	if inputErr != nil {
		if errors.Is(inputErr, domain.HookInputLimit) {
			return complete(domain.PostHookSkipped, domain.HookInputLimit, nil)
		}
		return inputErr
	}
	remaining := call.hookRemaining
	declarations := make([]domain.HookDeclaration, 0, len(state.branch().Hooks))
	for _, d := range state.declarations {
		if d.Reference.Event == state.event() {
			declarations = append(declarations, d)
		}
	}
	for ordinal := len(state.finished); ordinal < len(declarations); ordinal++ {
		if ctx.Err() != nil {
			if err := complete(domain.PostHookCancelled, domain.HookCancelled, nil); err != nil {
				return err
			}
			return fault.Wrap(fault.CodeUserCancelled, "post hook cancelled", ctx.Err())
		}
		if remaining <= 0 {
			return complete(domain.PostHookSkipped, domain.HookExecutionBudgetExhausted, nil)
		}
		d := declarations[ordinal]
		id, _ := domain.NewPostHookRunIdentity(state.plan, state.event(), ordinal)
		started, _ := session.NewHookExecutionStartedDraft(turn, id)
		if err := tg.appendPostFacts(ctx, turn, state, protocol.PostHookStarted, []session.RecordDraft{started}); err != nil {
			if (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && !r.journal.Poisoned() {
				if completeErr := complete(domain.PostHookCancelled, domain.HookCancelled, nil); completeErr != nil {
					return completeErr
				}
			}
			return err
		}
		r.emitHookActivity(tg.emit, turn, protocol.HookActivityPayload{Target: state.plan.Target(), PlanDigest: state.plan.Digest, Reference: d.Reference, State: "checking", Code: domain.HookOK})
		reportCheck := r.background.trackCheck(id, d)
		execution, left := call.hookConfig.runTimedHook(ctx, remaining, id, d, input)
		remaining = left
		call.hookRemaining = remaining
		frozen, err := tool.FreezePostFeedback(state.plan, postFeedback(state), execution.Result, execution.Feedback, result.PreFeedbackBytes())
		if err != nil {
			return err
		}
		finished, err := session.NewHookExecutionFinishedDraft(turn, frozen)
		if err != nil {
			return err
		}
		state.finished = append(state.finished, frozen)
		resultStatus := frozen.Result.Status
		final := ordinal == len(declarations)-1 || resultStatus == domain.HookCancel || resultStatus == domain.HookUncertain
		if final {
			disposition, code := domain.PostHookCompleted, domain.HookOK
			for _, f := range state.finished {
				if code == domain.HookOK && f.Result.Code != domain.HookOK {
					code = f.Result.Code
				}
			}
			if resultStatus == domain.HookCancel {
				disposition, code = domain.PostHookCancelled, domain.HookCancelled
			}
			if resultStatus == domain.HookUncertain {
				disposition, code = domain.PostHookUncertain, domain.HookOutcomeUncertain
			}
			err = complete(disposition, code, []session.RecordDraft{finished})
		} else {
			err = tg.appendPostFacts(context.WithoutCancel(ctx), turn, state, protocol.PostHookFinished, []session.RecordDraft{finished})
			if err == nil && tg.resultTicket != nil {
				err = tg.resultTicket.CommitFeedback(state.detailSequence, frozen.Feedback.BudgetDelta)
			}
		}
		if err != nil {
			r.poisoned.Store(true)
			return err
		}
		if !final {
			r.emitHookActivity(tg.emit, turn, protocol.HookActivityPayload{Target: state.plan.Target(), PlanDigest: state.plan.Digest, Reference: d.Reference, State: protocol.HookActivityState(resultStatus), Code: frozen.Result.Code, StdoutBytes: frozen.Result.StdoutBytes, StderrBytes: frozen.Result.StderrBytes})
		}
		reportCheck(frozen.Result)
		if resultStatus == domain.HookUncertain {
			r.poisoned.Store(true)
			return confirmedToolUncertainty{fault.New(fault.CodeSessionWrite, "post hook cleanup is uncertain")}
		}
		if resultStatus == domain.HookCancel {
			return fault.Wrap(fault.CodeUserCancelled, "post hook cancelled", context.Canceled)
		}
	}
	return nil
}

// event 和 branch 只读取已选事实，不从当前取消状态推测事件。
func (s *postHookCall) event() domain.HookEvent       { event, _ := s.route.Event(); return event }
func (s *postHookCall) branch() domain.PostHookBranch { b, _ := s.plan.Branch(s.event()); return b }
