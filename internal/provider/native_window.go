package provider

import (
	"encoding/hex"
	"fmt"
	"math"

	"easycode/internal/domain"
)

type nativeWindowEntry[E any] interface {
	nativeClone[E]
	nativeSequenceEntry
}

// NativeCheckpoint 把已验证的分界与对应的完成记录一起交给历史所有者。
type NativeCheckpoint struct {
	envelope CheckpointEnvelope
	prefix   nativePrefix
}

// VerifiedCompactionSource 仅在实际压缩时持有完整校验产生的前缀，不参与持久化。
type VerifiedCompactionSource struct {
	source CompactionSource
	prefix nativePrefix
}

// Source 返回本次完整校验对应的来源。
func (v VerifiedCompactionSource) Source() CompactionSource { return v.source }

// VerifyCompactionSource 在家族来源检查的原校验点接管本次验证产生的身份表。
func VerifyCompactionSource[E nativeWindowEntry[E], C any](window NativeWindow[E], model string, rules NativeSequenceRules[E, C], checked func(NativeWindow[E], string, func() error) (CompactionSource, error)) (VerifiedCompactionSource, error) {
	sequence := newNativeSequence(rules)
	source, err := checked(window, model, func() error {
		sequence.observeAll(window.Entries)
		return sequence.complete()
	})
	if err != nil {
		return VerifiedCompactionSource{}, err
	}
	if window.boundary != nil || uint64(sequence.index) != source.CommittedRevision() || len(sequence.pending) != 0 {
		return VerifiedCompactionSource{}, fmt.Errorf("compaction requires a complete native prefix")
	}
	return VerifiedCompactionSource{source: source, prefix: nativePrefix{position: sequence.nativePosition, ids: sequence.local}}, nil
}

// ContextRevision 同时计入普通提交、已安装的 checkpoint 和唯一一次导入。
func (w NativeWindow[E]) ContextRevision() (uint64, error) {
	if w.Revision > math.MaxUint64-w.Count {
		return 0, fmt.Errorf("context revision overflow")
	}
	revision := w.Revision + w.Count
	if w.importedSHA256 != "" {
		if revision == math.MaxUint64 {
			return 0, fmt.Errorf("context revision overflow")
		}
		revision++
	}
	return revision, nil
}

// CompactionSource 绑定有效原生序列的指纹、起点或本地最近一次安装的边界。
func (w NativeWindow[E]) CompactionSource(family domain.ProviderFamily, wire, model string, digest [32]byte) (CompactionSource, error) {
	revision, err := w.ContextRevision()
	if err != nil {
		return CompactionSource{}, err
	}
	previous := RootCompactionPredecessor()
	if w.Checkpoint != nil {
		previous, err = AfterCompactionCheckpoint(w.Checkpoint.ID())
	} else if w.importedSHA256 != "" {
		previous, err = AfterImportedSummary(w.importedSHA256)
	}
	if err != nil {
		return CompactionSource{}, err
	}
	return NewCompactionSource(family, wire, model, w.Revision, revision, previous, hex.EncodeToString(digest[:]))
}

// 完整窗口保留绝对偏移，活动窗口按已验证的前缀还原绝对位置。两者的修订号都包含前缀。
func (w NativeWindow[E]) validBoundary() bool {
	if w.Checkpoint == nil {
		return w.Offset == 0 && w.boundary == nil && w.Count == 0 && w.Revision == uint64(len(w.Entries))
	}
	source := w.Checkpoint.Source()
	covered := source.CommittedRevision()
	revision, err := w.ContextRevision()
	if err != nil || w.Count == 0 || source.ContextRevision()-covered != revision-w.Revision-1 {
		return false
	}
	if w.boundary == nil {
		return w.Offset > 0 && w.Offset <= len(w.Entries) && uint64(w.Offset) == covered && w.Revision == uint64(len(w.Entries))
	}
	installed := w.boundary.envelope
	return w.Offset == 0 && installed.ID() == w.Checkpoint.ID() && installed.Source() == source && installed.Scope() == w.Checkpoint.Scope() &&
		uint64(w.boundary.prefix.position.index) == covered && covered+uint64(len(w.Entries)) == w.Revision
}

func activeSequence[E nativeWindowEntry[E], C any](window NativeWindow[E], rules NativeSequenceRules[E, C]) *nativeSequence[E, C] {
	sequence := newNativeSequence(rules)
	if window.Offset != 0 || !window.validBoundary() {
		sequence.err = fmt.Errorf("native history boundary is invalid")
		return sequence
	}
	if window.boundary != nil {
		sequence.nativePosition = window.boundary.prefix.position
		sequence.prior = window.boundary.prefix.ids
	}
	sequence.observeAll(window.Entries)
	return sequence
}

// ValidateNativeWindow 验证活动后缀及本次候选，不向已发布的集合写入身份。
func ValidateNativeWindow[E nativeWindowEntry[E], C any](window NativeWindow[E], rules NativeSequenceRules[E, C]) error {
	return activeSequence(window, rules).complete()
}

// SamplingHistory 将同一次读取的活动窗口与真实会话前驱交给请求计划。
type SamplingHistory[E nativeClone[E]] struct {
	Window NativeWindow[E]
	TurnID domain.TurnID
}

// ReadSamplingHistory 从最近的真实角色判断采样资格，摘要和补充都不是新前驱。
func ReadSamplingHistory[E nativeWindowEntry[E], C any](window NativeWindow[E], rules NativeSequenceRules[E, C]) (SamplingHistory[E], bool) {
	sequence := activeSequence(window, rules)
	if sequence.complete() == nil && sequence.sampleAllowed {
		switch sequence.lastRole {
		case domain.NativeCommitUserInputs, domain.NativeCommitToolOutputs, domain.NativeCommitHookFeedback, domain.NativeCommitAsyncHookContext, domain.NativeCommitAgentReport:
			return SamplingHistory[E]{Window: window, TurnID: sequence.turn}, true
		}
	}
	return SamplingHistory[E]{}, false
}

// PendingNativeCalls 从同一次验证取得回合身份及待配对的有序调用。
func PendingNativeCalls[E nativeWindowEntry[E], C any](window NativeWindow[E], rules NativeSequenceRules[E, C], unavailable string) (domain.TurnID, []C, error) {
	sequence := activeSequence(window, rules)
	calls, err := sequence.pendingCalls(unavailable)
	return sequence.turn, calls, err
}
