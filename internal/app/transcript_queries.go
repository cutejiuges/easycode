package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// toolSnapshotLocked 在查询锁内复制仍会随执行进度更新的后置检查。
func (node transcriptNode) toolSnapshotLocked() session.ToolHistoryEntry {
	if node.tool == nil {
		return session.ToolHistoryEntry{}
	}
	entry := *node.tool
	if entry.PostHooks != nil {
		group := entry.PostHooks.Clone()
		entry.PostHooks = &group
	}
	return entry
}

func transcriptListItem(thread domain.ThreadID, node transcriptNode, entry session.ToolHistoryEntry, inline bool) (protocol.TranscriptListItem, error) {
	if node.imported != nil {
		return protocol.NewImportedSummaryTranscriptListItem(), nil
	}
	if node.compaction != nil {
		return protocol.TranscriptListItem{Cursor: node.cursor, Kind: domain.TranscriptCompaction, CompactionID: node.compaction.id, Text: "Conversation compacted", More: true}, nil
	}

	item := protocol.TranscriptListItem{Cursor: node.cursor, Kind: node.item.Kind, Presentation: node.item.Presentation, TurnID: node.item.TurnID, InputID: node.item.InputID, HookSource: node.item.HookSource}
	if item.HookSource != nil {
		source := *item.HookSource
		item.HookSource = &source
	}
	if item.Kind == domain.TranscriptPromptContext || item.Kind == domain.TranscriptAsyncHookContext || item.Kind == domain.TranscriptAgentReport {
		return protocol.NewSavedContextListItem(node.cursor, item.Kind, item.TurnID, item.InputID)
	}
	if node.item.Kind == domain.TranscriptSessionStartContext {
		return protocol.NewSessionStartTranscriptListItem(node.cursor, node.item.SessionStart.Target)
	}
	if node.item.Kind == domain.TranscriptReasoning && node.item.Reasoning != nil {
		body := node.item.Reasoning
		item.Reasoning = &protocol.ReasoningSummaryPayload{Source: body.Source(), Availability: body.Availability(), TotalBytes: body.Len()}
		if body.Availability() == domain.ReasoningReadable {
			page, err := body.ReadRange(0, 512, false)
			if err == nil {
				item.Text = page.Text
				item.More = page.NextOffset < page.TotalBytes
			}
		}
		return item, nil
	}
	if node.tool == nil {
		item.Text = tool.ActivityText(node.item.Text, 512)
		files, err := domain.NewFileSummary(node.item.Files)
		if err != nil {
			return protocol.TranscriptListItem{}, err
		}
		item.Files = files
		item.More = len(item.Text) < len(node.item.Text) || node.item.HasSkill || files.Total() > 0
		return item, nil
	}
	call, _, err := transcriptToolItem(thread, node.cursor, entry, inline)
	return call, err
}

// transcriptToolItem 从相同的生效输入投影摘要和改写标记，不从裁剪后的文本比较。
func transcriptToolItem(thread domain.ThreadID, cursor protocol.TranscriptCursor, entry session.ToolHistoryEntry, inline bool) (protocol.TranscriptListItem, bool, error) {
	item := protocol.TranscriptListItem{Cursor: cursor, Kind: domain.TranscriptCall, TurnID: entry.TurnID}
	rewritten := false
	item.DetailSequence = entry.DetailSequence
	item.ExecutionAdmitted = entry.Admission.Sequence() != 0
	item.Activity = tool.ProjectActivity(entry.Invocation)
	selected := entry.Invocation
	if g := entry.PreHooks; g != nil {
		selected = tool.Invocation{}
		if err := g.Validate(entry.Invocation); err != nil {
			return protocol.TranscriptListItem{}, false, err
		}
		summary, err := tool.ProjectPreActivity(entry.Invocation, g.Plan, g.Finished, g.Started, g.Decision, entry.PreDetailSequence)
		if err != nil {
			return protocol.TranscriptListItem{}, false, err
		}
		item.PreHook = &summary
		if g.Decision != nil {
			selection, err := entry.InputSelection()
			if err != nil {
				return protocol.TranscriptListItem{}, false, err
			}
			if effective, ok := selection.EffectiveInvocation(); ok {
				selected = effective
				item.Activity = tool.ProjectActivity(effective)
				rewritten = !effective.Equal(entry.Invocation)
			}
		}
	}
	if exec, ok := selected.Exec(); inline && ok {
		command := exec.Input().Command()
		item.Command = strings.Clone(tool.ActivityText(command, 4096))
		item.CommandMore = len(item.Command) < len(command)
	}
	if g := entry.PostHooks; g != nil && entry.HasResult {
		if branch, selected := g.SelectedBranch(); selected {
			ref := branch.Hooks[min(len(g.Finished), len(branch.Hooks)-1)]
			summary := protocol.HookActivityPayload{Target: g.Plan.Target(), PlanDigest: g.Plan.Digest, Reference: ref, State: protocol.HookActivityChecking, Code: domain.HookOK}
			if g.Terminal != nil {
				summary.Code = g.Terminal.Code
				switch g.Terminal.Disposition {
				case domain.PostHookCompleted:
					summary.State = protocol.HookActivityCompleted
					for _, f := range g.Finished {
						if f.Result.Code == summary.Code {
							summary.Reference = f.Feedback.Reference
							break
						}
					}
				case domain.PostHookSkipped:
					summary.State = protocol.HookActivitySkipped
				case domain.PostHookCancelled:
					summary.State = protocol.HookActivityState(domain.HookCancel)
				case domain.PostHookUncertain:
					summary.State = protocol.HookActivityState(domain.HookUncertain)
				}
			}
			item.PostHook = &summary
		}
	}
	if entry.HasResult {
		r := entry.LocalResult()
		preview := r.Preview().Text()
		if entry.Finished != nil {
			preview = commandPreview(thread, &entry, false)
		}
		item.Preview = tool.ActivityText(preview, 4096)
		item.PreviewMore = inline && len(item.Preview) < len(preview) && r.Capability() != tool.CapabilityQuestion && r.Capability() != tool.CapabilitySkill
		item.Activity.Status, item.Activity.Code = string(r.Status()), r.Code()
		item.TranscriptResultNotes = transcriptResultNotes(&entry)
		if r.Status() == tool.ResultBackgrounded && r.Capability() == tool.CapabilityAgent {
			item.Agent = agentHistory(thread, &entry)
		}
		switch r.Capability() {
		case tool.CapabilityAgent:
			if receipt := r.AgentResult().Receipt; receipt != nil {
				item.Activity.AgentStats = &receipt.Stats
			}
			item.Activity.Truncated = r.Budget().Reason() == tool.BudgetShortened
		case tool.CapabilityQuestion:
			item.Preview = tool.QuestionResultSummary(r)
		case tool.CapabilitySkill:
			item.Preview = tool.SkillResultSummary(r)
		case tool.CapabilityRead:
			item.Activity.Target = r.ReadMetadata().RelativePath()
		case tool.CapabilityMCP:
			item.MCP = toolOutputSummary(r.MCPMetadata().Saving, 0, thread, entry.Origin.ThreadID)
		case tool.CapabilityGlob, tool.CapabilityGrep:
			item.Search = toolOutputSummary(r.SearchSaving(), 0, thread, entry.Origin.ThreadID)
		case tool.CapabilityExec:
			m := r.ExecMetadata()
			item.Activity.ExitCode, item.Activity.ExitKnown = m.ExitCode()
			item.Activity.ElapsedMillis = m.DurationMillis()
			item.Activity.StdoutBytes = m.Stdout().ObservedBytes()
			item.Activity.StderrBytes = m.Stderr().ObservedBytes()
			item.Activity.Truncated = m.OutputTruncated()
			item.Stdout = toolOutputSummary(m.StdoutSaving(), m.Stdout().ObservedBytes(), thread, entry.Origin.ThreadID)
			item.Stderr = toolOutputSummary(m.StderrSaving(), m.Stderr().ObservedBytes(), thread, entry.Origin.ThreadID)
		}
	}
	return item, rewritten, nil
}

func transcriptResultNotes(entry *session.ToolHistoryEntry) protocol.TranscriptResultNotes {
	if entry.Finished != nil {
		return protocol.TranscriptResultNotes{CommandSequence: entry.Finished.Sequence}
	}
	r := entry.Result
	notes := protocol.TranscriptResultNotes{ModelShortened: r.Budget().Reason() != tool.BudgetPreserved}
	switch r.Capability() {
	case tool.CapabilityRead:
		m := r.ReadMetadata()
		notes.ModelShortened = notes.ModelShortened || m.OutputTruncated() || m.LongLineTruncated()
	case tool.CapabilityExec:
		notes.ModelShortened = notes.ModelShortened || r.ExecMetadata().OutputTruncated()
	case tool.CapabilityGlob:
		m := r.GlobMetadata()
		notes.CoverageIncomplete = m.IncompleteReason() != tool.SearchComplete || m.OmittedMatches() > m.ModelOmittedMatches()
	case tool.CapabilityGrep:
		m := r.GrepMetadata()
		notes.CoverageIncomplete = m.IncompleteReason() != tool.SearchComplete || m.OmittedMatches() > m.ModelOmittedMatches()
	case tool.CapabilityPatch, tool.CapabilityWrite:
		notes.SummaryOnly = true
	}
	return notes
}

func (q *transcriptQueries) ListTranscript(ctx context.Context, query protocol.TranscriptListQuery) (protocol.TranscriptListPage, error) {
	if query.Validate() != nil || query.ThreadID != q.thread {
		return protocol.TranscriptListPage{}, tool.ArtifactReadUnauthorized
	}
	ctx, done, err := q.begin(ctx)
	if err != nil {
		return protocol.TranscriptListPage{}, err
	}
	defer done()
	q.mu.Lock()
	at, end := q.nodes.at, q.nodes.len()
	if query.Mode == protocol.TranscriptMain {
		at = func(index int) *transcriptNode { return q.nodes.at(*q.mainNodes.at(index)) }
		end = q.mainNodes.len()
	}
	if query.Through > 0 {
		end = sort.Search(end, func(i int) bool { return at(i).cursor.Sequence > query.Through })
	}
	lower := 0
	if query.Agent != "" {
		id, _ := tool.ParseInvocationID(query.Agent)
		entry := q.tools[id]
		if entry == nil || entry.Origin.ThreadID != q.thread || entry.Result.Capability() != tool.CapabilityAgent || entry.Result.Status() != tool.ResultBackgrounded {
			q.mu.Unlock()
			return protocol.TranscriptListPage{}, tool.ArtifactReadUnavailable
		}
		cursor := q.toolCursorLocked(entry)
		end = sort.Search(end, func(i int) bool { return cursor.Before(at(i).cursor) })
		if !cursor.Valid() || end == 0 || at(end-1).cursor != cursor {
			q.mu.Unlock()
			return protocol.TranscriptListPage{}, tool.ArtifactReadUnavailable
		}
	}
	if query.FromStart {
		end = min(end, int(query.Limit))
	} else if query.Newer && query.Before.Valid() {
		lower = sort.Search(end, func(i int) bool { return query.Before.Before(at(i).cursor) })
		end = min(end, lower+int(query.Limit))
	} else if query.Before.Valid() {
		end = sort.Search(end, func(i int) bool { return !at(i).cursor.Before(query.Before) })
	}
	lower = max(lower, end-int(query.Limit))
	type selectedNode struct {
		node  transcriptNode
		entry session.ToolHistoryEntry
		stop  *session.ReplayedStop
	}
	selected := make([]selectedNode, 0, query.Limit)
	for i := end - 1; i >= lower && len(selected) < int(query.Limit); i-- {
		node := *at(i)
		selected = append(selected, selectedNode{node, node.toolSnapshotLocked(), q.stopForNodeLocked(node)})
	}
	q.mu.Unlock()
	items := make([]protocol.TranscriptListItem, len(selected))
	for i, value := range selected {
		item, err := transcriptListItem(q.thread, value.node, value.entry, query.Mode == protocol.TranscriptMain)
		if err != nil {
			return protocol.TranscriptListPage{}, err
		}
		if query.Mode == protocol.TranscriptMain {
			if p := value.node.thinking; p != nil {
				page, err := p.body.ReadRange(0, 4096, false)
				if err != nil {
					return protocol.TranscriptListPage{}, err
				}
				item.Thinking = &protocol.TranscriptThinking{Cursor: p.cursor, Source: p.body.Source(), Text: page.Text, More: p.more || page.NextOffset < page.TotalBytes}
			}
			if item.Kind == domain.TranscriptAssistant || item.Kind == domain.TranscriptUser {
				item.TextBytes = uint64(len(value.node.item.Text))
			}
			if (item.Kind == domain.TranscriptAssistant || item.Kind == domain.TranscriptCall || item.Kind == domain.TranscriptNotRun) && item.TurnID == value.node.prompt.TurnID {
				item.Prompt = value.node.prompt
			}
		}
		items[i] = item
		if value.stop != nil {
			summary := stopSummary(*value.stop)
			items[i].StopHook = &summary
			items[i].DetailSequence = summary.DetailSequence
		}
	}
	if err := ctx.Err(); err != nil {
		return protocol.TranscriptListPage{}, err
	}
	page := protocol.TranscriptListPage{Items: items}
	if lower > 0 && len(items) != 0 {
		page.NextBefore = items[len(items)-1].Cursor
	}
	return protocol.NewTranscriptListPage(page)
}

func (q *transcriptQueries) ReadTranscriptBody(ctx context.Context, query protocol.TranscriptBodyQuery) (protocol.TranscriptBodyPage, error) {
	if query.Validate() != nil || query.ThreadID != q.thread {
		return protocol.TranscriptBodyPage{}, tool.ArtifactReadUnauthorized
	}
	ctx, done, err := q.begin(ctx)
	if err != nil {
		return protocol.TranscriptBodyPage{}, err
	}
	defer done()
	q.mu.Lock()
	index := sort.Search(q.nodes.len(), func(i int) bool { return !q.nodes.at(i).cursor.Before(query.Cursor) })
	if index == q.nodes.len() || q.nodes.at(index).cursor != query.Cursor {
		q.mu.Unlock()
		return protocol.TranscriptBodyPage{}, tool.ArtifactReadUnavailable
	}
	node := *q.nodes.at(index)
	stop := q.stopForNodeLocked(node)
	entry := node.toolSnapshotLocked()
	q.mu.Unlock()
	if query.Source == protocol.TranscriptPreHooks && (entry.PreHooks == nil || query.DetailSequence != entry.PreDetailSequence) {
		return protocol.TranscriptBodyPage{}, protocol.TranscriptChanged
	}
	if query.Source == protocol.TranscriptPostHooks && query.DetailSequence != entry.DetailSequence {
		return protocol.TranscriptBodyPage{}, protocol.TranscriptChanged
	}
	if err := ctx.Err(); err != nil {
		return protocol.TranscriptBodyPage{}, err
	}
	if query.Source == protocol.TranscriptStopHooks {
		if stop == nil || query.StopHook.Target != stop.Plan.Target() || query.StopHook.PlanDigest != stop.Plan.Digest() || query.DetailSequence != stop.DetailSequence {
			return protocol.TranscriptBodyPage{}, protocol.TranscriptChanged
		}
	}
	if node.item.Kind == domain.TranscriptReasoning && query.Source != protocol.TranscriptStopHooks {
		if query.Source != protocol.TranscriptText {
			return protocol.TranscriptBodyPage{}, tool.ArtifactReadInvalidRange
		}
		if node.item.Reasoning == nil || node.item.Reasoning.Availability() != domain.ReasoningReadable {
			return protocol.TranscriptBodyPage{}, tool.ArtifactReadUnavailable
		}
		page, err := node.item.Reasoning.ReadRange(query.Offset, query.Limit, query.Backward)
		if err != nil {
			return protocol.TranscriptBodyPage{}, tool.ArtifactReadInvalidRange
		}
		return protocol.NewTranscriptBodyPage(protocol.TranscriptBodyPage{Offset: page.Offset, NextOffset: page.NextOffset, TotalBytes: page.TotalBytes, Text: page.Text})
	}
	var notes protocol.TranscriptResultNotes
	text := ""
	if query.Source == protocol.TranscriptStopHooks {
		text = stopDetail(*stop)
	} else if query.Source == protocol.TranscriptMainUserText {
		if node.item.Kind != domain.TranscriptUser {
			return protocol.TranscriptBodyPage{}, tool.ArtifactReadInvalidRange
		}
		text = node.item.Text
	} else if node.tool == nil {
		if query.Source != protocol.TranscriptText {
			return protocol.TranscriptBodyPage{}, tool.ArtifactReadInvalidRange
		}
		text = node.item.Text
		if node.item.HasSkill {
			text += "\n\n--- Skill attachment ---\n" + node.item.Skill.Content
		}
		for _, file := range node.item.Files.Items() {
			text += fmt.Sprintf("\n\n--- File attachment: %s ---\nSource lines: %d; included: %d-%d; truncated: %t; partial last line: %t\n", file.Reference().String(), file.TotalLines(), file.ActualStartLine(), file.ActualEndLine(), file.Truncated(), file.EndsMidLine()) + file.Content()
		}
		if node.imported != nil {
			text = node.imported.Text()
		} else if node.compaction != nil {
			text = node.compaction.summary.Text()
		}
	} else {
		switch query.Source {
		case protocol.TranscriptInput:
			if query.OriginalInput != (entry.PreHooks != nil) {
				return protocol.TranscriptBodyPage{}, protocol.TranscriptChanged
			}
			if query.OriginalInput {
				input, err := tool.HookInputForInvocation(entry.Invocation)
				if err != nil {
					return protocol.TranscriptBodyPage{}, err
				}
				encoded, err := input.MarshalJSON()
				if err != nil {
					return protocol.TranscriptBodyPage{}, err
				}
				text = "Original request O\n" + string(encoded)
			} else if v, ok := entry.Invocation.MCP(); ok {
				text = string(v.Input().Arguments())
			} else if question, ok := entry.Invocation.Question(); ok {
				text = tool.QuestionInputText(question.Input())
			} else if agent, ok := entry.Invocation.Agent(); ok {
				text = agent.Prompt
			} else if task, ok := entry.Invocation.Task(); ok {
				var err error
				text, err = tool.TaskInputText(task.Input())
				if err != nil {
					return protocol.TranscriptBodyPage{}, err
				}
			} else if invocation, ok := entry.Invocation.Exec(); ok {
				text = invocation.Input().Command()
			} else {
				activity := tool.ProjectActivity(entry.Invocation)
				text = string(activity.Tool) + ": " + activity.Summary
			}
		case protocol.TranscriptResult:
			if !entry.HasResult {
				return protocol.TranscriptBodyPage{}, tool.ArtifactReadUnavailable
			}
			notes = transcriptResultNotes(&entry)
			if entry.Result.Capability() == tool.CapabilityAgent && entry.Result.Status() == tool.ResultBackgrounded {
				notes.Agent = agentHistory(q.thread, &entry)
			}
			if query.DetailSequence != notes.ResultSequence() {
				return protocol.TranscriptBodyPage{}, protocol.TranscriptChanged
			}
			text = entry.Result.Preview().Text()
			if entry.Result.Status() == tool.ResultBackgrounded {
				if a := notes.Agent; a != nil {
					text = "Handoff receipt · " + domain.AgentReference(a.Started) + "\n" + text
					if s := entry.Settlement; s != nil {
						text += "\n\nAgent result · " + a.Status
						if a.Code != "" {
							text += " · " + a.Code
						}
						if a.Truncated {
							text += " · truncated"
						}
						text += "\n" + s.Outcome.Preview
					}
				} else {
					text = "Background receipt (sent to model)\n" + text
				}
				if entry.Finished != nil {
					text += "\n\nCommand result (local only)\n" + commandPreview(q.thread, &entry, true)
				}
			}
			if question, ok := entry.Invocation.Question(); ok {
				text = tool.QuestionResultText(question.Input(), entry.Result)
			}
			if entry.Result.Capability() == tool.CapabilityTaskProgress {
				var err error
				text, err = tool.TaskResultText(entry.Result)
				if err != nil {
					return protocol.TranscriptBodyPage{}, err
				}
			}
			for _, h := range entry.Hooks {
				if h.Result.Identity.Event != domain.HookPreToolUse {
					continue
				}
				text += fmt.Sprintf("\n\nCheck %s:%s · %s (%s) · timeout %ds · stdout %d bytes · stderr %d bytes", h.Reference.SourceID(), h.Reference.ID, h.Result.Status, h.Result.Code, h.Reference.TimeoutSeconds, h.Result.StdoutBytes, h.Result.StderrBytes)
				if h.Reference.Feedback != domain.HookFeedbackModel {
					text += "\nDetailed hook output was not recorded."
				}
			}
			if entry.Result.PreFeedbackBytes() > 0 {
				text += "\n\nSee PreToolUse details for saved model feedback and the input each check reviewed."
			}
		case protocol.TranscriptPreHooks:
			var err error
			text, err = preHookDetail(entry)
			if err != nil {
				return protocol.TranscriptBodyPage{}, err
			}
		case protocol.TranscriptPostHooks:
			if entry.PostHooks == nil {
				return protocol.TranscriptBodyPage{}, tool.ArtifactReadUnavailable
			}
			g := entry.PostHooks
			branch, selected := g.SelectedBranch()
			text = "Post-tool checks · plan saved"
			if selected {
				text = string(branch.Event) + " checks · feedback delivery: " + string(branch.Delivery)
			}
			for _, f := range g.Finished {
				text += fmt.Sprintf("\n\nCheck %s:%s · %s (%s) · stdout %d bytes · stderr %d bytes", f.Feedback.Reference.Source, f.Feedback.Reference.ID, f.Result.Status, f.Result.Code, f.Result.StdoutBytes, f.Result.StderrBytes)
			}
			if g.Started != nil {
				text += "\n\nCheck in progress"
			}
			if g.Terminal != nil {
				text += fmt.Sprintf("\n\nPost-tool %s: %s (%s) · processed %d/%d", g.Terminal.Route, g.Terminal.Disposition, g.Terminal.Code, g.Terminal.Processed, len(branch.Hooks))
			}
			feedback, err := tool.RenderPostFeedback(g.Feedback())
			if err != nil {
				return protocol.TranscriptBodyPage{}, err
			}
			text += feedback
		default:
			return protocol.TranscriptBodyPage{}, tool.ArtifactReadInvalidRange
		}
	}
	if query.Offset > uint64(len(text)) || (query.Offset < uint64(len(text)) && !utf8.RuneStart(text[query.Offset])) {
		return protocol.TranscriptBodyPage{}, tool.ArtifactReadInvalidRange
	}
	start := query.Offset
	end := min(uint64(len(text)), start+uint64(query.Limit))
	if query.Backward {
		end = start
		start -= min(start, uint64(query.Limit))
		for start < end && !utf8.RuneStart(text[start]) {
			start++
		}
	}
	for end > start && end < uint64(len(text)) && !utf8.RuneStart(text[end]) {
		end--
	}
	// 主线优先在附近的自然行或字素边界分段，保留查询指定的接缝一侧。
	if query.Limit == 64<<10 && (query.Source == protocol.TranscriptMainUserText || query.Source == protocol.TranscriptText && node.item.Kind == domain.TranscriptAssistant) {
		if query.Backward && start > 0 {
			start = textBoundary(text, start, true)
		} else if !query.Backward && end < uint64(len(text)) {
			end = textBoundary(text, end, false)
		}
	}
	if end == start && end < uint64(len(text)) {
		return protocol.TranscriptBodyPage{}, tool.ArtifactReadInvalidRange
	}
	detailSequence := notes.ResultSequence()
	if query.Source == protocol.TranscriptPostHooks {
		detailSequence = entry.DetailSequence
	}
	if query.Source == protocol.TranscriptPreHooks {
		detailSequence = entry.PreDetailSequence
	}
	if query.Source == protocol.TranscriptStopHooks {
		detailSequence = stop.DetailSequence
	}
	return protocol.NewTranscriptBodyPage(protocol.TranscriptBodyPage{
		TranscriptResultNotes: notes, DetailSequence: detailSequence,
		Offset: start, NextOffset: end, TotalBytes: uint64(len(text)), Text: strings.Clone(text[start:end]),
	})
}

// 只观察接缝附近。超过窗口的组合序列仍从已确认的 UTF-8 边界继续。
func textBoundary(text string, cut uint64, backward bool) uint64 {
	left, right := max(0, int(cut)-1024), min(len(text), int(cut)+1024)
	for !utf8.RuneStart(text[left]) {
		left++
	}
	for right < len(text) && !utf8.RuneStart(text[right]) {
		right--
	}
	if backward {
		if i := strings.IndexByte(text[cut:right], '\n'); i >= 0 && text[cut-1] != '\n' {
			return cut + uint64(i+1)
		}
	} else if i := strings.LastIndexByte(text[left:cut], '\n'); i >= 0 {
		return uint64(left + i + 1)
	}
	rest, state := text[left:right], -1
	for rest != "" {
		start := uint64(right - len(rest))
		_, rest, _, state = uniseg.FirstGraphemeClusterInString(rest, state)
		end := uint64(right - len(rest))
		if start == cut || end == cut {
			return cut
		}
		if start < cut && end > cut {
			if backward && end < uint64(right) {
				return end
			}
			if !backward && start > uint64(left) {
				return start
			}
			break
		}
	}
	return cut
}
