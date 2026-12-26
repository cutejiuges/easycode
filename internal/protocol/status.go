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

// NewWatchStatusCommand 为当前交互宿主登记一次持续观察。
func NewWatchStatusCommand(requestID RequestID) (Command, error) {
	command := Command{kind: CommandWatchStatus, requestID: requestID}
	return command, command.Validate()
}

// statusModelIdentity 仅保留常见模型名、组织前缀及标签，其他配置值一律转成摘要。
func statusModelIdentity(model string) string {
	if model == "" {
		return ""
	}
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

// StatusUpdatePayload 是常驻行和单次查询共用的展示内容，不包含父线程和用量。
type StatusUpdatePayload struct {
	Model    string                `json:"model"`
	WorkMode domain.WorkMode       `json:"work_mode"`
	Effort   EffortSnapshotPayload `json:"effort"`
	Window   *StatusWindowPayload  `json:"window,omitempty"`
}

type statusUpdateWire struct {
	StatusUpdatePayload
	WindowAvailable bool `json:"window_available"`
}

type statusSnapshotWire struct {
	ParentThreadID *domain.ThreadID `json:"parent_thread_id,omitempty"`
	StatusUpdatePayload
	WindowAvailable bool               `json:"window_available"`
	Usage           ThreadUsagePayload `json:"usage"`
}

func (p StatusUpdatePayload) validate(available bool) error {
	if p.Model == "" || p.Model != statusModelIdentity(p.Model) || p.WorkMode.Validate() != nil || p.Effort.Validate() != nil {
		return fmt.Errorf("status snapshot settings are invalid")
	}
	if available != (p.Window != nil) || p.Window != nil && p.Window.validate() != nil {
		return fmt.Errorf("status snapshot window is invalid")
	}
	return nil
}

// statusWire 限定两种共享作用域和编码边界的内部状态事件。
type statusWire interface {
	statusSnapshotWire | statusUpdateWire
}

// NewStatusSnapshot 在编码前约束模型标识，不把原始上下文和配置带入事件。
func NewStatusSnapshot(sessionID domain.SessionID, threadID domain.ThreadID, payload StatusSnapshotPayload) (Event, error) {
	wire := statusSnapshotWire{
		StatusUpdatePayload: StatusUpdatePayload{
			Model: statusModelIdentity(payload.Model), WorkMode: payload.WorkMode, Effort: payload.Effort, Window: payload.Window,
		},
		WindowAvailable: payload.Window != nil, Usage: payload.Usage,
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

// NewStatusUpdateItem 一次构造观察事件与关联项。生产端校验类型化输入，不反复解码刚生成的字节。
func NewStatusUpdateItem(requestID RequestID, sessionID domain.SessionID, threadID domain.ThreadID, payload StatusUpdatePayload) (ControlItem, error) {
	if !requestID.Valid() || !sessionID.Valid() || !threadID.Valid() {
		return ControlItem{}, fmt.Errorf("status update scope is invalid")
	}
	payload.Model = statusModelIdentity(payload.Model)
	wire := statusUpdateWire{payload, payload.Window != nil}
	if err := wire.validate(wire.WindowAvailable); err != nil {
		return ControlItem{}, err
	}
	raw, err := codec.MarshalStable(wire)
	if err != nil {
		return ControlItem{}, fmt.Errorf("status update encoding failed")
	}
	event := newEvent(EventStatusUpdated)
	event.SessionID, event.ThreadID, event.Payload = sessionID, threadID, raw
	if err := checkStatusSize(event); err != nil {
		return ControlItem{}, err
	}
	return ControlItem{kind: ControlItemContextEvent, requestID: requestID, event: event}, nil
}

func checkStatusSize(event Event) error {
	if len(event.Payload) > MaxStatusSnapshotBytes {
		return fmt.Errorf("status payload exceeds limit")
	}
	encoded, err := codec.MarshalStable(event)
	if err != nil || len(encoded) > MaxStatusSnapshotBytes {
		return fmt.Errorf("status snapshot event exceeds limit")
	}
	return nil
}

func decodeStatusWire[T statusWire](event Event, kind EventKind, wire *T) error {
	if event.Kind != kind || !event.SessionID.Valid() || !event.ThreadID.Valid() || event.Timestamp.IsZero() ||
		event.TurnID != "" || event.CompactionID != "" || event.ItemID != "" || event.CallID != "" {
		return fmt.Errorf("status snapshot scope is invalid")
	}
	if codec.ValidateBoundedJSON(event.Payload, MaxStatusSnapshotBytes, 8, true) != nil || codec.UnmarshalRecord(event.Payload, wire) != nil {
		return fmt.Errorf("status snapshot encoding is invalid")
	}
	return checkStatusSize(event)
}

// DecodeStatusUpdated 严格校验观察事件，不接受单次查询额外携带的字段。
func DecodeStatusUpdated(event Event) (StatusUpdatePayload, error) {
	var wire statusUpdateWire
	if err := decodeStatusWire(event, EventStatusUpdated, &wire); err != nil {
		return StatusUpdatePayload{}, err
	}
	if err := wire.validate(wire.WindowAvailable); err != nil {
		return StatusUpdatePayload{}, err
	}
	return wire.StatusUpdatePayload, nil
}

// DecodeStatusSnapshot 拒绝缺失的必需零值、不相关的操作身份及越界原文。
func DecodeStatusSnapshot(event Event) (StatusSnapshotPayload, error) {
	var wire statusSnapshotWire
	if err := decodeStatusWire(event, EventStatusSnapshot, &wire); err != nil {
		return StatusSnapshotPayload{}, err
	}
	if wire.ParentThreadID != nil && (!wire.ParentThreadID.Valid() || *wire.ParentThreadID == event.ThreadID) {
		return StatusSnapshotPayload{}, fmt.Errorf("status snapshot parent is invalid")
	}
	if err := wire.validate(wire.WindowAvailable); err != nil {
		return StatusSnapshotPayload{}, err
	}
	if err := wire.Usage.validate(); err != nil {
		return StatusSnapshotPayload{}, err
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
