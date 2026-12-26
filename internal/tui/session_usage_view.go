package tui

import (
	"fmt"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"github.com/charmbracelet/x/ansi"
)

func statusMetric(metric protocol.UsageMetricPayload) string {
	if metric.Value != nil {
		return statusNumber(*metric.Value)
	}
	if metric.State == domain.UsageMetricNotApplicable {
		return "n/a"
	}
	return string(metric.State)
}

// usageColumn 的顺序与指标名称一致，横排和纵排使用同一组已格式化值。
type usageColumn [8]string

func usageValues(name string, group protocol.StatusUsageGroup) usageColumn {
	count := statusNumber(group.Count)
	if group.State == protocol.StatusUsageEmpty {
		return usageColumn{name, count, "-", "-", "-", "-", "-", "-"}
	}
	if group.State == protocol.StatusUsageOverflow {
		return usageColumn{name, count, "overflow", "overflow", "overflow", "overflow", "overflow", "unavailable"}
	}
	u := group.Usage
	ratio := "unavailable"
	if sample, err := u.Domain(); err == nil {
		if read, ok := domain.CacheReadRatio(sample); ok {
			ratio = fmt.Sprintf("%.1f%%", read*100)
		}
	}
	return usageColumn{
		name, count, statusMetric(u.InputUncached), statusMetric(u.CacheRead), statusMetric(u.CacheWrite),
		statusMetric(u.Output), statusMetric(u.ReasoningOutput), ratio,
	}
}

func threadUsageLines(usage protocol.ThreadUsagePayload, width int) []string {
	lines := []string{"This thread only · Excludes parent history", "Recorded tokens · Includes saved samples from failed turns", ""}
	labels := usageColumn{"", "Count", "Uncached input", "Cache read", "Cache write", "Output", "  Reasoning (included)", "Cache read ratio"}
	groups := [...]usageColumn{
		usageValues("Samples", usage.Samples),
		usageValues("Compacted", usage.Compactions),
		usageValues("Failed compact", usage.FailedCompactions),
		usageValues("Fork summaries", usage.ForkSummaries),
	}
	columns := append([]usageColumn{labels}, groups[:]...)
	sizes := make([]int, len(columns))
	required := 2 * len(groups)
	for i, column := range columns {
		for _, cell := range column {
			sizes[i] = max(sizes[i], ansi.StringWidth(cell))
		}
		required += sizes[i]
	}
	if required <= width {
		for row, label := range labels {
			var line strings.Builder
			fmt.Fprintf(&line, "%-*s", sizes[0], label)
			for i, column := range groups {
				fmt.Fprintf(&line, "  %*s", sizes[i+1], column[row])
			}
			lines = append(lines, line.String())
		}
		lines = append(lines, "")
	} else {
		for _, column := range groups {
			lines = append(lines, column[0])
			for row := 1; row < len(labels); row++ {
				gap := max(1, min(width, 44)-ansi.StringWidth(labels[row])-ansi.StringWidth(column[row]))
				lines = append(lines, labels[row]+strings.Repeat(" ", gap)+column[row])
			}
			lines = append(lines, "")
		}
	}
	lines = append(lines, "Failed compactions without usage    "+statusNumber(usage.UnavailableCompactions))
	lines = append(lines, "Fork summaries without usage    "+statusNumber(usage.UnavailableForkSummaries),
		"Generating a summary does not create a branch. Missing usage does not rule out charges.")
	if usage.ForkSummaries.State == protocol.StatusUsageEmpty || usage.Samples.State == protocol.StatusUsageEmpty || usage.Compactions.State == protocol.StatusUsageEmpty || usage.FailedCompactions.State == protocol.StatusUsageEmpty {
		lines = append(lines, "-  No observations")
	}
	return lines
}
