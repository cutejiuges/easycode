package context

import (
	stdcontext "context"
	"strings"
	"testing"

	"easycode/internal/context/estimate"
	"easycode/internal/domain"
	"easycode/internal/tool"
)

type planningReadExecutor struct{}

func (planningReadExecutor) Execute(stdcontext.Context, tool.ReadInvocation) tool.ReadExecution {
	return tool.ReadExecution{}
}

type planningGlobExecutor struct{}

func (planningGlobExecutor) Execute(stdcontext.Context, tool.GlobInvocation, tool.TextOutputCapture) tool.SearchExecution {
	return tool.SearchExecution{}
}

type planningGrepExecutor struct{}

func (planningGrepExecutor) Execute(stdcontext.Context, tool.GrepInvocation, tool.TextOutputCapture) tool.SearchExecution {
	return tool.SearchExecution{}
}

func TestPlannerBudgetBoundaryAndOverLimit(t *testing.T) {
	t.Parallel()
	base, err := NewPlanner().Plan(mustPlanningInput(t, emptyHistory(domain.ProviderOpenAI), estimatedFootprint(t, domain.ProviderOpenAI, 0, 0), "", DisabledBudget()))
	if err != nil {
		t.Fatal(err)
	}
	profile, _ := NewProviderProfile(domain.ProviderOpenAI, "fixture-model")
	child, err := profile.ForAgent(domain.Explore, DisabledBudget())
	if err != nil {
		t.Fatal(err)
	}
	catalog, _ := tool.AgentCatalog(domain.Explore)
	view, _ := catalog.View(domain.ProviderOpenAI)
	project := projectInstructions(t, "AGENTS.md", "test instructions")
	cost := child.AgentInitialCost(view, project, "inspect", DisabledBudget())
	tight, err := NewBudget(cost, 4096, 1)
	if err != nil || cost <= 4097 || child.AgentInitialCost(view, project, "inspect", tight) != 0 || child.AgentInitialCost(view, emptyProjectInstructions(t), "inspect", DisabledBudget()) >= cost {
		t.Fatal("incorrect initial child cost", cost, err)
	}
	tools, err := testToolCatalog(t).View(domain.ProviderOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	toolTokens, _ := estimate.Bytes(tools.BuiltinDefinitions().Bytes()).Tokens()
	baseTokens := toolTokens + 256
	if total, known := base.TotalEstimate().Tokens(); !known || total != baseTokens {
		t.Fatalf("default estimate = %d, want %d", total, baseTokens)
	}
	// 反推使 80% 软阈值恰好等于当前估算的最小可用窗口。
	autoBudget, err := NewBudget((baseTokens*5+3)/4+2, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewAutoCompactionPolicy(true, autoBudget, 1)
	if err != nil {
		t.Fatal(err)
	}
	threshold, enabled := policy.Threshold()
	if decision, err := policy.Decide(base.TotalEstimate(), false); err != nil || !enabled || threshold != baseTokens || decision != AutoCompactionEligible {
		t.Fatalf("auto compaction at %d = %s, %v", threshold, decision, err)
	}
	budget, err := NewBudget(baseTokens+10, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	within, err := NewPlanner().Plan(mustPlanningInput(t, emptyHistory(domain.ProviderOpenAI), estimatedFootprint(t, domain.ProviderOpenAI, 0, 0), strings.Repeat("x", 32), budget))
	if err != nil {
		t.Fatal(err)
	}
	if within.Decision().State() != BudgetWithinLimit {
		t.Fatalf("boundary decision = %q", within.Decision().State())
	}
	over, err := NewPlanner().Plan(mustPlanningInput(t, emptyHistory(domain.ProviderOpenAI), estimatedFootprint(t, domain.ProviderOpenAI, 0, 0), strings.Repeat("x", 33), budget))
	if err != nil {
		t.Fatal(err)
	}
	if over.Decision().State() != BudgetOverLimit {
		t.Fatalf("over decision = %q", over.Decision().State())
	}
}

func TestImportedSummaryBudgetUsesTheWholeCandidate(t *testing.T) {
	family := domain.ProviderOpenAI
	profile, _ := NewProviderProfile(family, "fixture-model")
	tools := testToolCatalog(t)
	instructions := emptyProjectInstructions(t)
	plan := func(text string, footprint domain.NativeHistoryFootprint, budget Budget) ContextPlan {
		t.Helper()
		summary, err := domain.NewContextSummary(text)
		if err != nil {
			t.Fatal(err)
		}
		view, err := domain.NewActiveContextView(emptyHistory(family), summary, 1)
		if err != nil {
			t.Fatal(err)
		}
		input, err := NewWindowPlanningInput(profile, tools, instructions, domain.SkillCatalog{}, domain.NewNoTaskProgress(), view, footprint, budget)
		if err != nil {
			t.Fatal(err)
		}
		candidate, err := NewPlanner().Plan(input)
		if err != nil {
			t.Fatal(err)
		}
		return candidate
	}
	full := estimatedFootprint(t, family, 1, 90)
	base := plan("alpha", full, DisabledBudget())
	replaced := plan("bravo", full, DisabledBudget())
	first, _ := base.CachePlan().StablePrefixFingerprint()
	second, _ := replaced.CachePlan().StablePrefixFingerprint()
	history := func(p ContextPlan) string {
		for _, segment := range p.CachePlan().Segments() {
			if segment.ID() == string(SourceCommittedHistory) {
				return segment.Fingerprint()
			}
		}
		return ""
	}
	if first != second || history(base) == history(replaced) {
		t.Fatal("equal-length summaries must change only the history fingerprint")
	}
	total, ok := base.TotalEstimate().Tokens()
	exact, _ := NewBudget(total+2, 1, 1)
	short, _ := NewBudget(total+1, 1, 1)
	unknown, _ := domain.NewUnknownTokenEstimate(estimate.MethodByteHeuristic)
	missing, _ := domain.NewNativeHistoryFootprint(family, 1, unknown)
	if !ok || base.Decision().State() != BudgetNotEnforced ||
		plan("alpha", full, exact).Decision().State() != BudgetWithinLimit ||
		plan("alpha", full, short).Decision().State() != BudgetOverLimit ||
		plan("alpha", missing, exact).Decision().State() != BudgetIndeterminate {
		t.Fatal("summary budget ignored the candidate footprint or its measurement state")
	}
}

func TestPlannerCacheFingerprintIgnoresVolatileInputAndSecrets(t *testing.T) {
	t.Parallel()
	profile, err := NewProviderProfile(domain.ProviderAnthropic, "claude-test")
	if err != nil {
		t.Fatal(err)
	}
	history := emptyHistory(domain.ProviderAnthropic)
	footprint := estimatedFootprint(t, domain.ProviderAnthropic, 0, 0)
	empty := emptyProjectInstructions(t)
	catalog := testToolCatalog(t)
	firstInput, _ := testPlanningInput(profile, catalog, empty, planningHistoryWithInput(history, "first secret-input"), footprint, NewSamplingInput(), DisabledBudget())
	secondInput, _ := testPlanningInput(profile, catalog, empty, planningHistoryWithInput(history, "second secret-input"), footprint, NewSamplingInput(), DisabledBudget())
	first, _ := NewPlanner().Plan(firstInput)
	second, _ := NewPlanner().Plan(secondInput)
	firstFingerprint, _ := first.CachePlan().StablePrefixFingerprint()
	secondFingerprint, _ := second.CachePlan().StablePrefixFingerprint()
	if firstFingerprint != secondFingerprint {
		t.Fatal("volatile input changed stable prefix")
	}
	stableJSON := string(first.CachePlan().Segments()[0].CanonicalJSON())
	for _, forbidden := range []string{"api-key", "base_url", "cwd", "session"} {
		if strings.Contains(stableJSON, forbidden) {
			t.Fatalf("stable profile contains %q: %s", forbidden, stableJSON)
		}
	}
}

func TestPlannerSessionStartContextChangesOnlyCommittedHistory(t *testing.T) {
	t.Parallel()
	const family = domain.ProviderOpenAI
	const revision = 5
	profile, _ := NewProviderProfile(family, "fixture-model")
	scope, _ := domain.ParseSessionStartHookScope("compact")
	digest := domain.HookDigest(nil)
	hook, err := domain.NewSessionStartHookDeclaration(domain.HookSourceProject, domain.HookFeedbackModel, digest, "workspace-context", scope, "true", 5)
	if err != nil {
		t.Fatal(err)
	}
	summary, _ := domain.NewContextSummary("fresh checkpoint")
	catalog, project := testToolCatalog(t), emptyProjectInstructions(t)
	plan := func(body string) (ContextPlan, Segment) {
		t.Helper()
		history := planningHistoryWithInput(emptyHistory(family), "real user input")
		if body != "" {
			text, err := domain.WrapSessionStartContext(domain.SessionStartCompact, body)
			if err != nil {
				t.Fatal(err)
			}
			history.CheckpointContexts = []domain.SemanticCheckpointContext{{Context: domain.SessionStartContext{
				Target: domain.SessionStartTarget{Source: domain.SessionStartCompact, Scope: domain.ManualCompactionScope(),
					CompactionID: "01900000-0000-7000-8000-000000000005", CheckpointSequence: 10, CheckpointRevision: 3, CheckpointDigest: digest},
				Items: []domain.SessionStartContextItem{{Reference: hook.Reference, Text: text}},
			}}}
		}
		active, err := domain.NewActiveContextView(history, summary, revision)
		if err != nil {
			t.Fatal(err)
		}
		input, err := NewPlanningInput(profile, catalog, project, active, estimatedFootprint(t, family, revision, 0), NewSamplingInput(), DisabledBudget())
		if err != nil {
			t.Fatal(err)
		}
		value, err := NewPlanner().Plan(input)
		if err != nil {
			t.Fatal(err)
		}
		segments := value.CachePlan().Segments()
		return value, segments[len(segments)-2]
	}
	without, _ := plan("")
	first, current := plan("workspace facts A")
	second, changed := plan("workspace facts B")
	firstStable, _ := first.CachePlan().StablePrefixFingerprint()
	secondStable, _ := second.CachePlan().StablePrefixFingerprint()
	canonical := string(current.CanonicalJSON())
	before, _ := without.TotalEstimate().Tokens()
	after, _ := first.TotalEstimate().Tokens()
	contextIndex := strings.Index(canonical, "workspace facts A")
	inputIndex := strings.Index(canonical, "real user input")
	if firstStable != secondStable || current.Fingerprint() == changed.Fingerprint() || after <= before ||
		contextIndex < 0 || contextIndex >= inputIndex ||
		strings.Contains(canonical, "01900000-0000") || strings.Contains(canonical, "workspace-context") {
		t.Fatalf("session start context did not change only the dynamic history: %s", canonical)
	}
}

func TestPlannerProjectInstructionFingerprintUsesContentAndRelativeSource(t *testing.T) {
	t.Parallel()
	first := planWithProjectInstructions(t, projectInstructions(t, "AGENTS.md", "same"), "input", DisabledBudget())
	changedContent := planWithProjectInstructions(t, projectInstructions(t, "AGENTS.md", "changed"), "input", DisabledBudget())
	changedSource := planWithProjectInstructions(t, projectInstructions(t, "nested/AGENTS.md", "same"), "input", DisabledBudget())
	changedInput := planWithProjectInstructions(t, projectInstructions(t, "AGENTS.md", "same"), "different input", DisabledBudget())

	firstFingerprint, _ := first.CachePlan().StablePrefixFingerprint()
	contentFingerprint, _ := changedContent.CachePlan().StablePrefixFingerprint()
	sourceFingerprint, _ := changedSource.CachePlan().StablePrefixFingerprint()
	inputFingerprint, _ := changedInput.CachePlan().StablePrefixFingerprint()
	if firstFingerprint == contentFingerprint || firstFingerprint == sourceFingerprint {
		t.Fatal("project content or relative source did not invalidate the stable prefix")
	}
	if firstFingerprint != inputFingerprint {
		t.Fatal("volatile current input invalidated the project-stable prefix")
	}
	for _, segment := range first.CachePlan().Segments() {
		if strings.Contains(string(segment.CanonicalJSON()), "/absolute/") || strings.Contains(string(segment.CanonicalJSON()), "mtime") {
			t.Fatalf("ambient path metadata entered cache segment: %s", segment.CanonicalJSON())
		}
	}
}

func mustPlanningInput(t *testing.T, history domain.SemanticHistoryView, footprint domain.NativeHistoryFootprint, current string, budget Budget) PlanningInput {
	t.Helper()
	profile, err := NewProviderProfile(history.Provider, "fixture-model")
	if err != nil {
		t.Fatal(err)
	}
	input, err := testPlanningInput(profile, testToolCatalog(t), emptyProjectInstructions(t), planningHistoryWithInput(history, current), footprint, NewSamplingInput(), budget)
	if err != nil {
		t.Fatal(err)
	}
	return input
}

func emptyProjectInstructions(t *testing.T) domain.ProjectInstructionsSnapshot {
	t.Helper()
	snapshot, err := domain.NewEmptyProjectInstructionsSnapshot(32 << 10)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func projectInstructions(t *testing.T, source string, content string) domain.ProjectInstructionsSnapshot {
	t.Helper()
	document, err := domain.NewProjectInstructionDocument(source, content)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := domain.NewProjectInstructionsSnapshot([]domain.ProjectInstructionDocument{document}, 32<<10)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func planWithProjectInstructions(
	t *testing.T,
	snapshot domain.ProjectInstructionsSnapshot,
	current string,
	budget Budget,
) ContextPlan {
	t.Helper()
	profile, _ := NewProviderProfile(domain.ProviderOpenAI, "gpt-test")
	input, err := testPlanningInput(
		profile, testToolCatalog(t), snapshot, planningHistoryWithInput(emptyHistory(domain.ProviderOpenAI), current),
		estimatedFootprint(t, domain.ProviderOpenAI, 0, 0), NewSamplingInput(), budget,
	)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := NewPlanner().Plan(input)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func estimatedFootprint(t *testing.T, family domain.ProviderFamily, revision, tokens uint64) domain.NativeHistoryFootprint {
	t.Helper()
	value, err := domain.NewEstimatedTokenEstimate(estimate.MethodByteHeuristic, tokens)
	if err != nil {
		t.Fatal(err)
	}
	footprint, err := domain.NewNativeHistoryFootprint(family, revision, value)
	if err != nil {
		t.Fatal(err)
	}
	return footprint
}

func emptyHistory(family domain.ProviderFamily) domain.SemanticHistoryView {
	return domain.SemanticHistoryView{Provider: family, Turns: make([]domain.SemanticTurn, 0)}
}

func testToolCatalog(t *testing.T) tool.CatalogSnapshot {
	t.Helper()
	binding, err := tool.NewBinding(tool.Components{
		Read:         planningReadExecutor{},
		Glob:         planningGlobExecutor{},
		Grep:         planningGrepExecutor{},
		PreparePatch: catalogPatchPreparer{},
		Patch:        catalogPatchExecutor{},
		PrepareWrite: catalogWritePreparer{},
		Write:        catalogWriteExecutor{},
		PrepareExec:  catalogExecFixture{},
		Exec:         catalogExecFixture{},
		Policy:       tool.NewApprovalPolicy(),
		ReadArtifact: catalogArtifactExecutor{},
		Skill:        catalogSkillExecutor{},
		Question:     catalogQuestionFixture{},
		Task:         catalogTaskFixture{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return binding.Catalog()
}

// catalogPatchPreparer 只用于验证目录装配，测试不会通过它访问文件系统。
type catalogPatchPreparer struct{}

func (catalogPatchPreparer) Prepare(stdcontext.Context, tool.PatchInvocation) (tool.PatchCandidate, error) {
	return tool.PatchCandidate{}, nil
}

type catalogPatchExecutor struct{}

func (catalogPatchExecutor) Execute(stdcontext.Context, tool.PatchCandidate) tool.InvocationResult {
	return tool.InvocationResult{}
}

// catalogWritePreparer 只用于验证目录装配，测试不会通过它访问文件系统。
type catalogWritePreparer struct{}

func (catalogWritePreparer) Prepare(stdcontext.Context, tool.WriteInvocation, tool.ReadObservation) (tool.WriteCandidate, error) {
	return tool.WriteCandidate{}, nil
}

type catalogWriteExecutor struct{}

func (catalogWriteExecutor) Execute(stdcontext.Context, tool.WriteCandidate) tool.InvocationResult {
	return tool.InvocationResult{}
}

func planningTurn(user, assistant string) domain.SemanticTurn {
	return domain.SemanticTurn{TurnID: "01900000-0000-7000-8000-000000000001", Messages: []domain.SemanticMessage{
		{Role: domain.SemanticUser, InputID: "01900000-0000-7000-8000-000000000002", Text: user},
		{Role: domain.SemanticAssistant, Text: assistant},
	}}
}

func planningHistoryWithInput(history domain.SemanticHistoryView, text string) domain.SemanticHistoryView {
	copy := history.Clone()
	if text != "" {
		copy.Turns = append(copy.Turns, planningTurn(text, ""))
	}
	return copy
}

// testPlanningInput 将无 checkpoint 的历史 fixture 转成真实有效窗口。
func testPlanningInput(profile ProviderProfile, catalog tool.CatalogSnapshot, project domain.ProjectInstructionsSnapshot, history domain.SemanticHistoryView, footprint domain.NativeHistoryFootprint, current CurrentInput, budget Budget) (PlanningInput, error) {
	view, err := domain.NewActiveContextView(history, domain.ContextSummary{}, footprint.Revision())
	if err != nil {
		return PlanningInput{}, err
	}
	return NewPlanningInput(profile, catalog, project, view, footprint, current, budget)
}
