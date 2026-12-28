package tool_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider/testsupport"
	"easycode/internal/tool"
)

func TestMCPSelectionEvidence(t *testing.T) {
	full := testsupport.MCPTools(t)
	bindings := full.MCPBindings()
	slices.Reverse(bindings)
	base := testsupport.ToolCatalog(t)
	again, e := base.WithMCP(bindings)
	if e != nil || !bytes.Equal(full.CanonicalJSON(), again.CanonicalJSON()) {
		t.Fatal("unstable catalog", e)
	}
	if _, e = base.WithMCP(append(bindings, bindings[0])); e == nil {
		t.Fatal("duplicate")
	}
	reduced, e := full.WithMCP(nil)
	if e != nil || reduced.Fingerprint() != base.Fingerprint() {
		t.Fatal("empty suffix")
	}
	plan, e := full.ForPlanMode()
	if e != nil || len(plan.Facades()) != 14 {
		t.Fatal("mode disclosure")
	}
	for _, family := range []domain.ProviderFamily{domain.ProviderAnthropic, domain.ProviderOpenAI} {
		view, err := full.View(family)
		size := tool.MCPEnvelopeBytes
		for _, b := range bindings {
			size += b.Definition().DeclarationBytes(family)
		}
		if err != nil || size != view.MCPBytes() {
			t.Fatal("incorrect display budget", size, view.MCPBytes())
		}
		call, e := full.DecodeReadyCall(family, "mcp__notes__lookup", tool.WireStructured, "id", []byte(`{"q":"你"}`))
		if e != nil {
			t.Fatal(e)
		}
		input := call.MCPInput()
		if _, ok := full.MCPFor(input); !ok {
			t.Fatal("lost binding")
		}
		record := input.Evidence()
		restored, e := record.Restore()
		if e != nil || !bytes.Equal(input.Arguments(), restored.Arguments()) {
			t.Fatal("evidence", e)
		}
		record.Definition.Identity.Tool = "other"
		if _, e = record.Restore(); e == nil {
			t.Fatal("swapped definition")
		}
		for _, raw := range []string{`{}`, `{"q":"你好"}`, `{"q":"a","q":"a"}`, `{"q":"a","all":true}`, `{"q":null}`} {
			if _, e = full.DecodeReadyCall(family, "mcp__notes__lookup", tool.WireStructured, "id", []byte(raw)); e == nil || tool.IsCorrectable(e) {
				t.Fatal("invalid MCP input", e)
			}
		}
		if _, e = full.DecodeReadyCall(family, "mcp__notes__optional", tool.WireStructured, "id", []byte(`{"scope":{}}`)); e != nil {
			t.Fatal("optional field", e)
		}
		scope := tool.RejectionScope{Catalog: full}
		valid := []byte(`{"q":"x"}`)
		a, _, e := tool.NewRejectedCall(scope, family, 0, "mcp__notes__lookup", tool.WireStructured, "peer", valid)
		if e != nil {
			t.Fatal(e)
		}
		b, _, e := tool.NewRejectedCall(scope, family, 1, "Write", tool.WireStructured, "bad", []byte(`{"file_path":"./x","content":"new"}`))
		facts := []tool.RejectedCall{a, b}
		if e != nil || tool.ValidateRejectedCalls(family, facts) != nil {
			t.Fatal("missing peer", e)
		}
		if _, _, e = tool.NewRejectedCall(tool.RejectionScope{Facts: facts}, family, 0, a.Name, a.Wire, a.ID, []byte(`{"q":"y"}`)); e == nil {
			t.Fatal("changed rejected peer")
		}
	}
}

func TestMCPSchemaBoundaries(t *testing.T) {
	for _, schema := range []string{`{"type":"object","additionalProperties":true}`, `{"type":"object","required":["missing"]}`, `{"type":"object","properties":{"x":{"type":"string","pattern":"x"}}}`, `{"type":"object","properties":{"x":{"type":"integer","maximum":9007199254740992}}}`} {
		if _, e := tool.ParseMCPDefinition("user", "demo", []byte(`{"name":"lookup","inputSchema":`+schema+"}")); e == nil {
			t.Fatal("unsupported schema")
		}
	}
	prefix := strings.Repeat("x", 60)
	a := tool.MCPIdentity{Source: "user", Server: "demo", Tool: prefix + ".a"}
	b := a
	b.Tool = prefix + "_a"
	if a.ModelName() == b.ModelName() || len(a.ModelName()) != 64 || strings.Contains(a.ModelName(), ".") {
		t.Fatal("model name collision")
	}
}

func TestMCPDelivery(t *testing.T) {
	call, e := testsupport.MCPTools(t).DecodeReadyCall(domain.ProviderAnthropic, "mcp__notes__empty", tool.WireStructured, "one", []byte("{}"))
	if e != nil {
		t.Fatal(e)
	}
	id, _ := tool.GenerateInvocationID()
	inv, _ := tool.NewInvocation(id, call)
	v, _ := inv.MCP()
	for raw, want := range map[string]string{
		`{"structuredContent":{}}`:                                                                "outcome_uncertain",
		`{"content":[],"isError":null}`:                                                           "outcome_uncertain",
		`{"content":[],"isError":true}`:                                                           "mcp_tool_error",
		`{"content":[{"type":"resource"}],"structuredContent":{}}`:                                "mcp_content_unsupported",
		`{"content":[{"type":"text","Text":"wrong case"}]}`:                                       "mcp_content_unsupported",
		`{"content":[],"structuredContent":{"note":"first\nsk-` + strings.Repeat("x", 16) + `"}}`: "mcp_result_withheld",
		`{"content":[],"structuredContent":{"note":"{\"password\":\"example\"}"}}`:                "mcp_result_withheld",
		`{"content":[{"type":"text","text":"Bearer example"}],"structuredContent":{}}`:            "mcp_result_withheld",
		`{"content":[],"structuredContent":{"z":900719925474099301,"a":0.123456789123456789}}`:    "ok",
	} {
		r := v.Finish(t.Context(), tool.DecodeMCPReply([]byte(raw)), 1024, nil)
		if r.Code() != want || strings.Contains(r.Preview().Text(), "example") || want == "ok" && r.Preview().Text() != `{"a":0.123456789123456789,"z":900719925474099301}` {
			t.Fatal(r.Code(), want)
		}
	}
	for _, raw := range []string{`{"content":[],"structuredContent":{"long":"` + strings.Repeat("数", 400) + `"}}`, `{"content":[{"type":"text","text":"` + strings.Repeat("文", 400) + `"}]}`} {
		r := v.Finish(t.Context(), tool.DecodeMCPReply([]byte(raw)), 1024, nil)
		if r.Validate() != nil || r.Budget().ActualBytes() > 1024 || r.MCPMetadata().Saving.Status() != tool.ArtifactUnavailable || strings.Contains(r.Preview().Text(), "数") {
			t.Fatal("unsafe preview", r.Code())
		}
		if r.MCPMetadata().Representation == tool.MCPStructured {
			p, _ := tool.NewModelPreview(`{"long":` + r.Preview().Text())
			if _, err := v.Result(r.Status(), r.Code(), p, r.MCPMetadata()); err == nil {
				t.Fatal("restored a partial JSON prefix as a structured summary")
			}
		}
	}
}

func TestMCPOutputConstraint(t *testing.T) {
	call, err := testsupport.MCPTools(t).DecodeReadyCall(domain.ProviderOpenAI, "mcp__notes__optional", tool.WireStructured, "one", []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	input, err := call.MCPInput().Evidence().Restore()
	if err != nil {
		t.Fatal(err)
	}
	ready, _ := tool.NewMCPReadyCall("one", input)
	id, _ := tool.GenerateInvocationID()
	inv, _ := tool.NewInvocation(id, ready)
	v, _ := inv.MCP()
	r := v.Finish(t.Context(), tool.DecodeMCPReply([]byte(`{"content":[],"structuredContent":{"ok":true}}`)), 1024, nil)
	if r.Status() != tool.ResultSuccess {
		t.Fatal(r.Code())
	}
	p, _ := tool.NewModelPreview(`{"ok":null}`)
	if _, err := v.Result(r.Status(), r.Code(), p, r.MCPMetadata()); err == nil {
		t.Fatal("restored output outside the approved schema")
	}
}
