package tui

type sessionPage struct {
	start int
	rows  []SessionEntry
}

func (p sessionPage) end() int            { return p.start + len(p.rows) }
func (p sessionPage) contains(i int) bool { return i >= p.start && i < p.end() }

// sessionWindow 只保留确认行所在页和一张相邻页。下标始终相对全部匹配。
type sessionWindow struct {
	matchID                   uint64
	all                       bool
	scopeCount, total         int
	page, neighbor            sessionPage
	index, top                int
	loading, locating, paused bool
	start, target             int
}

func (w sessionWindow) at(i int) (SessionEntry, bool) {
	for _, p := range []sessionPage{w.page, w.neighbor} {
		if p.contains(i) {
			return p.rows[i-p.start], true
		}
	}
	return SessionEntry{}, false
}

// visible 仅在越界时滚动，短末页可从相邻页补齐，翻屏容量独立于已到达的条数。
func (w sessionWindow) visible(h int) (int, int) {
	if h <= 0 || w.total == 0 {
		return w.index, w.index
	}
	left, right := w.page.start, w.page.end()
	if len(w.neighbor.rows) > 0 {
		left, right = min(left, w.neighbor.start), max(right, w.neighbor.end())
	}
	top := min(w.index, max(w.top, w.index-h+1))
	top = max(left, min(top, right-h))
	return top, min(right, top+h)
}

func (m *pickerModel) selectRow(i int) {
	w := &m.window
	if w.neighbor.contains(i) {
		w.page, w.neighbor = w.neighbor, w.page
	}
	w.index = i
	if entry, ok := w.at(i); ok {
		m.anchor = entry.ThreadID
	}
	w.top, _ = w.visible(m.layout().rows)
}

func (m *pickerModel) move(delta int) pickerAction {
	w := &m.window
	base := w.index
	if w.locating {
		base = w.target
	}
	i := max(0, min(w.total-1, base+delta))
	m.failure = ""
	if _, ok := w.at(i); ok {
		cancel := w.locating
		if cancel {
			w.loading, w.locating = false, false
		}
		m.selectRow(i)
		if cancel {
			return pickerAction{cancel: true}
		}
		return m.prefetch(delta)
	}
	w.target, w.locating = i, true
	start := i - i%SessionPageSize
	if w.loading && w.start == start {
		return pickerAction{}
	}
	return pickerAction{page: true, start: start}
}

// prefetch 不淘汰视口内的邻页，也不从预取回执继续发起请求。
func (m pickerModel) prefetch(direction int) pickerAction {
	w := m.window
	if w.loading || w.paused || w.total == 0 {
		return pickerAction{}
	}
	h := m.layout().rows
	first, end := w.visible(h)
	if h == 0 || w.neighbor.contains(first) || w.neighbor.contains(end-1) {
		return pickerAction{}
	}
	nearStart := w.page.start > 0 && w.index-w.page.start < h
	nearEnd := w.page.end() < w.total && w.page.end()-w.index <= h
	var start int
	switch {
	case nearStart && (direction < 0 || direction == 0 && !nearEnd):
		start = w.page.start - SessionPageSize
	case nearEnd && direction >= 0:
		start = w.page.end()
	default:
		return pickerAction{}
	}
	if w.neighbor.contains(start) {
		return pickerAction{}
	}
	return pickerAction{page: true, start: start}
}

// finishPage 接纳时再区分后台预取和前台定位，允许在途提升且只移动一次。
func (m *pickerModel) finishPage(result PickerResult) pickerAction {
	w := &m.window
	foreground := w.locating
	w.loading, w.locating = false, false
	if result.Error != "" {
		w.paused = true
		if foreground {
			m.failure = "Could not load more sessions. Retry navigation."
		}
		return pickerAction{}
	}
	page := sessionPage{result.Start, result.Entries}
	if !foreground {
		h := m.layout().rows
		first, end := w.visible(h)
		if !w.neighbor.contains(first) && !w.neighbor.contains(end-1) && (page.start == w.page.end() || page.end() == w.page.start) {
			w.neighbor = page
			w.top, _ = w.visible(h)
		}
		return pickerAction{}
	}
	direction := w.target - w.index
	w.neighbor = sessionPage{}
	if page.start == w.page.end() || page.end() == w.page.start {
		w.neighbor = w.page
	}
	w.page, w.paused = page, false
	m.selectRow(w.target)
	return m.prefetch(direction)
}
