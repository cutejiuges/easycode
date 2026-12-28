package tool

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/secret"
)

const (
	maxMCPDefinition = 16 << 10
	maxMCPArguments  = 64 << 10
	safeMCPInteger   = 1<<53 - 1
)

var errMCPSchema = errors.New("unsupported MCP schema")
var errMCPArguments = errors.New("invalid MCP arguments")

// 指针区分缺省、空集合和显式零。约束树经归一化后只读，原生声明与本地校验共用。
type mcpSchema struct {
	Type        string                 `json:"type"`
	Dialect     *string                `json:"$schema,omitempty"`
	Title       *string                `json:"title,omitempty"`
	Description *string                `json:"description,omitempty"`
	Properties  *map[string]*mcpSchema `json:"properties,omitempty"`
	Required    *[]string              `json:"required,omitempty"`
	Additional  *bool                  `json:"additionalProperties,omitempty"`
	Items       *mcpSchema             `json:"items,omitempty"`
	Enum        *[]string              `json:"enum,omitempty"`
	MinLength   *int64                 `json:"minLength,omitempty"`
	MaxLength   *int64                 `json:"maxLength,omitempty"`
	Minimum     *int64                 `json:"minimum,omitempty"`
	Maximum     *int64                 `json:"maximum,omitempty"`
	MinItems    *int64                 `json:"minItems,omitempty"`
	MaxItems    *int64                 `json:"maxItems,omitempty"`
}

type mcpConstraint struct {
	root             *mcpSchema
	canonical        codec.CanonicalJSON
	strict, narrowed bool
}

func parseConstraint(data []byte, input bool) (mcpConstraint, error) {
	var root mcpSchema
	if codec.ValidateBoundedJSON(data, maxMCPDefinition, 20, true) != nil || codec.UnmarshalRecord(data, &root) != nil || root.Type != "object" {
		return mcpConstraint{}, errMCPSchema
	}
	c := mcpConstraint{root: &root, strict: true}
	remaining := 128
	if !c.normalize(&root, 1, &remaining, input) {
		return mcpConstraint{}, errMCPSchema
	}
	raw, err := codec.MarshalCanonical(root, maxMCPDefinition)
	if err != nil || secret.SensitiveText(string(raw.Bytes())) {
		return mcpConstraint{}, errMCPSchema
	}
	c.canonical = raw
	return c, nil
}

func inRange(n int64, low, high *int64) bool {
	return (low == nil || *low <= n) && (high == nil || n <= *high)
}

func (c *mcpConstraint) normalize(s *mcpSchema, depth int, remaining *int, input bool) bool {
	if depth > 8 || s.Dialect != nil && (depth != 1 || *s.Dialect != "https://json-schema.org/draft/2020-12/schema") {
		return false
	}
	s.Dialect = nil
	if s.Type != "object" && (s.Properties != nil || s.Required != nil || s.Additional != nil) || s.Type != "array" && s.Items != nil || s.Type != "string" && s.Enum != nil {
		return false
	}
	for _, b := range []struct {
		kind      string
		low, high *int64
		floor     int64
	}{{"integer", s.Minimum, s.Maximum, -safeMCPInteger}, {"string", s.MinLength, s.MaxLength, 0}, {"array", s.MinItems, s.MaxItems, 0}} {
		if b.low == nil && b.high == nil {
			continue
		}
		c.strict = false
		if s.Type != b.kind || b.low != nil && (*b.low < b.floor || *b.low > safeMCPInteger) || b.high != nil && (*b.high < b.floor || *b.high > safeMCPInteger) || b.low != nil && b.high != nil && *b.low > *b.high {
			return false
		}
	}
	switch s.Type {
	case "object":
		if s.Additional != nil && *s.Additional {
			return false
		}
		if s.Additional == nil && input {
			s.Additional = new(bool)
			c.narrowed = true
		}
		if s.Properties == nil {
			s.Properties = &map[string]*mcpSchema{}
		}
		if s.Required == nil {
			s.Required = &[]string{}
		}
		props, required := *s.Properties, *s.Required
		*remaining -= len(props)
		if *remaining < 0 {
			return false
		}
		slices.Sort(required)
		for i, k := range required {
			if props[k] == nil || i > 0 && k == required[i-1] {
				return false
			}
		}
		if len(required) != len(props) {
			c.strict = false
		}
		for _, sub := range props {
			if !c.normalize(sub, depth+1, remaining, input) {
				return false
			}
		}
	case "array":
		return s.Items != nil && c.normalize(s.Items, depth+1, remaining, input)
	case "string":
		if s.Enum != nil {
			options := *s.Enum
			if len(options) == 0 || len(options) > 64 {
				return false
			}
			seen := make(map[string]bool)
			for _, sval := range options {
				if seen[sval] || !inRange(int64(utf8.RuneCountInString(sval)), s.MinLength, s.MaxLength) {
					return false
				}
				seen[sval] = true
			}
		}
	case "integer", "boolean":
	default:
		return false
	}
	return true
}

func (s *mcpSchema) accepts(data []byte) bool {
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return false
	}
	switch s.Type {
	case "object":
		fields, err := codec.ObjectMembers(data)
		if err != nil {
			return false
		}
		for _, k := range *s.Required {
			if fields[k] == nil {
				return false
			}
		}
		for name, value := range fields {
			child := (*s.Properties)[name]
			if child == nil {
				if s.Additional != nil {
					return false
				}
				continue
			}
			if !child.accepts(value) {
				return false
			}
		}
		return true
	case "array":
		var items []json.RawMessage
		if data[0] != '[' || codec.Unmarshal(data, &items) != nil || !inRange(int64(len(items)), s.MinItems, s.MaxItems) {
			return false
		}
		for _, item := range items {
			if !s.Items.accepts(item) {
				return false
			}
		}
		return true
	case "integer":
		n, e := strconv.ParseInt(string(data), 10, 64)
		return e == nil && n >= -safeMCPInteger && n <= safeMCPInteger && inRange(n, s.Minimum, s.Maximum)
	case "boolean":
		return string(data) == "true" || string(data) == "false"
	case "string":
		var value string
		return data[0] == '"' && codec.Unmarshal(data, &value) == nil && inRange(int64(utf8.RuneCountInString(value)), s.MinLength, s.MaxLength) && (s.Enum == nil || slices.Contains(*s.Enum, value))
	}
	return false
}

func (c mcpConstraint) arguments(raw []byte) (codec.CanonicalJSON, error) {
	if c.root == nil || codec.ValidateBoundedValues(raw, maxMCPArguments, 8, 4096) != nil {
		return codec.CanonicalJSON{}, errMCPArguments
	}
	normalized, e := codec.CanonicalizeJSON(raw, maxMCPArguments)
	if e != nil || !c.root.accepts(normalized.Bytes()) || secret.SensitiveText(string(normalized.Bytes())) {
		return codec.CanonicalJSON{}, errMCPArguments
	}
	return normalized, nil
}
