package runtime

import (
	"slices"

	"easycode/internal/tool"
)

const maxReadObservations = 1024

type pendingReadObservation struct {
	observation tool.ReadObservation
	generation  uint64
}

// readObservations 只由 turn owner 访问；worker 仅返回自己的固定结果槽。
type readObservations struct {
	current map[string]tool.ReadObservation
	order   []string
}

func (table *readObservations) lookup(path string) tool.ReadObservation {
	if value, ok := table.current[path]; ok {
		return value
	}
	return tool.UnavailableReadObservation()
}

func (tg *toolGroup) invalidate(path string) {
	table := &tg.session.readObservations
	delete(table.current, path)
	if index := slices.Index(table.order, path); index >= 0 {
		table.order = slices.Delete(table.order, index, index+1)
	}
	if tg.generations == nil {
		tg.generations = make(map[string]uint64)
	}
	tg.generations[path]++
}

// clearReadObservations 同时撤销已送模与同一组内尚未送模的读取依据。
func (tg *toolGroup) clearReadObservations() {
	tg.session.readObservations.clear()
	tg.pending = nil
	tg.generations = nil
}

func (tg *toolGroup) stage(result tool.InvocationResult, observation tool.ReadObservation) {
	if result.Capability() != tool.CapabilityRead {
		return
	}
	path := result.ReadMetadata().RelativePath()
	if observation.Kind() != tool.ReadObservationComplete {
		// 入口取消等失败没有可信规范路径，保守清空已有与待提交观察。
		if path == "." {
			tg.clearReadObservations()
			return
		}
		tg.invalidate(path)
		return
	}
	tg.pending = append(tg.pending, pendingReadObservation{observation: observation, generation: tg.generations[path]})
}

func (tg *toolGroup) activate() {
	table := &tg.session.readObservations
	if table.current == nil {
		table.current = make(map[string]tool.ReadObservation)
	}
	for _, pending := range tg.pending {
		path := pending.observation.RelativePath()
		if tg.generations[path] != pending.generation {
			continue
		}
		if index := slices.Index(table.order, path); index >= 0 {
			table.order = slices.Delete(table.order, index, index+1)
		}
		table.current[path] = pending.observation
		table.order = append(table.order, path)
		if len(table.order) > maxReadObservations {
			delete(table.current, table.order[0])
			table.order = table.order[1:]
		}
	}
	tg.pending = nil
	tg.generations = nil
}

func (table *readObservations) clear() { *table = readObservations{} }

// clearTurnObservations 由唯一 turn owner 在退出时清理失效的会话证据。
func (runtime *Runtime) clearTurnObservations() {
	if runtime.executionUnavailable() {
		runtime.readObservations.clear()
	}
}

// clearFileState 在会话 owner 完全停止后清空瞬态证据和能力授权。
func (runtime *Runtime) clearFileState() {
	runtime.readObservations.clear()
	runtime.approvals.writeGrant.Store(false)
	runtime.approvals.patchGrant.Store(false)
}
