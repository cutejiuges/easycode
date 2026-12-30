package protocol

import (
	"math"
	"strings"
	"testing"

	"easycode/internal/domain"
)

func TestStatusQueryRestrictsScopeAndPreservesIndependentUsage(t *testing.T) {
	session, thread, turn := taskScopeForTest()
	command, err := NewQueryStatusCommand("status")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewAcceptedCommandResult(command, CommandDispositionUpdated); err == nil {
		t.Fatal("read-only query admitted as an update")
	}
	command.text = "extra"
	if command.ValidateForAdmission() == nil {
		t.Fatal("query accepted unrelated text")
	}

	var usage domain.ThreadUsage
	unknown := domain.UnknownUsageMetric()
	missing, _ := domain.NewSampleUsage(unknown, unknown, unknown, unknown, unknown)
	usage.FailedCompactions.Add(missing)
	usage.UnavailableCompactions = 1
	usage.ForkSummaries.Add(missing)
	usage.UnavailableForkSummaries = 2
	large, _ := domain.NewSampleUsage(domain.KnownUsageMetric(math.MaxUint64), unknown, unknown, unknown, unknown)
	usage.Samples.Add(large)
	usage.Samples.Add(large)
	tokens := uint64(95000)
	p := StatusSnapshotPayload{
		Model: "org/model:tag", WorkMode: domain.WorkModePlan, Effort: effortFixture(), Usage: NewThreadUsagePayload(usage),
		Window: &StatusWindowPayload{
			Total:            ContextEstimatePayload{Method: "test", State: domain.TokenEstimateEstimated, Tokens: &tokens},
			WindowConfigured: true, Window: 100000, ReservedOutput: 8000, SafetyMargin: 2000, BudgetState: "over_limit",
		},
	}
	event, err := NewStatusSnapshot(session, thread, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewCorrelatedStatusItem("status", event); err != nil {
		t.Fatal(err)
	}
	got, err := DecodeStatusSnapshot(event)
	failed := got.Usage.FailedCompactions
	if err != nil || got.Model != p.Model || got.Window == nil || got.Usage.Samples != (StatusUsageGroup{Count: 2, State: StatusUsageOverflow}) ||
		got.Usage.Compactions != (StatusUsageGroup{State: StatusUsageEmpty}) || got.Usage.UnavailableCompactions != 1 ||
		got.Usage.ForkSummaries.Count != 1 || got.Usage.UnavailableForkSummaries != 2 ||
		failed.Count != 1 || failed.State != StatusUsageObserved || failed.Usage == nil || failed.Usage.Output.State != domain.UsageMetricUnknown {
		t.Fatal("status query lost observation boundaries", err)
	}

	raw := string(event.Payload)
	for _, invalid := range []string{
		strings.Replace(raw, `,"unavailable_fork_summaries":2`, "", 1),
		strings.Replace(raw, `"count":0,`, "", 1),
		strings.Replace(raw, `"count":0`, `"count":1`, 1),
		strings.Replace(raw, `"count":2`, `"count":2,"count":2`, 1),
		strings.Replace(raw, `"pending":false`, `"pending":null`, 1),
		strings.Replace(raw, `"observed"`, `"overflow"`, 1),
		strings.Replace(raw, `"window_available":true`, `"window_available":false`, 1),
		strings.Replace(raw, "over_limit", "within_limit", 1),
		strings.Replace(raw, p.Model, "../config", 1),
		strings.Replace(raw, `"method":"test"`, `"method":"../private/path"`, 1),
		strings.NewReplacer(`"output":{"state":"unknown"}`, `"output":{"state":"known","value":0}`,
			`"reasoning_output":{"state":"unknown"}`, `"reasoning_output":{"state":"known","value":1}`).Replace(raw),
		`{"extra":0,` + raw[1:],
		`{"parent_thread_id":"` + string(thread) + `",` + raw[1:],
		strings.Replace(raw, "test", strings.Repeat("a", MaxStatusSnapshotBytes-len(raw)), 1),
		strings.Repeat(" ", MaxStatusSnapshotBytes) + raw,
	} {
		bad := event
		bad.Payload = []byte(invalid)
		if bad.Validate() == nil {
			t.Fatal("invalid status snapshot accepted")
		}
	}
	event.TurnID = turn
	if _, err := NewCorrelatedTurnItem("status", event); err == nil {
		t.Fatal("status snapshot became a turn event")
	}
}

func TestStatusHidesUnsafeModelBeforeEncoding(t *testing.T) {
	session, thread, _ := taskScopeForTest()
	for _, model := range []string{"https://unit.invalid/api?name=value", "../other", "tag\x1b[2J", "a\u202eb", strings.Repeat("m", 513)} {
		event, err := NewStatusSnapshot(session, thread, StatusSnapshotPayload{
			Model: model, WorkMode: domain.WorkModeDefault, Effort: effortFixture(), Usage: NewThreadUsagePayload(domain.ThreadUsage{}),
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeStatusSnapshot(event)
		if err != nil || got.Model != "sha256:"+domain.ContentFingerprint([]byte(model)) || got.Window != nil || strings.Contains(string(event.Payload), model) {
			t.Fatal("unsafe model escaped status projection", err)
		}
	}
}

func TestStatusWatchLimitsTheProjectionAndKeepsQueriesSeparate(t *testing.T) {
	session, thread, turn := taskScopeForTest()
	command, err := NewWatchStatusCommand("watch")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewAcceptedCommandResult(command, CommandDispositionQueried); err == nil {
		t.Fatal("watch accepted as single query")
	}
	command.expectedTurnID = turn
	if command.ValidateForAdmission() == nil {
		t.Fatal("watch accepted a target")
	}
	tokens := uint64(0)
	window := StatusWindowPayload{Total: ContextEstimatePayload{Method: "test", State: domain.TokenEstimateEstimated, Tokens: &tokens}, BudgetState: "not_enforced"}
	item, err := NewStatusUpdateItem("watch", session, thread, StatusUpdatePayload{Model: "../private", WorkMode: domain.WorkModeDefault, Effort: effortFixture(), Window: &window})
	if err != nil {
		t.Fatal(err)
	}
	event, ok := item.ContextEvent()
	if !ok || item.Validate() != nil || item.RequestID() != "watch" {
		t.Fatal("status update lost its watch")
	}
	raw := string(event.Payload)
	if strings.Contains(raw, "private") || strings.Contains(raw, `"usage"`) || !strings.Contains(raw, "sha256:") {
		t.Fatal("watch exposed extra information")
	}
	for _, bad := range []string{
		`{"usage":{},` + raw[1:], `{"model":"more",` + raw[1:],
		strings.Replace(raw, `"window_available":true`, `"window_available":null`, 1),
		strings.Replace(raw, "not_enforced", "within_limit", 1),
		strings.Replace(raw, "test", strings.Repeat("a", MaxStatusSnapshotBytes-len(raw)), 1),
		strings.Repeat(" ", MaxStatusSnapshotBytes) + raw,
	} {
		invalid := event
		invalid.Payload = []byte(bad)
		if invalid.Validate() == nil {
			t.Fatal("invalid update accepted")
		}
	}
	event.TurnID = turn
	if _, err := NewCorrelatedTurnItem("watch", event); err == nil {
		t.Fatal("watch became a turn event")
	}
}

func TestCommandWatchRejectsForeignTargetAndUnrelatedFields(t *testing.T) {
	s, h, turn := taskScopeForTest()
	target := ShellTarget{Activation: "mounted", Session: s, Thread: h, Turn: turn, Invocation: string(turn), Started: 3}
	move, err := NewBackgroundExecCommand("move", target)
	if err != nil || move.ShellTarget() != target {
		t.Fatal("missing control target", err)
	}
	move.kind = CommandWatchCommands
	if move.Validate() == nil {
		t.Fatal("target on subscription")
	}
	a := ShellActivity{Target: target, Phase: ShellOffered, Progress: ToolActivityPayload{Tool: ToolShell, InvocationID: target.Invocation, Status: "running", Summary: "pwd"}}
	item, err := NewCommandUpdateItem("watch", s, h, CommandUpdatePayload{Revision: 1, Current: &a})
	if err != nil || item.Validate() != nil {
		t.Fatal("invalid observation", err)
	}
	e, _ := item.ContextEvent()
	e.Payload = append(e.Payload[:len(e.Payload)-1], []byte(`,"pid":9}`)...)
	if _, err := DecodeCommandUpdate(e); err == nil {
		t.Fatal("accepted unrelated pid")
	}
	if _, err := NewCommandUpdateItem("watch", s, h, CommandUpdatePayload{Revision: 2, Finished: target.Started, Current: &a}); err == nil {
		t.Fatal("revived a settled command")
	}
	a.Target.Thread = ""
	if _, err := NewCommandUpdateItem("watch", s, h, CommandUpdatePayload{Revision: 2, Current: &a}); err == nil {
		t.Fatal("invalid target accepted")
	}
	a.Progress.Status, a.Progress.Code = "backgrounded", "user_backgrounded"
	a.Progress.ExitKnown = true
	if _, err := NewToolTerminal(ToolTerminalPayload{ToolActivityPayload: a.Progress, ResultPreview: "moved"}); err == nil {
		t.Fatal("receipt contains exit status")
	}
}

func TestForegroundStopTarget(t *testing.T) {
	s, h, turn := taskScopeForTest()
	child, _ := domain.GenerateThreadID()
	target := ForegroundTarget{Session: s, Parent: h, Turn: turn, Invocation: string(turn), Child: child}
	c, err := NewStopForegroundSubagentCommand("stop", target)
	if got, ok := c.ForegroundTarget(); err != nil || !ok || got != target {
		t.Fatal("invalid target", err)
	}
	a, err := NewAcceptedCommandResult(c, CommandDispositionStopping)
	r, rejected := NewRejectedCommandResult(c, ControlErrorSubagentMismatch)
	if err != nil || rejected != nil || a.RequestID() != c.RequestID() || r.RequestID() != c.RequestID() {
		t.Fatal("lost stop correlation", err, rejected)
	}
	parent, _ := NewStopTurnCommand("parent", turn)
	if _, err := NewRejectedCommandResult(parent, ControlErrorSubagentMismatch); err == nil {
		t.Fatal("rejected wrong kind")
	}
	for _, bad := range []func(*Command){
		func(b *Command) { b.agent.Child = h }, func(b *Command) { b.agent.Invocation = "call-123" },
		func(b *Command) { b.agent.Turn = "" }, func(b *Command) { b.expectedTurnID = turn },
		func(b *Command) { b.kind = CommandManageMCP; b.mcpControl = &MCPControl{} },
		func(b *Command) { b.kind = CommandManageHooks }, func(b *Command) { b.shell.Started = 1 },
		func(b *Command) { b.kind = CommandQueryStatus },
	} {
		b := c
		bad(&b)
		if _, ok := b.ForegroundTarget(); ok || b.Validate() == nil {
			t.Fatal("accepted mixed or malformed command")
		}
	}
}
