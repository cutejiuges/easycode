package protocol

import (
	"errors"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// AgentProgress 是当前父调用可丢弃的读取快照，不能表达完成。
type AgentProgress struct {
	InvocationID string            `json:"invocation_id"`
	Child        domain.ThreadID   `json:"subagent_thread_id"`
	Role         domain.AgentRole  `json:"subagent_type"`
	Sequence     uint64            `json:"sequence"`
	Phase        string            `json:"phase"`
	Stats        domain.AgentStats `json:"stats"`
}

func (p AgentProgress) Validate() error {
	if !validUUIDv7Text(p.InvocationID) || !p.Child.Valid() || !p.Role.Valid() || p.Sequence == 0 ||
		p.Phase != "sampling" && p.Phase != "reading" || p.Phase == "reading" && p.Stats.Reads.Total() == 0 {
		return errors.New("invalid subagent progress")
	}
	return p.Stats.Validate()
}

func NewAgentProgress(p AgentProgress) (Event, error) {
	if err := p.Validate(); err != nil {
		return Event{}, err
	}
	return newEventWithPayload(EventAgentProgress, p)
}

func DecodeAgentProgress(e Event) (AgentProgress, error) {
	var p AgentProgress
	if e.Kind != EventAgentProgress || len(e.Payload) > 4096 || codec.UnmarshalRecord(e.Payload, &p) != nil || e.ThreadID == p.Child {
		return p, errors.New("invalid subagent progress event")
	}
	return p, p.Validate()
}
