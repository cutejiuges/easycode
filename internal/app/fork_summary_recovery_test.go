package app

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/secret"
	"easycode/internal/session"
)

func TestForkSummaryRecoveryClosesOnlyOutstandingFacts(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	workspace := privateAppTempDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("recovery contacted a provider") }))
	defer server.Close()
	cfg := config.Config{Provider: config.Provider{Family: domain.ProviderOpenAI, Model: "claude-test", BaseURL: server.URL, APIKey: secret.New("fixture-key")}}
	runner := &compactionFixtureRunner{t: t, fork: true}
	hooks := compactionFixtureHooks(t, runner, "manual")
	snapshot, err := hooks.loadHooks(ctx, "", "")
	requireNoError(t, err)
	checks, err := snapshot.PreCompactChecks(domain.CompactionManual)
	requireNoError(t, err)
	base := liveServiceHistory(t, prefixLines(readTitleFixture(t, "compaction_completed_openai.jsonl"), 8), cfg.Provider.ServiceID())
	suffix := readTitleFixture(t, "fork_summary_openai_suffix.jsonl")
	rows := bytes.Split(suffix, []byte{'\n'})
	first, err := session.DecodeRecord(rows[0])
	requireNoError(t, err)
	start, err := session.DecodeForkSummaryStartedPayload(first)
	requireNoError(t, err)
	plan, err := session.NewPreCompactPlan(start.ID, start.Scope, start.Source, "", checks)
	requireNoError(t, err)
	target, err := domain.NewPreCompactHookTarget(start.ID, start.Scope)
	requireNoError(t, err)
	id, err := domain.NewPreCompactHookRunIdentity(target, plan.Digest(), 0)
	requireNoError(t, err)
	ref := checks[0].Reference
	ref.Async = true
	ref.Feedback = domain.HookFeedbackNone
	activation := string(first.ThreadID)
	async, err := domain.NewIndependentHookIdentity(target, ref, activation, 0)
	requireNoError(t, err)
	// 在相同原生前缀上模拟同步检查中断和两个异步结算切点。
	build := func(seq uint64) func(session.RecordDraft, error) []byte {
		return func(d session.RecordDraft, err error) []byte {
			t.Helper()
			requireNoError(t, err)
			r, err := session.BuildRecord(session.Identity{SessionID: first.SessionID, ThreadID: first.ThreadID}, d, seq, first.Timestamp, seq, 0, 1)
			requireNoError(t, err)
			_, line, err := session.EncodeRecord(r)
			requireNoError(t, err)
			return append(line, '\n')
		}
	}
	planned := build(9)(session.NewForkSummaryStartedDraft(start.ID, start.Source, plan))
	active := append(planned, build(10)(session.NewPreCompactHookStartedDraft(id))...)
	pending := append(prefixLines(suffix, 1), build(10)(session.NewHookRunStartedDraft("", session.HookRunStarted{ActivationID: activation, Identity: async, Reference: ref}))...)
	record, err := session.DecodeRecord(rows[1])
	requireNoError(t, err)
	finished, err := session.DecodeForkSummaryFinishedPayload(record)
	requireNoError(t, err)
	settling := append(bytes.Clone(pending), build(11)(session.NewForkSummaryFinishedDraft(finished))...)
	for _, tc := range []struct {
		name     string
		facts    []byte
		observed uint64
		async    bool
	}{
		{"admitted", prefixLines(suffix, 1), 0, false},
		{"checking", active, 0, false},
		{"before terminal", pending, 0, true},
		{"after terminal", settling, 1, true},
		{"closed", suffix, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := bytes.Join([][]byte{base, tc.facts}, nil)
			root, path, thread := installPreviewFixture(t, prefix)
			var saved []byte
			for range 2 {
				res := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: root}, string(thread), false, workspace, hooks)
				mustStartTUIControlSession(t, ctx, res)
				usage := queryFixtureStatus(t, ctx, res, "restored-summary").Usage
				closeAppTestResources(t, res)
				if usage.Samples.Count != 1 || usage.Compactions.Count != 0 || usage.UnavailableCompactions != 0 ||
					usage.ForkSummaries.Count != tc.observed || usage.UnavailableForkSummaries != 1-tc.observed {
					t.Fatal("fork summary usage was lost, duplicated or charged as an installation")
				}
				current := readAppTestFile(t, path)
				if !bytes.HasPrefix(current, prefix) || saved != nil && !bytes.Equal(saved, current) || runner.runs != 0 {
					t.Fatal("recovery rewrote the original, repeated a check or charged twice")
				}
				saved = current
			}
			loaded, replay := loadToolLoopPlan(t, root, thread)
			if replay.HasRecoveryWork() || len(replay.ForkSummaries) != 1 || len(replay.Compactions) != 0 || len(replay.NativeCommits) != 2 {
				t.Fatal("recovery changed the source window or left an obligation")
			}
			op := replay.ForkSummaries[0]
			if op.Started.Source != start.Source || op.Finished.ID != start.ID || tc.observed == 0 && op.Finished.Outcome != session.ForkSummaryInterrupted {
				t.Fatal("recovered the wrong source operation")
			}
			added := 1 - int(tc.observed)
			if tc.async {
				added++
				closure, err := session.DecodeHookRunFinished(loaded.Records[len(loaded.Records)-1])
				if err != nil || closure.Result.Identity != async || closure.Result.Origin != "recovery" || closure.Result.Status != domain.HookUncertain {
					t.Fatal("missing async recovery after terminal", err)
				}
			}
			if len(loaded.Records) != bytes.Count(prefix, []byte{'\n'})+added {
				t.Fatal("recovery synthesized extra records")
			}
		})
	}
}

func TestForkSummaryRejectsInvalidEvidenceBeforeRepair(t *testing.T) {
	ctx := t.Context()
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("invalid journal contacted a provider") }))
	defer server.Close()
	source := config.Provider{Family: domain.ProviderOpenAI, Model: "claude-test", BaseURL: server.URL, APIKey: secret.New("fixture-key")}
	target := source
	target.Family, target.Model = domain.ProviderAnthropic, "fixture-target"
	base := liveServiceHistory(t, prefixLines(readTitleFixture(t, "compaction_completed_openai.jsonl"), 8), source.ServiceID())
	suffix := readTitleFixture(t, "fork_summary_openai_suffix.jsonl")
	origin := corruptThinkingFact(t, readTitleFixture(t, "summary_branch_anthropic.jsonl"), domain.ContentFingerprint([]byte("https://other.invalid")), string(target.ServiceID()))
	for _, tc := range []struct {
		name         string
		provider     config.Provider
		prefix, data []byte
		from, to     string
	}{
		{"open source", source, base, prefixLines(suffix, 1), "dc5305be8cd7f531", "ec5305be8cd7f531"},
		{"closed source", source, base, suffix, "dc5305be8cd7f531", "ec5305be8cd7f531"},
		{"usage", source, base, suffix, `"output":{"state":"unknown"}`, `"output":{"state":"known","value":0}`},
		{"imported body", target, nil, origin, "Scope preserved.", "Scope corrupted."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{Provider: tc.provider}
			body := corruptThinkingFact(t, tc.data, tc.from, tc.to)
			invalid := bytes.Join([][]byte{tc.prefix, body, []byte(`{"seq":`)}, nil)
			root, path, thread := installPreviewFixture(t, invalid)
			if _, _, err := previewSession(ctx, root, thread, defaultPreviewDependencies()); err == nil {
				t.Fatal("invalid evidence was previewed")
			}
			res, err := openChatResources(ctx, cfg, root, string(thread), privateAppTempDir(t))
			if res != nil {
				closeAppTestResources(t, res)
			}
			if fault.Project(err).Code != fault.CodeSessionCorruption || !bytes.Equal(readAppTestFile(t, path), invalid) {
				t.Fatal("invalid evidence was repaired or resumed", err)
			}
		})
	}
}
