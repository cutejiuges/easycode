package provider

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

type nativeReplayEntry[E any] interface {
	nativeWindowEntry[E]
	WithNativeTurn(domain.TurnID) E
}

// NativeReplayCodec 提供回放所需的原生编解码及独立证据验证。
type NativeReplayCodec[E nativeReplayEntry[E], C any] struct {
	Name               string
	PendingUnavailable string
	Decode             func(NativeCommitEnvelope) (E, error)
	Encode             func(E) (NativeCommitEnvelope, error)
	SessionStart       func(E) (domain.SessionStartContext, error)
	ReadyFacts         func(E, []tool.Invocation) error
	Rejection          func(E, tool.RejectionScope) (*NativeRejection[E], error)
	ToolOutputs        func(domain.TurnID, []C, []tool.ModelOutput) (E, error)
	ResultFacts        func([]C, E, []tool.InvocationResult) error
	CompactionSource   func(NativeWindow[E], string, func() error) (CompactionSource, error)
	DecodeCheckpoint   func(CheckpointEnvelope) (DecodedCheckpoint[E], error)
	DecodeImported     func(NativeCommitEnvelope, string) (E, domain.ContextSummary, error)
}

type nativeReplay[E nativeReplayEntry[E], C any] struct {
	history        *nativeHistoryState[E]
	sequence       *nativeSequence[E, C]
	codec          NativeReplayCodec[E, C]
	checkpoints    *checkpointReplay[E]
	verifiedSource CompactionSource
	readyResults   []tool.InvocationResult
	rejection      *NativeRejection[E]
}

// RestoreNativeHistory 回放尚未发布的新历史。各检查点保留既有的错误优先顺序。
func RestoreNativeHistory[E nativeReplayEntry[E], C any](ctx context.Context, model string, records []RestoreRecord, history *NativeHistory[E], rules NativeSequenceRules[E, C], codec NativeReplayCodec[E, C]) (CheckpointReader, error) {
	checkpoints := &checkpointReplay[E]{model: model, decode: codec.DecodeCheckpoint}
	var staged nativeHistoryState[E]
	if err := restoreNativeHistory(ctx, model, records, &staged, rules, codec, checkpoints); err != nil {
		return nil, err
	}
	history.mu.Lock()
	history.nativeHistoryState = staged
	history.mu.Unlock()
	return checkpoints, nil
}

func restoreNativeHistory[E nativeReplayEntry[E], C any](ctx context.Context, model string, records []RestoreRecord, history *nativeHistoryState[E], rules NativeSequenceRules[E, C], codec NativeReplayCodec[E, C], checkpoints *checkpointReplay[E]) error {
	history.entries = make([]E, 0, len(records))
	replay := nativeReplay[E, C]{history: history, sequence: newNativeSequence(rules), codec: codec, checkpoints: checkpoints}
	seenCheckpoints := make(map[domain.CompactionID]struct{})
	for index, record := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := record.Validate(); err != nil {
			return err
		}
		if record.importedSHA256 != "" {
			if index != 0 || codec.DecodeImported == nil {
				return fmt.Errorf("imported summary must start a supported native history")
			}
			entry, summary, err := codec.DecodeImported(record.envelope, record.importedSHA256)
			if err != nil {
				return err
			}
			history.native, history.summary, history.importedSHA256 = entry, summary, record.importedSHA256
			continue
		}
		if expected, ok := record.CompactionSource(); ok {
			if source, err := replay.compactionSource(model); err != nil || source != expected {
				return fmt.Errorf("compaction source does not match native history")
			}
			continue
		}
		if record.IsCheckpoint() {
			checkpoint, err := record.Checkpoint()
			if err != nil {
				return err
			}
			if _, exists := seenCheckpoints[checkpoint.ID()]; exists {
				return fmt.Errorf("checkpoint identity is duplicated")
			}
			seenCheckpoints[checkpoint.ID()] = struct{}{}
			if err := replay.checkpoint(model, record, checkpoint); err != nil {
				return err
			}
			continue
		}
		if err := replay.commit(index, record); err != nil {
			return err
		}
	}
	if replay.rejection != nil {
		return fmt.Errorf("unpaired rejected tool batch")
	}
	if err := replay.sequence.complete(); err != nil {
		return fmt.Errorf("restore %s native history: %w", codec.Name, err)
	}
	history.revision = uint64(len(history.entries))
	return ctx.Err()
}

func (r *nativeReplay[E, C]) compactionSource(model string) (CompactionSource, error) {
	// 一次回放内只有提交和安装会改变窗口。相邻的独立操作必须逐次核对来源，但不重复编码同一段历史。
	if r.verifiedSource.CommittedRevision() != 0 {
		return r.verifiedSource, nil
	}
	window := r.history.window()
	window.Revision = uint64(len(window.Entries))
	source, err := r.codec.CompactionSource(window, model, r.sequence.complete)
	if err == nil {
		r.verifiedSource = source
	}
	return source, err
}

func (r *nativeReplay[E, C]) checkpoint(model string, record RestoreRecord, checkpoint CheckpointEnvelope) error {
	source, err := r.compactionSource(model)
	if err != nil || source != checkpoint.Source() {
		return fmt.Errorf("checkpoint source does not match native history")
	}
	expectedTasks, hasTasks := record.ExpectedTaskProgress()
	decoded, err := r.checkpoints.read(checkpoint)
	if !hasTasks || decoded.Tasks.Validate() != nil || !decoded.Tasks.Equal(expectedTasks) {
		return fmt.Errorf("checkpoint task progress source does not match committed evidence")
	}
	if err != nil {
		return err
	}
	installed := NativeCheckpoint{envelope: checkpoint, prefix: r.sequence.replayPrefix()}
	r.history.setCheckpoint(installed, decoded.Replacement.CloneNativeEntry(), decoded.Summary)
	r.verifiedSource = CompactionSource{}
	return nil
}

func (r *nativeReplay[E, C]) commit(index int, record RestoreRecord) error {
	envelope, err := record.Envelope()
	if err != nil {
		return err
	}
	entry, err := r.codec.Decode(envelope)
	if err != nil {
		return fmt.Errorf("restore %s native commit %d: %w", r.codec.Name, index+1, err)
	}
	if entry.NativeRole() != record.Role() {
		return fmt.Errorf("native commit role mismatch")
	}
	if r.rejection != nil {
		if record.role != domain.NativeCommitToolOutputs || !slices.EqualFunc(r.rejection.calls, record.rejected, tool.RejectedCall.Equal) || record.turnID != r.rejection.output.NativeTurn() {
			return fmt.Errorf("missing paired rejection evidence")
		}
		expected, err := r.codec.Encode(r.rejection.output)
		if err != nil || !bytes.Equal(expected.payload, envelope.payload) {
			return fmt.Errorf("rejection output differs from frozen feedback")
		}
		r.rejection = nil
	} else if len(record.rejected) > 0 {
		if record.role != domain.NativeCommitSample || r.codec.Rejection == nil {
			return fmt.Errorf("unexpected rejection evidence")
		}
		group, err := r.codec.Rejection(entry.WithNativeTurn(record.turnID), tool.RejectionScope{Facts: record.rejected})
		if err != nil || !slices.EqualFunc(group.calls, record.rejected, tool.RejectedCall.Equal) {
			return fmt.Errorf("rejection differs from native calls")
		}
		r.rejection = group
	} else if err := r.codec.ReadyFacts(entry, record.ReadyInvocations()); err != nil {
		return err
	}
	switch entry.NativeRole() {
	case domain.NativeCommitAgentReport:
		if record.agent == nil || entry.NativeAgentContext() != *record.agent {
			return fmt.Errorf("subagent report differs from committed evidence")
		}
	case domain.NativeCommitAsyncHookContext:
		if record.async == nil || !entry.NativeAsyncContext().Delivery.Equal(*record.async) {
			return fmt.Errorf("native async context differs from committed evidence")
		}
	case domain.NativeCommitSessionStartContext:
		actual, err := r.codec.SessionStart(entry)
		if err != nil {
			return err
		}
		metadata, err := NewSessionStartMetadata(actual)
		expected := record.sessionStart
		if err != nil || expected == nil || metadata.Target != expected.Target || !slices.Equal(metadata.Proofs, expected.Proofs) {
			return fmt.Errorf("native session start context differs from committed evidence")
		}
		if metadata.Target.Source == domain.SessionStartCompact {
			window := r.history.window()
			window.Revision = uint64(len(window.Entries))
			if !matchesSessionStartCheckpoint(window, metadata.Target) {
				return fmt.Errorf("native session start context differs from installed checkpoint")
			}
		}
	case domain.NativeCommitSample:
		r.readyResults = record.readyResults
	case domain.NativeCommitToolOutputs:
		if len(record.rejected) > 0 {
			break
		}
		if err := r.outputs(entry, record.ToolOutputs()); err != nil {
			return err
		}
		r.readyResults = nil
	case domain.NativeCommitHookFeedback:
		expected, ok := record.StopFeedback()
		actual, err := r.sequence.rules.Feedback(entry)
		if !ok || err != nil || actual != expected {
			return fmt.Errorf("native hook feedback differs from committed evidence")
		}
	}
	entry = entry.WithNativeTurn(record.TurnID())
	if entry.NativeRole() == domain.NativeCommitUserInputs {
		a, ok := record.Association()
		metadata := entry.NativeInputMetadata()
		if !ok || metadata == nil || !metadata.Matches(a) {
			return fmt.Errorf("native input association mismatch")
		}
	}
	frozen := entry.CloneNativeEntry()
	r.history.entries = append(r.history.entries, frozen)
	r.verifiedSource = CompactionSource{}
	// 提前计算时序，保留首错到原先读取历史前缀的时刻再报告。
	r.sequence.observe(frozen)
	if record.role == domain.NativeCommitToolOutputs && len(record.rejected) != 0 {
		r.sequence.reportAllowed = false
	}
	return nil
}

func (r *nativeReplay[E, C]) outputs(entry E, results []tool.ModelOutput) error {
	calls, err := r.sequence.pendingCalls(r.codec.PendingUnavailable)
	if err != nil {
		return err
	}
	expected, err := r.codec.ToolOutputs(r.sequence.turn, calls, results)
	if err != nil {
		return err
	}
	expectedEnvelope, err := r.codec.Encode(expected)
	if err != nil {
		return err
	}
	actualEnvelope, err := r.codec.Encode(entry)
	if err != nil {
		return err
	}
	if !bytes.Equal(expectedEnvelope.payload, actualEnvelope.payload) {
		return fmt.Errorf("native tool output differs from committed evidence")
	}
	return r.codec.ResultFacts(calls, entry, r.readyResults)
}

// ProjectStoredNativeHistory 使用离线身份校验、回放与只读投影，保持各阶段的取消边界。
func ProjectStoredNativeHistory[E nativeReplayEntry[E], C any](ctx context.Context, source HistorySource, family domain.ProviderFamily, wire string, records []RestoreRecord, checkUsage StoredUsageCheck, rules NativeSequenceRules[E, C], codec NativeReplayCodec[E, C], project func([]E) domain.SemanticHistoryView) (domain.SemanticHistoryView, error) {
	checkpoints := &checkpointReplay[E]{model: source.Model, decode: codec.DecodeCheckpoint}
	if checkUsage != nil {
		if err := checkUsage(checkpoints); err != nil {
			return domain.SemanticHistoryView{}, err
		}
	}
	if err := source.Validate(); err != nil {
		return domain.SemanticHistoryView{}, err
	}
	if source.Family != family || source.Wire != wire {
		return domain.SemanticHistoryView{}, fmt.Errorf("history source is incompatible")
	}
	if err := ctx.Err(); err != nil {
		return domain.SemanticHistoryView{}, err
	}
	var history nativeHistoryState[E]
	if err := restoreNativeHistory(ctx, source.Model, records, &history, rules, codec, checkpoints); err != nil {
		return domain.SemanticHistoryView{}, err
	}
	view := project(history.entries)
	if err := ctx.Err(); err != nil {
		return domain.SemanticHistoryView{}, err
	}
	return view, nil
}
