package builtin

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/domain"
)

func TestGitDetailRequiresExactBlobResponses(t *testing.T) {
	oid := "c1b0730e0133447badcfd47fd144e254807b06e1" // Git 中单字节 x 的对象编号。
	h := oid + " blob 1\n"
	blobs := []gitBlob{{oid: oid}}
	if _, _, err := checkGitBlobs(oid+" missing\n", blobs); err != domain.GitObjectMissing {
		t.Fatal("missing object", err)
	}
	for _, bad := range []string{"", oid + " tree 1\n", "b" + h[1:], h + h} {
		if _, _, err := checkGitBlobs(bad, blobs); err != domain.GitPreviewFailed {
			t.Fatal("invalid header accepted", err)
		}
	}
	if n, notice, err := checkGitBlobs(oid+" blob 1048577\n", blobs); n != 0 || notice == "" || err != nil {
		t.Fatal("oversized blob fetched", err)
	}
	if n, notice, err := checkGitBlobs(h, blobs); n != len(h)+2 || notice != "" || err != nil {
		t.Fatal("wrong payload limit", n, err)
	}
	for _, bad := range []string{h + "x", h + "y\n", h + "xx\n", h + "x\nextra", "b" + h[1:] + "x\n", oid + " blob 0\n\n"} {
		if _, err := unpackGitBlobs(bad, blobs); err != domain.GitPreviewFailed {
			t.Fatal("invalid payload accepted", err)
		}
	}
	for binary, oid := range map[string]string{"\x00": "f76dd238ade08917e6712764a16a22005a50573d", "\xff": "ce542efaa5124a0437f0c4db329d7ec4b7ba70a7"} {
		h := oid + " blob 1\n"
		var text string
		blobs := []gitBlob{{oid: oid, size: 1, header: h, target: &text}}
		if notice, err := unpackGitBlobs(h+binary+"\n", blobs); err != nil || notice == "" || text != "" {
			t.Fatal("binary content published", err)
		}
	}
}

func TestGitPreviewAndPatchKeepRawLineSemantics(t *testing.T) {
	oldText, newText := "repeat\nrepeat\n--old\r\n", "repeat\nrepeat\n++new"
	var d domain.GitDiffDetail
	if err := renderGitPreview(t.Context(), &d, oldText, newText); err != nil {
		t.Fatal(err)
	}
	if len(d.Lines) != 6 || d.Added != 1 || d.Removed != 1 ||
		d.Lines[3] != (domain.GitDiffLine{Kind: '-', Old: 3, Text: domain.GitDiffEscape("--old\r")}) ||
		d.Lines[4] != (domain.GitDiffLine{Kind: '+', New: 3, Text: "++new"}) || d.Lines[5].Kind != '\\' {
		t.Fatal("ambiguous preview", d)
	}
	want := "--- a/file\n+++ b/file\n@@ -1,3 +1,3 @@\n repeat\n repeat\n---old\r\n+++new\n\\ No newline at end of file\n"
	got, meta, err := buildPatchDiff(t.Context(), "file", []byte(oldText), []byte(newText), 1)
	if err != nil || got != want || meta.AddedLines() != 1 || meta.RemovedLines() != 1 {
		t.Fatalf("approval changed: %q, %v", got, err)
	}
}

func TestGitPreviewLimitsAreIndependentFromApproval(t *testing.T) {
	preview := func(content string) domain.GitDiffDetail {
		t.Helper()
		var d domain.GitDiffDetail
		if err := renderGitPreview(t.Context(), &d, "", content); err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, text := range []string{strings.Repeat("x", gitLineBytes+1), strings.Repeat("\n", gitSideLines) + "x"} {
		if d := preview(text); d.Notice == "" || len(d.Lines) != 0 || d.Added != 0 || d.Truncated {
			t.Fatal("oversized input compared")
		}
	}
	escaped := strings.Repeat("\x1b", gitLineBytes)
	if d := preview(escaped); !d.Truncated || d.Notice == "" || len(d.Lines) != 0 {
		t.Fatal("orphaned hunk header")
	}
	if d := preview("ok\n" + escaped); !d.Truncated || d.Added != 2 || len(d.Lines) != 2 || d.Lines[1].Text != "ok" {
		t.Fatal("partial escape or count")
	}
	large := strings.Repeat(strings.Repeat("x", gitLineBytes)+"\n", 4)
	if text, _, err := buildPatchDiff(t.Context(), "file", nil, []byte(large), 1); err == nil || text != "" {
		t.Fatal("truncated approval leaked")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := renderGitPreview(ctx, &domain.GitDiffDetail{}, "", large); err != context.Canceled {
		t.Fatal("cancelled preview", err)
	}
}
