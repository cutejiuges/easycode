package tui

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type contextSession interface {
	QueryContext(context.Context, protocol.RequestID) (protocol.CommandResult, error)
	CompactContext(context.Context, string) (protocol.CommandResult, error)
	CancelCompaction(context.Context, domain.CompactionID) (protocol.CommandResult, error)
}

type localContextCommand struct {
	kind         protocol.CommandKind
	instructions string
}

type compactionCancelFailedMsg struct {
	id      domain.CompactionID
	summary string
}

// parseContextCommand 只处理已识别的上下文命令及其参数。
func parseContextCommand(word, remainder string) (localContextCommand, error) {
	remainder = strings.TrimSpace(remainder)
	switch word {
	case "/cache":
		if remainder != "" {
			return localContextCommand{}, fmt.Errorf("/cache does not accept arguments")
		}
		return localContextCommand{kind: protocol.CommandQueryCache}, nil
	case "/context":
		if remainder != "" {
			return localContextCommand{}, fmt.Errorf("/context does not accept arguments")
		}
		return localContextCommand{kind: protocol.CommandQueryContext}, nil
	case "/compact":
		if !utf8.ValidString(remainder) || len(remainder) > domain.MaxCompactionInstructionsBytes {
			return localContextCommand{}, fmt.Errorf("compaction instructions require valid UTF-8 and at most %d bytes", domain.MaxCompactionInstructionsBytes)
		}
		return localContextCommand{kind: protocol.CommandCompactContext, instructions: remainder}, nil
	default:
		return localContextCommand{}, fmt.Errorf("unknown context command")
	}
}

func (model Model) submitContextCommand(command localContextCommand) (tea.Model, tea.Cmd) {
	model.queue.submissionGeneration++
	var cmd tea.Cmd
	if command.kind == protocol.CommandQueryCache {
		target, ok := model.session.(cacheSession)
		if !ok {
			model.errorSummary = "invalid_command: cache control is unavailable"
			return model, nil
		}
		cmd = model.startPanelQuery(command.kind, target.QueryCache)
	} else {
		target, ok := model.session.(contextSession)
		if !ok {
			model.errorSummary = "invalid_command: context control is unavailable"
			return model, nil
		}
		if command.kind == protocol.CommandQueryContext {
			cmd = model.startPanelQuery(command.kind, target.QueryContext)
		} else {
			model.panelQuery.clear()
			handle := &operationHandle{}
			model.queue.pendingCancel = handle.revoke
			generation := model.queue.submissionGeneration
			cmd = model.operation(handle, func(ctx context.Context) tea.Msg {
				if _, err := target.CompactContext(ctx, command.instructions); err != nil {
					return submissionFailedMsg{kind: command.kind, generation: generation, err: err}
				}
				return nil
			}, submissionFailedMsg{kind: command.kind, generation: generation, err: context.Canceled})
		}
	}
	snapshot := model.editor.composer
	model.queue.pending = &snapshot
	model.queue.pendingContext = command.kind
	model.state = stateSubmitting
	model.errorSummary = ""
	return model, cmd
}

func (model Model) cancelActiveCompaction() tea.Cmd {
	if model.compaction.scope.Trigger == domain.CompactionAuto {
		return model.interrupt(model.compaction.scope.TurnID)
	}
	id := model.activeCompactionID
	refused := compactionCancelFailedMsg{id, "session_failed: compaction cancellation unavailable"}
	target, ok := model.session.(contextSession)
	if !ok {
		return func() tea.Msg { return refused }
	}
	return model.operation(model.compaction.stop, func(ctx context.Context) tea.Msg {
		result, err := target.CancelCompaction(ctx, id)
		if err != nil {
			return compactionCancelFailedMsg{id, safeErrorSummary(err)}
		}
		if summary, rejected := result.Error(); rejected {
			return compactionCancelFailedMsg{id, string(summary.Code()) + ": " + summary.Message()}
		}
		return nil
	}, refused)
}

func (model Model) projectContextResult(result protocol.CommandResult) (tea.Model, tea.Cmd, bool) {
	if result.CommandKind() == protocol.CommandCancelCompaction {
		return model, nil, false
	}
	if (result.CommandKind() == protocol.CommandQueryCache || result.CommandKind() == protocol.CommandQueryContext) && result.RequestID() != model.panelQuery.id {
		return model, nil, false
	}
	if model.queue.pending == nil || model.queue.pendingContext != result.CommandKind() {
		return model, nil, false
	}
	if result.Status() == protocol.CommandStatusAccepted {
		if result.CommandKind() != protocol.CommandQueryCache {
			model.editor.composer.history.add(model.queue.pending.text)
		}
		model.editor.composer.clear()
		if result.CommandKind() == protocol.CommandCompactContext {
			model.planReview.clearOffer()
			model.prepareCompaction(result.CompactionID(), domain.ManualCompactionScope())
		}
	} else {
		model.restoreComposer(*model.queue.pending)
		summary, _ := result.Error()
		model.errorSummary = string(summary.Code()) + ": " + summary.Message()
	}
	if model.queue.pendingContext != protocol.CommandCompactContext {
		if result.Status() == protocol.CommandStatusAccepted {
			model.panelQuery.accepted = true
		} else {
			model.panelQuery.clear()
		}
	}
	model.queue.pendingCancel = nil
	model.queue.pending = nil
	model.queue.pendingContext = ""
	model.refreshState()
	if result.CommandKind() == protocol.CommandCompactContext && model.interruptNext && model.activeCompactionID.Valid() {
		model.interruptNext = false
		next, cmd := model.requestCompactionCancellation()
		return next, cmd, true
	}
	model.interruptNext = false
	return model, nil, true
}

func (model Model) projectContextEvent(event protocol.Event) (tea.Model, tea.Cmd) {
	switch event.Kind {
	case protocol.EventContextSnapshot:
		payload, err := protocol.DecodeContextSnapshot(event)
		if err != nil {
			model.errorSummary = "stream_protocol_error: invalid context snapshot"
			return model, nil
		}
		if !model.effort.recordSelection(payload.Effort) {
			return model, nil
		}
		model.inspection.close()
		model.inspection.contextPanel = &payload
	case protocol.EventCompactionStarted:
		payload, err := protocol.DecodeCompactionStarted(event)
		if err != nil {
			model.errorSummary = "stream_protocol_error: invalid compaction start"
			return model, nil
		}
		if model.activeCompactionID == "" && model.freshAutomaticCompaction(payload.Scope) {
			model.prepareCompaction(event.CompactionID, payload.Scope)
			model.lastAutomaticCompaction = payload.Scope
		}
		if !model.currentCompaction(event, payload.Scope) || model.compaction.sessionID.Valid() {
			return model, nil
		}
		model.effort.operationGeneration++
		model.compaction.sessionID, model.compaction.threadID = event.SessionID, event.ThreadID
	case protocol.EventCompactionCompleted:
		if event.CompactionID != model.activeCompactionID {
			return model, nil
		}
		payload, err := protocol.DecodeCompactionCompleted(event)
		if err != nil {
			model.errorSummary = "stream_protocol_error: invalid compaction completion"
			return model, nil
		}
		if !model.currentCompaction(event, payload.Scope) || !model.compaction.sessionID.Valid() {
			return model, nil
		}
		if model.compaction.post.CheckpointSequence != 0 && (payload.ContextRevision != model.compaction.post.Revision || model.compaction.postResult == "") {
			return model, nil
		}
		sessionStart := model.compaction.sessionStart
		if sessionStart.present() && (sessionStart.pending() || payload.ContextRevision != sessionStart.payload.Target.CheckpointRevision) {
			return model, nil
		}
		model.effort.operationGeneration++
		model.compactionStatus = fmt.Sprintf("Conversation compacted · estimated %s → %s tokens", formatContextEstimate(payload.Before), formatContextEstimate(payload.After))
		if model.compaction.postResult != "" {
			model.compactionStatus += " · " + model.compaction.postResult
		}
		if sessionStart.present() {
			model.compactionStatus += " · " + sessionStart.status()
		}
		model.compactionStatus += " · Ctrl+O for history"
		model.clearCompaction()
		model.refreshState()
		if model.history.browser.queries != nil {
			return model.replaceMain(0)
		}
	case protocol.EventCompactionFailed:
		payload, err := protocol.DecodeCompactionFailed(event)
		if err != nil {
			model.errorSummary = "stream_protocol_error: invalid compaction failure"
			return model, nil
		}
		if model.compaction.post.CheckpointSequence != 0 || model.compaction.sessionStart.present() {
			return model, nil
		}
		if !model.currentCompaction(event, payload.Scope) {
			if model.activeCompactionID != "" || payload.Durable || !model.freshAutomaticCompaction(payload.Scope) {
				return model, nil
			}
			model.lastAutomaticCompaction = payload.Scope
		}
		model.effort.operationGeneration++
		model.compactionStatus = "Compaction failed: " + string(payload.Code)
		model.clearCompaction()
	}
	model.refreshState()
	return model, nil
}

func formatContextEstimate(value protocol.ContextEstimatePayload) string {
	if value.Tokens == nil {
		return "unknown"
	}
	return fmt.Sprintf("%d", *value.Tokens)
}

func (model inspectionView) contextPanelLines(screenWidth int) []string {
	payload := model.contextPanel
	if payload == nil {
		return nil
	}
	lines := []string{"Context · committed snapshot", fmt.Sprintf("Model: %s · revision %d · %s", safeComposerText(payload.Model), payload.Revision, payload.Activity), ""}
	lines = append(lines, model.inferenceLines()...)
	lines = append(lines, effortSummary(payload.Effort)...)
	lines = append(lines, fmt.Sprintf("Selection revision: %d", payload.Effort.SelectionRevision))
	if payload.Effort.Active != nil {
		lines = append(lines, fmt.Sprintf("Captured revision: %d", payload.Effort.Active.SelectionRevision()))
	}
	allowed := make([]string, len(payload.Effort.AllowedLevels))
	for i, level := range payload.Effort.AllowedLevels {
		allowed[i] = string(level)
	}
	lines = append(lines, "Locally allowed levels: "+strings.Join(allowed, " "), "Captured configuration; transmission not implied")
	lines = append(lines, "")
	for _, source := range payload.Sources {
		lines = append(lines, strings.ReplaceAll(source.Kind, "_", " ")+": "+formatContextEstimate(source.Estimate)+" tokens ("+string(source.Estimate.State)+")")
	}
	lines = append(lines, "", "Total: "+formatContextEstimate(payload.Total)+" tokens · "+payload.Total.Method)
	if payload.WindowConfigured {
		lines = append(lines, fmt.Sprintf("Window: %d · output reserve: %d · safety: %d", payload.Window, payload.ReservedOutput, payload.SafetyMargin))
		lines = append(lines, panelInputLimit(protocol.NewStatusWindowPayload(payload.ContextMetricsPayload)))
	} else {
		lines = append(lines, "Context window not configured")
	}
	auto := "Auto compact: " + payload.AutoCompactionState
	if payload.AutoCompactionReason != "" {
		auto += " (" + payload.AutoCompactionReason + ")"
	}
	if payload.AutoCompactionThreshold != nil {
		auto += fmt.Sprintf(" at %d tokens", *payload.AutoCompactionThreshold)
	}
	lines = append(lines, auto, "Budget: "+payload.BudgetState, fmt.Sprintf("Cache: %s · key %s · %s", payload.CachePolicy.Anthropic, payload.CachePolicy.Key, payload.CachePolicy.Transport))
	width := max(1, screenWidth)
	rendered := make([]string, 0, len(lines))
	for _, line := range lines {
		for _, wrapped := range strings.Split(ansi.Hardwrap(line, width, true), "\n") {
			rendered = append(rendered, strings.TrimRight(wrapped, " "))
		}
	}
	return rendered
}

func (model inspectionView) scrollLimit(screenWidth, screenHeight int) int {
	if model.cachePanel != nil {
		return max(0, len(model.cacheLines(screenWidth))-max(1, screenHeight-1))
	}
	return max(0, len(model.contextPanelLines(screenWidth))-max(0, screenHeight-1))
}

func (model inspectionView) renderContextPanel(screenWidth, screenHeight int) string {
	lines := model.contextPanelLines(screenWidth)
	if lines == nil {
		return ""
	}
	width, height := max(1, screenWidth), max(1, screenHeight)
	capacity := height - 1
	start := min(model.contextScroll, max(0, len(lines)-capacity))
	end := min(len(lines), start+capacity)
	rendered := append([]string(nil), lines[start:end]...)
	footer := "Esc: close"
	if len(lines) > capacity {
		footer += " · ↑/↓ PgUp/PgDn: scroll"
	}
	rendered = append(rendered, ansi.Truncate(footer, width, ""))
	return strings.Join(rendered, "\n")
}

func (model Model) handleContextPanelKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Paste {
		return model, nil
	}
	if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
		model.inspection.close()
		model.panelQuery.clear()
		if key.Type == tea.KeyCtrlC {
			return model.handleCancelKey()
		}
	} else {
		model.inspection.navigate(key.Type, model.widthOrDefault(), model.heightOrDefault())
	}
	return model, nil
}
func (p *inspectionView) close() {
	*p = inspectionView{inference: p.inference}
}
func (p *inspectionView) navigate(key tea.KeyType, width, height int) {
	offset := &p.contextScroll
	if p.cachePanel != nil {
		offset = &p.cacheScroll
	} else if p.contextPanel == nil {
		return
	}
	limit := p.scrollLimit(width, height)
	switch key {
	case tea.KeyUp:
		*offset--
	case tea.KeyDown:
		*offset++
	case tea.KeyPgUp:
		*offset -= max(1, height-2)
	case tea.KeyPgDown:
		*offset += max(1, height-2)
	case tea.KeyHome:
		*offset = 0
	case tea.KeyEnd:
		*offset = limit
	}
	*offset = max(0, min(*offset, limit))
}

// inspectionView 保存互斥的缓存与上下文快照及其滚动位置。
type inspectionView struct {
	retiredContext protocol.RequestID
	cachePanel     *protocol.CacheSnapshotPayload
	cacheScroll    int
	contextPanel   *protocol.ContextSnapshotPayload
	inference      domain.InferenceSettings
	contextScroll  int
}
