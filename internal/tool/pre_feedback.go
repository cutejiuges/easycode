package tool

import (
	"errors"
	"slices"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// PreFeedbackItem 记录反馈来源和看到的参数是否与实际提交一致，摘要不向模型披露。
type PreFeedbackItem struct {
	Source  string          `json:"source"`
	ID      string          `json:"id"`
	Ordinal int             `json:"ordinal"`
	Matches bool            `json:"input_matches_final"`
	Content string          `json:"content,omitempty"`
	Code    domain.HookCode `json:"code,omitempty"`
}

// PreFeedbackSection 属于原调用，只有实际准入且确定结果才可持久化。
type PreFeedbackSection struct {
	PlanDigest string                      `json:"plan_digest"`
	Delivery   domain.HookFeedbackDelivery `json:"delivery"`
	Items      []PreFeedbackItem           `json:"items"`
	Bytes      int                         `json:"bytes"`
}

func (s *PreFeedbackSection) clone() *PreFeedbackSection {
	if s == nil {
		return nil
	}
	copied := *s
	copied.Items = slices.Clone(s.Items)
	return &copied
}

func (s *PreFeedbackSection) render() (string, error) {
	if s == nil || len(s.Items) == 0 {
		return "", nil
	}
	data, err := codec.MarshalStable(s.Items)
	if err != nil {
		return "", err
	}
	return domain.PreFeedbackStart + string(data) + domain.PreFeedbackEnd, nil
}

func (s *PreFeedbackSection) Validate() error {
	if s == nil || !domain.ValidHookDigest(s.PlanDigest) || s.Items == nil || len(s.Items) > domain.MaxHookMatches || s.Delivery != domain.HookDeliveryAvailable && s.Delivery != domain.HookDeliveryUnavailable || s.Delivery == domain.HookDeliveryUnavailable && len(s.Items) > 0 {
		return errors.New("invalid pre feedback section")
	}
	previous := -1
	for _, item := range s.Items {
		if item.Ordinal <= previous || item.Ordinal >= domain.MaxHookMatches || item.Source == "" || domain.ValidateSkillName(item.ID) != nil {
			return errors.New("invalid pre feedback source")
		}
		previous = item.Ordinal
		if item.Content != "" {
			if _, err := domain.NewHookFeedbackCandidate(item.Content); err != nil || item.Code != "" {
				return errors.New("invalid pre feedback content")
			}
		} else if item.Code != domain.HookFeedbackBudgetExceeded {
			return errors.New("invalid pre feedback reason")
		}
	}
	text, err := s.render()
	if err != nil || len(text) != s.Bytes || s.Bytes > MaxPostFeedbackBytes {
		return errors.New("invalid pre feedback budget")
	}
	return nil
}

func (r InvocationResult) PreFeedback() *PreFeedbackSection { return r.preFeedback.clone() }
func (r InvocationResult) PreFeedbackBytes() int {
	if r.preFeedback == nil {
		return 0
	}
	return r.preFeedback.Bytes
}

func acceptsPreFeedback(c CapabilityID, status ResultStatus, budget ResultBudgetMetadata) bool {
	return c.SupportsToolHooks() && (status == ResultSuccess || status == ResultError || status == ResultConflict) && budget.Reason() != BudgetRecovery && budget.Reason() != BudgetRejected
}

// WithPreFeedback 绑定独立反馈段，原始 preview 和 artifact 保持不变。
func (r InvocationResult) WithPreFeedback(section *PreFeedbackSection) (InvocationResult, error) {
	if section == nil || r.preFeedback != nil || !acceptsPreFeedback(r.capability, r.status, r.budget) || section.Validate() != nil {
		return InvocationResult{}, errors.New("unexpected pre feedback section")
	}
	r.preFeedback = section.clone()
	return r, nil
}

func (ev InputResultEvidence) expectsPreFeedback(result InvocationResult) bool {
	return ev.selection.kind == InputGateSelected && ev.admission.Sequence() != 0 && ev.origin == InputResultExecution && acceptsPreFeedback(result.capability, result.status, result.budget) && domain.ModelFeedbackCount(ev.selection.plan.Hooks) > 0
}

// FreezePreFeedback 在确定原结果后才择取对应分支的最小槽位，不为另一互斥分支扣账。
func FreezePreFeedback(result InvocationResult, ev InputResultEvidence, candidates []domain.HookFeedbackCandidate, reservation int, post *domain.PostHookPlan) (InvocationResult, error) {
	if !ev.expectsPreFeedback(result) {
		return result, nil
	}
	if len(candidates) != len(ev.selection.finished) {
		return InvocationResult{}, errors.New("pre feedback candidate count mismatch")
	}
	available, err := ev.preAvailable(result, reservation, post)
	if err != nil {
		return InvocationResult{}, err
	}
	section := &PreFeedbackSection{PlanDigest: ev.selection.plan.Digest, Delivery: domain.HookDeliveryAvailable, Items: []PreFeedbackItem{}}
	models := domain.ModelFeedbackCount(ev.selection.plan.Hooks)
	if available < domain.PreFeedbackMinimum(models) {
		section.Delivery = domain.HookDeliveryUnavailable
		return result.WithPreFeedback(section)
	}
	final := ev.selection.finished[len(ev.selection.finished)-1].InputEffect.AfterDigest()
	for i, finished := range ev.selection.finished {
		ref := finished.Feedback.Reference
		if ref.Feedback != domain.HookFeedbackModel {
			continue
		}
		models--
		if finished.Disclosure == nil {
			continue
		}
		content := candidates[i].Content()
		if !finished.Disclosure.Matches(content) {
			return InvocationResult{}, errors.New("pre feedback disclosure mismatch")
		}
		item := PreFeedbackItem{Source: ref.SourceID(), ID: ref.ID, Ordinal: i, Matches: finished.InputEffect.BeforeDigest() == final, Content: content}
		section.Items = append(section.Items, item)
		text, err := section.render()
		if err != nil {
			return InvocationResult{}, err
		}
		if len(text)+models*domain.HookFeedbackNoticeBytes > available {
			item.Content = ""
			item.Code = domain.HookFeedbackBudgetExceeded
			section.Items[len(section.Items)-1] = item
			text, err = section.render()
			if err != nil || len(text)+models*domain.HookFeedbackNoticeBytes > available {
				return InvocationResult{}, errors.New("pre feedback notice reservation violated")
			}
		}
		section.Bytes = len(text)
	}
	return result.WithPreFeedback(section)
}

func (ev InputResultEvidence) preAvailable(result InvocationResult, reservation int, post *domain.PostHookPlan) (int, error) {
	if post == nil {
		return reservation, nil
	}
	route, err := SelectPostHookRoute(result, ev.admission)
	if err != nil {
		return 0, err
	}
	event, _ := route.Event()
	branch, _ := post.Branch(event)
	return max(0, reservation-branch.Minimum()), nil
}

// ValidatePreBudget 重放时按原配额核验完整交付与保留槽，不能从当前配置推算。
func (ev InputResultEvidence) ValidatePreBudget(result InvocationResult, reservation int, post *domain.PostHookPlan) error {
	if ev.expectsPreFeedback(result) != (result.preFeedback != nil) {
		return errors.New("pre feedback admission mismatch")
	}
	if result.preFeedback == nil {
		return nil
	}
	available, err := ev.preAvailable(result, reservation, post)
	s := result.preFeedback
	minimum := domain.PreFeedbackMinimum(domain.ModelFeedbackCount(ev.selection.plan.Hooks))
	if err != nil || s.Bytes > available || (s.Delivery == domain.HookDeliveryAvailable) != (available >= minimum) {
		return errors.New("pre feedback allocation mismatch")
	}
	return nil
}

func (ev InputResultEvidence) validatePreFeedback(result InvocationResult) error {
	s := result.preFeedback
	if ev.expectsPreFeedback(result) != (s != nil) {
		return errors.New("pre feedback admission mismatch")
	}
	if s == nil {
		return nil
	}
	if s.Validate() != nil || s.PlanDigest != ev.selection.plan.Digest {
		return errors.New("pre feedback plan mismatch")
	}
	if s.Delivery == domain.HookDeliveryUnavailable {
		return nil
	}
	final := ev.selection.finished[len(ev.selection.finished)-1].InputEffect.AfterDigest()
	index := 0
	for i, finished := range ev.selection.finished {
		if finished.Disclosure == nil {
			continue
		}
		if index >= len(s.Items) {
			return errors.New("missing pre feedback item")
		}
		item := s.Items[index]
		ref := finished.Feedback.Reference
		if item.Ordinal != i || item.ID != ref.ID || item.Source != ref.SourceID() || item.Matches != (finished.InputEffect.BeforeDigest() == final) || item.Content != "" && !finished.Disclosure.Matches(item.Content) {
			return errors.New("pre feedback item mismatch")
		}
		index++
	}
	if index != len(s.Items) {
		return errors.New("unexpected pre feedback item")
	}
	return nil
}
