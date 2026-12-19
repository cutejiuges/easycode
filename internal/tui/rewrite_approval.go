package tui

import "easycode/internal/protocol"

// rewriteTooSmall 在必要审查字段无法呈现时停用批准，不改变原默认拒绝。
func (o *approvalOverlay) rewriteTooSmall(width, height int) bool {
	return o != nil && o.request.InputRewrite.Kind() == protocol.PreInputSelected && (width < 32 || height < 18)
}
