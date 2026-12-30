package session

import (
	"context"
	"errors"
	"reflect"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/tool"
)

// AgentTrace 仅记录已落盘的私有事实，在线和恢复共用同一状态转换。
type AgentTrace struct {
	Origin   AgentOrigin
	Turn     domain.TurnID
	Started  bool
	Terminal uint64
	failure  string
	calls    map[tool.InvocationID]tool.CapabilityID
	reads    domain.AgentReads
	usage    domain.UsageAccumulator
}

// Accept 消费完整提交回执，普通回合语法仍由原有游标校验。
func (t *AgentTrace) Accept(records []Record) error {
	for _, r := range records {
		bad := errors.New("invalid private subagent record")
		if t.Terminal != 0 || r.ThreadID != t.Origin.Link.Child || r.SessionID != t.Origin.Parent.SessionID || !r.TurnID.Valid() || r.ParentThreadID != "" {
			return bad
		}
		if r.EventKind == EventTurnStarted {
			if t.Turn != "" {
				return bad
			}
			t.Turn = r.TurnID
			continue
		}
		if t.Turn != r.TurnID || !t.Started && r.EventKind != EventTurnInputsCommitted && r.EventKind != EventTurnFailed {
			return bad
		}
		switch r.EventKind {
		case EventTurnInputsCommitted:
			p, err := DecodeTurnInputsPayload(r)
			if err != nil || t.Started || len(p.InputIDs) != 1 || p.TargetSampleIndex != 0 {
				return bad
			}
			t.Started = true
		case EventProviderNativeCommit:
			p, err := DecodeNativeCommitPayload(r)
			if err != nil || (p.Async != nil || p.Agent != nil) {
				return bad
			}
		case EventSampleUsage:
			p, err := DecodeSampleUsagePayload(r)
			if err != nil || t.usage.Count() >= domain.MaxAgentSamples || len(t.calls) >= domain.MaxAgentCalls {
				return bad
			}
			u, _ := p.Domain()
			t.usage.Add(u)
		case EventToolCallReady:
			c, err := DecodeToolCallReadyPayload(r)
			if err != nil || !c.Capability.AgentRead() || len(t.calls) >= domain.MaxAgentCalls {
				return bad
			}
			if t.calls == nil {
				t.calls = make(map[tool.InvocationID]tool.CapabilityID)
			}
			t.calls[c.InvocationID] = c.Capability
		case EventToolExecutionStarted:
			s, err := DecodeToolExecutionStartedPayload(r)
			if err != nil || s.Agent != nil {
				return bad
			}
			switch t.calls[s.InvocationID] {
			case tool.CapabilityRead:
				t.reads.Read++
			case tool.CapabilityGlob:
				t.reads.Glob++
			case tool.CapabilityGrep:
				t.reads.Grep++
			case tool.CapabilityReadArtifact:
				t.reads.Artifact++
			default:
				return bad
			}
		case EventToolCallResult:
		case EventTurnCompleted:
			t.Terminal = r.Sequence
		case EventTurnFailed:
			p, err := DecodeTurnFailedPayload(r)
			if err != nil || p.Cancelled != (p.Code == "subagent_cancelled") || p.Message != "" {
				return bad
			}
			switch p.Code {
			case "subagent_start_failed":
				if t.Started {
					return bad
				}
			case "subagent_run_failed", "subagent_timeout", "subagent_budget_exceeded":
				if !t.Started {
					return bad
				}
			case "subagent_cancelled":
			default:
				return bad
			}
			t.Terminal = r.Sequence
			t.failure = p.Code
		default:
			return bad
		}
	}
	return nil
}

func (t *AgentTrace) Stats(elapsed int64) (domain.AgentStats, error) {
	s := domain.AgentStats{Reads: t.reads, Millis: elapsed, Samples: uint8(t.usage.Count())}
	if s.Samples != 0 {
		u, err := t.usage.Total()
		if err != nil {
			return s, err
		}
		fields := u.Fields()
		s.Usage = &fields
	}
	return s, s.Validate()
}

// AgentCompletion 是私有日志的最后一条，预览在此一次冻结。
type AgentCompletion struct {
	Origin   string                           `json:"origin_digest"`
	Terminal uint64                           `json:"terminal_seq"`
	Last     *domain.AssistantSampleReference `json:"last_sample,omitempty"`
	Code     string                           `json:"code"`
	Stats    domain.AgentStats                `json:"stats"`
	Preview  string                           `json:"preview"`
	Bytes    int                              `json:"original_bytes"`
	Budget   tool.ResultBudgetMetadata        `json:"budget"`
}

func (t *AgentTrace) Complete(p provider.AgentProjector, elapsed int64) (AgentCompletion, error) {
	var v AgentCompletion
	if !t.Started || t.Terminal == 0 {
		return v, errors.New("subagent is not complete")
	}
	stats, err := t.Stats(elapsed)
	if err != nil {
		return v, err
	}
	d, err := NewAgentOriginDraft(t.Origin)
	if err != nil {
		return v, err
	}
	v = AgentCompletion{Origin: domain.ContentFingerprint(d.PayloadBytes()), Terminal: t.Terminal, Code: t.failure, Stats: stats}
	if stats.Samples != 0 {
		v.Last = &domain.AssistantSampleReference{TurnID: t.Turn, SampleIndex: uint32(stats.Samples - 1)}
	}
	reason := tool.BudgetPreserved
	if v.Code == "" {
		if v.Last == nil || p == nil {
			return v, errors.New("subagent projection unavailable")
		}
		answer, err := p.ProjectAgentAnswer(*v.Last)
		if err != nil {
			return v, err
		}
		if answer == "" {
			v.Code = "subagent_no_final_answer"
		} else {
			v.Code = "ok"
			v.Bytes = len(answer)
			v.Preview, reason = tool.AgentPreview(answer, t.Origin.Link.Allowance)
		}
	}
	if v.Code != "ok" {
		v.Preview = tool.AgentFailure(v.Code)
	}
	v.Budget, err = tool.NewResultBudgetMetadata(t.Origin.Link.Allowance, len(v.Preview), reason)
	return v, err
}

func (v AgentCompletion) validate(turn domain.TurnID) error {
	preview, err := tool.NewModelPreview(v.Preview)
	if err != nil || !turn.Valid() || v.Terminal == 0 || !domain.ValidFingerprint(v.Origin) || v.Budget.Validate() != nil ||
		v.Budget.Allowance() > domain.MaxAgentPreviewBytes || v.Budget.ActualBytes() != len(v.Preview) ||
		(v.Last != nil) != (v.Stats.Samples != 0) || v.Last != nil && (v.Last.TurnID != turn || v.Last.SampleIndex+1 != uint32(v.Stats.Samples)) {
		return errors.New("invalid subagent receipt")
	}
	return tool.ValidateAgentOutcome(v.Code, preview, v.Bytes, v.Stats, v.Budget)
}

func NewAgentFinishedDraft(turn domain.TurnID, v AgentCompletion) (RecordDraft, error) {
	if err := v.validate(turn); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventAgentFinished, "", turn, v)
}

func decodeAgentCompletion(r Record) (AgentCompletion, error) {
	v, err := decodeKnownPayload[AgentCompletion](r, EventAgentFinished)
	if err != nil || r.Sequence != 0 && v.Terminal+1 != r.Sequence {
		return v, errors.New("invalid subagent receipt")
	}
	return v, v.validate(r.TurnID)
}

func (v AgentCompletion) Result(inv tool.Invocation, r Record) (tool.InvocationResult, error) {
	actual, err := decodeAgentCompletion(r)
	if err != nil || !reflect.DeepEqual(actual, v) {
		return tool.InvocationResult{}, errors.New("subagent completion mismatch")
	}
	proof := tool.AgentReceipt{Child: r.ThreadID, Sequence: r.Sequence, Digest: domain.ContentFingerprint(r.Payload), Stats: v.Stats, OriginalBytes: v.Bytes}
	return tool.NewAgentResult(inv, v.Code, v.Preview, &proof, v.Budget)
}

// VerifiedResult 从私有已提交事实重算预览、用量与摘要，拒绝独立改写的凭据。
func (e AgentEvidence) VerifiedResult(inv tool.Invocation, p provider.AgentProjector) (tool.InvocationResult, error) {
	if e.Finished == nil || e.Trace.Origin.Invocation != inv.InvocationID() {
		return tool.InvocationResult{}, replayCorrupt("missing agent evidence")
	}
	v, err := decodeAgentCompletion(*e.Finished)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	expected, err := e.Trace.Complete(p, v.Stats.Millis)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	return expected.Result(inv, *e.Finished)
}

// AgentEvidence 只能从已获租约的私有路径构造，不可转换成继续执行的线程。
type AgentEvidence struct {
	Trace    AgentTrace
	Plan     ReplayPlan
	Finished *Record
}

func PlanAgent(ctx context.Context, loaded LoadResult, parent ReplayedToolCall, meta SessionMetaPayload, service domain.ServiceID) (AgentEvidence, error) {
	var e AgentEvidence
	bad := replayCorrupt("subagent evidence mismatch")
	if !loaded.agent || !parent.matchesAgent() || len(loaded.Records) == 0 {
		return e, bad
	}
	batches, err := replayBatches(ctx, loaded.Records)
	if err != nil {
		return e, err
	}
	if len(batches) == 0 || len(batches[0]) != 1 {
		return e, bad
	}
	o, err := decodeAgentOrigin(batches[0][0])
	if err != nil || o.Root != meta.RootThreadID || o.Parent != parent.Origin || o.Invocation != parent.Invocation.InvocationID() ||
		o.Call != parent.Invocation.ProviderCallID() || o.Started != parent.StartedSequence || o.Link != parent.Agent ||
		o.Config.Service != service || o.Config.Family != meta.Provider || o.Config.Wire != meta.ProviderWire ||
		o.Config.Model != meta.Model {
		return e, bad
	}
	cur, err := startReplay(batches[0], loaded, true)
	if err != nil {
		return e, err
	}
	e.Trace.Origin = o
	for i, batch := range batches[1:] {
		if err := ctx.Err(); err != nil {
			return e, err
		}
		r := batch[0]
		if r.EventKind == EventAgentFinished {
			if i+2 != len(batches) || len(batch) != 1 || r.TurnID != e.Trace.Turn || e.Trace.Terminal+1 != r.Sequence || !e.Trace.Started {
				return e, bad
			}
			e.Finished = &r
			break
		}
		if err := e.Trace.Accept(batch); err != nil {
			return e, bad
		}
		if err := cur.acceptBatch(batch); err != nil {
			return e, err
		}
	}
	e.Plan, err = cur.finish(ctx, loaded)
	return e, err
}
