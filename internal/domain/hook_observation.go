package domain

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	"easycode/internal/codec"
)

// HookObservation 是观察命令的封闭输入。无正文、未发出和未知计量分别编码。
type HookObservation struct {
	Child            ThreadID           `json:"subagent_thread_id,omitempty"`
	Role             AgentRole          `json:"subagent_type,omitempty"`
	Event            HookEvent          `json:"hook_event_name"`
	SessionID        SessionID          `json:"session_id"`
	ThreadID         ThreadID           `json:"thread_id"`
	TurnID           TurnID             `json:"turn_id,omitempty"`
	CWD              string             `json:"cwd"`
	Reason           string             `json:"reason,omitempty"`
	NotificationType string             `json:"notification_type,omitempty"`
	WaitID           string             `json:"wait_id,omitempty"`
	WaitMillis       int64              `json:"wait_ms,omitempty"`
	ToolName         string             `json:"tool_name,omitempty"`
	RequestID        string             `json:"request_id,omitempty"`
	Attempt          uint32             `json:"attempt_number,omitempty"`
	Sample           *uint32            `json:"sample_index,omitempty"`
	ErrorType        string             `json:"error_type,omitempty"`
	Kind             string             `json:"kind,omitempty"`
	Provider         ProviderFamily     `json:"provider,omitempty"`
	Model            string             `json:"model,omitempty"`
	CompactionID     CompactionID       `json:"compaction_id,omitempty"`
	Trigger          CompactionTrigger  `json:"trigger,omitempty"`
	Estimate         *uint64            `json:"estimated_input_tokens,omitempty"`
	Status           string             `json:"status,omitempty"`
	Sent             *bool              `json:"sent,omitempty"`
	Duration         *int64             `json:"duration_ms,omitempty"`
	Usage            *SampleUsageFields `json:"usage,omitempty"`
}

func (o HookObservation) Filter() string {
	switch o.Event {
	case HookNotification:
		return o.NotificationType
	case HookStopFailure:
		return o.ErrorType
	case HookSubagentStart, HookSubagentStop:
		return string(o.Role)
	case HookPreModelRequest, HookPostModelRequest:
		return o.Kind
	default:
		return o.Reason
	}
}
func (o HookObservation) Validate() error {
	if !o.Event.validFilter(o.Filter()) || !o.SessionID.Valid() || !o.ThreadID.Valid() || !filepath.IsAbs(o.CWD) || !utf8.ValidString(o.CWD) || strings.ContainsRune(o.CWD, 0) || o.TurnID != "" && !o.TurnID.Valid() {
		return HookConfigInvalid
	}
	v := HookObservation{Event: o.Event, SessionID: o.SessionID, ThreadID: o.ThreadID, TurnID: o.TurnID, CWD: o.CWD}
	switch o.Event {
	case HookSubagentStart, HookSubagentStop:
		if !o.TurnID.Valid() || !o.Child.Valid() || o.Child == o.ThreadID {
			return HookConfigInvalid
		}
		v.Child, v.Role = o.Child, o.Role
		if o.Event == HookSubagentStop {
			switch o.Status {
			case "success", "failed", "timeout", "cancelled":
				v.Status = o.Status
			default:
				return HookConfigInvalid
			}
		}
	case HookSessionEnd:
		if o.TurnID != "" {
			return HookConfigInvalid
		}
		v.Reason = o.Reason
	case HookInterrupt:
		if !o.TurnID.Valid() || !safeHookLabel(o.RequestID) {
			return HookConfigInvalid
		}
		v.Reason, v.RequestID = o.Reason, o.RequestID
	case HookNotification:
		if !o.TurnID.Valid() || !safeHookLabel(o.WaitID) || o.WaitMillis < 6000 || o.NotificationType == "idle_prompt" && o.WaitMillis < 60000 {
			return HookConfigInvalid
		}
		if o.NotificationType == "permission_prompt" {
			switch o.ToolName {
			case "Edit", "Write", "apply_patch", "Bash", "exec_command":
				v.ToolName = o.ToolName
			default:
				return HookConfigInvalid
			}
		}
		v.NotificationType, v.WaitID, v.WaitMillis = o.NotificationType, o.WaitID, o.WaitMillis
	case HookStopFailure, HookPreModelRequest, HookPostModelRequest:
		if !safeHookLabel(o.RequestID) || o.Attempt < 1 {
			return HookConfigInvalid
		}
		v.RequestID, v.Attempt = o.RequestID, o.Attempt
		if o.Event == HookStopFailure || o.Kind == "sampling" {
			if !o.TurnID.Valid() || o.Sample == nil || *o.Sample >= 16 {
				return HookConfigInvalid
			}
			v.Sample = o.Sample
		} else {
			if !o.CompactionID.Valid() || o.Trigger == CompactionManual && (o.TurnID != "" || o.Sample != nil) || o.Trigger == CompactionAuto && (!o.TurnID.Valid() || o.Sample == nil || *o.Sample >= 16) || o.Trigger != CompactionManual && o.Trigger != CompactionAuto {
				return HookConfigInvalid
			}
			v.CompactionID, v.Trigger, v.Sample = o.CompactionID, o.Trigger, o.Sample
		}
		if o.Event == HookStopFailure {
			v.ErrorType = o.ErrorType
			break
		}
		if !o.Provider.Valid() || !safeHookLabel(o.Model) {
			return HookConfigInvalid
		}
		v.Kind, v.Provider, v.Model, v.Estimate = o.Kind, o.Provider, o.Model, o.Estimate
		if o.Event == HookPostModelRequest {
			if o.Sent == nil || o.Duration == nil || *o.Duration < 0 || !*o.Sent && o.Status != "cancelled" {
				return HookConfigInvalid
			}
			v.Sent, v.Duration, v.Status = o.Sent, o.Duration, o.Status
			switch o.Status {
			case "completed":
				if o.Usage == nil {
					return HookConfigInvalid
				}
				if _, err := NewSampleUsageFromFields(*o.Usage); err != nil {
					return HookConfigInvalid
				}
				v.Usage = o.Usage
			case "failed":
				if o.ErrorType != "provider_error" && o.ErrorType != "stream_error" && o.ErrorType != "local_error" {
					return HookConfigInvalid
				}
				v.ErrorType = o.ErrorType
			case "cancelled":
			default:
				return HookConfigInvalid
			}
		}
	}
	if v != o {
		return HookConfigInvalid
	}
	return nil
}
func safeHookLabel(v string) bool {
	return v != "" && len(v) <= 512 && utf8.ValidString(v) && !strings.ContainsAny(v, "\x00\r\n\x1b")
}

type observationInput struct {
	bytes     []byte
	target    HookTarget
	filter    string
	cancelled bool
}

func NewObservationInput(o HookObservation) (HookInput, error) {
	if err := o.Validate(); err != nil {
		return HookInput{}, err
	}
	data, err := codec.MarshalStable(o)
	if err != nil || len(data) > MaxHookInputBytes {
		return HookInput{}, HookInputLimit
	}
	target, err := NewObservationTarget(ObservationTarget{Event: o.Event, Key: HookDigest(data)})
	if err != nil {
		return HookInput{}, err
	}
	return HookInput{Event: o.Event, SessionID: o.SessionID, ThreadID: o.ThreadID, TurnID: o.TurnID, CWD: o.CWD, observation: &observationInput{data, target, o.Filter(), o.Status == "cancelled"}}, nil
}
func (v HookInput) ObservationTarget() (HookTarget, bool) {
	if v.observation == nil {
		return HookTarget{}, false
	}
	return v.observation.target, true
}
func (v HookInput) CancelledObservation() bool {
	return v.observation != nil && v.observation.cancelled
}
func (v HookInput) validateObservation() error {
	if v.observation == nil || !v.observation.target.ValidFor(v.Event) || v.hasToolFields() || v.stop != nil || v.compaction != nil || v.promptSubmit != nil || v.sessionStart != nil {
		return HookConfigInvalid
	}
	var o HookObservation
	if codec.UnmarshalRecord(v.observation.bytes, &o) != nil || v.CWD != o.CWD || v.SessionID != o.SessionID || v.ThreadID != o.ThreadID || v.TurnID != o.TurnID {
		return HookConfigInvalid
	}
	return nil
}
