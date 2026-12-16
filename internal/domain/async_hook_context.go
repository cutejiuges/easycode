package domain

import (
	"slices"
	"strings"

	"easycode/internal/codec"
)

// AsyncHookItem 保留已就绪的正文与准入身份，正文仅在确认交付时进入原生历史。
type AsyncHookItem struct {
	RunID        string
	ActivationID string
	Sequence     uint64
	Reference    HookReference
	Text         string
}

// AsyncHookReceipt 是可跨原生和会话边界验证的单次运行凭据。
type AsyncHookReceipt struct {
	RunID        string        `json:"run_id"`
	ActivationID string        `json:"activation_id"`
	Sequence     uint64        `json:"sequence"`
	Reference    HookReference `json:"reference"`
	Bytes        int           `json:"bytes"`
	Digest       string        `json:"digest"`
}

func (a AsyncHookItem) Receipt() AsyncHookReceipt {
	return AsyncHookReceipt{a.RunID, a.ActivationID, a.Sequence, a.Reference, len(a.Text), HookDigest([]byte(a.Text))}
}

func (a AsyncHookItem) ModelText() string { return renderHookData(a.Reference, a.Text) }

// AsyncPlacement 将用户层增量限制到三个实际的原生位置。
type AsyncPlacement string

const (
	AsyncInitial      AsyncPlacement = "initial"
	AsyncAfterTools   AsyncPlacement = "after_tools"
	AsyncContinuation AsyncPlacement = "continuation"
)

// AsyncHookDelivery 不含正文。真实目标及所有凭据须和同批原生内容一起核实。
type AsyncHookDelivery struct {
	TurnID      TurnID             `json:"turn_id"`
	SampleIndex uint32             `json:"sample_index"`
	Placement   AsyncPlacement     `json:"placement"`
	Receipts    []AsyncHookReceipt `json:"receipts"`
}

func (d AsyncHookDelivery) Clone() AsyncHookDelivery {
	d.Receipts = slices.Clone(d.Receipts)
	return d
}

func (d AsyncHookDelivery) Equal(other AsyncHookDelivery) bool {
	return d.TurnID == other.TurnID && d.SampleIndex == other.SampleIndex && d.Placement == other.Placement && slices.Equal(d.Receipts, other.Receipts)
}

func (d AsyncHookDelivery) Validate() error {
	if !d.TurnID.Valid() || d.SampleIndex >= 16 || len(d.Receipts) == 0 || len(d.Receipts) > 32 {
		return HookConfigInvalid
	}
	switch d.Placement {
	case AsyncInitial:
		if d.SampleIndex != 0 {
			return HookConfigInvalid
		}
	case AsyncAfterTools, AsyncContinuation:
		if d.SampleIndex == 0 {
			return HookConfigInvalid
		}
	default:
		return HookConfigInvalid
	}
	var previous uint64
	seen := make(map[string]bool, len(d.Receipts))
	for _, proof := range d.Receipts {
		if proof.Sequence <= previous || ValidateUUIDv7(proof.ActivationID) != nil || proof.ActivationID != d.Receipts[0].ActivationID || proof.RunID == "" || seen[proof.RunID] ||
			proof.Reference.Validate() != nil || !proof.Reference.Async || proof.Reference.Feedback != HookFeedbackModel ||
			proof.Bytes <= 0 || proof.Bytes > MaxHookFeedbackBytes || !ValidHookDigest(proof.Digest) {
			return HookConfigInvalid
		}
		previous = proof.Sequence
		seen[proof.RunID] = true
	}
	return nil
}

// AsyncHookContext 只持有实际交付的有序模型包装。原文通过逐项解码再对账。
type AsyncHookContext struct {
	Delivery AsyncHookDelivery `json:"delivery"`
	Blocks   []string          `json:"blocks"`
}

func NewAsyncHookContext(turn TurnID, index uint32, placement AsyncPlacement, items []AsyncHookItem) (AsyncHookContext, error) {
	context := AsyncHookContext{Delivery: AsyncHookDelivery{TurnID: turn, SampleIndex: index, Placement: placement}}
	for _, item := range items {
		context.Delivery.Receipts = append(context.Delivery.Receipts, item.Receipt())
		context.Blocks = append(context.Blocks, item.ModelText())
	}
	return context, context.Validate()
}

func (v AsyncHookContext) Clone() AsyncHookContext {
	v.Delivery = v.Delivery.Clone()
	v.Blocks = slices.Clone(v.Blocks)
	return v
}

func (v AsyncHookContext) ModelText() string { return strings.Join(v.Blocks, "") }

func (v AsyncHookContext) Validate() error {
	if v.Delivery.Validate() != nil || len(v.Blocks) != len(v.Delivery.Receipts) {
		return HookConfigInvalid
	}
	total := 0
	for i, text := range v.Blocks {
		total += len(text)
		proof := v.Delivery.Receipts[i]
		body, ok := strings.CutPrefix(text, hookDataPrefix)
		var value hookData
		if total > 16<<10 || !ok || codec.UnmarshalRecord([]byte(body), &value) != nil || len(value.Context) != proof.Bytes ||
			HookDigest([]byte(value.Context)) != proof.Digest || renderHookData(proof.Reference, value.Context) != text {
			return HookConfigInvalid
		}
		if _, err := NewHookFeedbackCandidate(value.Context); err != nil {
			return err
		}
	}
	return nil
}
