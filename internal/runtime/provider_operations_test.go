package runtime

import (
	"context"
	"testing"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
)

type limitedConversation struct {
	*fakeConversation
	caps provider.Capabilities
}

func (c limitedConversation) Capabilities() provider.Capabilities { return c.caps }

func TestOnlineBindingRequiresEnabledOperations(t *testing.T) {
	c := &fakeConversation{}
	budget, err := contextplan.NewBudget(60000, 0, 0)
	requireNoError(t, err)
	auto, err := contextplan.NewAutoCompactionPolicy(true, budget, 4096)
	requireNoError(t, err)
	ws, err := domain.NewCachePolicy(domain.AnthropicCacheDisabled, domain.OpenAICacheThread, domain.OpenAIWebSocketAuto)
	requireNoError(t, err)
	var off contextplan.AutoCompactionPolicy
	reject := func(v provider.Conversation, cache domain.CachePolicy, policy contextplan.AutoCompactionPolicy) {
		t.Helper()
		if _, err := BindConversation(v, cache, policy); err == nil || fault.Project(err).Code != fault.CodeInvalidConfiguration {
			t.Fatalf("binding accepted or misclassified: %v", err)
		}
	}
	plain := domain.DefaultCachePolicy()
	mismatch, err := domain.NewCachePolicy(domain.AnthropicCache5m, domain.OpenAICacheOmit, domain.OpenAIHTTPSSE)
	requireNoError(t, err)
	reject(c, mismatch, off)
	reject(struct {
		provider.Conversation
		provider.UserInputPreparer
		provider.ToolResultPreparer
	}{c, c, c}, plain, off)
	reject(struct {
		provider.Conversation
		provider.UserInputEncoder
		provider.UserInputPreparer
	}{c, c, c}, plain, off)
	caps := c.Capabilities()
	caps.CustomTools = false
	reject(limitedConversation{c, caps}, plain, off)
	caps = c.Capabilities()
	caps.FilePatch = false
	reject(limitedConversation{c, caps}, plain, off)
	caps = c.Capabilities()
	caps.PreviousResponse = true
	reject(limitedConversation{c, caps}, plain, off)
	reject(c, ws, off)
	reject(c, plain, auto)
	if _, err := New(BoundConversation{}, testRuntimeConfig(t, &fakeJournal{})); err == nil {
		t.Fatal("zero binding accepted")
	}
	r := newTestRuntime(t, c, &fakeJournal{})
	if _, code := r.preflightCompactionFor(r.profile, ""); code != protocol.ControlErrorInvalidCommand || c.calls.Load() != 0 {
		t.Fatal("manual compaction started without a kernel")
	}
}

func TestHookBindingRejectsUnusableSelection(t *testing.T) {
	r := newTestRuntime(t, newControlledConversation(), &fakeJournal{})
	r.interactiveApprovals = true
	runner := &fakeHookRunner{}
	initial := sessionStartTestSnapshot(t, domain.HookFeedbackModel, "startup", "fixture")
	stop, err := domain.NewStopHookDeclaration(domain.HookSourceProject, domain.HookFeedbackModel, domain.HookDigest(nil), "stop", "true", 5)
	requireNoError(t, err)
	bad, err := domain.NewHookSnapshot([]domain.HookDeclaration{stop}, nil)
	requireNoError(t, err)
	other := newTestRuntime(t, newControlledConversation(), &fakeJournal{})
	other.interactiveApprovals = true
	requireNoError(t, other.InstallSessionStartSource(domain.SessionStartStartup))
	if err := other.InstallHooks(initial, runner, t.TempDir(), domain.HookOK); err == nil {
		t.Fatal("accepted matching feedback after source selection")
	}
	d := initial.Declarations()[0]
	d.Reference.Async = true
	async, err := domain.NewHookCommand(d.Reference, d.Scope, "true")
	requireNoError(t, err)
	asyncSnapshot, err := domain.NewHookSnapshot([]domain.HookDeclaration{async}, nil)
	requireNoError(t, err)
	if err := other.InstallHooks(asyncSnapshot, runner, t.TempDir(), domain.HookOK); err == nil {
		t.Fatal("accepted async feedback without independent preparation")
	}
	catalog := NewHookCatalog(initial, func(context.Context) (domain.HookSnapshot, []string, error) { return bad, nil, nil })
	requireNoError(t, r.InstallHookCatalog(catalog, runner, t.TempDir(), domain.HookOK))
	if err := r.InstallSessionStartSource(domain.SessionStartStartup); err == nil {
		t.Fatal("accepted unbound startup feedback")
	}
	requireNoError(t, r.InstallSessionStartSource(domain.SessionStartResume))
	host := NewChatSession(r)
	requireNoError(t, host.StartInteractive(t.Context()))
	defer host.Shutdown(context.Background())
	version := host.HookView().Version
	command, err := protocol.NewManageHooksCommand("reload", protocol.HookControl{Action: protocol.HookReload, Expected: version})
	requireNoError(t, err)
	_, err = host.ManageHooks(t.Context(), command)
	if err == nil || fault.Project(err).Code != fault.CodeInvalidConfiguration || host.HookView().Version != version || host.HookView().Busy || runner.runs != 0 || catalog.snapshot.Load().Declarations()[0].Reference != initial.Declarations()[0].Reference {
		t.Fatal("rejected reload changed the live selection or retained its permit", err)
	}
}
