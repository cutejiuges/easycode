//go:build darwin || linux

package artifact

import (
	"context"
	"errors"
	"os"
	"strings"

	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

// CleanWithReport 在调用方持有线程 lease 且已完成 journal 校验后回收当前线程孤儿。
// 引用集合必须来自完整 replay；本函数不会读取其他线程的 journal 或删除其内容。
func (s *Store) CleanWithReport(ctx context.Context, referenced []tool.ArtifactDescriptor) (CleanupReport, error) {
	var report CleanupReport
	if ctx == nil || s == nil || s.root == nil {
		return report, tool.ArtifactReadUnavailable
	}
	keep := make(map[string]map[string]bool)
	for _, d := range referenced {
		if d.Validate() != nil || d.ThreadID() != s.threadID {
			return report, tool.ArtifactReadUnauthorized
		}
		key := string(d.InvocationID())
		if keep[key] == nil {
			keep[key] = make(map[string]bool)
		}
		keep[key][string(d.ID())] = true
	}
	guard, err := s.lockAccounting(ctx)
	if err != nil {
		return report, err
	}
	defer s.release(guard)
	entries, err := s.listMaintenanceInvocations()
	if err != nil {
		s.recordClose(CloseFailure(err))
		return report, tool.ArtifactReadUnavailable
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		if _, err = tool.ParseInvocationID(entry); err != nil {
			return report, tool.ArtifactReadCorrupt
		}
		changed, err := s.cleanInvocation(guard, entry, keep[entry])
		report.Changed = report.Changed || changed
		if err != nil {
			s.recordClose(CloseFailure(err))
			if errors.Is(err, tool.ArtifactReadCorrupt) {
				return report, tool.ArtifactReadCorrupt
			}
			return report, tool.ArtifactReadUnavailable
		}
	}
	if err = s.syncDirectory(s.thread); err != nil || !s.accountingMatches(guard) {
		return report, tool.ArtifactReadUnavailable
	}
	report.Durable = report.Changed
	return report, nil
}

// 仅维护会在遍历期间移除调用目录，先取齐本线程的名称，避免删除影响后续游标。
func (s *Store) listMaintenanceInvocations() ([]string, error) {
	f, err := openChildDirectory(s.thread, ".", false)
	if err != nil {
		return nil, err
	}
	defer s.release(f)
	return f.Readdirnames(-1)
}

func (s *Store) cleanInvocation(guard *os.File, entry string, keep map[string]bool) (bool, error) {
	dir, err := openChildDirectory(s.thread, entry, false)
	if err != nil {
		return false, err
	}
	defer s.release(dir)
	state, err := s.inspectReservation(dir)
	if state.file != nil {
		defer s.release(state.file)
	}
	if err != nil {
		return false, err
	}
	if state.active {
		return false, tool.ArtifactReadUnavailable
	}
	outputs, err := s.inspectOutputs(dir, state)
	if err != nil {
		return false, err
	}
	defer s.releaseOutputs(outputs)
	stillOwned := func() bool {
		return s.accountingMatches(guard) && sameEntry(s.thread, entry, dir)
	}
	if !stillOwned() {
		return false, tool.ArtifactReadUnavailable
	}

	changed := false
	for _, out := range outputs {
		if keep[strings.TrimSuffix(out.name, ".stage")] {
			continue
		}
		if err := removeOwned(dir, out.name, out.file, 0); err != nil {
			return changed, err
		}
		changed = true
	}
	// 上次可能已删完数据但未同步。重入也须先确保持久化，再移除最后的计量依据。
	if err := s.syncDirectory(dir); err != nil {
		return changed, err
	}
	if !stillOwned() {
		return changed, tool.ArtifactReadUnavailable
	}
	if len(keep) > 0 {
		return changed, nil
	}
	if state.file != nil {
		if err := s.removeReservation(dir, state.name, state.file); err != nil {
			return changed, err
		}
		changed = true
		if err := s.syncDirectory(dir); err != nil || !stillOwned() {
			return changed, tool.ArtifactReadUnavailable
		}
	}
	if err := removeOwned(s.thread, entry, dir, unix.AT_REMOVEDIR); err != nil {
		return changed, err
	}
	return true, nil
}
