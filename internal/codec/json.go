// Package codec 提供统一且可测试的 JSON 编解码入口。
package codec

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"

	"github.com/bytedance/sonic"
)

const (
	// DefaultMaxCanonicalJSONBytes 是通用 canonical JSON 值的默认大小上限。
	DefaultMaxCanonicalJSONBytes = 64 << 20
)

// CanonicalJSON 保存经过校验且不可由调用方修改的 canonical JSON 字节。
type CanonicalJSON struct {
	data []byte
}

// MarshalCanonical 将强类型值编码为有界的 canonical JSON 快照。
func MarshalCanonical(value any, maxBytes int) (CanonicalJSON, error) {
	encoded, err := MarshalStable(value)
	if err != nil {
		return CanonicalJSON{}, fmt.Errorf("marshal canonical JSON: %w", err)
	}
	if err := validateJSONBytes(encoded, maxBytes); err != nil {
		return CanonicalJSON{}, err
	}
	return CanonicalJSON{data: append([]byte(nil), encoded...)}, nil
}

// ParseCanonical 从已有字节构造有界的 canonical JSON 快照。
func ParseCanonical(data []byte, maxBytes int) (CanonicalJSON, error) {
	v, err := CanonicalizeJSON(data, maxBytes)
	if err != nil {
		return CanonicalJSON{}, err
	}
	if !bytes.Equal(data, v.data) {
		return CanonicalJSON{}, errors.New("JSON bytes are not canonical")
	}
	return v, nil
}

// CanonicalizeJSON 对已校验的外部 JSON 保留数字原文和数组顺序，按稳定键序编码。
func CanonicalizeJSON(data []byte, maxBytes int) (CanonicalJSON, error) {
	if err := validateJSONBytes(data, maxBytes); err != nil {
		return CanonicalJSON{}, err
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return CanonicalJSON{}, fmt.Errorf("canonical JSON is invalid: %w", err)
	}
	if err := requireJSONEOF(decoder); err != nil {
		return CanonicalJSON{}, err
	}
	reencoded, err := MarshalStable(value)
	if err != nil {
		return CanonicalJSON{}, fmt.Errorf("re-encode canonical JSON: %w", err)
	}
	if len(reencoded) > maxBytes {
		return CanonicalJSON{}, canonicalSizeError{maxBytes: maxBytes}
	}
	return CanonicalJSON{data: reencoded}, nil
}

// Bytes 返回 canonical JSON 的独立副本。
func (value CanonicalJSON) Bytes() []byte {
	return append([]byte(nil), value.data...)
}

// Len 返回 canonical JSON 的字节数。
func (value CanonicalJSON) Len() int {
	return len(value.data)
}

// Equal 比较已冻结的 canonical 字节。
func (value CanonicalJSON) Equal(other CanonicalJSON) bool {
	return bytes.Equal(value.data, other.data)
}

// SHA256 返回已冻结 canonical 字节的内容摘要。
func (value CanonicalJSON) SHA256() [sha256.Size]byte {
	return sha256.Sum256(value.data)
}

// CanonicalArraySHA256 将无空白的数组边界和已冻结元素依次计入摘要。
func CanonicalArraySHA256(items []CanonicalJSON, maxBytes int) ([sha256.Size]byte, error) {
	if maxBytes <= 0 {
		return [sha256.Size]byte{}, errors.New("canonical JSON size limit must be positive")
	}
	size := 2
	if len(items) > 0 {
		size += len(items) - 1
	}
	hash := sha256.New()
	_, _ = hash.Write([]byte{'['})
	for i, item := range items {
		if size > maxBytes || item.Len() > maxBytes-size {
			return [sha256.Size]byte{}, canonicalSizeError{maxBytes: maxBytes}
		}
		if item.Len() == 0 {
			return [sha256.Size]byte{}, errors.New("canonical array item is required")
		}
		size += item.Len()
		if i > 0 {
			_, _ = hash.Write([]byte{','})
		}
		_, _ = hash.Write(item.data)
	}
	if size > maxBytes {
		return [sha256.Size]byte{}, canonicalSizeError{maxBytes: maxBytes}
	}
	_, _ = hash.Write([]byte{']'})
	var digest [sha256.Size]byte
	return [sha256.Size]byte(hash.Sum(digest[:0])), nil
}

// Clone 返回与原值不共享可变字节的副本。
func (value CanonicalJSON) Clone() CanonicalJSON {
	return CanonicalJSON{data: value.Bytes()}
}

// Validate 验证值对象内部字节仍合法、canonical 且未超过给定上限。
func (value CanonicalJSON) Validate(maxBytes int) error {
	return validateJSONBytes(value.data, maxBytes)
}

// MarshalStable 生成缓存和 wire 测试可复现的 JSON 字节。
func MarshalStable(value any) ([]byte, error) {
	return fixedConfig().Froze().Marshal(value)
}

// Unmarshal 使用统一 Sonic 配置解码强类型数据。
func Unmarshal(data []byte, target any) error {
	return fixedConfig().Froze().Unmarshal(data, target)
}

// UnmarshalExactFields 允许外部协议携带未知扩展，但只有精确匹配的字段能给目标赋值。
func UnmarshalExactFields[T any](data []byte, target *T) error {
	config := fixedConfig()
	config.CaseSensitive = true
	return config.Froze().Unmarshal(data, target)
}

// UnmarshalStrict 解码强类型对象并拒绝未知字段。
func UnmarshalStrict(data []byte, target any) error {
	value, err := scanJSON(data, 0, false)
	if err != nil {
		return err
	}
	return unmarshalValidated(value, target, false)
}

// unmarshalValidated 只消费当前调用已经扫描的字段视图，仍执行完整强类型与字段校验。
func unmarshalValidated(value jsonValue, target any, required bool) error {
	validator := recordShapeValidator{required: required}
	if err := validator.validate(value, reflect.TypeOf(target)); err != nil {
		return err
	}
	config := fixedConfig()
	config.CaseSensitive = true
	config.DisallowUnknownFields = true
	if err := config.Froze().Unmarshal(value.raw, target); err != nil {
		return err
	}
	return validator.missing
}

// Valid 判断输入是否为合法 JSON。
func Valid(data []byte) bool {
	return fixedConfig().Froze().Valid(data)
}

type canonicalSizeError struct{ maxBytes int }

func (err canonicalSizeError) Error() string {
	return fmt.Sprintf("canonical JSON exceeds %d bytes", err.maxBytes)
}

// IsCanonicalSizeLimit 区分编码上限与编码本身不合法。
func IsCanonicalSizeLimit(err error) bool {
	var limit canonicalSizeError
	return errors.As(err, &limit)
}

func requireJSONEOF(decoder *json.Decoder) error {
	var trailing any
	err := decoder.Decode(&trailing)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("canonical JSON has invalid trailing data: %w", err)
	}
	return errors.New("canonical JSON contains trailing JSON values")
}

func validateJSONBytes(data []byte, maxBytes int) error {
	if len(data) == 0 {
		return errors.New("canonical JSON is required")
	}
	if maxBytes <= 0 {
		return errors.New("canonical JSON size limit must be positive")
	}
	if len(data) > maxBytes {
		return canonicalSizeError{maxBytes: maxBytes}
	}
	if !Valid(data) {
		return errors.New("canonical JSON is invalid")
	}
	return nil
}

// fixedConfig 每次从固定值构造配置，不读取可被第三方替换的包级变量。
func fixedConfig() sonic.Config {
	return sonic.Config{EscapeHTML: true, SortMapKeys: true, CompactMarshaler: true, CopyString: true, ValidateString: true}
}
