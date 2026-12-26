package builtin

import (
	"context"
	"path"
	"slices"
	"strings"

	"easycode/internal/domain"
)

// 每级最多两个规则对象，最宽编号和换行也要装进一次受限的批量查询。
const gitAttrLevels = domain.MaxFilePathBytes / (2 * 65)

// gitAttrPaths 只列出仓库根至选中文件所在目录的规则，命令从工作区运行。
func gitAttrPaths(ancestors int, file string) []string {
	levels := ancestors + 1 + strings.Count(file, "/")
	if levels > gitAttrLevels {
		return nil
	}
	paths := make([]string, 0, levels)
	for i := ancestors; i > 0; i-- {
		paths = append(paths, strings.Repeat("../", i)+".gitattributes")
	}
	paths = append(paths, ".gitattributes")
	for i := range len(file) {
		if file[i] == '/' {
			paths = append(paths, file[:i+1]+".gitattributes")
		}
	}
	return paths
}

func gitAttrProbeArgs(head string, paths []string) []string {
	if head == "" {
		return append([]string{"ls-files", "--stage", "-z", "--full-name", "--"}, paths...)
	}
	return append([]string{"ls-tree", "-z", "--full-name", head, "--"}, paths...)
}

// 子进程仅接受按同一目录链生成的精确规则路径，不能扩张为任意树枚举。
func validGitAttrProbe(args []string) bool {
	if len(args) < 6 {
		return false
	}
	head := ""
	if args[0] == "ls-tree" {
		head = args[3]
		if !gitObjectID(head, false) {
			return false
		}
	}
	last := args[len(args)-1]
	if len(last) > domain.MaxFilePathBytes+len(".gitattributes") || path.Clean(last) != last || strings.HasPrefix(last, "/") || strings.HasPrefix(last, "../") {
		return false
	}
	for part := range strings.SplitSeq(last, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	paths := gitAttrPaths(strings.Count(args[5], "../"), last)
	return slices.Equal(args, gitAttrProbeArgs(head, paths))
}

// gitIndexEntry 按 ls-files --stage -z 的固定字段切分；首个制表符之后均为路径字节。
func gitIndexEntry(record string) (mode, oid, stage, name string, ok bool) {
	header, name, ok := strings.Cut(record, "\t")
	mode, rest, _ := strings.Cut(header, " ")
	oid, stage, _ = strings.Cut(rest, " ")
	ok = ok && name != "" && gitMode(mode) && gitObjectID(oid, false) && len(stage) == 1 && stage[0] >= '0' && stage[0] <= '3'
	return
}

func gitAttrEntry(record string, tree bool) (string, string, bool) {
	var mode, oid, name string
	var ok bool
	if tree {
		var header string
		header, name, ok = strings.Cut(record, "\t")
		mode, oid, _ = strings.Cut(header, " blob ")
		ok = ok && gitObjectID(oid, false)
	} else {
		var stage string
		mode, oid, stage, name, ok = gitIndexEntry(record)
		ok = ok && stage == "0"
	}
	return oid, name, ok && (mode == "100644" || mode == "100755")
}

// check-attr 可能把缺失的规则对象当成没有规则。先按对应来源枚举精确路径，
// 再批量核实对象。工作树缺少规则时 Git 也会回看索引。
func (repo *gitRepository) gitAttributeFiles(ctx context.Context, c gitComparison, paths []string) ([2]string, error) {
	var records [2]string
	var blobs []gitBlob
	seen := make(map[string]bool)
	for i, side := range [...]gitSide{c.old, c.next} {
		// 未暂存修改的旧侧已经核实索引规则，磁盘侧不再重复探测。
		if side.mode == "000000" || side.disk && c.old.mode != "000000" {
			continue
		}
		raw, partial, err := repo.run(ctx, nil, 64<<10, gitAttrProbeArgs(side.head, paths)...)
		if err != nil {
			return records, err
		}
		if partial {
			return records, domain.GitPreviewFailed
		}
		records[i] = string(raw)
		expected := make(map[string]bool, len(paths))
		for _, p := range paths {
			expected[path.Clean(repo.prefix+p)] = true
		}
		for data := records[i]; data != ""; {
			record, rest, complete := strings.Cut(data, "\x00")
			oid, name, ok := gitAttrEntry(record, side.head != "")
			if !complete || !ok || !expected[name] {
				return records, domain.GitPreviewFailed
			}
			delete(expected, name)
			if !seen[oid] {
				blobs = append(blobs, gitBlob{oid: oid})
				seen[oid] = true
			}
			data = rest
		}
	}
	notice, err := repo.readGitBlobs(ctx, blobs)
	if notice != "" {
		return records, domain.GitPreviewFailed
	}
	return records, err
}
