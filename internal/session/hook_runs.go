package session

import (
	"fmt"
	"slices"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

// HookApprovalTarget 固定审批候选及本次受限启动的资格，不携带审批正文。
type HookApprovalTarget struct {
	RequestID   string `json:"request_id"`
	Fingerprint string `json:"fingerprint"`
	Delegated   bool   `json:"delegated"`
}

// HookRunStarted 是独立运行的单记录准入，只有 Sync 成功后才能启动。
type HookRunStarted struct {
	ActivationID string                 `json:"activation_id"`
	Identity     domain.HookRunIdentity `json:"identity"`
	Reference    domain.HookReference   `json:"reference"`
	Approval     *HookApprovalTarget    `json:"approval,omitempty"`
}

func validRunTarget(turn domain.TurnID, activation string, id domain.HookRunIdentity) bool {
	if domain.ValidateUUIDv7(activation) != nil || id.Event.Observer() || !id.Async && id.Event != domain.HookPermissionRequest {
		return false
	}
	if _, scope, ok := id.Target.Compaction(); ok {
		return scope.TurnID == turn
	}
	if target, ok := id.Target.SessionStart(); ok {
		return turn == target.TurnID
	}
	return turn.Valid() && hookTargetMatchesTurn(id.Target, turn)
}
func (s HookRunStarted) Validate(turn domain.TurnID) error {
	id, ref := s.Identity, s.Reference
	if id.Validate() != nil || !validRunTarget(turn, s.ActivationID, id) || ref.Validate() != nil || ref.Async != id.Async || ref.Event != id.Event {
		return fmt.Errorf("invalid hook run admission")
	}
	if id.Async {
		want, err := domain.NewIndependentHookIdentity(id.Target, ref, s.ActivationID, id.Ordinal)
		if err != nil || id != want {
			return fmt.Errorf("invalid async hook identity")
		}
	}
	a := s.Approval
	if (a != nil) != (id.Event == domain.HookPermissionRequest) {
		return fmt.Errorf("invalid hook approval binding")
	}
	if a != nil {
		_, cap, _ := id.Target.ToolCall()
		if !tool.ApprovalRequestID(a.RequestID).Valid() || !tool.CandidateFingerprint(a.Fingerprint).Valid() || a.Delegated && (ref.Async || ref.Source != domain.HookSourceUser || cap == domain.HookExec) {
			return fmt.Errorf("invalid hook approval candidate")
		}
	}
	return nil
}
func NewHookRunStartedDraft(turn domain.TurnID, start HookRunStarted) (RecordDraft, error) {
	if err := start.Validate(turn); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventHookRunStarted, "", turn, start)
}
func DecodeHookRunStarted(record Record) (HookRunStarted, error) {
	s, err := decodeKnownPayload[HookRunStarted](record, EventHookRunStarted)
	if err != nil {
		return s, err
	}
	return s, s.Validate(record.TurnID)
}

// HookRunFinished 只保存执行证据及获准候选的长度与摘要。
type HookRunFinished struct {
	ActivationID string               `json:"activation_id"`
	Result       domain.HookRunResult `json:"result"`
	Bytes        int                  `json:"feedback_bytes"`
	Digest       string               `json:"feedback_digest,omitempty"`
}

func (f HookRunFinished) Validate(turn domain.TurnID) error {
	id := f.Result.Identity
	if f.Result.Validate() != nil || !validRunTarget(turn, f.ActivationID, id) || f.Bytes < 0 || f.Bytes > domain.MaxHookFeedbackBytes {
		return fmt.Errorf("invalid hook run result")
	}
	if f.Bytes == 0 && f.Digest != "" || f.Bytes > 0 && (!id.Async || !domain.HookFeedbackModel.ValidMode(id.Event, true) || f.Result.Status != domain.HookContinue || !domain.ValidHookDigest(f.Digest)) {
		return fmt.Errorf("invalid hook run feedback")
	}
	return nil
}
func NewHookRunFinishedDraft(turn domain.TurnID, f HookRunFinished) (RecordDraft, error) {
	if err := f.Validate(turn); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventHookRunFinished, "", turn, f)
}
func DecodeHookRunFinished(record Record) (HookRunFinished, error) {
	f, err := decodeKnownPayload[HookRunFinished](record, EventHookRunFinished)
	if err != nil {
		return f, err
	}
	return f, f.Validate(record.TurnID)
}

// hookRun 保留真实准入顺序和结束证据；缺少结束仅允许恢复结算未知。
type hookRun struct {
	Start    HookRunStarted
	Sequence uint64
	Turn     domain.TurnID
	Result   *domain.HookRunResult
	bytes    int
	digest   string
	consumed bool
}

// HasOpenHookRuns 报告是否有必须在恢复时结算的独立运行。
func (p ReplayPlan) HasOpenHookRuns() bool { return len(p.pendingHookRuns) != 0 }

// InterruptedHookRuns 按同步审批和异步任务的恢复时机分别生成未知结算。
func (p ReplayPlan) InterruptedHookRuns(async bool) ([]RecordDraft, error) {
	var out []RecordDraft
	for _, r := range p.pendingHookRuns {
		if r.Start.Reference.Async != async {
			continue
		}
		d, err := NewHookRunFinishedDraft(r.Turn, HookRunFinished{ActivationID: r.Start.ActivationID, Result: domain.HookRunResult{Identity: r.Start.Identity, Origin: "recovery", Status: domain.HookUncertain, Code: domain.HookOutcomeUncertain}})
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

type hookRunGroup struct {
	event  domain.HookEvent
	target domain.HookTarget
}
type hookRunLedger struct {
	current     string
	seen        map[string]bool
	background  map[hookRunGroup][]*hookRun
	tools       map[string]*toolHookFacts
	pending     []*hookRun
	byID        map[string]*hookRun
	activations map[domain.TurnID]string
	starts      map[string]domain.SessionStartTarget
	compact     map[domain.CompactionID]string
	targets     map[domain.HookTarget]domain.TurnID
}

func newHookRunLedger() hookRunLedger {
	return hookRunLedger{
		seen:        make(map[string]bool),
		background:  make(map[hookRunGroup][]*hookRun),
		tools:       make(map[string]*toolHookFacts),
		byID:        make(map[string]*hookRun),
		activations: make(map[domain.TurnID]string),
		starts:      make(map[string]domain.SessionStartTarget),
		compact:     make(map[domain.CompactionID]string),
		targets:     make(map[domain.HookTarget]domain.TurnID),
	}
}

// activate 在真实回合开始或手动压缩首次准入时识别交接，不允许回到已退役的实例。
func (l *hookRunLedger) activate(id string) error {
	if l.current == id {
		return nil
	}
	if len(l.pending) != 0 || l.seen[id] {
		return replayCorrupt("hook activation reused or changed before settlement")
	}
	l.current = id
	l.seen[id] = true
	return nil
}

// fork 不继承可用的运行证据，仍需识别祖先已经用过的回合与实例身份。
func (l *hookRunLedger) fork() error {
	if len(l.pending) != 0 {
		return replayCorrupt("thread fork cuts pending hook run")
	}
	next := newHookRunLedger()
	next.seen, next.activations = l.seen, l.activations
	*l = next
	return nil
}

func (l *hookRunLedger) accept(record Record, active *activeReplayTurn, c *compactionReplay) error {
	if record.EventKind == EventHookRunFinished {
		f, err := DecodeHookRunFinished(record)
		run := l.byID[f.Result.Identity.RunID]
		if err != nil || c.active != nil || run == nil || run.Turn != record.TurnID || run.Start.ActivationID != f.ActivationID || run.Start.Identity != f.Result.Identity || run.Result != nil || f.Bytes > 0 && run.Start.Reference.Feedback != domain.HookFeedbackModel {
			return replayCorrupt("orphan or duplicate hook run result")
		}
		if !active.allowsIndependentRun(run.Start.Identity, false) {
			return replayCorrupt("hook run result crossed a protected prefix")
		}
		run.Result, run.bytes, run.digest = &f.Result, f.Bytes, f.Digest
		l.pending = slices.DeleteFunc(l.pending, func(v *hookRun) bool { return v == run })
		return nil
	}
	s, err := DecodeHookRunStarted(record)
	id, turn := s.Identity, record.TurnID
	if err != nil || l.byID[id.RunID] != nil || turn != "" && l.activations[turn] != s.ActivationID {
		return replayCorrupt("invalid hook run owner")
	}
	if turn == "" && active == nil {
		if err := l.activate(s.ActivationID); err != nil {
			return err
		}
	} else if s.ActivationID != l.current {
		return replayCorrupt("hook run belongs to another activation")
	}
	if !active.allowsIndependentRun(id, true) {
		return replayCorrupt("hook admission crossed a protected prefix")
	}
	if err := l.bindTarget(s, turn, c); err != nil {
		return err
	}
	run := &hookRun{Start: s, Sequence: record.Sequence, Turn: turn}
	if id.Event.Tool() {
		if err := l.acceptToolRun(run, active); err != nil {
			return err
		}
	}
	if id.Async {
		key := hookRunGroup{id.Event, id.Target}
		prior := l.background[key]
		refs := make([]domain.HookReference, 0, len(prior)+1)
		for _, check := range prior {
			if check.Start.Identity.Ordinal >= id.Ordinal {
				return replayCorrupt("invalid background declaration order")
			}
			refs = append(refs, check.Start.Reference)
		}
		if domain.ValidateBackgroundReferences(id.Event, append(refs, s.Reference)) != nil {
			return replayCorrupt("background declaration repeated or changed")
		}
		l.background[key] = append(prior, run)
	}
	l.byID[id.RunID] = run
	l.pending = append(l.pending, run)
	return nil
}

func (l *hookRunLedger) bindTarget(s HookRunStarted, turn domain.TurnID, c *compactionReplay) error {
	id := s.Identity
	op, scope, _ := id.Target.Compaction()
	if c.active != nil || id.Event == domain.HookPreCompact {
		if id.Event != domain.HookPreCompact || c.active == nil || !c.preCompact.allowsSummary(c.active.Started.PreCompact) {
			return replayCorrupt("hook run overlaps compaction")
		}
		if c.active.Started.ID != op || c.active.Started.Scope != scope {
			return replayCorrupt("mismatched pre-compact run")
		}
	} else if owner, ok := l.targets[id.Target]; !ok || owner != turn {
		return replayCorrupt("hook run target was not committed")
	}
	if t, ok := id.Target.SessionStart(); ok && t.Source != domain.SessionStartCompact {
		start := l.starts[s.ActivationID]
		if start.TurnID != turn || start.Source != "" && start.Source != t.Source {
			return replayCorrupt("session start source changed during activation")
		}
		l.starts[s.ActivationID] = t
	}
	if op != "" {
		if prev := l.compact[op]; prev != "" && prev != s.ActivationID {
			return replayCorrupt("compaction hook activation changed")
		}
		l.compact[op] = s.ActivationID
	}
	return nil
}

// Stop 反馈交付前只允许本次自动压缩的准入，交付后保留的恢复状态不再阻塞独立运行。
func (a *activeReplayTurn) allowsIndependentRun(id domain.HookRunIdentity, starting bool) bool {
	if a == nil {
		return true
	}
	if a.position.phase != checkingStop || a.position.stop.DeliverySequence != 0 {
		return a.allowsRunAtTool(id)
	}
	if !starting || !a.position.owesStopFeedback() {
		return false
	}
	_, scope, ok := id.Target.Compaction()
	return ok && scope.Trigger == domain.CompactionAuto && scope.TurnID == a.turnID && scope.SampleIndex == a.nextSampleIndex
}

func (a *activeReplayTurn) consumeHookFeedback(receipts []domain.AsyncHookReceipt, commit bool) error {
	for _, proof := range receipts {
		run := a.runs.byID[proof.RunID]
		if run == nil || run.Result == nil || run.consumed || proof.ActivationID != a.activationID || proof.ActivationID != run.Start.ActivationID || proof.Sequence != run.Sequence || proof.Reference != run.Start.Reference || run.bytes == 0 || proof.Bytes != run.bytes || proof.Digest != run.digest {
			return replayCorrupt("invalid async hook delivery evidence")
		}
		if commit {
			run.consumed = true
		}
	}
	return nil
}
