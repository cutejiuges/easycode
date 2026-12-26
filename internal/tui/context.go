package tui

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

const contextCommandName = "context"

type contextQuerySession interface {
	QueryContext(context.Context, protocol.RequestID) (protocol.CommandResult, error)
	ProjectInstructionSources() ([]string, bool)
}

type compactionSession interface {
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
	case "/" + contextCommandName:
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

func (model Model) submitContextCommand(head, remainder string, draft composer) (tea.Model, tea.Cmd) {
	command, err := parseContextCommand(head, remainder)
	if err != nil {
		model.restoreComposer(draft)
		model.errorSummary = "invalid_command: " + err.Error()
		return model, nil
	}
	model.queue.submissionGeneration++
	var cmd tea.Cmd
	switch command.kind {
	case protocol.CommandQueryCache:
		target, ok := model.session.(cacheSession)
		if !ok {
			model.errorSummary = "invalid_command: cache control is unavailable"
			return model, nil
		}
		cmd = model.startPanelQuery(command.kind, target.QueryCache)
	case protocol.CommandQueryContext:
		target, ok := model.session.(contextQuerySession)
		if !ok {
			model.restoreComposer(draft)
			model.errorSummary = "invalid_command: context control is unavailable"
			return model, nil
		}
		cmd = model.startPanelQuery(command.kind, target.QueryContext)
	case protocol.CommandCompactContext:
		target, ok := model.session.(compactionSession)
		if !ok {
			model.errorSummary = "invalid_command: context control is unavailable"
			return model, nil
		}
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
	// 等待接纳时输入框保留实际提交文本，拒绝或撤销时恢复补全前的原稿。
	model.queue.pending = &draft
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
	target, ok := model.session.(compactionSession)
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
			model.editor.composer.history.add(model.editor.composer.text)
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
		// 查询已由当前挂载接纳。仅在真正打开面板时读取同一宿主的冻结来源。
		paths, truncated := model.session.(contextQuerySession).ProjectInstructionSources()
		model.inspection.openContext(payload, paths, truncated, model.widthOrDefault())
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

func (model inspectionView) scrollLimit(screenWidth, screenHeight int) int {
	if model.cachePanel != nil {
		return max(0, len(model.cacheLines(screenWidth))-max(1, screenHeight-1))
	}
	return max(0, len(model.contextPanel.lines)-max(0, screenHeight-1))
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
	} else if p.contextPanel.width != width {
		p.contextPanel = p.contextPanel.layout(width)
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
	contextPanel   *contextPanel
	inference      domain.InferenceSettings
	contextScroll  int
}
