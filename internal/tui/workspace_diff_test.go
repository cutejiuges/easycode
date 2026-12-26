package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type diffListFixture struct {
	entries          [4][]domain.GitDiffEntry
	partial, retired bool
}

func (f *diffListFixture) Count(s domain.GitDiffSource) int { return len(f.entries[s]) }
func (f *diffListFixture) Page(s domain.GitDiffSource, start int) []domain.GitDiffEntry {
	return f.entries[s][start:min(start+domain.GitDiffPageSize, f.Count(s))]
}
func (f *diffListFixture) Find(s domain.GitDiffSource, path string) int {
	return slices.IndexFunc(f.entries[s], func(e domain.GitDiffEntry) bool { return e.Path == path })
}
func (f *diffListFixture) Partial() bool { return f.partial }
func (f *diffListFixture) Retire()       { f.retired = true }

type diffFixture struct {
	next             diffListFixture
	preview          domain.GitDiffDetail
	listErr, itemErr error
	lists            int
	reads            []domain.GitDiffSelection
}

func (q *diffFixture) List(context.Context, domain.GitDiffList) (domain.GitDiffList, error) {
	q.lists++
	list := q.next
	return &list, q.listErr
}

func (q *diffFixture) Detail(_ context.Context, sel domain.GitDiffSelection) (domain.GitDiffDetail, error) {
	q.reads = append(q.reads, sel)
	if sel.List.(*diffListFixture).retired {
		return domain.GitDiffDetail{}, domain.GitFileChanged
	}
	return q.preview, q.itemErr
}

func openDiff(t *testing.T, m Model, q *diffFixture) (Model, tea.Cmd) {
	t.Helper()
	m = m.WithWorkspaceDiffQueries(q)
	m.restoreComposer(composerWithText(t, "/diff"))
	m, read := browserKey(t, m, tea.KeyEnter)
	if read == nil || m.focus() != focusWorkspaceDiff || m.editor.composer.text != "" {
		t.Fatal("workspace review did not open", m.View())
	}
	return m, read
}

func TestWorkspaceDiffNavigationAndFocus(t *testing.T) {
	q := &diffFixture{}
	q.next.entries[domain.GitUnstaged] = []domain.GitDiffEntry{{Path: "other", Status: "M"}}
	for i := range 64 {
		q.next.entries[domain.GitStaged] = append(q.next.entries[domain.GitStaged], domain.GitDiffEntry{Path: fmt.Sprint(i), Status: "M"})
	}
	q.next.entries[domain.GitStaged][63].Path = "界\n\\u000a\x1b[2J\u202e\xff"
	q.preview = domain.GitDiffDetail{OldMode: "100644", NewMode: "100755", Added: 500, Truncated: true}
	q.preview.Lines = []domain.GitDiffLine{{Kind: '@', Text: "@@ -1 +1,500 @@"}, {Kind: '-', Old: 1, Text: "old"}}
	for i := range 500 {
		q.preview.Lines = append(q.preview.Lines, domain.GitDiffLine{Kind: '+', New: i + 1, Text: fmt.Sprintf("新内容 %d", i)})
	}
	m, session := workModeModel(taskTestThread)
	m, read := openDiff(t, m, q)
	m = updateModel(t, m, read())
	m, _ = browserKey(t, m, tea.KeyRight)
	m, _ = browserKey(t, m, tea.KeyEnd)
	m, _ = browserKey(t, m, tea.KeyLeft)
	if !strings.Contains(m.View(), "> M  other") {
		t.Fatal(m.View())
	}
	m, _ = browserKey(t, m, tea.KeyRight)
	taskViewBounds(t, m.View(), 80, 24)
	if strings.ContainsAny(m.View(), "\x1b\u202e") || !strings.Contains(m.View(), `界\u000a\\u000a\u001b[2J\u202e\xff`) {
		t.Fatal(m.View())
	}
	refresh := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")}
	for _, size := range []int{0, 1} {
		m = updateModel(t, m, tea.WindowSizeMsg{Width: size, Height: size})
		m, _ = browserKey(t, m, tea.KeyHome)
		m, read = browserKey(t, m, tea.KeyEnter)
		m, retry := updateModelWithCommand(t, m, refresh)
		taskViewBounds(t, m.View(), 1, 1)
		if read != nil || retry != nil || m.diff.position().selected != 63 {
			t.Fatal("hidden selection changed or queried", size)
		}
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, read = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, read())
	color := m.WithMarkdownColor(true).View()
	if ansi.Strip(color) != m.View() || !strings.Contains(color, "\x1b[32m") || !strings.Contains(color, "\x1b[31m") || !strings.Contains(color, "\x1b[36m") {
		t.Fatal("color changed the diff text or lost its direction", color)
	}
	m, _ = browserKey(t, m, tea.KeyEnd)
	for _, size := range []tea.WindowSizeMsg{{Width: 28, Height: 10}, {Width: 1, Height: 1}, {Width: 80, Height: 24}} {
		m, read = updateModelWithCommand(t, m, size)
		taskViewBounds(t, m.View(), size.Width, size.Height)
		if read != nil || size.Width > 1 && (!strings.Contains(m.View(), "+ 新内容 499") || !strings.Contains(m.View(), "Truncated") || !strings.Contains(m.View(), "Default")) {
			t.Fatal(m.View())
		}
	}
	if len(q.reads) != 1 || q.reads[0].Source != domain.GitStaged || q.reads[0].Index != 63 || !strings.Contains(m.View(), "HEAD → Index") {
		t.Fatal("navigation queried the wrong file", m.View())
	}
	m.activeTurnID, m.state = taskTestTurn, stateStreaming
	for focus, event := range map[chatFocus]protocol.Event{focusQuestion: questionUIEvent(t, 2), focusHookTrust: hookUIRequest(t, m), focusApproval: mustApprovalRequested(t)} {
		event.TurnID = taskTestTurn
		blocked := updateModel(t, m, RuntimeEventMsg{Event: event})
		blocked, _ = browserKey(t, blocked, tea.KeyHome)
		if blocked.focus() != focus || strings.Contains(blocked.View(), "新内容") {
			t.Fatal(blocked.View())
		}
		completed := mustRuntimeCompleted(t)
		completed.TurnID = taskTestTurn
		back := updateModel(t, blocked, RuntimeEventMsg{Event: completed})
		if back.focus() != focusWorkspaceDiff || !strings.Contains(back.View(), "新内容 499") {
			t.Fatal(back.View())
		}
	}
	m, read = browserKey(t, m, tea.KeyCtrlC)
	read()
	m, duplicate := browserKey(t, m, tea.KeyCtrlC)
	if m.diff.open || duplicate != nil || session.interrupts != 1 || session.lastInterruptedTurn != taskTestTurn || q.lists != 1 {
		t.Fatal("lost or repeated stop")
	}
}

func TestWorkspaceDiffNarrowIndicators(t *testing.T) {
	q := &diffFixture{}
	q.next.partial, q.preview.Truncated = true, true
	for _, mid := range []string{"\n", `\u000a`} {
		q.next.entries[0] = append(q.next.entries[0], domain.GitDiffEntry{Path: strings.Repeat("x", 28) + mid + strings.Repeat("z", 12), Status: "M"})
	}
	m, _ := workModeModel(taskTestThread)
	m, read := openDiff(t, m, q)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 24, Height: 8})
	m = updateModel(t, m, read())
	if strings.Count(m.View(), `…\u000a`) != 1 {
		t.Fatal("literal escape confused with control byte", m.View())
	}
	m, read = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, read())
	m, _ = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	taskViewBounds(t, m.View(), 24, 8)
	if !strings.Contains(m.View(), "Partial") || !strings.Contains(m.View(), "Truncated") || !strings.Contains(m.View(), "Reload") {
		t.Fatal("refresh hid an incomplete preview", m.View())
	}
}

func TestWorkspaceDiffRefreshAndRetirement(t *testing.T) {
	q := &diffFixture{}
	entry := domain.GitDiffEntry{Path: "same", Status: "M"}
	q.next.entries[domain.GitUnstaged] = []domain.GitDiffEntry{entry}
	q.preview.Lines = []domain.GitDiffLine{{Kind: '+', New: 1, Text: "old"}}
	refresh := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")}
	m, _ := workModeModel(taskTestThread)
	m, read := openDiff(t, m, q)
	first := read()
	m, _ = browserKey(t, m, tea.KeyEsc)
	m, read = openDiff(t, m, q)
	m = updateModel(t, m, first)
	if m.diff.list != nil {
		t.Fatal("closed mount installed a result")
	}
	m = updateModel(t, m, read())
	m, read = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, read())
	old := q.reads[0].List.(*diffListFixture)
	m, read = updateModelWithCommand(t, m, refresh)
	lateList := read()
	m, _ = browserKey(t, m, tea.KeyEsc)
	m, read = updateModelWithCommand(t, m, lateList)
	if read != nil || old.retired || m.diff.detail {
		t.Fatal("aborted list refresh retired its source")
	}
	m, read = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, read())
	m, read = updateModelWithCommand(t, m, refresh)
	m, _ = browserKey(t, m, tea.KeyRight)
	if !strings.Contains(m.View(), "Refreshing") || !strings.Contains(m.View(), "+ old") {
		t.Fatal(m.View())
	}
	q.next.entries[domain.GitUnstaged] = []domain.GitDiffEntry{{Path: "before", Status: "A"}, entry}
	m, read = updateModelWithCommand(t, m, read())
	if !old.retired || read == nil || strings.Contains(m.View(), "+ old") {
		t.Fatal("old preview mixed with new list")
	}
	lateDetail := read()
	m, _ = browserKey(t, m, tea.KeyLeft)
	m = updateModel(t, m, lateDetail)
	if m.diff.detail || m.diff.position().selected != 1 || q.reads[2].Index != 1 {
		t.Fatal(m.View())
	}
	m, read = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, read())
	q.preview.Lines = []domain.GitDiffLine{{Kind: '+', New: 1, Text: "revised"}}
	m, read = updateModelWithCommand(t, m, refresh)
	m, read = updateModelWithCommand(t, m, read())
	m = updateModel(t, m, read())
	if !strings.Contains(m.View(), "Content updated") || !strings.Contains(m.View(), "+ revised") {
		t.Fatal("changed anchor restored against different text", m.View())
	}
	q.next = diffListFixture{partial: true}
	q.next.entries[domain.GitStaged] = []domain.GitDiffEntry{entry}
	m, read = updateModelWithCommand(t, m, refresh)
	m, read = updateModelWithCommand(t, m, read())
	if read != nil || m.diff.detail || !strings.Contains(m.View(), "not confirmed") || strings.Contains(m.View(), "Unstaged 0") {
		t.Fatal(m.View())
	}
	m, read = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, read())
	q.next = diffListFixture{}
	q.next.entries[domain.GitUntracked] = []domain.GitDiffEntry{{Path: entry.Path, Status: "??"}}
	m, read = updateModelWithCommand(t, m, refresh)
	m, read = updateModelWithCommand(t, m, read())
	if read != nil || m.diff.detail || !strings.Contains(m.View(), "left this source") || !strings.Contains(m.View(), "[Untracked 1]") {
		t.Fatal("same path in another source reopened the old detail", m.View())
	}
	q.listErr = domain.GitTimedOut
	m, read = updateModelWithCommand(t, m, refresh)
	m = updateModel(t, m, read())
	m, read = browserKey(t, m, tea.KeyEnter)
	if read != nil || !strings.Contains(m.View(), "Stale") || !strings.Contains(m.View(), "same") {
		t.Fatal(m.View())
	}
	m, read = updateModelWithCommand(t, m, refresh)
	lateFailure := read()
	before := q.lists
	m, read = updateModelWithCommand(t, m, refresh)
	m, latest := updateModelWithCommand(t, m, refresh)
	q.next, q.listErr = diffListFixture{}, nil
	m = updateModel(t, m, latest())
	m = updateModel(t, m, read())
	m = updateModel(t, m, lateFailure)
	if !strings.Contains(m.View(), "No changes in this workspace") || q.lists != before+1 {
		t.Fatal(q.lists, m.View())
	}
	m, read = updateModelWithCommand(t, m, refresh)
	late := read()
	switched := m.WithTaskProgressScope(taskTestSession, resumeThreadB)
	if after := updateModel(t, switched, late); after.diff.open || after.diff.queries != nil {
		t.Fatal("previous chat's queries survived a scope change")
	}
	m = m.WithWorkspaceDiffQueries(q)
	m = updateModel(t, m, late)
	if m.diff.open || m.diff.list != nil {
		t.Fatal("query rebind retained closed data")
	}
}

func TestWorkspaceDiffKeepsContextObservationWithoutReopening(t *testing.T) {
	session := &contextFixtureSession{}
	m := NewModel(testOperations{context.Background()}, "test", session).WithTaskProgressScope(taskTestSession, taskTestThread)
	m.editor.composer = composerWithText(t, "/context")
	m, command := browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, testAdmissionMessage(m, command))
	id := m.panelQuery.id
	policy, _ := protocol.NewCachePolicyPayload(domain.DefaultCachePolicy())
	metrics := protocol.ContextMetricsPayload{
		CachePolicy: policy, Scope: "committed", Activity: "idle", Model: "test", AutoCompactionState: "disabled", AutoCompactionReason: "disabled",
		BudgetState: "not_enforced", Total: protocol.ContextEstimatePayload{Method: "test", State: domain.TokenEstimateUnknown},
	}
	for _, kind := range []string{"provider_profile", "tool_catalog", "committed_history", "current_input"} {
		metrics.Sources = append(metrics.Sources, protocol.ContextSourcePayload{Kind: kind, Revision: "test", Estimate: metrics.Total})
	}
	snapshot, err := protocol.NewContextSnapshot(taskTestSession, taskTestThread, protocol.ContextSnapshotPayload{ContextMetricsPayload: metrics, Effort: testEffortSnapshot("idle")})
	if err != nil {
		t.Fatal(err)
	}
	late, _ := protocol.NewCorrelatedContextItem(id, snapshot)
	m, read := openDiff(t, m, &diffFixture{})
	m, stop := browserKey(t, m, tea.KeyCtrlC)
	m = updateModel(t, m, read())
	m = updateModel(t, m, late)
	if stop != nil || m.quitRequested || m.interruptNext || m.effort.selection == nil || m.focus() != focusComposer || m.panelQuery.id != "" || m.inspection.contextPanel != nil {
		t.Fatal("idle review interrupted work, discarded effort or reopened context")
	}
}

func TestWorkspaceDiffRefreshScopeAndPlan(t *testing.T) {
	m, _, _, offer := readyPlanReview(t, "## Plan")
	q := &diffFixture{}
	q.next.entries[domain.GitUntracked] = []domain.GitDiffEntry{{Path: "first", Status: "??"}, {Path: "kept", Status: "??"}}
	m, read := openDiff(t, m, q)
	m = updateModel(t, m, offer)
	m = updateModel(t, m, read())
	q.itemErr = domain.GitObjectMissing
	m, read = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, read())
	if !strings.Contains(m.View(), "missing locally") || m.planReview.open {
		t.Fatal(m.View())
	}
	m, _ = browserKey(t, m, tea.KeyLeft)
	m, _ = browserKey(t, m, tea.KeyDown)
	m, read = browserKey(t, m, tea.KeyEnter)
	q.itemErr = domain.GitScopeLost
	m = updateModel(t, m, read())
	if m.diff.list != nil || strings.Contains(m.View(), "kept") || !strings.Contains(m.View(), "access") || !q.reads[1].List.(*diffListFixture).retired {
		t.Fatal(m.View())
	}
	m, _ = browserKey(t, m, tea.KeyEsc)
	if !m.planReviewReady() {
		t.Fatal("diff swallowed the offer")
	}
}
