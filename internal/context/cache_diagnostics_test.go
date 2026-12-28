package context

import (
	stdcontext "context"
	"testing"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/tool"
)

func diagnosticSources(t *testing.T) CacheSources {
	t.Helper()
	plan, err := NewPlanner().Plan(mustPlanningInput(t, emptyHistory(domain.ProviderOpenAI), estimatedFootprint(t, domain.ProviderOpenAI, 0, 0), "", DisabledBudget()))
	if err != nil {
		t.Fatal(err)
	}
	sources, err := NewCacheSources(plan)
	if err != nil {
		t.Fatal(err)
	}
	return sources
}
func refreshDiagnosticFingerprint(t *testing.T, s *CacheSources) {
	t.Helper()
	raw, err := codec.MarshalCanonical(s.Sources, 4096)
	if err != nil {
		t.Fatal(err)
	}
	s.ContentFingerprint = domain.ContentFingerprint(raw.Bytes())
}
func TestCacheSourceChangeMatrix(t *testing.T) {
	base := diagnosticSources(t)
	for i, source := range base.Sources {
		if !source.Present {
			continue
		}
		for _, revisionOnly := range []bool{false, true} {
			next := base.Clone()
			reason := "source_content_changed"
			if revisionOnly {
				next.Sources[i].Revision = "changed"
				reason = "source_revision_changed"
			} else {
				next.Sources[i].Fingerprint = domain.ContentFingerprint([]byte("changed"))
			}
			refreshDiagnosticFingerprint(t, &next)
			got := CompareCacheSources(base, next, "native", domain.RequestReceipt{NativeFingerprint: "native", Relation: domain.NativeReplaced}, false)
			if got.Reason != reason || got.Source != source.Kind {
				t.Fatal(got, reason, source.Kind)
			}
		}
	}
	added := base.Clone()
	added.Sources[2] = CacheSourceStamp{Kind: SourceProjectInstructions, Present: true, Revision: "added", Fingerprint: domain.ContentFingerprint([]byte("project"))}
	refreshDiagnosticFingerprint(t, &added)
	if got := CompareCacheSources(base, added, "", domain.RequestReceipt{}, false); got.Reason != "source_added" {
		t.Fatal(got)
	}
	if got := CompareCacheSources(added, base, "", domain.RequestReceipt{}, false); got.Reason != "source_removed" {
		t.Fatal(got)
	}
	for _, test := range []struct {
		receipt  domain.RequestReceipt
		restored bool
		reason   string
	}{
		{domain.RequestReceipt{NativeFingerprint: "new", Relation: domain.NativeAppend}, false, "history_appended"},
		{domain.RequestReceipt{NativeFingerprint: "new", Relation: domain.NativeReplaced}, false, "native_context_changed"},
		{domain.RequestReceipt{Reason: domain.ResetCompacted}, false, "context_compacted"},
		{domain.RequestReceipt{}, true, "restored_baseline"},
		{domain.RequestReceipt{NativeFingerprint: "old"}, false, "unchanged"},
	} {
		if got := CompareCacheSources(base, base, "old", test.receipt, test.restored); got.Reason != test.reason {
			t.Fatal(got, test.reason)
		}
	}
	if got := CompareCacheSources(CacheSources{}, base, "", domain.RequestReceipt{}, false); got.Reason != "first_request" {
		t.Fatal(got)
	}
	copy := base.Clone()
	copy.Sources[0].Revision = "/private/path"
	if copy.Validate() == nil {
		t.Fatal("path revision allowed")
	}
	if base.Validate() != nil {
		t.Fatal("copy modified source")
	}
}

func TestDynamicCatalogSources(t *testing.T) {
	family := domain.ProviderOpenAI
	input := mustPlanningInput(t, emptyHistory(family), estimatedFootprint(t, family, 0, 0), "", DisabledBudget())
	base := diagnosticSources(t)
	d, err := tool.ParseMCPDefinition("user", "notes", []byte(`{"name":"lookup","inputSchema":{"type":"object"}}`))
	if err != nil {
		t.Fatal(err)
	}
	binding, err := tool.NewMCPBinding(d, tool.NewContentDigest([]byte("bound")), planningMCP{})
	if err != nil {
		t.Fatal(err)
	}
	input.toolCatalog, err = input.toolCatalog.WithMCP([]tool.MCPBinding{binding})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := NewPlanner().Plan(input)
	if err != nil {
		t.Fatal(err)
	}
	dynamic, err := NewCacheSources(plan)
	if err != nil || len(dynamic.Sources) != 7 || dynamic.Sources[1] != base.Sources[1] || dynamic.Sources[2].Kind != SourceMCPCatalog || dynamic.StableFingerprint == base.StableFingerprint {
		t.Fatal("dynamic source isolation", err)
	}
	if change := CompareCacheSources(base, dynamic, "", domain.RequestReceipt{}, false); change != (CacheChange{"source_added", SourceMCPCatalog}) {
		t.Fatal(change)
	}
	reinstalled, err := tool.NewMCPBinding(d, tool.NewContentDigest([]byte("other installation")), planningMCP{})
	if err != nil {
		t.Fatal(err)
	}
	input.toolCatalog, err = input.toolCatalog.WithMCP([]tool.MCPBinding{reinstalled})
	if err != nil {
		t.Fatal(err)
	}
	plan, err = NewPlanner().Plan(input)
	if err != nil {
		t.Fatal(err)
	}
	same, err := NewCacheSources(plan)
	if err != nil || dynamic.StableFingerprint != same.StableFingerprint || dynamic.ContentFingerprint != same.ContentFingerprint {
		t.Fatal("local binding leaked into prompt", err)
	}
	if change := CompareCacheSources(dynamic, base, "", domain.RequestReceipt{}, false); change != (CacheChange{"source_removed", SourceMCPCatalog}) {
		t.Fatal(change)
	}
}

type planningMCP struct{}

func (planningMCP) Recheck(stdcontext.Context) error { return nil }
func (planningMCP) Invalidated() <-chan struct{}     { return nil }
func (planningMCP) Call(stdcontext.Context, tool.MCPInput, func(tool.MCPProgress)) tool.MCPReply {
	return tool.MCPReply{}
}
