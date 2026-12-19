package tui

import (
	"context"
	"fmt"

	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type taskProgressSession interface {
	QueryTasks(context.Context, protocol.RequestID) (protocol.CommandResult, error)
}

type taskHydration uint8

const (
	taskHydrationPending taskHydration = iota
	taskHydrationFailed
	taskHydrationReady
)

type taskProgressQuery struct {
	handle     *operationHandle
	requestID  protocol.RequestID
	generation uint64
	accepted   bool
}

// taskProgressView 只保存当前有界投影，查询焦点与业务结果顺序分别维护。
type taskProgressView struct {
	enabled    bool
	hydration  taskHydration
	snapshot   *protocol.TaskProgressSnapshotPayload
	expanded   bool
	open       bool
	scroll     int
	anchor     transcriptAnchor
	detached   bool
	generation uint64
	query      *taskProgressQuery
	errorText  string
}

type initialTaskQueryMsg struct{ generation uint64 }
type taskQueryFailedMsg struct{ generation uint64 }

func (model Model) initialTaskQuery() tea.Cmd {
	if !model.tasks.enabled {
		return nil
	}
	generation := model.tasks.generation
	return func() tea.Msg { return initialTaskQueryMsg{generation} }
}

func (model Model) queryTasks(open bool) (tea.Model, tea.Cmd) {
	if open && !model.tasks.open {
		model.tasks.anchor, model.tasks.detached = model.history.reading.anchor, model.history.reading.detached
		model.tasks.open, model.tasks.scroll = true, 0
	}
	model.tasks.enabled = true
	model.tasks.generation++
	generation := model.tasks.generation
	requestID := protocol.RequestID(fmt.Sprintf("tui-tasks-%d", generation))
	model.tasks.endQuery()
	handle := &operationHandle{}
	model.tasks.query = &taskProgressQuery{handle: handle, requestID: requestID, generation: generation}
	model.tasks.errorText = ""
	if model.tasks.snapshot == nil {
		model.tasks.hydration = taskHydrationPending
	}
	target, ok := model.session.(taskProgressSession)
	if !ok {
		model.tasks.failTaskQuery(generation, "task_query_unavailable: task progress query is unavailable")
		return model, nil
	}
	return model, model.operation(handle, func(ctx context.Context) tea.Msg {
		if _, err := target.QueryTasks(ctx, requestID); err != nil {
			return taskQueryFailedMsg{generation: generation}
		}
		// 真正回执和快照统一由现有输出 owner 交付。
		return nil
	}, taskQueryFailedMsg{generation})
}

func (s *taskProgressView) endQuery() {
	if s.query != nil {
		s.query.handle.revoke()
		s.query = nil
	}
}
func (model *taskProgressView) failTaskQuery(generation uint64, message string) {
	if model.query == nil || model.query.generation != generation {
		return
	}
	model.endQuery()
	model.hydration = taskHydrationFailed
	model.errorText = message
}

func (model *taskProgressView) projectTaskQueryResult(result protocol.CommandResult) bool {
	query := model.query
	if query == nil || query.requestID != result.RequestID() || query.generation != model.generation || query.accepted {
		return false
	}
	if result.Status() == protocol.CommandStatusRejected {
		summary, _ := result.Error()
		model.failTaskQuery(query.generation, string(summary.Code())+": "+summary.Message())
		return true
	}
	owned := *query
	owned.accepted = true
	model.query = &owned
	return true
}

func taskResultSequence(payload protocol.TaskProgressSnapshotPayload) uint64 {
	if source, ok := payload.Progress.Source(); ok {
		return source.ResultSequence()
	}
	return 0
}

func (model *Model) observeTaskProgress(event protocol.Event, payload protocol.TaskProgressSnapshotPayload) bool {
	if !model.matchesChatScope(event) {
		return false
	}
	applied, problem := model.tasks.observe(payload, model.widthOrDefault(), model.heightOrDefault())
	if problem != "" {
		model.errorSummary = problem
	}
	if applied && model.scope.threadID == "" {
		model.scope = chatScope{sessionID: event.SessionID, threadID: event.ThreadID}
	}
	return applied
}

func (view *taskProgressView) observe(payload protocol.TaskProgressSnapshotPayload, width, height int) (bool, string) {
	if payload.Validate() != nil {
		return false, "stream_protocol_error: invalid task progress snapshot"
	}
	if previous := view.snapshot; previous != nil {
		seq, previousSeq := taskResultSequence(payload), taskResultSequence(*previous)
		if seq < previousSeq {
			return false, ""
		}
		if seq == previousSeq {
			if !payload.Equal(*previous) {
				return false, "stream_protocol_error: conflicting task progress snapshot"
			}
			view.hydration, view.errorText = taskHydrationReady, ""
			return true, ""
		}
	}
	anchor := view.taskPanelAnchor(width)
	owned := payload.Clone()
	view.snapshot = &owned
	view.enabled, view.hydration, view.errorText = true, taskHydrationReady, ""
	view.expanded = payload.Counts.Total > 0 && payload.Counts.Completed != payload.Counts.Total
	if view.open {
		view.restoreTaskPanelAnchor(anchor, width, height)
	}
	return true, ""
}

func (model Model) projectTaskSnapshot(event protocol.Event) (tea.Model, tea.Cmd) {
	query := model.tasks.query
	payload, err := protocol.DecodeTaskProgressSnapshot(event)
	if err != nil {
		model.tasks.failTaskQuery(query.generation, "stream_protocol_error: invalid task progress snapshot")
		return model, nil
	}
	model.observeTaskProgress(event, payload)
	model.tasks.endQuery()
	return model, nil
}

func (model Model) projectTaskUpdate(event protocol.Event) (tea.Model, tea.Cmd) {
	if !model.matchesChatScope(event) {
		return model, nil
	}
	payload, err := protocol.DecodeTaskProgressUpdated(event)
	if err != nil {
		model.errorSummary = "stream_protocol_error: invalid task progress update"
		return model, nil
	}
	model.observeTaskProgress(event, payload)
	return model, nil
}

func (model Model) closeTaskPanel() Model {
	if model.tasks.snapshot == nil && model.tasks.query != nil {
		model.tasks.failTaskQuery(model.tasks.query.generation, "task_query_unavailable: task progress query was cancelled")
	}
	model.tasks.open = false
	model.tasks.generation++
	model.tasks.endQuery()
	// 任务面板从不编辑输入，退出时只重定位阅读锚点，保留期间新增的历史和阅读提示。
	view := &model.history.reading
	view.anchor, view.detached = model.tasks.anchor, model.tasks.detached
	view.restore(view.anchors)
	return model
}

func (model Model) handleTasksKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Paste {
		return model, nil
	}
	switch key.Type {
	case tea.KeyEsc:
		return model.closeTaskPanel(), nil
	case tea.KeyCtrlC:
		model = model.closeTaskPanel()
		return model.handleCancelKey()
	case tea.KeyRunes:
		if string(key.Runes) == "r" {
			return model.queryTasks(false)
		}
	}
	model.tasks.navigate(key.Type, model.widthOrDefault(), model.heightOrDefault())
	return model, nil
}
func (view *taskProgressView) navigate(key tea.KeyType, width, height int) {
	switch key {
	case tea.KeyUp:
		view.scroll = max(0, view.scroll-1)
	case tea.KeyDown:
		view.scroll = min(view.scroll+1, view.taskPanelScrollLimit(width, height))
	case tea.KeyPgUp:
		view.scroll = max(0, view.scroll-max(1, height-3))
	case tea.KeyPgDown:
		view.scroll = min(view.scroll+max(1, height-3), view.taskPanelScrollLimit(width, height))
	case tea.KeyHome:
		view.scroll = 0
	case tea.KeyEnd:
		view.scroll = view.taskPanelScrollLimit(width, height)
	}
}
