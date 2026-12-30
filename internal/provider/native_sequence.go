package provider

import (
	"fmt"
	"maps"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

type nativeSequenceEntry interface {
	NativeRole() domain.NativeCommitRole
	NativeTurn() domain.TurnID
	NativeInputMetadata() *InputMetadata
	NativeSessionStartTarget() domain.SessionStartTarget
	NativeAsyncContext() domain.AsyncHookContext
	NativeAgentContext() domain.AgentContext
}

// NativeSequenceRules 提供时序检查所需的协议验证和原生配对。
type NativeSequenceRules[E nativeSequenceEntry, C any] struct {
	ValidateEntry func(E) error
	Calls         func(E) []C
	MatchOutputs  func([]C, E) error
	Feedback      func(E) (domain.StopFeedback, error)
}

// nativePosition 只保留跨摘要仍决定下一条是否合法的事实。
type nativePosition struct {
	index           int
	turn            domain.TurnID
	lastRole        domain.NativeCommitRole
	nextSample      uint32
	stopCount       int
	sampleAllowed   bool
	steeringAllowed bool
	asyncContinued  bool
	reportAllowed   bool
	lastReport      uint64
}

type nativeIdentities struct {
	inputs map[domain.InputID]bool
	turns  map[domain.TurnID]bool
	runs   map[string]bool
}

type nativePrefix struct {
	position nativePosition
	ids      nativeIdentities
}

type nativeSequence[E nativeSequenceEntry, C any] struct {
	nativePosition
	rules                NativeSequenceRules[E, C]
	err                  error
	pending              []C
	awaitingInitial      domain.TurnID
	awaitingAsyncInitial bool
	prior                nativeIdentities
	local                nativeIdentities
}

func newNativeSequence[E nativeSequenceEntry, C any](rules NativeSequenceRules[E, C]) *nativeSequence[E, C] {
	return &nativeSequence[E, C]{rules: rules}
}

func (s *nativeSequence[E, C]) hasTurn(turn domain.TurnID) bool {
	return s.prior.turns[turn] || s.local.turns[turn]
}

// replayPrefix 仅在尚未发布的顺序回放中合入新增身份。在线读者始终只读旧表。
func (s *nativeSequence[E, C]) replayPrefix() nativePrefix {
	s.prior.inputs = mergeIdentities(s.prior.inputs, s.local.inputs)
	s.prior.turns = mergeIdentities(s.prior.turns, s.local.turns)
	s.prior.runs = mergeIdentities(s.prior.runs, s.local.runs)
	s.local = nativeIdentities{}
	return nativePrefix{position: s.nativePosition, ids: s.prior}
}

func mergeIdentities[K comparable](prior, local map[K]bool) map[K]bool {
	if prior == nil {
		return local
	}
	maps.Copy(prior, local)
	return prior
}

func (s *nativeSequence[E, C]) observe(entry E) {
	if s.err != nil {
		return
	}
	s.index++
	s.err = s.advance(entry)
	if entry.NativeRole() != domain.NativeCommitSessionStartContext {
		s.lastRole = entry.NativeRole()
	}
}

func (s *nativeSequence[E, C]) advance(entry E) error {
	if err := s.rules.ValidateEntry(entry); err != nil {
		return fmt.Errorf("entry %d is invalid: %w", s.index, err)
	}
	if s.awaitingInitial != "" && entry.NativeRole() != domain.NativeCommitUserInputs && !(s.awaitingAsyncInitial && entry.NativeRole() == domain.NativeCommitSessionStartContext) {
		return fmt.Errorf("session start context requires adjacent initial user inputs")
	}
	switch entry.NativeRole() {
	case domain.NativeCommitAgentReport:
		d := entry.NativeAgentContext().Delivery
		if !s.reportAllowed || !s.sampleAllowed || d.TurnID != s.turn || entry.NativeTurn() != s.turn || d.SampleIndex != s.nextSample || d.Receipt <= s.lastReport {
			return fmt.Errorf("invalid subagent report position")
		}
		s.lastReport = d.Receipt
		s.reportAllowed, s.steeringAllowed = false, false
	case domain.NativeCommitAsyncHookContext:
		return s.acceptAsyncContext(entry)
	case domain.NativeCommitSessionStartContext:
		if s.awaitingAsyncInitial {
			target := entry.NativeSessionStartTarget()
			if target.TurnID != s.awaitingInitial || target.Source == domain.SessionStartCompact {
				return fmt.Errorf("async context has unrelated session start")
			}
			s.awaitingAsyncInitial = false
		}
		return s.acceptSessionStart(entry.NativeSessionStartTarget())
	case domain.NativeCommitUserInputs:
		return s.acceptInputs(entry)
	case domain.NativeCommitSample:
		if len(s.pending) != 0 || !s.sampleAllowed || entry.NativeTurn() != s.turn {
			return fmt.Errorf("sample history position is invalid")
		}
		s.sampleAllowed, s.steeringAllowed = false, false
		s.reportAllowed = false
		s.nextSample++
		s.pending = s.rules.Calls(entry)
	case domain.NativeCommitHookFeedback:
		feedback, err := s.rules.Feedback(entry)
		if err != nil {
			return err
		}
		sample, _ := feedback.Identity.Target.AssistantSample()
		if len(s.pending) != 0 || s.sampleAllowed || s.turn != entry.NativeTurn() ||
			s.nextSample == 0 || sample.TurnID != s.turn || sample.SampleIndex+1 != s.nextSample ||
			s.nextSample >= 16 || s.lastRole != domain.NativeCommitSample || s.stopCount >= domain.MaxStopContinuations {
			return fmt.Errorf("invalid hook feedback history position")
		}
		s.stopCount++
		s.sampleAllowed, s.steeringAllowed = true, true
	case domain.NativeCommitToolOutputs:
		if len(s.pending) == 0 || entry.NativeTurn() != s.turn {
			return fmt.Errorf("tool outputs have no matching pending calls")
		}
		if err := s.rules.MatchOutputs(s.pending, entry); err != nil {
			return err
		}
		s.pending = nil
		s.reportAllowed = true
		s.sampleAllowed, s.steeringAllowed = true, true
	}
	return nil
}

func (s *nativeSequence[E, C]) acceptAsyncContext(entry E) error {
	delivery := entry.NativeAsyncContext().Delivery
	if len(s.pending) != 0 || entry.NativeTurn() != delivery.TurnID {
		return fmt.Errorf("async context has invalid turn or pending calls")
	}
	if s.local.runs == nil {
		s.local.runs = make(map[string]bool)
	}
	for _, proof := range delivery.Receipts {
		if s.prior.runs[proof.RunID] || s.local.runs[proof.RunID] {
			return fmt.Errorf("async context has already been delivered")
		}
		s.local.runs[proof.RunID] = true
	}
	if delivery.Placement == domain.AsyncInitial {
		if s.hasTurn(delivery.TurnID) {
			return fmt.Errorf("async context has stale initial turn")
		}
		s.awaitingAsyncInitial = true
		s.awaitingInitial = delivery.TurnID
		return nil
	}
	if delivery.TurnID != s.turn || delivery.SampleIndex != s.nextSample {
		return fmt.Errorf("async context does not match the next sample")
	}
	switch delivery.Placement {
	case domain.AsyncAfterTools:
		if s.lastRole != domain.NativeCommitToolOutputs || !s.steeringAllowed {
			return fmt.Errorf("async context requires tool outputs")
		}
	case domain.AsyncContinuation:
		if s.lastRole != domain.NativeCommitSample || s.sampleAllowed || s.asyncContinued {
			return fmt.Errorf("invalid async continuation")
		}
		s.asyncContinued = true
		s.sampleAllowed = true
	}
	return nil
}

func (s *nativeSequence[E, C]) acceptInputs(entry E) error {
	if len(s.pending) != 0 {
		return fmt.Errorf("user inputs precede pending tool outputs")
	}
	association, err := entry.NativeInputMetadata().Association()
	if err != nil {
		return err
	}
	if entry.NativeTurn() != association.TurnID() {
		return fmt.Errorf("input turn association mismatch")
	}
	if s.awaitingInitial != "" {
		if association.TurnID() != s.awaitingInitial || association.Placement() != domain.InputInitial {
			return fmt.Errorf("session start context does not match initial user inputs")
		}
		s.awaitingInitial = ""
		s.awaitingAsyncInitial = false
	}
	if association.Placement() == domain.InputInitial {
		if s.hasTurn(association.TurnID()) {
			return fmt.Errorf("initial input is duplicated")
		}
		if s.local.turns == nil {
			s.local.turns = make(map[domain.TurnID]bool)
		}
		s.local.turns[association.TurnID()] = true
		s.asyncContinued = false
		s.reportAllowed = true
		s.turn, s.nextSample, s.stopCount = association.TurnID(), 0, 0
	} else if !s.steeringAllowed || s.turn != association.TurnID() || s.nextSample != association.SampleIndex() {
		return fmt.Errorf("steering input position is invalid")
	}
	if s.local.inputs == nil {
		s.local.inputs = make(map[domain.InputID]bool)
	}
	for _, id := range association.IDs() {
		if s.prior.inputs[id] || s.local.inputs[id] {
			return fmt.Errorf("input ID is duplicated")
		}
		s.local.inputs[id] = true
	}
	s.sampleAllowed, s.steeringAllowed = true, false
	return nil
}

func (s *nativeSequence[E, C]) acceptSessionStart(target domain.SessionStartTarget) error {
	if len(s.pending) != 0 {
		return fmt.Errorf("session start context precedes pending tool outputs")
	}
	if target.Source == domain.SessionStartCompact {
		scope := target.Scope
		if scope.Trigger == domain.CompactionAuto {
			if scope.SampleIndex == 0 {
				if s.hasTurn(scope.TurnID) {
					return fmt.Errorf("compact context has a stale initial sample")
				}
			} else if scope.TurnID != s.turn || scope.SampleIndex != s.nextSample {
				return fmt.Errorf("compact context does not match continuation")
			}
		}
		return nil
	}
	if s.hasTurn(target.TurnID) {
		return fmt.Errorf("session start context applies to an existing turn")
	}
	s.awaitingInitial = target.TurnID
	return nil
}

func (s *nativeSequence[E, C]) complete() error {
	if s.err != nil {
		return s.err
	}
	if s.awaitingInitial != "" {
		return fmt.Errorf("session start context has no initial user inputs")
	}
	return nil
}

func (sequence *nativeSequence[E, C]) observeAll(entries []E) {
	for _, entry := range entries {
		sequence.observe(entry)
		if sequence.err != nil {
			break
		}
	}
}

// ValidateNativeSequence 按当前顺序验证条目和工具闭合关系。
func ValidateNativeSequence[E nativeSequenceEntry, C any](entries []E, rules NativeSequenceRules[E, C]) error {
	sequence := newNativeSequence(rules)
	sequence.observeAll(entries)
	return sequence.complete()
}

// LastNativeConversationEntry 找到决定实际回合与采样资格的原生前驱。
func LastNativeConversationEntry[E nativeSequenceEntry](entries []E) (E, bool) {
	if index := lastNativeConversationIndex(entries); index >= 0 {
		return entries[index], true
	}
	var zero E
	return zero, false
}

func lastNativeConversationIndex[E nativeSequenceEntry](entries []E) int {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].NativeRole() != domain.NativeCommitSessionStartContext {
			return i
		}
	}
	return -1
}

func (s *nativeSequence[E, C]) pendingCalls(unavailable string) ([]C, error) {
	if err := s.complete(); err != nil {
		return nil, err
	}
	if s.lastRole != domain.NativeCommitSample || len(s.pending) == 0 {
		return nil, fmt.Errorf("%s", unavailable)
	}
	return s.pending, nil
}

// EncodeNativeToolOutputs 按模型发出的调用顺序编码冻结结果。
func EncodeNativeToolOutputs[C any](calls []C, results []tool.ModelOutput, mismatch string, encode func(C, tool.ModelOutput) (C, error)) ([]C, error) {
	if len(results) != len(calls) {
		return nil, fmt.Errorf("%s", mismatch)
	}
	outputs := make([]C, len(results))
	for i, result := range results {
		item, err := encode(calls[i], result)
		if err != nil {
			return nil, err
		}
		outputs[i] = item
	}
	return outputs, nil
}
