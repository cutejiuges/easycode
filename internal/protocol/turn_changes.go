package protocol

import (
	"errors"

	"easycode/internal/domain"
)

// TurnChangePageSize 是审阅的固定页宽，独立于主线视口。
const TurnChangePageSize = 50

// TurnChangeQuery 只能访问当前挂载最近开始的本地回合。
type TurnChangeQuery struct {
	ThreadID domain.ThreadID
	TurnID   domain.TurnID
	Start    int
}

func (q TurnChangeQuery) Validate() error {
	if !q.ThreadID.Valid() || !q.TurnID.Valid() || q.Start < 0 || q.Start%TurnChangePageSize != 0 {
		return errors.New("invalid turn change query")
	}
	return nil
}

// TurnChange 复用转录详情锚点，只附带已确认的文件统计。
type TurnChange struct {
	Call           TranscriptListItem
	Rewritten      bool
	PathOperations int
	Patch          *PatchChange
	Write          *WriteChange
}

type PatchChange struct{ Added, Removed, Replacements int }
type WriteChange struct {
	Created      bool
	Bytes, Lines int
}

// TurnChangePage 的统计覆盖整轮，条目按调用顺序从 Start 开始。
type TurnChangePage struct {
	Query                                  TurnChangeQuery
	Total, Paths, FileOperations, Commands int
	Items                                  []TurnChange
}

// Validate 核对固定分页、归属和结果，禁止把候选的统计作为成功事实。
func (p TurnChangePage) Validate() error {
	q := p.Query
	if q.Validate() != nil || p.Paths < 0 || p.Paths > p.FileOperations || p.Commands < 0 || p.Commands > p.Total ||
		p.FileOperations > p.Total-p.Commands || (p.Paths == 0) != (p.FileOperations == 0) ||
		q.Start > 0 && q.Start >= p.Total || len(p.Items) != min(TurnChangePageSize, p.Total-q.Start) {
		return errors.New("invalid turn change page")
	}
	seen := make(map[string]bool, len(p.Items))
	type pathCount struct{ visible, total int }
	paths := make(map[string]pathCount)
	commands, operations, unassigned := p.Commands, p.FileOperations, p.FileOperations
	var previous TranscriptCursor
	for _, item := range p.Items {
		call := item.Call
		if call.Kind != domain.TranscriptCall || call.TurnID != q.TurnID || !previous.Before(call.Cursor) || call.Validate() != nil || call.Preview != "" || call.Command != "" || call.Thinking != nil || seen[call.Activity.InvocationID] {
			return errors.New("invalid turn change anchor")
		}
		seen[call.Activity.InvocationID] = true
		previous = call.Cursor
		tool := call.Activity.Tool
		success := call.Activity.Status == "success"
		if tool != ToolPatch && tool != ToolWrite && tool != ToolShell ||
			(item.Patch != nil) != (success && tool == ToolPatch) || (item.Write != nil) != (success && tool == ToolWrite) ||
			item.PathOperations < 0 || item.PathOperations > p.FileOperations || (item.PathOperations > 0) != (success && tool != ToolShell) {
			return errors.New("invalid turn change outcome")
		}
		if tool == ToolShell {
			commands--
		}
		if item.PathOperations == 0 {
			continue
		}
		if m := item.Patch; m != nil && (m.Added < 0 || m.Removed < 0 || m.Replacements < 1) {
			return errors.New("invalid patch change counts")
		}
		if m := item.Write; m != nil && (m.Lines < 0 || m.Bytes < m.Lines || (m.Bytes == 0) != (m.Lines == 0)) {
			return errors.New("invalid write change counts")
		}
		operations--
		path := call.Activity.Target
		count, known := paths[path]
		if !known {
			count.total = item.PathOperations
			unassigned -= count.total
		}
		count.visible++
		if path == "" || count.total != item.PathOperations || count.visible > count.total || unassigned < 0 {
			return errors.New("invalid turn change path counts")
		}
		paths[path] = count
	}
	// 页外的条目必须能容纳剩余命令与成功操作，每个未见路径至少有一次操作。
	otherPaths := p.Paths - len(paths)
	if commands < 0 || operations < 0 || commands+operations > p.Total-len(p.Items) ||
		otherPaths < 0 || otherPaths > unassigned || (otherPaths == 0) != (unassigned == 0) {
		return errors.New("inconsistent turn change totals")
	}
	return nil
}
