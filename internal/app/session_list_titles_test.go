//go:build darwin || linux

package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/session/catalog"
)

func TestSessionListShowsNamedAndUnnamedSessionsOffline(t *testing.T) {
	ctx := context.Background()
	dir := privateAppTempDir(t)
	root := filepath.Join(dir, "sessions")
	repository, err := session.OpenOrCreateRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer repository.Close()
	title := domain.SessionTitle(`解析 👩‍💻 \parser`)
	const model = "fixture\x1b[31m\nmodel"
	threads := make([]domain.ThreadID, 0, 3)
	for _, name := range []domain.SessionTitle{title, title, ""} {
		identity, err := session.GenerateRootIdentity()
		if err != nil {
			t.Fatal(err)
		}
		writer, _, err := session.CreateRootJournal(ctx, repository, identity, session.RootJournalConfig{ServiceID: fixtureServiceID(),
			Provider: domain.ProviderOpenAI, ProviderWire: "responses", Model: model,
			CreationCWD: dir,
		})
		if err != nil {
			t.Fatal(err)
		}
		finishSessionTitleFixture(t, writer, name)
		threads = append(threads, identity.ThreadID)
	}
	paths := dataPaths{sessionRoot: root, catalogPath: filepath.Join(dir, "catalog.json")}
	var stdout, stderr bytes.Buffer
	outcome := ListSessions(ctx, SessionListOptions{
		All: true, Limit: 3, SessionDataRoot: paths.sessionRoot, SessionCatalogPath: paths.catalogPath,
		Output: &stdout, ErrorOutput: &stderr,
	})
	if outcome.Class != ExitSuccess || stderr.Len() != 0 {
		t.Fatalf("offline list = %+v, %q", outcome, &stderr)
	}
	output := stdout.String()
	if strings.Count(output, "  Title: "+string(title)+"\n") != 2 || strings.Count(output, "Title: ") != 2 ||
		strings.Contains(output, "\x1b") || strings.Contains(output, string(fixtureServiceID())) ||
		!strings.Contains(output, "easycode --resume <thread-id>") || !strings.Contains(output, "--profile NAME --resume") ||
		!strings.Contains(output, "--config <PATH>") {
		t.Fatalf("unexpected list output: %s", output)
	}
	for _, thread := range threads {
		if strings.Count(output, "\n"+string(thread)+"\n") != 1 {
			t.Fatalf("list did not preserve complete thread id %q: %s", thread, output)
		}
	}
	options := SessionListOptions{All: true, Search: "PARSER", Limit: 1, SessionDataRoot: root, SessionCatalogPath: paths.catalogPath, Output: &stdout, ErrorOutput: &stderr}
	list := func(class ExitClass) string {
		t.Helper()
		stdout.Reset()
		stderr.Reset()
		deps := defaultSessionListDependencies()
		deps.workingDirectory = func() (string, error) { return dir, nil }
		if result := listSessions(ctx, options, deps); result.Class != class || class != ExitSuccess && stdout.Len() != 0 {
			t.Fatal(result, &stdout, &stderr)
		}
		return stdout.String()
	}
	first := list(ExitSuccess)
	_, token, _ := strings.Cut(first, "Next cursor:\n")
	options.Cursor, _, _ = strings.Cut(token, "\n")
	if options.Cursor == "" || !strings.Contains(first, "1-1 of 2") || !strings.Contains(first, string(threads[1])) {
		t.Fatal(first)
	}
	options.All = false
	list(ExitRuntimeFailure)
	options.All, options.Search = true, "parse"
	list(ExitRuntimeFailure)
	options.Search, options.Limit = "parser", 200
	requireNoError(t, os.Remove(paths.catalogPath))
	// 未命中线程的忙碌状态只改变全存储警告。
	busy, err := repository.Open(ctx, threads[2])
	requireNoError(t, err)
	last := list(ExitSuccess)
	requireNoError(t, busy.Close())
	if !strings.Contains(last, "2-2 of 2") || !strings.Contains(last, string(threads[0])) || strings.Contains(last, "Next cursor") || !strings.Contains(stderr.String(), "1 busy") {
		t.Fatal(last, &stderr)
	}
	applicationConfig := config.Config{Provider: config.Provider{Family: domain.ProviderOpenAI, Model: model, BaseURL: "https://example.invalid"}}
	before, err := selectContinueThread(ctx, paths, repository, applicationConfig, "responses", dir)
	if err != nil || before != threads[2] {
		t.Fatalf("--continue before rename chose %q, %v", before, err)
	}
	lease, err := repository.Open(ctx, threads[0])
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := session.NewLoader().Load(ctx, lease)
	if err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	writer, err := session.StartJournalWriter(lease, loaded.Identity, loaded.NextSequence)
	if err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	finishSessionTitleFixture(t, writer, "Revisited parser")
	list(ExitRuntimeFailure)
	after, err := selectContinueThread(ctx, paths, repository, applicationConfig, "responses", dir)
	if err != nil || after != threads[0] {
		t.Fatalf("--continue after rename chose %q, %v", after, err)
	}
}

func TestSessionCursorProjection(t *testing.T) {
	root, _, thread := installPreviewFixture(t, readAppTestFile(t, "../session/testdata/current/input_only_openai.jsonl"))
	q := catalog.ListQuery{Scope: catalog.ListAllDirectories}
	paths := dataPaths{sessionRoot: root, catalogPath: filepath.Join(filepath.Dir(root), "catalog.json")}
	matches, _, err := loadSessionList(t.Context(), paths, q, thread, defaultSessionListDependencies())
	requireNoError(t, err)
	digest, err := sessionListDigest(t.Context(), q, matches)
	requireNoError(t, err)
	// 用固定日志的独立投影摘要与最长时间锚点锁定字段顺序和外部编码。
	const token = "MTk3MC0wMS0wMVQwMDowMDowMC4xMjM0NTY3ODlaCjAwMDAwMDAwLTAwMDEtNzAwMC04MDAwLTAwMDAwMDAwMDAwMgphNGJjZDRjM2YxY2NlMDA0OGIwNThjMTllYmE1Y2UyOTU1YWM5NTZjNTM3MzJiYTIyMGZiM2Q4MGFlNzQ0N2Iw"
	entry, _ := matches.At(0)
	entry.UpdatedAt = entry.UpdatedAt.Add(123456789)
	c, err := parseSessionCursor(token)
	if err != nil || c.thread != thread || !c.updated.Equal(entry.UpdatedAt) || encodeSessionCursor(digest, entry) != token {
		t.Fatal("cursor encoding changed", err)
	}
	for _, bad := range []string{token + "=", token[:100] + "\n" + token[100:], token[1:]} {
		if _, err := parseSessionCursor(bad); err == nil {
			t.Fatal("accepted invalid cursor")
		}
	}
}

func finishSessionTitleFixture(t *testing.T, writer *session.JournalWriter, title domain.SessionTitle) {
	t.Helper()
	ctx := context.Background()
	var appendErr error
	if title != "" {
		var draft session.RecordDraft
		draft, appendErr = session.NewSessionTitleUpdatedDraft(title)
		if appendErr == nil {
			_, appendErr = writer.AppendBatch(ctx, []session.RecordDraft{draft})
		}
	}
	if closeErr := writer.Close(ctx); appendErr != nil || closeErr != nil {
		t.Fatalf("write title: %v; close: %v", appendErr, closeErr)
	}
}

type failedDiscovery struct {
	t   *testing.T
	err error
}

func (failedDiscovery) Open(context.Context) error { return nil }
func (failedDiscovery) Close() error               { return nil }
func (c failedDiscovery) Reconcile(context.Context, *session.Repository) (catalog.ReconciliationReport, error) {
	return catalog.ReconciliationReport{}, c.err
}
func (c failedDiscovery) Snapshot(context.Context) (catalog.DiscoverySnapshot, error) {
	c.t.Error("query after failed reconciliation")
	return catalog.DiscoverySnapshot{}, c.err
}

func TestPickerRejectsJournalCleanupFailure(t *testing.T) {
	for _, primary := range []error{fault.New(fault.CodeSessionBusy, "subagent is still active"), nil} {
		a := assembledSession{agentLeases: &resourceCleanup{}}
		attempt := &recoveryAttempt{}
		order := ""
		failed := errors.New("agent lease close")
		a.agentLeases.add(func() error { order += "A"; return failed })
		if primary == nil {
			a.agentLeases.add(func() error { order += "B"; return failed })
		}
		err := a.finishAgents(attempt, primary)
		if !errors.Is(attempt.cleanupErr, failed) || !errors.Is(err, failed) || primary != nil && !errors.Is(err, primary) || a.releaseAgents() != nil || primary == nil && order != "BA" || primary != nil && order != "A" {
			t.Fatal("lost child lease cleanup", order, err)
		}
	}
	failure := fault.New(fault.CodeSessionWrite, "session cannot continue")
	if got := pickerCleanupFailure(errors.Join(failure, context.Canceled)); got.Failure.Code != fault.CodeSessionWrite || got.ExitCode() != 1 {
		t.Fatalf("lost failed session on shutdown: %#v", got)
	}
	deps := defaultSessionListDependencies()
	paths := dataPaths{sessionRoot: filepath.Join(privateAppTempDir(t), "sessions")}
	for _, fatal := range []bool{false, true} {
		cause := context.Canceled
		if fatal {
			cause = errors.Join(cause, &catalog.JournalCloseError{Err: errors.New("journal close")})
		}
		deps.newCatalog = func(catalog.Config) (sessionListCatalog, error) { return failedDiscovery{t, cause}, nil }
		result, err := loadSessionCatalog(t.Context(), paths, deps)
		if !errors.Is(err, context.Canceled) || result.cleanupFailed != fatal {
			t.Fatal("incorrect cleanup classification", result.cleanupFailed, err)
		}
	}
}
