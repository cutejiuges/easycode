// Package protocol 定义 Runtime 与宿主之间的强类型 command/event 协议。
package protocol

import (
	"encoding/json"
	"fmt"
	"time"

	"easycode/internal/domain"
)

// EventKind 描述共享语义事件类型，不包含 provider wire 细节。
type EventKind string

const (
	EventHookTrustRequested    EventKind = "hook_trust_requested"
	EventHookTrustResolved     EventKind = "hook_trust_resolved"
	EventStopHookCommitted     EventKind = "stop_hook_committed"
	EventPostHookCommitted     EventKind = "post_hook_committed"
	EventHookActivity          EventKind = "hook_activity"
	EventSessionStart          EventKind = "session_start"
	EventCacheSnapshot         EventKind = "cache_snapshot"
	EventContextSnapshot       EventKind = "context_snapshot"
	EventEffortSnapshot        EventKind = "effort_snapshot"
	EventWorkModeSnapshot      EventKind = "work_mode_snapshot"
	EventPlanReviewOffered     EventKind = "plan_review_offered"
	EventTaskProgressSnapshot  EventKind = "task_progress_snapshot"
	EventStatusSnapshot        EventKind = "status_snapshot"
	EventStatusUpdated         EventKind = "status_updated"
	EventTaskProgressUpdated   EventKind = "task_progress_updated"
	EventCompactionStarted     EventKind = "compaction_started"
	EventCompactionSummarizing EventKind = "compaction_summarizing"
	EventPostCompactInstalled  EventKind = "post_compact_installed"
	EventPostCompactClosed     EventKind = "post_compact_closed"
	EventCompactionCompleted   EventKind = "compaction_completed"
	EventCompactionFailed      EventKind = "compaction_failed"
	EventTranscriptCommitted   EventKind = "transcript_committed"
	EventUserInputCommitted    EventKind = "user_input_committed"
	EventTurnStarted           EventKind = "turn_started"
	EventAssistantTextDelta    EventKind = "assistant_text_delta"
	EventAssistantReasoning    EventKind = "assistant_reasoning"
	EventFileCorrectionStarted EventKind = "file_correction_started"
	EventPatchDraftUpdated     EventKind = "patch_draft_updated"
	EventTurnCompleted         EventKind = "turn_completed"
	EventTurnFailed            EventKind = "turn_failed"
	EventToolApprovalRequested EventKind = "tool_approval_requested"
	EventToolApprovalResolved  EventKind = "tool_approval_resolved"
	EventToolReady             EventKind = "tool_ready"
	EventToolStarted           EventKind = "tool_started"
	EventAgentProgress         EventKind = "subagent_progress"
	EventMCPCallProgress       EventKind = "mcp_call_progress"
	EventToolProgress          EventKind = "tool_progress"
	EventToolTerminal          EventKind = "tool_terminal"
)

// Event 是 TUI、headless 和其他宿主共同消费的进程内语义事件信封。
type Event struct {
	CompactionID domain.CompactionID `json:"compaction_id,omitempty"`
	Kind         EventKind           `json:"kind"`
	Timestamp    time.Time           `json:"timestamp"`
	SessionID    domain.SessionID    `json:"session_id,omitempty"`
	ThreadID     domain.ThreadID     `json:"thread_id,omitempty"`
	TurnID       domain.TurnID       `json:"turn_id,omitempty"`
	// TODO(P3): ItemID 与 CallID 仅为工具调用及结果配对保留；由后续 OpenSpec 同时提供真实消费者、验证与测试时启用，否则删除。
	ItemID    domain.ItemID   `json:"item_id,omitempty"`
	CallID    domain.CallID   `json:"call_id,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	textDelta *encodedTextDelta
}

// Clone 独立复制可写载荷。交接时只保留与当前事件匹配的正文，避免旧内容随队列滞留。
func (event Event) Clone() Event {
	event.textDelta = event.currentTextDelta()
	event.Payload = append(json.RawMessage(nil), event.Payload...)
	return event
}

func (event Event) validateHeader() error {
	if event.Timestamp.IsZero() {
		return fmt.Errorf("runtime event timestamp is invalid")
	}
	if event.ItemID != "" || event.CallID != "" {
		return fmt.Errorf("runtime event reserved identity is invalid")
	}
	return nil
}

// Provider 的语义事件可尚未绑定，绑定后必须同时具有三段身份。
func (event Event) validateTurnScope() error {
	if event.CompactionID != "" {
		return fmt.Errorf("turn event contains compaction identity")
	}
	if event.SessionID == "" && event.ThreadID == "" && event.TurnID == "" {
		return nil
	}
	if !event.SessionID.Valid() || !event.ThreadID.Valid() || !event.TurnID.Valid() {
		return fmt.Errorf("runtime event identity is invalid")
	}
	return nil
}

// Validate 按当前协议校验事件种类与强类型载荷。
func (event Event) Validate() error {
	if err := event.validateHeader(); err != nil {
		return err
	}
	if event.Kind == EventSessionStart {
		_, err := DecodeSessionStart(event)
		return err
	}
	if IsCompactionPresentation(event) {
		if !event.SessionID.Valid() || !event.ThreadID.Valid() {
			return fmt.Errorf("compaction presentation scope is invalid")
		}
		_, err := CompactionEventScope(event)
		return err
	}
	if event.Kind == EventWorkModeSnapshot {
		if !event.SessionID.Valid() || !event.ThreadID.Valid() || event.TurnID != "" || event.CompactionID != "" {
			return fmt.Errorf("work mode snapshot scope is invalid")
		}
		_, err := DecodeWorkModeSnapshot(event)
		return err
	}
	if event.Kind == EventPlanReviewOffered {
		_, err := DecodePlanReviewOffer(event)
		return err
	}
	if event.Kind == EventBackgroundAgentUpdate {
		_, err := DecodeBackgroundAgentUpdate(event)
		return err
	}
	if event.Kind == EventCommandUpdate {
		_, err := DecodeCommandUpdate(event)
		return err
	}
	if event.Kind == EventStatusUpdated {
		_, err := DecodeStatusUpdated(event)
		return err
	}
	if event.Kind == EventStatusSnapshot {
		_, err := DecodeStatusSnapshot(event)
		return err
	}
	if event.Kind == EventTaskProgressSnapshot || event.Kind == EventTaskProgressUpdated {
		if !event.SessionID.Valid() || !event.ThreadID.Valid() || event.CompactionID != "" {
			return fmt.Errorf("task progress event scope is invalid")
		}
		if event.Kind == EventTaskProgressSnapshot {
			if event.TurnID != "" {
				return fmt.Errorf("task progress query has a turn identity")
			}
			_, err := DecodeTaskProgressSnapshot(event)
			return err
		}
		if !event.TurnID.Valid() {
			return fmt.Errorf("task progress update turn is invalid")
		}
		_, err := DecodeTaskProgressUpdated(event)
		return err
	}
	if event.Kind == EventEffortSnapshot || event.Kind == EventCacheSnapshot || event.Kind == EventContextSnapshot || event.Kind == EventCompactionStarted || event.Kind == EventCompactionCompleted || event.Kind == EventCompactionFailed {
		if !event.SessionID.Valid() || !event.ThreadID.Valid() {
			return fmt.Errorf("context event scope is invalid")
		}
		if event.Kind == EventEffortSnapshot || event.Kind == EventCacheSnapshot || event.Kind == EventContextSnapshot {
			if event.CompactionID != "" || event.TurnID != "" {
				return fmt.Errorf("query event has compaction identity")
			}
			if event.Kind == EventEffortSnapshot {
				_, err := DecodeEffortSnapshot(event)
				return err
			}
			if event.Kind == EventCacheSnapshot {
				_, err := DecodeCacheSnapshot(event)
				return err
			}
			_, err := DecodeContextSnapshot(event)
			return err
		}
		if !event.CompactionID.Valid() {
			return fmt.Errorf("compaction event identity is invalid")
		}
		switch event.Kind {
		case EventCompactionStarted:
			_, err := DecodeCompactionStarted(event)
			return err
		case EventCompactionCompleted:
			_, err := DecodeCompactionCompleted(event)
			return err
		case EventCompactionFailed:
			_, err := DecodeCompactionFailed(event)
			return err
		}
	}
	if err := event.validateTurnScope(); err != nil {
		return err
	}
	hasIdentity := event.TurnID != ""
	switch event.Kind {
	case EventFileCorrectionStarted:
		_, err := DecodeFileCorrectionStarted(event)
		return err
	case EventPatchDraftUpdated:
		_, err := decodePatchDraftPayload(event.Payload)
		return err
	case EventUserQuestionRequested:
		_, err := DecodeUserQuestionRequested(event)
		return err
	case EventUserQuestionResolved:
		_, err := DecodeUserQuestionResolved(event)
		return err

	case EventHookTrustRequested, EventHookTrustResolved, EventHookActivity, EventPostHookCommitted, EventStopHookCommitted:
		if !hasIdentity {
			return fmt.Errorf("hook event identity is required")
		}
		switch event.Kind {
		case EventStopHookCommitted:
			_, err := DecodeStopHookCommitted(event)
			return err
		case EventPostHookCommitted:
			_, err := DecodePostHookCommitted(event)
			return err
		case EventHookTrustRequested:
			_, err := DecodeHookTrustRequested(event)
			return err
		case EventHookTrustResolved:
			p, err := DecodeHookTrustResolved(event)
			if err != nil {
				return err
			}
			if p.SessionID != event.SessionID || p.ThreadID != event.ThreadID || p.TurnID != event.TurnID {
				return fmt.Errorf("hook resolution scope mismatch")
			}
			return nil
		default:
			_, err := DecodeHookActivity(event)
			return err
		}
	case EventTranscriptCommitted:
		if !hasIdentity {
			return fmt.Errorf("transcript event identity is required")
		}
		_, err := DecodeTranscriptCommitted(event)
		return err
	case EventUserInputCommitted:
		_, err := DecodeUserInputCommitted(event)
		return err
	case EventAgentProgress:
		if !hasIdentity {
			return fmt.Errorf("missing subagent progress identity")
		}
		_, err := DecodeAgentProgress(event)
		return err
	case EventMCPCallProgress:
		if !hasIdentity {
			return fmt.Errorf("missing MCP progress identity")
		}
		_, err := DecodeMCPCallProgress(event)
		return err
	case EventToolReady, EventToolStarted, EventToolProgress, EventToolTerminal:
		if !hasIdentity {
			return fmt.Errorf("command event identity is required")
		}
		_, err := DecodeToolActivity(event)
		return err
	case EventTurnStarted:
		return ValidateTurnStarted(event)
	case EventAssistantReasoning:
		_, err := DecodeAssistantReasoning(event)
		return err
	case EventAssistantTextDelta:
		_, err := DecodeAssistantTextDelta(event)
		return err
	case EventTurnCompleted:
		_, err := DecodeTurnCompleted(event)
		return err
	case EventTurnFailed:
		_, err := DecodeTurnFailed(event)
		return err
	case EventToolApprovalRequested:
		_, err := DecodeToolApprovalRequested(event)
		return err
	case EventToolApprovalResolved:
		_, err := DecodeToolApprovalResolved(event)
		return err
	default:
		return fmt.Errorf("runtime event kind is invalid")
	}
}

func newEvent(kind EventKind) Event {
	return Event{
		Kind:      kind,
		Timestamp: time.Now().UTC(),
	}
}
