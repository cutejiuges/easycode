package builtin

import (
	"context"
	"strings"

	"easycode/internal/tool"
)

// buildPatchDiff 沿用完整审批契约，超限时拒绝整个候选。
func buildPatchDiff(ctx context.Context, path string, base, final []byte, replacements int) (string, tool.PatchResultMetadata, error) {
	diff, err := compareLines(ctx, string(base), string(final))
	if err != nil {
		return "", tool.PatchResultMetadata{}, patchError("cancelled")
	}
	metadata, err := tool.NewPatchResultMetadata(path, replacements, diff.added, diff.removed)
	if err != nil {
		return "", tool.PatchResultMetadata{}, err
	}
	var output strings.Builder
	output.WriteString("--- a/" + path + "\n+++ b/" + path + "\n")
	for _, hunk := range diff.hunks {
		output.WriteString(hunk.header())
		output.WriteByte('\n')
		for row := range hunk.rows {
			output.WriteByte(row.kind)
			output.WriteString(row.body)
			output.WriteByte('\n')
			if !row.hasNewline {
				output.WriteString("\\ " + missingDiffNewline + "\n")
			}
			if output.Len() > tool.MaxApprovalDiffBytes {
				return "", tool.PatchResultMetadata{}, patchError("patch_preview_too_large")
			}
		}
	}
	if output.Len() > tool.MaxApprovalDiffBytes {
		return "", tool.PatchResultMetadata{}, patchError("patch_preview_too_large")
	}
	return output.String(), metadata, nil
}
