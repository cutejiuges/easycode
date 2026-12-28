package protocol

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

const maxApprovalDiffBytes = 256 << 10

// ApprovalDecision 是宿主可提交的封闭批准决定。
type ApprovalDecision string

const (
	ApprovalAllowOnce    ApprovalDecision = "allow_once"
	ApprovalAllowSession ApprovalDecision = "allow_session"
	ApprovalDeny         ApprovalDecision = "deny"
	ApprovalAbort        ApprovalDecision = "abort"
)

func (decision ApprovalDecision) Valid() bool {
	return decision == ApprovalAllowOnce || decision == ApprovalAllowSession || decision == ApprovalDeny || decision == ApprovalAbort
}

// MCPApproval 包含本次实际发送的完整规范参数。
type MCPApproval struct {
	Source    string `json:"source"`
	Server    string `json:"server"`
	Tool      string `json:"tool"`
	ModelName string `json:"model_name"`
	Arguments string `json:"arguments"`
	Allowance int    `json:"allowance"`
}

// ToolApprovalRequestedPayload 保存不含Provider wire与完整文件正文的批准视图。
type ToolApprovalRequestedPayload struct {
	MCP            *MCPApproval          `json:"mcp,omitempty"`
	InputRewrite   PreInputProjection    `json:"input_rewrite"`
	RequestID      string                `json:"request_id"`
	InvocationID   string                `json:"invocation_id"`
	ProviderCallID string                `json:"provider_call_id"`
	Capability     string                `json:"capability"`
	Reason         string                `json:"reason"`
	RelativePath   string                `json:"relative_path"`
	Fingerprint    string                `json:"fingerprint"`
	Presentation   *ApprovalPresentation `json:"presentation,omitempty"`
	Decisions      []ApprovalDecision    `json:"decisions"`
	Command        string                `json:"command,omitempty"`
	TimeoutMillis  int                   `json:"timeout_ms,omitempty"`
}

// ToolApprovalResolvedPayload 通知宿主关闭匹配overlay。
type ToolApprovalResolvedPayload struct {
	RequestID    string           `json:"request_id"`
	InvocationID string           `json:"invocation_id"`
	Fingerprint  string           `json:"fingerprint"`
	Decision     ApprovalDecision `json:"decision"`
}

// AssistantTextDeltaPayload 保存一次 assistant 文本增量。
type AssistantTextDeltaPayload struct {
	Text string `json:"text"`
}

// encodedTextDelta 仅由正文构造器创建，编码和文本都不引用外部可写缓冲。
type encodedTextDelta struct {
	encoded string
	value   AssistantTextDeltaPayload
}

// TurnFailedPayload 保存可供宿主安全展示的 turn 失败摘要。
type TurnFailedPayload struct {
	Resolution *SampleResolution `json:"sample_resolution,omitempty"`
	Code       string            `json:"code"`
	Message    string            `json:"message"`
	Cancelled  bool              `json:"cancelled,omitempty"`
}

// TurnCompletedPayload 保存成功 turn 的归一化 usage。
type TurnCompletedPayload struct {
	Usage UsagePayload `json:"usage"`
}

func newEventWithPayload(kind EventKind, payload any) (Event, error) {
	encoded, err := codec.MarshalStable(payload)
	if err != nil {
		return Event{}, fmt.Errorf("marshal runtime event payload: %w", err)
	}
	event := newEvent(kind)
	event.Payload = encoded
	return event, nil
}

// NewTurnStarted 创建 turn 开始事件。
func NewTurnStarted() Event {
	return newEvent(EventTurnStarted)
}

// ValidateTurnStarted 严格校验 turn 开始事件。
func ValidateTurnStarted(event Event) error {
	return validatePayloadlessEvent(event, EventTurnStarted)
}

// NewAssistantTextDelta 创建 assistant 文本增量事件。
func NewAssistantTextDelta(text string) (Event, error) {
	if text == "" {
		return Event{}, fmt.Errorf("assistant text delta is required")
	}
	payload := AssistantTextDeltaPayload{Text: text}
	event, err := newEventWithPayload(EventAssistantTextDelta, payload)
	if err == nil && utf8.ValidString(text) {
		// 增量可能是较大原生帧的子串，排队期间仅保留当前片段。
		payload.Text = strings.Clone(text)
		event.textDelta = &encodedTextDelta{encoded: string(event.Payload), value: payload}
	}
	return event, err
}

// Payload 可被替换或原地改写，只有种类和全部当前字节相符时才能沿用构造结果。
func (event Event) currentTextDelta() *encodedTextDelta {
	if event.Kind == EventAssistantTextDelta && event.textDelta != nil && string(event.Payload) == event.textDelta.encoded {
		return event.textDelta
	}
	return nil
}

// DecodeAssistantTextDelta 解码并校验 assistant 文本增量。
func DecodeAssistantTextDelta(event Event) (AssistantTextDeltaPayload, error) {
	if event.Kind != EventAssistantTextDelta {
		return AssistantTextDeltaPayload{}, fmt.Errorf("event kind is not assistant_text_delta")
	}
	if delta := event.currentTextDelta(); delta != nil {
		return delta.value, nil
	}
	var payload AssistantTextDeltaPayload
	if err := codec.UnmarshalRecord(event.Payload, &payload); err != nil {
		return AssistantTextDeltaPayload{}, fmt.Errorf("decode assistant text delta: %w", err)
	}
	if payload.Text == "" {
		return AssistantTextDeltaPayload{}, fmt.Errorf("assistant text delta is required")
	}
	return payload, nil
}

// NewTurnFailed 创建安全的 turn 失败事件。
func NewTurnFailed(code string, message string, cancelled bool) (Event, error) {
	if strings.TrimSpace(code) == "" {
		return Event{}, fmt.Errorf("turn failure code is required")
	}
	if strings.TrimSpace(message) == "" {
		return Event{}, fmt.Errorf("turn failure message is required")
	}
	return newEventWithPayload(EventTurnFailed, TurnFailedPayload{
		Code:      code,
		Message:   message,
		Cancelled: cancelled,
	})
}

// DecodeTurnFailed 解码并校验 turn 失败事件。
func DecodeTurnFailed(event Event) (TurnFailedPayload, error) {
	if event.Kind != EventTurnFailed || len(event.Payload) > MaxReasoningPayloadBytes {
		return TurnFailedPayload{}, fmt.Errorf("event kind is not turn_failed")
	}
	var payload TurnFailedPayload
	if err := codec.UnmarshalRecord(event.Payload, &payload); err != nil {
		return TurnFailedPayload{}, fmt.Errorf("decode turn failure: %w", err)
	}
	if strings.TrimSpace(payload.Code) == "" || strings.TrimSpace(payload.Message) == "" {
		return TurnFailedPayload{}, fmt.Errorf("turn failure payload is incomplete")
	}
	if payload.Resolution != nil && payload.Resolution.Validate() != nil {
		return TurnFailedPayload{}, fmt.Errorf("invalid sample failure resolution")
	}
	return payload, nil
}

// NewTurnCompleted 创建携带 turn usage 的成功完成事件。
func NewTurnCompleted(usage domain.SampleUsage) (Event, error) {
	payload, err := NewUsagePayload(usage)
	if err != nil {
		return Event{}, err
	}
	return newEventWithPayload(EventTurnCompleted, TurnCompletedPayload{Usage: payload})
}

// DecodeTurnCompleted 解码并校验 turn 成功完成事件。
func DecodeTurnCompleted(event Event) (TurnCompletedPayload, error) {
	if event.Kind != EventTurnCompleted {
		return TurnCompletedPayload{}, fmt.Errorf("event kind is not turn_completed")
	}
	var payload TurnCompletedPayload
	if err := codec.UnmarshalRecord(event.Payload, &payload); err != nil {
		return TurnCompletedPayload{}, fmt.Errorf("decode turn completion: %w", err)
	}
	if _, err := payload.Usage.Domain(); err != nil {
		return TurnCompletedPayload{}, fmt.Errorf("turn completion usage is invalid: %w", err)
	}
	return payload, nil
}

// FileCorrectionStartedPayload 仅标识已经开启的同轮纠错采样，不携带模型参数。
type FileCorrectionStartedPayload struct {
	SampleIndex uint32 `json:"sample_index"`
}

func NewFileCorrectionStarted(index uint32) (Event, error) {
	if index == 0 || index >= 16 {
		return Event{}, fmt.Errorf("invalid correction sample")
	}
	return newEventWithPayload(EventFileCorrectionStarted, FileCorrectionStartedPayload{SampleIndex: index})
}

func DecodeFileCorrectionStarted(e Event) (FileCorrectionStartedPayload, error) {
	var p FileCorrectionStartedPayload
	if e.Kind != EventFileCorrectionStarted || !e.TurnID.Valid() || codec.UnmarshalRecord(e.Payload, &p) != nil || p.SampleIndex == 0 || p.SampleIndex >= 16 {
		return FileCorrectionStartedPayload{}, fmt.Errorf("invalid correction event")
	}
	return p, nil
}

// NewToolApprovalRequested 创建绑定精确diff的批准请求事件。
func NewToolApprovalRequested(payload ToolApprovalRequestedPayload) (Event, error) {
	if err := validateApprovalRequested(payload); err != nil {
		return Event{}, err
	}
	payload.Decisions = append([]ApprovalDecision(nil), payload.Decisions...)
	return newEventWithPayload(EventToolApprovalRequested, payload)
}
func DecodeToolApprovalRequested(event Event) (ToolApprovalRequestedPayload, error) {
	if event.Kind != EventToolApprovalRequested {
		return ToolApprovalRequestedPayload{}, fmt.Errorf("event kind is not tool_approval_requested")
	}
	var payload ToolApprovalRequestedPayload
	if err := codec.UnmarshalRecord(event.Payload, &payload); err != nil {
		return ToolApprovalRequestedPayload{}, fmt.Errorf("decode tool approval request: %w", err)
	}
	if err := validateApprovalRequested(payload); err != nil {
		return ToolApprovalRequestedPayload{}, err
	}
	payload.Decisions = append([]ApprovalDecision(nil), payload.Decisions...)
	return payload, nil
}

func validateApprovalRequested(payload ToolApprovalRequestedPayload) error {
	if payload.InputRewrite.Validate() != nil || payload.InputRewrite.Kind() != PreInputNone && payload.InputRewrite.Kind() != PreInputSelected {
		return fmt.Errorf("invalid approval input rewrite")
	}
	if !validUUIDv7Text(payload.RequestID) || !validUUIDv7Text(payload.InvocationID) || payload.ProviderCallID == "" || len(payload.ProviderCallID) > 256 || strings.TrimSpace(payload.Reason) == "" || len(payload.Reason) > 1024 || !validFingerprint(payload.Fingerprint) {
		return fmt.Errorf("tool approval request payload is invalid")
	}
	if payload.Capability == "mcp.call" {
		v := payload.MCP
		if v == nil || payload.Presentation != nil || payload.Command != "" || payload.RelativePath != "" || payload.TimeoutMillis != 30000 || payload.InputRewrite.Kind() != PreInputNone || !slices.Equal(payload.Decisions, []ApprovalDecision{ApprovalAllowOnce, ApprovalDeny, ApprovalAbort}) ||
			(v.Source != "user" && v.Source != "project") || len(v.Server) == 0 || len(v.Server) > 32 || len(v.Tool) == 0 || len(v.Tool) > 128 || !strings.HasPrefix(v.ModelName, "mcp__") || len(v.ModelName) > 64 || v.Allowance < 1024 || v.Allowance > 64<<10 || !strings.HasPrefix(v.Arguments, "{") {
			return fmt.Errorf("invalid MCP approval payload")
		}
		_, err := codec.ParseCanonical([]byte(v.Arguments), 64<<10)
		return err
	}
	if payload.MCP != nil {
		return fmt.Errorf("unexpected MCP approval payload")
	}
	if payload.Capability == "process.exec" {
		if payload.Presentation != nil || payload.Command == "" || len(payload.Command) > 64<<10 || !utf8.ValidString(payload.Command) || strings.ContainsRune(payload.Command, 0) || payload.TimeoutMillis < 1000 || payload.TimeoutMillis > 600000 || (payload.RelativePath != "" && !validApprovalPath(payload.RelativePath)) || len(payload.Decisions) != 3 || payload.Decisions[0] != ApprovalAllowOnce || payload.Decisions[1] != ApprovalDeny || payload.Decisions[2] != ApprovalAbort {
			return fmt.Errorf("invalid Exec approval payload")
		}
		return nil
	}
	if payload.Command != "" || payload.TimeoutMillis != 0 {
		return fmt.Errorf("mismatched approval payload")
	}
	if payload.Presentation == nil || payload.Capability != payload.Presentation.Capability() || !validApprovalPath(payload.RelativePath) || !utf8.ValidString(payload.Reason) || payload.Presentation.Validate() != nil {
		return fmt.Errorf("tool approval request payload is invalid")
	}
	want := []ApprovalDecision{ApprovalAllowOnce, ApprovalAllowSession, ApprovalDeny}
	if c := payload.Presentation.WriteCreate; c != nil && c.Source != "" {
		want = []ApprovalDecision{ApprovalAllowOnce, ApprovalDeny}
	}
	if len(payload.Decisions) != len(want) {
		return fmt.Errorf("tool approval decisions are invalid")
	}
	for i := range want {
		if payload.Decisions[i] != want[i] {
			return fmt.Errorf("tool approval decisions are invalid")
		}
	}
	return nil
}

func validApprovalPath(value string) bool {
	if value == "" || strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\\\x00") {
		return false
	}
	for component := range strings.SplitSeq(value, "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}
	return true
}

// NewToolApprovalResolved 创建批准请求终止事件。
func NewToolApprovalResolved(payload ToolApprovalResolvedPayload) (Event, error) {
	if err := validateApprovalResolved(payload); err != nil {
		return Event{}, err
	}
	return newEventWithPayload(EventToolApprovalResolved, payload)
}
func DecodeToolApprovalResolved(event Event) (ToolApprovalResolvedPayload, error) {
	if event.Kind != EventToolApprovalResolved {
		return ToolApprovalResolvedPayload{}, fmt.Errorf("event kind is not tool_approval_resolved")
	}
	var payload ToolApprovalResolvedPayload
	if err := codec.UnmarshalRecord(event.Payload, &payload); err != nil {
		return ToolApprovalResolvedPayload{}, fmt.Errorf("decode tool approval resolution: %w", err)
	}
	return payload, validateApprovalResolved(payload)
}
func validateApprovalResolved(payload ToolApprovalResolvedPayload) error {
	if !validUUIDv7Text(payload.RequestID) || !validUUIDv7Text(payload.InvocationID) || !validFingerprint(payload.Fingerprint) || !payload.Decision.Valid() {
		return fmt.Errorf("tool approval resolution payload is invalid")
	}
	return nil
}

func validUUIDv7Text(value string) bool { _, err := domain.ParseTurnID(value); return err == nil }
func validFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, char := range value {
		if !(char >= '0' && char <= '9' || char >= 'a' && char <= 'f') {
			return false
		}
	}
	return true
}

func validatePayloadlessEvent(event Event, kind EventKind) error {
	if event.Kind != kind {
		return fmt.Errorf("event kind is not %s", kind)
	}
	if len(event.Payload) != 0 {
		return fmt.Errorf("%s payload must be empty", kind)
	}
	return nil
}
