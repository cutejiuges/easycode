package runtime

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider/testsupport"
	"easycode/internal/session"
	"easycode/internal/tool"
)

type mcpGate struct {
	invalid chan struct{}
	send    func()
}

func (g *mcpGate) Recheck(context.Context) error { return nil }
func (g *mcpGate) Invalidated() <-chan struct{}  { return g.invalid }
func (g *mcpGate) Call(_ context.Context, _ tool.MCPInput, _ func(tool.MCPProgress)) tool.MCPReply {
	g.send()
	return tool.DecodeMCPReply([]byte(`{"content":[{"type":"text","text":"note"}]}`))
}

func TestMCPAdmission(t *testing.T) {
	base := testsupport.MCPTools(t)
	for _, mode := range []string{"approved", "invalid", "after approval", "cancel", "sync", "budget"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			journal := &fakeJournal{}
			if mode == "sync" {
				journal.failAt = 2
			}
			r, _, _ := runtimeExecFixture(t, journal)
			sends := 0
			gate := &mcpGate{invalid: make(chan struct{}), send: func() {
				sends++
				b := journal.snapshot()
				if len(b) != 2 || b[0][0].EventKind() != session.EventToolApprovalDecided || b[1][0].EventKind() != session.EventToolExecutionStarted {
					t.Fatal("sent before admission")
				}
			}}
			binding, err := tool.NewMCPBinding(base.MCPBindings()[0].Definition(), tool.NewContentDigest([]byte(mode)), gate)
			requireNoError(t, err)
			catalog, err := base.WithMCP([]tool.MCPBinding{binding})
			requireNoError(t, err)
			call, err := catalog.DecodeReadyCall(domain.ProviderOpenAI, binding.Definition().Identity().ModelName(), tool.WireStructured, "one", []byte("{}"))
			requireNoError(t, err)
			id, _ := tool.GenerateInvocationID()
			inv, err := tool.NewInvocation(id, call)
			requireNoError(t, err)
			var events []protocol.Event
			approve := execApprovalEmitter(t, r, tool.ApprovalAllowOnce, &events)
			emit := func(e protocol.Event) {
				if e.Kind == protocol.EventToolApprovalRequested {
					p, err := protocol.DecodeToolApprovalRequested(e)
					requireNoError(t, err)
					if p.MCP == nil || p.MCP.Arguments != "{}" || p.MCP.Allowance != 64<<10 {
						t.Fatal("incomplete review")
					}
					if mode == "invalid" {
						close(gate.invalid)
						a, _ := tool.NewApprovalResponse(tool.ApprovalRequestID(p.RequestID), runtimeTurnID, id, tool.CandidateFingerprint(p.Fingerprint), tool.ApprovalAllowOnce, "")
						if r.ResolveToolApproval(a) == nil {
							t.Fatal("stale selection accepted")
						}
						return
					}
				}
				approve(e)
				if mode == "after approval" && e.Kind == protocol.EventToolApprovalResolved {
					close(gate.invalid)
				}
				if mode == "cancel" && e.Kind == protocol.EventToolApprovalRequested {
					cancel()
				}
			}
			tg := toolGroup{session: r, emit: emit, catalog: catalog}
			if mode == "budget" {
				b := tool.NewResultBudget()
				for range 4 {
					requireNoError(t, b.BeginSample(2))
					for range 2 {
						n, err := b.Allowance(tool.CapabilityRead)
						requireNoError(t, err)
						m, err := tool.NewResultBudgetMetadata(n, n, tool.BudgetPreserved)
						requireNoError(t, err)
						requireNoError(t, b.Commit(tool.CapabilityRead, m))
					}
				}
				requireNoError(t, b.BeginSample(1))
				tg.resultBudget = b
			}
			seedRuntimeToolCall(t, &tg, runtimeTurnID, inv, 0, 0)
			result, _, err := tg.executeExclusiveCall(ctx, emit, runtimeTurnID, inv)
			if mode == "sync" {
				if err == nil || sends != 0 {
					t.Fatal("sent after failed sync")
				}
				return
			}
			requireNoError(t, err)
			if mode == "approved" {
				if sends != 1 || result.Preview().Text() != "note" {
					t.Fatal(result.Code(), sends)
				}
			} else if sends != 0 || (mode == "cancel" || mode == "after approval") && result.Code() != "cancelled_before_execution" {
				t.Fatal("revocation failed")
			}
			b := journal.snapshot()
			if mode == "budget" && (len(b) != 1 || result.Code() != "result_budget_exceeded" || result.Budget().Allowance() != tool.SafetyResultBytes) {
				t.Fatal("exhausted budget passed admission")
			}
			if mode == "after approval" && (len(b) != 2 || b[1][0].EventKind() != session.EventToolCallResult) {
				t.Fatal("revocation passed start")
			}
			if mode == "invalid" {
				fact, err := session.DecodeToolApprovalDecidedPayload(session.Record{EventKind: b[0][0].EventKind(), Payload: b[0][0].PayloadBytes()})
				if err != nil || len(b[0]) != 2 || fact.Source != session.ApprovalSourceMCPInvalidation || result.Code() != "mcp_definition_changed" {
					t.Fatal("lost invalidation", err)
				}
			}
			draft, err := session.NewToolCallReadyDraft(runtimeTurnID, inv, 0, 0)
			requireNoError(t, err)
			ready, err := session.DecodeToolCallReadyPayload(session.Record{EventKind: draft.EventKind(), Payload: draft.PayloadBytes()})
			requireNoError(t, err)
			offline, err := ready.Domain()
			requireNoError(t, err)
			last := b[len(b)-1]
			d := last[len(last)-1]
			payload, err := session.DecodeToolCallResultPayload(session.Record{EventKind: d.EventKind(), Payload: d.PayloadBytes()})
			requireNoError(t, err)
			restored, err := payload.Domain(offline)
			if err != nil || !offline.Equal(inv) || restored.Preview() != result.Preview() {
				t.Fatal("offline pairing", err)
			}
		})
	}
}

func TestMCPRecovery(t *testing.T) {
	data, err := os.ReadFile("../session/testdata/current/mcp.jsonl")
	requireNoError(t, err)
	const thread = domain.ThreadID("00000000-0001-7000-8000-000000000002")
	for i, code := range []string{"session_interrupted_before_approval", "session_interrupted_before_execution", "outcome_uncertain", "ok", "ok"} {
		t.Run(strconv.Itoa(8+i), func(t *testing.T) {
			ctx := t.Context()
			prefix := bytes.Join(bytes.SplitAfter(data, []byte("\n"))[:8+i], nil)
			repo, err := session.OpenOrCreateRepository(filepath.Join(t.TempDir(), "sessions"))
			requireNoError(t, err)
			defer repo.Close()
			lease, err := repo.Create(ctx, thread)
			requireNoError(t, err)
			path, err := repo.JournalPath(thread)
			requireNoError(t, err)
			requireNoError(t, os.WriteFile(path, prefix, 0600))
			loaded, err := session.NewLoader().Load(ctx, lease)
			requireNoError(t, err)
			p, err := session.NewReplayPlanner().Plan(ctx, loaded)
			requireNoError(t, err)
			plan, ok := p.TurnRecovery().(session.ToolRecoveryPlan)
			if !ok {
				t.Fatal("expected unfinished turn")
			}
			writer, err := session.StartJournalWriter(lease, loaded.Identity, loaded.NextSequence)
			requireNoError(t, err)
			defer writer.Close(ctx)
			r, _, runner, _ := hookRuntimeFixture(t, writer, 0)
			bindRuntimeRecoveryFixture(t, r, plan)
			requireNoError(t, r.ReconcileToolTurn(ctx, plan))
			requireNoError(t, writer.Close(ctx))
			if runner.runs != 0 || r.conversation.(*fakeConversation).calls.Load() != 0 {
				t.Fatal("unexpected external action")
			}
			after, err := os.ReadFile(path)
			requireNoError(t, err)
			lease, err = repo.Open(ctx, thread)
			requireNoError(t, err)
			defer lease.Close()
			loaded, err = session.NewLoader().Load(ctx, lease)
			requireNoError(t, err)
			sealed, err := session.NewReplayPlanner().Plan(ctx, loaded)
			requireNoError(t, err)
			again, err := os.ReadFile(path)
			if err != nil || !bytes.HasPrefix(after, prefix) || !bytes.Equal(again, after) || sealed.TurnRecovery() != nil || len(sealed.Tools) != 1 || sealed.Tools[0].Result.Code() != code {
				t.Fatal("unexpected recovery", err, code)
			}
		})
	}
}

func TestMCPBoundaries(t *testing.T) {
	catalog := testsupport.MCPTools(t)
	b := catalog.MCPBindings()[0]
	gate := &mcpGate{invalid: make(chan struct{})}
	bound, err := tool.NewMCPBinding(b.Definition(), b.Digest(), gate)
	requireNoError(t, err)
	c, err := catalog.WithMCP([]tool.MCPBinding{bound})
	requireNoError(t, err)
	op := operation{catalog: c}
	before := op.sampleCatalog()
	close(gate.invalid)
	changed, err := op.narrowCatalog(t.Context(), false)
	if err != nil || !changed || len(before.MCPBindings()) != 1 || len(op.sampleCatalog().MCPBindings()) != 0 {
		t.Fatal("admission snapshot mutated", err)
	}
	gate.invalid = make(chan struct{})
	if changed, err = op.narrowCatalog(t.Context(), true); err != nil || changed || len(op.sampleCatalog().MCPBindings()) != 0 {
		t.Fatal("selection expanded")
	}
	now := time.Unix(1, 0)
	var events []protocol.Event
	p := mcpProgress{id: "018f1d8a-7b5c-7def-8123-456789abcdef", now: func() time.Time { return now }, send: func(v protocol.MCPCallProgress) {
		event, err := protocol.NewMCPCallProgress(v)
		requireNoError(t, err)
		events = append(events, event)
	}}
	for _, delta := range []int{0, 99, 1} {
		now = now.Add(time.Duration(delta) * time.Millisecond)
		p.observe(tool.MCPProgress{Value: 1, Total: 2})
	}
	if len(events) != 2 {
		t.Fatal("progress throttle")
	}
	e := events[0]
	e.Payload = append(bytes.Clone(e.Payload[:len(e.Payload)-1]), []byte(`,"command":"ignored"}`)...)
	if _, err := protocol.DecodeMCPCallProgress(e); err == nil {
		t.Fatal("mixed event")
	}
	r, _, _ := runtimeExecFixture(t, &fakeJournal{})
	worker := startLoopWorker(t.Context(), r, r.profile, func(_ context.Context, op *operation) error {
		op.emit(events[0])
		return nil
	})
	defer worker.cancel()
	if err := <-worker.finished; err != nil {
		t.Fatal(err)
	}
}
