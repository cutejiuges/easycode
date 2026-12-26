package builtin

import (
	"context"
	"strings"

	"easycode/internal/domain"
)

const (
	gitSideBytes  = 1 << 20
	gitSideLines  = 20_000
	gitLineBytes  = 64 << 10
	gitLargeFile  = "File exceeds the 1 MiB preview limit."
	gitBinaryFile = "Binary or non-UTF-8 content is not previewed."
)

// gitLineLimit 在分行和建立锚点表之前计量逻辑行，末尾的 LF 不额外占一行。
func gitLineLimit(ctx context.Context, text string) (string, error) {
	for n := 0; text != ""; n++ {
		if n%256 == 0 && ctx.Err() != nil {
			return "", ctx.Err()
		}
		if n == gitSideLines {
			return "File exceeds the 20,000-line preview limit.", nil
		}
		line, rest, newline := strings.Cut(text, "\n")
		if newline {
			line = strings.TrimSuffix(line, "\r")
		}
		if len(line) > gitLineBytes {
			return "Line exceeds the 64 KiB preview limit.", nil
		}
		text = rest
	}
	return "", nil
}

func renderGitPreview(ctx context.Context, detail *domain.GitDiffDetail, oldText, newText string) error {
	for _, text := range [...]string{oldText, newText} {
		notice, err := gitLineLimit(ctx, text)
		if err != nil || notice != "" {
			detail.Notice = notice
			return err
		}
	}
	diff, err := compareLines(ctx, oldText, newText)
	if err != nil {
		return err
	}
	detail.Added, detail.Removed = diff.added, diff.removed
	remaining := domain.GitDiffPreviewBytes
	for _, hunk := range diff.hunks {
		header := hunk.header()
		remaining -= len(header) + 1
		for row := range hunk.rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			text := domain.GitDiffEscape(row.body)
			remaining -= len(text) + 3
			if !row.hasNewline {
				remaining -= len(missingDiffNewline) + 3
			}
			// 变更块头与首行、无换行标记与所属行都不可拆开。
			if remaining < 0 {
				detail.Truncated = true
				if len(detail.Lines) == 0 {
					detail.Notice = "First escaped line exceeds the 256 KiB preview limit."
				}
				return nil
			}
			if header != "" {
				detail.Lines = append(detail.Lines, domain.GitDiffLine{Kind: '@', Old: hunk.oldStart, New: hunk.newStart, Text: header})
				header = ""
			}
			// 无需转义的行也必须脱离原始输入，避免保留未展示内容。
			detail.Lines = append(detail.Lines, domain.GitDiffLine{Kind: row.kind, Old: row.old, New: row.new, Text: strings.Clone(text)})
			if !row.hasNewline {
				// 两侧都缺少换行时，阅读定位仍须能区分两个标记。
				detail.Lines = append(detail.Lines, domain.GitDiffLine{Kind: '\\', Old: row.old, New: row.new, Text: missingDiffNewline})
			}
		}
	}
	return ctx.Err()
}
