package tool

import (
	"errors"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// ServerSchemaMode 区分 function 的服务端约束，不影响本地严格解码。
type ServerSchemaMode string

const (
	ServerSchemaNotApplicable ServerSchemaMode = "not_applicable"
	ServerSchemaStrict        ServerSchemaMode = "strict"
	ServerSchemaBestEffort    ServerSchemaMode = "best_effort"
)

func (v ServerSchemaMode) Valid() bool {
	return v == ServerSchemaNotApplicable || v == ServerSchemaStrict || v == ServerSchemaBestEffort
}

func (facade Facade) ServerSchemaMode() ServerSchemaMode { return facade.serverSchema }

func serverSchemaMode(family domain.ProviderFamily, wire ProviderWireKind, capability CapabilityID) ServerSchemaMode {
	if family != domain.ProviderOpenAI || wire != WireStructured {
		return ServerSchemaNotApplicable
	}
	switch capability {
	case CapabilityWrite, CapabilityQuestion, CapabilityAgent:
		return ServerSchemaStrict
	case CapabilityRead, CapabilityGlob, CapabilityGrep, CapabilitySkill, CapabilityReadArtifact, CapabilityTaskProgress, CapabilityExec:
		return ServerSchemaBestEffort
	default:
		return ServerSchemaNotApplicable
	}
}

// 声明冻结时核对当前工具使用的对象、数组和标量，避免生成配置和本地可选字段相互冲突。
type parameterShape struct {
	Type       string                    `json:"type"`
	Additional *bool                     `json:"additionalProperties"`
	Properties map[string]parameterShape `json:"properties"`
	Required   []string                  `json:"required"`
	Items      *parameterShape           `json:"items"`
}

func (p parameterShape) check() (bool, error) {
	invalid := errors.New("invalid tool parameter schema")
	switch p.Type {
	case "array":
		if p.Items == nil {
			return false, invalid
		}
		return p.Items.check()
	case "object":
		if p.Additional == nil || *p.Additional || p.Properties == nil {
			return false, invalid
		}
		seen := make(map[string]bool, len(p.Required))
		for _, name := range p.Required {
			if _, ok := p.Properties[name]; !ok || seen[name] {
				return false, invalid
			}
			seen[name] = true
		}
		optional := len(seen) != len(p.Properties)
		for _, child := range p.Properties {
			value, err := child.check()
			if err != nil {
				return false, err
			}
			optional = optional || value
		}
		return optional, nil
	case "integer", "boolean", "string":
		return false, nil
	default:
		return false, invalid
	}
}

func (facade Facade) checkParameters() error {
	if err := facade.schema.Validate(maxCatalogBytes); err != nil {
		return err
	}
	var root parameterShape
	if codec.Unmarshal(facade.schema.Bytes(), &root) != nil || root.Type != "object" {
		return errors.New("invalid tool parameters")
	}
	optional, err := root.check()
	if err != nil {
		return err
	}
	if facade.serverSchema != ServerSchemaNotApplicable && (facade.serverSchema == ServerSchemaBestEffort) != optional {
		return errors.New("function schema strict mode conflicts with parameters")
	}
	return nil
}
