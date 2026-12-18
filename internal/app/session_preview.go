package app

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tui"
)

// previewDependencies 让句柄关闭、加载和取消失败可以确定性注入。
type previewDependencies struct {
	open            func(string) (*session.Repository, error)
	load            func(context.Context, *session.JournalLease) (session.LoadResult, error)
	history         func(domain.ProviderFamily, string) (provider.StoredHistoryReader, error)
	closeLease      func(*session.JournalLease) error
	closeRepository func(*session.Repository) error
}

func defaultPreviewDependencies() previewDependencies {
	return previewDependencies{
		open: session.OpenOrCreateRepository, load: session.NewLoader().Load,
		history: func(family domain.ProviderFamily, wire string) (provider.StoredHistoryReader, error) {
			binding, err := bindProvider(family)
			if err != nil || binding.wire != wire {
				return nil, fmt.Errorf("stored history source is unsupported")
			}
			return binding.history, nil
		},
		closeLease:      func(lease *session.JournalLease) error { return lease.Close() },
		closeRepository: func(repo *session.Repository) error { return repo.Close() },
	}
}

func previewSession(ctx context.Context, root string, thread domain.ThreadID, deps previewDependencies) (result tui.SessionPreview, cleanupFailed bool, resultErr error) {
	if err := ctx.Err(); err != nil {
		return result, false, err
	}
	if !thread.Valid() {
		return result, false, fmt.Errorf("preview thread identity is invalid")
	}
	repo, err := deps.open(root)
	if err != nil {
		return result, false, err
	}
	var leaseCloseErr error
	defer func() {
		cleanupFailed, resultErr = finishSessionRead(ctx, resultErr, leaseCloseErr, deps.closeRepository(repo))
		if resultErr != nil {
			result = tui.SessionPreview{}
		}
	}()
	lease, err := repo.Open(ctx, thread)
	if err != nil {
		return result, false, err
	}
	defer func() { leaseCloseErr = deps.closeLease(lease) }()
	loaded, err := deps.load(ctx, lease)
	if err != nil {
		return result, false, err
	}
	plan, err := session.NewReplayPlanner().Plan(ctx, loaded)
	if err != nil {
		return result, false, err
	}
	if err := ctx.Err(); err != nil {
		return result, false, err
	}
	meta := plan.SessionMetadata
	if plan.Identity.ThreadID != thread {
		return result, false, fmt.Errorf("preview thread identity is inconsistent")
	}
	history, err := deps.history(meta.Provider, meta.ProviderWire)
	if err != nil {
		return result, false, err
	}
	if err := validateSampleUsageEvidence(ctx, history, plan, nil); err != nil {
		return result, false, err
	}
	records, err := orderedRestoreRecords(ctx, plan)
	if err != nil {
		return result, false, err
	}
	view, err := history.ProjectStoredHistory(ctx, provider.HistorySource{ThreadID: thread, Family: meta.Provider, Wire: meta.ProviderWire, Model: meta.Model}, records, func(checkpoints provider.CheckpointReader) error {
		return validateCompactionUsageEvidence(ctx, history, checkpoints, plan, nil)
	})
	if err != nil {
		return result, false, err
	}
	result = boundSessionPreview(view)
	result.Title = plan.Title
	result.ParentThreadID = plan.ThreadMetadata.ParentThreadID
	result.Incomplete = loaded.NeedsRepair() || plan.HasOpenHookRuns() || plan.TurnRecovery() != nil ||
		plan.InterruptedCompaction != nil || plan.InterruptedPostCompact != nil
	return result, false, nil
}

func boundSessionPreview(view domain.SemanticHistoryView) tui.SessionPreview {
	result := tui.SessionPreview{}
	remaining := 32768
	for _, turn := range view.Turns {
		for _, message := range turn.Messages {
			if message.Text == "" || message.Role != domain.SemanticUser && message.Role != domain.SemanticAssistant {
				continue
			}
			if len(result.Messages) == 128 || remaining == 0 {
				result.Truncated = true
				return result
			}
			entry := tui.PreviewMessage{TurnID: turn.TurnID, Message: message}
			entry.Files, _ = domain.NewFileSummary(message.Files)
			entry.Message.Files = domain.FileAttachments{}
			entry.Message.Prompt = nil
			if len(message.Text) > remaining {
				end := remaining
				for end > 0 && !utf8.RuneStart(message.Text[end]) {
					end--
				}
				if end == 0 {
					result.Truncated = true
					return result
				}
				entry.Message.Text = strings.Clone(message.Text[:end])
				entry.Truncated, result.Truncated = true, true
			}
			result.Messages = append(result.Messages, entry)
			remaining -= len(entry.Message.Text)
			if result.Truncated {
				return result
			}
		}
	}
	return result
}
