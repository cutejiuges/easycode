package runtime

import (
	"context"
	"slices"
	"sync"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
)

const (
	backgroundSlots     = 4
	backgroundWaitLimit = 32
	feedbackCountLimit  = 32
	feedbackByteLimit   = 64 << 10
	deliveryByteLimit   = 16 << 10
)

// hookBackground 由回合、压缩或空闲循环依次持有写权限。命令只能回报结果。
type hookBackground struct {
	retireReason    string
	mu              sync.Mutex
	activation      string
	active, retired bool
	stopping        bool
	cancelled       domain.TurnID
	running         map[string]*hookJob
	waiting         []*hookJob
	finished        chan hookCompletion
	status          map[string]domain.HookActivitySummary
	ready           []readyFeedback
	bytes           int
}

type hookJob struct {
	notice      *domain.HookObservation
	id          domain.HookRunIdentity
	turn        domain.TurnID
	declaration domain.HookDeclaration
	input       domain.HookInput
	approval    *session.HookApprovalTarget
	config      hookExecutionConfig
	sequence    uint64
	deadline    time.Time
	detail      string
	cancel      context.CancelFunc
	invalid     bool
}
type hookCompletion struct {
	job       *hookJob
	execution domain.HookExecution
}
type readyFeedback struct {
	item domain.AsyncHookItem
	turn domain.TurnID
	size int
}

func newHookBackground() hookBackground {
	return hookBackground{running: make(map[string]*hookJob), finished: make(chan hookCompletion, backgroundSlots), status: make(map[string]domain.HookActivitySummary)}
}

// hookActivation 在首次实际操作时建立身份。管理面板的随机代次与日志身份独立。
func (r *Runtime) hookActivation() (string, error) {
	b := &r.background
	b.mu.Lock()
	id := b.activation
	b.mu.Unlock()
	if id != "" {
		return id, nil
	}
	value, err := domain.GenerateTurnID()
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	if b.activation == "" {
		b.activation = string(value)
	}
	id = b.activation
	b.mu.Unlock()
	return id, nil
}
func (r *Runtime) hookWorkBusy() bool {
	b := &r.background
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.running) > 0 || len(b.waiting) > 0 || b.stopping
}
func (r *Runtime) hookActivity(ref domain.HookReference) domain.HookActivitySummary {
	b := &r.background
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status[ref.Key()]
}
func (b *hookBackground) update(j *hookJob, phase string, code domain.HookCode) {
	key := j.declaration.Reference.Key()
	b.status[key] = domain.HookActivitySummary{Phase: phase, Code: code, Target: j.id.Target.Key(), RunID: j.id.RunID, Detail: j.detail}
}
func (b *hookBackground) syncStatus(j *hookJob, phase string, code domain.HookCode) {
	b.mu.Lock()
	b.update(j, phase, code)
	b.mu.Unlock()
}

func (r *Runtime) admitHookRun(ctx context.Context, turn domain.TurnID, id domain.HookRunIdentity, ref domain.HookReference, approval *session.HookApprovalTarget) (uint64, error) {
	if err := r.requireExecution(); err != nil {
		return 0, err
	}
	activation, err := r.hookActivation()
	if err != nil {
		return 0, err
	}
	draft, err := session.NewHookRunStartedDraft(turn, session.HookRunStarted{Identity: id, Reference: ref, ActivationID: activation, Approval: approval})
	if err != nil {
		return 0, err
	}
	records, err := r.commitHookFacts(ctx, []session.RecordDraft{draft})
	if err != nil {
		return 0, err
	}
	return records[0].Sequence, nil
}
func (r *Runtime) finishHookRun(ctx context.Context, turn domain.TurnID, result domain.HookRunResult, feedback domain.HookFeedbackCandidate) error {
	activation, err := r.hookActivation()
	if err != nil {
		return err
	}
	finished := session.HookRunFinished{ActivationID: activation, Result: result}
	if !feedback.Empty() {
		finished.Bytes = len(feedback.Content())
		finished.Digest = domain.HookDigest([]byte(feedback.Content()))
	}
	draft, err := session.NewHookRunFinishedDraft(turn, finished)
	if err != nil {
		return err
	}
	_, err = r.commitHookFacts(ctx, []session.RecordDraft{draft})
	return err
}

// skipExcess 整组跳过，不生成伪运行身份，也不暴露未匹配声明。
func (b *hookBackground) skipExcess(snapshot domain.HookSnapshot, input domain.HookInput, target domain.HookTarget) {
	for _, d := range snapshot.Declarations() {
		if d.Reference.Event == input.Event && input.MatchesScope(d.Scope, target) {
			b.syncStatus(&hookJob{declaration: d, id: domain.HookRunIdentity{Target: target}}, "skipped", domain.HookMatchLimit)
		}
	}
}

func (r *Runtime) dispatchAsync(ctx context.Context, config hookExecutionConfig, target domain.HookTarget, input domain.HookInput, approval *session.HookApprovalTarget) error {
	if !r.interactiveApprovals || ctx.Err() != nil || r.executionUnavailable() {
		return nil
	}
	snapshot := config.snapshot
	_, checks, err := snapshot.SelectChecks(input, target)
	if err == domain.HookMatchLimit {
		r.background.skipExcess(snapshot, input, target)
	}
	if err != nil || len(checks) == 0 {
		return nil
	}
	activation, err := r.hookActivation()
	if err != nil {
		return err
	}
	for i, d := range checks {
		id, err := domain.NewIndependentHookIdentity(target, d.Reference, activation, i)
		if err != nil {
			return err
		}
		j := &hookJob{id: id, turn: input.TurnID, declaration: d, input: input, config: config, approval: approval}
		if err := r.queueHook(ctx, j); err != nil {
			return err
		}
	}
	return nil
}
func (j *hookJob) cleanupOnly() bool {
	return j.id.Event == domain.HookSubagentStop || j.id.Event == domain.HookInterrupt || j.id.Event == domain.HookPostModelRequest && j.input.CancelledObservation()
}

func (r *Runtime) queueHook(ctx context.Context, j *hookJob) error {
	b := &r.background
	trusted := r.hookTrusted(j.declaration)
	b.mu.Lock()
	switch {
	case !trusted:
		b.update(j, "skipped", domain.HookTrustRequired)
	case b.stopping || b.retired || ctx.Err() != nil || b.cancelled != "" && j.turn == b.cancelled && !j.cleanupOnly():
		b.update(j, "invalidated", domain.HookCancelled)
	case b.running[j.id.RunID] != nil:
	case len(b.running) < backgroundSlots:
		b.running[j.id.RunID] = j
		b.mu.Unlock()
		return r.launchHookJob(ctx, j)
	case len(b.waiting) >= backgroundWaitLimit || j.id.Event == domain.HookPreCompact || j.id.Event == domain.HookPreModelRequest || j.id.Event == domain.HookNotification:
		b.update(j, "skipped", domain.HookQueueFull)
	default:
		b.waiting = append(b.waiting, j)
		b.update(j, "queued", domain.HookOK)
	}
	b.mu.Unlock()
	return nil
}

// prepareHookJob 对两种观察模式和后台命令共用时效复核。耗时前检后再确认等待仍存在。
func (r *Runtime) prepareHookJob(ctx context.Context, j *hookJob) (time.Duration, domain.HookCode) {
	if !j.deadline.IsZero() && !j.config.now().Before(j.deadline) {
		return 0, domain.HookTimedOut
	}
	if code := j.config.preflight(ctx); code != domain.HookOK {
		return 0, code
	}
	if ctx.Err() != nil || r.executionUnavailable() || j.notice != nil && !r.noticeCurrent(j.notice) {
		return 0, domain.HookCancelled
	}
	budget := time.Duration(j.declaration.Reference.TimeoutSeconds) * time.Second
	if !j.deadline.IsZero() {
		budget = min(budget, j.deadline.Sub(j.config.now()))
		if budget <= 0 {
			return 0, domain.HookTimedOut
		}
	}
	return budget, domain.HookOK
}

func (r *Runtime) launchHookJob(ctx context.Context, j *hookJob) error {
	b := &r.background
	skip := func(code domain.HookCode, err error) error {
		b.mu.Lock()
		delete(b.running, j.id.RunID)
		b.update(j, "skipped", code)
		b.mu.Unlock()
		return err
	}
	if r.executionBlocked.Load() || ctx.Err() != nil || !r.hookTrusted(j.declaration) {
		return skip(domain.HookCancelled, nil)
	}
	budget, code := r.prepareHookJob(ctx, j)
	if code != domain.HookOK {
		return skip(code, nil)
	}
	command, cancel := context.WithCancel(context.WithoutCancel(ctx))
	b.mu.Lock()
	j.cancel = cancel
	invalid := j.invalid
	b.mu.Unlock()
	if invalid || ctx.Err() != nil {
		cancel()
		return skip(domain.HookCancelled, nil)
	}
	if !j.id.Event.Observer() {
		sequence, err := r.admitHookRun(ctx, j.turn, j.id, j.declaration.Reference, j.approval)
		if err != nil {
			cancel()
			return skip(domain.HookStartFailed, err)
		}
		j.sequence = sequence
		// 启动记录已接收，Sync 期间的取消仍须阻止创建进程，由原执行器给出取消结果。
		if ctx.Err() != nil {
			cancel()
		}
	}
	if err := r.requireExecution(); err != nil {
		cancel()
		return skip(domain.HookCancelled, err)
	}
	b.mu.Lock()
	b.update(j, "running", domain.HookOK)
	b.mu.Unlock()
	go func() {
		defer cancel()
		execution, _ := j.config.runTimedHook(command, budget, j.id, j.declaration, j.input)
		b.finished <- hookCompletion{j, execution}
	}()
	return nil
}

func (r *Runtime) settleHook(ctx context.Context, completion hookCompletion) error {
	j, execution := completion.job, completion.execution
	b := &r.background
	var err error
	if !j.id.Event.Observer() && !r.executionBlocked.Load() {
		err = r.finishHookRun(context.WithoutCancel(ctx), j.turn, execution.Result, execution.Feedback)
		if err == nil && execution.Result.Status == domain.HookUncertain {
			// 未确认清理的后台任务先结清原身份，再停止业务接纳。纯观察只关闭命令准入。
			r.blockExecution()
			err = fault.New(fault.CodeSessionWrite, "background hook cleanup is uncertain")
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.running, j.id.RunID)
	switch {
	case err != nil || r.executionBlocked.Load():
		b.update(j, "failed", domain.HookOutcomeUncertain)
	case j.invalid:
		b.update(j, "invalidated", domain.HookCancelled)
	case execution.Result.Status != domain.HookContinue:
		b.update(j, "failed", execution.Result.Code)
	case execution.Feedback.Empty():
		b.update(j, "completed", domain.HookOK)
	default:
		item := domain.AsyncHookItem{RunID: j.id.RunID, ActivationID: b.activation, Sequence: j.sequence, Reference: j.declaration.Reference, Text: execution.Feedback.Content()}
		size := len(item.ModelText())
		if size > deliveryByteLimit || size+b.bytes > feedbackByteLimit || len(b.ready) >= feedbackCountLimit {
			b.update(j, "failed", domain.HookFeedbackBudgetExceeded)
			break
		}
		i := len(b.ready)
		for i > 0 && b.ready[i-1].item.Sequence > item.Sequence {
			i--
		}
		b.ready = slices.Insert(b.ready, i, readyFeedback{item, j.turn, size})
		b.bytes += size
		b.update(j, "pending", domain.HookOK)
	}
	return err
}

// drainHookWork 仅在前台允许独立单记录的位置结算，不等待未完成的命令。
func (r *Runtime) drainHookWork(ctx context.Context) error {
	b := &r.background
	for {
		select {
		case c := <-b.finished:
			if err := r.settleHook(ctx, c); err != nil {
				return err
			}
		default:
			b.mu.Lock()
			if len(b.waiting) == 0 || len(b.running) >= backgroundSlots || b.stopping || ctx.Err() != nil {
				b.mu.Unlock()
				return nil
			}
			j := b.waiting[0]
			b.waiting = slices.Delete(b.waiting, 0, 1)
			b.running[j.id.RunID] = j
			b.mu.Unlock()
			if err := r.launchHookJob(ctx, j); err != nil {
				return err
			}
		}
	}
}
