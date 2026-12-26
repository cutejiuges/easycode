package tui

import (
	"fmt"
	"strings"

	"easycode/internal/protocol"
	"github.com/charmbracelet/x/ansi"
)

func (p modelPicker) summaryPage() bool {
	return p.page == modelSummaryCost || p.page == modelSummaryReview
}

func (p *modelPicker) clearSummary() {
	p.review = SummaryReview{}
	p.summaryLines, p.lineWidth = nil, 0
}

// acceptSummaryPage 核对已选择的两端，只有实际生成步骤能把计费页推进到新的审阅页。
func (m *StartupModel) acceptSummaryPage(result PickerResult) bool {
	p := &m.models
	s, review := result.Selection, result.Summary
	original := s
	original.SourceSeq, original.TargetThread = 0, ""
	if !s.MaySummarize || original != p.selection {
		return false
	}
	generated := result.Request.Operation == PickerGenerateSummary
	if generated != review.Generated {
		return false
	}
	if review.Text.Text() == "" {
		return !generated && !review.Supplement && s.SourceSeq == 0 && s.TargetThread == ""
	}
	if !s.TargetThread.Valid() || s.TargetThread == m.request.Source || s.SourceSeq == 0 || generated && review.Supplement {
		return false
	}
	p.page, p.review, p.lineWidth = modelSummaryReview, review, 0
	p.selection = s
	m.layoutSummary()
	return true
}

func (s ModelSelection) summaryEndpoints(c PickerConfig) (string, string) {
	from := fmt.Sprintf("From  %s  %s / %s / %s  %s", c.Profile, c.Family, c.Wire, protocol.StatusModelIdentity(c.Model), s.SourceOrigin)
	to := fmt.Sprintf("To    %s  %s / %s / %s  %s", s.Target.Name, s.Target.Provider, s.Wire, s.Target.Model, s.Origin)
	return from, to
}

// layoutSummary 一次排好完整的披露页。硬换行以竖线标出，折行使用不同前缀。
// 按同一宽度翻页或选择按钮时不再扫描原文。
func (m *StartupModel) layoutSummary() {
	p := &m.models
	if !p.summaryPage() || p.lineWidth == m.width {
		return
	}
	s, c := p.selection, m.config
	from, to := s.summaryEndpoints(c)
	lines := []string{
		"Generate a summary on " + c.Profile + "?", from, to, "",
		"Approved checks may run. A request to " + c.Profile + " may incur charges.",
		"Your current conversation stays intact. Cancelling later cannot undo charges or completed checks.",
		"Nothing goes to " + s.Target.Name + " yet. Review the summary before deciding whether to save it.",
	}
	if p.page == modelSummaryReview {
		origin := "Reusing the latest saved summary. No new request."
		if p.review.Generated {
			origin = "Generated on " + c.Profile + ". Recorded usage stays there even if you cancel."
		}
		lines = []string{"Review summary", from, fmt.Sprintf("Source thread  %s  through seq %d", m.request.Source, s.SourceSeq),
			to, "New branch     " + string(s.TargetThread), s.Target.settings(), origin,
			"The API prefix cannot distinguish accounts. The summary may repeat code and sensitive information.",
			"Only the text below will be saved as a history reference. It grants no permissions and makes no new request.",
			"Original messages, private reasoning, tools, attachments, hook context, task state, approvals, cache and usage stay behind.",
			"Default mode uses the target settings and this workspace's project instructions, tools and extensions.",
			"Your next input may send this summary and new context to " + s.Target.Name + ".",
			"Approval saves one independent branch. You can resume it even if you cancel entry."}
		if s.Target.Window == "not configured" {
			lines = append(lines, "Target capacity is unknown.")
		}
		if p.review.Supplement {
			lines = append(lines, "The extra context added after compaction stays on the source.")
		}
		lines = append(lines, "", "Summary · | new line · : wrapped line")
	}
	width := max(1, m.width)
	body := wrapPicker(ansi.Wordwrap(strings.Join(lines, "\n"), width, ""), width)
	if p.page == modelSummaryReview && width >= 14 {
		raw, _ := reviewText(p.review.Text.Text(), width-2)
		for line := range strings.SplitSeq(raw, "\n") {
			prefix := "| "
			for _, part := range wrapPicker(line, width-2) {
				body = append(body, prefix+part)
				prefix = ": "
			}
		}
		body = append(body, wrapPicker("End of summary", width)...)
	}
	p.lineWidth, p.summaryLines = m.width, body
}

func (m StartupModel) summaryDialog() modelDialog {
	action := "Generate summary"
	if m.models.page == modelSummaryReview {
		action = "Authorize and create branch"
	}
	return layoutModelDialog(m.models.summaryLines, []string{"Cancel", action}, m.width, m.height)
}
