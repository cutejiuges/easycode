package anthropic

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
	"easycode/internal/tool"
)

func TestPreInputRewriteNativeGoldenRestoreAndCache(t *testing.T) {
	for _, capability := range []domain.HookCapability{domain.HookPatch, domain.HookWrite, domain.HookExec} {
		for _, mode := range []string{"selected", "unchanged", "revert", "rejected", "denied", "start-failed", "recovery-unadmitted", "recovery-admitted"} {
			// 三种 wire 均保留 selected golden；其余证据状态复用 Exec 代表接线。
			if capability != domain.HookExec && mode != "selected" {
				continue
			}
			t.Run(string(capability)+"/"+mode, func(t *testing.T) {
				result, call := postProviderFixture(t, capability)
				original := testNativeInvocation(t, call, result.InvocationID(), result.ProviderCallID())
				output := testsupport.RewriteOutput(t, original, mode)
				history := testAssociatedHistory([]nativeHistoryEntry{testInputEntry(t, newUserMessage("rewrite original")), {Kind: nativeHistorySample, Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{{Type: blockTypeThinking, Thinking: "readable-pre", Signature: "opaque-pre"}, {Type: blockTypeRedactedThinking, RedactedData: "opaque-pre-redacted"}, call}}, Metadata: messageMetadata{ID: "pre-message", Model: "fixture-model"}}})
				entry, err := prepareToolOutputsEntry(history, []tool.ModelOutput{output})
				if err != nil {
					t.Fatal(err)
				}
				instance, err := New(Config{BaseURL: "https://example.invalid", APIKey: secret.New("fixture-rewrite-key"), Model: "fixture-model"})
				if err != nil {
					t.Fatal(err)
				}
				defer instance.Close()
				live := &Conversation{provider: instance, threadID: "01900000-0000-7000-8000-000000000001"}
				restored, records := restoreToolHistory(t, live, append(history, entry), []tool.ModelOutput{output})
				sampling := testsupport.DefaultSamplingInput(t, instance.config.Inference)
				policies := []domain.CachePolicy{domain.DefaultCachePolicy()}
				if mode == "selected" {
					policies = []domain.CachePolicy{domain.DefaultCachePolicy(), testCachePolicy(t, domain.AnthropicCache5m), testCachePolicy(t, domain.AnthropicCache1h)}
				}
				for _, policy := range policies {
					instance.config.CachePolicy = policy
					request := testsupport.RestoredRequest(t, live, restored, sampling)
					if !bytes.Contains(request.Bytes(), []byte("opaque-pre")) || bytes.Contains(request.Bytes(), []byte("fixture-rewrite-key")) {
						t.Fatal("opaque evidence lost or credentials persisted")
					}
					if (policy.Anthropic() != domain.AnthropicCacheDisabled) != bytes.Contains(request.Bytes(), []byte("cache_control")) || (policy.Anthropic() == domain.AnthropicCache1h) != bytes.Contains(request.Bytes(), []byte(`"ttl":"1h"`)) {
						t.Fatal("rewrite changed marker/TTL policy")
					}
					if mode == "selected" {
						path := "testdata/pre_rewrite_" + string(capability) + "_" + string(policy.Anthropic()) + ".golden.json"
						if os.Getenv("EASYCODE_UPDATE_REWRITE_GOLDENS") == "1" {
							if err := os.WriteFile(path, append(request.Bytes(), '\n'), 0600); err != nil {
								t.Fatal(err)
							}
						}
						want, err := os.ReadFile(path)
						if err != nil || !bytes.Equal(bytes.TrimSpace(want), request.Bytes()) {
							t.Fatal("rewrite request golden changed", err)
						}
					}
				}
				frozen, err := codec.MarshalStable(history)
				if err != nil || !bytes.Contains(frozen, []byte("main.go")) && capability == domain.HookPatch {
					t.Fatal("original native call replaced", err)
				}
				if mode == "selected" || mode == "start-failed" {
					if !strings.Contains(output.Text(), "Admitted tool attempt") {
						t.Fatal("admission disclosure missing")
					}
				}
				if mode == "unchanged" || mode == "revert" || mode == "rejected" {
					if strings.HasPrefix(output.Text(), "[PreToolUse input rewrite]\n") {
						t.Fatal("unchanged/unselected input disclosed as selected")
					}
				}
				// 合法 checksum 的原生输出伪造必须整体失败，不安装部分历史。
				forged := entry.clone()
				forged.ToolOutputs.Content[0].Content = "forged"
				changed, err := encodeNativeCommit(forged)
				if err != nil {
					t.Fatal(err)
				}
				forgedBody := slices.Clone(records)
				forgedBody[len(forgedBody)-1], err = provider.NewToolOutputRestoreRecord(records[len(records)-1].TurnID(), changed, []tool.ModelOutput{output})
				if err != nil {
					t.Fatal(err)
				}
				if value, _, err := instance.RestoreConversation(context.Background(), "01900000-0000-7000-8000-000000000001", forgedBody); err == nil || value != nil {
					t.Fatal("forged effective input/output accepted")
				}
				// ready 必须仍为 O；把 E 塞进原始 sample 关联也必须拒绝。
				if output.Evidence().Selection().Changed() {
					effective, err := output.Evidence().Selection().ResultInvocation()
					if err != nil {
						t.Fatal(err)
					}
					forgedReady := slices.Clone(records)
					forgedReady[1], err = records[1].WithReadyFacts([]tool.Invocation{effective}, nil)
					if err != nil {
						t.Fatal(err)
					}
					if value, _, err := instance.RestoreConversation(context.Background(), "01900000-0000-7000-8000-000000000001", forgedReady); err == nil || value != nil {
						t.Fatal("effective input impersonated original native call")
					}
				}
				if mode == "selected" {
					assertCompactionAfterToolSteering(t, live, sampling, records)
				}
			})
		}
	}
}
