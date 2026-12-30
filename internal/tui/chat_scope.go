package tui

import (
	"easycode/internal/domain"
	"easycode/internal/protocol"
)

// chatScope 由聊天宿主持有，任务、状态、方案审阅和转录共享同一份身份。
type chatScope struct {
	sessionID domain.SessionID
	threadID  domain.ThreadID
}

func (scope chatScope) valid() bool {
	return scope.sessionID.Valid() && scope.threadID.Valid()
}

func (model Model) matchesChatScope(event protocol.Event) bool {
	if model.scope.threadID != "" {
		return model.scope.sessionID == event.SessionID && model.scope.threadID == event.ThreadID
	}
	thread := model.history.browser.thread
	return !thread.Valid() || thread == event.ThreadID
}

// WithTaskProgressScope 绑定宿主的权威聊天身份，同时作废旧线程的任务和状态查询。
func (model Model) WithTaskProgressScope(sessionID domain.SessionID, threadID domain.ThreadID) Model {
	scope := chatScope{sessionID: sessionID, threadID: threadID}
	if model.scope == scope {
		return model
	}
	model.editor.search = promptSearch{}
	if model.tasks.open {
		model = model.closeTaskPanel()
	}
	model.closeStatusPanel()
	model = model.WithWorkspaceDiffQueries(nil)
	model.tasks.endQuery()
	model.cancelInspectionQuery()
	if model.scope.valid() && model.scope.threadID != threadID {
		model.clearInputHistory()
	}
	if bound := model.history.browser.thread; bound.Valid() && (bound != threadID || model.scope.valid()) {
		model = model.WithTranscriptQueries("", nil)
	}
	model.inspection.close()
	model.history.patch = patchDraft{}
	model.scope = scope
	model.effort.selection = nil
	model.bindStatusLine()
	model.commands.reset()
	model.background.reset()
	model.tasks = taskProgressView{enabled: model.tasks.enabled, generation: model.tasks.generation + 1}
	return model
}
