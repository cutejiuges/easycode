package tui

import (
	"slices"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func (b *hookBrowser) setEntries(entries []domain.HookListEntry) {
	b.entries = slices.Clone(entries)
}

func (b *hookBrowser) install(view protocol.HookView) bool {
	if b.version.Activation != "" && (view.Version.Activation != b.version.Activation || view.Version.Generation < b.version.Generation) {
		return false
	}
	if view.Version != b.version || view.Busy {
		b.clearConfirmation()
	}
	var key hookRow
	var previous domain.HookListEntry
	if b.detail {
		previous = b.entries[b.selected]
		key.ref = previous.Declaration.Reference
	} else if rows := b.rows(); b.selected < len(rows) {
		key = rows[b.selected]
	}
	b.entries, b.version, b.busy = view.Entries, view.Version, view.Busy
	if b.detail {
		for i, e := range b.entries {
			if e.Declaration.Reference == key.ref {
				changed := e.State != previous.State || e.Delegated != previous.Delegated ||
					e.Declaration.Delegatable != previous.Declaration.Delegatable
				if changed && b.action != protocol.HookReload {
					b.clearConfirmation()
				}
				b.selected = i
				return true
			}
		}
		// 回退到列表前撤销原声明的确认，不能让新选中的行接收旧操作。
		b.clearConfirmation()
		key = b.detailParent(key.ref)
		b.detail, b.activity, b.selected, b.scroll = false, false, 0, 0
	}
	for {
		rows := b.rows()
		if len(rows) > 0 {
			b.selected = 0
			for i, row := range rows {
				if row.same(key) {
					b.selected = i
					break
				}
			}
			return true
		}
		if !b.ascend() {
			b.selected = 0
			return true
		}
	}
}

// projectTrust 只更新已核对回执的显示。旧模型和宿主可继续读取原快照。
func (b *hookBrowser) projectTrust(p protocol.HookTrustResponse) {
	for i, e := range b.entries {
		if e.Declaration.Reference != p.Reference {
			continue
		}
		b.entries = slices.Clone(b.entries)
		b.entries[i].State = "denied"
		if p.Decision == protocol.HookTrustSession {
			b.entries[i].State = "trusted"
		}
		if b.detail && b.selected == i && b.action != protocol.HookReload {
			b.clearConfirmation()
		}
		return
	}
}

func (b hookBrowser) pluginCounts() map[string]int {
	counts := make(map[string]int)
	for _, e := range b.entries {
		if id := e.Declaration.Reference.PluginID; id != "" {
			counts[id]++
		}
	}
	return counts
}

type pluginHookCount struct {
	event domain.HookEvent
	count int
}

// pluginEvents 只交付按目录顺序排列的事件与声明数量，摘要不携带命令。
func (b hookBrowser) pluginEvents(id string) []pluginHookCount {
	if id == "" {
		return nil
	}
	counts := make(map[domain.HookEvent]int)
	for _, e := range b.entries {
		if ref := e.Declaration.Reference; ref.PluginID == id {
			counts[ref.Event]++
		}
	}
	var rows []pluginHookCount
	for _, event := range domain.HookEvents() {
		if n := counts[event]; n > 0 {
			rows = append(rows, pluginHookCount{event: event, count: n})
		}
	}
	return rows
}
