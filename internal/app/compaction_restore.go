package app

import (
	"context"
	"fmt"
	"sort"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// orderedRestoreRecords 保留原生 ordinal，并将来源校验与 checkpoint 按 journal seq 插入。
func orderedRestoreRecords(ctx context.Context, plan session.ReplayPlan) ([]provider.RestoreRecord, error) {
	ordinary, err := nativeRestoreRecords(ctx, plan.NativeCommits)
	if err != nil {
		return nil, err
	}
	type entry struct {
		sequence uint64
		record   provider.RestoreRecord
	}
	entries := make([]entry, 0, len(ordinary)+len(plan.Compactions)*2+len(plan.ForkSummaries)+1)
	if origin := plan.ImportedSummary; origin != nil {
		envelope, err := importedEnvelope(origin)
		if err != nil {
			return nil, err
		}
		record, err := provider.NewImportedSummaryRestoreRecord(envelope, origin.SummarySHA256)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry{1, record})
	}
	type readyFacts struct {
		calls   []tool.Invocation
		results []tool.InvocationResult
	}
	callsBySequence := make(map[uint64]readyFacts)
	for _, entry := range plan.Tools {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		_, isQuestion := entry.Invocation.Question()
		facts := callsBySequence[entry.NativeSequence]
		facts.calls = append(facts.calls, entry.Invocation.Clone())
		if (isQuestion || entry.Invocation.Capability() == tool.CapabilityAgent || entry.Invocation.Capability() == tool.CapabilityTaskProgress || entry.Invocation.Capability() == tool.CapabilityMCP) && entry.HasResult {
			facts.results = append(facts.results, entry.Result)
		}
		callsBySequence[entry.NativeSequence] = facts
	}
	for i, record := range ordinary {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if record.Role() == domain.NativeCommitSample {
			facts := callsBySequence[plan.NativeCommits[i].Sequence]
			record, err = record.WithReadyFacts(facts.calls, facts.results)
			if err != nil {
				return nil, err
			}
		}
		entries = append(entries, entry{plan.NativeCommits[i].Sequence, record})
	}
	appendSource := func(sequence uint64, source provider.CompactionSource) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		record, err := provider.NewCompactionSourceRestoreRecord(source)
		if err != nil {
			return err
		}
		entries = append(entries, entry{sequence, record})
		return nil
	}
	if pending, ok := plan.PendingForkSummary(); ok {
		if err := appendSource(pending.Sequence, pending.Source); err != nil {
			return nil, err
		}
	}
	for _, operation := range plan.ForkSummaries {
		if err := appendSource(operation.StartedSequence, operation.Started.Source); err != nil {
			return nil, err
		}
	}
	if pending, ok := plan.PendingCompaction(); ok {
		if err := appendSource(pending.Sequence, pending.Source); err != nil {
			return nil, err
		}
	}
	for _, operation := range plan.Compactions {
		if err := appendSource(operation.StartedSequence, operation.Started.Source); err != nil {
			return nil, err
		}
		if operation.Completed != nil {
			expected, err := operation.TaskProgressAtStart()
			if err != nil {
				return nil, err
			}
			checkpoint, err := provider.NewCheckpointRestoreRecord(operation.Completed.Checkpoint, expected)
			if err != nil {
				return nil, err
			}
			entries = append(entries, entry{operation.TerminalSequence, checkpoint})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].sequence < entries[j].sequence })
	result := make([]provider.RestoreRecord, len(entries))
	for i, entry := range entries {
		result[i] = entry.record
	}
	return result, ctx.Err()
}

func validateCompactionUsageEvidence(ctx context.Context, validator provider.CompactionUsageValidator, checkpoints provider.CheckpointReader, plan session.ReplayPlan, total *domain.ThreadUsage) error {
	for _, operation := range plan.Compactions {
		if err := ctx.Err(); err != nil {
			return err
		}
		include := includeThreadUsage(total, plan.Branch, operation.TerminalSequence)
		if operation.Completed != nil {
			if checkpoints == nil {
				return fmt.Errorf("provider cannot validate checkpoint usage")
			}
			usage, err := operation.Completed.Usage.Domain()
			if err != nil {
				return err
			}
			if err := checkpoints.ValidateCheckpointUsage(operation.Completed.Checkpoint, usage); err != nil {
				return err
			}
			if include {
				total.Compactions.Add(usage)
			}
			continue
		}
		if operation.Failed.Usage == nil {
			if include {
				total.UnavailableCompactions++
			}
			continue
		}
		usage, err := verifiedSummaryUsage(validator, operation.Failed.Provenance, operation.Failed.Usage)
		if err != nil {
			return err
		}
		if include {
			total.FailedCompactions.Add(usage)
		}
	}
	for _, operation := range plan.ForkSummaries {
		if err := ctx.Err(); err != nil {
			return err
		}
		include := includeThreadUsage(total, plan.Branch, operation.TerminalSequence)
		finished := operation.Finished
		if finished.Usage == nil {
			if include {
				total.UnavailableForkSummaries++
			}
			continue
		}
		usage, err := verifiedSummaryUsage(validator, finished.Provenance, finished.Usage)
		if err != nil {
			return err
		}
		if include {
			total.ForkSummaries.Add(usage)
		}
	}
	return ctx.Err()
}

func importedEnvelope(origin *session.ThreadSummaryForkedPayload) (provider.NativeCommitEnvelope, error) {
	return provider.NewNativeCommitEnvelope(origin.Provider, origin.ProviderWire, origin.NativeSummary)
}

// verifiedSummaryUsage 以协议原始计量为准复核普通压缩失败和独立生成的观测。
func verifiedSummaryUsage(validator provider.CompactionUsageValidator, raw *session.NativeCommitPayload, value *session.SampleUsagePayload) (domain.SampleUsage, error) {
	if validator == nil {
		return domain.SampleUsage{}, fmt.Errorf("provider cannot validate compaction usage")
	}
	envelope, err := provider.NewNativeCommitEnvelope(raw.Provider, raw.Wire, raw.Payload)
	if err != nil {
		return domain.SampleUsage{}, err
	}
	usage, err := value.Domain()
	if err != nil {
		return domain.SampleUsage{}, err
	}
	return usage, validator.ValidateCompactionUsage(envelope, usage)
}

func reconcileInterruptedCompaction(ctx context.Context, writer chatRuntimeJournal, operation session.CompactionRecovery) error {
	draft, err := session.NewCompactionFailedDraft(session.CompactionFailedPayload{Scope: operation.Scope, ID: operation.ID, Code: protocol.CompactionFailureInterrupted, UsageState: "unavailable"})
	if err != nil {
		return err
	}
	_, err = writer.AppendBatch(ctx, []session.RecordDraft{draft})
	return err
}

func reconcileInterruptedPostCompact(ctx context.Context, writer chatRuntimeJournal, plan session.PostCompactRecoveryPlan) error {
	draft, err := plan.CloseDraft()
	if err != nil {
		return err
	}
	_, err = writer.AppendBatch(ctx, []session.RecordDraft{draft})
	return err
}
