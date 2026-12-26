package builtin

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

const missingDiffNewline = "No newline at end of file"

type lineDiff struct {
	hunks          []diffHunk
	added, removed int
}

type diffHunk struct {
	oldStart, oldCount, newStart, newCount int
	lines                                  []diffLine
}

type diffLine struct {
	kind byte
	text string
}

type diffAnchor struct{ old, new int }

func (h diffHunk) header() string {
	return fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.oldStart, h.oldCount, h.newStart, h.newCount)
}

type diffRow struct {
	kind       byte
	old, new   int
	body       string
	hasNewline bool
}

// rows 惰性定位两侧行号。脚本保留原始行尾，只有输出时才移除 LF。
func (h diffHunk) rows(yield func(diffRow) bool) {
	oldAt, newAt := h.oldStart, h.newStart
	for _, line := range h.lines {
		body, newline := strings.CutSuffix(line.text, "\n")
		row := diffRow{kind: line.kind, body: body, hasNewline: newline}
		if line.kind != '+' {
			row.old = oldAt
			oldAt++
		}
		if line.kind != '-' {
			row.new = newAt
			newAt++
		}
		if !yield(row) {
			return
		}
	}
}

// groupDiffHunks 保留每处变更前后各三行上下文，相邻或重叠的区间只输出一次。
func groupDiffHunks(ctx context.Context, script []diffLine) (lineDiff, error) {
	var diff lineDiff
	oldAt, newAt := 1, 1
	cursor := 0
	for cursor < len(script) {
		if err := ctx.Err(); err != nil {
			return lineDiff{}, err
		}
		change := cursor
		for change < len(script) && script[change].kind == ' ' {
			change++
		}
		if change == len(script) {
			break
		}
		start := max(cursor, change-3)
		oldAt += start - cursor
		newAt += start - cursor
		end := change + 1
		lastChange := change
		for end < len(script) {
			if script[end].kind != ' ' {
				lastChange = end
			}
			if end-lastChange > 6 {
				break
			}
			end++
		}
		end = min(len(script), lastChange+4)
		oldCount, newCount := 0, 0
		for _, line := range script[start:end] {
			if line.kind != '+' {
				oldCount++
			} else {
				diff.added++
			}
			if line.kind != '-' {
				newCount++
			} else {
				diff.removed++
			}
		}
		oldStart, newStart := oldAt, newAt
		if oldCount == 0 {
			oldStart--
		}
		if newCount == 0 {
			newStart--
		}
		diff.hunks = append(diff.hunks, diffHunk{oldStart, oldCount, newStart, newCount, script[start:end]})
		oldAt += oldCount
		newAt += newCount
		cursor = end
	}
	return diff, ctx.Err()
}

func splitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func compareLines(ctx context.Context, oldText, newText string) (lineDiff, error) {
	if err := ctx.Err(); err != nil {
		return lineDiff{}, err
	}
	oldLines, newLines := splitDiffLines(oldText), splitDiffLines(newText)
	anchors, err := diffAnchors(ctx, oldLines, newLines)
	if err != nil {
		return lineDiff{}, err
	}
	result := make([]diffLine, 0, len(oldLines)+len(newLines))
	oldAt, newAt := 0, 0
	for i, anchor := range append(anchors, diffAnchor{len(oldLines), len(newLines)}) {
		if i%256 == 0 && ctx.Err() != nil {
			return lineDiff{}, ctx.Err()
		}
		result = appendDiffGap(result, oldLines[oldAt:anchor.old], newLines[newAt:anchor.new])
		if anchor.old < len(oldLines) {
			result = append(result, diffLine{' ', oldLines[anchor.old]})
		}
		oldAt, newAt = anchor.old+1, anchor.new+1
	}
	return groupDiffHunks(ctx, result)
}

func appendDiffGap(result []diffLine, oldLines, newLines []string) []diffLine {
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		result = append(result, diffLine{' ', oldLines[prefix]})
		prefix++
	}
	oldEnd, newEnd := len(oldLines), len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}
	for _, line := range oldLines[prefix:oldEnd] {
		result = append(result, diffLine{'-', line})
	}
	for _, line := range newLines[prefix:newEnd] {
		result = append(result, diffLine{'+', line})
	}
	for _, line := range oldLines[oldEnd:] {
		result = append(result, diffLine{' ', line})
	}
	return result
}

type lineOccurrence struct{ index, count int }

func countDiffLines(ctx context.Context, lines []string) (map[string]lineOccurrence, error) {
	seen := make(map[string]lineOccurrence, len(lines))
	for i, line := range lines {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		seen[line] = lineOccurrence{index: i, count: seen[line].count + 1}
	}
	return seen, nil
}

func diffAnchors(ctx context.Context, oldLines, newLines []string) ([]diffAnchor, error) {
	oldSeen, err := countDiffLines(ctx, oldLines)
	if err != nil {
		return nil, err
	}
	newSeen, err := countDiffLines(ctx, newLines)
	if err != nil {
		return nil, err
	}
	var matches []diffAnchor
	for i, line := range oldLines {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		other := newSeen[line]
		if oldSeen[line].count == 1 && other.count == 1 {
			matches = append(matches, diffAnchor{i, other.index})
		}
	}
	// 遍历顺序只由原文件行号决定，不依赖map的随机迭代。
	tails := make([]int, 0, len(matches))
	previous := make([]int, len(matches))
	for i, match := range matches {
		if i%256 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		position := sort.Search(len(tails), func(j int) bool { return matches[tails[j]].new >= match.new })
		previous[i] = -1
		if position > 0 {
			previous[i] = tails[position-1]
		}
		if position == len(tails) {
			tails = append(tails, i)
		} else {
			tails[position] = i
		}
	}
	if len(tails) == 0 {
		return nil, nil
	}
	anchors := make([]diffAnchor, len(tails))
	index := tails[len(tails)-1]
	for position := len(anchors) - 1; position >= 0; position-- {
		anchors[position] = matches[index]
		index = previous[index]
	}
	return anchors, ctx.Err()
}
