package protocol

import (
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

const (
	CommandWatchBackgroundAgent CommandKind = "watch_background_subagent"
	CommandBackgroundAgent      CommandKind = "background_subagent"
	CommandStopBackgroundAgent  CommandKind = "stop_background_subagent"
	EventBackgroundAgentUpdate  EventKind   = "background_subagent_update"
)

// BackgroundTarget 指向本次挂载内唯一一次执行，不包含系统进程号。
type BackgroundTarget struct {
	Activation RequestID        `json:"activation"`
	Session    domain.SessionID `json:"session"`
	Thread     domain.ThreadID  `json:"thread"`
	Turn       domain.TurnID    `json:"turn"`
	Invocation string           `json:"invocation"`
	Child      domain.ThreadID  `json:"child"`
	Receipt    uint64           `json:"receipt"`
	Started    uint64           `json:"started"`
}

func (t BackgroundTarget) valid() bool {
	return t.Activation.Valid() && t.Session.Valid() && t.Thread.Valid() && t.Turn.Valid() && validUUIDv7Text(t.Invocation) && t.Started > 0 && t.Child.Valid() && t.Thread != t.Child && (t.Receipt == 0 || t.Receipt > t.Started)
}

func NewWatchBackgroundAgentCommand(id RequestID) (Command, error) {
	c := Command{kind: CommandWatchBackgroundAgent, requestID: id}
	return c, c.Validate()
}

func NewBackgroundAgentCommand(id RequestID, t BackgroundTarget) (Command, error) {
	c := Command{kind: CommandBackgroundAgent, requestID: id, backgroundAgent: t}
	return c, c.Validate()
}

func NewStopBackgroundAgentCommand(id RequestID, t BackgroundTarget) (Command, error) {
	c := Command{kind: CommandStopBackgroundAgent, requestID: id, backgroundAgent: t}
	return c, c.Validate()
}

func (c Command) BackgroundTarget() BackgroundTarget { return c.backgroundAgent }

type BackgroundAgentPhase string

const (
	BackgroundAgentOffered      BackgroundAgentPhase = "available"
	BackgroundAgentTransferring BackgroundAgentPhase = "transferring"
	BackgroundAgentRunning      BackgroundAgentPhase = "running"
	BackgroundAgentStopping     BackgroundAgentPhase = "stopping"
	BackgroundAgentDraining     BackgroundAgentPhase = "draining"
	BackgroundAgentSaving       BackgroundAgentPhase = "saving"
	BackgroundAgentPending      BackgroundAgentPhase = "pending"
)

// BackgroundAgentActivity 保留本次挂载内可用的动作与统计，不携带任务正文。
type BackgroundAgentActivity struct {
	Target  BackgroundTarget     `json:"target"`
	Phase   BackgroundAgentPhase `json:"phase"`
	Role    domain.AgentRole     `json:"role"`
	Stats   *domain.AgentStats   `json:"stats,omitempty"`
	Waiting bool                 `json:"waiting"`
	Limited bool                 `json:"limited"`
}

type BackgroundAgentUpdatePayload struct {
	Activation RequestID                `json:"activation"`
	Revision   uint64                   `json:"revision"`
	Finished   uint64                   `json:"finished"`
	Current    *BackgroundAgentActivity `json:"current,omitempty"`
}

func (p BackgroundAgentUpdatePayload) validate(s domain.SessionID, t domain.ThreadID) error {
	bad := fmt.Errorf("invalid background agent update")
	if !s.Valid() || !t.Valid() || !p.Activation.Valid() || p.Revision == 0 {
		return bad
	}
	a := p.Current
	if a == nil {
		return nil
	}
	v := a.Target
	if !v.valid() || v.Activation != p.Activation || v.Session != s || v.Thread != t || !a.Role.Valid() || a.Stats != nil && a.Stats.Validate() != nil {
		return bad
	}
	if a.Phase == BackgroundAgentPending {
		if v.Receipt == 0 || p.Finished <= v.Receipt || a.Waiting {
			return bad
		}
		return nil
	}
	if v.Started <= p.Finished || a.Limited {
		return bad
	}
	switch a.Phase {
	case BackgroundAgentOffered, BackgroundAgentTransferring:
		if a.Waiting || a.Phase == BackgroundAgentOffered && v.Receipt != 0 {
			return bad
		}
	case BackgroundAgentRunning, BackgroundAgentStopping, BackgroundAgentDraining, BackgroundAgentSaving:
		if v.Receipt == 0 {
			return bad
		}
	default:
		return bad
	}
	return nil
}

func NewBackgroundAgentUpdateItem(id RequestID, s domain.SessionID, t domain.ThreadID, p BackgroundAgentUpdatePayload) (ControlItem, error) {
	if !id.Valid() || p.validate(s, t) != nil {
		return ControlItem{}, fmt.Errorf("invalid background agent update")
	}
	e := newEvent(EventBackgroundAgentUpdate)
	e.SessionID, e.ThreadID = s, t
	raw, err := codec.MarshalStable(p)
	if err != nil {
		return ControlItem{}, err
	}
	e.Payload = raw
	return ControlItem{kind: ControlItemContextEvent, requestID: id, event: e}, nil
}

func DecodeBackgroundAgentUpdate(e Event) (BackgroundAgentUpdatePayload, error) {
	var p BackgroundAgentUpdatePayload
	if e.Kind != EventBackgroundAgentUpdate || e.TurnID != "" || e.ItemID != "" || e.CompactionID != "" || e.CallID != "" || e.Timestamp.IsZero() || codec.ValidateBoundedJSON(e.Payload, 64<<10, 8, true) != nil || codec.UnmarshalRecord(e.Payload, &p) != nil {
		return p, fmt.Errorf("invalid background agent update encoding")
	}
	return p, p.validate(e.SessionID, e.ThreadID)
}
