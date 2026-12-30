package app

import (
	"context"
	"errors"
	"sort"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// ListCommands 只复制活动项、最近八项及一页未读结论。原生记录的映射仍由 transcript 持有。
func (q *transcriptQueries) ListCommands(ctx context.Context, query protocol.CommandQuery) (protocol.CommandPage, error) {
	if query.ThreadID != q.thread || query.After > query.Through {
		return protocol.CommandPage{}, tool.ArtifactReadUnauthorized
	}
	ctx, done, err := q.begin(ctx)
	if err != nil {
		return protocol.CommandPage{}, err
	}
	defer done()
	rows, notices, err := q.commandRows(query)
	if err != nil {
		return protocol.CommandPage{}, err
	}
	var page protocol.CommandPage
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return protocol.CommandPage{}, err
		}
		notice := i >= len(rows)-notices
		item, _, err := transcriptToolItem(q.thread, row.cursor, row.entry, notice)
		if err != nil {
			return protocol.CommandPage{}, err
		}
		if !notice {
			item.Preview = ""
		}
		if item.Validate() != nil {
			return protocol.CommandPage{}, errors.New("invalid command activity")
		}
		line := protocol.CommandRow{Call: item}
		if row.entry.Finished == nil {
			selection, err := row.entry.InputSelection()
			if err != nil {
				return protocol.CommandPage{}, err
			}
			actual, ok := selection.EffectiveInvocation()
			exec, isShell := actual.Exec()
			if !ok || !isShell {
				return protocol.CommandPage{}, errors.New("invalid command selection")
			}
			line.Command = exec.Input().Command()
		}
		if !notice {
			page.Rows = append(page.Rows, line)
		} else {
			page.Notices = append(page.Notices, line)
		}
	}
	return page, nil
}

func (q *transcriptQueries) commandRows(query protocol.CommandQuery) ([]changeSnapshot, int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.invalid || q.closed {
		return nil, 0, errors.New("command history unavailable")
	}
	rows := make([]changeSnapshot, 0, 1+2*protocol.RecentCommands)
	add := func(id tool.InvocationID) bool {
		entry := q.tools[id]
		if entry == nil || entry.Origin.ThreadID != q.thread || entry.Result.Capability() != tool.CapabilityExec || entry.Result.Status() != tool.ResultBackgrounded {
			return false
		}
		cursor := q.toolCursorLocked(entry)
		if !cursor.Valid() {
			return false
		}
		rows = append(rows, changeSnapshot{cursor, *entry})
		return true
	}
	if query.Active != "" {
		id, err := tool.ParseInvocationID(query.Active)
		if err != nil || !add(id) {
			return nil, 0, tool.ArtifactReadUnauthorized
		}
		if rows[0].entry.Finished != nil {
			rows = rows[:0]
		}
	}
	// 本次挂载前的结论始终可读。实时列表与通知必须共用同一观察上界。
	live := q.finished[q.firstLive:]
	live = live[:sort.Search(len(live), func(i int) bool { return q.tools[live[i]].Finished.Sequence > query.Through })]
	end := q.firstLive + len(live)
	for i := end - 1; i >= max(0, end-protocol.RecentCommands); i-- {
		if !add(q.finished[i]) {
			return nil, 0, errors.New("missing command entry")
		}
	}
	if query.After == query.Through {
		return rows, 0, nil
	}
	start := sort.Search(len(live), func(i int) bool { return q.tools[live[i]].Finished.Sequence > query.After })
	count := 0
	for _, id := range live[start:] {
		if count == protocol.RecentCommands {
			break
		}
		if !add(id) {
			return nil, 0, errors.New("missing command outcome")
		}
		count++
	}
	return rows, count, nil
}

// 分支可回看继承的预览，但来源线程的输出标识不能用来读取文件。
// 只编辑展示副本，持久化的正文和原生回执保持不变。
func commandPreview(thread domain.ThreadID, entry *session.ToolHistoryEntry, detail bool) string {
	local := entry.Finished.Result
	text := local.Preview().Text()
	var refs strings.Builder
	for _, d := range local.ArtifactDescriptors() {
		if d.ThreadID() != thread {
			text = strings.ReplaceAll(text, string(d.ID()), "[source thread only]")
		} else if detail {
			refs.WriteString(string(d.Stream()) + " artifact_id: " + string(d.ID()) + "\n")
		}
	}
	return refs.String() + text
}

// toolCursorLocked 只在原生提交的有界条目中寻找原调用。
func (q *transcriptQueries) toolCursorLocked(entry *session.ToolHistoryEntry) protocol.TranscriptCursor {
	at := sort.Search(q.nodes.len(), func(i int) bool { return q.nodes.at(i).cursor.Sequence >= entry.NativeSequence })
	for ; at < q.nodes.len(); at++ {
		n := q.nodes.at(at)
		if n.cursor.Sequence != entry.NativeSequence {
			break
		}
		if n.tool == entry {
			return n.cursor
		}
	}
	return protocol.TranscriptCursor{}
}
