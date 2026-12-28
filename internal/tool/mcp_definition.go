package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode"

	"easycode/internal/codec"
	"easycode/internal/secret"
)

const CapabilityMCP CapabilityID = "mcp.call"

var errMCPDefinition = errors.New("invalid MCP definition")
var errMCPBinding = errors.New("invalid MCP binding")

// MCPIdentity 是服务公开的原名与本地来源，不能由模型名逆向推导。
type MCPIdentity struct {
	Source string `json:"source"`
	Server string `json:"server"`
	Tool   string `json:"tool"`
}

func (v MCPIdentity) Valid() bool {
	const digits = "0123456789"
	const letters = "abcdefghijklmnopqrstuvwxyz"
	return (v.Source == "user" || v.Source == "project") && len(v.Server) > 0 && len(v.Server) <= 32 && strings.Trim(v.Server, "-") == v.Server &&
		!strings.Contains(v.Server, "--") && strings.Trim(v.Server, letters+digits+"-") == "" && len(v.Tool) > 0 && len(v.Tool) <= 128 &&
		strings.Trim(v.Tool, letters+"ABCDEFGHIJKLMNOPQRSTUVWXYZ"+digits+"-_.") == "" && !secret.SensitiveText(v.Server) && !secret.SensitiveText(v.Tool)
}

func (v MCPIdentity) ModelName() string {
	name := "mcp__" + v.Server + "__" + v.Tool
	if len(name) <= 64 && !strings.Contains(name, ".") {
		return name
	}
	pair, _ := codec.MarshalStable([2]string{v.Server, v.Tool})
	return strings.ReplaceAll(name[:min(46, len(name))], ".", "_") + "__" + string(NewContentDigest(pair))[:16]
}

type MCPDefinition struct {
	identity          MCPIdentity
	description       string
	descriptionDigest ContentDigest
	input, output     mcpConstraint
	digest            ContentDigest
}

func (d MCPDefinition) Identity() MCPIdentity { return d.identity }
func (d MCPDefinition) Description() string   { return d.description }
func (d MCPDefinition) Digest() ContentDigest { return d.digest }
func (d MCPDefinition) Narrowed() bool        { return d.input.narrowed }
func (d MCPDefinition) InputSchema() []byte   { return d.input.canonical.Bytes() }
func (d MCPDefinition) OutputSchema() []byte  { return d.output.canonical.Bytes() }

func (d MCPDefinition) fingerprint() ContentDigest {
	b, _ := codec.MarshalStable(struct {
		Identity    MCPIdentity     `json:"identity"`
		Description ContentDigest   `json:"description_digest"`
		Input       json.RawMessage `json:"input"`
		Output      json.RawMessage `json:"output,omitempty"`
	}{d.identity, d.descriptionDigest, d.InputSchema(), d.OutputSchema()})
	return NewContentDigest(b)
}

// ParseMCPDefinition 只认显式支持的同步工具。说明是可披露的元数据，不能改变权限。
func ParseMCPDefinition(source, server string, raw []byte) (MCPDefinition, error) {
	var item struct {
		Name        string          `json:"name"`
		Description json.RawMessage `json:"description"`
		Input       json.RawMessage `json:"inputSchema"`
		Output      json.RawMessage `json:"outputSchema"`
		Execution   json.RawMessage `json:"execution"`
	}
	if codec.ValidateBoundedValues(raw, maxMCPDefinition, 24, 4096) != nil || codec.UnmarshalExactFields(raw, &item) != nil {
		return MCPDefinition{}, errMCPDefinition
	}
	d := MCPDefinition{identity: MCPIdentity{source, server, item.Name}}
	if !d.identity.Valid() {
		return MCPDefinition{}, errMCPDefinition
	}
	if item.Execution != nil {
		var policy struct {
			Task string `json:"taskSupport,omitempty"`
		}
		if codec.UnmarshalRecord(item.Execution, &policy) != nil || policy.Task != "" && policy.Task != "optional" && policy.Task != "forbidden" {
			return d, errMCPDefinition
		}
	}
	if item.Description == nil {
		d.description = "Call " + item.Name + " on " + server + "."
	} else if item.Description[0] != '"' || codec.Unmarshal(item.Description, &d.description) != nil || strings.TrimSpace(d.description) == "" || len(d.description) > 2048 ||
		strings.IndexFunc(d.description, func(r rune) bool { return unicode.Is(unicode.Cf, r) || unicode.IsControl(r) && r != '\n' && r != '\t' }) >= 0 || secret.SensitiveText(d.description) {
		return MCPDefinition{}, errMCPDefinition
	}
	d.descriptionDigest = NewContentDigest([]byte(d.description))
	var err error
	d.input, err = parseConstraint(item.Input, true)
	if err != nil {
		return d, err
	}
	if item.Output != nil {
		d.output, err = parseConstraint(item.Output, false)
		if err != nil {
			return d, err
		}
	}
	d.digest = d.fingerprint()
	return d, nil
}

type MCPProgress struct{ Value, Total float64 }
type MCPFailure string

const (
	MCPUnavailable MCPFailure = "mcp_unavailable"
	MCPChanged     MCPFailure = "mcp_definition_changed"
	MCPBeforeSend  MCPFailure = "mcp_cancelled_before_send"
	MCPRPCError    MCPFailure = "mcp_rpc_error"
	MCPUncertain   MCPFailure = "outcome_uncertain"
)

type MCPReply struct {
	Failure    MCPFailure
	content    []json.RawMessage
	structured json.RawMessage
	failed     bool
}

// MCPDispatcher 只绑定一次共享的实际对象。连接所有权、网络与进程均留在宿主。
type MCPDispatcher interface {
	Recheck(context.Context) error
	Invalidated() <-chan struct{}
	Call(context.Context, MCPInput, func(MCPProgress)) MCPReply
}

type MCPBinding struct {
	definition MCPDefinition
	identity   ContentDigest
	dispatcher MCPDispatcher
}

func NewMCPBinding(d MCPDefinition, id ContentDigest, dispatcher MCPDispatcher) (MCPBinding, error) {
	if !id.Valid() || dispatcher == nil || d.description == "" || !d.digest.Valid() || d.digest != d.fingerprint() {
		return MCPBinding{}, errMCPBinding
	}
	return MCPBinding{definition: d, identity: id, dispatcher: dispatcher}, nil
}
func (b MCPBinding) Definition() MCPDefinition { return b.definition }
func (b MCPBinding) Digest() ContentDigest     { return b.identity }
func (b MCPBinding) Dispatcher() MCPDispatcher { return b.dispatcher }

type MCPInput struct {
	data *mcpInputData
}

type mcpInputData struct {
	definition MCPDefinition
	binding    ContentDigest
	arguments  codec.CanonicalJSON
}

func newMCPInput(d MCPDefinition, id ContentDigest, raw []byte) (MCPInput, error) {
	args, err := d.input.arguments(raw)
	if err != nil {
		return MCPInput{}, err
	}
	return MCPInput{data: &mcpInputData{definition: d, binding: id, arguments: args}}, nil
}

func (in MCPInput) Validate() error {
	if in.data == nil || !in.data.binding.Valid() || !in.data.definition.digest.Valid() || in.data.arguments.Len() == 0 {
		return errMCPArguments
	}
	return nil
}

func (in MCPInput) Definition() MCPDefinition {
	if in.data == nil {
		return MCPDefinition{}
	}
	return in.data.definition
}
func (in MCPInput) Binding() ContentDigest {
	if in.data == nil {
		return ""
	}
	return in.data.binding
}
func (in MCPInput) Arguments() []byte {
	if in.data == nil {
		return nil
	}
	return in.data.arguments.Bytes()
}

func NewMCPReadyCall(id ProviderCallID, input MCPInput) (ReadyCall, error) {
	return newReadyCall(ReadyCall{providerCallID: id, capability: CapabilityMCP, wireKind: WireStructured, mcp: input})
}

func (call ReadyCall) MCPInput() MCPInput { return call.mcp }

type MCPInvocation struct {
	id    InvocationID
	call  ProviderCallID
	input MCPInput
}

func (v MCPInvocation) InvocationID() InvocationID     { return v.id }
func (v MCPInvocation) ProviderCallID() ProviderCallID { return v.call }
func (v MCPInvocation) Input() MCPInput                { return v.input }
func (v MCPInvocation) Validate() error {
	if !v.id.Valid() || !v.call.Valid() {
		return errMCPArguments
	}
	return v.input.Validate()
}
func (v Invocation) MCP() (MCPInvocation, bool) { return v.mcp, v.capability == CapabilityMCP }
