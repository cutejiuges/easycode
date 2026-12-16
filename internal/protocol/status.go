package protocol

import (
	"fmt"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// MaxStatusSnapshotBytes 同时限制快照载荷和包含线程身份的完整事件。
const MaxStatusSnapshotBytes = 32 << 10

// NewQueryStatusCommand 创建不携带正文、页签或操作目标的线程查询。
func NewQueryStatusCommand(requestID RequestID) (Command, error) {
	command := Command{kind: CommandQueryStatus, requestID: requestID}
	return command, command.Validate()
}

// statusModelIdentity 仅保留常见模型名、组织前缀及标签，其他配置值一律转成摘要。
func statusModelIdentity(model string) string {
	if len(model) <= maxModelIdentityBytes {
		name, tag, tagged := strings.Cut(model, ":")
		first, second, qualified := strings.Cut(name, "/")
		if validStatusIdentifier(first) && (!qualified || validStatusIdentifier(second)) && (!tagged || validStatusIdentifier(tag)) {
			return model
		}
	}
	return modelDigest(model)
}

// 模型名的单段与估算算法标识都不能包含路径分隔符或终端控制字符。
func validStatusIdentifier(segment string) bool {
	for i, c := range segment {
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' {
			continue
		}
		if i == 0 || c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return segment != ""
}

// StatusSnapshotPayload 只保留状态面板使用的进程设置、已提交窗口与线程统计。
type StatusSnapshotPayload struct {
	ParentThreadID domain.ThreadID
	Model          string
	WorkMode       domain.WorkMode
	Effort         EffortSnapshotPayload
	Window         *StatusWindowPayload
	Usage          ThreadUsagePayload
}

// statusSnapshotWire 明确区分根线程与无效父身份，窗口观测失败时仍要求可用性标记。
type statusSnapshotWire struct {
	ParentThreadID  *domain.ThreadID      `json:"parent_thread_id,omitempty"`
	Model           string                `json:"model"`
	WorkMode        domain.WorkMode       `json:"work_mode"`
	Effort          EffortSnapshotPayload `json:"effort"`
	WindowAvailable bool                  `json:"window_available"`
	Window          *StatusWindowPayload  `json:"window,omitempty"`
	Usage           ThreadUsagePayload    `json:"usage"`
}

func (wire statusSnapshotWire) validate(threadID domain.ThreadID) error {
	if wire.ParentThreadID != nil && (!wire.ParentThreadID.Valid() || *wire.ParentThreadID == threadID) {
		return fmt.Errorf("status snapshot parent is invalid")
	}
	if wire.Model != statusModelIdentity(wire.Model) || wire.WorkMode.Validate() != nil || wire.Effort.Validate() != nil {
		return fmt.Errorf("status snapshot settings are invalid")
	}
	if wire.WindowAvailable != (wire.Window != nil) || wire.Window != nil && wire.Window.validate() != nil {
		return fmt.Errorf("status snapshot window is invalid")
	}
	return wire.Usage.validate()
}

// NewStatusSnapshot 在编码前约束模型标识，不把原始上下文和配置带入事件。
func NewStatusSnapshot(sessionID domain.SessionID, threadID domain.ThreadID, payload StatusSnapshotPayload) (Event, error) {
	if payload.Model == "" {
		return Event{}, fmt.Errorf("status model is missing")
	}
	wire := statusSnapshotWire{
		Model: statusModelIdentity(payload.Model), WorkMode: payload.WorkMode, Effort: payload.Effort,
		WindowAvailable: payload.Window != nil, Window: payload.Window, Usage: payload.Usage,
	}
	if payload.ParentThreadID != "" {
		wire.ParentThreadID = &payload.ParentThreadID
	}
	raw, err := codec.MarshalStable(wire)
	if err != nil {
		return Event{}, fmt.Errorf("status snapshot encoding failed")
	}
	return newScopedPayloadEvent(EventStatusSnapshot, sessionID, threadID, "", "", raw)
}

// DecodeStatusSnapshot 拒绝缺失的必需零值、不相关的操作身份及越界原文。
func DecodeStatusSnapshot(event Event) (StatusSnapshotPayload, error) {
	if event.Kind != EventStatusSnapshot || !event.SessionID.Valid() || !event.ThreadID.Valid() || event.Timestamp.IsZero() ||
		event.TurnID != "" || event.CompactionID != "" || event.ItemID != "" || event.CallID != "" {
		return StatusSnapshotPayload{}, fmt.Errorf("status snapshot scope is invalid")
	}
	var wire statusSnapshotWire
	if codec.ValidateBoundedJSON(event.Payload, MaxStatusSnapshotBytes, 8, true) != nil || codec.UnmarshalRecord(event.Payload, &wire) != nil {
		return StatusSnapshotPayload{}, fmt.Errorf("status snapshot encoding is invalid")
	}
	if err := wire.validate(event.ThreadID); err != nil {
		return StatusSnapshotPayload{}, err
	}
	encoded, err := codec.MarshalStable(event)
	if err != nil || len(encoded) > MaxStatusSnapshotBytes {
		return StatusSnapshotPayload{}, fmt.Errorf("status snapshot event exceeds limit")
	}
	payload := StatusSnapshotPayload{
		Model: wire.Model, WorkMode: wire.WorkMode, Effort: wire.Effort, Window: wire.Window, Usage: wire.Usage,
	}
	if wire.ParentThreadID != nil {
		payload.ParentThreadID = *wire.ParentThreadID
	}
	return payload, nil
}

// NewCorrelatedStatusItem 只关联当前查询的线程状态快照。
func NewCorrelatedStatusItem(requestID RequestID, event Event) (ControlItem, error) {
	if event.Kind != EventStatusSnapshot {
		return ControlItem{}, fmt.Errorf("status snapshot event kind is invalid")
	}
	return NewCorrelatedContextItem(requestID, event)
}
