package domain

import (
	"fmt"
	"math"
)

// UsageMetricState 表示一个 token 指标的观测状态。
type UsageMetricState string

const (
	UsageMetricKnown         UsageMetricState = "known"
	UsageMetricUnknown       UsageMetricState = "unknown"
	UsageMetricNotApplicable UsageMetricState = "not_applicable"
)

// UsageMetric 表示一个不可变的 token 指标。
type UsageMetric struct {
	state UsageMetricState
	value uint64
}

// KnownUsageMetric 创建 Provider 明确报告或可无损推导的指标。
func KnownUsageMetric(value uint64) UsageMetric {
	return UsageMetric{state: UsageMetricKnown, value: value}
}

// UnknownUsageMetric 创建 Provider 能表达但本次没有足够信息的指标。
func UnknownUsageMetric() UsageMetric {
	return UsageMetric{state: UsageMetricUnknown}
}

// NotApplicableUsageMetric 创建 Provider wire 不存在该独立概念的指标。
func NotApplicableUsageMetric() UsageMetric {
	return UsageMetric{state: UsageMetricNotApplicable}
}

// State 返回指标状态。
func (metric UsageMetric) State() UsageMetricState {
	return metric.state
}

// Value 返回 known 指标值；其他状态返回 false。
func (metric UsageMetric) Value() (uint64, bool) {
	return metric.value, metric.state == UsageMetricKnown
}

// UsageMetricFields 保存传输边界可表示的一个三态指标，不绑定编码格式。
type UsageMetricFields struct {
	State UsageMetricState `json:"state"`
	Value *uint64          `json:"value,omitempty"`
}

func (metric UsageMetric) fields() UsageMetricFields {
	fields := UsageMetricFields{State: metric.state}
	value, known := metric.Value()
	if known {
		fields.Value = &value
	}
	return fields
}

// NewUsageMetric 从三态与可选值恢复指标，拒绝状态和值不符的输入。
func NewUsageMetric(state UsageMetricState, value *uint64) (UsageMetric, error) {
	switch state {
	case UsageMetricKnown:
		if value == nil {
			return UsageMetric{}, fmt.Errorf("known usage metric requires a value")
		}
		return KnownUsageMetric(*value), nil
	case UsageMetricUnknown, UsageMetricNotApplicable:
		if value != nil {
			return UsageMetric{}, fmt.Errorf("%s usage metric must not contain a value", state)
		}
		return UsageMetric{state: state}, nil
	default:
		return UsageMetric{}, fmt.Errorf("usage metric state is invalid")
	}
}

// Validate 校验指标状态和值的不变量。
func (metric UsageMetric) Validate() error {
	switch metric.state {
	case UsageMetricKnown:
		return nil
	case UsageMetricUnknown, UsageMetricNotApplicable:
		if metric.value != 0 {
			return fmt.Errorf("usage metric without a known state contains a value")
		}
		return nil
	default:
		return fmt.Errorf("usage metric state is invalid")
	}
}

// SampleUsage 保存一次 Provider sample 的归一化 token 用量。
type SampleUsage struct {
	inputUncached   UsageMetric
	cacheRead       UsageMetric
	cacheWrite      UsageMetric
	output          UsageMetric
	reasoningOutput UsageMetric
}

// SampleUsageFields 保存三个编码边界共同使用的五项计量输入。
type SampleUsageFields struct {
	InputUncached   UsageMetricFields `json:"input_uncached"`
	CacheRead       UsageMetricFields `json:"cache_read"`
	CacheWrite      UsageMetricFields `json:"cache_write"`
	Output          UsageMetricFields `json:"output"`
	ReasoningOutput UsageMetricFields `json:"reasoning_output"`
}

// Fields 返回计量字段，已知值的指针各自指向独立副本。
func (usage SampleUsage) Fields() SampleUsageFields {
	return SampleUsageFields{
		InputUncached: usage.inputUncached.fields(), CacheRead: usage.cacheRead.fields(),
		CacheWrite: usage.cacheWrite.fields(), Output: usage.output.fields(),
		ReasoningOutput: usage.reasoningOutput.fields(),
	}
}

// NewSampleUsageFromFields 按稳定的字段顺序解析完整的计量值。
func NewSampleUsageFromFields(fields SampleUsageFields) (SampleUsage, error) {
	var usage SampleUsage
	for _, field := range [...]struct {
		name  string
		input UsageMetricFields
		out   *UsageMetric
	}{
		{"input_uncached", fields.InputUncached, &usage.inputUncached},
		{"cache_read", fields.CacheRead, &usage.cacheRead},
		{"cache_write", fields.CacheWrite, &usage.cacheWrite},
		{"output", fields.Output, &usage.output},
		{"reasoning_output", fields.ReasoningOutput, &usage.reasoningOutput},
	} {
		metric, err := NewUsageMetric(field.input.State, field.input.Value)
		if err != nil {
			return SampleUsage{}, fmt.Errorf("%s metric is invalid: %w", field.name, err)
		}
		*field.out = metric
	}
	return usage, nil
}

// NewSampleUsage 创建并校验不可变 sample usage。
func NewSampleUsage(
	inputUncached UsageMetric,
	cacheRead UsageMetric,
	cacheWrite UsageMetric,
	output UsageMetric,
	reasoningOutput UsageMetric,
) (SampleUsage, error) {
	usage := SampleUsage{
		inputUncached: inputUncached, cacheRead: cacheRead, cacheWrite: cacheWrite,
		output: output, reasoningOutput: reasoningOutput,
	}
	if err := usage.Validate(); err != nil {
		return SampleUsage{}, err
	}
	return usage, nil
}

// InputUncached 返回未命中缓存的输入 token。
func (usage SampleUsage) InputUncached() UsageMetric { return usage.inputUncached }

// CacheRead 返回缓存读取 token。
func (usage SampleUsage) CacheRead() UsageMetric { return usage.cacheRead }

// CacheWrite 返回缓存写入 token。
func (usage SampleUsage) CacheWrite() UsageMetric { return usage.cacheWrite }

// Output 返回输出 token。
func (usage SampleUsage) Output() UsageMetric { return usage.output }

// ReasoningOutput 返回 reasoning 输出 token。
func (usage SampleUsage) ReasoningOutput() UsageMetric { return usage.reasoningOutput }

// Validate 校验全部指标。
func (usage SampleUsage) Validate() error {
	metrics := [...]struct {
		name   string
		metric UsageMetric
	}{
		{name: "input_uncached", metric: usage.inputUncached},
		{name: "cache_read", metric: usage.cacheRead},
		{name: "cache_write", metric: usage.cacheWrite},
		{name: "output", metric: usage.output},
		{name: "reasoning_output", metric: usage.reasoningOutput},
	}
	for _, candidate := range metrics {
		if err := candidate.metric.Validate(); err != nil {
			return fmt.Errorf("%s metric is invalid: %w", candidate.name, err)
		}
	}
	return nil
}

// ThreadUsage 分别累计当前线程内已经保存的采样、压缩与分支摘要，不含继承历史。
type ThreadUsage struct {
	Samples                  UsageAccumulator
	Compactions              UsageAccumulator
	FailedCompactions        UsageAccumulator
	UnavailableCompactions   uint64
	ForkSummaries            UsageAccumulator
	UnavailableForkSummaries uint64
}

// UsageAccumulator 以值保存一组归一化用量。零值表示尚未观测。
type UsageAccumulator struct {
	count                                uint64
	inputUncached, cacheRead, cacheWrite metricSum
	output, reasoningOutput              metricSum
}

type metricSum struct {
	value                    uint64
	known, unknown, overflow bool
}

func (s *metricSum) add(metric UsageMetric) {
	switch metric.state {
	case UsageMetricUnknown:
		s.unknown = true
	case UsageMetricKnown:
		s.known = true
		if metric.value > math.MaxUint64-s.value {
			s.overflow = true
			return
		}
		s.value += metric.value
	}
}

// Add 接受一份已经校验的采样，计数受会话记录序号上限约束。
func (a *UsageAccumulator) Add(sample SampleUsage) {
	a.count++
	a.inputUncached.add(sample.inputUncached)
	a.cacheRead.add(sample.cacheRead)
	a.cacheWrite.add(sample.cacheWrite)
	a.output.add(sample.output)
	a.reasoningOutput.add(sample.reasoningOutput)
}

// Count 包含已保存但指标全部未知的观测。
func (a UsageAccumulator) Count() uint64 { return a.count }

// Total 在读取时才判定溢出，使后续未知值仍能遮蔽同一指标的溢出。
func (a UsageAccumulator) Total() (SampleUsage, error) {
	if a.count == 0 {
		return SampleUsage{}, fmt.Errorf("sample usage collection is empty")
	}
	var result SampleUsage
	for _, field := range [...]struct {
		name string
		sum  metricSum
		out  *UsageMetric
	}{
		{"input_uncached", a.inputUncached, &result.inputUncached},
		{"cache_read", a.cacheRead, &result.cacheRead},
		{"cache_write", a.cacheWrite, &result.cacheWrite},
		{"output", a.output, &result.output},
		{"reasoning_output", a.reasoningOutput, &result.reasoningOutput},
	} {
		switch {
		case field.sum.unknown:
			*field.out = UnknownUsageMetric()
		case field.sum.overflow:
			return SampleUsage{}, fmt.Errorf("aggregate %s: usage metric overflow", field.name)
		case field.sum.known:
			*field.out = KnownUsageMetric(field.sum.value)
		default:
			*field.out = NotApplicableUsageMetric()
		}
	}
	return result, nil
}

// AggregateSampleUsage 按顺序聚合一个非空 sample 集合。
func AggregateSampleUsage(samples []SampleUsage) (SampleUsage, error) {
	var total UsageAccumulator
	for _, sample := range samples {
		if err := sample.Validate(); err != nil {
			return SampleUsage{}, fmt.Errorf("sample usage is invalid: %w", err)
		}
		total.Add(sample)
	}
	return total.Total()
}

// CacheReadRatio 只在全部适用输入指标已知、无溢出且非零时返回比例。
func CacheReadRatio(usage SampleUsage) (float64, bool) {
	if usage.Validate() != nil {
		return 0, false
	}
	read, known := usage.CacheRead().Value()
	if !known {
		return 0, false
	}
	var total uint64
	for _, metric := range []UsageMetric{usage.InputUncached(), usage.CacheRead(), usage.CacheWrite()} {
		if metric.State() == UsageMetricNotApplicable {
			continue
		}
		value, ok := metric.Value()
		if !ok || value > math.MaxUint64-total {
			return 0, false
		}
		total += value
	}
	if total == 0 {
		return 0, false
	}
	return float64(read) / float64(total), true
}
