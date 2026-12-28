package openai

import (
	"fmt"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
	"easycode/internal/tool"
)

func TestCorrectionsRequireAdvertisedFacade(t *testing.T) {
	full := testsupport.ToolCatalog(t)
	plan, err := full.ForPlanMode()
	if err != nil {
		t.Fatal(err)
	}
	const patch = "*** Begin Patch\n*** Update File: x\n@@\n+x\n*** End Patch"
	for _, tc := range []struct {
		catalog tool.CatalogSnapshot
		wire    tool.ProviderWireKind
		name    string
		retry   bool
	}{
		{full, tool.WireCustomFreeform, "apply_patch", true},
		{plan, tool.WireCustomFreeform, "apply_patch", false},
		{full, tool.WireStructured, "apply_patch", false},
		{full, tool.WireCustomFreeform, "unknown", false},
	} {
		if _, err := tc.catalog.DecodeReadyCall(domain.ProviderOpenAI, tc.name, tc.wire, "id", []byte(patch)); err == nil || tool.IsCorrectable(err) != tc.retry {
			t.Fatal("invalid correction admission", tc.name, err)
		}
	}
}

func TestExecSSEChunkingAndRejectedSamples(t *testing.T) {
	if _, err := testsupport.ToolCatalog(t).DecodeReadyCall(domain.ProviderOpenAI, "exec_command", tool.WireCustomFreeform, "id", []byte("{")); !tool.IsFacadeWireMismatch(err) {
		t.Fatal("wire mismatch must precede input validation")
	}
	testToolSSESampleModes(t, "exec_command", `{"command":"printf '你好'","workdir":".","timeout_ms":1000}`, []string{`{"command":"printf '`, `你好`, `'","workdir":".","timeout_ms":1000}`}, tool.CapabilityExec, func(call tool.ReadyCall) bool {
		return call.ExecInput().Workdir() == "" && call.ExecInput().Command() == "printf '你好'"
	})
}

func TestMCPStreaming(t *testing.T) {
	const raw = `{"q":"你"}`
	testToolSSESampleModes(t, "mcp__notes__lookup", raw, []string{raw[:6], raw[6:]}, tool.CapabilityMCP, func(c tool.ReadyCall) bool {
		return string(c.MCPInput().Arguments()) == raw && c.MCPInput().Definition().Identity().Tool == "lookup"
	})
}

func TestTaskSSEChunkingAndRejectedSamples(t *testing.T) {
	testToolSSESampleModes(t, "update_plan", taskNativeInput, []string{taskNativeInput[:12], taskNativeInput[12:]}, tool.CapabilityTaskProgress, func(call tool.ReadyCall) bool {
		return call.TaskInput().Update().Items()[0].Content() == "检查中文代码"
	})
}

func testToolSSESampleModes(t *testing.T, name, input string, parts []string, capability tool.CapabilityID, check func(tool.ReadyCall) bool) {
	t.Helper()
	testsupport.CheckToolSSE(t, domain.ProviderOpenAI, capability, check, func(t *testing.T, mode string) []string {
		count := 1
		if mode == "duplicate" || mode == "mixed" {
			count = 2
		}

		events := []string{`{"type":"response.created","response":{"id":"resp-exec"}}`}
		for index := 0; index < count; index++ {
			callID := "call-exec"
			input, parts := input, parts
			if index == 1 && mode == "mixed" {
				callID = "call-bad"
				input = `{"command":"private-marker","workdir":"./src"}`
				parts = []string{input}
			}

			id := fmt.Sprintf("fc-%d", index)
			events = append(events, fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"type":"function_call","id":%q,"call_id":%q,"name":%q}}`, index, id, callID, name))
			for _, part := range parts {
				events = append(events, fmt.Sprintf(`{"type":"response.function_call_arguments.delta","item_id":%q,"output_index":%d,"delta":%s}`, id, index, quoteExecJSON(t, part)))
			}
			if mode != "partial" && mode != "cancelled" {
				events = append(events, fmt.Sprintf(`{"type":"response.function_call_arguments.done","item_id":%q,"output_index":%d,"arguments":%s}`, id, index, quoteExecJSON(t, input)), fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":{"type":"function_call","id":%q,"call_id":%q,"name":%q,"arguments":%s}}`, index, id, callID, name, quoteExecJSON(t, input)))
			}
		}
		if mode != "partial" && mode != "cancelled" {
			events = append(events, `{"type":"response.completed","response":{"id":"resp-exec"}}`)
		}

		if mode == "early-terminal" {
			events = append(events[:2], events[len(events)-1])
		}
		return events
	}, func(t *testing.T, url string) (testsupport.ToolStreamConversation, provider.TurnInput) {
		instance, err := New(Config{BaseURL: url, APIKey: secret.New("fixture-key"), Model: "fixture-model"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := instance.Close(); err != nil {
				t.Error(err)
			}
		})
		conversation := testConversation(t, instance)
		testCommitUserInput(t, conversation, "test")
		if capability == tool.CapabilityMCP {
			turn, e := testsupport.BareSamplingInput(t, instance.config.Inference).WithToolCatalog(testsupport.MCPTools(t))
			if e != nil {
				t.Fatal(e)
			}
			return conversation, turn
		}
		turn := testsupport.DefaultSamplingInput(t, instance.config.Inference)
		return conversation, turn
	})
}
func (conversation *Conversation) TestNativeCount() int { return len(conversation.history.Entries()) }
