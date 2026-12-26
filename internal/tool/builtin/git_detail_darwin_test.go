package builtin

import (
	"os"
	"path/filepath"
	"testing"

	"easycode/internal/domain"
)

func TestGitDetailBindsDescendantRules(t *testing.T) {
	dir := t.TempDir()
	gitFixture(t, dir, "init", "-q")
	if err := os.MkdirAll(dir+"/sub/deep", 0700); err != nil {
		t.Fatal(err)
	}
	attr := dir + "/sub/.gitattributes"
	rule := []byte("file -text\n")
	writeBuiltinFixture(t, attr, rule, 0600)
	writeBuiltinFixture(t, dir+"/sub/deep/file", []byte("old\n"), 0600)
	gitFixture(t, dir, "add", ".")
	writeBuiltinFixture(t, dir+"/sub/deep/file", []byte("new\n"), 0600)
	q, w := gitReviewFixture(t, dir)
	list, err := q.List(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sel := domain.GitDiffSelection{List: list, Source: domain.GitUnstaged, Index: list.Find(domain.GitUnstaged, "sub/deep/file")}
	if err := os.Chmod(attr, 0666); err != nil {
		t.Fatal(err)
	}
	if d, err := q.Detail(t.Context(), sel); err != nil || d.Notice != gitUnverifiedAttributes || len(d.Lines) != 0 {
		t.Error("untrusted descendant rules allowed a preview", err)
	}
	if err := os.Chmod(attr, 0600); err != nil {
		t.Fatal(err)
	}
	// 替换为内容和权限完全相同的规则，单看 check-attr 的结果无从识别。
	w.hooks.afterFileRead = func(*os.File) {
		writeBuiltinFixture(t, attr+".new", rule, 0600)
		if err := os.Rename(attr+".new", attr); err != nil {
			t.Fatal(err)
		}
	}
	if d, err := q.Detail(t.Context(), sel); err != domain.GitFileChanged || len(d.Lines) != 0 {
		t.Error("replaced descendant rules allowed a stale preview", err)
	}
}

// 同一仓库同时覆盖仓库内子目录、各侧规则与双向修改，复用一次观察。
func TestGitDetailComparesEachSourceAtOpen(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "pkg")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	gitFixture(t, dir, "init", "-q")
	write := func(name, text string) {
		t.Helper()
		writeBuiltinFixture(t, filepath.Join(dir, name), []byte(text), 0600)
	}
	write(".gitattributes", "pkg/item -text\npkg/hidden -diff\n")
	for _, name := range []string{"item", "hidden", "mode", "type"} {
		write("pkg/"+name, "A\n")
	}
	gitFixture(t, dir, "add", ".")
	gitFixture(t, dir, "commit", "-qm", "test: Seed detail fixture // 建立文件详情样本")
	write(".gitattributes", "pkg/item -text\npkg/filtered filter=sample\npkg/ambiguous diff=unspecified\n")
	write("pkg/item", "B\n")
	write("pkg/hidden", "B\n")
	write("pkg/empty", "")
	write("pkg/missing", "missing locally")
	if err := os.Remove(filepath.Join(sub, "type")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("item", filepath.Join(sub, "type")); err != nil {
		t.Fatal(err)
	}
	gitFixture(t, dir, "add", ".")
	gitFixture(t, dir, "update-index", "--chmod=+x", "pkg/mode")
	write("pkg/item", "A\n")
	write("pkg/filtered", "private")
	write("pkg/ambiguous", "plain")
	q, w := gitReviewFixture(t, sub)
	list, err := q.List(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	selectFile := func(source domain.GitDiffSource, path string) domain.GitDiffSelection {
		return domain.GitDiffSelection{List: list, Source: source, Index: list.Find(source, path)}
	}
	detail := func(source domain.GitDiffSource, path string) domain.GitDiffDetail {
		t.Helper()
		d, err := q.Detail(t.Context(), selectFile(source, path))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return d
	}
	checkDirection := func(d domain.GitDiffDetail, from, to string) {
		t.Helper()
		if len(d.Lines) != 3 || d.Lines[1].Kind != '-' || d.Lines[1].Text != from || d.Lines[2].Kind != '+' || d.Lines[2].Text != to {
			t.Fatalf("unexpected direction: %+v", d)
		}
	}
	checkDirection(detail(domain.GitStaged, "item"), "A", "B")
	checkDirection(detail(domain.GitUnstaged, "item"), "B", "A")
	write("pkg/item", "C\n")
	checkDirection(detail(domain.GitUnstaged, "item"), "B", "C")
	// 移除隔离仓库中本次创建的单个松散对象，其他文件仍应能独立预览。
	missing := selectFile(domain.GitStaged, "missing")
	if missing.Index < 0 {
		t.Fatal("staged entry missing")
	}
	oid := list.(*gitObservation).record(missing.Source, missing.Index).indexOID
	if err := os.Remove(filepath.Join(dir, ".git", "objects", oid[:2], oid[2:])); err != nil {
		t.Fatal(err)
	}
	if d, err := q.Detail(t.Context(), missing); err != domain.GitObjectMissing || len(d.Lines) != 0 {
		t.Fatal("missing blob was used as empty", err)
	}
	for _, d := range []domain.GitDiffDetail{detail(domain.GitStaged, "empty"), detail(domain.GitStaged, "mode")} {
		if d.Notice != "" || d.OldMode == d.NewMode || len(d.Lines) != 0 {
			t.Fatal("empty or mode-only change lost", d)
		}
	}
	if d := detail(domain.GitStaged, "hidden"); d.Notice != "Text diff is disabled by Git attributes." || len(d.Lines) != 0 {
		t.Fatal("HEAD attribute ignored", d)
	}
	if d := detail(domain.GitStaged, "type"); d.NewMode != "120000" || d.Notice == "" || len(d.Lines) != 0 {
		t.Fatal("type change previewed", d)
	}
	if d := detail(domain.GitUntracked, "filtered"); d.Notice != "Content conversion is configured by Git attributes." || len(d.Lines) != 0 {
		t.Fatal("worktree filter ignored", d)
	}
	if d := detail(domain.GitUntracked, "ambiguous"); d.Notice == "" || len(d.Lines) != 0 {
		t.Error("literal driver name interpreted as a missing attribute")
	}
	w.hooks.afterFileRead = func(*os.File) { gitFixture(t, dir, "add", "pkg/item") }
	if d, err := q.Detail(t.Context(), selectFile(domain.GitUnstaged, "item")); err != domain.GitFileChanged || len(d.Lines) != 0 {
		t.Fatal("index changed during read", err)
	}
	// Git 找不到祖先规则对象时仍可能成功回报属性未设置。
	attr := ".gitattributes"
	review, _ := gitReviewFixture(t, dir)
	full, err := review.List(t.Context(), nil)
	if err != nil || full.Find(domain.GitStaged, attr) < 0 {
		t.Fatal("missing attribute fixture", err)
	}
	r := full.(*gitObservation).record(domain.GitStaged, full.Find(domain.GitStaged, attr))
	for _, test := range []struct{ path, oid string }{{"hidden", r.headOID}, {"empty", r.indexOID}} {
		oid := test.oid
		if err := os.Remove(filepath.Join(dir, ".git", "objects", oid[:2], oid[2:])); err != nil {
			t.Fatal(err)
		}
		if d := detail(domain.GitStaged, test.path); d.Notice != gitUnverifiedAttributes || len(d.Lines) != 0 {
			t.Error("missing attribute object treated as no rules", test.path)
		}
	}
}
