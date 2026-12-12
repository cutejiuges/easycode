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
	return model.scope.threadID == "" || model.scope.sessionID == event.SessionID && model.scope.threadID == event.ThreadID
}

// WithTaskProgressScope 绑定宿主的权威聊天身份，同时作废旧线程的任务和状态查询。
func (model Model) WithTaskProgressScope(sessionID domain.SessionID, threadID domain.ThreadID) Model {
	scope := chatScope{sessionID: sessionID, threadID: threadID}
	if model.scope == scope {
		return model
	}
	if model.tasks.open {
		model = model.closeTaskPanel()
	}
	model.closeStatusPanel()
	model.scope = scope
	model.tasks = taskProgressView{enabled: model.tasks.enabled, generation: model.tasks.generation + 1}
	return model
}
