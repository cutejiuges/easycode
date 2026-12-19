package hook

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/extension/plugin"
)

func hookConfig(id, matcher, command string) string {
	return fmt.Sprintf(`{"hooks":{"PreToolUse":[{"matcher":%q,"hooks":[{"id":%q,"type":"command","command":%q}]}]}}`, matcher, id, command)
}
func putHookConfig(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadFreezesSourcesAndInvalidSourceBlocksAllMutations(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	user := filepath.Join(home, ".config", "easycode", "hooks.json")
	project := filepath.Join(root, ".easycode", "hooks.json")
	putHookConfig(t, user, hookConfig("user-check", "Bash", "true"))
	putHookConfig(t, project, hookConfig("project-check", "exec_command", "true"))
	l := NewLoader()
	s, err := l.Load(context.Background(), root, home)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := s.Match(domain.HookPreToolUse, domain.HookExec)
	if err != nil || len(ds) != 2 || ds[0].Reference.Source != domain.HookSourceUser {
		t.Fatal("source order", err)
	}
	putHookConfig(t, project, `{"hooks":{"PreToolUse":null}}`)
	if old, err := s.Match(domain.HookPreToolUse, domain.HookExec); err != nil || len(old) != 2 {
		t.Fatal("snapshot reloaded")
	}
	bad, err := l.Load(context.Background(), root, home)
	if err != nil || len(bad.Diagnostics()) != 1 || len(bad.Declarations()) != 1 {
		t.Fatal("diagnostics lost", err)
	}
	for _, cap := range []domain.HookCapability{domain.HookPatch, domain.HookWrite, domain.HookExec} {
		if _, err := bad.Match(domain.HookPreToolUse, cap); err != domain.HookConfigInvalid {
			t.Fatal("partial source allowed")
		}
	}
	if checks, err := bad.UserPromptSubmitChecks(); err != domain.HookConfigInvalid || len(checks) != 0 {
		t.Fatal("invalid source passed the prompt gate", err)
	}
	putHookConfig(t, project, hookConfig("check", "*", "true"))
	if err := os.Chmod(project, 0660); err != nil {
		t.Fatal(err)
	}
	bad, err = l.Load(context.Background(), root, home)
	if err != nil || len(bad.Diagnostics()) == 0 {
		t.Fatal("writable source accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := l.Load(ctx, root, home); err != context.Canceled {
		t.Fatal("cancel ignored")
	}
}
func TestLoadDetectsCaptureChangesAndSourceReplacement(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	p := filepath.Join(root, ".easycode", "hooks.json")
	putHookConfig(t, p, hookConfig("check", "*", "true"))
	l := NewLoader()
	l.afterRead = func() { putHookConfig(t, p, "changed") }
	s, err := l.Load(context.Background(), root, home)
	if err != nil || len(s.Diagnostics()) != 1 {
		t.Fatal("inconsistent capture accepted", err)
	}
	putHookConfig(t, p, hookConfig("check", "*", "true"))
	l.afterRead = nil
	fired := false
	l.beforeOpen = func(current string) {
		if strings.HasSuffix(current, "/.easycode/hooks.json") && !fired {
			fired = true
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(t.TempDir(), "secret"), p); err != nil {
				t.Fatal(err)
			}
		}
	}
	s, err = l.Load(context.Background(), root, home)
	if err != nil || !fired || len(s.Diagnostics()) != 1 {
		t.Fatal("swapped config accepted", err)
	}
}

func TestCompactionHookConfigUsesOneFrozenTriggerOrder(t *testing.T) {
	manual := `[{"matcher":"manual","hooks":[{"id":"manual-check","type":"command","command":"true"}]}]`
	postManual := strings.Replace(manual, "manual-check", "manual-observer", 1)
	postManualExplicit := strings.Replace(postManual, `"command":"true"`, `"command":"true","feedback":"none"`, 1)
	stop := `[{"hooks":[{"id":"stop-check","type":"command","command":"true"}]}]`
	user, err := decodeConfig(domain.HookSourceUser, []byte(`{"hooks":{"PreCompact":`+manual+`,"Stop":`+stop+`,"PostCompact":`+postManual+`}}`))
	if err != nil {
		t.Fatal(err)
	}
	reordered, err := decodeConfig(domain.HookSourceUser, []byte(`{"hooks":{"PostCompact":`+postManualExplicit+`,"Stop":`+stop+`,"PreCompact":`+manual+`}}`))
	if err != nil || len(user) != 3 || len(reordered) != 3 || user[0] != reordered[0] || user[1] != reordered[1] || user[2] != reordered[2] ||
		user[0].Reference.Event != domain.HookStop || user[1].Reference.Event != domain.HookPreCompact ||
		user[2].Reference.Event != domain.HookPostCompact || user[2].Reference.Feedback != domain.HookFeedbackNone {
		t.Fatal("source order or normalized revision changed", err)
	}
	project, err := decodeConfig(domain.HookSourceProject, []byte(`{"hooks":{"PreCompact":[
		{"matcher":"auto","hooks":[{"id":"automatic-check","type":"command","command":"true"}]},
		{"matcher":"*","hooks":[{"id":"all-check","type":"command","command":"true","feedback":"model"}]}
	],"PostCompact":[
		{"matcher":"auto","hooks":[{"id":"automatic-observer","type":"command","command":"true"}]},
		{"matcher":"*","hooks":[{"id":"all-observer","type":"command","command":"true"}]}
	]}}`))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := domain.NewHookSnapshot(append(user, project...), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		trigger domain.CompactionTrigger
		pre     string
		post    string
	}{
		{domain.CompactionManual, "manual-check", "manual-observer"},
		{domain.CompactionAuto, "automatic-check", "automatic-observer"},
	} {
		checks, err := snapshot.PreCompactChecks(tc.trigger)
		if err != nil || len(checks) != 2 || checks[0].Reference.ID != tc.pre || checks[1].Reference.ID != "all-check" {
			t.Fatalf("%s checks = %+v, error: %v", tc.trigger, checks, err)
		}
		observers, err := snapshot.PostCompactChecks(tc.trigger)
		if err != nil || len(observers) != 2 || observers[0].Reference.ID != tc.post || observers[1].Reference.ID != "all-observer" {
			t.Fatalf("%s observers = %+v, error: %v", tc.trigger, observers, err)
		}
	}
	nonmatching, err := domain.NewHookSnapshot(user, nil)
	if err != nil {
		t.Fatal(err)
	}
	if checks, err := nonmatching.PreCompactChecks(domain.CompactionAuto); err != nil || len(checks) != 0 {
		t.Fatal("manual matcher affected an automatic operation", err)
	}
	for _, invalid := range []string{strings.Replace(manual, "manual\"", "manual|auto\"", 1), "null"} {
		if _, err := decodeConfig(domain.HookSourceUser, []byte(`{"hooks":{"PreCompact":`+invalid+`}}`)); err == nil {
			t.Fatal("accepted invalid PreCompact configuration")
		}
	}
	duplicate := strings.Replace(manual, "manual-check", "stop-check", 1)
	if _, err = decodeConfig(domain.HookSourceUser, []byte(`{"hooks":{"PreCompact":`+duplicate+`,"Stop":`+stop+`}}`)); err == nil {
		t.Fatal("accepted an id from another event")
	}
	for _, invalid := range []string{
		manual,
		strings.Replace(postManual, `"manual"`, `"manual|auto"`, 1),
		strings.Replace(postManualExplicit, `"none"`, `"model"`, 1),
	} {
		if _, err := decodeConfig(domain.HookSourceUser, []byte(`{"hooks":{"PreCompact":`+manual+`,"PostCompact":`+invalid+`}}`)); err == nil {
			t.Fatal("accepted invalid PostCompact declaration")
		}
	}
}

func TestCompactionHookConfigUsesSharedSourceAndMatchLimits(t *testing.T) {
	var commands []string
	for index := 0; index < 32; index++ {
		commands = append(commands, fmt.Sprintf(`{"id":"check-%d","type":"command","command":"true"}`, index))
	}
	for _, test := range []struct {
		event        domain.HookEvent
		matcher      string
		selectChecks func(domain.HookSnapshot) ([]domain.HookDeclaration, error)
	}{
		{domain.HookPostCompact, `"matcher":"manual",`, func(s domain.HookSnapshot) ([]domain.HookDeclaration, error) {
			return s.PostCompactChecks(domain.CompactionManual)
		}},
		{domain.HookSessionStart, `"matcher":"startup",`, func(s domain.HookSnapshot) ([]domain.HookDeclaration, error) {
			return s.SessionStartChecks(domain.SessionStartStartup)
		}},
		{domain.HookUserPromptSubmit, "", domain.HookSnapshot.UserPromptSubmitChecks},
	} {
		t.Run(string(test.event), func(t *testing.T) {
			group := func(count int) string {
				return fmt.Sprintf(`%q:[{%s"hooks":[%s]}]`, test.event, test.matcher, strings.Join(commands[:count], ","))
			}
			withStop := `{"hooks":{` + group(32) + `,"Stop":[{"hooks":[{"id":"stop-check","type":"command","command":"true"}]}]}}`
			if _, err := decodeConfig(domain.HookSourceUser, []byte(withStop)); err == nil {
				t.Fatal("accepted more than 32 declarations across events")
			}
			declarations, err := decodeConfig(domain.HookSourceProject, []byte(`{"hooks":{`+group(domain.MaxHookMatches+1)+`}}`))
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := domain.NewHookSnapshot(declarations, nil)
			if err != nil {
				t.Fatal(err)
			}
			if checks, err := test.selectChecks(snapshot); err != domain.HookMatchLimit || len(checks) != 0 {
				t.Fatal("selected a partial plan after matching overflow", err)
			}
			if test.event == domain.HookPostCompact {
				if checks, err := snapshot.PostCompactChecks(domain.CompactionAuto); err != nil || len(checks) != 0 {
					t.Fatal("nonmatching declarations counted against an automatic operation", err)
				}
			}
		})
	}
}

func TestSessionStartConfigFreezesOrderAndTrustIdentity(t *testing.T) {
	const start = `[{"matcher":"*","hooks":[{"id":"all","type":"command","command":"true","feedback":"model"}]}]`
	const resume = `[{"matcher":"resume","hooks":[{"id":"resume-only","type":"command","command":"true"}]}]`
	const post = `[{"matcher":"auto","hooks":[{"id":"inspect","type":"command","command":"true"}]}]`
	payload := `{"hooks":{"SessionStart":` + start + `,"PostCompact":` + post + `}}`
	user, err := decodeConfig(domain.HookSourceUser, []byte(payload))
	reordered, reorderedErr := decodeConfig(domain.HookSourceUser, []byte(`{"hooks":{"PostCompact":`+post+`,"SessionStart":`+start+`}}`))
	project, projectErr := decodeConfig(domain.HookSourceProject, []byte(`{"hooks":{"SessionStart":`+resume+`}}`))
	if err != nil || reorderedErr != nil || projectErr != nil || len(user) != 2 || len(reordered) != 2 ||
		user[0].Reference.Event != domain.HookPostCompact || user[1] != reordered[1] {
		t.Fatalf("unexpected normalized order or config: %v, %v, %v", err, reorderedErr, projectErr)
	}
	snapshot, err := domain.NewHookSnapshot(append(user, project...), nil)
	if err != nil {
		t.Fatal(err)
	}
	activation, err := snapshot.SessionStartChecks(domain.SessionStartResume)
	compact, compactErr := snapshot.SessionStartChecks(domain.SessionStartCompact)
	if err != nil || compactErr != nil || len(activation) != 2 || len(compact) != 1 ||
		activation[0] != compact[0] || activation[1].Reference.ID != "resume-only" {
		t.Fatal("incorrect source or wildcard matching", err, compactErr)
	}
	for _, edit := range [][2]string{{`"*"`, `"resume"`}, {`"model"`, `"none"`}, {`"true","feedback"`, `"false","feedback"`}} {
		changed, err := decodeConfig(domain.HookSourceUser, []byte(strings.Replace(payload, edit[0], edit[1], 1)))
		if err != nil || len(changed) != 2 || changed[1].Reference.Key() == user[1].Reference.Key() {
			t.Fatal("reused trust after declaration changed", err)
		}
	}
	for _, invalid := range []string{"clear", "resume|compact", "auto"} {
		if _, err := decodeConfig(domain.HookSourceUser, []byte(strings.Replace(payload, `"*"`, fmt.Sprintf("%q", invalid), 1))); err == nil {
			t.Fatal("accepted unsupported SessionStart source", invalid)
		}
	}
}

func TestUserPromptSubmitConfigUsesUnfilteredFrozenOrder(t *testing.T) {
	const stop = `[{"hooks":[{"id":"stop-check","type":"command","command":"true"}]}]`
	const prompt = `[{"hooks":[{"id":"first","type":"command","command":"true"},{"id":"second","type":"command","command":"false"}]}]`
	const stopRevision = "271e9dfb09907215a964dbdf937003443b4a7e441c723c02ee5d8d46be50c8cb"
	original, err := decodeConfig(domain.HookSourceUser, []byte(`{"hooks":{"Stop":`+stop+`}}`))
	if err != nil || len(original) != 1 || original[0].Reference.Revision != stopRevision {
		t.Fatal("kept config changed canonical source bytes", err)
	}
	withPrompt := `{"hooks":{"UserPromptSubmit":` + prompt + `,"Stop":` + stop + `}}`
	user, err := decodeConfig(domain.HookSourceUser, []byte(withPrompt))
	explicit := strings.Replace(prompt, `"true"`, `"true","feedback":"none"`, 1)
	reordered, reorderErr := decodeConfig(domain.HookSourceUser, []byte(`{"hooks":{"Stop":`+stop+`,"UserPromptSubmit":`+explicit+`}}`))
	project, projectErr := decodeConfig(domain.HookSourceProject, []byte(`{"hooks":{"UserPromptSubmit":`+stop+`}}`))
	if err != nil || reorderErr != nil || projectErr != nil || len(user) != 3 || len(reordered) != 3 || len(project) != 1 ||
		user[0] != reordered[0] || user[1] != reordered[1] || user[2] != reordered[2] ||
		user[0].Reference.Event != domain.HookStop || user[0].Reference.Revision == stopRevision ||
		user[1].Reference.Event != domain.HookUserPromptSubmit || user[1].Reference.Feedback != domain.HookFeedbackNone {
		t.Fatal("changed source normalization or event order", err, reorderErr, projectErr)
	}
	snapshot, err := domain.NewHookSnapshot(append(user, project...), nil)
	if err != nil {
		t.Fatal(err)
	}
	checks, err := snapshot.UserPromptSubmitChecks()
	if err != nil || len(checks) != 3 || checks[0] != user[1] || checks[1] != user[2] || checks[2] != project[0] {
		t.Fatalf("unexpected prompt check selection: %v", err)
	}
	for _, invalid := range []string{
		strings.Replace(prompt, `"hooks"`, `"matcher":"*","hooks"`, 1),
		strings.Replace(explicit, `"none"`, `"blind"`, 1),
		strings.Replace(prompt, `"first"`, `"stop-check"`, 1),
	} {
		if _, err := decodeConfig(domain.HookSourceUser, []byte(strings.Replace(withPrompt, prompt, invalid, 1))); err == nil {
			t.Fatal("accepted an invalid prompt declaration")
		}
	}
}

func TestPluginCaptureKeepsBindingsAndSourceEligibility(t *testing.T) {
	ctx, root, home := context.Background(), t.TempDir(), t.TempDir()
	user := filepath.Join(home, ".config/easycode/hooks.json")
	permission := strings.Replace(hookConfig("check", "Write", "true"), "PreToolUse", "PermissionRequest", 1)
	putHookConfig(t, user, permission)
	source := func(id string) string {
		dir := t.TempDir()
		putHookConfig(t, filepath.Join(dir, ".easycode-plugin/plugin.json"), `{"name":"`+id+`","hooks":"./hooks.json"}`)
		putHookConfig(t, filepath.Join(dir, "hooks.json"), permission)
		return dir
	}
	a, b := source("a"), source("b")
	capture := func(opts plugin.Options, dirs ...string) ([]domain.HookDeclaration, []string) {
		t.Helper()
		s := plugin.NewSources(opts)
		defer s.Close(ctx)
		if _, _, err := s.Load(ctx, root, dirs); err != nil {
			t.Fatal(err)
		}
		frozen, bad, err := NewLoader().Capture(ctx, root, home, s.HookFiles())
		if err != nil {
			t.Fatal(err)
		}
		return frozen.Declarations(), bad
	}
	first, bad := capture(plugin.Options{}, b, a, a)
	again, _ := capture(plugin.Options{}, a, b)
	if len(bad) > 0 || len(first) != 3 || !slices.Equal(first, again) || !first[0].Delegatable || first[1].Delegatable || first[1].Reference.PluginID != "a" || first[2].Reference.PluginID != "b" || first[1].Reference.Key() == first[2].Reference.Key() {
		t.Fatal("unstable plugin selection or authority")
	}
	clash, _ := capture(plugin.Options{}, a, b, source("b"))
	if len(clash) != 2 || clash[1].Reference.PluginID != "a" {
		t.Fatal("conflicting plugin accepted")
	}
	if err := os.Link(user, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(b, "hooks.json"), 0660); err != nil {
		t.Fatal(err)
	}
	ds, bad := capture(plugin.Options{}, b)
	if len(ds) != 1 || ds[0].Delegatable || ds[0].Reference != first[0].Reference || !slices.Equal(bad, []string{"b"}) {
		t.Fatal("unsafe binding or linked delegation")
	}
	if err := os.Remove(filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a, "hooks.json")
	ds, bad = capture(plugin.Options{BeforeOpen: func(current string) {
		if current == "hooks.json" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(user, path); err != nil {
				t.Fatal(err)
			}
		}
	}}, a)
	if len(ds) != 1 || !slices.Equal(bad, []string{"a"}) {
		t.Fatal("followed swapped declaration")
	}
	// 同一用户文件即使没有硬链接，也不能作为原生插件的声明别名获得代批。
	rootPlugin := filepath.Dir(user)
	putHookConfig(t, filepath.Join(rootPlugin, ".easycode-plugin/plugin.json"), `{"name":"alias","hooks":"./hooks.json"}`)
	ds, bad = capture(plugin.Options{}, rootPlugin)
	if len(ds) != 2 || len(bad) > 0 || ds[0].Delegatable {
		t.Fatal("cross-source alias delegated")
	}
	var commands []string
	for i := 0; i < domain.MaxHooksPerSource; i++ {
		commands = append(commands, fmt.Sprintf(`{"id":"c%d","type":"command","command":"true"}`, i))
	}
	full := `{"hooks":{"Stop":[{"hooks":[` + strings.Join(commands, ",") + `]}]}}`
	putHookConfig(t, user, full)
	putHookConfig(t, filepath.Join(root, ".easycode/hooks.json"), full)
	ds, bad = capture(plugin.Options{}, source("overflow"))
	if len(ds) != domain.MaxHooks || !slices.Equal(bad, []string{"overflow"}) {
		t.Fatal("merged limit was not atomic")
	}

}

func TestConfigNormalizesModeAndEnd(t *testing.T) {
	mixed := `{"hooks":{"SessionEnd":[{"matcher":"exit","hooks":[{"id":"end","type":"command","command":"true"}]}],"PreToolUse":[{"matcher":"*","hooks":[{"id":"pre","type":"command","command":"true","feedback":"model","async":true}]}]}}`
	a, err := decodeConfig(domain.HookSourceUser, []byte(mixed))
	b, other := decodeConfig(domain.HookSourceUser, []byte(strings.Replace(mixed, `"async":true`, `"async":false`, 1)))
	if err != nil || other != nil || len(a) != 2 || len(b) != 2 || !a[0].Reference.Async || a[1].Reference.TimeoutSeconds != 1 ||
		a[0].Reference.Fingerprint == b[0].Reference.Fingerprint || a[1].Reference.Revision == b[1].Reference.Revision {
		t.Fatal("mode not bound", err, other)
	}
	if a[0].Reference.Revision != "2ea14bfe7cb174f79e60092691bd905ec700f8e166ec944794288b2034a5388f" {
		t.Fatal("mixed event order or source revision changed")
	}
	for _, matcher := range []string{"Edit", "apply_patch", "Edit|apply_patch"} {
		ds, err := decodeConfig(domain.HookSourceUser, []byte(hookConfig("user-check", matcher, "true")))
		if err != nil || len(ds) != 1 || ds[0].Reference.Revision != "3a98fa52fa8bafc7c3410d715619f2131f3d59cef75ab78c63ad2c91845325cf" ||
			ds[0].Reference.Fingerprint != "d25184556819f7d6e64c63f12c1f34222626d259311d3919bc3c002ce3623c1a" {
			t.Fatal("tool spelling changed canonical identity", matcher, err)
		}
	}
	for _, matcher := range []string{"Edit|Edit", "*|Write", "fs.patch", "Bash|", " Edit"} {
		if _, err := decodeConfig(domain.HookSourceUser, []byte(hookConfig("user-check", matcher, "true"))); err == nil {
			t.Fatal("invalid matcher accepted", matcher)
		}
	}
	for _, change := range [][2]string{{`"end"`, `"end","async":false`}, {`"async":true`, `"async":null`}, {"PreToolUse", "PermissionRequest"}, {"PreToolUse", "Stop"}} {
		if _, err := decodeConfig(domain.HookSourceUser, []byte(strings.Replace(mixed, change[0], change[1], 1))); err == nil {
			t.Fatal("invalid mode accepted")
		}
	}
}
