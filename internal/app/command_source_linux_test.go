package app

import (
	"context"
	"os"
	"testing"

	"easycode/internal/config"
)

func TestLinuxCommandProtectsSelectedConfigAndCatalog(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv("EASYCODE_PROFILE", "")
	t.Setenv("EASYCODE_PROVIDER", "openai")
	t.Setenv("EASYCODE_MODEL", "gpt-test")
	t.Setenv("EASYCODE_BASE_URL", "https://example.org")
	t.Setenv("EASYCODE_API_KEY", "test")
	t.Setenv("EASYCODE_KEY_LOCAL", "test")
	private := t.TempDir()
	requireNoError(t, os.Chmod(private, 0700))
	layout, err := openCommandArtifactBoundary(t.Context(), private, root)
	requireNoError(t, err)
	defer layout.Close()
	source, err := os.Open(root)
	requireNoError(t, err)
	defer source.Close()
	check := func(cfg config.Config, catalog string, allow bool) {
		t.Helper()
		verify := commandSources(layout, &cfg, catalog)
		if e := verify(t.Context(), source); (e == nil) != allow {
			t.Fatalf("unexpected layout decision %v", e)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if verify(ctx, source) == nil {
			t.Fatal("cancelled check accepted")
		}
	}
	missing, _, e := config.LoadInteractive(config.Selection{})
	requireNoError(t, e)
	check(missing, "", false)
	const target = `{"provider":"openai","model":"gpt-test","base_url":"https://example.org","api_key_env":"EASYCODE_KEY_LOCAL"}`
	data := []byte(`{"default_profile":"a","profiles":{"a":` + target + `,"b":` + target + `}}`)
	writeAppTestFile(t, "local.json", data, 0600)
	local, _, e := config.LoadInteractive(config.Selection{Path: "local.json"})
	requireNoError(t, e)
	check(local, "", false)
	t.Chdir(private)
	writeAppTestFile(t, "chosen.json", data, 0600)
	cfg, profiles, e := config.LoadInteractive(config.Selection{Path: "chosen.json"})
	requireNoError(t, e)
	switched, e := profiles.Prepare("b")
	requireNoError(t, e)
	t.Chdir(root)
	check(cfg, private+"/future/catalog.json", true)
	check(switched, root+"/future/catalog.json", false)
	requireNoError(t, os.Link(private+"/chosen.json", "alias"))
	check(cfg, "", false)
	requireNoError(t, os.Remove("alias"))
	requireNoError(t, os.Rename(private+"/chosen.json", private+"/previous"))
	writeAppTestFile(t, private+"/chosen.json", data, 0600)
	check(switched, "", false)
}
