package builtin

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"easycode/internal/domain"
)

func TestGitStatusKeepsLateSourcesAndCompleteRecords(t *testing.T) {
	oid, missing := strings.Repeat("a", 40), strings.Repeat("0", 40)
	headers := "# branch.oid " + oid + "\x00# branch.head (detached)\x00"
	var stream strings.Builder
	stream.WriteString(headers)
	for i := range 2600 {
		fmt.Fprintf(&stream, "1 D. N... 100644 000000 000000 %s %s sub/%d\x00", oid, missing, i)
	}
	for i := range 2600 {
		fmt.Fprintf(&stream, "? sub/%d\x00", i)
	}
	data := stream.String()
	list, err := parseGitStatus(t.Context(), data, "sub/", false)
	if err != nil || list.Partial() {
		t.Fatal(err)
	}
	for _, source := range []domain.GitDiffSource{domain.GitStaged, domain.GitUntracked} {
		if list.Count(source) != 2600 || list.Find(source, "2599") != 2599 || len(list.Page(source, 0)) != 50 || list.Page(source, 2550)[49].Path != "2599" {
			t.Fatal("same-path entries were lost", source)
		}
	}
	partial, err := parseGitStatus(t.Context(), data[:len(data)-2], "sub/", true)
	if err != nil || !partial.Partial() || partial.Count(domain.GitUntracked) != 2599 || partial.Count(domain.GitStaged) != 2600 {
		t.Fatal("incomplete path accepted", err)
	}
	unborn := strings.Replace(headers, oid, "(initial)", 1) + fmt.Sprintf("1 D. N... 100644 000000 000000 %s %s sub/x\x00", oid, missing)
	for _, bad := range []string{unborn, "? sub/x\x00", headers + "? sub/unfinished", headers + "? sub/../x\x00", headers + "? sub-other/y\x00", headers + "u UU N... partial\x00", headers + "2 R. bad\x00"} {
		if _, err := parseGitStatus(t.Context(), bad, "sub/", false); err != domain.GitQueryFailed {
			t.Fatal("untrusted result accepted", err)
		}
	}
}

func TestGitStatusPreservesSpecialPathsAndConflicts(t *testing.T) {
	oid := strings.Repeat("d", 64)
	data := "# branch.oid " + oid + "\x00# branch.head topic\x00" +
		"u UU N... 100644 100644 100644 100644 " + strings.Repeat(oid+" ", 3) + "unmerged\x00" +
		"1 .M SC.. 160000 160000 160000 " + oid + " " + oid + " submodule\x00" +
		"?  \n\xff\x00?  \\u000a\\xff\x00"
	o, err := parseGitStatus(t.Context(), data, "", false)
	if err != nil || o.Count(domain.GitConflicts) != 1 || o.Count(domain.GitStaged) != 0 || o.Count(domain.GitUnstaged) != 1 || o.Page(domain.GitConflicts, 0)[0].Status != "UU" {
		t.Fatal("conflict or gitlink misclassified", err)
	}
	paths := o.Page(domain.GitUntracked, 0)
	if len(paths) != 2 || domain.GitDiffEscape(paths[0].Path) != " \\u000a\\xff" || domain.GitDiffEscape(paths[0].Path) == domain.GitDiffEscape(paths[1].Path) {
		t.Fatal("ambiguous path")
	}
}

// 用取消的调用模拟退出，当前作业保持准入直到全部回收。
func TestGitAdmissionKeepsOnlyLatestWaiter(t *testing.T) {
	q := NewWorkspaceGitDiff(nil, nil)
	if err := q.enter(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := q.reserve(t.Context().Done())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := q.List(ctx, nil); err != context.Canceled {
		t.Fatal(err)
	}
	select {
	case <-first:
		t.Fatal("late cancelled call displaced the pending request")
	default:
	}
	next := make(chan error, 1)
	go func() {
		defer close(next)
		next <- q.enter(t.Context())
	}()
	<-first
	select {
	case <-next:
		t.Fatal("next job entered before cleanup")
	default:
	}
	<-q.slot
	if err := <-next; err != nil {
		t.Fatal(err)
	}
	<-q.slot
}
