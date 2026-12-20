//go:build darwin || linux

package artifact

import (
	"context"
	"errors"
	"os"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

// 根锁串行化预留与有权维护，已接收的流仍可在额度内写入和发布。
// 达到根上限后只保留超限标志，继续检查余下目录，不能将损坏误报为余额不足。
func (s *Store) usage(ctx context.Context) (int64, int64, error) {
	threads, err := s.names(s.root)
	if err != nil {
		return 0, 0, err
	}
	var total, current int64
	for _, name := range threads {
		if name == "accounting" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
		id, err := domain.ParseThreadID(name)
		if err != nil {
			return 0, 0, err
		}
		n, err := s.threadUsage(name)
		if err != nil {
			return 0, 0, err
		}
		total = min(total+n, tool.ArtifactRootBytes+1)
		if id == s.threadID {
			current = n
		}
	}
	return total, current, nil
}

func (s *Store) threadUsage(name string) (int64, error) {
	thread, err := openChildDirectory(s.root, name, false)
	if err != nil {
		return 0, err
	}
	defer s.release(thread)
	entries, err := s.names(thread)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, entry := range entries {
		if _, err := tool.ParseInvocationID(entry); err != nil {
			return 0, err
		}
		n, err := s.invocationUsage(thread, entry)
		if err != nil {
			return 0, err
		}
		total = min(total+n, tool.ArtifactRootBytes+1)
	}
	if !sameEntry(s.root, name, thread) {
		return 0, tool.ArtifactReadUnavailable
	}
	return total, nil
}

func (s *Store) invocationUsage(thread *os.File, name string) (int64, error) {
	dir, err := openChildDirectory(thread, name, false)
	if err != nil {
		return 0, err
	}
	defer s.release(dir)
	state, err := s.inspectReservation(dir)
	if state.file != nil {
		defer s.release(state.file)
	}
	if err != nil {
		return 0, err
	}
	// 探测后才枚举。每条已打开的流至多发布或内联丢弃一次。
	for attempt := 0; ; attempt++ {
		outputs, err := s.inspectOutputs(dir, state)
		if err != nil {
			if state.active && err == errStageChanged && attempt < state.spec.sources {
				continue
			}
			return 0, err
		}
		defer s.releaseOutputs(outputs)
		if !sameEntry(thread, name, dir) {
			return 0, tool.ArtifactReadUnavailable
		}
		if state.active {
			return state.spec.bytes, nil
		}
		if state.file == nil && len(outputs) != 0 {
			return 0, tool.ArtifactReadCorrupt
		}
		var actual int64
		for _, out := range outputs {
			actual += out.size
		}
		return actual, nil
	}
}

var errStageChanged = errors.New("artifact stage changed")

type storedOutput struct {
	name string
	file *os.File
	size int64
}

func (s *Store) releaseOutputs(outputs []storedOutput) {
	for _, out := range outputs {
		s.release(out.file)
	}
}

// 共享安全目录视图，不决定计费或删除权限。结果至多包含两条流，调用方持有实际对象。
func (s *Store) inspectOutputs(dir *os.File, state reservationState) (result []storedOutput, err error) {
	entries, err := s.names(dir)
	if err != nil {
		return nil, err
	}
	limit := state.spec.sources
	if state.file == nil {
		// 日志验证后的本线程维护仍可识别无预留的安全孤儿。
		limit = commandReservation().sources
	}
	var outputs []storedOutput
	defer func() {
		if err != nil {
			s.releaseOutputs(outputs)
		}
	}()
	found := false
	for _, name := range entries {
		if name == state.name {
			found = true
			continue
		}
		id := strings.TrimSuffix(name, ".stage")
		if _, err := tool.ParseArtifactID(id); err != nil {
			return nil, tool.ArtifactReadCorrupt
		}
		for _, other := range outputs {
			if strings.TrimSuffix(other.name, ".stage") == id {
				return nil, errStageChanged
			}
		}
		if len(outputs) >= limit {
			return nil, tool.ArtifactReadCorrupt
		}
		f, err := s.openQuota(dir, name)
		if err != nil {
			if name != id && errors.Is(err, unix.ENOENT) {
				err = errStageChanged
			}
			return nil, err
		}
		outputs = append(outputs, storedOutput{name: name, file: f})
	}
	// 打开全部流后再按持有的 FD 计量，避免使用同名替换前的长度。
	for i, out := range outputs {
		st, err := checkEntry(dir, out.name, out.file)
		if err != nil {
			if strings.HasSuffix(out.name, ".stage") && errors.Is(err, unix.ENOENT) {
				return nil, errStageChanged
			}
			return nil, err
		}
		if st.Size < 0 || st.Size > tool.ArtifactStreamBytes {
			return nil, tool.ArtifactReadCorrupt
		}
		outputs[i].size = st.Size
	}
	if state.file != nil && (!found || !sameEntry(dir, state.name, state.file)) {
		return nil, tool.ArtifactReadUnavailable
	}
	return outputs, nil
}
