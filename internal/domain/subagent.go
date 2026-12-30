package domain

import (
	"errors"
	"math"
)

// AgentRole 只标识私有执行角色。普通会话无此角色，工作模式由宿主独立选择。
type AgentRole string

const (
	Explore              AgentRole = "Explore"
	Review               AgentRole = "Review"
	MaxAgentStarts                 = 4
	MaxAgentOutputTokens           = 4096
	MaxAgentPreviewBytes           = 32 << 10
	MaxAgentSamples                = 8
	MaxAgentCalls                  = 32
)

func (r AgentRole) Valid() bool { return r == Explore || r == Review }

// AgentLink 在父执行准入和私有线程之间固定同一任务及其配置。
type AgentLink struct {
	Child     ThreadID  `json:"child_thread_id"`
	Role      AgentRole `json:"subagent_type"`
	Input     string    `json:"input_digest"`
	Config    string    `json:"config_digest"`
	Allowance int       `json:"allowance"`
}

func (v AgentLink) Validate() error {
	if !v.Child.Valid() || !v.Role.Valid() || !ValidFingerprint(v.Input) || !ValidFingerprint(v.Config) || v.Allowance < 1024 || v.Allowance > MaxAgentPreviewBytes {
		return errors.New("invalid subagent admission")
	}
	return nil
}

// AgentReads 仅统计已获得执行资格的读取。
type AgentReads struct {
	Read     uint8 `json:"read"`
	Artifact uint8 `json:"artifact"`
	Glob     uint8 `json:"glob"`
	Grep     uint8 `json:"grep"`
}

func (r AgentReads) Total() int { return int(r.Read) + int(r.Artifact) + int(r.Glob) + int(r.Grep) }

// AgentStats 是一次运行的只读投影，零采样没有用量。
type AgentStats struct {
	Reads   AgentReads         `json:"reads"`
	Millis  int64              `json:"elapsed_ms"`
	Samples uint8              `json:"samples"`
	Usage   *SampleUsageFields `json:"usage,omitempty"`
}

func (s AgentStats) Validate() error {
	if s.Millis < 0 || s.Samples > MaxAgentSamples || s.Reads.Total() > MaxAgentCalls || (s.Samples == 0) != (s.Usage == nil) || s.Samples == 0 && s.Reads.Total() != 0 {
		return errors.New("invalid subagent statistics")
	}
	if s.Usage != nil {
		_, err := NewSampleUsageFromFields(*s.Usage)
		return err
	}
	return nil
}

func (s AgentStats) Clone() AgentStats {
	if s.Usage != nil {
		u, err := NewSampleUsageFromFields(*s.Usage)
		if err == nil {
			v := u.Fields()
			s.Usage = &v
		}
	}
	return s
}

// CountTokens 排除已含在输出中的推理明细，未知指标只影响完整性。
func (u SampleUsage) CountTokens() (total uint64, complete bool) {
	complete = true
	for _, m := range []UsageMetric{u.InputUncached(), u.CacheRead(), u.CacheWrite(), u.Output()} {
		if m.State() == UsageMetricNotApplicable {
			continue
		}
		v, ok := m.Value()
		complete = complete && ok
		if v > math.MaxUint64-total {
			return math.MaxUint64, false
		}
		total += v
	}
	return
}
