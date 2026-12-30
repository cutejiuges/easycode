package protocol

import (
	"errors"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// AgentProgressPhase 只描述前台工作阶段，不携带成败结论。
type AgentProgressPhase string

const (
	AgentSampling         AgentProgressPhase = "sampling"
	AgentReading          AgentProgressPhase = "reading"
	AgentAwaitingDelivery AgentProgressPhase = "awaiting_delivery"
)

// AgentProgress 是当前父调用可丢弃的读取快照，不能表达完成。
type AgentProgress struct {
	InvocationID string             `json:"invocation_id"`
	Child        domain.ThreadID    `json:"subagent_thread_id"`
	Role         domain.AgentRole   `json:"subagent_type"`
	Sequence     uint64             `json:"sequence"`
	Phase        AgentProgressPhase `json:"phase"`
	Stats        domain.AgentStats  `json:"stats"`
}

func (p AgentProgress) Validate() error {
	if !validUUIDv7Text(p.InvocationID) || !p.Child.Valid() || !p.Role.Valid() || p.Sequence == 0 ||
		p.Phase != AgentSampling && p.Phase != AgentReading && p.Phase != AgentAwaitingDelivery || p.Phase == AgentReading && p.Stats.Reads.Total() == 0 {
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

// ForegroundTarget 定位当前交互宿主内一次已准入的父调用与子执行。
type ForegroundTarget struct {
	Session    domain.SessionID
	Parent     domain.ThreadID
	Turn       domain.TurnID
	Invocation string
	Child      domain.ThreadID
}

// NewStopForegroundSubagentCommand 创建单项停止请求，不使用整轮中断的目标字段。
func NewStopForegroundSubagentCommand(id RequestID, target ForegroundTarget) (Command, error) {
	c := Command{kind: CommandStopForegroundSubagent, requestID: id, agent: target}
	if err := c.Validate(); err != nil {
		return Command{}, err
	}
	return c, nil
}

// ForegroundTarget 仅从合法的单项停止命令中读取目标。
func (command Command) ForegroundTarget() (ForegroundTarget, bool) {
	if command.kind != CommandStopForegroundSubagent || command.Validate() != nil {
		return ForegroundTarget{}, false
	}
	return command.agent, true
}
