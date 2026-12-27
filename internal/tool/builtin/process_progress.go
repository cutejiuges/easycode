package builtin

import (
	"bytes"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"easycode/internal/executor/process"
	"easycode/internal/tool"
)

type processProgress struct {
	mu      sync.Mutex
	partial [2]string
	value   tool.ExecProgress
	notify  chan struct{}
}

func newProcessProgress() *processProgress { return &processProgress{notify: make(chan struct{}, 1)} }

func (progress *processProgress) snapshot() tool.ExecProgress {
	progress.mu.Lock()
	defer progress.mu.Unlock()
	return progress.value
}

func (progress *processProgress) update(data []byte, stderr bool, elapsed int64) {
	lines := int64(bytes.Count(data, []byte{'\n'}))
	progress.mu.Lock()
	index := 0
	if stderr {
		index = 1
	}
	recent := progress.decode(index, data)
	if data == nil {
		for i, tail := range progress.partial {
			if tail != "" {
				recent += "?"
				progress.partial[i] = ""
			}
		}
	}
	previous := progress.value
	outBytes, errBytes := previous.StdoutBytes(), previous.StderrBytes()
	outLines, errLines := previous.StdoutLines(), previous.StderrLines()
	if stderr {
		errBytes += int64(len(data))
		errLines += lines
	} else {
		outBytes += int64(len(data))
		outLines += lines
	}
	if len(data) <= tool.MaxExecRecentBytes {
		recent = previous.Recent() + recent
	}
	if len(recent) > tool.MaxExecRecentBytes {
		recent = recent[len(recent)-tool.MaxExecRecentBytes:]
		for len(recent) > 0 && !utf8.RuneStart(recent[0]) {
			recent = recent[1:]
		}
	}
	progress.value, _ = tool.NewExecProgress(max(elapsed, previous.ElapsedMillis()), outBytes, errBytes, outLines, errLines, recent, outBytes > tool.ExecCaptureBytesPerStream || errBytes > tool.ExecCaptureBytesPerStream)
	progress.mu.Unlock()
	select {
	case progress.notify <- struct{}{}:
	default:
	}
}

// decode 只保留各流尚未收齐的最后一个字符，原始计数和归档不经过转换。
func (progress *processProgress) decode(index int, data []byte) string {
	if len(data) > tool.MaxExecRecentBytes {
		data = data[len(data)-tool.MaxExecRecentBytes:]
		for len(data) > 0 && !utf8.RuneStart(data[0]) {
			data = data[1:]
		}
		progress.partial[index] = ""
	}
	s := progress.partial[index] + string(data)
	progress.partial[index] = ""
	for i := len(s) - 1; i >= 0 && i >= len(s)-utf8.UTFMax; i-- {
		if utf8.RuneStart(s[i]) {
			if !utf8.FullRuneInString(s[i:]) {
				progress.partial[index] = strings.Clone(s[i:])
				s = s[:i]
			}
			break
		}
	}
	return strings.ToValidUTF8(s, "?")
}

type processOutputWriter struct {
	buffer   tool.ExecOutputBuffer
	progress *processProgress
	stderr   bool
	clock    process.Clock
	started  time.Time
	save     func([]byte) (int, error)
}

func (writer *processOutputWriter) Write(data []byte) (int, error) {
	count, err := writer.buffer.Write(data)
	if writer.save != nil {
		_, _ = writer.save(data)
	}
	writer.progress.update(data, writer.stderr, max(0, writer.clock.Now().Sub(writer.started).Milliseconds()))
	return count, err
}
