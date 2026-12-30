//go:build darwin || linux

package artifact

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

const quotaNameBatch = 128

// 逐批处理目录原序。短批后仍可有数据，只有明确的 EOF 才能结束核算。
func walkQuotaNames(ctx context.Context, read func(int) ([]string, error), visit func(string) error) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		names, err := read(quotaNameBatch)
		if err != nil && err != io.EOF {
			return err
		}
		for _, name := range names {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := visit(name); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return ctx.Err()
		}
	}
}

// 根锁串行化预留与有权维护，已接收的流仍可在额度内写入和发布。
// 达到根上限后只保留超限标志，继续检查余下目录，不能将损坏误报为余额不足。
func (s *Store) usage(ctx context.Context) (int64, int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	root, err := openChildDirectory(s.root, ".", false)
	if err != nil {
		return 0, 0, err
	}
	defer s.release(root)
	var total, current int64
	var found bool
	err = walkQuotaNames(ctx, root.Readdirnames, func(name string) error {
		if name == "accounting" {
			return nil
		}
		id, err := domain.ParseThreadID(name)
		if err != nil {
			return err
		}
		n, err := s.threadUsage(ctx, id)
		if err != nil {
			return err
		}
		total = min(total+n, tool.ArtifactRootBytes+1)
		if id == s.threadID {
			if found {
				return tool.ArtifactReadUnavailable
			}
			current, found = n, true
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	if !found {
		return 0, 0, tool.ArtifactReadUnavailable
	}
	return total, current, nil
}

func (s *Store) threadUsage(ctx context.Context, id domain.ThreadID) (int64, error) {
	thread, err := openChildDirectory(s.root, string(id), false)
	if err != nil {
		return 0, err
	}
	defer s.release(thread)
	if id == s.threadID && !sameDirectory(thread, s.thread) {
		return 0, tool.ArtifactReadUnavailable
	}
	var total int64
	err = walkQuotaNames(ctx, thread.Readdirnames, func(entry string) error {
		if _, err := tool.ParseInvocationID(entry); err != nil {
			return err
		}
		n, err := s.invocationUsage(ctx, thread, entry)
		if err != nil {
			return err
		}
		total = min(total+n, tool.ArtifactRootBytes+1)
		return nil
	})
	if err != nil {
		return 0, err
	}
	if !sameEntry(s.root, string(id), thread) {
		return 0, tool.ArtifactReadUnavailable
	}
	return total, nil
}

func (s *Store) invocationUsage(ctx context.Context, thread *os.File, name string) (int64, error) {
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
	outputs, err := s.quotaOutputs(ctx, dir, state)
	if err != nil {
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

// 每条活动流至多发布或丢弃一次。重查只更新枚举游标，沿用初次探测的预留状态。
func (s *Store) quotaOutputs(ctx context.Context, dir *os.File, state reservationState) ([]storedOutput, error) {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cursor := dir
		if attempt > 0 {
			var err error
			cursor, err = openChildDirectory(dir, ".", false)
			if err != nil {
				return nil, err
			}
		}
		outputs, err := s.inspectOutputs(cursor, state)
		if cursor != dir {
			s.release(cursor)
		}
		if err != errStageChanged || !state.active || attempt >= state.spec.sources {
			return outputs, err
		}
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

// 只多读一个名称作为超量证据。短批后在同一游标上续读，不能用零请求剩余全部名称。
func invocationNames(read func(int) ([]string, error), limit int) ([]string, error) {
	var names []string
	for len(names) <= limit {
		batch, err := read(limit + 1 - len(names))
		if err != nil && err != io.EOF {
			return nil, err
		}
		if names == nil {
			names = batch
		} else {
			names = append(names, batch...)
		}
		if err == io.EOF {
			break
		}
	}
	return names, nil
}

// 先核对整批名称。若边打开边计数，首个暂存消失触发的重查可能掩盖独立流超量。
func outputNames(read func(int) ([]string, error), state reservationState) ([]string, error) {
	limit := state.spec.sources
	maxNames := 1 + limit
	if state.file == nil {
		// 日志验证后的本线程维护仍可识别无预留的安全孤儿。
		limit = commandReservation().sources
		maxNames = limit
	} else if state.active {
		// 发布期间可能同时看到同一流的暂存名与成品名，实际流数不变。
		maxNames += limit
	}
	entries, err := invocationNames(read, maxNames)
	if err != nil {
		return nil, err
	}
	if state.file != nil {
		i := slices.Index(entries, state.name)
		if i < 0 {
			// 仅完整枚举才能断定预留名缺失。超量时它可能排在未读部分。
			if len(entries) > maxNames {
				return nil, tool.ArtifactReadCorrupt
			}
			return nil, tool.ArtifactReadUnavailable
		}
		entries = slices.Delete(entries, i, i+1)
	}
	// 同一 ID 最多有暂存和成品两个不同的名称，计为一条流。
	streams := len(entries)
	for i, name := range entries {
		id := strings.TrimSuffix(name, ".stage")
		if _, err := tool.ParseArtifactID(id); err != nil {
			return nil, tool.ArtifactReadCorrupt
		}
		for _, other := range entries[:i] {
			if name == other {
				return nil, tool.ArtifactReadCorrupt
			}
			if strings.TrimSuffix(other, ".stage") == id {
				streams--
			}
		}
	}
	if streams > limit {
		return nil, tool.ArtifactReadCorrupt
	}
	if streams != len(entries) {
		return nil, errStageChanged
	}
	return entries, nil
}

// 使用尚未枚举的调用目录，不决定计费或删除权限。调用方持有验证后的实际对象。
func (s *Store) inspectOutputs(dir *os.File, state reservationState) (result []storedOutput, err error) {
	names, err := outputNames(dir.Readdirnames, state)
	if err != nil {
		return nil, err
	}
	outputs := make([]storedOutput, 0, len(names))
	defer func() {
		if err != nil {
			s.releaseOutputs(outputs)
		}
	}()
	for _, name := range names {
		f, err := s.openQuota(dir, name)
		if err != nil {
			if strings.HasSuffix(name, ".stage") && errors.Is(err, unix.ENOENT) {
				return nil, errStageChanged
			}
			return nil, err
		}
		outputs = append(outputs, storedOutput{name: name, file: f})
	}
	// 打开全部流后再按持有的 FD 计量，避免使用同名替换前的长度。
	streamLimit := int64(tool.ArtifactStreamBytes)
	if state.file != nil {
		streamLimit = min(streamLimit, state.spec.bytes)
	}
	for i, out := range outputs {
		st, err := checkEntry(dir, out.name, out.file)
		if err != nil {
			if strings.HasSuffix(out.name, ".stage") && errors.Is(err, unix.ENOENT) {
				return nil, errStageChanged
			}
			return nil, err
		}
		if st.Size < 0 || st.Size > streamLimit {
			return nil, tool.ArtifactReadCorrupt
		}
		outputs[i].size = st.Size
	}
	if state.file != nil && !sameEntry(dir, state.name, state.file) {
		return nil, tool.ArtifactReadUnavailable
	}
	return outputs, nil
}
