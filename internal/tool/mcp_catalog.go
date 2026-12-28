package tool

import (
	"cmp"
	"errors"
	"slices"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// WithMCP 从已核验的完整内置集合一次性生成双方后缀。计划模式没有动态目录。
func (snapshot CatalogSnapshot) WithMCP(bindings []MCPBinding) (CatalogSnapshot, error) {
	if snapshot.ValidateForWorkMode(domain.WorkModeDefault) != nil || len(bindings) > 64 {
		return CatalogSnapshot{}, errMCPBinding
	}
	if len(bindings) == 0 && len(snapshot.data.dynamic) == 0 {
		return snapshot, nil
	}
	owned := slices.Clone(bindings)
	slices.SortFunc(owned, func(a, b MCPBinding) int {
		left, right := a.definition.identity, b.definition.identity
		return cmp.Or(cmp.Compare(left.Server, right.Server), cmp.Compare(left.Tool, right.Tool))
	})
	facades := cloneFacades(snapshot.data.facades[:2*defaultFacadeCount])
	seen := make(map[string]bool, len(owned))
	for i, b := range owned {
		d := b.definition
		name := d.identity.ModelName()
		if seen[name] || b.dispatcher == nil || !b.identity.Valid() || !d.digest.Valid() {
			return CatalogSnapshot{}, errMCPBinding
		}
		seen[name] = true
		for _, family := range []domain.ProviderFamily{domain.ProviderAnthropic, domain.ProviderOpenAI} {
			facades = append(facades, d.facade(family, &owned[i]))
		}
	}
	data, e := assembleCatalog(facades, domain.WorkModeDefault, defaultFacadeCount+len(owned))
	if e != nil {
		return CatalogSnapshot{}, e
	}
	data.data.dynamic = owned
	for family, view := range data.data.views {
		if len(owned) == 0 {
			continue
		}
		view.builtin = snapshot.data.views[family].BuiltinDefinitions()
		view.dynamic, e = encodeFacades(view.facades[defaultFacadeCount:])
		if e != nil || view.dynamic.Len() > 256<<10 {
			return CatalogSnapshot{}, errors.New("MCP catalog exceeds limit")
		}
		data.data.views[family] = view
	}
	return data, nil
}

func (v FacadeView) BuiltinDefinitions() codec.CanonicalJSON {
	if v.builtin.Len() == 0 {
		return v.canonical
	}
	return v.builtin
}
func (v FacadeView) MCPDefinitions() codec.CanonicalJSON { return v.dynamic }
func (v FacadeView) MCPBytes() int                       { return v.dynamic.Len() }
func (v FacadeView) MCPFingerprint() string {
	if v.dynamic.Len() == 0 {
		return ""
	}
	return string(NewContentDigest(v.dynamic.Bytes()))
}

func (s CatalogSnapshot) MCPBindings() []MCPBinding {
	if s.data == nil {
		return nil
	}
	return slices.Clone(s.data.dynamic)
}

func (s CatalogSnapshot) MCPFor(input MCPInput) (MCPBinding, bool) {
	if s.data != nil && input.Validate() == nil {
		for _, b := range s.data.dynamic {
			if b.identity == input.Binding() && b.definition.digest == input.Definition().digest {
				return b, true
			}
		}
	}
	return MCPBinding{}, false
}

func (b MCPBinding) decode(id ProviderCallID, args []byte) (ReadyCall, error) {
	input, err := newMCPInput(b.definition, b.identity, args)
	if err != nil {
		return ReadyCall{}, err
	}
	return NewMCPReadyCall(id, input)
}

func (d MCPDefinition) facade(family domain.ProviderFamily, binding *MCPBinding) Facade {
	name := d.identity.ModelName()
	mode := ServerSchemaNotApplicable
	if family == domain.ProviderOpenAI {
		mode = ServerSchemaBestEffort
		if d.input.strict {
			mode = ServerSchemaStrict
		}
	}
	return Facade{id: FacadeID(string(family) + ":" + name), name: name, family: family, description: d.description, capability: CapabilityMCP, wireKind: WireStructured, schema: d.input.canonical, serverSchema: mode, dynamic: binding}
}

// DeclarationBytes 使用正式目录编码计算单项贡献，包含条目之间的一个分隔符。
func (d MCPDefinition) DeclarationBytes(family domain.ProviderFamily) int {
	row, err := encodeFacades([]Facade{d.facade(family, nil)})
	if err != nil {
		return 0
	}
	return row.Len() - len(`{"facades":[]}`) + 1
}

// MCPEnvelopeBytes 是非空后缀中除条目贡献外的固定开销。
const MCPEnvelopeBytes = len(`{"facades":[]}`) - 1
