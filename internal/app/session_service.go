package app

import (
	"context"
	"errors"
	"io/fs"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
)

type sessionService struct {
	recovery          *recoveryAttempt
	repository        *session.Repository
	expectedResumeCWD string
	load              func(context.Context, *session.JournalLease) (session.LoadResult, error)
	plan              func(context.Context, session.LoadResult) (session.ReplayPlan, error)
	start             func(*session.JournalLease, session.Identity, uint64) (journalStartResult, error)
}

var errResumeDirectory = errors.New("session working directory is incompatible")

type journalStartResult struct {
	writer      managedJournal
	transferred bool
}

type managedJournal interface {
	chatRuntimeJournal
	Close(context.Context) error
}

type chatRuntimeJournal interface {
	AppendBatch(context.Context, []session.RecordDraft) ([]session.Record, error)
	Poisoned() bool
}

type assembledSession struct {
	pendingAgent    *checkedAgent
	pendingReport   *session.PendingAgentReport
	agentHigh       uint64
	rootThreadID    domain.ThreadID
	pendingCommand  session.BackgroundCommand
	latestLocalTurn domain.TurnID
	invocations     session.InvocationHistory
	creationCWD     string
	hookRecovery    []session.RecordDraft
	title           domain.SessionTitle
	parentThreadID  domain.ThreadID
	threadUsage     domain.ThreadUsage
	compactions     []compactionTranscript
	imported        *domain.ContextSummary
	nativeCommits   []session.NativeCommitRecord
	tools           []session.ToolHistoryEntry
	identity        session.Identity
	conversation    provider.Conversation
	bound           chatRuntime.BoundConversation
	projector       provider.TranscriptProjector
	writer          managedJournal
	history         domain.SemanticHistoryView
	repair          session.RepairReport
	pendingTurn     session.TurnRecovery
	agentLeases     *resourceCleanup
	stops           []session.ReplayedStop
	tasks           domain.TaskProgressState
}

func newSessionService(repository *session.Repository) *sessionService {
	return &sessionService{
		repository: repository,
		load:       session.NewLoader().Load,
		plan:       session.NewReplayPlanner().Plan,
		start: func(lease *session.JournalLease, identity session.Identity, nextSequence uint64) (journalStartResult, error) {
			writer, startErr := session.StartJournalWriter(lease, identity, nextSequence)
			if startErr != nil {
				return journalStartResult{}, startErr
			}
			return journalStartResult{writer: writer, transferred: true}, nil
		},
	}
}

func (service *sessionService) create(
	ctx context.Context,
	binding sessionProvider,
	model string,
	creationCWD string,
) (assembledSession, error) {
	identity, err := session.GenerateRootIdentity()
	if err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "create session identity failed", err)
	}
	config := rootConfig(binding, model, creationCWD)
	assembled, err := emptySession(binding, identity, config.CreationCWD)
	if err != nil {
		return assembledSession{}, err
	}
	if err := binding.bindOnline(ctx, &assembled); err != nil {
		return assembledSession{}, err
	}
	writer, _, err := session.CreateRootJournal(ctx, service.repository, identity, config)
	if err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "create session journal failed", err)
	}
	assembled.writer = writer
	return assembled, nil
}

func rootConfig(binding sessionProvider, model, cwd string) session.RootJournalConfig {
	return session.RootJournalConfig{
		Provider: binding.factory.Family(), ProviderWire: binding.wire, Model: model,
		ServiceID: binding.serviceID, CreationCWD: cwd,
	}
}

func emptySession(binding sessionProvider, identity session.Identity, cwd string) (assembledSession, error) {
	conversation, err := binding.factory.NewConversation(identity.ThreadID)
	if err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeProviderUnavailable, "create conversation failed", err)
	}
	if err := binding.validateConversation(conversation); err != nil {
		return assembledSession{}, err
	}
	return assembledSession{
		rootThreadID: identity.ThreadID, identity: identity, conversation: conversation, creationCWD: cwd,
		history: conversation.ProjectHistory(), tasks: domain.NewNoTaskProgress(),
	}, nil
}

func (service *sessionService) resume(
	ctx context.Context,
	binding sessionProvider,
	model string,
	threadID domain.ThreadID,
) (assembled assembledSession, resultErr error) {
	lease, err := service.repository.Open(ctx, threadID)
	if err != nil {
		if session.IsJournalBusy(err) {
			return assembledSession{}, fault.New(fault.CodeSessionBusy, "session thread is already active")
		}
		if errors.Is(err, fs.ErrNotExist) {
			return assembledSession{}, fault.New(fault.CodeSessionNotFound, "session thread was not found")
		}
		return assembledSession{}, fault.Wrap(fault.CodeSessionCorruption, "open session journal failed", err)
	}
	defer func() {
		if lease != nil {
			closeErr := lease.Close()
			service.recovery.cleanup(closeErr)
			resultErr = withCleanup(resultErr, closeErr)
		}
	}()
	if err := service.repository.CheckThreadSpace(threadID, false); err != nil {
		return assembledSession{}, fault.New(fault.CodeSessionCorruption, "session thread namespace conflict")
	}
	loaded, err := service.load(ctx, lease)
	if err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeSessionCorruption, "load session journal failed", err)
	}
	validated, plan, err := service.restore(ctx, binding, model, threadID, loaded)
	if err != nil {
		return assembledSession{}, err
	}
	// 装配尚未接管时，先逆序释放子租约，再归还父 writer 或原租约。
	defer func() {
		if resultErr != nil {
			resultErr = validated.finishAgents(service.recovery, resultErr)
			if validated.writer != nil {
				resultErr = withCleanup(resultErr, service.recovery.closeJournal(validated.writer))
			}
		}
	}()
	// 只读还原不移交执行权。确认分支后才能修复或接管日志。
	if source, ok := plan.PendingAgent(); ok {
		validated.agentLeases = &resourceCleanup{}
		checked, err := service.checkBackgroundAgent(ctx, binding, plan, source, validated.agentLeases)
		if err != nil {
			return assembledSession{}, err
		}
		validated.pendingAgent = checked
	} else if p, ok := plan.PendingReport(); ok {
		validated.pendingReport = &p
	}
	for _, e := range plan.Tools {
		if e.Origin.ThreadID == threadID && e.Settlement != nil {
			validated.agentHigh = max(validated.agentHigh, e.Settlement.Sequence)
		}
	}
	var interrupted *session.InterruptedTail
	switch recovery := plan.TurnRecovery().(type) {
	case nil:
	case session.InterruptedTail:
		interrupted = &recovery
	case session.ToolRecoveryPlan:
		if validated.agentLeases == nil {
			validated.agentLeases = &resourceCleanup{}
		}
		checked, err := service.checkAgents(ctx, binding, plan, recovery, validated.agentLeases)
		if err != nil {
			return assembledSession{}, err
		}
		validated.pendingTurn = checked
	case session.StopRecoveryPlan:
		validated.pendingTurn = recovery
	default:
		return assembledSession{}, fault.New(fault.CodeSessionCorruption, "invalid turn recovery decision")
	}
	if err := binding.bindOnline(ctx, &validated); err != nil {
		return assembledSession{}, err
	}
	if plan.Branch != nil || loaded.InitialRoot() {
		if err := service.repository.ConfirmJournalDurability(ctx, lease); err != nil {
			if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
				return assembledSession{}, err
			}
			return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "confirm session journal durability failed", err)
		}
	}
	if loaded.NeedsRepair() {
		service.recovery.mutating()
		report, repairErr := session.NewLoader().Repair(ctx, lease, loaded)
		service.recovery.journalMutation(report.Repaired, repairErr)
		if repairErr != nil {
			return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "repair session journal failed", repairErr)
		}
		loaded.Repair = report
	}
	if err := ctx.Err(); err != nil {
		return assembledSession{}, err
	}
	started, err := service.start(lease, loaded.Identity, loaded.NextSequence)
	if err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "start session journal writer failed", err)
	}
	validated.writer = started.writer
	if validated.writer == nil {
		return assembledSession{}, fault.New(fault.CodeSessionWrite, "start session journal writer failed")
	}
	if started.transferred {
		lease = nil
	}
	if plan.HasIndependentRecovery() || interrupted != nil {
		service.recovery.mutating()
		journal := &recoveryJournal{writer: validated.writer, attempt: service.recovery}
		if err := validated.reconcileWriter(ctx, journal, &plan, interrupted); err != nil {
			return assembledSession{}, err
		}
	}
	if !started.transferred {
		return assembledSession{}, fault.New(fault.CodeSessionWrite, "session journal ownership was not transferred")
	}
	if err := ctx.Err(); err != nil {
		return assembledSession{}, err
	}
	validated.repair = loaded.Repair
	return validated, nil
}

// reconcileWriter 在同一租约内按日志顺序收尾，只把未结算的异步运行交给后续装配。
func (target *assembledSession) reconcileWriter(ctx context.Context, journal chatRuntimeJournal, plan *session.ReplayPlan, interrupted *session.InterruptedTail) error {
	if operation, ok := plan.PendingForkSummary(); ok {
		draft, err := session.NewInterruptedForkSummaryDraft(operation.ID)
		if err == nil {
			_, err = journal.AppendBatch(ctx, []session.RecordDraft{draft})
		}
		if err != nil {
			return fault.Wrap(fault.CodeSessionWrite, "close interrupted fork summary failed", err)
		}
		target.threadUsage.UnavailableForkSummaries++
	}
	if operation, ok := plan.PendingCompaction(); ok {
		if err := reconcileInterruptedCompaction(ctx, journal, operation); err != nil {
			return fault.Wrap(fault.CodeSessionWrite, "close interrupted compaction failed", err)
		}
		// 新补写的失败记录尚不在本次回放计划中，只在 Sync 成功后计入。
		target.threadUsage.UnavailableCompactions++
	}
	if post, ok := plan.PendingPostCompact(); ok {
		if err := reconcileInterruptedPostCompact(ctx, journal, post); err != nil {
			return fault.Wrap(fault.CodeSessionWrite, "close interrupted post-compact hook failed", err)
		}
	}
	if start, ok := plan.PendingSessionStart(); ok {
		draft, closeErr := start.CloseDraft()
		if closeErr == nil {
			_, closeErr = journal.AppendBatch(ctx, []session.RecordDraft{draft})
		}
		if closeErr != nil {
			return fault.Wrap(fault.CodeSessionWrite, "close interrupted session start hook failed", closeErr)
		}
	}
	if prompt, ok := plan.PendingPromptSubmit(); ok {
		drafts, closeErr := prompt.CloseDrafts()
		if closeErr != nil {
			return fault.Wrap(fault.CodeSessionWrite, "build interrupted prompt submit hook closure failed", closeErr)
		}
		if err := appendHookClosures(ctx, journal, drafts); err != nil {
			return fault.Wrap(fault.CodeSessionWrite, "close interrupted prompt submit hook failed", err)
		}
	}
	deferred, err := plan.InterruptedHookRuns(true)
	if err != nil {
		return err
	}
	closures, err := plan.InterruptedHookRuns(false)
	if err != nil {
		return err
	}
	if err := appendHookClosures(ctx, journal, closures); err != nil {
		return fault.Wrap(fault.CodeSessionWrite, "close interrupted hook run failed", err)
	}
	if interrupted != nil {
		failureDraft, draftErr := session.NewTurnFailedDraft(interrupted.TurnID, session.TurnFailedPayload{
			Code: "session_interrupted", Message: "session turn was interrupted",
		})
		if draftErr != nil {
			return fault.Wrap(
				fault.CodeSessionWrite, "build interrupted session turn failed",
				draftErr,
			)
		}
		_, appendErr := journal.AppendBatch(ctx, []session.RecordDraft{failureDraft})
		if appendErr != nil {
			return fault.Wrap(
				fault.CodeSessionWrite, "close interrupted session turn failed",
				appendErr,
			)
		}
	}
	target.hookRecovery = deferred
	return nil
}

func (service *sessionService) restore(
	ctx context.Context,
	binding sessionProvider,
	model string,
	threadID domain.ThreadID,
	loaded session.LoadResult,
) (assembledSession, session.ReplayPlan, error) {
	plan, err := service.plan(ctx, loaded)
	if err != nil {
		return assembledSession{}, session.ReplayPlan{}, resumeValidationError("validate session replay failed", err)
	}
	metadata := plan.SessionMetadata
	if plan.Identity.ThreadID != threadID {
		return assembledSession{}, session.ReplayPlan{}, fault.New(fault.CodeSessionIncompatible, "session journal thread does not match requested identity")
	}
	if service.expectedResumeCWD != "" && metadata.CreationCWD != service.expectedResumeCWD {
		return assembledSession{}, session.ReplayPlan{}, fault.Wrap(fault.CodeSessionIncompatible, "session working directory is incompatible", errResumeDirectory)
	}
	if !rootConfig(binding, model, service.expectedResumeCWD).MatchesProvider(metadata, plan.ServiceID) {
		return assembledSession{}, session.ReplayPlan{}, fault.New(fault.CodeSessionIncompatible, "session provider configuration is incompatible")
	}
	if err := ctx.Err(); err != nil {
		return assembledSession{}, session.ReplayPlan{}, err
	}
	// 只在本次恢复内累计，全部校验通过后才移交给运行时。
	var usage domain.ThreadUsage
	if err := validateSampleUsageEvidence(ctx, binding.history, plan, &usage); err != nil {
		return assembledSession{}, session.ReplayPlan{}, resumeValidationError("sample usage is invalid", err)
	}
	commits, err := orderedRestoreRecords(ctx, plan)
	if err != nil {
		return assembledSession{}, session.ReplayPlan{}, resumeValidationError("build provider restore evidence failed", err)
	}

	conversation, checkpoints, err := binding.factory.RestoreConversation(ctx, plan.Identity.ThreadID, commits)
	if err != nil {
		return assembledSession{}, session.ReplayPlan{}, resumeValidationError("restore provider native history failed", err)
	}
	if err := validateCompactionUsageEvidence(ctx, binding.history, checkpoints, plan, &usage); err != nil {
		return assembledSession{}, session.ReplayPlan{}, resumeValidationError("compaction usage is invalid", err)
	}
	var imported *domain.ContextSummary
	if origin := plan.ImportedSummary; origin != nil {
		envelope, err := importedEnvelope(origin)
		if err != nil {
			return assembledSession{}, session.ReplayPlan{}, resumeValidationError("summary origin is invalid", err)
		}
		summary, err := binding.history.ReadImportedSummary(envelope, origin.SummarySHA256)
		if err != nil {
			return assembledSession{}, session.ReplayPlan{}, resumeValidationError("summary transcript is invalid", err)
		}
		imported = &summary
	}
	compactions, err := restoreCompactionTranscript(ctx, checkpoints, plan)
	if err != nil {
		return assembledSession{}, session.ReplayPlan{}, resumeValidationError("compaction transcript is invalid", err)
	}
	if err := ctx.Err(); err != nil {
		return assembledSession{}, session.ReplayPlan{}, err
	}
	if err := binding.validateConversation(conversation); err != nil {
		return assembledSession{}, session.ReplayPlan{}, err
	}
	tasks, taskErr := plan.TaskProgress()
	if taskErr != nil {
		return assembledSession{}, session.ReplayPlan{}, fault.New(fault.CodeSessionCorruption, "task progress history is invalid")
	}
	return assembledSession{
		pendingCommand: plan.PendingCommand(),
		creationCWD:    metadata.CreationCWD, compactions: compactions, imported: imported, identity: plan.Identity, conversation: conversation,
		rootThreadID: plan.SessionMetadata.RootThreadID, parentThreadID: plan.ThreadMetadata.ParentThreadID, threadUsage: usage,
		title:         plan.Title,
		tools:         plan.Tools,
		invocations:   plan.Invocations,
		stops:         plan.Stops,
		nativeCommits: plan.NativeCommits, latestLocalTurn: plan.LatestLocalTurn,
		history: conversation.ProjectHistory(),
		tasks:   tasks,
	}, plan, nil
}

func resumeValidationError(message string, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fault.Wrap(fault.CodeSessionCorruption, message, err)
}

func nativeRestoreRecords(ctx context.Context, records []session.NativeCommitRecord) ([]provider.RestoreRecord, error) {
	commits := make([]provider.RestoreRecord, 0, len(records))
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		commit, buildErr := provider.NewNativeCommitEnvelope(
			record.Commit.Provider, record.Commit.Wire,
			record.Commit.Payload,
		)
		if buildErr != nil {
			return nil, fault.Wrap(fault.CodeSessionCorruption, "session native commit envelope is invalid", buildErr)
		}
		var restored provider.RestoreRecord
		switch record.Role {
		case domain.NativeCommitAgentReport:
			if record.Agent == nil {
				return nil, fault.New(fault.CodeSessionCorruption, "missing subagent report")
			}
			restored, buildErr = provider.NewAgentRestoreRecord(*record.Agent, commit)
		case domain.NativeCommitAsyncHookContext:
			if record.Commit.Async == nil {
				return nil, fault.New(fault.CodeSessionCorruption, "missing async context delivery")
			}
			restored, buildErr = provider.NewAsyncRestoreRecord(*record.Commit.Async, commit)
		case domain.NativeCommitSessionStartContext:
			if record.SessionStart == nil {
				return nil, fault.New(fault.CodeSessionCorruption, "missing session start context evidence")
			}
			restored, buildErr = provider.NewSessionStartContextRestoreRecord(record.SessionStart.Target, record.SessionStart.Proofs, commit)
		case domain.NativeCommitUserInputs:
			restored, buildErr = provider.NewInputRestoreRecord(record.Inputs, commit)
		case domain.NativeCommitSample:
			if record.Rejected != nil {
				restored, buildErr = provider.NewRejectedRestoreRecord(record.TurnID, record.Role, commit, record.Rejected.Calls)
			} else {
				restored, buildErr = provider.NewSampleRestoreRecord(record.TurnID, commit)
			}
		case domain.NativeCommitHookFeedback:
			if record.Feedback == nil {
				return nil, fault.New(fault.CodeSessionCorruption, "missing stop feedback evidence")
			}
			restored, buildErr = provider.NewStopFeedbackRestoreRecord(*record.Feedback, commit)
		case domain.NativeCommitToolOutputs:
			if record.Rejected != nil && len(record.ToolOutputs) == 0 {
				restored, buildErr = provider.NewRejectedRestoreRecord(record.TurnID, record.Role, commit, record.Rejected.Calls)
			} else {
				restored, buildErr = provider.NewToolOutputRestoreRecord(record.TurnID, commit, record.ToolOutputs)
			}
		default:
			return nil, fault.New(fault.CodeSessionCorruption, "unknown native commit role")
		}
		if buildErr != nil {
			return nil, buildErr
		}
		commits = append(commits, restored)
	}
	return commits, nil
}
