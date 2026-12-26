package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
)

type forkConversation struct {
	*compactionConversation
	focus string
}

func (c *forkConversation) RunForkSummary(_ context.Context, _ domain.CompactionID, preview provider.CompactionPreview) (provider.ForkSummaryResult, error) {
	c.generated.Add(1)
	c.focus = preview.Input().Instructions()
	summary, _ := domain.NewContextSummary(" private summary ")
	unknown := domain.UnknownUsageMetric()
	usage, _ := domain.NewSampleUsage(unknown, unknown, unknown, unknown, unknown)
	provenance, _ := provider.NewNativeCommitEnvelope(domain.ProviderOpenAI, "responses", []byte(`{"input_tokens":{"known":false},"cached_input_tokens":{"known":false},"cache_write_tokens":{"known":false},"output_tokens":{"known":false},"reasoning_output_tokens":{"known":false}}`))
	return provider.ForkSummaryResult{Source: preview.Source(), Summary: summary, Usage: usage, Observed: true, Provenance: provenance}, nil
}

// 在真实写入接收后暂停终态回执，让控制循环处理并发查询、取消和交接。
type heldForkReceipt struct {
	*session.JournalWriter
	entered, release chan struct{}
}

func (j heldForkReceipt) AppendBatch(ctx context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	records, err := j.JournalWriter.AppendBatch(ctx, drafts)
	if drafts[0].EventKind() == session.EventForkSummaryFinished {
		close(j.entered)
		<-j.release
	}
	return records, err
}

func TestForkSummaryOwnerHoldsPermitThroughAsyncSettlement(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const thread = domain.ThreadID("00000000-0001-7000-8000-000000000002")
	repo, err := session.OpenOrCreateRepository(filepath.Join(t.TempDir(), "sessions"))
	requireNoError(t, err)
	defer repo.Close()
	lease, err := repo.Create(ctx, thread)
	requireNoError(t, err)
	path, err := repo.JournalPath(thread)
	requireNoError(t, err)
	root, err := os.ReadFile("../session/testdata/current/root.jsonl")
	requireNoError(t, err)
	requireNoError(t, os.WriteFile(path, root, 0600))
	loaded, err := session.NewLoader().Load(ctx, lease)
	requireNoError(t, err)
	writer, err := session.StartJournalWriter(lease, loaded.Identity, loaded.NextSequence)
	requireNoError(t, err)
	defer writer.Close(context.Background())
	replay := func() session.ReplayPlan {
		loaded, err := writer.ReadTransferSnapshot(ctx)
		requireNoError(t, err)
		plan, err := session.NewReplayPlanner().Plan(ctx, loaded)
		requireNoError(t, err)
		return plan
	}
	plan := replay()
	tip, err := plan.TransferTip()
	requireNoError(t, err)
	j := heldForkReceipt{writer, make(chan struct{}), make(chan struct{})}
	c := &forkConversation{compactionConversation: newCompactionConversation()}
	config := testRuntimeConfig(t, j)
	config.SessionID, config.ThreadID = loaded.Identity.SessionID, thread
	r, err := newFixtureRuntime(c, config)
	requireNoError(t, err)
	r.autoCompactionFailures = 2
	checked := make(chan struct{})
	observed := make(chan domain.HookObservation, 1)
	installProbes(t, r, func(_ context.Context, id domain.HookRunIdentity, input domain.HookInput, _ time.Duration) domain.HookExecution {
		switch id.Event {
		case domain.HookPreCompact:
			close(checked)
		case domain.HookPostModelRequest:
			var post domain.HookObservation
			data, _ := input.Bytes()
			if err := json.Unmarshal(data, &post); err != nil {
				t.Error(err)
			}
			observed <- post
			// 已确认清理的非零退出只影响观察检查，不得撤销先前生成或计量。
			execution := probeSuccess(id)
			execution.Result.Status, execution.Result.Code, execution.Result.ExitCode = domain.HookError, domain.HookExitFailed, 1
			return execution
		default:
			t.Error("unexpected trigger", id.Event)
		}
		return probeSuccess(id)
	}, probeDeclaration(t, domain.HookPreCompact, true), probeDeclaration(t, domain.HookPostModelRequest, false), probeDeclaration(t, domain.HookPostCompact, false))
	r.ActivateHooks()
	host := NewChatSession(r)
	requireNoError(t, host.StartInteractive(ctx))
	defer host.Shutdown(context.Background())
	defer func() {
		if !signalClosed(j.release) {
			close(j.release)
		}
	}()
	permit, err := host.ReserveHandoff(ctx, HandoffBranch)
	requireNoError(t, err)
	source, _ := c.ForkSummarySource()
	request := ForkSummaryRequest{PreparationID: 1, Tip: tip, Source: source, TargetFamily: domain.ProviderAnthropic, TargetService: plan.ServiceID, TargetModel: "target", TargetProfile: "selected"}
	old, stop := context.WithCancel(ctx)
	stop()
	if _, err := permit.StartForkSummary(old, request); err == nil || c.generated.Load() != 0 {
		t.Fatal("cancelled selection accepted")
	}
	stale := request
	stale.Source = provider.CompactionSource{}
	if _, err := permit.StartForkSummary(ctx, stale); err == nil {
		t.Fatal("stale window accepted")
	}
	before := readThreadStatus(t, ctx, host, "before")
	generating, stop := context.WithCancel(ctx)
	defer stop()
	run, err := permit.StartForkSummary(generating, request)
	requireNoError(t, err)
	for _, barrier := range []chan struct{}{j.entered, checked} {
		select {
		case <-barrier:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	stop()
	if _, err := permit.StartForkSummary(ctx, request); err == nil || permit.AcceptHandoff() || fault.Project(permit.Release(ctx)).Code != fault.CodeSessionBusy {
		t.Fatal("owner released or consumed active permit")
	}
	during := readThreadStatus(t, ctx, host, "during")
	if during.Effort.Activity != "compacting" || during.Usage.ForkSummaries.Count != 0 || len(observed) != 0 || len(run.Done) != 0 {
		t.Fatal("terminal result escaped before confirmed receipt")
	}
	close(j.release)
	result := <-run.Done
	if result.Err != nil || result.Summary.Text() != " private summary " || c.generated.Load() != 1 || r.hookWorkBusy() || r.autoCompactionFailures != 2 {
		t.Fatal("confirmed generation lost to late cancellation", result.Err)
	}
	if len(observed) != 1 || r.hooks.cleanupUncertain.Load() {
		t.Fatal("post observer did not settle")
	}
	if post := <-observed; post.CompactionID != run.ID || post.Status != "completed" || post.Usage == nil || post.Sent == nil || !*post.Sent {
		t.Fatal("wrong post", post)
	}
	after := readThreadStatus(t, ctx, host, "after")
	if !reflect.DeepEqual(before.Window, after.Window) || after.Usage.ForkSummaries.Count != 1 || after.Usage.Compactions.Count != 0 || after.Effort.Activity != "idle" {
		t.Fatal("fork changed the source window or usage baseline")
	}
	tail, err := replay().GeneratedTransferTip(ctx, tip, run.ID, provider.SummarySHA256(result.Summary))
	if err != nil || tail.Sequence() != tip.Sequence()+4 {
		t.Fatal("missing closed async prefix", err)
	}
	if _, err := permit.StartForkSummary(ctx, request); err == nil {
		t.Fatal("permit reused")
	}
	requireNoError(t, permit.Release(ctx))
}

// 取消恰好抢在成功写入接收之前，writer 明确返回尚未提交。
type cancelledForkCommit struct {
	*fakeJournal
	cancel context.CancelFunc
}

func (j cancelledForkCommit) AppendBatch(ctx context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	if drafts[0].EventKind() == session.EventForkSummaryFinished && ctx.Done() != nil {
		j.cancel()
		return nil, ctx.Err()
	}
	return j.fakeJournal.AppendBatch(ctx, drafts)
}

func TestForkSummaryChecksAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		decision protocol.HookTrustDecision
		want     protocol.CompactionFailureCode
	}{
		{"unreviewed", "", protocol.CompactionFailureHookTrustRequired},
		{"denied", protocol.HookTrustDeny, protocol.CompactionFailureHookTrustDenied},
		{"cancel in pre", protocol.HookTrustSession, protocol.CompactionFailureCancelled},
		{"host closed", protocol.HookTrustSession, protocol.CompactionFailureCancelled},
		{"cancel before commit", protocol.HookTrustSession, protocol.CompactionFailureCancelled},
		{"sync unknown", protocol.HookTrustSession, protocol.CompactionFailureSession},
		{"cleanup uncertain", protocol.HookTrustSession, protocol.CompactionFailureSession},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			c := &forkConversation{compactionConversation: newCompactionConversation()}
			j := &fakeJournal{}
			if tc.name == "sync unknown" {
				j.failAt = 7
			}
			var journal Journal = j
			if tc.name == "cancel before commit" {
				journal = cancelledForkCommit{j, cancel}
			}
			r := newTestRuntime(t, c, journal)
			first := installPreCompactFixture(t, r, &preCompactTestRunner{}, true)
			scope, _ := domain.ParseCompactionHookScope("manual")
			second, err := domain.NewPreCompactHookDeclaration(first.Reference.Source, first.Reference.Feedback, first.Reference.Revision, "second", scope, "true", 5)
			requireNoError(t, err)
			closing := make(chan struct{})
			var checks, posts int
			installProbes(t, r, func(_ context.Context, id domain.HookRunIdentity, input domain.HookInput, _ time.Duration) domain.HookExecution {
				switch id.Event {
				case domain.HookPreCompact:
					data, _ := input.Bytes()
					if !strings.Contains(string(data), `"custom_instructions":null`) {
						t.Error("original focus exposed")
					}
					checks++
					result := probeSuccess(id)
					result.Feedback, _ = domain.NewHookFeedbackCandidate("focus")
					result.Result.StdoutBytes = 5
					return result
				case domain.HookPreModelRequest:
					if tc.name == "host closed" {
						close(closing)
						cancel()
					}
					if tc.name == "cancel in pre" {
						cancel()
					}
				case domain.HookPostModelRequest:
					posts++
					if countRewriteFact(t, j, session.EventForkSummaryFinished) != 1 {
						t.Error("post before terminal")
					}
					if tc.name == "cleanup uncertain" {
						return domain.HookExecution{Result: domain.HookRunResult{Identity: id, Origin: "execution", Status: domain.HookUncertain, Code: domain.HookOutcomeUncertain}}
					}
					data, _ := input.Bytes()
					if !input.CancelledObservation() || strings.Contains(string(data), `"sent":true`) != (tc.name == "cancel before commit") || strings.Contains(string(data), `"usage"`) {
						t.Error("incorrect cancellation observation")
					}
				}
				return probeSuccess(id)
			}, probeDeclaration(t, domain.HookPreModelRequest, false), probeDeclaration(t, domain.HookPostModelRequest, false), first, second)
			r.hooks.trust[second.Reference.Key()] = tc.decision
			admission, code := r.preflightCompactionFor(r.profile, "")
			if code != "" {
				t.Fatal(code)
			}
			op := operation{session: r, profile: r.profile, publish: func(runtimePublication) {}}
			id, _ := domain.GenerateCompactionID()
			progress := make(chan ForkSummaryPhase, 2)
			result := op.generateForkSummary(ctx, t.Context(), id, admission, &forkSummaryWork{progress: progress, hostDone: closing})
			if result.Code != tc.want || result.Summary.Text() != "" || result.Err == nil || r.executionUnavailable() != (tc.want == protocol.CompactionFailureSession) {
				t.Fatal(result.Code, result.Err)
			}
			if tc.decision != protocol.HookTrustSession && checks != 0 || tc.decision == protocol.HookTrustSession && checks != 2 {
				t.Fatal("partial approval launched checks", checks)
			}
			switch tc.name {
			case "cleanup uncertain", "cancel before commit":
				if posts != 1 || !result.Observed || r.threadUsage.ForkSummaries.Count() != 1 || c.focus != "focus\n\nfocus" {
					t.Fatal("cleanup changed confirmed billing or focus", c.focus)
				}
			case "sync unknown":
				if posts != 0 || result.Observed || r.threadUsage.ForkSummaries.Count() != 0 || len(j.snapshot()) != 6 {
					t.Fatal("uncertain write retried or published")
				}
			default:
				if c.generated.Load() != 0 || len(progress) != 1 || (posts == 1) != (tc.name == "cancel in pre") || r.threadUsage.UnavailableForkSummaries != 1 {
					t.Fatal("blocked request reached provider or missing cancellation", posts)
				}
			}
		})
	}
}
