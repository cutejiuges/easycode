package codec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
)

// CountArrayElements 在物化 typed 数组前检查元素上限，每次只暂存一个原生片段。
func CountArrayElements(data []byte, limit int) (int, error) {
	if limit < 0 {
		return 0, errors.New("JSON array limit is invalid")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('[') {
		return 0, errors.New("JSON array is required")
	}
	count := 0
	for decoder.More() {
		if count >= limit {
			return 0, errors.New("JSON array exceeds element limit")
		}
		var part json.RawMessage
		if err := decoder.Decode(&part); err != nil {
			return 0, err
		}
		count++
	}
	if _, err := decoder.Token(); err != nil {
		return 0, err
	}
	if err := requireJSONEOF(decoder); err != nil {
		return 0, err
	}
	return count, nil
}

var errInvalidArray = errors.New("invalid JSON array")

// IsInvalidArray 仅识别数组分帧错误，读取和条目处理错误由调用方处理。
func IsInvalidArray(err error) bool { return errors.Is(err, errInvalidArray) }

// arraySource 记录读取源的终止原因。解码器可能先消费同次读取的字节，再报告错误。
type arraySource struct {
	ctx   context.Context
	input io.Reader
	end   error
}

func (source *arraySource) Read(p []byte) (int, error) {
	if source.end != nil {
		return 0, source.end
	}
	// 单个元素可能跨多次 Read。每次向底层请求更多字节前都必须允许取消。
	if err := source.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := source.input.Read(p)
	source.end = err
	return n, err
}

// ReadArray 同步逐条交付原生 JSON。调用方持有输入，完整返回成功后才可发布结果。
func ReadArray(ctx context.Context, input io.Reader, accept func(json.RawMessage) error) error {
	source := &arraySource{ctx: ctx, input: input}
	decoder := json.NewDecoder(source)
	// 已观察到的读取错误和取消优先于语法判断，不能只根据 decoder 的错误类型推断来源。
	check := func(fallback error) error {
		if source.end != nil && source.end != io.EOF {
			return source.end
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return fallback
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('[') {
		return check(errInvalidArray)
	}
	for {
		if err := check(nil); err != nil {
			return err
		}
		if !decoder.More() {
			break
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return check(errInvalidArray)
		}
		if err := check(nil); err != nil {
			return err
		}
		if err := accept(raw); err != nil {
			return err
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim(']') {
		return check(errInvalidArray)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return check(errInvalidArray)
	}
	return check(nil)
}
