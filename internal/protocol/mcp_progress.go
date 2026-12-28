package protocol

import (
	"errors"
	"math"

	"easycode/internal/codec"
)

// MCPCallProgress 只含本地调用身份及数字，不接收服务的 message 和进度令牌。
type MCPCallProgress struct {
	InvocationID string  `json:"invocation_id"`
	Value        float64 `json:"progress"`
	Total        float64 `json:"total,omitempty"`
}

func (v MCPCallProgress) Validate() error {
	const maxNumber = 1<<53 - 1
	if !validUUIDv7Text(v.InvocationID) || math.IsNaN(v.Value) || math.IsNaN(v.Total) || v.Value < 0 || v.Value > maxNumber || v.Total > maxNumber || v.Total != 0 && v.Total < v.Value {
		return errors.New("invalid MCP progress")
	}
	return nil
}

func NewMCPCallProgress(p MCPCallProgress) (Event, error) {
	if e := p.Validate(); e != nil {
		return Event{}, e
	}
	return newEventWithPayload(EventMCPCallProgress, p)
}
func DecodeMCPCallProgress(e Event) (MCPCallProgress, error) {
	var p MCPCallProgress
	if e.Kind != EventMCPCallProgress || len(e.Payload) > 256 || codec.UnmarshalRecord(e.Payload, &p) != nil {
		return p, errors.New("invalid MCP progress event")
	}
	return p, p.Validate()
}
