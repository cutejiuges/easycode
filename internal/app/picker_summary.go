package app

import (
	"context"
	"errors"
	"time"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
	"easycode/internal/tool"
	"easycode/internal/tui"
)

var errSummaryShutdown = errors.New("summary cleanup requires session shutdown")

// summaryTransfer 由单个 picker worker 独占。计费页只持有源见证，全文页才绑定目标及正文。
type summaryTransfer struct {
	fork   session.SummaryFork
	source provider.CompactionSource
	thread domain.ThreadID
	text   domain.ContextSummary
	tools  tool.CatalogSnapshot
}

func (s *pickerRun) reviewSummary(ctx context.Context, request tui.PickerRequest) (tui.SummaryReview, error) {
	var empty tui.SummaryReview
	plan, restored, err := s.current.branchSnapshot(ctx, s.owner.cwd, (*session.JournalWriter).ReadTransferSnapshot)
	if err != nil {
		return empty, err
	}
	tip, err := plan.TransferTip()
	if err != nil {
		return empty, fault.New(fault.CodeInvalidInput, "summary requires a complete committed input")
	}
	m := s.model
	m.id = request.ID
	m.summary = &summaryTransfer{tools: s.current.catalog, fork: session.SummaryFork{
		Tip: tip, RootThreadID: plan.SessionMetadata.RootThreadID, SourceProvider: plan.SessionMetadata.Provider,
	}}
	checkpoint, supplement, covered := plan.ReusableCheckpoint()
	if !covered {
		if err := s.current.binding.bindOnline(ctx, &restored); err != nil {
			return empty, err
		}
		m.summary.source, err = restored.bound.ForkSummarySource()
		if err != nil {
			return empty, fault.New(fault.CodeInvalidInput, "source window is not available for a summary")
		}
		m.stage = modelAwaitingCost
		return empty, nil
	}
	text, err := s.current.binding.history.SelectForkSummary(checkpoint)
	if err != nil {
		return empty, fault.New(fault.CodeInvalidInput, "saved summary has no unambiguous final answer")
	}
	m.summary.fork.Origin, m.summary.fork.CompactionID = session.SummaryFromCheckpoint, checkpoint.ID()
	return s.finishSummaryReview(ctx, text, supplement)
}

func (s *pickerRun) generateSummary(ctx, operation context.Context, request tui.PickerRequest) (tui.SummaryReview, error) {
	var empty tui.SummaryReview
	m := s.model
	m.stage = modelConsumed
	fork := &m.summary.fork
	run, err := s.permit.StartForkSummary(operation, chatRuntime.ForkSummaryRequest{
		HostDone: ctx.Done(), PreparationID: m.id, Source: m.summary.source, Tip: fork.Tip, TargetFamily: m.target.Provider.Family, TargetService: m.serviceID,
		TargetModel: m.target.Provider.Model, TargetProfile: m.target.ProfileName,
	})
	if err != nil {
		return empty, err
	}
	result, err := s.awaitSummary(ctx, operation, request, run)
	if err != nil {
		return empty, err
	}
	m.observed = result.Observed
	if result.Err != nil {
		switch result.Code {
		case protocol.CompactionFailureHookTrustRequired:
			return empty, fault.New(fault.CodeInvalidInput, "hook_trust_required: review the check in /hooks on the source")
		case protocol.CompactionFailureHookTrustDenied:
			return empty, fault.New(fault.CodeInvalidInput, "hook_trust_denied: reset the decision in /hooks before reviewing again")
		}
		return empty, result.Err
	}
	if err := operation.Err(); err != nil {
		return empty, err
	}
	plan, _, err := s.current.branchSnapshot(operation, s.owner.cwd, (*session.JournalWriter).ReadTransferSnapshot)
	if err != nil {
		return empty, err
	}
	tip, err := plan.GeneratedTransferTip(operation, fork.Tip, run.ID, provider.SummarySHA256(result.Summary))
	if err != nil {
		return empty, fault.Wrap(fault.CodeInvalidInput, "source changed during summary generation. Reopen /model and review again.", err)
	}
	fork.Tip, fork.CompactionID, fork.Origin = tip, run.ID, session.SummaryFromGeneration
	m.id = request.ID
	return s.finishSummaryReview(operation, result.Summary, false)
}

// awaitSummary 不把终端读取作为生成或关闭的前提。普通取消等待唯一收尾，退出或超时
// 直接交还给 pickerRun 的关闭路径，以便 chatShutdown 升级关闭阻塞的 Provider。
func (s *pickerRun) awaitSummary(ctx, operation context.Context, request tui.PickerRequest, run *chatRuntime.ForkSummaryRun) (chatRuntime.ForkSummaryResult, error) {
	cancelled, progress := operation.Done(), run.Progress
	var deadline <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return chatRuntime.ForkSummaryResult{}, errSummaryShutdown
		case <-cancelled:
			timer := time.NewTimer(shutdownTimeout)
			defer timer.Stop()
			deadline, cancelled = timer.C, nil
		case <-deadline:
			return chatRuntime.ForkSummaryResult{}, errSummaryShutdown
		case phase, ok := <-progress:
			if !ok {
				progress = nil
				continue
			}
			if phase == chatRuntime.ForkSummaryGenerating {
				select {
				case s.owner.results <- tui.PickerResult{Request: request, Stage: tui.PickerProgress, Progress: tui.SummaryProgress{ID: run.ID, Generating: true}}:
				default:
				}
			}
		case result := <-run.Done:
			return result, nil
		}
	}
}

func (s *pickerRun) finishSummaryReview(ctx context.Context, text domain.ContextSummary, supplement bool) (tui.SummaryReview, error) {
	var empty tui.SummaryReview
	m, ops := s.model, s.owner.operations
	target := m.summary
	plan, err := loadChatPlan(*m.target, ops.cwd, chatResourceHooks{interactiveApprovals: true, environment: ops.environment, pluginDirs: ops.pluginDirs})
	if err != nil {
		return empty, err
	}
	id, err := domain.GenerateThreadID()
	if err != nil {
		return empty, fault.New(fault.CodeSessionWrite, "session identity could not be generated")
	}
	target.thread, target.text = id, text
	target.fork.SummarySHA256 = provider.SummarySHA256(text)
	native, err := plan.binding.history.EncodeImportedSummary(text)
	if err != nil {
		return empty, fault.New(fault.CodeInvalidInput, "summary cannot be encoded for the selected provider")
	}
	target.fork.NativeSummary = native.Payload()
	if err := target.preflight(plan, ops.environment, session.RootJournalConfig{CreationCWD: ops.cwd, Provider: m.target.Provider.Family,
		ProviderWire: plan.binding.wire, Model: m.target.Provider.Model, ServiceID: m.serviceID}); err != nil {
		return empty, err
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	m.view.SourceSeq, m.view.TargetThread = target.fork.Tip.Sequence(), target.thread
	m.stage = modelReviewing
	return tui.SummaryReview{Text: text, Generated: target.fork.Origin == session.SummaryFromGeneration, Supplement: supplement}, nil
}

// preflight 只使用无执行器的双协议工具快照和本次工作区已有的扩展，不借用源模型计划或任务。
func (s *summaryTransfer) preflight(plan chatPlan, env *chatEnvironment, config session.RootJournalConfig) error {
	if err := s.fork.Preflight(s.thread, config); err != nil {
		return fault.New(fault.CodeInvalidInput, "summary cannot be stored for this target")
	}
	skills := env.extensions.skills.Catalog()
	input, err := provider.NewSamplingInput(plan.settings.Inference)
	if err == nil {
		input, err = input.WithProjectInstructions(plan.instructions)
	}
	if err == nil {
		input, err = input.WithToolCatalog(s.tools)
	}
	if err == nil {
		input, err = input.WithSkillCatalog(skills)
	}
	if err != nil {
		return fault.New(fault.CodeInvalidConfiguration, "summary target context is invalid")
	}
	source := provider.HistorySource{ThreadID: s.thread, Family: config.Provider, Wire: config.ProviderWire, Model: config.Model}
	view, footprint, err := plan.binding.history.PreviewImportedSummary(source, input, plan.settings.Cache, s.text)
	if err != nil {
		return fault.New(fault.CodeInvalidInput, "summary and first input cannot be encoded for this target")
	}
	planning, err := contextplan.NewWindowPlanningInput(plan.profile, s.tools, plan.instructions, skills, domain.NewNoTaskProgress(), view, footprint, plan.budget)
	if err != nil {
		return fault.New(fault.CodeInvalidConfiguration, "summary target context is unavailable")
	}
	candidate, err := contextplan.NewPlanner().Plan(planning)
	if err != nil {
		return fault.New(fault.CodeInvalidConfiguration, "summary target context could not be planned")
	}
	switch candidate.Decision().State() {
	case contextplan.BudgetIndeterminate:
		return fault.New(fault.CodeInvalidInput, "target context estimate is incomplete")
	case contextplan.BudgetOverLimit:
		return fault.New(fault.CodeContextLimitExceeded, "summary and first input do not fit the target context budget")
	}
	return nil
}
