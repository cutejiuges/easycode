package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider"
)

func TestProbeFreezesSelectionBeforeNotice(t *testing.T) {
	clearProviderEnvironment(t)
	t.Setenv("EASYCODE_MODEL", "Case")
	t.Setenv("EASYCODE_API_KEY", "override")
	var upgrades, posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/prefix/responses" || r.Header.Get("Authorization") != "Bearer override" {
			t.Error("probe target changed")
		}
		if r.Method == "GET" {
			upgrades.Add(1)
			w.WriteHeader(426)
			return
		}
		posts.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(body, []byte(`"model":"Case"`)) || !bytes.Contains(body, []byte(`"max_output_tokens":8`)) {
			t.Error("probe request changed")
		}
		w.WriteHeader(403)
	}))
	defer server.Close()
	path := writeAppConfig(t, t.TempDir(), domain.ProviderOpenAI, server.URL+"/prefix")
	withReasoningConfig(t, path, `"openai_transport":"websocket_auto","max_output_tokens":8`)
	for _, action := range []string{"fail", "cancel", "send"} {
		ctx, cancel := context.WithCancel(t.Context())
		report, err := RunProviderProbe(ctx, path, func(_ context.Context, n ProbeNotice) bool {
			if !n.Explicit || !n.FileLoaded || n.Model != config.SourceOverride || n.APIKey != config.SourceOverride || n.Limit != 8 || upgrades.Load() != 0 {
				t.Fatal("invalid notice or early handshake")
			}
			switch action {
			case "fail":
				return false
			case "cancel":
				cancel()
			case "send":
				writeAppConfigAt(t, path, domain.ProviderAnthropic, server.URL)
				t.Setenv("EASYCODE_API_KEY", "changed")
			}
			return true
		})
		cancel()
		if err != nil || report.CleanupFailed || report.Announced != (action != "fail") {
			t.Fatal("unexpected setup or cleanup failure")
		}
		if action == "send" {
			if upgrades.Load() != 1 || posts.Load() != 1 || report.Result.UpgradeStatus != 426 || report.Result.HTTPStatus != 403 || report.Result.Fallback != domain.FallbackHandshake || report.Result.Outcome != provider.ProbeDenied {
				t.Fatalf("lost fallback evidence: %+v", report)
			}
		} else if upgrades.Load() != 0 || posts.Load() != 0 {
			t.Fatal("connected before notice delivery")
		}
	}
	withReasoningConfig(t, path, `"openai_transport":"websocket_auto"`)
	_, startup := config.Load(path)
	_, err := RunProviderProbe(t.Context(), path, func(context.Context, ProbeNotice) bool { t.Fatal("invalid policy prompted"); return false })
	if startup == nil || err == nil || fault.Project(err) != fault.Project(startup) {
		t.Fatal("startup validation diverged")
	}
}
