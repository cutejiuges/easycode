package builtin

import (
	"context"
	"strings"
	"sync/atomic"

	"easycode/internal/domain"
)

const gitStatusBytes = 2 << 20

// gitObservation 只保留一份原始状态和各来源的偏移，不为每个路径平铺详情。
type gitObservation struct {
	owner              *WorkspaceGitDiff
	retired            atomic.Bool
	repository         gitRepositoryIdentity
	head, prefix, raw  string
	truncated, limited bool
	offsets            [domain.GitConflicts + 1][]gitOffset
}

// 猜测路径分隔符容易误切文件名。解析时记录原始起点，刷新定位无需重新解码对象。
type gitOffset struct{ record, path, end uint32 }

type gitRecord struct {
	path                          string
	x, y                          byte
	headMode, indexMode, workMode string
	headOID, indexOID             string
	conflict                      string
}

func gitStatusArgs(path string) []string {
	if path == "" {
		path = "."
	}
	return []string{"status", "--porcelain=v2", "-z",
		"--branch", "--no-ahead-behind", "--no-renames", "--ignore-submodules=dirty", "--untracked-files=all", "--", path}
}

func (repo *gitRepository) status(ctx context.Context, path string) (*gitObservation, error) {
	data, truncated, err := repo.run(ctx, nil, gitStatusBytes, gitStatusArgs(path)...)
	if err != nil {
		return nil, err
	}
	o, err := parseGitStatus(ctx, string(data), repo.prefix, truncated)
	if err != nil {
		return nil, err
	}
	if err := repo.boundUntracked(ctx, o); err != nil {
		return nil, err
	}
	return o, nil
}

func gitParentPrefix(name string) string {
	return name[:strings.LastIndexByte(name, '/')+1]
}

// 受限 Git 不能打开嵌套 worktree 的外部管理目录，可能把其中的文件逐项列出。
// 在交付和详情复查时均收回这些条目，只留下第一个项目边界。同目录只检查一次。
func (repo *gitRepository) boundUntracked(ctx context.Context, o *gitObservation) error {
	entries := o.offsets[domain.GitUntracked]
	visible := entries[:0]
	folded := make(map[string]bool)
	var last, boundary string
	var err error
	for _, at := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := o.raw[at.path:at.end]
		parent := gitParentPrefix(name)
		if parent != last {
			last = parent
			boundary, err = repo.nestedBoundary(ctx, parent)
		}
		if err != nil {
			o.limited = true
			continue
		}
		if boundary != "" {
			if folded[boundary] {
				continue
			}
			folded[boundary] = true
			at.end = at.path + uint32(len(boundary))
		}
		visible = append(visible, at)
	}
	o.offsets[domain.GitUntracked] = visible
	return ctx.Err()
}

func parseGitStatus(ctx context.Context, raw, prefix string, truncated bool) (*gitObservation, error) {
	o := &gitObservation{raw: raw, prefix: prefix, truncated: truncated}
	var branch, records bool
	width := 0
	for at := 0; at < len(raw); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line, _, complete := strings.Cut(raw[at:], "\x00")
		if !complete && truncated {
			break
		}
		if !complete || len(line) < 3 || line[1] != ' ' {
			return nil, domain.GitQueryFailed
		}
		if line[0] == '#' {
			key, value, ok := strings.Cut(line[2:], " ")
			if records || !ok || key == "" || value == "" {
				return nil, domain.GitQueryFailed
			}
			switch key {
			case "branch.oid":
				if o.head != "" || value != "(initial)" && !gitObjectID(value, false) {
					return nil, domain.GitQueryFailed
				}
				o.head = value
				if value != "(initial)" {
					width = len(value)
				}
			case "branch.head":
				if branch {
					return nil, domain.GitQueryFailed
				}
				branch = true
			}
		} else {
			records = true
			r, ok := decodeGitRecord(line, prefix)
			if !ok || line[0] == '1' && o.head == "(initial)" && r.headMode != "000000" {
				return nil, domain.GitQueryFailed
			}
			if len(r.headOID) > 0 {
				if width != 0 && len(r.headOID) != width {
					return nil, domain.GitQueryFailed
				}
				width = len(r.headOID)
			}
			end := uint32(at + len(line))
			offset := gitOffset{record: uint32(at), path: end - uint32(len(r.path)), end: end}
			switch line[0] {
			case '?':
				o.add(domain.GitUntracked, offset)
			case 'u':
				o.add(domain.GitConflicts, offset)
			default:
				if r.x != '.' {
					o.add(domain.GitStaged, offset)
				}
				if r.y != '.' {
					o.add(domain.GitUnstaged, offset)
				}
			}
		}
		at += len(line) + 1
	}
	if o.head == "" || !branch {
		return nil, domain.GitQueryFailed
	}
	return o, nil
}

// decodeGitRecord 按种类读取固定数量的字段，最后的路径允许前导空格、换行和非 UTF-8 字节。
func decodeGitRecord(line, prefix string) (gitRecord, bool) {
	var r gitRecord
	tail := line[2:]
	if line[0] == '?' {
		r.x, r.y = '?', '?'
	} else {
		n := 7
		switch line[0] {
		case 'u':
			n = 9
		case '1':
		default:
			return r, false
		}
		var fields [9]string
		for i := range n {
			var found bool
			fields[i], tail, found = strings.Cut(tail, " ")
			if !found || fields[i] == "" {
				return r, false
			}
		}
		xy, sub := fields[0], fields[1]
		if len(xy) != 2 || !gitSubmoduleField(sub) {
			return r, false
		}
		r.x, r.y = xy[0], xy[1]
		if line[0] == 'u' {
			switch xy {
			case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
			default:
				return r, false
			}
			for i := range 3 {
				if !gitMode(fields[i+2]) || !gitObjectID(fields[i+6], fields[i+2] == "000000") || len(fields[i+6]) != len(fields[6]) {
					return r, false
				}
			}
			r.conflict = line
			r.headOID = fields[6]
			r.workMode = fields[5]
			if !gitMode(r.workMode) {
				return r, false
			}
		} else {
			r.headMode, r.indexMode, r.workMode = fields[2], fields[3], fields[4]
			r.headOID, r.indexOID = fields[5], fields[6]
			if !r.validOrdinary() {
				return r, false
			}
		}
	}
	name, inside := strings.CutPrefix(tail, prefix)
	if !inside || !validGitPath(name, line[0] == '?') {
		return r, false
	}
	r.path = name
	return r, true
}

func validGitPath(name string, allowDirectory bool) bool {
	if name == "" || name[0] == '/' || strings.Contains(name, "//") || !allowDirectory && strings.HasSuffix(name, "/") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func gitObjectID(oid string, absent bool) bool {
	if len(oid) != 40 && len(oid) != 64 {
		return false
	}
	zero := true
	for i := range len(oid) {
		b := oid[i]
		if (b < '0' || b > '9') && (b < 'a' || b > 'f') {
			return false
		}
		zero = zero && b == '0'
	}
	return zero == absent
}

func gitMode(mode string) bool {
	switch mode {
	case "000000", "100644", "100755", "120000", "160000":
		return true
	}
	return false
}

func gitSubmoduleField(sub string) bool {
	return sub == "N..." || len(sub) == 4 && sub[0] == 'S' && (sub[1] == '.' || sub[1] == 'C') && (sub[2] == '.' || sub[2] == 'M') && (sub[3] == '.' || sub[3] == 'U')
}

func (r gitRecord) validOrdinary() bool {
	head, index, work := r.headMode != "000000", r.indexMode != "000000", r.workMode != "000000"
	if !gitMode(r.headMode) || !gitMode(r.indexMode) || !gitMode(r.workMode) || len(r.headOID) != len(r.indexOID) ||
		!gitObjectID(r.headOID, !head) || !gitObjectID(r.indexOID, !index) {
		return false
	}
	if r.x == '.' && r.y == '.' {
		return false
	}
	switch r.x {
	case '.':
		if r.headOID != r.indexOID || r.headMode != r.indexMode {
			return false
		}
	case 'A':
		if head || !index {
			return false
		}
	case 'D':
		if !head || index {
			return false
		}
	case 'M', 'T':
		if !head || !index {
			return false
		}
	default:
		return false
	}
	switch r.y {
	case '.':
		return index == work
	case 'A':
		return !index && work
	case 'D':
		return index && !work
	case 'M', 'T':
		return index && work
	}
	return false
}

func (o *gitObservation) add(source domain.GitDiffSource, offset gitOffset) {
	o.offsets[source] = append(o.offsets[source], offset)
}

func (o *gitObservation) Partial() bool { return o.truncated || o.limited }

func (o *gitObservation) Retire() { o.retired.Store(true) }

func (o *gitObservation) Count(source domain.GitDiffSource) int {
	if source > domain.GitConflicts {
		return 0
	}
	return len(o.offsets[source])
}

func (o *gitObservation) record(source domain.GitDiffSource, index int) gitRecord {
	at := o.offsets[source][index]
	r, _ := decodeGitRecord(o.raw[at.record:at.end], o.prefix)
	return r
}

func (o *gitObservation) Page(source domain.GitDiffSource, start int) []domain.GitDiffEntry {
	n := o.Count(source)
	if start < 0 || start >= n {
		return nil
	}
	rows := make([]domain.GitDiffEntry, min(n-start, domain.GitDiffPageSize))
	for i := range rows {
		at := o.offsets[source][start+i]
		status := "??"
		xy := at.record + 2
		switch source {
		case domain.GitStaged:
			status = o.raw[xy : xy+1]
		case domain.GitUnstaged:
			status = o.raw[xy+1 : xy+2]
		case domain.GitConflicts:
			status = o.raw[xy : xy+2]
		}
		rows[i] = domain.GitDiffEntry{Path: o.raw[at.path:at.end], Status: status}
	}
	return rows
}

func (o *gitObservation) Find(source domain.GitDiffSource, path string) int {
	for i := range o.Count(source) {
		at := o.offsets[source][i]
		if o.raw[at.path:at.end] == path {
			return i
		}
	}
	return -1
}

func (o *gitObservation) find(source domain.GitDiffSource, path string) (gitRecord, bool) {
	if i := o.Find(source, path); i >= 0 {
		return o.record(source, i), true
	}
	return gitRecord{}, false
}
