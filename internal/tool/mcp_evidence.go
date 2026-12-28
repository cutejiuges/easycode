package tool

import (
	"bytes"
	"encoding/json"
)

// MCPDefinitionEvidence 保存本次调用所用约束，服务说明只留下摘要。
type MCPDefinitionEvidence struct {
	Identity    MCPIdentity     `json:"identity"`
	ModelName   string          `json:"model_name"`
	Description ContentDigest   `json:"description_digest"`
	Definition  ContentDigest   `json:"definition_digest"`
	Input       json.RawMessage `json:"input_schema"`
	Output      json.RawMessage `json:"output_schema,omitempty"`
}

func (d MCPDefinition) evidence() MCPDefinitionEvidence {
	return MCPDefinitionEvidence{Identity: d.identity, ModelName: d.identity.ModelName(), Description: d.descriptionDigest, Definition: d.digest, Input: d.InputSchema(), Output: d.OutputSchema()}
}

func (e MCPDefinitionEvidence) decode() (MCPDefinition, error) {
	d := MCPDefinition{identity: e.Identity, digest: e.Definition, descriptionDigest: e.Description}
	if !d.identity.Valid() || d.identity.ModelName() != e.ModelName || !e.Description.Valid() || !e.Definition.Valid() {
		return MCPDefinition{}, errMCPDefinition
	}
	var err error
	d.input, err = parseConstraint(e.Input, true)
	if err != nil || !bytes.Equal(d.InputSchema(), e.Input) {
		return MCPDefinition{}, errMCPSchema
	}
	if e.Output != nil {
		d.output, err = parseConstraint(e.Output, false)
		if err != nil || !bytes.Equal(d.OutputSchema(), e.Output) {
			return MCPDefinition{}, errMCPSchema
		}
	}
	if d.fingerprint() != e.Definition {
		return MCPDefinition{}, errMCPDefinition
	}
	return d, nil
}

type MCPReadyEvidence struct {
	Definition MCPDefinitionEvidence `json:"definition"`
	Binding    ContentDigest         `json:"binding_digest"`
	Arguments  json.RawMessage       `json:"arguments"`
}

func (in MCPInput) Evidence() MCPReadyEvidence {
	return MCPReadyEvidence{Definition: in.Definition().evidence(), Binding: in.Binding(), Arguments: in.Arguments()}
}

func (e MCPReadyEvidence) Restore() (MCPInput, error) {
	d, err := e.Definition.decode()
	if err != nil || !e.Binding.Valid() {
		return MCPInput{}, errMCPDefinition
	}
	input, err := newMCPInput(d, e.Binding, e.Arguments)
	if err != nil || !bytes.Equal(e.Arguments, input.Arguments()) {
		return MCPInput{}, errMCPArguments
	}
	return input, nil
}

// MCPPeerEvidence 只证明未执行同伴的原生参数，不能据此构造 ready 或派发。
type MCPPeerEvidence struct {
	Definition MCPDefinitionEvidence `json:"definition"`
	Arguments  ContentDigest         `json:"arguments_digest"`
}

func (e MCPPeerEvidence) validate(name string, args []byte) error {
	d, err := e.Definition.decode()
	if err != nil || name != e.Definition.ModelName || !e.Arguments.Valid() {
		return errMCPDefinition
	}
	if args != nil {
		normalized, err := d.input.arguments(args)
		if err != nil || NewContentDigest(normalized.Bytes()) != e.Arguments {
			return errMCPArguments
		}
	}
	return nil
}

func (c RejectedCall) Equal(other RejectedCall) bool {
	a, b := c.MCP, other.MCP
	c.MCP, other.MCP = nil, nil
	if c != other {
		return false
	}
	if a == nil || b == nil {
		return a == b
	}
	return a.Arguments == b.Arguments && a.Definition.Definition == b.Definition.Definition
}

// RejectionScope 从实时冻结目录或对应位置的未执行证据取得唯一的同伴约束。
type RejectionScope struct {
	Catalog CatalogSnapshot
	Facts   []RejectedCall
}

func (s RejectionScope) peer(index uint32, name string, wire ProviderWireKind, args []byte) (*MCPPeerEvidence, error) {
	if wire != WireStructured || len(args) == 0 {
		return nil, errMCPArguments
	}
	if s.Catalog.data != nil {
		return nil, errMCPBinding
	}
	if int(index) >= len(s.Facts) {
		return nil, errMCPDefinition
	}
	e := s.Facts[index].MCP
	if e == nil || e.validate(name, args) != nil {
		return nil, errMCPArguments
	}
	return e, nil
}
