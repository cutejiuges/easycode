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

// releaseAgents 供正常交接和装配回滚共用。先取走所有权，防止重复报告同一关闭错误。
func (s *assembledSession) releaseAgents() error {
	leases := s.agentLeases
	s.agentLeases = nil
	if leases == nil {
		return nil
	}
	return leases.close()
}

func (s *assembledSession) finishAgents(attempt *recoveryAttempt, primary error) error {
	closeErr := s.releaseAgents()
	attempt.cleanup(closeErr)
	return withCleanup(primary, closeErr)
}

// checkAgents 依父调用顺序核验所有缺口，首次修复之前保持已打开的全部子租约。
func (s *sessionService) checkAgents(ctx context.Context, b sessionProvider, plan session.ReplayPlan, p session.ToolRecoveryPlan, leases *resourceCleanup) (session.ToolRecoveryPlan, error) {
	for _, c := range p.Calls() {
		if c.State != session.ReplayedToolCallStarted || c.Invocation.Capability() != tool.CapabilityAgent {
			continue
		}
		lease, err := s.repository.OpenAgent(ctx, c.Agent)
		var result tool.InvocationResult
		switch {
		case err == nil:
			leases.add(lease.Close)
			result, err = s.verifyAgent(ctx, lease, b, plan.SessionMetadata, c)
		case session.IsJournalBusy(err):
			return p, fault.New(fault.CodeSessionBusy, "subagent is still active")
		case errors.Is(err, fs.ErrNotExist):
			err = nil
		}
		if err == nil {
			p, err = p.WithAgentEvidence(c.Invocation.InvocationID(), result)
		}
		if err != nil {
			return p, resumeValidationError("verify subagent evidence failed", err)
		}
	}
	return p, p.CheckAgentEvidence()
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
	if err != nil {
		return empty, err
	}
	var result tool.InvocationResult
	if e.Finished != nil {
		result, err = e.VerifiedResult(c.Invocation, projector)
		if err != nil {
			return empty, err
		}
	}
	// 只有当前租约仍对应唯一的正式文件，未完成前缀才足以证明缺证。
	return result, s.repository.ConfirmJournalDurability(ctx, lease)
}
