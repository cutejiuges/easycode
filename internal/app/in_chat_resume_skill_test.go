package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/headless"
)

func TestHeadlessResumeNameStillInvokesSkill(t *testing.T) {
	workspace := t.TempDir()
	t.Chdir(workspace)
	t.Setenv("HOME", t.TempDir())
	for _, name := range []string{"EASYCODE_PROVIDER", "EASYCODE_BASE_URL", "EASYCODE_API_KEY", "EASYCODE_MODEL"} {
		t.Setenv(name, "")
	}
	for _, name := range []string{"resume", "clear", "new", "diff"} {
		path := filepath.Join(workspace, ".easycode", "skills", name, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		writeAppTestFile(t, path, []byte("---\ndescription: Local skill\n---\n"+name+"-named-skill-body $ARGUMENTS"), 0600)
	}
	var recorder requestRecorder
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestIndex, _ := recorder.record(t, request)
		number := requestIndex + 1
		writer.Header().Set("Content-Type", "text/event-stream")
		writeOpenAIAppTurn(writer, number)
	}))
	defer server.Close()
	configuration := writeAppConfig(t, t.TempDir(), domain.ProviderOpenAI, server.URL)
	storage := filepath.Join(privateAppTempDir(t), "sessions")
	for _, prompt := range []string{"/resume exact args", "/clear exact args", "/new exact args", "/diff exact args"} {
		start := len(recorder.snapshot())
		var plain bytes.Buffer
		if outcome := Run(context.Background(), Options{
			Mode: headless.ModeText, Prompt: prompt, ConfigPath: configuration, SessionDataRoot: storage, Output: &plain,
		}); outcome.ExitCode() != 0 || plain.String() != fmt.Sprintf("answer-%d\n", start+1) {
			t.Fatalf("one-shot result = %#v, %q", outcome, plain.String())
		}
		stream := &appWriteCloser{}
		input := io.NopCloser(strings.NewReader(`{"version":1,"type":"input.submit","request_id":"resume-skill","text":"` + prompt + `"}` + "\n"))
		if outcome := Run(context.Background(), Options{
			Mode: headless.ModeStreamJSON, Input: input, ConfigPath: configuration, SessionDataRoot: storage, Output: stream,
		}); outcome.ExitCode() != 0 || strings.Count(stream.String(), `"type":"turn.completed"`) != 1 {
			t.Fatalf("stream result = %#v, %q", outcome, stream.String())
		}
		requests := recorder.snapshot()[start:]
		if len(requests) != 2 {
			t.Fatalf("request count = %d", len(requests))
		}
		for index, request := range requests {
			if !bytes.Contains(request, []byte(prompt)) || !bytes.Contains(request, []byte(strings.Fields(prompt)[0][1:]+"-named-skill-body exact args")) {
				t.Fatalf("request %d omitted the original input or the prepared Skill body", index+1)
			}
		}
	}
}
