package anthropic

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
)

func TestPluginFixedNativeRestorePreservesOpaqueOrderCacheAndPrivateRevision(t *testing.T) {
	fixture, err := os.ReadFile("testdata/plugin_restore.current.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	settings := reasoningRestoreSettings(t)
	instance, err := New(Config{BaseURL: "https://example.invalid", Model: "fixture-model", APIKey: secret.New("fixture-key"), Inference: settings})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	live := testConversation(t, instance)
	envelopes := testsupport.LoadNativeFixture(t, live, fixture)
	value, err := testRestoreAfterPreview(t, instance, "01900000-0000-7000-8000-000000000001", testRestoreRecords(t, envelopes))
	if err != nil {
		t.Fatal(err)
	}
	restored := value.(*Conversation)
	sampling := testsupport.DefaultSamplingInput(t, restored.provider.config.Inference)
	sampling, err = sampling.WithSkillCatalog(testsupport.PluginSkillCatalog(t))
	if err != nil {
		t.Fatalf("bind plugin skill catalog: %v", err)
	}
	before := testsupport.RestoredRequest(t, live, restored, sampling)
	if !bytes.Equal(live.TestNativeJSON(t), restored.TestNativeJSON(t)) || !live.TestCacheSources(t).Equal(restored.TestCacheSources(t)) {
		t.Fatal("plugin restore changed native order or cache sources")
	}
	for _, content := range []string{"Frozen skill instructions", "opaque-sentinel", "future-sentinel"} {
		if !bytes.Contains(before.Bytes(), []byte(content)) {
			t.Fatal("lost frozen or opaque content", content)
		}
	}
	changed := testConversation(t, instance)
	for i, entry := range live.history.Entries() {
		if i == 0 {
			entry.InputMetadata.Skills[0].Attachment.Revision = domain.SkillDigest("different private binding")
		}
		changed.history.Append(entry)
	}
	private := testsupport.RestoredRequest(t, live, changed, sampling)
	if !bytes.Equal(before.Bytes(), private.Bytes()) || !live.TestCacheSources(t).Equal(changed.TestCacheSources(t)) {
		t.Fatal("private attachment revision polluted model-visible bytes")
	}
	instance.config.CachePolicy = testCachePolicy(t, domain.AnthropicCache5m)
	body := testsupport.CheckSkillRequestSources(t, live, restored, sampling, testAnthropicProjectInstructions(t, "AGENTS.md", "Project rule"))
	markers := fileBridgeMarkers(t, body.Bytes(), domain.AnthropicCache5m)
	if !slices.Equal(markers, []string{"tool/10", "message/1/block/0", "message/4/block/0"}) {
		t.Fatal("cache markers misplaced with both project and skill prefixes", markers)
	}
	forged := bytes.Replace(bytes.Split(bytes.TrimSpace(fixture), []byte("\n"))[0], []byte(`"directory":"qa"`), []byte(`"directory":"docs"`), 1)
	envelope, err := provider.NewNativeCommitEnvelope(domain.ProviderAnthropic, "messages", forged)
	if err != nil {
		t.Fatal("construct forged plugin envelope", err)
	}
	if _, err = decodeNativeCommit(envelope); err == nil {
		t.Fatal("forged plugin namespace accepted")
	}
}
