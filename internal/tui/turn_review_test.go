package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type reviewQueries struct {
	browserQueries
	total int
}

func (f *reviewQueries) ListTurnChanges(_ context.Context, q protocol.TurnChangeQuery) (protocol.TurnChangePage, error) {
	p := protocol.TurnChangePage{Query: q, Total: f.total, Commands: f.total}
	for i := q.Start; i < min(q.Start+protocol.TurnChangePageSize, f.total); i++ {
		call := protocol.TranscriptListItem{
			Kind: domain.TranscriptCall, TurnID: q.TurnID, Cursor: protocol.TranscriptCursor{Sequence: uint64(i + 1)},
			Activity: protocol.ToolActivityPayload{Tool: protocol.ToolShell, InvocationID: fmt.Sprintf("018f1d8a-7b5c-7def-8123-%012x", i+1),
				Summary: fmt.Sprintf("echo %d", i+1), Status: "waiting"},
		}
		p.Items = append(p.Items, protocol.TurnChange{Call: call})
	}
	return p, nil
}

func openReview(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	m.editor.composer = composerWithText(t, "/changes")
	m, cmd := browserKey(t, m, tea.KeyEnter)
	if m.focus() != focusChanges || m.editor.composer.text != "" {
		t.Fatal("review not opened", m.View())
	}
	return m, cmd
}

func TestTurnReviewCoalescesAndChangesScope(t *testing.T) {
	m, _, s := browserModel(t)
	q := &reviewQueries{}
	m = m.WithTranscriptQueries(resumeThreadA, q).WithTurnReview("")
	m, _ = openReview(t, m)
	if !strings.Contains(m.View(), "No local turn") {
		t.Fatal(m.View())
	}
	start := protocol.NewTurnStarted()
	start.TurnID = mustApprovalRequested(t).TurnID
	m = updateModel(t, m, RuntimeEventMsg{Event: start})
	input, _ := domain.NewUserInput(domain.InputID(start.TurnID), "work")
	commit, _ := protocol.NewUserInputCommitted(input)
	commit.TurnID = start.TurnID
	m, read := updateModelWithCommand(t, m, RuntimeEventMsg{Event: commit})
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 24, Height: 10})
	if view := m.View(); !strings.Contains(view, "Refreshing") || !strings.Contains(view, "New turn") {
		t.Fatal(view)
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	for i := 0; i < 3; i++ {
		reply := read()
		q.total++
		activity := protocol.ToolActivityPayload{Tool: protocol.ToolShell, InvocationID: fmt.Sprintf("018f1d8a-7b5c-7def-8123-%012x", q.total), Summary: "echo", Status: "waiting"}
		event, err := protocol.NewToolReady(activity)
		if err != nil {
			t.Fatal(err)
		}
		event.TurnID = start.TurnID
		m = updateModel(t, m, RuntimeEventMsg{Event: event})
		m, read = updateModelWithCommand(t, m, reply)
		if read == nil || !strings.Contains(m.View(), "Refreshing") || m.history.review.page.Total != i {
			t.Fatal("lost intermediate snapshot", m.View())
		}
	}
	last := read().(changeReply)
	last.err = context.Canceled
	end := mustRuntimeCompleted(t)
	end.TurnID = start.TurnID
	m = updateModel(t, m, RuntimeEventMsg{Event: end})
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 24, Height: 10})
	m, read = updateModelWithCommand(t, m, last)
	if view := m.View(); read == nil || !strings.Contains(view, "Unavailable") || !strings.Contains(view, "New turn") || !strings.Contains(view, "Refreshing") || strings.Contains(view, "Reopen") {
		t.Fatal(view)
	}
	retry := read().(changeReply)
	failed := retry
	failed.err = context.Canceled
	if stopped, follow := updateModelWithCommand(t, m, failed); follow != nil || !strings.Contains(stopped.View(), "Reopen to retry") {
		t.Fatal("unexpected retry after final failure", stopped.View())
	}
	m = updateModel(t, m, retry)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(m.View(), "3 commands") || !strings.Contains(m.View(), "unconfirmed") {
		t.Fatal(m.View())
	}
	bad := *m.history.review.page
	bad.Commands--
	if bad.Validate() == nil {
		t.Fatal("accepted more commands than the turn total")
	}
	m, read = browserKey(t, m, tea.KeyEnter)
	old := read()
	start.TurnID = domain.TurnID(resumeThreadB)
	m = updateModel(t, m, RuntimeEventMsg{Event: start})
	m = updateModel(t, m, old)
	if m.history.detailOpen || !strings.Contains(m.View(), "New turn") || !strings.Contains(m.View(), "No Patch") {
		t.Fatal(m.View())
	}
	m, stop := browserKey(t, m, tea.KeyCtrlC)
	stop()
	if m.history.review.open || s.interrupts != 1 || s.lastInterruptedTurn != start.TurnID || len(s.submits) != 0 {
		t.Fatal("wrong interrupt target")
	}
}

func TestTurnReviewKeepsDetailAcrossApprovalAndPageBoundary(t *testing.T) {
	m, _, _ := browserModel(t)
	q := &reviewQueries{total: 50}
	approval := mustApprovalRequested(t)
	m = m.WithTranscriptQueries(resumeThreadA, q).WithTurnReview(approval.TurnID)
	m.activeTurnID, m.state = approval.TurnID, stateStreaming
	m, read := openReview(t, m)
	m = updateModel(t, m, read())
	question := questionUIEvent(t, 1)
	question.TurnID = m.activeTurnID
	for _, block := range []protocol.Event{question, hookUIRequest(t, m)} {
		overlay := updateModel(t, m, RuntimeEventMsg{Event: block})
		overlay, _ = browserKey(t, overlay, tea.KeyUp)
		if (overlay.focus() != focusQuestion && overlay.focus() != focusHookTrust) || overlay.history.review.selected != 49 {
			t.Fatal("blocking decision leaked navigation")
		}
	}
	m, read = browserKey(t, m, tea.KeyEnter)
	old := read()
	m, read = browserKey(t, m, tea.KeyRight)
	if read != nil || !strings.Contains(m.View(), "Result not confirmed") {
		t.Fatal("read ahead of the pending call", m.View())
	}
	a := m.history.review.page.Items[49].Call.Activity
	a.Status = "running"
	started, err := protocol.NewToolStarted(a)
	if err != nil {
		t.Fatal(err)
	}
	started.TurnID = approval.TurnID
	q.total++
	m, read = updateModelWithCommand(t, m, RuntimeEventMsg{Event: started})
	m = updateModel(t, m, RuntimeEventMsg{Event: approval})
	m = updateModel(t, m, old)
	if m.history.browser.page != nil || m.focus() != focusApproval {
		t.Fatal("stale body or approval lost")
	}
	snapshot := read().(changeReply)
	call := &snapshot.page.Items[49].Call
	call.ExecutionAdmitted = true
	call.Activity.Status, call.Activity.Code, call.Activity.ExitKnown = "success", "ok", true
	m, detail := updateModelWithCommand(t, m, snapshot)
	m = updateModel(t, m, detail())
	m, _ = browserKey(t, m, tea.KeyUp)
	m = updateModel(t, m, approvalDeniedMsg(t, approval.TurnID))
	if !m.history.detailOpen || !strings.Contains(m.View(), "frozen new") || !strings.Contains(m.View(), "echo 50") {
		t.Fatal(m.View())
	}
	m, _ = browserKey(t, m, tea.KeyEsc)
	if !strings.Contains(m.View(), "50/51 · More below") {
		t.Fatal(m.View())
	}
	m, read = browserKey(t, m, tea.KeyDown)
	m = updateModel(t, m, read())
	if !strings.Contains(m.View(), "51/51") || m.history.review.pinned || len(m.history.browser.cache) > 4 {
		t.Fatal("not following last page", m.View())
	}
	m, read = browserKey(t, m, tea.KeyPgUp)
	stale := read()
	m, _ = browserKey(t, m, tea.KeyEsc)
	m = updateModel(t, m, stale)
	if m.history.review.open || m.history.review.request != nil {
		t.Fatal("page read survived exit")
	}
}

func checkedReviewSnapshot(reply changeReply, sequence uint64) changeReply {
	applyCheckSnapshot(&reply.page.Items[0].Call, sequence)
	reply.page.Items[0].Rewritten = true
	return reply
}

func applyCheckSnapshot(call *protocol.TranscriptListItem, sequence uint64) {
	call.DetailSequence, call.ExecutionAdmitted = sequence, true
	call.Activity.Status, call.Activity.Code, call.Activity.ExitKnown = "success", "ok", true
	digest := strings.Repeat("b", 64)
	target, _ := domain.NewToolHookTarget(call.Activity.InvocationID, domain.HookExec)
	ref, _ := domain.NewHookReference(domain.HookSourceProject, domain.HookPostToolUse, domain.HookFeedbackNone, digest, "check", digest, 4)
	call.PostHook = &protocol.HookActivityPayload{Target: target, PlanDigest: digest, Reference: ref, State: protocol.HookActivityChecking, Code: domain.HookOK}
	preRef, _ := domain.NewHookReference(domain.HookSourceProject, domain.HookPreToolUse, domain.HookFeedbackNone, digest, "rewrite", digest, 4)
	input, _ := protocol.NewPreInputProjection(protocol.PreInputSelected, 8, digest, call.Activity.Summary)
	call.PreHook = &protocol.HookActivityPayload{Target: target, PlanDigest: digest, Reference: preRef, State: protocol.HookActivityState(domain.HookContinue), Code: domain.HookOK, PreInput: input}
	if sequence == 12 {
		call.PostHook.State, call.PostHook.Code = protocol.HookActivityCompleted, domain.HookExitFailed
	}
}

func TestTurnReviewBindsCheckAfterNavigation(t *testing.T) {
	m, _, _ := browserModel(t)
	turn := mustApprovalRequested(t).TurnID
	m = m.WithTranscriptQueries(resumeThreadA, &reviewQueries{total: 1}).WithTurnReview(turn)
	m.activeTurnID, m.state = turn, stateStreaming
	m, list := openReview(t, m)
	// 先缓存尚无检查的输入。列表先看到首个检查，用户切到检查后才收到通知。
	m.history.review.dirty = true
	m, list = updateModelWithCommand(t, m, list())
	m, input := browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, input())
	m, rebound := updateModelWithCommand(t, m, checkedReviewSnapshot(list().(changeReply), 10))
	if rebound == nil || m.history.browser.page != nil {
		t.Fatal("first check retained unbound input")
	}
	lateInput := rebound()
	m, check := browserKey(t, m, tea.KeyRight)
	m = updateModel(t, m, check())
	notice, err := protocol.NewHookActivity(*m.history.browser.items[0].PreHook)
	if err != nil {
		t.Fatal(err)
	}
	notice.TurnID = turn
	m, list = updateModelWithCommand(t, m, RuntimeEventMsg{Event: notice})
	m = updateModel(t, m, lateInput)
	m = updateModel(t, m, checkedReviewSnapshot(list().(changeReply), 10))
	if page := m.history.browser.page; page == nil || page.body.DetailSequence != 8 {
		t.Fatal("late notification or input displaced the check")
	}
	m, input = browserKey(t, m, tea.KeyLeft)
	if input == nil {
		t.Fatal("reused cached input from before the first check")
	}
	m = updateModel(t, m, input())
	m, _ = browserKey(t, m, tea.KeyEsc)
	m, result := browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, result())
	m, prior := browserKey(t, m, tea.KeyRight)
	late := prior().(transcriptReply)
	late.err = protocol.TranscriptChanged
	m, _ = browserKey(t, m, tea.KeyLeft)
	id := m.history.browser.items[0].Activity.InvocationID
	event, err := protocol.NewPostHookCommitted(protocol.PostHookCommittedPayload{
		InvocationID: id, PlanDigest: strings.Repeat("b", 64), DetailSequence: 11, Phase: protocol.PostHookFinished,
	})
	if err != nil {
		t.Fatal(err)
	}
	event.TurnID = turn
	m, list = updateModelWithCommand(t, m, RuntimeEventMsg{Event: event})
	m, old := browserKey(t, m, tea.KeyRight)
	if old != nil || !m.history.review.reloadDetail {
		t.Fatal("requested the obsolete check")
	}
	m.history.review.dirty = true // 另一项提交仍需要下一次列表刷新。
	m, batch := updateModelWithCommand(t, m, checkedReviewSnapshot(list().(changeReply), 11))
	if !m.history.browser.loading || m.history.browser.requested.detailSequence != 11 {
		t.Fatal("unrelated refresh blocked the confirmed check")
	}
	m = updateModel(t, m, late)
	var next changeReply
	for _, read := range batch().(tea.BatchMsg) {
		switch reply := read().(type) {
		case transcriptReply:
			m = updateModel(t, m, reply)
		case changeReply:
			next = reply
		}
	}
	if page := m.history.browser.page; page == nil || page.body.DetailSequence != 11 || m.history.browser.errorText != "" {
		t.Fatal("late error displaced the confirmed check")
	}
	// 下一次刷新先读到更新的检查，随后才收到对应通知。
	m, newer := updateModelWithCommand(t, m, checkedReviewSnapshot(next, 12))
	if newer == nil {
		t.Fatal("new check from list ignored")
	}
	m = updateModel(t, m, newer())
	m.history.reviewCheckCommitted(id, protocol.TranscriptPostHooks, 12, false)
	if m.history.browser.page == nil || m.history.review.reloadDetail {
		t.Fatal("late commit invalidated the current page")
	}
	for _, width := range []int{36, 24} {
		if width == 24 {
			m, _ = browserKey(t, m, tea.KeyEsc)
		}
		m = updateModel(t, m, tea.WindowSizeMsg{Width: width, Height: 10})
		if view := m.View(); !strings.Contains(view, "normal exit 0") || !strings.Contains(view, "Post failed Rewritten") {
			t.Fatal(view)
		}
	}
}

func TestTurnReviewInputBeforeCheckNotice(t *testing.T) {
	m, _, _ := browserModel(t)
	turn := mustApprovalRequested(t).TurnID
	m = m.WithTranscriptQueries(resumeThreadA, &reviewQueries{total: 1}).WithTurnReview(turn)
	m.activeTurnID, m.state = turn, stateStreaming
	m, list := openReview(t, m)
	m = updateModel(t, m, list())
	m, read := browserKey(t, m, tea.KeyEnter)
	// 宿主已安装首个检查，旧输入读取先发现变化。
	stale := read().(transcriptReply)
	stale.err = protocol.TranscriptChanged
	m, list = updateModelWithCommand(t, m, stale)
	if list == nil || m.history.browser.page != nil {
		t.Fatal("changed input did not refresh the list")
	}
	snapshot := checkedReviewSnapshot(list().(changeReply), 10)
	m, read = updateModelWithCommand(t, m, snapshot)
	m = updateModel(t, m, read())
	if !strings.Contains(m.View(), "Original request O") {
		t.Fatal(m.View())
	}
	m, _ = browserKey(t, m, tea.KeyEsc)
	m, read = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, read())
	m, _ = browserKey(t, m, tea.KeyEsc)
	notice, _ := protocol.NewHookActivity(*snapshot.page.Items[0].Call.PreHook)
	notice.TurnID = turn
	m, list = updateModelWithCommand(t, m, RuntimeEventMsg{Event: notice})
	m = updateModel(t, m, checkedReviewSnapshot(list().(changeReply), 10))
	m, read = browserKey(t, m, tea.KeyEnter)
	if view := m.View(); read != nil || !strings.Contains(view, "Original request O") || strings.Contains(view, "collapsed") {
		t.Fatal("late notice evicted the confirmed input", view)
	}
}

func TestTurnReviewKeepsResultAheadOfEvents(t *testing.T) {
	m, _, _ := browserModel(t)
	turn := mustApprovalRequested(t).TurnID
	m = m.WithTranscriptQueries(resumeThreadA, &reviewQueries{total: 1}).WithTurnReview(turn)
	m.activeTurnID, m.state = turn, stateStreaming
	m, list := openReview(t, m)
	first := list().(changeReply)
	a := first.page.Items[0].Call.Activity
	first.page.Items[0].Call.ExecutionAdmitted = true
	ready, _ := protocol.NewToolReady(a)
	ready.TurnID = turn
	m = updateModel(t, m, RuntimeEventMsg{Event: ready})
	m, list = updateModelWithCommand(t, m, first)
	m, input := browserKey(t, m, tea.KeyEnter)
	stale := input().(transcriptReply)
	stale.err = protocol.TranscriptChanged
	m, pending := browserKey(t, m, tea.KeyRight)
	if pending != nil || !strings.Contains(m.View(), "Result not confirmed") {
		t.Fatal("admission exposed a result", m.View())
	}
	snapshot := list().(changeReply)
	call := &snapshot.page.Items[0].Call
	call.ExecutionAdmitted = true
	call.Activity.Status, call.Activity.Code, call.Activity.ExitKnown = "success", "ok", true
	m, result := updateModelWithCommand(t, m, snapshot)
	if result == nil {
		t.Fatal("committed result did not replace pending read")
	}
	m = updateModel(t, m, result())
	m = updateModel(t, m, stale)
	m, _ = browserKey(t, m, tea.KeyDown)
	a.Status = "running"
	started, _ := protocol.NewToolStarted(a)
	terminal, err := protocol.NewToolTerminal(protocol.ToolTerminalPayload{ToolActivityPayload: call.Activity, ResultPreview: "frozen old"})
	if err != nil {
		t.Fatal(err)
	}
	// Ctrl+O 也可能在收到启动通知前就读到同一调用的终态。
	browser, _, _ := browserModel(t)
	browser.activeTurnID, browser.state = turn, stateStreaming
	// 缩短正文区，确保仍能实际向下滚动一行。
	browser = updateModel(t, browser, tea.WindowSizeMsg{Width: 80, Height: 8})
	main := protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{*call}}
	applyCheckSnapshot(&main.Items[0], 10)
	main.Items[0].PreHook = nil
	main.Items[0].Preview = "frozen old"
	browser = updateModel(t, browser, mainTranscriptReply{generation: browser.history.main.generation, page: main})
	browser, read := browserKey(t, browser, tea.KeyCtrlO)
	page := read().(transcriptReply)
	page.page.list = main
	browser = updateModel(t, browser, page)
	browser, read = browserKey(t, browser, tea.KeyEnter)
	browser = updateModel(t, browser, read())
	browser, _ = browserKey(t, browser, tea.KeyDown)
	for _, event := range []protocol.Event{started, terminal} {
		event.TurnID = turn
		browser, read = updateModelWithCommand(t, browser, RuntimeEventMsg{Event: event})
		if read != nil || browser.history.detailScroll != 1 || !strings.Contains(browser.View(), "Shell · exit 0") || !strings.Contains(browser.View(), "frozen old") {
			t.Fatal("late activity replaced transcript result", browser.View())
		}
		if rows := browser.history.visibleTranscript(); len(rows) != 1 || !rows[0].activity.ExitKnown || rows[0].preview != "frozen old" || !rows[0].cursor.Valid() {
			t.Fatal("late activity replaced the committed main row")
		}
		m, list = updateModelWithCommand(t, m, RuntimeEventMsg{Event: event})
		reply := list().(changeReply)
		reply.page = snapshot.page
		m, result = updateModelWithCommand(t, m, reply)
		if result != nil || m.history.detailScroll != 1 || !strings.Contains(m.View(), "frozen old") {
			t.Fatal("late activity reset a confirmed result", m.View())
		}
	}
	// 工具已结束，后置检查仍可失败。迟到的开始活动不能重新打开检查。
	browser, _ = browserKey(t, browser, tea.KeyCtrlO)
	post := *main.Items[0].PostHook
	checking, _ := protocol.NewHookActivity(post)
	completed, _ := protocol.NewPostHookCommitted(protocol.PostHookCommittedPayload{
		InvocationID: a.InvocationID, PlanDigest: post.PlanDigest, Phase: protocol.PostHookCompleted, DetailSequence: 12,
	})
	post.State, post.Code = protocol.HookActivityCompleted, domain.HookExitFailed
	failed, _ := protocol.NewHookActivity(post)
	for _, event := range []protocol.Event{completed, failed, checking} {
		event.TurnID = turn
		browser = updateModel(t, browser, RuntimeEventMsg{Event: event})
	}
	if view := browser.View(); !strings.Contains(view, "checks failed") || !strings.Contains(view, "frozen old") {
		t.Fatal("post check did not advance independently", view)
	}
}

func TestTurnReviewKeepsInputAcrossCheck(t *testing.T) {
	for _, loading := range []bool{false, true} {
		checkTurnReviewInput(t, loading)
	}
}

func checkTurnReviewInput(t *testing.T, loading bool) {
	t.Helper()
	m, _, _ := browserModel(t)
	q := &reviewQueries{total: 1}
	turn := mustApprovalRequested(t).TurnID
	m = m.WithTranscriptQueries(resumeThreadA, q).WithTurnReview(turn)
	// 审阅前发出的补读，分别在结果展示后和从前置检查返回的途中交付。
	answer := protocol.TranscriptListItem{Cursor: protocol.TranscriptCursor{Sequence: 9}, Kind: domain.TranscriptAssistant, TurnID: turn, Text: "summary", More: true}
	m, body := updateModelWithCommand(t, m, mainTranscriptReply{generation: m.history.main.generation, page: protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{answer}}})
	m, list := openReview(t, m)
	snapshot := checkedReviewSnapshot(list().(changeReply), 10)
	call := &snapshot.page.Items[0].Call
	call.PostHook, call.DetailSequence = nil, call.PreHook.PreInput.Sequence()
	call.Activity.StdoutBytes = 200000
	call.Stdout = protocol.ToolOutputSummary{Status: "partial", Reason: "stream_limit", Readable: true, SavedBytes: 100000, ObservedBytes: 200000}
	m = updateModel(t, m, snapshot)
	for _, key := range []tea.KeyType{tea.KeyEnter, tea.KeyLeft, tea.KeyRight, tea.KeyLeft, tea.KeyRight} {
		var read tea.Cmd
		m, read = browserKey(t, m, key)
		if loading && key == tea.KeyRight && body != nil {
			if read == nil || !strings.Contains(m.View(), "Original request O") {
				t.Fatal("expected cached input during result read")
			}
			m, body = updateModel(t, m, body()), nil
			if !strings.Contains(m.View(), "Original request O") {
				t.Fatal("late body displaced input before result arrived", m.View())
			}
		}
		if read != nil {
			m = updateModel(t, m, read())
		}
		if !loading && key == tea.KeyEnter {
			m = updateModel(t, m, body())
		}
		if key == tea.KeyLeft && m.history.browser.source != protocol.TranscriptPreHooks {
			t.Fatal("missing pre-check")
		}
		if key != tea.KeyLeft && (!strings.Contains(m.View(), "Original request O") || q.inputs != 1 || q.reads != 0 || len(m.history.browser.cache) != 4) {
			t.Fatal("lost input or prefetched a displaced stream", q.inputs, q.reads, m.View())
		}
	}
	if loading {
		m, _ = browserKey(t, m, tea.KeyEsc)
		m, restore := browserKey(t, m, tea.KeyEsc)
		if restore == nil || !strings.Contains(updateModel(t, m, restore()).View(), "frozen new") {
			t.Fatal("deferred body was not restored on exit")
		}
		return
	}
	reply := mainTranscriptReply{page: protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{*call}}}
	for _, seq := range []uint64{11, 12} {
		next, _ := m.replaceMain(seq)
		m = next.(Model)
		reply.generation = m.history.main.generation
		reply.page.Items = append([]protocol.TranscriptListItem{{
			Cursor: protocol.TranscriptCursor{Sequence: seq}, Kind: domain.TranscriptAssistant, TurnID: turn, Text: "next",
		}}, reply.page.Items...)
		m = updateModel(t, m, reply)
		if !strings.Contains(m.View(), "Original request O") || q.inputs != 1 || len(m.history.browser.cache) != 4 {
			t.Fatal("main page replacement displaced the displayed input", seq, m.View())
		}
	}
	m, read := browserKey(t, m, tea.KeyRight)
	m = updateModel(t, m, read())
	if q.reads != 1 || !strings.Contains(m.View(), "stdout new") {
		t.Fatal("explicit output unavailable", m.View())
	}

	// 首屏比详情晚到时，输入和保存流已经同时预取。
	late, _, _ := browserModel(t)
	host := &reviewQueries{total: 1}
	late = late.WithTranscriptQueries(resumeThreadA, host).WithTurnReview(turn)
	late, list = openReview(t, late)
	first := list().(changeReply)
	first.page = snapshot.page
	late = updateModel(t, late, first)
	late, read = browserKey(t, late, tea.KeyEnter)
	late = updateModel(t, late, read())
	late = updateModel(t, late, late.initialTranscriptQuery()())
	if host.inputs != 1 || host.reads != 1 || len(late.history.browser.cache) != 4 || !strings.Contains(late.View(), "Original request O") {
		t.Fatal("first main page evicted input ahead of saved output", late.View())
	}
}

func TestTurnReviewShortSavedOutput(t *testing.T) {
	m, q, _ := browserModel(t)
	calls, _ := q.ListTranscript(t.Context(), protocol.TranscriptListQuery{})
	call := calls.Items[0]
	call.ExecutionAdmitted, call.ModelShortened = true, true
	m = m.WithTranscriptQueries(resumeThreadA, &reviewQueries{total: 1}).WithTurnReview(call.TurnID)
	m, list := openReview(t, m)
	snapshot := list().(changeReply)
	snapshot.page.Items[0].Call = call
	m = updateModel(t, m, snapshot)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 36, Height: 10})
	m, result := browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, result())
	m, _ = browserKey(t, m, tea.KeyRight)
	if view := m.View(); !strings.Contains(view, "stdout · partial prefix") || !strings.Contains(view, "More saved content") || !strings.Contains(view, "Tab: stream") {
		t.Fatal(view)
	}
	m, stderr := browserKey(t, m, tea.KeyTab)
	page := stderr().(transcriptReply)
	page.page.output = protocol.ToolOutputPage{Text: "ok\n", NextOffset: 3, StoredBytes: 3, StoredEOF: true, SourceComplete: true}
	m = updateModel(t, m, page)
	if view := m.View(); !strings.Contains(view, "stderr · complete") || !strings.Contains(view, "End of saved content") {
		t.Fatal(view)
	}
}

func TestTurnReviewResumesVisibleAnswerOnExit(t *testing.T) {
	m, _, _ := browserModel(t)
	turn := mustApprovalRequested(t).TurnID
	m = m.WithTranscriptQueries(resumeThreadA, &reviewQueries{total: 1}).WithTurnReview(turn)
	m, list := openReview(t, m)
	m = updateModel(t, m, list())
	m, detail := browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, detail())
	reply := mainTranscriptReply{generation: m.history.main.generation}
	for _, sequence := range []uint64{12, 11} {
		reply.page.Items = append(reply.page.Items, protocol.TranscriptListItem{
			Cursor: protocol.TranscriptCursor{Sequence: sequence}, Kind: domain.TranscriptAssistant, TurnID: turn, Text: "summary", More: true,
		})
	}
	m, cmd := updateModelWithCommand(t, m, reply)
	if cmd != nil || m.history.main.hydrating {
		t.Fatal("detail allowed a competing body read")
	}
	m, back := browserKey(t, m, tea.KeyEsc)
	m, body := browserKey(t, m, tea.KeyEsc)
	if back != nil || body == nil {
		t.Fatal("returning to chat did not hydrate the answer")
	}
	m, body = updateModelWithCommand(t, m, body())
	if body == nil {
		t.Fatal("second visible answer was skipped")
	}
	m = updateModel(t, m, body())
	if view := m.View(); strings.Count(view, "frozen new") != 2 {
		t.Fatal(view)
	}
	// 两份正文与主线、审阅列表占满四页。打开详情会逐出一份可见正文。
	m, list = openReview(t, m)
	m = updateModel(t, m, list())
	m, detail = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, detail())
	m, _ = browserKey(t, m, tea.KeyEsc)
	m, body = browserKey(t, m, tea.KeyEsc)
	if body == nil {
		t.Fatal("evicted answer was skipped on return")
	}
	m, body = updateModelWithCommand(t, m, body())
	if view := m.View(); body != nil || strings.Count(view, "frozen new") != 2 || len(m.history.browser.cache) > 4 {
		t.Fatal("visible bodies did not settle", view)
	}
}

func TestTurnReviewReturnsToCachedMarkdown(t *testing.T) {
	m, _, _ := browserModel(t)
	turn := mustApprovalRequested(t).TurnID
	m = m.WithTranscriptQueries(resumeThreadA, &reviewQueries{total: 1}).WithTurnReview(turn)
	reply := mainTranscriptReply{generation: m.history.main.generation}
	for sequence := uint64(8); sequence > 4; sequence-- {
		reply.page.Items = append(reply.page.Items, protocol.TranscriptListItem{
			Cursor: protocol.TranscriptCursor{Sequence: sequence}, Kind: domain.TranscriptAssistant, TurnID: turn, Text: "summary", More: sequence == 5,
		})
	}
	reply.page.Items = append(reply.page.Items, protocol.TranscriptListItem{
		Cursor: protocol.TranscriptCursor{Sequence: 4}, Kind: domain.TranscriptUser, TurnID: turn, InputID: domain.InputID(turn), Text: "question",
	})
	partial := reply
	partial.page.Items = reply.page.Items[1:]
	m, body := updateModelWithCommand(t, m, partial)
	m = updateModel(t, m, body())
	m, _ = browserKey(t, m, tea.KeyPgUp)
	m, list := openReview(t, m)
	m = updateModel(t, m, list())
	m, detail := browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, detail())
	// 锚点在用户问题上。第四条回答抵达时，已缓存的第一条正文仍应可见。
	main, _ := m.replaceMain(8)
	m = main.(Model)
	reply.generation = m.history.main.generation
	m = updateModel(t, m, reply)
	m, _ = browserKey(t, m, tea.KeyEsc)
	m, body = browserKey(t, m, tea.KeyEsc)
	if view := m.View(); body != nil || !strings.Contains(view, "question") || !strings.Contains(view, "frozen new") || strings.Contains(view, "Markdown collapsed") {
		t.Fatal("cached answer was lost on return", view)
	}

	// 第五条回答占据屏尾。回看时第一条回答才补齐，此前没有缓存排版。
	m, _, _ = browserModel(t)
	m = m.WithTranscriptQueries(resumeThreadA, &reviewQueries{total: 1}).WithTurnReview(turn)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 13})
	reply.generation = m.history.main.generation
	reply.page.Items = append([]protocol.TranscriptListItem{{
		Cursor: protocol.TranscriptCursor{Sequence: 9}, Kind: domain.TranscriptAssistant, TurnID: turn, Text: strings.Repeat("offscreen\n\n", 4),
	}}, reply.page.Items...)
	m = updateModel(t, m, reply)
	m, body = browserKey(t, m, tea.KeyPgUp)
	m = updateModel(t, m, body())
	if view := m.View(); !strings.Contains(view, "frozen new") {
		t.Fatal("visible answer was collapsed after hydration", view)
	}
	m, list = openReview(t, m)
	m = updateModel(t, m, list())
	m, body = browserKey(t, m, tea.KeyEsc)
	if view := m.View(); body != nil || !strings.Contains(view, "question") || !strings.Contains(view, "frozen new") || len(m.history.markdown.entries) > 4 {
		t.Fatal("newly visible answer lost its layout", view)
	}
	// 再次交接时屏外增加一条回答，首帧仍须按可见行选择排版。
	main, _ = m.replaceMain(10)
	m = main.(Model)
	reply.generation = m.history.main.generation
	reply.page.Items = append([]protocol.TranscriptListItem{{
		Cursor: protocol.TranscriptCursor{Sequence: 10}, Kind: domain.TranscriptAssistant, TurnID: turn, Text: "newest",
	}}, reply.page.Items...)
	m, body = updateModelWithCommand(t, m, reply)
	if view := m.View(); body != nil || !strings.Contains(view, "question") || !strings.Contains(view, "frozen new") {
		t.Fatal("handoff lost a visible answer", view)
	}
}

func TestTurnReviewRetiresWithoutBlockingHandoff(t *testing.T) {
	m, _, s := browserModel(t)
	m.editor.composer = composerWithText(t, "/changes")
	m, _ = browserKey(t, m, tea.KeyEnter)
	if m.history.review.open || m.editor.composer.text != "/changes" || len(s.submits) != 0 || !strings.Contains(m.errorSummary, "unavailable") {
		t.Fatal("missing host was not handled locally")
	}
	q := &reviewQueries{total: 1}
	turn := mustApprovalRequested(t).TurnID
	m = m.WithTranscriptQueries(resumeThreadA, q).WithTurnReview(turn)
	m, read := openReview(t, m)
	old := read()
	m, _ = browserKey(t, m, tea.KeyCtrlC)
	m, read = openReview(t, m)
	m = updateModel(t, m, old)
	if m.history.review.request == nil || m.history.review.page != nil {
		t.Fatal("reopen accepted an expired reply")
	}
	reopened := read()
	m = m.WithTranscriptQueries(resumeThreadB, q).WithTurnReview(turn)
	m = m.WithTranscriptQueries(resumeThreadA, q).WithTurnReview(turn)
	main := m.history.main.request
	m, read = openReview(t, m)
	for _, msg := range []tea.Msg{old, reopened} {
		m = updateModel(t, m, msg)
	}
	if m.history.review.request == nil || m.history.review.page != nil {
		t.Fatal("mounted an expired page")
	}
	m = updateModel(t, m, read())
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 18, Height: 5})
	m, _ = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("secret"), Paste: true})
	if m.history.detailOpen || m.editor.composer.text != "" {
		t.Fatal("activated invisible target or leaked paste")
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, read = browserKey(t, m, tea.KeyEnter)
	m, _ = browserKey(t, m, tea.KeyEsc)
	m, _ = browserKey(t, m, tea.KeyEsc)
	m.handoffEnabled = true
	m.creation.returnPath = "Return to source"
	m.creation.wrap(80)
	if got := updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlG}); got.handoffNotice != m.creation.returnPath {
		t.Fatal("source blocked")
	}
	m.editor.composer = composerWithText(t, "/resume")
	m, _ = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, read())
	if m.handoffIntent == nil || m.history.main.request != main || m.history.browser.page != nil || s.interrupts != 0 {
		t.Fatal("retired detail affected chat", m.errorSummary)
	}
}
