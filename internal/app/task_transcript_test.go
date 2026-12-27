package app

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func TestTaskTranscriptDetailsRemainFrozenAfterReplacementAndClear(t *testing.T) {
	thread := domain.ThreadID("01900000-0000-7000-8000-000000000001")
	sid := domain.SessionID("01900000-0000-7000-8000-000000000002")
	turn := domain.TurnID("01900000-0000-7000-8000-000000000003")
	var entries []session.ToolHistoryEntry
	projector := &taskTranscriptProjector{view: domain.TranscriptView{Provider: domain.ProviderOpenAI}}
	var commits []session.NativeCommitRecord
	for i, label := range []string{"任务 A", "失败候选 B", ""} {
		var items []domain.TaskStep
		if label != "" {
			step, _ := domain.NewTaskStep(label, "", domain.TaskPending)
			items = []domain.TaskStep{step}
		}
		update, _ := domain.NewTaskUpdate(items, "说明 "+label)
		input, _ := tool.NewTaskInput(tool.TaskProfileUpdatePlan, update)
		ready, _ := tool.NewTaskReadyCall(tool.ProviderCallID("task-"+string(rune('a'+i))), input)
		id, _ := tool.GenerateInvocationID()
		inv, _ := tool.NewInvocation(id, ready)
		task, _ := inv.Task()
		result, _ := tool.NewTaskInvocationResult(task)
		if i == 1 {
			result = tool.NewInvocationErrorResult(inv, tool.ResultError, "result_budget_exceeded", "Task not updated")
		}
		origin, _ := tool.NewToolCallOrigin(sid, thread, turn, uint32(i), 0)
		seq := uint64(i*5 + 4)
		admission, _ := tool.NewExecutionAdmission(id, seq+1)
		entries = append(entries, session.ToolHistoryEntry{Origin: origin, TurnID: turn, SampleIndex: uint32(i), NativeSequence: seq - 2, Sequence: seq, ResultSequence: seq + 2, Invocation: inv, Admission: admission, Result: result, HasResult: true})
		anchor, _ := domain.NewTranscriptCall(domain.TranscriptPosition{Entry: uint64(i)}, turn, string(inv.ProviderCallID()), "update_plan")
		projector.view.Items = append(projector.view.Items, anchor)
		commits = append(commits, session.NativeCommitRecord{Sequence: seq - 2})
	}
	projector.end = uint64(len(commits))
	q := newTranscriptQueries(thread, nil)
	defer q.Close()
	requireNoError(t, q.bindTranscript(projector, mustAppToolCatalog(t), commits, entries, nil))
	page, err := q.ListTranscript(context.Background(), protocol.TranscriptListQuery{Mode: protocol.TranscriptDetail, ThreadID: thread, Limit: 10})
	if err != nil || len(page.Items) != 3 {
		t.Fatal("task list projection", err)
	}
	if update, applied := entries[len(entries)-1].Result.TaskUpdate(); !applied || update.Counts().Total != 0 {
		t.Fatal("latest task result does not clear its list")
	}
	for _, item := range page.Items {
		input, err := q.ReadTranscriptBody(context.Background(), protocol.TranscriptBodyQuery{ThreadID: thread, Cursor: item.Cursor, Source: protocol.TranscriptInput, Limit: 65536})
		requireNoError(t, err)
		result, err := q.ReadTranscriptBody(context.Background(), protocol.TranscriptBodyQuery{ThreadID: thread, Cursor: item.Cursor, Source: protocol.TranscriptResult, Limit: 65536})
		requireNoError(t, err)
		if strings.Contains(input.Text, `"profile"`) || !strings.Contains(input.Text, `"plan"`) {
			t.Fatal("detail lost real facade", input.Text)
		}
		if strings.Contains(input.Text, "任务 A") {
			if !strings.Contains(result.Text, "任务 A") || strings.Contains(result.Text, "失败候选 B") || !strings.Contains(result.Text, "说明 任务 A") {
				t.Fatal("old detail followed current state", result.Text)
			}
		} else if strings.Contains(input.Text, "失败候选 B") {
			if strings.Contains(result.Text, `"update"`) || strings.Contains(result.Text, "失败候选 B") || !strings.Contains(result.Text, "result_budget_exceeded") {
				t.Fatal("failure candidate claimed applied", result.Text)
			}
		} else if !strings.Contains(result.Text, `"items":[]`) {
			t.Fatal("frozen clear missing", result.Text)
		}
	}
}

// taskTranscriptProjector 提供测试冻结的可见条目和实际提交数。
type taskTranscriptProjector struct {
	view domain.TranscriptView
	end  uint64
}

func (p *taskTranscriptProjector) ProjectTranscriptFrom(start uint64) (domain.TranscriptView, uint64, error) {
	items := p.view.Items
	index := sort.Search(len(items), func(i int) bool { return items[i].Position.Entry >= start })
	view, err := domain.NewTranscriptView(p.view.Provider, items[index:])
	return view, p.end, err
}

func TestTranscriptSuffixPreservesCursorAndRejectsInvalidBatch(t *testing.T) {
	ctx := context.Background()
	thread := domain.ThreadID("01900000-0000-7000-8000-000000000001")
	turn := domain.TurnID("01900000-0000-7000-8000-000000000003")
	text, err := domain.NewTranscriptAssistant(domain.TranscriptPosition{}, turn, "repeat", domain.AssistantProgress)
	requireNoError(t, err)
	projector := &taskTranscriptProjector{view: domain.TranscriptView{Provider: domain.ProviderOpenAI, Items: []domain.TranscriptItem{text}}, end: 1}
	catalog := mustAppToolCatalog(t)
	q := newTranscriptQueries(thread, nil)
	defer q.Close()
	requireNoError(t, q.bindTranscript(projector, catalog, []session.NativeCommitRecord{{Sequence: 2}}, nil, nil))

	projector.end = 2 // 无可见条目的工具 outputs 仍消耗一个原生位置。
	requireNoError(t, q.NativeCommitted(4, nil))
	text.Position.Entry = 2
	text.Presentation = domain.AssistantAnswer
	anchor, err := domain.NewTranscriptCall(domain.TranscriptPosition{Entry: 2, Item: 1}, turn, "call-3", "update_plan")
	requireNoError(t, err)
	projector.view.Items = append(projector.view.Items, text, anchor)
	projector.end = 3
	query := protocol.TranscriptListQuery{Mode: protocol.TranscriptDetail, ThreadID: thread, Limit: 10}
	if err := q.NativeCommitted(6, nil); err == nil {
		t.Fatal("commit without ready fact was accepted")
	}
	before, err := q.ListTranscript(ctx, query)
	if err != nil || len(before.Items) != 1 || before.Items[0].Cursor.Sequence != 2 {
		t.Fatalf("rejected append changed transcript: %+v, %v", before, err)
	}
	update, _ := domain.NewTaskUpdate(nil, "")
	input, _ := tool.NewTaskInput(tool.TaskProfileUpdatePlan, update)
	ready, _ := tool.NewTaskReadyCall("call-3", input)
	id, _ := tool.GenerateInvocationID()
	invocation, err := tool.NewInvocation(id, ready)
	requireNoError(t, err)
	facts := []session.ToolHistoryEntry{{Invocation: invocation, NativeSequence: 6, Sequence: 8, TurnID: turn}}
	requireNoError(t, q.NativeCommitted(6, facts))

	restored := newTranscriptQueries(thread, nil)
	defer restored.Close()
	commits := []session.NativeCommitRecord{{Sequence: 2}, {Sequence: 4}, {Sequence: 6}}
	requireNoError(t, restored.bindTranscript(projector, catalog, commits, facts, nil))
	live, err := q.ListTranscript(ctx, query)
	want, restoredErr := restored.ListTranscript(ctx, query)
	if err != nil || restoredErr != nil || len(live.Items) != 3 || !reflect.DeepEqual(live, want) ||
		live.Items[0].Cursor != (protocol.TranscriptCursor{Sequence: 6, Item: 1}) ||
		live.Items[1].Presentation != domain.AssistantAnswer || live.Items[2].Presentation != domain.AssistantProgress || live.Items[1].Text != live.Items[2].Text || live.Items[1].Cursor == live.Items[2].Cursor {
		t.Fatalf("live and restored cursors differ: %+v, %+v, %v, %v", live, want, err, restoredErr)
	}
	first := protocol.TranscriptListQuery{Mode: protocol.TranscriptMain, ThreadID: thread, Limit: 1, FromStart: true}
	start, err := q.ListTranscript(ctx, first)
	if err != nil || len(start.Items) != 1 || start.Items[0].Presentation != domain.AssistantProgress || start.Items[0].Cursor != live.Items[2].Cursor || start.NextBefore.Valid() {
		t.Fatal("filtered first message", err)
	}
	wire, err := codec.MarshalStable(start.Items[0])
	requireNoError(t, err)
	var decoded protocol.TranscriptListItem
	requireNoError(t, decoded.UnmarshalJSON(wire))
	for _, bad := range []string{`"presentation":null`, `"presentation":"final_answer"`, `"phase":"commentary"`} {
		if decoded.UnmarshalJSON([]byte(strings.Replace(string(wire), `"presentation":"progress"`, bad, 1))) == nil {
			t.Fatal("invalid presentation accepted", bad)
		}
	}
	anchor.Presentation = domain.AssistantAnswer
	if anchor.Validate() == nil {
		t.Fatal("accepted assistant label on call")
	}
	first.Before = start.Items[0].Cursor
	if first.Validate() == nil {
		t.Fatal("conflicting start selectors")
	}
	first.FromStart, first.Newer, first.Limit = false, true, 2
	forward, err := q.ListTranscript(ctx, first)
	if err != nil || len(forward.Items) != 2 || forward.Items[0].Cursor != live.Items[0].Cursor || forward.Items[1].Cursor != live.Items[1].Cursor || forward.NextBefore != live.Items[1].Cursor {
		t.Fatal("adjacent items in one commit", err)
	}
	query.Before, query.Newer = live.Items[0].Cursor, true
	empty, err := q.ListTranscript(ctx, query)
	if err != nil || len(empty.Items) != 0 || empty.NextBefore.Valid() {
		t.Fatalf("paging beyond latest should return an empty page: %+v, %v", empty, err)
	}
}

func TestTurnChangeSnapshotAcrossPages(t *testing.T) {
	thread := domain.ThreadID("01900000-0000-7000-8000-000000000001")
	sid := domain.SessionID("01900000-0000-7000-8000-000000000002")
	turn := domain.TurnID("01900000-0000-7000-8000-000000000003")
	q := newTranscriptQueries(thread, nil)
	defer q.Close()
	q.changes.turn = turn
	projector := &taskTranscriptProjector{view: domain.TranscriptView{Provider: domain.ProviderOpenAI}}
	var commits []session.NativeCommitRecord
	var facts []session.ToolHistoryEntry
	// 历史正文与压缩边界不占用本轮位置。
	for i := range 150 {
		text, _ := domain.NewTranscriptAssistant(domain.TranscriptPosition{Entry: uint64(i)}, domain.TurnID(thread), "history", domain.AssistantNeutral)
		projector.view.Items = append(projector.view.Items, text)
		commits = append(commits, session.NativeCommitRecord{Sequence: uint64(2*i + 1)})
	}
	for i := range 51 {
		name := fmt.Sprintf("call-%d", i)
		input, _ := tool.NewWriteInput("a.txt", "x")
		call, _ := tool.NewWriteReadyCall(tool.ProviderCallID(name), input)
		id, _ := tool.GenerateInvocationID()
		inv, err := tool.NewInvocation(id, call)
		requireNoError(t, err)
		origin, _ := tool.NewToolCallOrigin(sid, thread, turn, uint32(i/17), uint32(i%17))
		seq := uint64(400 + i/17*100)
		entry := session.ToolHistoryEntry{
			Origin: origin, Invocation: inv, TurnID: turn,
			SampleIndex: origin.SampleIndex, CallIndex: origin.CallIndex,
			Sequence: seq + uint64(i%17) + 1, NativeSequence: seq,
		}
		if i%17 == 0 {
			commits = append(commits, session.NativeCommitRecord{Sequence: seq})
		}
		anchor, err := domain.NewTranscriptCall(domain.TranscriptPosition{Entry: uint64(len(commits) - 1), Item: uint64(i % 17)}, turn, name, "Write")
		requireNoError(t, err)
		projector.view.Items = append(projector.view.Items, anchor)
		facts = append(facts, entry)
	}
	projector.end = uint64(len(commits))
	requireNoError(t, q.bindTranscript(projector, mustAppToolCatalog(t), commits, facts, []compactionTranscript{{sequence: 499}}))
	query := protocol.TurnChangeQuery{ThreadID: thread, TurnID: turn}
	read := func(start int) protocol.TurnChangePage {
		request := query
		request.Start = start
		page, err := q.ListTurnChanges(t.Context(), request)
		requireNoError(t, err)
		return page
	}
	for _, i := range []int{0, 50} {
		entry := facts[i]
		admission, _ := tool.NewExecutionAdmission(entry.Invocation.InvocationID(), entry.Sequence+20)
		requireNoError(t, q.ToolStarted(entry.Invocation.InvocationID(), admission))
		page := read(i)
		if len(page.Items) != min(50, 51-i) || !page.Items[0].Call.ExecutionAdmitted || page.FileOperations != i/50 || page.Total != 51 {
			t.Fatal("wrong pending snapshot")
		}
		operation := tool.WriteCreate
		if i == 50 {
			operation = tool.WriteOverwrite
		}
		meta, _ := tool.NewWriteResultMetadata("a.txt", operation, 1, 1, 0)
		preview, _ := tool.NewModelPreview("saved")
		write, _ := entry.Invocation.Write()
		result, err := tool.NewWriteInvocationResult(write, tool.ResultSuccess, "ok", preview, meta)
		requireNoError(t, err)
		selection, err := entry.InputSelection()
		requireNoError(t, err)
		evidence, err := tool.NewInputResultEvidence(selection, admission, tool.InputResultExecution)
		requireNoError(t, err)
		// 与安装并发的读可以位于提交前或后，页内证据与跨页总数必须同时变化。
		installed := make(chan error, 1)
		go func() { installed <- q.ToolResult(entry.Sequence+21, result, evidence) }()
		current := read(i)
		requireNoError(t, <-installed)
		if (current.Items[0].Write != nil) != (current.FileOperations == i/50+1) {
			t.Fatal("mixed call and total snapshots")
		}
	}
	first, last := read(0), read(50)
	call := first.Items[0].Call
	body, err := q.ReadTranscriptBody(t.Context(), protocol.TranscriptBodyQuery{ThreadID: thread, Cursor: call.Cursor, Source: protocol.TranscriptResult, Limit: 1024})
	if err != nil || !body.SummaryOnly || body.TranscriptResultNotes != call.TranscriptResultNotes {
		t.Fatal("write detail lost its historical summary notice", err)
	}
	if first.Paths != 1 || first.FileOperations != 2 || first.Items[0].PathOperations != 2 || !first.Items[0].Write.Created ||
		last.Items[0].Write.Created || last.Items[0].PathOperations != 2 || !first.Items[49].Call.Cursor.Before(last.Items[0].Call.Cursor) {
		t.Fatal("page totals or order diverged")
	}
	last.Items[0].Write.Bytes = -1
	if last.Validate() == nil {
		t.Fatal("accepted invalid write metadata")
	}
	first.Items[1].Call.Activity.InvocationID = first.Items[0].Call.Activity.InvocationID
	if first.Validate() == nil {
		t.Fatal("accepted repeated identity at a different cursor")
	}
	first = read(0)
	first.Commands++
	if first.Validate() == nil {
		t.Fatal("one remaining row cannot be both a command and a write")
	}
	first.Commands, first.Total = 0, 50
	if first.Validate() == nil {
		t.Fatal("complete page omitted a confirmed operation")
	}
	for _, bad := range []protocol.TurnChangeQuery{{ThreadID: thread, TurnID: turn, Start: 100}, {ThreadID: thread, TurnID: turn, Start: 1}, {ThreadID: domain.ThreadID(turn), TurnID: turn}} {
		if _, err := q.ListTurnChanges(t.Context(), bad); err == nil {
			t.Fatal("accepted invalid target")
		}
	}
	for i, next := range []domain.TurnID{turn, domain.TurnID(thread)} {
		input, err := domain.NewTranscriptUser(domain.TranscriptPosition{Entry: projector.end}, next, domain.InputID(next), "more")
		requireNoError(t, err)
		projector.view.Items = append(projector.view.Items, input)
		projector.end++
		requireNoError(t, q.NativeCommitted(uint64(800+i), nil))
		if i == 0 && read(0).FileOperations != 2 {
			t.Fatal("same turn input reset review")
		}
	}
	if _, err := q.ListTurnChanges(t.Context(), query); err == nil {
		t.Fatal("prior turn still queryable")
	}
	query.TurnID = domain.TurnID(thread)
	if read(0).Total != 0 {
		t.Fatal("empty turn inherited history")
	}
}

func TestTranscriptRangeSeams(t *testing.T) {
	text := strings.Repeat("x", 65535) + "e\u0301" + strings.Repeat("中", 24000)
	if textBoundary(text, 65536, false) != 65535 || textBoundary(text, 65536, true) != 65538 {
		t.Fatal("split grapheme")
	}
}

func TestCommandNoticesCrossRecentWindow(t *testing.T) {
	thread := domain.ThreadID("01900000-0000-7000-8000-000000000001")
	turn := domain.TurnID("01900000-0000-7000-8000-000000000003")
	projector := &taskTranscriptProjector{view: domain.TranscriptView{Provider: domain.ProviderOpenAI}}
	var commits []session.NativeCommitRecord
	var entries []session.ToolHistoryEntry
	for i := range protocol.RecentCommands + 1 {
		seq := uint64(i*8 + 2)
		id, _ := tool.GenerateInvocationID()
		input, _ := tool.NewExecInput("printf done", "", 3000)
		call, _ := tool.NewExecReadyCall(tool.ProviderCallID(fmt.Sprintf("command-%d", i)), input)
		inv, _ := tool.NewInvocation(id, call)
		exec, _ := inv.Exec()
		preview, _ := tool.NewModelPreview(tool.BackgroundReceipt)
		meta, _ := tool.NewExecResultMetadata("", 0, false, 0, tool.ExecStreamStats{}, tool.ExecStreamStats{}, false, false, false)
		result, err := tool.NewExecInvocationResult(exec, tool.ResultBackgrounded, "user_backgrounded", preview, meta)
		requireNoError(t, err)
		admission, _ := tool.NewExecutionAdmission(id, seq+3)
		origin, _ := tool.NewToolCallOrigin("01900000-0000-7000-8000-000000000002", thread, turn, uint32(i), 0)
		entries = append(entries, session.ToolHistoryEntry{Origin: origin, TurnID: turn, SampleIndex: uint32(i), NativeSequence: seq, Sequence: seq + 1, ResultSequence: seq + 4, Invocation: inv, Admission: admission, Result: result, HasResult: true})
		anchor, _ := domain.NewTranscriptCall(domain.TranscriptPosition{Entry: uint64(i)}, turn, string(inv.ProviderCallID()), "exec_command")
		projector.view.Items = append(projector.view.Items, anchor)
		commits = append(commits, session.NativeCommitRecord{Sequence: seq})
	}
	projector.end = uint64(len(commits))
	q := newTranscriptQueries(thread, nil)
	defer q.Close()
	requireNoError(t, q.bindTranscript(projector, mustAppToolCatalog(t), commits, entries, nil))
	query := protocol.CommandQuery{ThreadID: thread, Active: string(entries[0].Invocation.InvocationID())}
	for _, entry := range entries {
		exec, _ := entry.Invocation.Exec()
		query.Through = entry.ResultSequence + 2
		requireNoError(t, q.CommandFinished(entry.ResultSequence, session.CommandOutcome{Sequence: query.Through, Source: tool.InputResultExecution, Result: tool.NewExecErrorResult(exec, tool.ResultCancelled, "cancelled", "stopped")}))
	}
	early := query
	early.Through = entries[0].ResultSequence + 2
	if first, err := q.ListCommands(t.Context(), early); err != nil || len(first.Rows) != 1 || first.Rows[0].Call.CommandSequence != early.Through {
		t.Fatal("history crossed the observed settlement", err)
	}
	for _, want := range []int{protocol.RecentCommands, 1, 0} {
		page, err := q.ListCommands(t.Context(), query)
		requireNoError(t, err)
		if len(page.Rows) != protocol.RecentCommands || page.Rows[0].Call.CommandSequence != query.Through || len(page.Notices) != want {
			t.Fatal("stale active command or missing notice")
		}
		if want == 1 {
			row := page.Rows[0].Call
			body := protocol.TranscriptBodyQuery{ThreadID: thread, Cursor: row.Cursor, Source: protocol.TranscriptResult, Limit: 4096}
			if _, err := q.ReadTranscriptBody(t.Context(), body); err != protocol.TranscriptChanged {
				t.Fatal("stale receipt accepted", err)
			}
			body.DetailSequence = row.CommandSequence
			detail, err := q.ReadTranscriptBody(t.Context(), body)
			if err != nil || !strings.Contains(detail.Text, tool.BackgroundReceipt) || !strings.Contains(detail.Text, "stopped") || detail.CommandSequence != body.DetailSequence {
				t.Fatal("result and receipt were not bound", err)
			}
		}
		for _, n := range page.Notices {
			if n.Call.CommandSequence <= query.After || n.Call.ModelShortened {
				t.Fatal("notice replayed")
			}
			query.After = n.Call.CommandSequence
		}
	}
}
