package builtin

import (
	"context"
	"errors"
	"slices"
	"strings"

	"easycode/internal/domain"
)

const gitUnverifiedAttributes = "Cannot verify Git attributes for this file."

func gitAttrArgs(source string) []string {
	args := []string{"check-attr", "-z", "--stdin"}
	if source != "" {
		args = append(args, source)
	}
	// 逐个指定属性时，缺省值与字面赋值 =unspecified 的回显相同。
	return append(args, "--all")
}

type gitAttributeSample struct {
	files, values [2]string
	diskRules     []readFileState
}

func (s gitAttributeSample) same(other gitAttributeSample) bool {
	return s.files == other.files && s.values == other.values && slices.Equal(s.diskRules, other.diskRules)
}

// gitAttributes 固定每一侧的属性来源，并保留实际响应供交付前比较。缺失侧没有属性。
func (repo *gitRepository) gitAttributes(ctx context.Context, c gitComparison) (gitAttributeSample, string, error) {
	ancestors := strings.Count(repo.prefix, "/")
	paths := gitAttrPaths(ancestors, c.path)
	if len(paths) == 0 {
		return gitAttributeSample{}, gitUnverifiedAttributes, nil
	}
	files, err := repo.gitAttributeFiles(ctx, c, paths)
	observations := gitAttributeSample{files: files}
	if errors.Is(err, domain.GitQueryFailed) || errors.Is(err, domain.GitPreviewFailed) || errors.Is(err, domain.GitObjectMissing) {
		return observations, gitUnverifiedAttributes, nil
	}
	if err != nil {
		return observations, "", err
	}
	for i, side := range [...]gitSide{c.old, c.next} {
		if side.mode == "000000" {
			continue
		}
		source := "--cached"
		switch {
		case side.disk:
			source = ""
			// 根与祖先规则归仓库授权负责。这里只判断当前条目所在的子目录链。
			observations.diskRules, err = repo.gitDiskRules(ctx, paths[ancestors+1:])
			if err != nil {
				return observations, gitUnverifiedAttributes, ctx.Err()
			}
		case side.head != "":
			source = "--source=" + side.head
		}
		args := gitAttrArgs(source)
		data, partial, err := repo.run(ctx, []byte(c.path+"\x00"), 64<<10, args...)
		if errors.Is(err, domain.GitQueryFailed) {
			return observations, gitUnverifiedAttributes, nil
		}
		if err != nil {
			return observations, "", err
		}
		if partial {
			return observations, gitUnverifiedAttributes, nil
		}
		if side.disk {
			current, err := repo.gitDiskRules(ctx, paths[ancestors+1:])
			if err != nil || !slices.Equal(observations.diskRules, current) {
				return observations, gitUnverifiedAttributes, ctx.Err()
			}
		}
		observations.values[i] = string(data)
		if notice := gitAttributeNotice(observations.values[i], c.path); notice != "" {
			return observations, notice, nil
		}
	}
	return observations, "", nil
}

func gitAttributeNotice(data, path string) string {
	for data != "" {
		tail, ok := strings.CutPrefix(data, path+"\x00")
		name, tail, found := strings.Cut(tail, "\x00")
		if !ok || !found || name == "" {
			return gitUnverifiedAttributes
		}
		value, rest, ok := strings.Cut(tail, "\x00")
		if !ok {
			return gitUnverifiedAttributes
		}
		data = rest
		switch name {
		case "diff":
			if value == "unset" {
				return "Text diff is disabled by Git attributes."
			}
			if value == "set" {
				// Git 对 diff 与 diff=set 的输出相同，无法断定是否为自定义驱动。
				return gitUnverifiedAttributes
			}
			return "Custom Git diff drivers are not previewed."
		case "filter", "working-tree-encoding", "ident":
			if value == "unset" {
				return gitUnverifiedAttributes
			}
			return "Content conversion is configured by Git attributes."
		case "text", "eol", "crlf":
			// 只比较原始行尾，不应用换行转换。单独 -text 不表示二进制。
		}
	}
	return ""
}
