package app

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// turnChangeIndex 与节点一起发布，只保存一个回合的位置，不保留历史正文。
type turnChangeIndex struct {
	turn      domain.TurnID
	positions [tool.MaxBudgetCalls]int
	count     int
}

// 恢复范围由回放确定，运行时只随新回合首条本地输入移动。
func (c *turnChangeIndex) observe(thread domain.ThreadID, node *transcriptNode, position int, live bool) error {
	if live && node.item.Kind == domain.TranscriptUser && c.turn != node.item.TurnID {
		*c = turnChangeIndex{turn: node.item.TurnID}
	}
	entry := node.tool
	if entry == nil || entry.TurnID != c.turn {
		return nil
	}
	switch entry.Invocation.Capability() {
	case tool.CapabilityPatch, tool.CapabilityWrite, tool.CapabilityExec:
		origin := entry.Origin
		if origin.Validate() != nil || origin.ThreadID != thread || origin.TurnID != c.turn ||
			origin.SampleIndex != entry.SampleIndex || origin.CallIndex != entry.CallIndex || c.count >= len(c.positions) {
			return errors.New("invalid local tool history")
		}
		c.positions[c.count] = position
		c.count++
	}
	return nil
}

type changeSnapshot struct {
	cursor protocol.TranscriptCursor
	entry  session.ToolHistoryEntry
}

// ListTurnChanges 在同一发布边界取得成功路径与页内事实，锁外生成展示值。
func (q *transcriptQueries) ListTurnChanges(ctx context.Context, query protocol.TurnChangeQuery) (protocol.TurnChangePage, error) {
	if query.Validate() != nil || query.ThreadID != q.thread {
		return protocol.TurnChangePage{}, tool.ArtifactReadUnauthorized
	}
	ctx, done, err := q.begin(ctx)
	if err != nil {
		return protocol.TurnChangePage{}, err
	}
	defer done()
	page, rows, successful, err := q.snapshotChanges(query)
	if err != nil {
		return protocol.TurnChangePage{}, err
	}
	paths := make(map[string]int, len(successful))
	for _, path := range successful {
		paths[path]++
	}
	page.Paths, page.FileOperations = len(paths), len(successful)
	page.Items = make([]protocol.TurnChange, len(rows))
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return protocol.TurnChangePage{}, err
		}
		call, rewritten, err := transcriptToolItem(q.thread, row.cursor, row.entry, false)
		if err != nil {
			return protocol.TurnChangePage{}, err
		}
		// 正文与输出只经原详情端口读取。
		call.Preview = ""
		item := protocol.TurnChange{Call: call, Rewritten: rewritten}
		if path := confirmedPath(&row.entry); path != "" {
			item.Call.Activity.Target = path
			item.PathOperations = paths[path]
			if call.Activity.Tool == protocol.ToolPatch {
				meta := row.entry.Result.PatchMetadata()
				item.Patch = &protocol.PatchChange{Added: meta.AddedLines(), Removed: meta.RemovedLines(), Replacements: meta.ReplacementCount()}
			} else {
				meta := row.entry.Result.WriteMetadata()
				item.Write = &protocol.WriteChange{Created: meta.Operation() == tool.WriteCreate, Bytes: meta.Bytes(), Lines: meta.Lines()}
			}
		}
		page.Items[i] = item
	}
	if err := page.Validate(); err != nil {
		return protocol.TurnChangePage{}, err
	}
	if err := ctx.Err(); err != nil {
		return protocol.TurnChangePage{}, err
	}
	return page, nil
}

func (q *transcriptQueries) snapshotChanges(query protocol.TurnChangeQuery) (protocol.TurnChangePage, []changeSnapshot, []string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	c := &q.changes
	if q.closed || q.invalid || query.TurnID != c.turn || query.Start > 0 && query.Start >= c.count {
		return protocol.TurnChangePage{}, nil, nil, protocol.TranscriptChanged
	}
	page := protocol.TurnChangePage{Query: query, Total: c.count}
	paths := make([]string, 0, c.count)
	rows := make([]changeSnapshot, min(c.count-query.Start, protocol.TurnChangePageSize))
	for i, index := range c.positions[:c.count] {
		node := q.nodes.at(index)
		if node.tool.Invocation.Capability() == tool.CapabilityExec {
			page.Commands++
		}
		if path := confirmedPath(node.tool); path != "" {
			paths = append(paths, path)
		}
		if i >= query.Start && i-query.Start < len(rows) {
			rows[i-query.Start] = changeSnapshot{node.cursor, node.toolSnapshotLocked()}
		}
	}
	return page, rows, paths, nil
}

func confirmedPath(entry *session.ToolHistoryEntry) string {
	if !entry.HasResult || entry.Result.Status() != tool.ResultSuccess {
		return ""
	}
	switch entry.Result.Capability() {
	case tool.CapabilityPatch:
		return entry.Result.PatchMetadata().RelativePath()
	case tool.CapabilityWrite:
		return entry.Result.WriteMetadata().RelativePath()
	default:
		return ""
	}
}
