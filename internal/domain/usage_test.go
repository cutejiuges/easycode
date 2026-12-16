package domain

import (
	"math"
	"testing"
)

func TestAggregateSampleUsageUnknownDominatesOverflowRegardlessOfOrder(t *testing.T) {
	t.Parallel()
	maximum := mustSampleUsage(t,
		KnownUsageMetric(math.MaxUint64), NotApplicableUsageMetric(), NotApplicableUsageMetric(),
		NotApplicableUsageMetric(), NotApplicableUsageMetric(),
	)
	one := mustSampleUsage(t,
		KnownUsageMetric(1), NotApplicableUsageMetric(), NotApplicableUsageMetric(),
		NotApplicableUsageMetric(), NotApplicableUsageMetric(),
	)
	unknown := mustSampleUsage(t,
		UnknownUsageMetric(), NotApplicableUsageMetric(), NotApplicableUsageMetric(),
		NotApplicableUsageMetric(), NotApplicableUsageMetric(),
	)
	aggregated, err := AggregateSampleUsage([]SampleUsage{maximum, one, unknown})
	if err != nil {
		t.Fatal(err)
	}
	assertUsageMetric(t, aggregated.InputUncached(), UsageMetricUnknown, 0, false)
	assertUsageMetric(t, aggregated.CacheWrite(), UsageMetricNotApplicable, 0, false)
	var thread ThreadUsage
	thread.Samples.Add(maximum)
	thread.Samples.Add(one)
	thread.Compactions.Add(one)
	if _, err := thread.Samples.Total(); err == nil || thread.Samples.Count() != 2 {
		t.Fatal("overflow lost its observation count or produced a total")
	}
	if got, err := thread.Compactions.Total(); err != nil || got != one {
		t.Fatal("overflow affected a separate group")
	}
	thread.Samples.Add(unknown)
	if got, err := thread.Samples.Total(); err != nil || got != aggregated {
		t.Fatal("incremental aggregate did not recover after unknown")
	}
}

func TestCacheReadRatioOfRecordedUsage(t *testing.T) {
	k, missing := KnownUsageMetric, UnknownUsageMetric()
	first := mustSampleUsage(t, k(20), k(80), k(0), k(50), k(12))
	second := mustSampleUsage(t, k(810), k(90), k(0), k(30), missing)
	total, err := AggregateSampleUsage([]SampleUsage{first, second})
	if ratio, ok := CacheReadRatio(total); err != nil || !ok || ratio != 0.17 || total.Output() != k(80) || total.ReasoningOutput() != missing {
		t.Fatal("weighted ratio or output accounting changed")
	}
	for _, test := range []struct {
		input, read, write UsageMetric
		ratio              float64
		known              bool
	}{
		{k(1200), k(3800), missing, 0, false},
		{k(1200), k(3800), k(0), 0.76, true},
		{k(20), k(60), k(20), 0.60, true},
		{k(0), k(0), k(0), 0, false},
		{k(math.MaxUint64), k(1), k(0), 0, false},
	} {
		usage := mustSampleUsage(t, test.input, test.read, test.write, missing, missing)
		if ratio, ok := CacheReadRatio(usage); ok != test.known || ratio != test.ratio {
			t.Fatalf("cache read ratio = %v, known = %v for %+v", ratio, ok, test)
		}
	}
}

func mustSampleUsage(t *testing.T, metrics ...UsageMetric) SampleUsage {
	t.Helper()
	usage, err := NewSampleUsage(metrics[0], metrics[1], metrics[2], metrics[3], metrics[4])
	if err != nil {
		t.Fatal(err)
	}
	return usage
}

func assertUsageMetric(t *testing.T, metric UsageMetric, state UsageMetricState, value uint64, hasValue bool) {
	t.Helper()
	got, ok := metric.Value()
	if metric.State() != state || got != value || ok != hasValue {
		t.Fatalf("metric = state %q value %d ok %t, want state %q value %d ok %t", metric.State(), got, ok, state, value, hasValue)
	}
}
