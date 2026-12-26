package tui

// dispatchPicker 只把已接收请求当作取消依据。编辑不会替换在途的磁盘协调。
func (m *StartupModel) dispatchPicker(action pickerAction) {
	p := &m.picker
	w := &p.window
	if action.cancel {
		m.host.CancelPending()
		m.awaiting = false
		return
	}
	r := PickerRequest{Operation: action.operation, Source: p.source}
	switch {
	case action.page:
		r.Operation = PickerList
		r.List = SessionSelection{SnapshotID: p.snapshotID, MatchID: w.matchID, Position: action.start}
		w.loading = m.submitPicker(r)
		w.start = action.start
		if !w.loading {
			w.locating = false
		}
		p.busy = false
		return
	case action.operation == PickerRefresh || action.operation == PickerList:
		if p.refreshing || action.operation == PickerList && p.snapshotID == 0 {
			return
		}
		p.current, w.locating, w.loading = false, false, false
		r.All = p.all
		if action.operation == PickerList {
			r.List = SessionSelection{SnapshotID: p.snapshotID, Search: p.query, Preferred: p.anchor}
		}
		if m.submitPicker(r) {
			p.refreshing = action.operation == PickerRefresh
		}
	case action.operation == PickerPreview || action.operation == PickerResume:
		entry, ok := p.selection()
		if !ok {
			return
		}
		w.loading = false
		r.List = SessionSelection{SnapshotID: p.snapshotID, MatchID: w.matchID, Position: w.index}
		r.ThreadID = entry.ThreadID
		if m.submitPicker(r) && action.operation == PickerResume {
			m.phase = shellRecovering
		}
	}
}

// applyPickerResult 在同一事件循环接续内存匹配，始终只有一个宿主结果等待。
func (m *StartupModel) applyPickerResult(result PickerResult) {
	p := &m.picker
	p.busy = false
	m.phase = shellBrowsing
	switch result.Request.Operation {
	case PickerOpen, PickerRefresh:
		p.refreshing = false
		if result.Error == "" {
			p.snapshotID, p.pendingWarning = result.Request.ID, result.Warning
			p.refreshFailure = ""
		} else if p.snapshotID == 0 {
			p.failure = pickerSafe(result.Error, 1024)
			return
		} else {
			p.refreshFailure = "Refresh failed · Showing previous snapshot"
		}
		// 旧观察也要重查，宿主可能已接纳一个被本次刷新取代的筛选。
		m.dispatchPicker(pickerAction{operation: PickerList})
	case PickerList:
		if result.Request.List.MatchID != 0 {
			m.dispatchPicker(p.finishPage(result))
			return
		}
		if result.Error == "" {
			p.window = sessionWindow{
				matchID: result.Request.ID, all: result.Request.All, total: result.Total, scopeCount: result.ScopeCount,
				page: sessionPage{result.Start, result.Entries}, top: result.Start,
			}
			p.current, p.warning = true, p.pendingWarning
			p.selectRow(result.Selected)
			m.dispatchPicker(p.prefetch(0))
			return
		}
	case PickerPreview:
		if result.Error == "" {
			p.previewText = previewText(result.Preview)
			p.preview = wrapPicker(p.previewText, p.width)
		}
	}
	p.failure = pickerSafe(result.Error, 1024)
}
