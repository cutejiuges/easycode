package runtime

import (
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
	"slices"
	"testing"
)

func TestExplicitSkillPermissionRequiresDurableInput(t *testing.T) {
	source, _ := domain.NewSkillSource("project", ".", "easycode")
	testExplicitSkillPermissionRequiresDurableInput(t, source, "demo")
}

func TestPluginExplicitSkillPermissionRequiresDurableInput(t *testing.T) {
	source, _ := domain.NewSkillSource("plugin", "qa", "codex")
	testExplicitSkillPermissionRequiresDurableInput(t, source, "qa:demo")
}

func testExplicitSkillPermissionRequiresDurableInput(t *testing.T, source domain.SkillSource, name string) {
	t.Helper()
	attachment, _ := domain.NewSkillAttachment(source, name, domain.SkillDigest("body"), "", "frozen body")
	queued := runtimeInputs("/" + name)
	queued[0], _ = queued[0].WithSkillAttachment(attachment)
	rejected := newTestRuntime(t, &fakeConversation{}, &fakeJournal{failAt: 1})
	tr := fixtureTurn(rejected, nil, func(protocol.Event) {})
	if len(tr.tools.skills) != 0 {
		t.Fatal("queued input granted permission")
	}
	if result := tr.commitInputs(t.Context(), queued); result.err == nil || result.committed || len(tr.tools.skills) != 0 {
		t.Fatal("failed Sync granted permission")
	}

	input, err := tool.NewSkillLoadInput(name, "")
	requireNoError(t, err)
	call, err := tool.NewSkillReadyCall("same-id", input)
	requireNoError(t, err)
	c := &fakeConversation{}
	r, err := newFixtureRuntime(c, testRuntimeConfig(t, &fakeJournal{}))
	requireNoError(t, err)
	var observed [][]domain.SkillAttachment
	r.tools.Skill = catalogSkillExecutor{observe: func(grants []domain.SkillAttachment) {
		observed = append(observed, slices.Clone(grants))
	}}
	for _, inputs := range [][]domain.UserInput{queued, runtimeInputs("ordinary")} {
		c.stream = fixedStream(completedProviderEventWithSample(t, newPreparedSampleWithReady(t, call)))
		c.onFinalize = func() { c.stream = fixedStream() }
		if err := r.runFixtureTurn(t.Context(), inputs, func(protocol.Event) {}); err == nil || r.poisoned.Load() {
			t.Fatal("expected recoverable follow-up failure", err)
		}
	}
	if len(observed) != 2 || len(observed[0]) != 1 || observed[0][0] != attachment || len(observed[1]) != 0 || r.threadUsage.Samples.Count() != 2 {
		t.Fatal("turn-scoped skill grants or usage")
	}
}
