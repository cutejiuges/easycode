package session

import (
	"bytes"
	"context"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider"
)

func TestSessionStartActivationFixtureRetainsOnlyCompleteDelivery(t *testing.T) {
	ctx := context.Background()
	content := readCurrentFixture(t, "session_start_applied.jsonl")
	rows := bytes.Split(bytes.TrimSuffix(content, []byte{'\n'}), []byte{'\n'})
	for _, test := range []struct {
		name    string
		torn    bool
		records []byte
	}{
		{name: "durable", records: content},
		{name: "torn", torn: true, records: append(bytes.Join(rows[:8], []byte{'\n'}), '\n')},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo, lease := installCurrentFixture(t, test.records)
			defer repo.Close()
			defer lease.Close()
			loader := NewLoader()
			loaded, err := loader.Load(ctx, lease)
			if err != nil || loaded.NeedsRepair() != test.torn {
				t.Fatalf("load repair status: %v, %v", loaded.NeedsRepair(), err)
			}
			plan, err := NewReplayPlanner().Plan(t.Context(), loaded)
			_, hasTail := plan.TurnRecovery().(InterruptedTail)
			if err != nil || !hasTail {
				t.Fatalf("initial turn replay: %v", err)
			}
			if !test.torn {
				if plan.independent.sessionStart != nil || len(plan.NativeCommits) != 2 ||
					plan.NativeCommits[0].Sequence != 7 || plan.NativeCommits[0].Role != domain.NativeCommitSessionStartContext ||
					plan.NativeCommits[1].Sequence != 9 || plan.NativeCommits[1].Role != domain.NativeCommitUserInputs {
					t.Fatal("durable activation did not preserve both original native positions")
				}
				close, err := DecodeSessionStartHookClosed(loaded.Records[6])
				if err != nil || close.Native == nil || len(close.Proofs) != 1 || close.Target.Source != domain.SessionStartStartup {
					t.Fatalf("applied activation evidence: %v", err)
				}
				return
			}
			if len(plan.NativeCommits) != 0 || plan.independent.sessionStart == nil || loaded.NextSequence != 7 {
				t.Fatal("torn batch retained some of its native entries or lost its own open plan")
			}
			if report, err := loader.Repair(ctx, lease, loaded); err != nil || !report.Repaired {
				t.Fatalf("repair did not remove the incomplete batch: %v", err)
			}
			draft, err := plan.independent.sessionStart.CloseDraft()
			requireNoError(t, err)
			recovered := appendRecoveryRecord(t, loaded, draft, recoveryRecordExpectation{finished: 1, state: SessionStartInterrupted})
			after, err := NewReplayPlanner().Plan(t.Context(), recovered)
			_, hasTail = after.TurnRecovery().(InterruptedTail)
			if err != nil || after.independent.sessionStart != nil || !hasTail || len(after.NativeCommits) != 0 {
				t.Fatalf("recovery did not close just the SessionStart prefix: %v", err)
			}
		})
	}
	t.Run("unrelated applied closure", func(t *testing.T) {
		closure := decodeFixtureRecord(t, rows[6])
		value, err := DecodeSessionStartHookClosed(closure)
		requireNoError(t, err)
		value.PlanDigest = domain.HookDigest(nil)
		draft, err := sessionStartCloseDraft(value)
		requireNoError(t, err)
		closure.Payload = draft.PayloadBytes()
		_, line, err := EncodeRecord(closure)
		requireNoError(t, err)
		content := append(bytes.Join(append(rows[:6:6], line), []byte{'\n'}), '\n')
		repo, lease := installCurrentFixture(t, content)
		defer repo.Close()
		defer lease.Close()
		requireReplayRejection(t, loadFixtureJournal(t, ctx, lease), "")
		assertJournalBytes(t, repo, content)
	})
	t.Run("wrong completed second line is corruption", func(t *testing.T) {
		first := decodeFixtureRecord(t, rows[6])
		draft, err := NewTurnFailedDraft(first.TurnID, TurnFailedPayload{Code: "session_interrupted", Message: "session turn was interrupted"})
		requireNoError(t, err)
		record, err := BuildRecord(Identity{SessionID: first.SessionID, ThreadID: first.ThreadID}, draft, 8, first.Timestamp, 7, 1, 3)
		requireNoError(t, err)
		_, wrong, err := EncodeRecord(record)
		requireNoError(t, err)
		invalid := append(append(bytes.Join(rows[:7], []byte{'\n'}), '\n'), append(wrong, '\n')...)
		repo, lease := installCurrentFixture(t, invalid)
		defer repo.Close()
		defer lease.Close()
		if _, err := NewLoader().Load(ctx, lease); err == nil {
			t.Fatal("a complete wrong event in a partial activation batch was treated as repairable")
		}
	})
}

func TestSessionStartStartupCannotFollowAnEarlierActivationOrInput(t *testing.T) {
	ctx := context.Background()
	activation := readCurrentFixture(t, "session_start_applied.jsonl")
	rows := bytes.Split(activation, []byte{'\n'})
	planRecord := decodeFixtureRecord(t, rows[3])
	plan, err := DecodeSessionStartHookPlanned(planRecord)
	requireNoError(t, err)
	for _, test := range []struct {
		name     string
		prefix   []byte
		closed   bool
		planned  bool
		activate bool
	}{
		{name: "cancelled before a plan", prefix: bytes.Join(rows[:3], []byte{'\n'}), activate: true},
		{name: "prior initial input", prefix: readCurrentFixture(t, "root.jsonl"), closed: true},
		{name: "prior startup without initial input", prefix: bytes.Join(rows[:6], []byte{'\n'}), planned: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			prefix := append(bytes.TrimSuffix(test.prefix, []byte{'\n'}), '\n')
			if test.planned {
				skipped, err := NewSessionStartHookClosedDraft(plan, 1, SessionStartSkipped, domain.HookFeedbackBudgetExceeded, nil, provider.NativeCommitEnvelope{})
				requireNoError(t, err)
				prefix = appendStartupTestRecord(t, prefix, planRecord, skipped)
			}
			if !test.closed {
				draft, err := NewTurnFailedDraft(plan.target.TurnID, TurnFailedPayload{Code: "cancelled", Message: "turn was cancelled", Cancelled: true})
				requireNoError(t, err)
				prefix = appendStartupTestRecord(t, prefix, planRecord, draft)
			}
			target := domain.SessionStartTarget{Source: domain.SessionStartStartup, TurnID: "00000000-0010-7000-8000-000000000010"}
			started, err := NewTurnStartedDraft(target.TurnID, string(target.TurnID))
			requireNoError(t, err)
			next, err := buildSessionStartPlan(sessionStartPlanFields{Target: target, Checks: plan.checks})
			requireNoError(t, err)
			planned, err := NewSessionStartHookPlannedDraft(next)
			requireNoError(t, err)
			prefix = appendStartupTestRecord(t, prefix, planRecord, started)
			prefix = appendStartupTestRecord(t, prefix, planRecord, planned)
			repo, lease := installCurrentFixture(t, prefix)
			defer repo.Close()
			defer lease.Close()
			loaded := loadFixtureJournal(t, ctx, lease)
			replayed, err := NewReplayPlanner().Plan(t.Context(), loaded)
			if test.activate && (err != nil || replayed.independent.sessionStart == nil) || !test.activate && err == nil {
				t.Fatalf("unexpected startup replay admission: %v", err)
			}
		})
	}
}

func appendStartupTestRecord(t *testing.T, prefix []byte, identity Record, draft RecordDraft) []byte {
	t.Helper()
	sequence := uint64(bytes.Count(prefix, []byte{'\n'})) + 1
	record, err := BuildRecord(Identity{SessionID: identity.SessionID, ThreadID: identity.ThreadID},
		draft, sequence, identity.Timestamp, sequence, 0, 1)
	requireNoError(t, err)
	_, encoded, err := EncodeRecord(record)
	requireNoError(t, err)
	return append(prefix, append(encoded, '\n')...)
}

func TestSessionStartCompactFixturePrecedesPendingStop(t *testing.T) {
	base := readCurrentFixture(t, "stop_post_compact_completed.jsonl")
	ctx := context.Background()
	t.Run("applied", func(t *testing.T) {
		suffix := readCurrentFixture(t, "session_start_compact_suffix.jsonl")
		repo, lease := installCurrentFixture(t, append(base, suffix...))
		defer repo.Close()
		defer lease.Close()
		loaded, err := NewLoader().Load(ctx, lease)
		if err != nil || loaded.NeedsRepair() {
			t.Fatalf("read applied closure: %v", err)
		}
		plan := replayBoth(t, loaded)
		stop, hasStop := plan.TurnRecovery().(StopRecoveryPlan)
		if plan.independent.sessionStart != nil || !hasStop ||
			!stop.State().PendingFeedback() || len(plan.Compactions) != 1 || plan.Compactions[0].TerminalSequence != 13 ||
			len(plan.NativeCommits) != 3 || plan.NativeCommits[2].TurnID != "" || plan.NativeCommits[2].Sequence != 22 ||
			plan.NativeCommits[2].SessionStart.Target.Scope.TurnID != stop.TurnID() {
			t.Fatal("compact closure did not preserve the real checkpoint and Stop obligation")
		}

		if _, supplement, covered := plan.ReusableCheckpoint(); !covered || !supplement {
			t.Fatal("compact context was counted as a new conversation")
		}
		prefix := finalLoadResult(loaded.Identity, loaded.Records[:20], testThreadID, RepairReport{})
		interrupted := replayBoth(t, prefix)
		_, hasStop = interrupted.TurnRecovery().(StopRecoveryPlan)
		if interrupted.independent.sessionStart == nil || !hasStop {
			t.Fatal("started compact prefix did not preserve the pending Stop")
		}
		draft, err := interrupted.independent.sessionStart.CloseDraft()
		requireNoError(t, err)
		recovered := appendRecoveryRecord(t, prefix, draft, recoveryRecordExpectation{state: SessionStartUncertain})
		after := replayBoth(t, recovered)
		_, hasStop = after.TurnRecovery().(StopRecoveryPlan)
		if after.independent.sessionStart != nil || !hasStop || len(after.NativeCommits) != 2 {
			t.Fatal("compact recovery synthesized context or discarded the Stop obligation")
		}
	})

	t.Run("forged singleton cannot be repaired", func(t *testing.T) {
		content := append(base, readCurrentFixture(t, "session_start_compact_forged_arity_suffix.jsonl")...)
		repo, lease := installCurrentFixture(t, content)
		defer repo.Close()
		defer lease.Close()
		if _, err := NewLoader().Load(ctx, lease); err == nil {
			t.Fatal("complete compact closure masquerading as incomplete batch was accepted")
		}
		assertJournalBytes(t, repo, content)
	})
}

type recoveryRecordExpectation struct {
	finished int
	state    SessionStartCloseState
}

func appendRecoveryRecord(t *testing.T, prefix LoadResult, draft RecordDraft, want recoveryRecordExpectation) LoadResult {
	t.Helper()
	sequence := prefix.NextSequence
	record, err := BuildRecord(prefix.Identity, draft, sequence, prefix.Records[0].Timestamp, sequence, 0, 1)
	requireNoError(t, err)
	payload, err := DecodeSessionStartHookClosed(record)
	if err != nil || payload.Origin != "recovery" || payload.State != want.state || payload.Finished != want.finished || payload.Native != nil {
		t.Fatalf("invalid recovery closure %+v: %v", payload, err)
	}
	records := append(append([]Record(nil), prefix.Records...), record)
	return finalLoadResult(prefix.Identity, records, testThreadID, RepairReport{})
}

func TestAsyncContextRejectsReplayAndRepairsOnlyUncommittedPrefix(t *testing.T) {
	content := readCurrentFixture(t, "async_context.jsonl")
	lines := bytes.Split(content, []byte{'\n'})
	prefix := append(bytes.Join(lines[:33], []byte{'\n'}), '\n')
	repo, lease := installCurrentFixture(t, prefix)
	defer repo.Close()
	defer lease.Close()
	ctx := context.Background()
	loaded := loadFixtureJournal(t, ctx, lease)
	planner := NewReplayPlanner()
	plan, err := planner.Plan(t.Context(), loaded)
	if err != nil || !loaded.NeedsRepair() || loaded.NextSequence != 31 || plan.independent.sessionStart == nil || len(plan.NativeCommits) != 4 || len(plan.SampleUsages) != 2 || plan.NativeCommits[2].Role != domain.NativeCommitAsyncHookContext {
		t.Fatal("torn four-record delivery retained a partial context or dropped a committed continuation", err)
	}
	// 在第二条准入处截断，排除后续 finished 错配造成的误判。
	candidate := LoadResult{Identity: loaded.Identity, Records: append([]Record(nil), loaded.Records[:13]...), NextSequence: 14}
	_, err = planner.Plan(t.Context(), candidate)
	requireNoError(t, err)
	repeated, err := DecodeHookRunStarted(candidate.Records[7])
	requireNoError(t, err)
	repeated.Identity, err = domain.NewIndependentHookIdentity(repeated.Identity.Target, repeated.Reference, repeated.ActivationID, 1)
	requireNoError(t, err)
	duplicate, err := NewHookRunStartedDraft(candidate.Records[12].TurnID, repeated)
	requireNoError(t, err)
	candidate.Records[12].Payload = duplicate.PayloadBytes()
	if _, err := planner.Plan(t.Context(), candidate); err == nil {
		t.Fatal("a new ordinal disguised duplicate admission of the same declaration")
	}
	// 新实例首次对话前的手动压缩可贡献异步上下文；目标再换实例即失效。
	changed := loaded
	changed.Records = append([]Record(nil), loaded.Records...)
	turn := &changed.Records[21]
	turn.Payload = loaded.Records[4].Payload
	if _, err := planner.Plan(t.Context(), finalLoadResult(loaded.Identity, changed.Records[:22], testThreadID, RepairReport{})); err == nil {
		t.Fatal("turn reused a retired activation after manual compression")
	}
	other, err := NewTurnStartedDraft(turn.TurnID, string(turn.TurnID))
	requireNoError(t, err)
	turn.Payload = other.PayloadBytes()
	if _, err := planner.Plan(t.Context(), changed); err == nil {
		t.Fatal("torn delivery reused manual compression feedback from another activation")
	}
	first, err := DecodeNativeCommitPayload(loaded.Records[11])
	requireNoError(t, err)
	tail := loaded.repair.inputs
	// 四行批次只读到异步首行时，已有的同步候选必须足以支持紧邻交付。
	partial := loaded
	partial.repair = &repairTicket{inputs: collectTornInputAssociations(tail[:1])}
	replayBoth(t, partial)
	partial.Records = partial.Records[:29]
	requireReplayRejection(t, partial, "cannot deliver session start context")
	next, err := DecodeNativeCommitPayload(tail[0])
	requireNoError(t, err)
	original := next.Async.Receipts[0]
	for _, corrupt := range []func(*domain.AsyncHookReceipt){
		func(v *domain.AsyncHookReceipt) { *v = first.Async.Receipts[0] },
		func(v *domain.AsyncHookReceipt) { v.ActivationID = string(tail[0].TurnID) },
		func(v *domain.AsyncHookReceipt) { v.Digest = domain.HookDigest(nil) },
	} {
		next.Async.Receipts[0] = original
		corrupt(&next.Async.Receipts[0])
		draft, err := NewProviderNativeCommitDraft(tail[0].TurnID, next)
		requireNoError(t, err)
		tail[0].Payload = draft.PayloadBytes()
		requireReplayRejection(t, loaded, "")
	}
}

func TestReplayContinuationAfterPairedTools(t *testing.T) {
	repo, lease := installCurrentFixture(t, readCurrentFixture(t, "async_context.jsonl"))
	defer repo.Close()
	defer lease.Close()
	loaded := loadFixtureJournal(t, context.Background(), lease)
	// 保留首次实际准入和完成的凭据。在反馈被消费前插入一个已配对工具组。
	f := newReplayFixture(t)
	f.records, f.next = loaded.Records[:9:9], 10
	turn := loaded.Records[8].TurnID
	sample := mustDraft(t, EventProviderNativeCommit, turn, validNativeCommit())
	usage := mustDraft(t, EventSampleUsage, turn, testSampleUsage(t))
	inv := testReplayInvocation(t, "01890f3e-7bcd-7abc-8abc-0123456789ab", "first")
	ready, started, result := mustReadyDraftForReplay(t, inv, 0, 0), mustStartedDraftForReplay(t, inv), mustResultDraftForReplay(t, inv)
	ready.turnID, started.turnID, result.turnID = turn, turn, turn
	f.appendBatch(sample, usage, ready)
	f.appendBatch(started)
	f.appendBatch(result)
	f.appendBatch(mustDraft(t, EventProviderNativeCommit, turn, validToolOutputsCommit()))
	boundary := *f
	delivery, err := DecodeNativeCommitPayload(loaded.Records[11])
	requireNoError(t, err)
	delivery.Async.Placement = domain.AsyncAfterTools
	after := mustDraft(t, EventProviderNativeCommit, turn, delivery)
	steer, err := domain.NewInputAssociation(turn, domain.InputSteering, 1, []domain.InputID{domain.InputID(testTurnID)})
	requireNoError(t, err)
	inputs, err := NewTurnInputsCommittedDraft(steer)
	requireNoError(t, err)
	for _, ds := range [][]RecordDraft{{after}, {after, inputs, sample}} {
		f.appendBatch(ds...)
		plan := replayBoth(t, f.loaded())
		group, hasGroup := plan.TurnRecovery().(ToolRecoveryPlan)
		if !hasGroup || !group.Outputs().Committed() || len(plan.SampleUsages) != 1 ||
			len(plan.NativeCommits) < 4 || plan.NativeCommits[3].Role != domain.NativeCommitAsyncHookContext {
			t.Fatal("lost paired group or delivery")
		}
		*f = boundary
	}
	delivery.Async.Placement, delivery.Async.SampleIndex = domain.AsyncContinuation, 2
	f.appendBatch(sample, usage, mustDraft(t, EventProviderNativeCommit, turn, delivery))
	torn := boundary.loaded()
	torn.repair = &repairTicket{inputs: collectTornInputAssociations(f.records[len(boundary.records) : len(f.records)-1])}
	before := replayBoth(t, torn)
	group, hasGroup := before.TurnRecovery().(ToolRecoveryPlan)
	if !hasGroup || !group.Outputs().Committed() || len(before.SampleUsages) != 1 ||
		len(before.NativeCommits) != 3 || before.NativeCommits[2].Role != domain.NativeCommitToolOutputs {
		t.Fatal("torn continuation changed the paired prefix")
	}
	plan := replayBoth(t, f.loaded())
	tail, hasTail := plan.TurnRecovery().(InterruptedTail)
	if !hasTail || tail.Sequence != 5 || tail.TurnID != turn ||
		len(plan.SampleUsages) != 2 || len(plan.NativeCommits) != 5 ||
		plan.NativeCommits[3].Role != domain.NativeCommitSample || plan.NativeCommits[4].Role != domain.NativeCommitAsyncHookContext {
		t.Fatal("continuation lost the original turn or reordered native history")
	}
	continued := *f
	next := testReplayInvocation(t, "01890f3e-7bcd-7abc-8abc-0123456789ac", "next")
	second, err := NewToolCallReadyDraft(turn, next, 2, 0)
	requireNoError(t, err)
	f.appendBatch(sample, usage, second)
	plan = replayBoth(t, f.loaded())
	group, hasGroup = plan.TurnRecovery().(ToolRecoveryPlan)
	if !hasGroup || len(group.Calls()) != 1 ||
		len(plan.Tools) != 2 || !plan.Tools[0].HasResult || plan.Tools[1].HasResult ||
		plan.Tools[0].Invocation.InvocationID() != inv.InvocationID() || group.Calls()[0].Invocation.InvocationID() != next.InvocationID() {
		t.Fatal("lost next tool group or rewrote earlier tool history")
	}
	*f = continued
	stop, err := domain.NewUnavailableStopPlan(domain.AssistantSampleReference{TurnID: turn, SampleIndex: 2}, 0, domain.HookConfigInvalid)
	requireNoError(t, err)
	draft, err := NewTurnStopHookPlannedDraft(stop)
	requireNoError(t, err)
	f.appendBatch(sample, usage, draft)
	plan = replayBoth(t, f.loaded())
	_, hasStop := plan.TurnRecovery().(StopRecoveryPlan)
	if !hasStop {
		t.Fatal("lost stop")
	}
}
