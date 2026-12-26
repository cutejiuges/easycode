package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/fault"
)

const validFile = `{
  "provider": "openai",
  "base_url": "https://example.com/openai/v1",
  "api_key": "file-secret",
  "model": "file-model"
}`

func TestLoadExplicitJSONConfiguration(t *testing.T) {
	clearEnvironment(t)
	path := writeConfig(t, t.TempDir(), validFile, 0o600)

	loaded, err := Load(Selection{Path: path})
	if err != nil {
		t.Fatalf("load configuration: %v", err)
	}
	if loaded.Provider.Family != "openai" || loaded.Provider.BaseURL != "https://example.com/openai/v1" || loaded.Provider.Model != "file-model" {
		t.Fatalf("loaded configuration: %#v", loaded)
	}
	if loaded.Provider.APIKey.Reveal() != "file-secret" {
		t.Fatal("API key was not loaded")
	}
	if strings.Contains(loaded.String(), "file-secret") {
		t.Fatal("configuration summary leaked API key")
	}
}

func TestLoadExplicitContextTokenBudget(t *testing.T) {
	clearEnvironment(t)
	content := strings.TrimSuffix(validFile, "\n}") + `,
  "context_window_tokens": 200000,
  "reserved_output_tokens": 20000,
  "context_safety_margin_tokens": 4096
}`
	loaded, err := Load(Selection{Path: writeConfig(t, t.TempDir(), content, 0o600)})
	if err != nil {
		t.Fatalf("load context token budget: %v", err)
	}
	if !loaded.ContextBudget.Enabled() || loaded.ContextBudget.Window() != 200000 ||
		loaded.ContextBudget.ReservedOutput() != 20000 || loaded.ContextBudget.SafetyMargin() != 4096 {
		t.Fatalf("context budget = %#v", loaded.ContextBudget)
	}
	if limit, ok := loaded.ContextBudget.EffectiveInputLimit(); !ok || limit != 175904 {
		t.Fatalf("effective input limit = %d ok %t", limit, ok)
	}
}

func TestLoadContextTokenBudgetDefaultsReservesAndIgnoresEnvironment(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("EASYCODE_CONTEXT_WINDOW_TOKENS", "1")
	content := strings.TrimSuffix(validFile, "\n}") + `,
  "context_window_tokens": 8192
}`
	loaded, err := Load(Selection{Path: writeConfig(t, t.TempDir(), content, 0o600)})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ContextBudget.Window() != 8192 || loaded.ContextBudget.ReservedOutput() != 0 || loaded.ContextBudget.SafetyMargin() != 0 {
		t.Fatalf("context budget = %#v", loaded.ContextBudget)
	}

	t.Setenv("HOME", t.TempDir())
	t.Setenv("EASYCODE_PROVIDER", "openai")
	t.Setenv("EASYCODE_BASE_URL", "https://example.com")
	t.Setenv("EASYCODE_API_KEY", "env-test")
	t.Setenv("EASYCODE_MODEL", "model")
	environmentOnly, err := Load(Selection{})
	if err != nil {
		t.Fatal(err)
	}
	if environmentOnly.ContextBudget.Enabled() {
		t.Fatal("environment-only configuration enabled a context budget")
	}
}

func TestLoadRejectsInvalidContextTokenBudgetsWithoutLeakingContent(t *testing.T) {
	clearEnvironment(t)
	tests := []struct {
		name   string
		fields string
	}{
		{name: "zero window", fields: `"context_window_tokens":0`},
		{name: "negative window", fields: `"context_window_tokens":-1`},
		{name: "fractional window", fields: `"context_window_tokens":1.5`},
		{name: "string window", fields: `"context_window_tokens":"secret-budget"`},
		{name: "null window", fields: `"context_window_tokens":null`},
		{name: "exponent window", fields: `"context_window_tokens":1e4`},
		{name: "overflowing window", fields: `"context_window_tokens":18446744073709551616`},
		{name: "reserve without window", fields: `"reserved_output_tokens":1`},
		{name: "margin without window", fields: `"context_safety_margin_tokens":1`},
		{name: "reserves equal window", fields: `"context_window_tokens":10,"reserved_output_tokens":5,"context_safety_margin_tokens":5`},
		{name: "reserves exceed window", fields: `"context_window_tokens":10,"reserved_output_tokens":9,"context_safety_margin_tokens":2`},
		{name: "reserves overflow", fields: `"context_window_tokens":18446744073709551615,"reserved_output_tokens":18446744073709551615,"context_safety_margin_tokens":1`},
	}
	base := strings.TrimSuffix(validFile, "\n}")
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeConfig(t, t.TempDir(), base+","+test.fields+"}", 0o600)
			_, err := Load(Selection{Path: path})
			assertInvalidConfiguration(t, err)
			for _, forbidden := range []string{"file-secret", "secret-budget", test.fields} {
				if strings.Contains(err.Error(), forbidden) {
					t.Fatalf("budget error leaked %q: %v", forbidden, err)
				}
			}
		})
	}
}

func TestLoadRejectsInvalidJSONShapesWithoutLeakingContent(t *testing.T) {
	clearEnvironment(t)
	tests := []struct {
		name    string
		content string
	}{
		{name: "malformed", content: `{"provider":"openai","api_key":"top-secret"`},
		{name: "array", content: `["top-secret"]`},
		{name: "empty object", content: `{}`},
		{name: "unknown field", content: `{"provider":"openai","secret_note":"top-secret"}`},
		{name: "wrong type", content: `{"provider":123,"api_key":"top-secret"}`},
		{name: "null field", content: `{"provider":null,"api_key":"top-secret"}`},
		{name: "duplicate field", content: `{"provider":"openai","provider":"anthropic","api_key":"top-secret"}`},
		{name: "trailing value", content: `{"provider":"openai","api_key":"top-secret"} {}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeConfig(t, t.TempDir(), test.content, 0o600)
			_, err := Load(Selection{Path: path})
			assertInvalidConfiguration(t, err)
			if strings.Contains(err.Error(), "top-secret") || strings.Contains(err.Error(), test.content) {
				t.Fatalf("unsafe configuration error: %v", err)
			}
		})
	}
}

func TestStartupFailureOrder(t *testing.T) {
	clearEnvironment(t)
	for _, tc := range []struct {
		body  string
		stage CheckStage
	}{
		{`{"anthropic_thinking":{"type":"enabled","budget_tokens":5},"max_output_tokens":0,"openai_reasoning_effort":"","model":false}`, CheckStructure},
		{`{"max_output_tokens":0,"anthropic_thinking":{"type":false}}`, CheckStructure},
		{`{"openai_reasoning_summary":""}`, CheckConstraints},
		{`{"anthropic_thinking":{"type":"adaptive","display":""}}`, CheckConstraints},
	} {
		path := writeConfig(t, t.TempDir(), tc.body, 0o600)
		_, err := Load(Selection{Path: path})
		report, inspected := Inspect(Selection{Path: path})
		if err == nil || inspected == nil || err.Error() != inspected.Error() || report.Stage != tc.stage || report.Model != "" {
			t.Fatal(tc.body, report.Stage, err, inspected)
		}
	}
	for body, want := range map[string]string{
		`{"auto_compact":true}`: "context window", `{"max_output_tokens":0}`: "inference",
		`{"model":"private"}`: "provider is required", `{"provider":"private"}`: "anthropic or openai",
		`{"provider":"openai","base_url":"private"}`:                                                 "EASYCODE_BASE_URL",
		`{"provider":"openai","base_url":"https://example.com/v1%3F%23"}`:                            "EASYCODE_API_KEY",
		`{"provider":"anthropic","base_url":"https://example.com","openai_reasoning_effort":"high"}`: "EASYCODE_API_KEY",
		`{"provider":"openai","base_url":"https://example.com","api_key":"private"}`:                 "EASYCODE_MODEL",
	} {
		_, err := Load(Selection{Path: writeConfig(t, t.TempDir(), body, 0o600)})
		assertInvalidConfiguration(t, err)
		if !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "private") {
			t.Fatal(err)
		}
	}
}

const dailyProfile = `{"provider":"openai","base_url":"https://gateway.example/team-a/v1","model":"Coding-Pro","api_key_env":"EASYCODE_KEY_DAILY","openai_reasoning_effort":"high","openai_prompt_cache_key":"thread","context_window_tokens":128000,"max_output_tokens":8192,"reserved_output_tokens":8192}`

func TestProfileFileStages(t *testing.T) {
	for _, tc := range []struct {
		extra string
		stage CheckStage
	}{
		{`,"z":{"model":false,"api_key":"inline","provider":"openai","base_url":"https://other.test"}`, CheckStructure},
		{"", CheckConstraints},
		{"", CheckPermissions},
	} {
		target := dailyProfile
		if tc.stage != CheckPermissions {
			target = strings.Replace(target, "8192", "0", 1)
		}
		path := writeConfig(t, t.TempDir(), `{"profiles":{"a":`+target+tc.extra+`}}`, 0644)
		_, _, report, err := loadConfig(Selection{Path: path, Profile: "a"}, platformConfigFileOpener{}, func(string) string { t.Fatal("early lookup"); return "" })
		if err == nil || report.Stage != tc.stage || report.Selection != "" {
			t.Fatal(report.Stage, err)
		}
	}
	for _, body := range []string{
		`{"profiles":{"a":` + dailyProfile + `},"model":"private"}`,
		`{"profiles":{"a":` + dailyProfile + `},"default_profile":"A"}`,
		`{"profiles":{"current":` + dailyProfile + `}}`,
		`{"profiles":{"a":` + dailyProfile + `,"other":` + strings.Replace(dailyProfile, "EASYCODE_KEY_DAILY", "EASYCODE_API_KEY", 1) + `}}`,
		`{"profiles":{"a":` + dailyProfile + `,"other":` + strings.Replace(dailyProfile, "api_key_env", "api_key\":\"test\",\"api_key_env", 1) + `}}`,
	} {
		_, _, _, err := loadConfig(Selection{Path: writeConfig(t, t.TempDir(), body, 0600), Profile: "a"}, platformConfigFileOpener{}, func(string) string {
			t.Fatal("invalid declaration reached credential lookup")
			return ""
		})
		assertInvalidConfiguration(t, err)
	}
}

func TestProfileSelectionIsolatedAndFrozen(t *testing.T) {
	path := writeConfig(t, t.TempDir(), `{"default_profile":"daily","profiles":{
        "daily":`+dailyProfile+`,
        "review":{"provider":"openai","base_url":"https://gateway.example/team-b/v1","model":"Coding-Pro","api_key_env":"EASYCODE_KEY_REVIEW","openai_reasoning_effort":"low"},
        "messages":{"provider":"anthropic","base_url":"https://other.example/v1","model":"Review-Pro","api_key":" private-inline ","anthropic_prompt_cache":"ephemeral_5m"}
    }}`, 0600)
	for _, tc := range []struct {
		cli, env, choice, key, lookups string
		source                         ProfileSource
	}{
		{"review", "messages", "review", "private-review", "EASYCODE_KEY_REVIEW", ProfileCLI},
		{"", "messages", "messages", "private-inline", "EASYCODE_PROFILE", ProfileEnvironment},
		{"", " ", "daily", "private-daily", "EASYCODE_PROFILE EASYCODE_KEY_DAILY", ProfileDefault},
		{"Daily", "messages", "", "", "", ProfileCLI},
		{"", " daily", "", "", "EASYCODE_PROFILE", ProfileEnvironment},
	} {
		var reads []string
		cfg, profiles, report, err := loadConfig(Selection{Path: path, Profile: tc.cli}, platformConfigFileOpener{}, func(key string) string {
			reads = append(reads, key)
			switch key {
			case "EASYCODE_PROFILE":
				return tc.env
			case "EASYCODE_KEY_DAILY":
				return "private-daily"
			case "EASYCODE_KEY_REVIEW":
				return " private-review "
			}
			return "unselected"
		})
		if strings.Join(reads, " ") != tc.lookups || report.Selection != tc.source {
			t.Fatal(reads, report)
		}
		if tc.choice == "" {
			assertInvalidConfiguration(t, err)
			continue
		}
		if err != nil || cfg.ProfileName != tc.choice || cfg.Provider.APIKey.Reveal() != tc.key || cfg.ContextBudget.Enabled() != (tc.choice == "daily") {
			t.Fatal(report, err)
		}
		prepared := struct {
			Config   Config
			Provider Provider
			Profiles Profiles
			Entries  []ProfileEntry
		}{cfg, cfg.Provider, profiles, profiles.Entries()}
		encoded, err := codec.MarshalStable(prepared)
		host := struct{ directory Profiles }{profiles}
		safe := fmt.Sprintf("%+v %#v %#v %s", prepared, prepared, host, encoded)
		if err != nil || strings.Contains(safe, "private") || strings.Contains(safe, "https") ||
			strings.Contains(safe, "-Pro") || strings.Contains(safe, "EASYCODE_KEY_") {
			t.Fatal("unsafe configuration formatting")
		}
	}
	t.Setenv("EASYCODE_API_KEY", "global")
	t.Setenv("EASYCODE_KEY_DAILY", "chosen")
	t.Setenv("EASYCODE_KEY_REVIEW", "")
	active, profiles, err := LoadInteractive(Selection{Path: path, Profile: "daily"})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, `{"profiles":{"only":`+dailyProfile+`}}`, 0600)
	t.Setenv("EASYCODE_PROFILE", "")
	if _, err := Load(Selection{Path: path}); err == nil {
		t.Fatal("single profile was implicitly selected")
	}
	if _, err = profiles.Prepare("review"); err == nil {
		t.Fatal("fell back to global key")
	}
	t.Setenv("EASYCODE_KEY_REVIEW", "prepared")
	candidate, err := profiles.Prepare("review")
	t.Setenv("EASYCODE_KEY_REVIEW", "changed")
	if err != nil || candidate.Provider.APIKey.Reveal() != "prepared" || active.Provider.APIKey.Reveal() != "chosen" || candidate.Provider.ServiceID() == active.Provider.ServiceID() {
		t.Fatal("selection not frozen", err)
	}
}

func TestServiceUsesEscapedEndpointPrefix(t *testing.T) {
	const prefix = "https://example.test:9443/tenant%2Fteam/v1"
	active := Provider{BaseURL: prefix + "///"}
	id := active.ServiceID()
	if !id.Valid() || string(id) != domain.ContentFingerprint([]byte(prefix)) {
		t.Fatal("mismatched route prefix")
	}
	for _, other := range []string{"http://example.test:9443/tenant%2Fteam/v1", "https://example.test/tenant%2Fteam/v1", "https://example.test:9443/tenant/team/v1", prefix + "%2F"} {
		if (Provider{BaseURL: other}).ServiceID() == id {
			t.Fatal("distinct routes shared an identity")
		}
	}
}

func TestProfileRouteAndBudgetPrecedence(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		stage    CheckStage
	}{
		{`"openai"`, `"bad\u001b"`, CheckProvider},
		{"team-a", "team-a?query", CheckBaseURL},
		{"gateway.example", "gateway.example:65536", CheckBaseURL},
		{"gateway.example", "2001:db8::1", CheckBaseURL},
		{"gateway.example", "gateway.example[2001:db8::1]:80", CheckBaseURL},
		{"gateway.example", "gateway.example]:443", CheckBaseURL},
		{`"max_output_tokens":8192,`, "", CheckInference},
		{`"reserved_output_tokens":8192`, `"reserved_output_tokens":1`, CheckInference},
	} {
		path := writeConfig(t, t.TempDir(), `{"profiles":{"a":`+strings.Replace(dailyProfile, tc.from, tc.to, 1)+`}}`, 0600)
		_, _, report, err := loadConfig(Selection{Path: path, Profile: "a"}, platformConfigFileOpener{}, func(string) string {
			if tc.stage < CheckAPIKey {
				t.Fatal("read reference before validating route")
			}
			return "test"
		})
		if err == nil || report.Stage != tc.stage {
			t.Fatal(report, err)
		}
	}
	const prefix = "https://[2001:db8::1]:65535/tenant%2Fproject/v1"
	body := strings.Replace(dailyProfile, "https://gateway.example/team-a/v1", prefix+"///", 1)
	path := writeConfig(t, t.TempDir(), `{"profiles":{"a":`+body+`}}`, 0600)
	cfg, _, _, err := loadConfig(Selection{Path: path, Profile: "a"}, platformConfigFileOpener{}, func(string) string { return "test" })
	if err != nil || string(cfg.Provider.ServiceID()) != domain.ContentFingerprint([]byte(prefix)) {
		t.Fatal("valid IPv6 service prefix changed", err)
	}
}

func TestLoadUsesDefaultPathAndDoesNotCreateMissingFile(t *testing.T) {
	clearEnvironment(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("EASYCODE_PROVIDER", "openai")
	t.Setenv("EASYCODE_BASE_URL", "https://example.com/v1")
	t.Setenv("EASYCODE_API_KEY", "env-secret")
	t.Setenv("EASYCODE_MODEL", "env-model")

	loaded, err := Load(Selection{})
	if err != nil {
		t.Fatalf("load default configuration: %v", err)
	}
	if loaded.Provider.Model != "env-model" {
		t.Fatalf("environment fallback: %#v", loaded)
	}
	report, err := Inspect(Selection{})
	if err != nil || report.Explicit || report.FileLoaded || report.Model != SourceEnvironment || report.Stage != ChecksPassed {
		t.Fatal(report, err)
	}
	defaultPath := filepath.Join(home, ".config", "easycode", "config.json")
	if _, err := os.Stat(defaultPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("default configuration was created: %v", err)
	}
}

func TestLoadReadsDefaultPath(t *testing.T) {
	clearEnvironment(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".config", "easycode", "config.json")
	writeFile(t, path, validFile, 0o600)

	loaded, err := Load(Selection{})
	if err != nil {
		t.Fatalf("load default configuration: %v", err)
	}
	if loaded.Provider.Model != "file-model" {
		t.Fatalf("default configuration: %#v", loaded)
	}
}

func TestLoadExpandsExplicitHomePath(t *testing.T) {
	clearEnvironment(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeFile(t, filepath.Join(home, "custom", "config.json"), validFile, 0o600)

	loaded, err := Load(Selection{Path: "~/custom/config.json"})
	if err != nil {
		t.Fatalf("load home path: %v", err)
	}
	if loaded.Provider.BaseURL != "https://example.com/openai/v1" {
		t.Fatalf("home configuration: %#v", loaded)
	}
}

func TestLoadExplicitMissingFileDoesNotFallBack(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("EASYCODE_PROVIDER", "openai")
	t.Setenv("EASYCODE_BASE_URL", "https://example.com/v1")
	t.Setenv("EASYCODE_API_KEY", "env-secret")
	t.Setenv("EASYCODE_MODEL", "env-model")

	report, err := Inspect(Selection{Path: filepath.Join(t.TempDir(), "missing.json")})
	if !report.Explicit || report.Provider != "" || report.Stage != CheckFile {
		t.Fatal(report)
	}
	assertInvalidConfiguration(t, err)
}

func TestLoadRejectsUnsafeFileTypes(t *testing.T) {
	clearEnvironment(t)
	directory := t.TempDir()
	_, err := Load(Selection{Path: directory})
	assertInvalidConfiguration(t, err)

	if runtime.GOOS == "windows" {
		return
	}
	target := writeConfig(t, directory, validFile, 0o600)
	link := filepath.Join(directory, "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	_, err = Load(Selection{Path: link})
	assertInvalidConfiguration(t, err)
}

func TestLoadTOCTOUUsesOpenedHandleAcrossDeterministicPathSwap(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("secure opener is unavailable on this platform")
	}
	clearEnvironment(t)
	directory := t.TempDir()
	path := writeConfig(t, directory, validFile, 0o600)
	replacement := filepath.Join(directory, "replacement.json")
	writeFile(t, replacement, strings.ReplaceAll(validFile, "file-model", "replacement-model"), 0o600)
	opener := configFileOpenerFunc(func(openPath string) (*os.File, error) {
		file, err := openConfigFileNoFollow(openPath)
		if err != nil {
			return nil, err
		}
		if err := os.Rename(replacement, openPath); err != nil {
			_ = file.Close()
			return nil, err
		}
		return file, nil
	})

	seen := make(map[string]bool)
	loaded, _, report, err := loadConfig(Selection{Path: path}, opener, func(name string) string {
		if seen[name] {
			t.Fatal("duplicate lookup", name)
		}
		seen[name] = true
		return os.Getenv(name)
	})
	if err != nil {
		t.Fatalf("load opened configuration handle: %v", err)
	}
	if !report.FileLoaded || loaded.Provider.Model != "file-model" {
		t.Fatalf("loaded replacement path instead of opened handle: %#v", loaded)
	}
}

func TestLoadTOCTOUFailsClosedWhenPathBecomesSymlinkBeforeOpen(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("secure opener is unavailable on this platform")
	}
	clearEnvironment(t)
	directory := t.TempDir()
	path := writeConfig(t, directory, validFile, 0o600)
	outside := writeConfig(t, t.TempDir(), strings.ReplaceAll(validFile, "file-model", "outside-model"), 0o600)
	opener := configFileOpenerFunc(func(openPath string) (*os.File, error) {
		if err := os.Remove(openPath); err != nil {
			return nil, err
		}
		if err := os.Symlink(outside, openPath); err != nil {
			return nil, err
		}
		return openConfigFileNoFollow(openPath)
	})

	_, _, err := loadFileWithOpener(path, true, opener, new(CheckStage))
	assertInvalidConfiguration(t, err)
}

func TestLoadValidatesTypeAndPermissionsFromOpenedHandle(t *testing.T) {
	clearEnvironment(t)
	directory := t.TempDir()
	_, _, err := loadFileWithOpener("ignored", true, configFileOpenerFunc(func(string) (*os.File, error) {
		return os.Open(directory)
	}), new(CheckStage))
	assertInvalidConfiguration(t, err)

	if runtime.GOOS == "windows" {
		return
	}
	path := writeConfig(t, t.TempDir(), validFile, 0o644)
	_, _, err = loadFileWithOpener(path, true, configFileOpenerFunc(os.Open), new(CheckStage))
	assertInvalidConfiguration(t, err)
}

func TestLoadChecksSecretFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix permission bits")
	}
	clearEnvironment(t)
	tests := []struct {
		mode    os.FileMode
		wantErr bool
	}{
		{mode: 0o600},
		{mode: 0o400},
		{mode: 0o640, wantErr: true},
		{mode: 0o604, wantErr: true},
		{mode: 0o666, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.mode.String(), func(t *testing.T) {
			path := writeConfig(t, t.TempDir(), validFile, test.mode)
			_, err := Load(Selection{Path: path})
			if test.wantErr {
				assertInvalidConfiguration(t, err)
				report, inspectErr := Inspect(Selection{Path: path})
				if inspectErr == nil || report.Stage != CheckPermissions || report.APIKey != "" {
					t.Fatal(report, inspectErr)
				}
				if !strings.Contains(err.Error(), "chmod 600") {
					t.Fatalf("permission hint missing: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("load private configuration: %v", err)
			}
		})
	}
}

func TestLoadAllowsWidePermissionsWithoutFileAPIKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix permission bits")
	}
	clearEnvironment(t)
	t.Setenv("EASYCODE_API_KEY", "env-secret")
	path := writeConfig(t, t.TempDir(), `{"provider":"openai","base_url":"https://example.com/v1","model":"model"}`, 0o644)
	if _, err := Load(Selection{Path: path}); err != nil {
		t.Fatalf("load non-secret file: %v", err)
	}
}

func TestLoadEnvironmentOverridesNonEmptyFields(t *testing.T) {
	clearEnvironment(t)
	path := writeConfig(t, t.TempDir(), validFile, 0o600)
	t.Setenv("EASYCODE_MODEL", "file-model")
	t.Setenv("EASYCODE_API_KEY", " ")
	for _, value := range []string{"private", "https://example.com/v1?", "https://example.com/v1#"} {
		t.Setenv("EASYCODE_BASE_URL", value)
		report, err := Inspect(Selection{Path: path})
		if err == nil || report.Stage != CheckBaseURL || report.BaseURL != SourceOverride ||
			report.APIKey != SourceFile || report.Model != SourceOverride || report.Family != "openai" {
			t.Fatal(report, err)
		}
	}
	t.Setenv("EASYCODE_MODEL", "env-model")
	t.Setenv("EASYCODE_BASE_URL", "")

	loaded, err := Load(Selection{Path: path})
	if err != nil {
		t.Fatalf("load merged configuration: %v", err)
	}
	if loaded.Provider.Model != "env-model" || loaded.Provider.BaseURL != "https://example.com/openai/v1" || loaded.Provider.APIKey.Reveal() != "file-secret" {
		t.Fatalf("merged configuration: %#v", loaded)
	}
}

func TestLoadRejectsUnsafeBaseURLWithoutLeakingSecrets(t *testing.T) {
	clearEnvironment(t)
	content := `{"provider":"openai","base_url":"https://user:password@example.com/v1?token=url-secret","api_key":"top-secret","model":"model"}`
	path := writeConfig(t, t.TempDir(), content, 0o600)
	_, err := Load(Selection{Path: path})
	assertInvalidConfiguration(t, err)
	for _, secretValue := range []string{"top-secret", "password", "url-secret"} {
		if strings.Contains(err.Error(), secretValue) {
			t.Fatalf("configuration error leaked %q: %v", secretValue, err)
		}
	}
}

func TestLoadFromEnvValidatesProviderWithoutExposingAPIKey(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("EASYCODE_PROVIDER", "openai")
	t.Setenv("EASYCODE_BASE_URL", "https://example.com/openai/v1")
	t.Setenv("EASYCODE_API_KEY", "top-secret")
	t.Setenv("EASYCODE_MODEL", "example-model")

	t.Setenv("HOME", t.TempDir())
	loaded, err := Load(Selection{})
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded.ValidateProvider(); err != nil {
		t.Fatalf("validate provider: %v", err)
	}
	if strings.Contains(loaded.String(), "top-secret") {
		t.Fatal("configuration summary leaked API key")
	}
}

func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{"EASYCODE_PROVIDER", "EASYCODE_BASE_URL", "EASYCODE_API_KEY", "EASYCODE_MODEL", "EASYCODE_PROFILE"} {
		t.Setenv(name, "")
	}
}

func writeConfig(t *testing.T, directory string, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(directory, "config.json")
	writeFile(t, path, content, mode)
	return path
}

func writeFile(t *testing.T, path string, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create configuration directory: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write configuration: %v", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod configuration: %v", err)
	}
}

func assertInvalidConfiguration(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, &fault.Error{Code: fault.CodeInvalidConfiguration}) {
		t.Fatalf("configuration error: %v", err)
	}
}

type configFileOpenerFunc func(string) (*os.File, error)

func (open configFileOpenerFunc) Open(path string) (*os.File, error) {
	return open(path)
}
