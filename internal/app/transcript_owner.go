package app

import (
	"context"
	"errors"
	"sync"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// transcriptQueries 拥有当前线程查询与事实投影，关闭时取消并等待所有已接收查询。
type transcriptQueries struct {
	agentFinishes []tool.InvocationID
	finished      []tool.InvocationID
	firstLive     int
	stopSequences map[uint64]domain.AssistantSampleReference
	stops         map[domain.AssistantSampleReference]session.ReplayedStop
	compactionIDs map[domain.CompactionID]struct{}
	projector     provider.TranscriptProjector
	family        domain.ProviderFamily
	facades       map[string]tool.Facade
	inputs        map[domain.InputID]struct{}
	samples       map[domain.TurnID]uint32
	nativeOrdinal uint64
	lastSequence  uint64
	changes       turnChangeIndex
	nodes         transcriptRows[transcriptNode]
	mainNodes     transcriptRows[int]
	mu            sync.Mutex
	thread        domain.ThreadID
	reader        tool.ArtifactRangeReader
	tools         map[tool.InvocationID]*session.ToolHistoryEntry
	closed        bool
	invalid       bool
	next          uint64
	active        map[uint64]context.CancelFunc
	wait          sync.WaitGroup
}

func newTranscriptQueries(thread domain.ThreadID, reader tool.ArtifactRangeReader) *transcriptQueries {
	return &transcriptQueries{
		thread: thread, reader: reader, tools: make(map[tool.InvocationID]*session.ToolHistoryEntry),
		active: make(map[uint64]context.CancelFunc),
	}
}

func (q *transcriptQueries) ToolResult(sequence uint64, result tool.InvocationResult, evidence tool.InputResultEvidence) error {
	invalid := sequence == 0 || tool.ValidateFrozenResult(result) != nil || evidence.ValidateResult(result) != nil
	original, origin, admission := evidence.Selection().Original(), evidence.Selection().Origin(), evidence.Admission()
	q.mu.Lock()
	stored := q.tools[result.InvocationID()]
	var entry session.ToolHistoryEntry
	if stored != nil {
		entry = *stored
	}
	q.mu.Unlock()
	selection, err := entry.InputSelection()
	if invalid || stored == nil || err != nil || sequence <= max(entry.Sequence, max(entry.DetailSequence, admission.Sequence())) || !selection.Equal(evidence.Selection()) || entry.HasResult || entry.Origin != origin || !entry.Invocation.Equal(original) || entry.Admission != admission || entry.Invocation.ProviderCallID() != result.ProviderCallID() || entry.Invocation.Capability() != result.Capability() || entry.Invocation.WireKind() != result.WireKind() {
		q.mu.Lock()
		q.invalid = true
		q.mu.Unlock()
		return errors.New("invalid tool result history evidence")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || q.invalid || stored.HasResult || stored.DetailSequence != entry.DetailSequence || stored.Admission != entry.Admission {
		q.invalid = true
		return errors.New("tool result history snapshot is stale")
	}
	stored.Result = result
	stored.ResultSequence = sequence
	stored.HasResult = true
	return nil
}

// ToolStarted 只安装成功 Sync 的真实准入，不把检查或批准当作运行状态。
func (q *transcriptQueries) ToolStarted(invocation tool.InvocationID, admission tool.ExecutionAdmission) error {
	if !invocation.Valid() || admission.InvocationID() != invocation || admission.Sequence() == 0 {
		return errors.New("invalid tool admission history")
	}
	q.mu.Lock()
	stored := q.tools[invocation]
	var previous session.ToolHistoryEntry
	if stored != nil {
		previous = *stored
	}
	q.mu.Unlock()
	selection, err := previous.InputSelection()
	_, selected := selection.EffectiveInvocation()
	if stored == nil || err != nil || !selected || admission.Sequence() <= previous.Sequence || admission.Sequence() <= previous.DetailSequence {
		return errors.New("tool admission history has no selected source")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || q.invalid || stored.HasResult || stored.Admission.Sequence() != 0 || stored.DetailSequence != previous.DetailSequence {
		q.invalid = true
		return errors.New("tool admission history order mismatch")
	}
	stored.Admission = admission
	return nil
}

func (q *transcriptQueries) begin(ctx context.Context) (context.Context, func(), error) {
	if ctx == nil {
		return nil, nil, tool.ArtifactReadUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	child, cancel := context.WithCancel(ctx)
	q.mu.Lock()
	if q.closed || q.invalid {
		q.mu.Unlock()
		cancel()
		return nil, nil, tool.ArtifactReadUnavailable
	}
	q.next++
	id := q.next
	q.active[id] = cancel
	q.wait.Add(1)
	q.mu.Unlock()
	return child, func() { cancel(); q.mu.Lock(); delete(q.active, id); q.mu.Unlock(); q.wait.Done() }, nil
}

func (q *transcriptQueries) Close() error {
	q.mu.Lock()
	q.closed = true
	cancels := make([]context.CancelFunc, 0, len(q.active))
	for _, cancel := range q.active {
		cancels = append(cancels, cancel)
	}
	q.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	q.wait.Wait()
	return nil
}

func toolOutputSummary(s tool.ArtifactSaving, observed int64, current, source domain.ThreadID) protocol.ToolOutputSummary {
	summary := tool.ProjectOutputSaving(s, observed).Summary
	if summary.Readable && current != source {
		summary.Readable = false
		summary.SourceThreadID = source
	}
	return summary
}

func (q *transcriptQueries) ReadToolOutput(ctx context.Context, query protocol.ToolOutputQuery) (protocol.ToolOutputPage, error) {
	if query.Validate() != nil || query.ThreadID != q.thread {
		return protocol.ToolOutputPage{}, tool.ArtifactReadUnauthorized
	}
	id, err := tool.ParseInvocationID(query.InvocationID)
	if err != nil {
		return protocol.ToolOutputPage{}, tool.ArtifactReadUnauthorized
	}
	ctx, done, err := q.begin(ctx)
	if err != nil {
		return protocol.ToolOutputPage{}, err
	}
	defer done()
	q.mu.Lock()
	stored := q.tools[id]
	var entry session.ToolHistoryEntry
	if stored != nil {
		entry = *stored
	}
	q.mu.Unlock()
	if stored == nil || !entry.HasResult || entry.Origin.ThreadID != q.thread {
		return protocol.ToolOutputPage{}, tool.ArtifactReadUnauthorized
	}
	var saving tool.ArtifactSaving
	switch query.Stream {
	case protocol.ToolStdout, protocol.ToolStderr:
		if entry.Invocation.Capability() != tool.CapabilityExec {
			return protocol.ToolOutputPage{}, tool.ArtifactReadUnauthorized
		}
		saving = entry.LocalResult().ExecMetadata().StdoutSaving()
		if query.Stream == protocol.ToolStderr {
			saving = entry.LocalResult().ExecMetadata().StderrSaving()
		}
	case protocol.ToolMCPResult:
		if entry.Invocation.Capability() != tool.CapabilityMCP {
			return protocol.ToolOutputPage{}, tool.ArtifactReadUnauthorized
		}
		saving = entry.Result.MCPMetadata().Saving
	case protocol.ToolSearchResult:
		if entry.Invocation.Capability() != tool.CapabilityGlob && entry.Invocation.Capability() != tool.CapabilityGrep {
			return protocol.ToolOutputPage{}, tool.ArtifactReadUnauthorized
		}
		saving = entry.Result.SearchSaving()
	default:
		return protocol.ToolOutputPage{}, tool.ArtifactReadUnauthorized
	}
	d, ok := saving.Descriptor()
	if !ok {
		return protocol.ToolOutputPage{}, tool.ArtifactReadUnavailable
	}
	offset, limit := query.Offset, query.Limit
	if query.Backward {
		limit = min(offset, min(limit, uint64((tool.MaxModelPreviewBytes-2048)/4)))
		offset -= limit
	}
	input, err := tool.NewReadArtifactInput(d.ID(), offset, limit)
	if err != nil {
		return protocol.ToolOutputPage{}, tool.ArtifactReadInvalidRange
	}
	window, err := q.reader.ReadArtifact(ctx, input)
	var page tool.ArtifactPage
	if err == nil {
		if query.Backward {
			page, err = window.RenderBefore(query.Offset, tool.MaxModelPreviewBytes)
		} else {
			page, err = window.Render(tool.MaxModelPreviewBytes)
		}
	}
	if err != nil {
		for _, safe := range []error{context.Canceled, context.DeadlineExceeded, tool.ArtifactReadUnauthorized, tool.ArtifactReadCorrupt, tool.ArtifactReadInvalidRange} {
			if errors.Is(err, safe) {
				return protocol.ToolOutputPage{}, safe
			}
		}
		return protocol.ToolOutputPage{}, tool.ArtifactReadUnavailable
	}
	return protocol.ToolOutputPage{
		TranscriptResultNotes: transcriptResultNotes(&entry),
		Offset:                page.Offset(),
		NextOffset:            page.NextOffset(),
		StoredBytes:           page.SavedBytes(),
		StoredEOF:             page.EOF(),
		SourceComplete:        page.SourceComplete(),
		Text:                  page.Text(),
	}, nil
}

// PostHooksCommitted 安装已确定持久化的同一调用快照，并保留原工具锚点。
func (q *transcriptQueries) PostHooksCommitted(invocation tool.InvocationID, sequence uint64, snapshot session.ReplayedPostHooks) error {
	if sequence == 0 || snapshot.Plan.Validate() != nil || snapshot.Plan.InvocationID != string(invocation) || len(snapshot.Finished) > domain.MaxHookMatches {
		return errors.New("invalid post hook history snapshot")
	}
	cloned := snapshot.Clone()
	q.mu.Lock()
	defer q.mu.Unlock()
	entry := q.tools[invocation]
	if entry == nil || sequence <= entry.DetailSequence {
		q.invalid = true
		return errors.New("post hook history order mismatch")
	}
	if entry.PostHooks != nil && entry.PostHooks.Plan.Digest != snapshot.Plan.Digest {
		q.invalid = true
		return errors.New("post hook history plan mismatch")
	}
	if string(snapshot.Plan.Capability) != string(entry.Invocation.Capability()) {
		return errors.New("post hook history capability mismatch")
	}
	if branch, selected := snapshot.SelectedBranch(); selected {
		if !entry.HasResult || branch.Event == domain.HookPostToolUse && entry.Result.Status() != tool.ResultSuccess || branch.Event == domain.HookPostToolUseFailure && entry.Result.Status() != tool.ResultError && entry.Result.Status() != tool.ResultConflict {
			return errors.New("post hook history selected event mismatch")
		}
		for i, finished := range snapshot.Finished {
			id, err := domain.NewPostHookRunIdentity(snapshot.Plan, branch.Event, i)
			if err != nil || finished.Validate() != nil || finished.Result.Identity != id || finished.Feedback.Reference != branch.Hooks[i] {
				return errors.New("post hook history execution mismatch")
			}
		}
		if snapshot.Started != nil {
			id, err := domain.NewPostHookRunIdentity(snapshot.Plan, branch.Event, len(snapshot.Finished))
			if err != nil || *snapshot.Started != id {
				return errors.New("post hook history pending identity mismatch")
			}
		}
	} else if len(snapshot.Finished) > 0 || snapshot.Started != nil {
		return errors.New("post hook history has no selected branch")
	}
	if terminal := snapshot.Terminal; terminal != nil {
		if !entry.HasResult || terminal.Validate() != nil || terminal.InvocationID != string(invocation) || terminal.PlanDigest != snapshot.Plan.Digest || terminal.Processed != len(snapshot.Finished) || snapshot.Started != nil {
			return errors.New("post hook history terminal mismatch")
		}
	}
	entry.PostHooks = &cloned
	entry.DetailSequence = sequence
	hooks := make([]session.HookHistoryEntry, 0, len(entry.Hooks)+len(snapshot.Finished))
	for _, h := range entry.Hooks {
		if h.Result.Identity.Event == domain.HookPreToolUse {
			hooks = append(hooks, h)
		}
	}
	for _, f := range snapshot.Finished {
		hooks = append(hooks, session.HookHistoryEntry{Reference: f.Feedback.Reference, Result: f.Result, Feedback: f.Feedback})
	}
	entry.Hooks = hooks
	return nil
}

// CommandFinished 只关联原始调用，不移动当前审阅回合或模型提交游标。
func (q *transcriptQueries) CommandFinished(receipt uint64, outcome session.CommandOutcome) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	id := outcome.Result.InvocationID()
	entry := q.tools[id]
	if q.closed || q.invalid || entry == nil || entry.Origin.ThreadID != q.thread || entry.Result.Capability() != tool.CapabilityExec || entry.Result.Status() != tool.ResultBackgrounded || entry.ResultSequence != receipt || outcome.Sequence <= receipt || entry.Finished != nil {
		q.invalid = true
		return errors.New("invalid background command history")
	}
	entry.Finished = &outcome
	q.finished = append(q.finished, id)
	if outcome.Source == tool.InputResultRecovery {
		q.firstLive = len(q.finished)
	}
	return nil
}

// AgentFinished 只替换原调用的详情版本，独立结算没有原生位置。
func (q *transcriptQueries) AgentFinished(s session.AgentSettlement) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	id := s.Outcome.Invocation
	e := q.tools[id]
	if q.closed || q.invalid || e == nil || e.Origin.ThreadID != q.thread || e.Result.Capability() != tool.CapabilityAgent || e.Result.Status() != tool.ResultBackgrounded || e.ResultSequence != s.Outcome.Receipt || s.Sequence <= e.ResultSequence || e.Settlement != nil {
		q.invalid = true
		return errors.New("invalid background agent history")
	}
	e.Settlement = &s
	q.agentFinishes = append(q.agentFinishes, id)
	return nil
}

func (q *transcriptQueries) AgentDelivered(id tool.InvocationID, seq uint64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	e := q.tools[id]
	if q.closed || q.invalid || e == nil || e.Origin.ThreadID != q.thread || e.Settlement == nil || e.Settlement.Delivered != 0 || seq <= e.Settlement.Sequence {
		q.invalid = true
		return errors.New("invalid background agent delivery")
	}
	s := *e.Settlement
	s.Delivered = seq
	e.Settlement = &s
	return nil
}
