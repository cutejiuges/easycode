package app

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/session/catalog"
	"easycode/internal/tui"
)

// pickerDiscovery 归一次浏览的串行 worker 所有。取页与筛选都只读已发布的内存。
type pickerDiscovery struct {
	source              domain.ThreadID
	snapshotID, matchID uint64
	serviceID           domain.ServiceID
	snapshot            catalog.DiscoverySnapshot
	matches             catalog.Matches
}

func (p *pickerOperations) loadCatalog(ctx context.Context) (catalogSnapshot, error) {
	deps := defaultSessionListDependencies()
	if p.environment.roots != nil {
		deps.openRepository = p.environment.borrowRepository(ctx)
		deps.closeRepository = keepBorrowedRepository
	}
	return loadSessionCatalog(ctx, p.paths, deps)
}

// validPickerSelection 只校验请求形状，已接收的身份由 worker 按当前观察核对。
func validPickerSelection(r tui.PickerRequest) bool {
	q := r.List
	switch r.Operation {
	case tui.PickerList:
		if r.ThreadID != "" || q.SnapshotID == 0 {
			return false
		}
		if q.MatchID == 0 {
			return q.Position == 0
		}
		return !r.All && q.Position >= 0 && q.Position%tui.SessionPageSize == 0 && q.Search == "" && q.Preferred == ""
	case tui.PickerResume, tui.PickerPreview:
		return !r.All && q.SnapshotID != 0 && q.MatchID != 0 && q.Search == "" && q.Preferred == "" && q.Position >= 0 && r.ThreadID.Valid()
	case tui.PickerOpen:
		return !r.All && r.Source != "" && (r.ThreadID == "" || r.ThreadID.Valid()) && q == (tui.SessionSelection{})
	default:
		return q == (tui.SessionSelection{}) && r.ThreadID == "" && (!r.All || r.Operation == tui.PickerRefresh)
	}
}

func (d pickerDiscovery) selected(r tui.PickerRequest) (catalog.Entry, bool) {
	if r.Source != d.source || r.List.SnapshotID != d.snapshotID || r.List.MatchID != d.matchID {
		return catalog.Entry{}, false
	}
	entry, ok := d.matches.At(r.List.Position)
	return entry, ok && entry.ThreadID == r.ThreadID
}

// discover 在锁外生成候选视图，取消或更新代次时直接丢弃。
func (o *pickerOwner) discover(ctx context.Context, r tui.PickerRequest, d pickerDiscovery) (pickerDiscovery, tui.PickerResult) {
	result := tui.PickerResult{Request: r}
	if r.Operation != tui.PickerList {
		snapshot, err := o.load(ctx)
		if err != nil {
			result.Fatal = snapshot.cleanupFailed
			result.Error = "Session discovery failed. Refresh to retry."
			return d, result
		}
		result.Warning = formatSessionListWarning(snapshot.report)
		return pickerDiscovery{source: r.Source, snapshotID: r.ID, snapshot: snapshot.view, serviceID: d.serviceID}, result
	}
	q := r.List
	if d.source != r.Source || d.snapshotID != q.SnapshotID || (q.MatchID != 0 && q.MatchID != d.matchID) {
		result.Error = "Session selection expired. Refresh to retry."
		return d, result
	}
	start := q.Position
	if q.MatchID == 0 {
		query := catalog.ListQuery{Scope: catalog.ListAllDirectories, ExcludeThreadID: r.Source, Search: q.Search}
		if !r.All {
			query.Scope, query.CreationCWD = catalog.ListCurrentDirectory, o.cwd
		}
		matches, err := d.snapshot.Match(ctx, query, q.Preferred)
		if err != nil {
			result.Error = "Session search failed. Edit search or refresh."
			return d, result
		}
		d.matches, d.matchID = matches, r.ID
		// 优先身份不在匹配中时回到首项，空页没有可操作行。
		result.Selected = max(0, matches.Preferred())
		start = result.Selected - result.Selected%tui.SessionPageSize
	}
	page, err := d.matches.Page(ctx, start, tui.SessionPageSize)
	if err != nil {
		result.Error = "Could not load more sessions"
		return d, result
	}
	result.Start, result.Total, result.ScopeCount, result.HasMore = page.Start, page.Total, page.ScopeCount, page.HasMore
	result.Entries = make([]tui.SessionEntry, len(page.Entries))
	for i, e := range page.Entries {
		result.Entries[i] = tui.SessionEntry{
			ServiceMatched: e.ServiceID == d.serviceID, ThreadID: e.ThreadID, ParentThreadID: domain.ThreadID(e.ParentThreadID), UpdatedAt: e.UpdatedAt, Title: e.Title,
			Family: e.ProviderFamily, Wire: e.ProviderWire, Model: e.Model, CWD: e.CreationCWD,
		}
	}
	return d, result
}

func (s *pickerRun) browseSessions(ctx, operation context.Context, generation uint64, r tui.PickerRequest) bool {
	o := s.owner
	if cfg := s.activeTarget(); r.Operation != tui.PickerList && cfg != nil {
		s.discovery.serviceID = cfg.Provider.ServiceID()
	}
	next, result := o.discover(operation, r, s.discovery)
	if result.Fatal {
		o.finalErr = errors.New("session discovery cleanup failed")
		s.publish(ctx, result)
		return false
	}
	o.mu.Lock()
	valid := o.currentOperation(generation)
	if valid && result.Error == "" {
		s.discovery = next
	}
	o.mu.Unlock()
	if valid {
		s.publish(operation, result)
	}
	return true
}
