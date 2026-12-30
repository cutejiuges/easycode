package app

import (
	"context"
	"errors"
	"io/fs"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func (s *assembledSession) releaseAgent() error {
	lease := s.agentLease
	if lease == nil {
		return nil
	}
	s.agentLease = nil
	return lease.Close()
}

// checkAgent 在父日志修复和产物清理前完成。父结果一旦存在，就不再依赖私有文件。
func (s *sessionService) checkAgent(ctx context.Context, b sessionProvider, plan session.ReplayPlan, p session.ToolRecoveryPlan) (session.ToolRecoveryPlan, *session.JournalLease, error) {
	for _, c := range p.Calls() {
		if c.State != session.ReplayedToolCallStarted || c.Invocation.Capability() != tool.CapabilityAgent {
			continue
		}
		lease, err := s.repository.OpenAgent(ctx, c.Agent)
		if session.IsJournalBusy(err) {
			return p, nil, fault.New(fault.CodeSessionBusy, "subagent is still active")
		}
		var result tool.InvocationResult
		if err == nil {
			result, err = s.verifyAgent(ctx, lease, b, plan.SessionMetadata, c)
		} else if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		if err == nil {
			p, err = p.WithAgentEvidence(c.Invocation.InvocationID(), result)
		}
		if err != nil {
			if lease != nil {
				err = errors.Join(err, lease.Close())
			}
			return p, nil, resumeValidationError("verify subagent evidence failed", err)
		}
		return p, lease, nil
	}
	return p, nil, nil
}

func (s *sessionService) verifyAgent(ctx context.Context, lease *session.JournalLease, b sessionProvider, meta session.SessionMetaPayload, c session.ReplayedToolCall) (tool.InvocationResult, error) {
	var empty tool.InvocationResult
	loaded, err := session.NewLoader().Load(ctx, lease)
	if err != nil {
		return empty, err
	}
	e, err := session.PlanAgent(ctx, loaded, c, meta, b.serviceID)
	if err != nil {
		return empty, err
	}
	cfg := e.Trace.Origin.Config
	catalog, err := tool.AgentCatalog(c.Agent.Role)
	if err != nil {
		return empty, err
	}
	view, err := catalog.View(cfg.Family)
	if err != nil || view.Fingerprint() != cfg.Tools || cfg.Instructions != domain.ContentFingerprint([]byte(contextplan.ExecutionInstructions(domain.WorkModeDefault, c.Agent.Role))) {
		return empty, errors.New("invalid agent request sources")
	}
	if err = validateSampleUsageEvidence(ctx, b.history, e.Plan, &domain.ThreadUsage{}); err != nil {
		return empty, err
	}
	records, err := orderedRestoreRecords(ctx, e.Plan)
	if err != nil {
		return empty, err
	}
	input, _ := c.Invocation.Agent()
	projector, err := b.history.AgentHistory(ctx, cfg.Model, records, input.Prompt)
	if err != nil || e.Finished == nil {
		return empty, err
	}
	result, err := e.VerifiedResult(c.Invocation, projector)
	if err != nil {
		return empty, err
	}
	return result, s.repository.ConfirmJournalDurability(ctx, lease)
}
