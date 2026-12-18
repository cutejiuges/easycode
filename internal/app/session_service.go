package app

import (
	"context"
	"errors"
	"io/fs"
	"time"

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
	creationCWD    string
	hookRecovery   []session.RecordDraft
	title          domain.SessionTitle
	parentThreadID domain.ThreadID
	threadUsage    domain.ThreadUsage
	compactions    []compactionTranscript
	nativeCommits  []session.NativeCommitRecord
	tools          []session.ToolHistoryEntry
	identity       session.Identity
	conversation   provider.Conversation
	bound          chatRuntime.BoundConversation
	projector      provider.TranscriptProjector
	writer         managedJournal
	history        domain.SemanticHistoryView
	repair         session.RepairReport
	pendingTurn    session.TurnRecovery
	stops          []session.ReplayedStop
	tasks          domain.TaskProgressState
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
		CreationCWD: cwd, CreatedAt: time.Now().UTC(),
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
		identity: identity, conversation: conversation, creationCWD: cwd,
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
			resultErr = errors.Join(resultErr, closeErr)
		}
	}()
	loaded, err := service.load(ctx, lease)
	if err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeSessionCorruption, "load session journal failed", err)
	}
	validated, plan, err := service.restore(ctx, binding, model, threadID, loaded)
	if err != nil {
		return assembledSession{}, err
	}
	// 只读还原不移交执行权。确认分支后才能修复或接管日志。
	var interrupted *session.InterruptedTail
	switch recovery := plan.TurnRecovery().(type) {
	case nil:
	case session.InterruptedTail:
		interrupted = &recovery
	case session.ToolRecoveryPlan, session.StopRecoveryPlan:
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
	writer := started.writer
	if writer == nil {
		return assembledSession{}, fault.New(fault.CodeSessionWrite, "start session journal writer failed")
	}
	defer func() {
		if resultErr != nil {
			resultErr = errors.Join(resultErr, service.recovery.closeJournal(writer))
		}
	}()
	if started.transferred {
		lease = nil
	}
	if plan.HasOpenHookRuns() || plan.InterruptedCompaction != nil || plan.InterruptedPostCompact != nil || plan.InterruptedSessionStart != nil ||
		plan.InterruptedPromptSubmit != nil || interrupted != nil {
		service.recovery.mutating()
	}
	journal := &recoveryJournal{writer: writer, attempt: service.recovery}
	if err := reconcileInterruptedCompaction(ctx, journal, plan.InterruptedCompaction); err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "close interrupted compaction failed", err)
	}
	if plan.InterruptedCompaction != nil {
		// 新补写的失败记录尚不在本次回放计划中，只在 Sync 成功后计入。
		validated.threadUsage.UnavailableCompactions++
	}
	if plan.InterruptedPostCompact != nil {
		if err := reconcileInterruptedPostCompact(ctx, journal, *plan.InterruptedPostCompact); err != nil {
			return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "close interrupted post-compact hook failed", err)
		}
	}
	if plan.InterruptedSessionStart != nil {
		draft, closeErr := plan.InterruptedSessionStart.CloseDraft()
		if closeErr == nil {
			_, closeErr = journal.AppendBatch(ctx, []session.RecordDraft{draft})
		}
		if closeErr != nil {
			return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "close interrupted session start hook failed", closeErr)
		}
	}
	if plan.InterruptedPromptSubmit != nil {
		drafts, closeErr := plan.InterruptedPromptSubmit.CloseDrafts()
		if closeErr != nil {
			return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "build interrupted prompt submit hook closure failed", closeErr)
		}
		if err := appendHookClosures(ctx, journal, drafts); err != nil {
			return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "close interrupted prompt submit hook failed", err)
		}
	}
	validated.hookRecovery, err = plan.InterruptedHookRuns(true)
	if err != nil {
		return assembledSession{}, err
	}
	closures, err := plan.InterruptedHookRuns(false)
	if err != nil {
		return assembledSession{}, err
	}
	if err := appendHookClosures(ctx, journal, closures); err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "close interrupted hook run failed", err)
	}
	if interrupted != nil {
		failureDraft, draftErr := session.NewTurnFailedDraft(interrupted.TurnID, session.TurnFailedPayload{
			Code: "session_interrupted", Message: "session turn was interrupted",
		})
		if draftErr != nil {
			return assembledSession{}, fault.Wrap(
				fault.CodeSessionWrite, "build interrupted session turn failed",
				draftErr,
			)
		}
		_, appendErr := journal.AppendBatch(ctx, []session.RecordDraft{failureDraft})
		if appendErr != nil {
			return assembledSession{}, fault.Wrap(
				fault.CodeSessionWrite, "close interrupted session turn failed",
				appendErr,
			)
		}
	}
	if !started.transferred {
		return assembledSession{}, fault.New(fault.CodeSessionWrite, "session journal ownership was not transferred")
	}
	if err := ctx.Err(); err != nil {
		return assembledSession{}, err
	}
	validated.writer = writer
	validated.repair = loaded.Repair
	return validated, nil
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
	if metadata.Provider != binding.factory.Family() || metadata.ProviderWire != binding.wire || metadata.Model != model {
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
		creationCWD: metadata.CreationCWD, compactions: compactions, identity: plan.Identity, conversation: conversation,
		parentThreadID: plan.ThreadMetadata.ParentThreadID, threadUsage: usage,
		title:         plan.Title,
		tools:         plan.Tools,
		stops:         plan.Stops,
		nativeCommits: plan.NativeCommits,
		history:       conversation.ProjectHistory(),
		tasks:         tasks,
	}, plan, nil
}

func (service *sessionService) close() error {
	if service == nil || service.repository == nil {
		return nil
	}
	return service.repository.Close()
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
			restored, buildErr = provider.NewSampleRestoreRecord(record.TurnID, commit)
		case domain.NativeCommitHookFeedback:
			if record.Feedback == nil {
				return nil, fault.New(fault.CodeSessionCorruption, "missing stop feedback evidence")
			}
			restored, buildErr = provider.NewStopFeedbackRestoreRecord(*record.Feedback, commit)
		case domain.NativeCommitToolOutputs:
			restored, buildErr = provider.NewToolOutputRestoreRecord(record.TurnID, commit, record.ToolOutputs)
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
