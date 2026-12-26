package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
)

type pickerTestHost struct {
	requests           []PickerRequest
	results            chan PickerResult
	cancelled, stopped bool
	accept, reject     bool
}

func (h *pickerTestHost) Submit(r PickerRequest) bool {
	if h.reject {
		return false
	}
	h.requests = append(h.requests, r)
	return true
}
func (h *pickerTestHost) Results() <-chan PickerResult { return h.results }
func (h *pickerTestHost) CancelPending()               { h.cancelled = true }
func (h *pickerTestHost) Stop()                        { h.stopped = true }
func (h *pickerTestHost) Accept(uint64) bool           { return h.accept }
func pickerTestModel(t *testing.T) (StartupModel, *pickerTestHost) {
	t.Helper()
	h := &pickerTestHost{results: make(chan PickerResult, 10)}
	m := NewStartupModel(h, PickerConfig{Family: domain.ProviderOpenAI, Wire: "responses", Model: "gpt", CWD: "/here"})
	m = pickerUpdate(m, pickerStart{})
	m = pickerUpdate(m, PickerResult{Request: m.request})
	m = pickerUpdate(m, PickerResult{Request: m.request, ScopeCount: 2, Total: 2, Entries: []SessionEntry{
		{ServiceMatched: true, ThreadID: "01900000-0000-7000-8000-000000000001", Family: domain.ProviderOpenAI, Wire: "responses", Model: "gpt", CWD: "/here", UpdatedAt: time.Unix(0, 0)},
		{ThreadID: "01900000-0000-7000-8000-000000000002", Family: domain.ProviderAnthropic, Wire: "messages", Model: "Claude", CWD: "/else"},
	}})
	return m, h
}
func pickerUpdate(m StartupModel, msg tea.Msg) StartupModel {
	next, _ := m.Update(msg)
	return next.(StartupModel)
}
func pickerKey(m StartupModel, key tea.KeyType) StartupModel {
	return pickerUpdate(m, tea.KeyMsg{Type: key})
}

func TestPickerResumingDoesNotSubmitBufferedInputToChat(t *testing.T) {
	m, h := pickerTestModel(t)
	m = pickerKey(m, tea.KeyEnter)
	m = pickerUpdate(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("do not submit")})
	m = pickerKey(m, tea.KeyEnter)
	chat := resumeCandidate(t, m.request.ThreadID, "")
	session := chat.session.(*fakeChatSession)
	h.accept = true
	m = pickerUpdate(m, PickerResult{Request: m.request, Stage: PickerPrepared, Chat: &chat})
	m = pickerUpdate(m, PickerResult{Request: m.request, Stage: PickerActivated, Chat: &chat})
	if m.chat == nil || strings.Contains(m.View(), "do not submit") || len(session.submits) != 0 {
		t.Fatal("resuming input crossed into chat")
	}
	m = pickerUpdate(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("new draft")})
	if !strings.Contains(m.View(), "new draft") {
		t.Fatal("existing chat composer not delegated")
	}
}

func pickerRows(n int) []SessionEntry {
	rows := make([]SessionEntry, n)
	for i := range rows {
		rows[i] = SessionEntry{ServiceMatched: true, ThreadID: domain.ThreadID(fmt.Sprintf("01900000-0000-7000-8000-%012x", i+1)), Family: domain.ProviderOpenAI, Wire: "responses", Model: "gpt", CWD: "/here"}
	}
	return rows
}

func TestPickerTitlesSearchIndependentlyAndPreserveSelectionByID(t *testing.T) {
	m, host := pickerTestModel(t)
	rows := pickerRows(243)
	first, second := rows[18], rows[200]
	first.Title, second.Title = "Review PARSER", "Review Parser"
	second.ParentThreadID = first.ThreadID
	rows[200] = second
	m = resumeType(m, "REVIEW PARSER")
	if m.request.List.Search != "REVIEW PARSER" || m.request.ThreadID != "" {
		t.Fatal(m.request)
	}
	m = pickerUpdate(m, PickerResult{Request: m.request, ScopeCount: 243, Total: 2, Entries: []SessionEntry{first, second}})
	m = pickerKey(m, tea.KeyDown)
	m = pickerKey(m, tea.KeyCtrlR)
	m = pickerUpdate(m, PickerResult{Request: m.request})
	if m.request.List.Preferred != second.ThreadID || m.request.List.Search != "REVIEW PARSER" {
		t.Fatal("refresh lost identity", m.request)
	}
	second.Title = "Review Parser updated"
	m = pickerUpdate(m, PickerResult{Request: m.request, ScopeCount: 243, Total: 2, Entries: []SessionEntry{first, second}, Selected: 1})
	if !strings.Contains(m.View(), "Branch · Review Parser updated") {
		t.Fatal(m.View())
	}
	m = pickerKey(m, tea.KeyCtrlV)
	if r := host.requests[len(host.requests)-1]; r.Operation != PickerPreview || r.ThreadID != second.ThreadID || r.List.Position != 1 {
		t.Fatal(r)
	}
	m = pickerUpdate(m, PickerResult{Request: m.request, Preview: SessionPreview{ParentThreadID: first.ThreadID, Title: second.Title}})
	if !strings.Contains(m.View(), "Branch of: "+string(first.ThreadID)) {
		t.Fatal(m.View())
	}
	m = pickerKey(m, tea.KeyEsc)
	if !strings.Contains(m.View(), "2 of 2") {
		t.Fatal(m.View())
	}
	m = resumeType(m, "typo")
	m = pickerUpdate(m, PickerResult{Request: m.request, ScopeCount: 243})
	m = pickerKey(m, tea.KeyEnter)
	if !strings.Contains(m.View(), "No matching sessions") || m.phase != shellBrowsing {
		t.Fatal(m.View())
	}
	m = pickerKey(m, tea.KeyEsc)
	if m.request.List.Preferred != second.ThreadID || m.request.List.Search != "" {
		t.Fatal("empty result lost target")
	}
	m = pickerUpdate(m, PickerResult{Request: m.request, ScopeCount: 243, Total: 243, Selected: 200, Start: 200, Entries: rows[200:]})
	if !strings.Contains(m.View(), "201 of 243") || strings.Contains(m.View(), "Latest 200") {
		t.Fatal(m.View())
	}
	m = pickerKey(m, tea.KeyCtrlA)
	m = pickerUpdate(m, PickerResult{Request: m.request, ScopeCount: 1, Total: 1, Entries: []SessionEntry{first}})
	m = pickerKey(m, tea.KeyEnter)
	if m.request.ThreadID != first.ThreadID || m.request.List.Position != 0 {
		t.Fatal(m.request)
	}
}

func TestPickerPreviewPreservesListingSnapshot(t *testing.T) {
	m, host := pickerTestModel(t)
	entry, _ := m.picker.selection()
	entry.ServiceMatched, entry.CWD = false, "/elsewhere"
	entry.Title = domain.SessionTitle("列表 👩‍💻 " + strings.Repeat("a", 80) + "末端")
	m = pickerKey(m, tea.KeyCtrlA)
	m = pickerUpdate(m, PickerResult{Request: m.request, Total: 1, ScopeCount: 1, Entries: []SessionEntry{entry}})
	requests := len(host.requests)
	m = pickerKey(m, tea.KeyEnter)
	if len(host.requests) != requests || m.picker.confirm || !strings.Contains(m.View(), "service differs") {
		t.Fatal("a service mismatch allowed a cross-directory confirmation", m.View())
	}
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 15, Height: 9})
	view := m.View()
	if !strings.Contains(view, "> 列表 👩‍💻") || !strings.Contains(view, "…") || strings.Contains(view, "末端") {
		t.Fatalf("narrow list did not preserve visible title graphemes: %s", view)
	}
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 40, Height: 15})
	m = pickerKey(m, tea.KeyCtrlV)
	m = pickerUpdate(m, PickerResult{Request: m.request, Preview: SessionPreview{
		Title:    "预览 👩‍💻",
		Messages: []PreviewMessage{{Message: domain.SemanticMessage{Role: domain.SemanticAssistant, Text: "Visible body"}}},
	}})
	if view := m.View(); !strings.Contains(view, "预览 👩‍💻") || !strings.Contains(view, "Visible body") || strings.Contains(view, "列表") {
		t.Fatalf("preview showed a stale listing title: %s", view)
	}
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 12, Height: 7})
	m = pickerKey(m, tea.KeyPgDown)
	if !strings.Contains(strings.ReplaceAll(m.View(), "\n", ""), "Visible body") {
		t.Fatal("preview body lost after resize", m.View())
	}
	m = pickerKey(m, tea.KeyEsc)
	if m.picker.preview != nil || m.picker.previewText != "" || m.picker.anchor != entry.ThreadID || !strings.Contains(m.View(), "> 列表 👩‍💻") {
		t.Fatal("preview changed the picker snapshot or selection")
	}
}

func TestPickerWindowKeepsOutstandingMovement(t *testing.T) {
	m, h := pickerTestModel(t)
	rows := pickerRows(101)
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 80, Height: 16})
	m = pickerKey(m, tea.KeyCtrlA)
	m = pickerUpdate(m, PickerResult{Request: m.request, Entries: rows[:50], Selected: 48, Total: 101, ScopeCount: 101, HasMore: true})
	prefetch := m.request
	if m.picker.layout().rows != 8 || prefetch.List.Position != 50 || !strings.Contains(m.View(), "49 of 101") {
		t.Fatal(m.View(), prefetch)
	}
	for _, key := range []tea.KeyType{tea.KeyPgDown, tea.KeyPgDown, tea.KeyUp, tea.KeyEnter, tea.KeyTab, tea.KeyCtrlV} {
		m = pickerKey(m, key)
	}
	if m.request != prefetch || !strings.Contains(m.View(), "Locating") {
		t.Fatal(m.View(), h.requests)
	}
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 80, Height: 20})
	page := PickerResult{Request: prefetch, Start: 50, Entries: rows[50:100], Total: 101, HasMore: true}
	m = pickerUpdate(m, page)
	if m.picker.anchor != rows[63].ThreadID || !strings.Contains(m.View(), "64 of 101") {
		t.Fatal(m.View())
	}
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 80, Height: 16})
	m = pickerKey(m, tea.KeyCtrlA)
	m = pickerUpdate(m, PickerResult{Request: m.request, Entries: rows[50:51], Start: 50, Selected: 50, Total: 51, ScopeCount: 51})
	m = pickerKey(m, tea.KeyPgUp)
	pending := m.request
	m = pickerKey(m, tea.KeyPgDown)
	m = pickerUpdate(m, PickerResult{Request: pending, Error: "stale"})
	if !h.cancelled || m.picker.anchor != rows[50].ThreadID || strings.Contains(m.View(), "stale") {
		t.Fatal(m.View())
	}
	m = pickerKey(m, tea.KeyPgUp)
	m = pickerUpdate(m, PickerResult{Request: m.request, Error: "failed"})
	if m.picker.anchor != rows[50].ThreadID || !strings.Contains(m.View(), "Could not load") || m.awaiting {
		t.Fatal(m.View())
	}
	m = pickerKey(m, tea.KeyPgUp)
	m = pickerUpdate(m, PickerResult{Request: m.request, Entries: rows[:50], Total: 51, HasMore: true})
	if !strings.Contains(m.View(), "43 of 51") {
		t.Fatal(m.View())
	}
}

func TestPickerRefreshUsesFinalIntentAndConfirmsOldSnapshot(t *testing.T) {
	h := &pickerTestHost{}
	m := NewStartupModel(h, PickerConfig{})
	m = resumeType(m, "A")
	m = pickerUpdate(m, pickerStart{})
	m = pickerKey(m, tea.KeyCtrlA)
	m = pickerKey(m, tea.KeyCtrlR)
	if len(h.requests) != 1 || m.request.Operation != PickerRefresh {
		t.Fatal(h.requests)
	}
	m = pickerUpdate(m, PickerResult{Request: m.request, Warning: "storage-wide scan"})
	rows := pickerRows(51)
	if !m.request.All || m.request.List.Search != "A" || m.request.List.SnapshotID != 1 {
		t.Fatal(m.request)
	}
	page := PickerResult{Request: m.request, Entries: rows[:50], Total: 51, ScopeCount: 51, HasMore: true}
	m = pickerUpdate(m, page)
	m = resumeType(m, "B")
	late := m.request
	m = pickerKey(m, tea.KeyCtrlR)
	m = pickerKey(m, tea.KeyBackspace)
	m = pickerUpdate(m, PickerResult{Request: late, Error: "obsolete search"})
	m = pickerUpdate(m, PickerResult{Request: m.request, Error: "failed refresh"})
	if m.request.List.Search != "A" || m.request.List.SnapshotID != 1 || m.request == page.Request || m.picker.current {
		t.Fatal(m.request)
	}
	page.Request, page.Selected = m.request, 49
	m = pickerUpdate(m, page)
	if m.request.List.MatchID != page.Request.ID || !strings.Contains(m.View(), "Refresh failed") || !strings.Contains(m.View(), "storage-wide") {
		t.Fatal(m.View())
	}
	late = m.request
	m = pickerKey(m, tea.KeyCtrlV)
	m = pickerUpdate(m, PickerResult{Request: late, Error: "obsolete page"})
	if !m.picker.previewOpen || !strings.Contains(m.View(), "Loading preview") {
		t.Fatal(m.View())
	}
	late = m.request
	m = pickerKey(m, tea.KeyEsc)
	m = pickerUpdate(m, PickerResult{Request: late, Preview: SessionPreview{Title: "late"}})
	if !h.cancelled || m.picker.preview != nil {
		t.Fatal("late preview restored")
	}
	m = pickerKey(m, tea.KeyCtrlR)
	m = pickerUpdate(m, PickerResult{Request: m.request})
	m = pickerUpdate(m, PickerResult{Request: m.request, Error: "Search failed"})
	n := len(h.requests)
	for _, key := range []tea.KeyType{tea.KeyEnter, tea.KeyTab, tea.KeyCtrlV} {
		m = pickerKey(m, key)
	}
	if len(h.requests) != n || !strings.Contains(m.View(), "Previous results: All directories") || !strings.Contains(m.View(), "Search failed") {
		t.Fatal(m.View())
	}
}

func TestPickerTextAndNarrowConfirmation(t *testing.T) {
	m, h := pickerTestModel(t)
	m = resumeType(m, "enter")
	m = pickerUpdate(m, tea.KeyMsg{Type: tea.KeyEnter, Paste: true, Runes: []rune("/\r\n\t👩‍💻")})
	m = pickerKey(m, tea.KeyBackspace)
	if m.request.List.Search != "enter/   " || m.phase != shellBrowsing {
		t.Fatal(m.request)
	}
	m = resumeType(m, strings.Repeat("x", 244)+"末尾👀")
	q := m.request
	m = resumeType(m, "z")
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 20, Height: 10})
	if m.request != q || !strings.Contains(m.View(), "末尾👀") || !strings.Contains(m.View(), "Search is limited") {
		t.Fatal(m.View())
	}
	m = pickerKey(m, tea.KeyEsc)
	entry := pickerRows(1)[0]
	entry.CWD = "/elsewhere"
	m = pickerUpdate(m, PickerResult{Request: m.request, Entries: []SessionEntry{entry}, Total: 1, ScopeCount: 1})
	m = resumeType(m, strings.Repeat("x", 257))
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 32, Height: 7})
	m = pickerKey(m, tea.KeyEnter)
	m = pickerKey(m, tea.KeyTab)
	if !strings.Contains(m.View(), "> Continue") {
		t.Fatal(m.View())
	}
	m = pickerKey(pickerKey(m, tea.KeyPgDown), tea.KeyPgDown)
	end := m.View()
	m = pickerKey(m, tea.KeyUp)
	if m.View() == end || !strings.Contains(m.View(), "> Continue") {
		t.Fatal("confirmation could not scroll up from the bottom", m.View())
	}
	n := len(h.requests)
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 12, Height: 1})
	m = pickerKey(m, tea.KeyEnter)
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 70, Height: 20})
	m = pickerKey(m, tea.KeyEnter)
	if len(h.requests) != n || m.picker.confirm || m.phase != shellBrowsing {
		t.Fatal("invisible confirmation submitted")
	}
}
