package context

import (
	"bytes"
	"testing"

	"easycode/internal/context/estimate"
	"easycode/internal/domain"
	"easycode/internal/tool"
)

func TestPlanModeStableSourcesAndCatalog(t *testing.T) {
	full := testToolCatalog(t)
	plan, err := full.ForPlanMode()
	if err != nil {
		t.Fatal(err)
	}
	// 目录定义和顺序由两家 Provider 的请求 golden 验证。
	profile, err := NewProviderProfile(domain.ProviderOpenAI, "fixture-model")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := profile.WithWorkMode(domain.WorkModePlan)
	if err != nil {
		t.Fatal(err)
	}
	planView, err := plan.View(profile.Family())
	if err != nil {
		t.Fatal(err)
	}
	makePlan := func(profile ProviderProfile, catalog tool.CatalogSnapshot) (ContextPlan, CacheSources) {
		family := profile.Family()
		input, err := testPlanningInput(profile, catalog, emptyProjectInstructions(t), emptyHistory(family), estimatedFootprint(t, family, 0, 0), NewSamplingInput(), DisabledBudget())
		if err != nil {
			t.Fatal(err)
		}
		planned, err := NewPlanner().Plan(input)
		if err != nil {
			t.Fatal(err)
		}
		sources, err := NewCacheSources(planned)
		if err != nil {
			t.Fatal(err)
		}
		return planned, sources
	}
	base, baseSources := makePlan(profile, full)
	var previous string
	for _, worker := range []struct {
		role   domain.AgentRole
		digest string
		tokens uint64
	}{
		{domain.Explore, "25094e8bbc7e7ed3e531aef5f0fad483e07016fc24698fb3c40f3976fbb55f53", 112},
		{domain.Review, "df67c46f7f4bfe6916ef4434df5c331fe5add272e53e192d962dd69a51a7a309", 128},
	} {
		role := worker.role
		if domain.ContentFingerprint([]byte(ExecutionInstructions(domain.WorkModeDefault, role))) != worker.digest {
			t.Fatalf("%s instruction digest changed", role)
		}
		child, err := profile.ForAgent(role, DisabledBudget())
		if err != nil {
			t.Fatal(err)
		}
		catalog, err := tool.AgentCatalog(role)
		if err != nil {
			t.Fatal(err)
		}
		childPlan, sources := makePlan(child, catalog)
		if tokens, known := childPlan.Sources()[0].Estimate().Tokens(); !known || tokens != worker.tokens {
			t.Fatalf("unexpected %s instruction estimate %d", role, tokens)
		}
		if len(catalog.Facades()) != 8 || sources.StableFingerprint == baseSources.StableFingerprint || sources.StableFingerprint == previous || catalog.ValidateForWorkMode(domain.WorkModeDefault) == nil {
			t.Fatal("agent sources not isolated")
		}
		previous = sources.StableFingerprint
	}
	filtered, planSources := makePlan(selected, plan)
	reverted, err := selected.WithWorkMode(domain.WorkModeDefault)
	if err != nil {
		t.Fatal(err)
	}
	_, revertedSources := makePlan(reverted, full)
	if !baseSources.Equal(revertedSources) {
		t.Fatal("returning to default changed cache sources")
	}
	change := CompareCacheSources(baseSources, planSources, "", domain.RequestReceipt{}, false)
	if change.Source != SourceProviderProfile || planSources.StableFingerprint == baseSources.StableFingerprint {
		t.Fatalf("unexpected planning cache attribution: %+v", change)
	}
	for i, source := range planSources.Sources {
		if source.Kind != SourceProviderProfile && source.Kind != SourceToolCatalog && source != baseSources.Sources[i] {
			t.Fatalf("unrelated source changed on Plan mode: %+v", source)
		}
	}
	const planDigest = "1f12ca556656133166a2f1fc8e7352eb166d286c6e704f0a61491a411f3995e1"
	const defaultDigest = "992151e1705b19bea7a460c062c5ce5a818f4877fe9f9dc4252789d9f9f382d3"
	instructions := WorkModeInstructions(domain.WorkModePlan)
	ordinary := WorkModeInstructions(domain.WorkModeDefault)
	if len(ordinary) != 1024 || domain.ContentFingerprint([]byte(ordinary)) != defaultDigest ||
		domain.ContentFingerprint([]byte(instructions)) != planDigest || WorkModeInstructions("") != "" {
		t.Fatal("ordinary mode instructions changed")
	}
	sources := filtered.Sources()
	if tokens, known := sources[0].Estimate().Tokens(); !known || tokens != 316 || sources[0].Estimate() != estimate.String(instructions) ||
		sources[1].Estimate() != estimate.Bytes(planView.CanonicalJSON()) || sources[1].Revision() != planView.Fingerprint() {
		t.Fatal("planning estimate differs from actual instructions or advertised catalog")
	}
	for _, tc := range []struct {
		plan   ContextPlan
		digest string
	}{{base, defaultDigest}, {filtered, planDigest}} {
		identity := tc.plan.CachePlan().Segments()[0].CanonicalJSON()
		if !bytes.Contains(identity, []byte(`"planning_instructions_digest":"`+tc.digest+`"`)) ||
			bytes.Contains(identity, []byte("You are ")) || tc.plan.Sources()[0].Revision() != domain.ContentFingerprint(identity) {
			t.Fatal("profile evidence differs from the actual instruction digest or canonical identity")
		}
	}
	if planSources.Sources[1].Fingerprint == baseSources.Sources[1].Fingerprint {
		t.Fatal("advertised catalog change was omitted from the stable evidence")
	}
}
