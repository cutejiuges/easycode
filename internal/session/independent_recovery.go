package session

import (
	"easycode/internal/domain"
	"easycode/internal/provider"
)

// independentRecovery 仅在完整回放的成功出口冻结。各项是否存在由日志语法决定。
type independentRecovery struct {
	agent        *BackgroundAgent
	report       *PendingAgentReport
	command      BackgroundCommand
	compaction   *CompactionRecovery
	forkSummary  *CompactionRecovery
	postCompact  *PostCompactRecoveryPlan
	sessionStart *SessionStartRecoveryPlan
	promptSubmit *PromptSubmitRecoveryPlan
	runs         []*hookRun
}

// CompactionRecovery 是恢复原生顺序和关闭未完成压缩所需的起始证据。
type CompactionRecovery struct {
	Sequence uint64
	Scope    domain.CompactionScope
	ID       domain.CompactionID
	Source   provider.CompactionSource
}

func (c *replayCursor) collectIndependentRecovery() {
	work := &c.plan.independent
	work.command = c.plan.command.command
	if a := &c.plan.agent; a.pending() {
		source := a.source
		work.agent = &source
	} else if a.call != nil {
		report := a.source.Report(*a.call.settlement)
		work.report = &report
	}
	work.runs = c.plan.runs.pending
	if op := c.compaction.active; op != nil {
		pending := &CompactionRecovery{
			Sequence: op.StartedSequence, Scope: op.Started.Scope, ID: op.Started.ID, Source: op.Started.Source,
		}
		if c.compaction.generatingFork {
			work.forkSummary = pending
		} else {
			work.compaction = pending
		}
	}
	if c.compaction.postCompact != nil {
		work.postCompact = &PostCompactRecoveryPlan{state: *c.compaction.postCompact}
	}
	if c.sessionStart.open != nil {
		work.sessionStart = &SessionStartRecoveryPlan{prefix: *c.sessionStart.open}
	}
	if c.active != nil && c.active.promptSubmit.open() {
		work.promptSubmit = &PromptSubmitRecoveryPlan{prefix: *c.active.promptSubmit}
	}
}

// HasRecoveryWork 报告已验证前缀的全部未完成义务。Loader 的物理尾修另计。
func (p ReplayPlan) HasRecoveryWork() bool {
	return p.recovery != nil || p.HasIndependentRecovery()
}

// HasIndependentRecovery 包含延后交给运行层的异步结算，不含单独的工具或 Stop 补偿。
func (p ReplayPlan) HasIndependentRecovery() bool {
	w := &p.independent
	return w.agent != nil || w.command.Receipt != 0 || w.forkSummary != nil || w.compaction != nil || w.postCompact != nil || w.sessionStart != nil || w.promptSubmit != nil || len(w.runs) != 0
}

// PendingCompaction 只返回压缩开始时的来源，不交出回放中的检查和任务指针。
func (p ReplayPlan) PendingCompaction() (CompactionRecovery, bool) {
	if p.independent.compaction == nil {
		return CompactionRecovery{}, false
	}
	return *p.independent.compaction, true
}

// PendingForkSummary 只返回源摘要未完成的开始事实，恢复不重跑生成。
func (p ReplayPlan) PendingForkSummary() (CompactionRecovery, bool) {
	if p.independent.forkSummary == nil {
		return CompactionRecovery{}, false
	}
	return *p.independent.forkSummary, true
}

// PendingPostCompact 返回已安装检查点尚需结束的检查。
func (p ReplayPlan) PendingPostCompact() (PostCompactRecoveryPlan, bool) {
	if p.independent.postCompact == nil {
		return PostCompactRecoveryPlan{}, false
	}
	return *p.independent.postCompact, true
}

// PendingSessionStart 返回尚未关闭的激活检查，包含无活动回合的压缩后检查。
func (p ReplayPlan) PendingSessionStart() (SessionStartRecoveryPlan, bool) {
	if p.independent.sessionStart == nil {
		return SessionStartRecoveryPlan{}, false
	}
	return *p.independent.sessionStart, true
}

// PendingPromptSubmit 返回尚需按原记录粒度结算的提交检查。
func (p ReplayPlan) PendingPromptSubmit() (PromptSubmitRecoveryPlan, bool) {
	if p.independent.promptSubmit == nil {
		return PromptSubmitRecoveryPlan{}, false
	}
	return *p.independent.promptSubmit, true
}

// PendingCommand 在工具及检查补偿完成后才能结清。
func (p ReplayPlan) PendingCommand() BackgroundCommand { return p.independent.command }

func (p ReplayPlan) PendingAgent() (BackgroundAgent, bool) {
	if p.independent.agent == nil {
		return BackgroundAgent{}, false
	}
	return *p.independent.agent, true
}
func (p ReplayPlan) PendingReport() (PendingAgentReport, bool) {
	if p.independent.report == nil {
		return PendingAgentReport{}, false
	}
	return *p.independent.report, true
}
