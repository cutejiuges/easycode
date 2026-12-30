package tool

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

const (
	defaultFacadeCount = 11
	planFacadeCount    = 7

	maxCatalogBytes = 1 << 20

	FacadeAnthropicRead  FacadeID = "anthropic:Read"
	FacadeOpenAIRead     FacadeID = "openai:Read"
	FacadeAnthropicGlob  FacadeID = "anthropic:Glob"
	FacadeOpenAIGlob     FacadeID = "openai:Glob"
	FacadeAnthropicGrep  FacadeID = "anthropic:Grep"
	FacadeOpenAIGrep     FacadeID = "openai:Grep"
	FacadeAnthropicEdit  FacadeID = "anthropic:Edit"
	FacadeOpenAIPatch    FacadeID = "openai:apply_patch"
	FacadeAnthropicWrite FacadeID = "anthropic:Write"
	FacadeOpenAIWrite    FacadeID = "openai:Write"
	FacadeAnthropicBash  FacadeID = "anthropic:Bash"
	FacadeOpenAIExec     FacadeID = "openai:exec_command"
)

// FacadeID 唯一标识某个 Provider family 的模型可见 facade。
type FacadeID string

// Facade 是 Provider 请求编译所需的不可变视图。
type Facade struct {
	dynamic      *MCPBinding
	id           FacadeID
	family       domain.ProviderFamily
	name         string
	description  string
	capability   CapabilityID
	wireKind     ProviderWireKind
	schema       codec.CanonicalJSON
	format       FreeformFormat
	serverSchema ServerSchemaMode
}

// FreeformFormat 保存OpenAI custom tool的确定性grammar定义。
type FreeformFormat struct{ kind, syntax, definition string }

func (format FreeformFormat) Type() string       { return format.kind }
func (format FreeformFormat) Syntax() string     { return format.syntax }
func (format FreeformFormat) Definition() string { return format.definition }
func (format FreeformFormat) zero() bool {
	return format.kind == "" && format.syntax == "" && format.definition == ""
}

func (facade Facade) ID() FacadeID                   { return facade.id }
func (facade Facade) Family() domain.ProviderFamily  { return facade.family }
func (facade Facade) Name() string                   { return facade.name }
func (facade Facade) Description() string            { return facade.description }
func (facade Facade) Capability() CapabilityID       { return facade.capability }
func (facade Facade) WireKind() ProviderWireKind     { return facade.wireKind }
func (facade Facade) InputSchema() []byte            { return facade.schema.Bytes() }
func (facade Facade) FreeformFormat() FreeformFormat { return facade.format }

// MatchesInvocation 使用真实来源核对入口，创建和普通写入不能互换。
func (facade Facade) MatchesInvocation(inv Invocation) bool {
	if facade.WireKind() != inv.WireKind() {
		return false
	}
	if m, ok := inv.MCP(); ok {
		return facade.dynamic != nil && facade.dynamic.identity == m.input.Binding() && facade.dynamic.definition.digest == m.input.Definition().digest
	}
	if w, ok := inv.Write(); ok && w.Input().CreateOnly() {
		return w.Input().Source() == facade.ID()
	}
	return facade.Capability() == inv.Capability()
}

func (facade Facade) clone() Facade {
	facade.schema = facade.schema.Clone()
	return facade
}

func (facade Facade) validate() error {
	if !facade.family.Valid() || facade.name == "" || facade.description == "" || !facade.capability.Valid() || !facade.wireKind.Valid() || !facade.serverSchema.Valid() {
		return errors.New("invalid tool facade")
	}
	if facade.family != domain.ProviderOpenAI || facade.wireKind != WireStructured {
		if facade.serverSchema != ServerSchemaNotApplicable {
			return errors.New("inapplicable server schema mode")
		}
	} else if facade.serverSchema == ServerSchemaNotApplicable || facade.serverSchema != serverSchemaMode(facade.family, facade.wireKind, facade.capability) {
		return errors.New("function server schema mode is required")
	}
	wantName, wantID := facadeIdentity(facade.family, facade.capability)
	if facade.name != wantName || facade.id != wantID || facade.wireKind != facadeWireKind(facade.family, facade.capability) {
		return errors.New("tool facade identity does not match capability")
	}
	switch facade.wireKind {
	case WireStructured:
		if !facade.format.zero() || facade.schema.Len() == 0 {
			return errors.New("structured tool facade definition is invalid")
		}
		return facade.checkParameters()
	case WireCustomFreeform:
		if facade.schema.Len() != 0 || facade.format.kind != "grammar" || facade.format.syntax != "lark" || facade.format.definition == "" || len(facade.format.definition) > maxCatalogBytes {
			return errors.New("custom tool facade definition is invalid")
		}
		return nil
	default:
		return errors.New("tool facade wire kind is invalid")
	}
}

func facadeIdentity(family domain.ProviderFamily, capability CapabilityID) (string, FacadeID) {
	prefix := "openai:"
	if family == domain.ProviderAnthropic {
		prefix = "anthropic:"
	}
	switch capability {
	case CapabilityAgent:
		if family == domain.ProviderAnthropic {
			return "Agent", FacadeID(prefix + "Agent")
		}
		return "run_agent", FacadeID(prefix + "run_agent")
	case CapabilityTaskProgress:
		if family == domain.ProviderAnthropic {
			return "TodoWrite", FacadeID(prefix + "TodoWrite")
		}
		return "update_plan", FacadeID(prefix + "update_plan")
	case CapabilityQuestion:
		if family == domain.ProviderAnthropic {
			return "AskUserQuestion", FacadeID(prefix + "AskUserQuestion")
		}
		return "request_user_input", FacadeID(prefix + "request_user_input")
	case CapabilitySkill:
		return "Skill", FacadeID(prefix + "Skill")
	case CapabilityReadArtifact:
		return "ReadArtifact", FacadeID(prefix + "ReadArtifact")
	case CapabilityExec:
		if family == domain.ProviderAnthropic {
			return "Bash", FacadeAnthropicBash
		}
		return "exec_command", FacadeOpenAIExec
	case CapabilityRead:
		return "Read", FacadeID(prefix + "Read")
	case CapabilityGlob:
		return "Glob", FacadeID(prefix + "Glob")
	case CapabilityGrep:
		return "Grep", FacadeID(prefix + "Grep")
	case CapabilityWrite:
		return "Write", FacadeID(prefix + "Write")
	case CapabilityPatch:
		if family == domain.ProviderAnthropic {
			return "Edit", FacadeAnthropicEdit
		}
		return "apply_patch", FacadeOpenAIPatch
	default:
		return "", ""
	}
}

// FacadeView 是单个 Provider family 的稳定 facade 快照。
type FacadeView struct {
	builtin, dynamic codec.CanonicalJSON
	family           domain.ProviderFamily
	facades          []Facade
	byName           map[string]int
	canonical        codec.CanonicalJSON
	fingerprint      string
}

func (view FacadeView) Family() domain.ProviderFamily { return view.family }
func (view FacadeView) Facades() []Facade             { return cloneFacades(view.facades) }
func (view FacadeView) CanonicalJSON() []byte         { return view.canonical.Bytes() }
func (view FacadeView) Fingerprint() string           { return view.fingerprint }

// CatalogSnapshot 保存由完整已注册定义派生的确定性声明目录。
type CatalogSnapshot struct {
	data *catalogData
}

// catalogData 在严格构造后发布，其内容不会被修改。
type catalogData struct {
	role        domain.AgentRole
	dynamic     []MCPBinding
	views       map[domain.ProviderFamily]FacadeView
	facades     []Facade
	canonical   codec.CanonicalJSON
	fingerprint string
	mode        domain.WorkMode
}

type stringSchemaProperty struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

type integerSchemaProperty struct {
	Type        string `json:"type"`
	Description string `json:"description"`
	Minimum     int    `json:"minimum"`
	Maximum     int    `json:"maximum,omitempty"`
}

type booleanSchemaProperty struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

type enumSchemaProperty struct {
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Enum        []string `json:"enum"`
}

type readInputSchema struct {
	Type                 string                    `json:"type"`
	Properties           readInputSchemaProperties `json:"properties"`
	Required             []string                  `json:"required"`
	AdditionalProperties bool                      `json:"additionalProperties"`
}

type readInputSchemaProperties struct {
	FilePath stringSchemaProperty  `json:"file_path"`
	Offset   integerSchemaProperty `json:"offset"`
	Limit    integerSchemaProperty `json:"limit"`
}

type globInputSchema struct {
	Type                 string                    `json:"type"`
	Properties           globInputSchemaProperties `json:"properties"`
	Required             []string                  `json:"required"`
	AdditionalProperties bool                      `json:"additionalProperties"`
}

type globInputSchemaProperties struct {
	Pattern stringSchemaProperty  `json:"pattern"`
	Path    stringSchemaProperty  `json:"path"`
	Limit   integerSchemaProperty `json:"limit"`
}

type grepInputSchema struct {
	Type                 string                    `json:"type"`
	Properties           grepInputSchemaProperties `json:"properties"`
	Required             []string                  `json:"required"`
	AdditionalProperties bool                      `json:"additionalProperties"`
}

type grepInputSchemaProperties struct {
	Pattern         stringSchemaProperty  `json:"pattern"`
	Path            stringSchemaProperty  `json:"path"`
	Glob            stringSchemaProperty  `json:"glob"`
	OutputMode      enumSchemaProperty    `json:"output_mode"`
	CaseInsensitive booleanSchemaProperty `json:"case_insensitive"`
	BeforeContext   integerSchemaProperty `json:"before_context"`
	AfterContext    integerSchemaProperty `json:"after_context"`
	Limit           integerSchemaProperty `json:"limit"`
}

type editInputSchema struct {
	Type                 string                    `json:"type"`
	Properties           editInputSchemaProperties `json:"properties"`
	Required             []string                  `json:"required"`
	AdditionalProperties bool                      `json:"additionalProperties"`
}

type editInputSchemaProperties struct {
	FilePath   stringSchemaProperty  `json:"file_path"`
	OldString  stringSchemaProperty  `json:"old_string"`
	NewString  stringSchemaProperty  `json:"new_string"`
	ReplaceAll booleanSchemaProperty `json:"replace_all"`
}

type facadeCanonical struct {
	ServerSchemaMode ServerSchemaMode         `json:"server_schema_mode"`
	ID               FacadeID                 `json:"id"`
	Family           domain.ProviderFamily    `json:"family"`
	Name             string                   `json:"name"`
	Description      string                   `json:"description"`
	Capability       CapabilityID             `json:"capability"`
	WireKind         ProviderWireKind         `json:"wire_kind"`
	InputSchema      json.RawMessage          `json:"input_schema,omitempty"`
	Format           *freeformFormatCanonical `json:"format,omitempty"`
}

type freeformFormatCanonical struct {
	Type       string `json:"type"`
	Syntax     string `json:"syntax"`
	Definition string `json:"definition"`
}

type catalogCanonical struct {
	Facades []facadeCanonical `json:"facades"`
}

func catalogCapabilities() [defaultFacadeCount]CapabilityID {
	return [defaultFacadeCount]CapabilityID{
		CapabilityRead, CapabilityGlob, CapabilityGrep, CapabilityPatch, CapabilityWrite,
		CapabilityExec, CapabilityReadArtifact, CapabilitySkill, CapabilityQuestion, CapabilityTaskProgress, CapabilityAgent,
	}
}

// WireRequirements 描述当前协议的完整工具目录使用的传输形式。
type WireRequirements struct {
	Structured, CustomFreeform, FilePatch bool
}

// CatalogWireRequirements 沿用只读证据的映射，启动前不构造执行器或工具定义。
func CatalogWireRequirements(family domain.ProviderFamily) WireRequirements {
	var required WireRequirements
	for _, capability := range catalogCapabilities() {
		switch facadeWireKind(family, capability) {
		case WireStructured:
			required.Structured = true
		case WireCustomFreeform:
			required.CustomFreeform = true
		}
		if capability == CapabilityPatch {
			required.FilePatch = true
		}
	}
	return required
}

// FacadeCapability 用同一套声明识别持久化的原生调用，无需装配工具执行器。
func FacadeCapability(family domain.ProviderFamily, name string) (CapabilityID, bool) {
	if !family.Valid() || name == "" {
		return "", false
	}
	for _, capability := range catalogCapabilities() {
		expected, _ := facadeIdentity(family, capability)
		if name == expected {
			return capability, true
		}
	}
	return "", false
}

func facadeWireKind(family domain.ProviderFamily, capability CapabilityID) ProviderWireKind {
	if family == domain.ProviderOpenAI && capability == CapabilityPatch {
		return WireCustomFreeform
	}
	return WireStructured
}

func structuredFacades(capability CapabilityID, description string, schema codec.CanonicalJSON) []Facade {
	facades := make([]Facade, 0, 2)
	for _, family := range [...]domain.ProviderFamily{domain.ProviderAnthropic, domain.ProviderOpenAI} {
		name, id := facadeIdentity(family, capability)
		facades = append(facades, Facade{
			id: id, family: family, name: name, description: description,
			capability: capability, wireKind: WireStructured, schema: schema.Clone(),
		})
	}
	return facades
}

func buildPatchFacades() ([]Facade, error) {
	editSchema, err := buildEditSchema()
	if err != nil {
		return nil, err
	}
	return []Facade{
		{id: FacadeAnthropicEdit, family: domain.ProviderAnthropic, name: "Edit", description: "Replace exact text in one UTF-8 workspace file. An explicitly empty old_string with nonempty new_string and no replace_all requests creation only, with approval. Never overwrites an existing file in creation mode. Prefer Write for new files.", capability: CapabilityPatch, wireKind: WireStructured, schema: editSchema},
		{id: FacadeOpenAIPatch, family: domain.ProviderOpenAI, name: "apply_patch", description: "Send one raw LF patch without JSON. Update File requires a bare @@ and exact existing lines. Add File requires + on every line, appends LF per line and needs approval. It never overwrites. Prefer Write for a new file, especially empty files or text without a final LF.", capability: CapabilityPatch, wireKind: WireCustomFreeform, format: FreeformFormat{kind: "grammar", syntax: "lark", definition: applyPatchGrammar()}},
	}, nil
}

func buildArtifactSchema() (codec.CanonicalJSON, error) {
	type properties struct {
		ID     stringSchemaProperty  `json:"artifact_id"`
		Offset integerSchemaProperty `json:"offset"`
		Limit  integerSchemaProperty `json:"limit"`
	}
	type schema struct {
		Type       string     `json:"type"`
		Properties properties `json:"properties"`
		Required   []string   `json:"required"`
		Additional bool       `json:"additionalProperties"`
	}
	return codec.MarshalCanonical(schema{Type: "object", Properties: properties{ID: stringSchemaProperty{Type: "string", Description: "Opaque saved-output ID from a committed command result"}, Offset: integerSchemaProperty{Type: "integer", Minimum: 0, Description: "Raw byte offset; defaults to 0"}, Limit: integerSchemaProperty{Type: "integer", Minimum: 1, Maximum: ArtifactPageBytes, Description: "Maximum raw bytes; defaults to 65536"}}, Required: []string{"artifact_id"}}, maxCatalogBytes)
}

func buildWriteSchema() (codec.CanonicalJSON, error) {
	type properties struct {
		FilePath stringSchemaProperty `json:"file_path"`
		Content  stringSchemaProperty `json:"content"`
	}
	type schema struct {
		Type                 string     `json:"type"`
		Properties           properties `json:"properties"`
		Required             []string   `json:"required"`
		AdditionalProperties bool       `json:"additionalProperties"`
	}
	return codec.MarshalCanonical(schema{Type: "object", Properties: properties{FilePath: stringSchemaProperty{Type: "string", Description: "Canonical workspace-relative file path (at most 4096 bytes and 64 components)"}, Content: stringSchemaProperty{Type: "string", Description: "Exact UTF-8 file content; empty content is allowed. Input is limited to 1 MiB."}}, Required: []string{"file_path", "content"}, AdditionalProperties: false}, maxCatalogBytes)
}

func buildEditSchema() (codec.CanonicalJSON, error) {
	return codec.MarshalCanonical(editInputSchema{
		Type: "object", Properties: editInputSchemaProperties{
			FilePath:   stringSchemaProperty{Type: "string", Description: "Canonical workspace-relative UTF-8 file path without a leading ./"},
			OldString:  stringSchemaProperty{Type: "string", Description: "Exact text to replace, or an explicit empty string for creation only"},
			NewString:  stringSchemaProperty{Type: "string", Description: "Replacement text"},
			ReplaceAll: booleanSchemaProperty{Type: "boolean", Description: "Replace every exact match instead of requiring exactly one"},
		}, Required: []string{"file_path", "old_string", "new_string"}, AdditionalProperties: false,
	}, maxCatalogBytes)
}

func applyPatchGrammar() string {
	return `start: begin (update hunk+ | add add_line+) end LF?
begin: "*** Begin Patch" LF
update: "*** Update File: " path LF
add: "*** Add File: " path LF
add_line: "+" line? LF
hunk: "@@" LF hunk_line+
hunk_line: (" " | "-" | "+") line? LF
end: "*** End Patch"
path: /[^\r\n]+/
line: /[^\r\n]+/
LF: "\n"`
}

func buildReadSchema() (codec.CanonicalJSON, error) {
	return codec.MarshalCanonical(readInputSchema{
		Type: "object", Properties: readInputSchemaProperties{
			FilePath: stringSchemaProperty{Type: "string", Description: "The absolute or workspace-relative path to the file to read"},
			Offset:   integerSchemaProperty{Type: "integer", Description: "The 1-based line number to start reading from", Minimum: 1},
			Limit:    integerSchemaProperty{Type: "integer", Description: "The maximum number of lines to read", Minimum: 1, Maximum: maxReadLines},
		}, Required: []string{"file_path"}, AdditionalProperties: false,
	}, maxCatalogBytes)
}

func buildGlobSchema() (codec.CanonicalJSON, error) {
	return codec.MarshalCanonical(globInputSchema{
		Type: "object", Properties: globInputSchemaProperties{
			Pattern: stringSchemaProperty{Type: "string", Description: "Workspace-relative glob pattern; ** matches complete path segments"},
			Path:    stringSchemaProperty{Type: "string", Description: "Workspace-relative search directory. Omit or use . for the root, use src for a subdirectory"},
			Limit:   integerSchemaProperty{Type: "integer", Description: "Maximum number of matches", Minimum: 1, Maximum: maxSearchLimit},
		}, Required: []string{"pattern"}, AdditionalProperties: false,
	}, maxCatalogBytes)
}

func buildGrepSchema() (codec.CanonicalJSON, error) {
	return codec.MarshalCanonical(grepInputSchema{
		Type: "object", Properties: grepInputSchemaProperties{
			Pattern:         stringSchemaProperty{Type: "string", Description: "Line-oriented Go RE2 regular expression"},
			Path:            stringSchemaProperty{Type: "string", Description: "Workspace-relative search directory. Omit or use . for the root, use src for a subdirectory"},
			Glob:            stringSchemaProperty{Type: "string", Description: "Optional workspace-relative glob filter"},
			OutputMode:      enumSchemaProperty{Type: "string", Description: "Result shape", Enum: []string{string(GrepOutputContent), string(GrepOutputFilesWithMatches), string(GrepOutputCount)}},
			CaseInsensitive: booleanSchemaProperty{Type: "boolean", Description: "Use case-insensitive matching"},
			BeforeContext:   integerSchemaProperty{Type: "integer", Description: "Context lines before a match", Minimum: 0, Maximum: maxGrepContext},
			AfterContext:    integerSchemaProperty{Type: "integer", Description: "Context lines after a match", Minimum: 0, Maximum: maxGrepContext},
			Limit:           integerSchemaProperty{Type: "integer", Description: "Maximum number of normalized results", Minimum: 1, Maximum: maxSearchLimit},
		}, Required: []string{"pattern"}, AdditionalProperties: false,
	}, maxCatalogBytes)
}

func newCatalogSnapshot(facades []Facade, mode domain.WorkMode) (CatalogSnapshot, error) {
	return newExecutionCatalog(facades, mode, "")
}
func newExecutionCatalog(facades []Facade, mode domain.WorkMode, role domain.AgentRole) (CatalogSnapshot, error) {
	if err := mode.Validate(); err != nil {
		return CatalogSnapshot{}, err
	}
	count := defaultFacadeCount
	if role.Valid() {
		count = 4
	}
	if mode == domain.WorkModePlan {
		count = planFacadeCount
	}
	if len(facades) != 2*count {
		return CatalogSnapshot{}, errors.New("tool catalog requires a complete Provider facade set")
	}
	owned := cloneFacades(facades)
	for index := range owned {
		if err := owned[index].validate(); err != nil {
			return CatalogSnapshot{}, err
		}
		if role.Valid() && !owned[index].capability.AgentRead() {
			return CatalogSnapshot{}, errors.New("unexpected subagent capability")
		}
		if mode == domain.WorkModePlan && !PlanModeAllows(owned[index].capability) {
			return CatalogSnapshot{}, errors.New("tool catalog contains a capability unavailable in Plan mode")
		}
	}
	sortFacades(owned)
	for index := 1; index < len(owned); index++ {
		if owned[index-1].id == owned[index].id || (owned[index-1].family == owned[index].family && owned[index-1].capability == owned[index].capability) {
			return CatalogSnapshot{}, errors.New("duplicate tool facade")
		}
	}
	catalog, err := assembleCatalog(owned, mode, count)
	if err == nil {
		catalog.data.role = role
	}
	return catalog, err
}

func assembleCatalog(owned []Facade, mode domain.WorkMode, count int) (CatalogSnapshot, error) {
	canonical, err := encodeFacades(owned)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	sum := sha256.Sum256(canonical.Bytes())
	fingerprint := hex.EncodeToString(sum[:])
	views := make(map[domain.ProviderFamily]FacadeView, 2)
	for _, family := range [...]domain.ProviderFamily{domain.ProviderAnthropic, domain.ProviderOpenAI} {
		view, err := buildFacadeView(family, owned, count)
		if err != nil {
			return CatalogSnapshot{}, err
		}
		views[family] = view
	}
	return CatalogSnapshot{data: &catalogData{facades: owned, canonical: canonical, fingerprint: fingerprint, views: views, mode: mode}}, nil
}

// PlanModeAllows 供声明目录和运行时采样准入共用。
func PlanModeAllows(capability CapabilityID) bool {
	switch capability {
	case CapabilityRead, CapabilityGlob, CapabilityGrep, CapabilityReadArtifact, CapabilitySkill,
		CapabilityQuestion, CapabilityTaskProgress:
		return true
	default:
		return false
	}
}

// ForPlanMode 从完整注册快照筛选七项能力，保留现有 Provider 定义。
func (snapshot CatalogSnapshot) ForPlanMode() (CatalogSnapshot, error) {
	if err := snapshot.ValidateForWorkMode(domain.WorkModeDefault); err != nil {
		return CatalogSnapshot{}, err
	}
	facades := make([]Facade, 0, 2*planFacadeCount)
	for _, facade := range snapshot.data.facades {
		if PlanModeAllows(facade.capability) {
			facades = append(facades, facade)
		}
	}
	return newCatalogSnapshot(facades, domain.WorkModePlan)
}

func encodeFacades(facades []Facade) (codec.CanonicalJSON, error) {
	canonicalFacades := make([]facadeCanonical, len(facades))
	for index, facade := range facades {
		canonicalFacades[index] = facadeCanonical{
			ID: facade.id, Family: facade.family, Name: facade.name, Description: facade.description, ServerSchemaMode: facade.serverSchema,
			Capability: facade.capability, WireKind: facade.wireKind, InputSchema: json.RawMessage(facade.schema.Bytes()),
		}
		if !facade.format.zero() {
			canonicalFacades[index].Format = &freeformFormatCanonical{Type: facade.format.kind, Syntax: facade.format.syntax, Definition: facade.format.definition}
		}
	}
	canonical, err := codec.MarshalCanonical(catalogCanonical{Facades: canonicalFacades}, maxCatalogBytes)
	if err != nil {
		return codec.CanonicalJSON{}, fmt.Errorf("encode tool catalog: %w", err)
	}
	return canonical, nil
}

func (snapshot CatalogSnapshot) CanonicalJSON() []byte {
	if snapshot.data == nil {
		return nil
	}
	return snapshot.data.canonical.Bytes()
}

func (snapshot CatalogSnapshot) Fingerprint() string {
	if snapshot.data == nil {
		return ""
	}
	return snapshot.data.fingerprint
}

func (snapshot CatalogSnapshot) Facades() []Facade {
	if snapshot.data == nil {
		return []Facade{}
	}
	return cloneFacades(snapshot.data.facades)
}

// Clone 共享不可变目录。所有导出的切片和字节仍由 getter 独立复制。
func (snapshot CatalogSnapshot) Clone() CatalogSnapshot { return snapshot }

func buildFacadeView(family domain.ProviderFamily, facades []Facade, count int) (FacadeView, error) {
	selected := make([]Facade, 0, count)
	byName := make(map[string]int, count)
	for _, facade := range facades {
		if facade.family == family {
			byName[facade.name] = len(selected)
			selected = append(selected, facade)
		}
	}
	if len(selected) != count {
		return FacadeView{}, errors.New("tool catalog has incomplete Provider facade set")
	}
	canonical, err := encodeFacades(selected)
	if err != nil {
		return FacadeView{}, err
	}
	sum := sha256.Sum256(canonical.Bytes())
	return FacadeView{family: family, facades: selected, byName: byName, canonical: canonical, fingerprint: hex.EncodeToString(sum[:])}, nil
}

// View 返回指定 Provider family 的不可变 facade 快照。
func (snapshot CatalogSnapshot) View(family domain.ProviderFamily) (FacadeView, error) {
	if err := snapshot.Validate(); err != nil {
		return FacadeView{}, err
	}
	view, ok := snapshot.data.views[family]
	if !ok {
		return FacadeView{}, errors.New("tool catalog has incomplete Provider facade set")
	}
	return view, nil
}

func (snapshot CatalogSnapshot) advertisedFacade(family domain.ProviderFamily, name string) (Facade, error) {
	view, err := snapshot.View(family)
	if err != nil {
		return Facade{}, err
	}
	index, ok := view.byName[name]
	if !ok {
		return Facade{}, errors.New("tool facade is not advertised")
	}
	return view.facades[index], nil
}

// AdvertisesPatch 仅确认本次目录是否声明了与原生输入形态匹配的 Patch。
func (snapshot CatalogSnapshot) AdvertisesPatch(family domain.ProviderFamily, name string, wire ProviderWireKind) bool {
	selected, err := snapshot.advertisedFacade(family, name)
	return err == nil && selected.capability == CapabilityPatch && selected.wireKind == wire
}

var errFacadeWire = errors.New("tool wire does not match facade")

// IsFacadeWireMismatch 表示匹配的工具名称与实际调用类型不一致。
func IsFacadeWireMismatch(err error) bool { return errors.Is(err, errFacadeWire) }

// DecodeReadyCall 按当前 snapshot 的 facade 解码模型参数为封闭联合。
func (snapshot CatalogSnapshot) DecodeReadyCall(family domain.ProviderFamily, name string, wire ProviderWireKind, callID ProviderCallID, arguments []byte) (ReadyCall, error) {
	selected, err := snapshot.advertisedFacade(family, name)
	if err != nil {
		return ReadyCall{}, err
	}
	if selected.wireKind != wire {
		return ReadyCall{}, errFacadeWire
	}
	if !callID.Valid() {
		return ReadyCall{}, errors.New("invalid tool call ID")
	}
	if selected.dynamic != nil {
		return selected.dynamic.decode(callID, arguments)
	}
	call, err := decodeFacadeInput(selected.family, selected.capability, wire, callID, arguments)
	if err != nil && !IsCorrectable(err) {
		return ReadyCall{}, safeInputError(selected, err)
	}
	return call, err
}

// decodeFacadeInput 由目录解码及原生调用核验共用，不创建执行绑定。
func decodeFacadeInput(family domain.ProviderFamily, capability CapabilityID, wireKind ProviderWireKind, callID ProviderCallID, arguments []byte) (ReadyCall, error) {
	switch capability {
	case CapabilityAgent:
		var v AgentInput
		if wireKind != WireStructured || codec.UnmarshalBoundedRecord(arguments, &v, 64<<10, 4, 8) != nil {
			return ReadyCall{}, errors.New("invalid agent arguments")
		}
		return NewAgentReadyCall(callID, v)
	case CapabilityTaskProgress:
		profile, err := taskFacadeProfile(family)
		if err != nil || wireKind != WireStructured {
			return ReadyCall{}, errors.New("invalid task facade")
		}
		input, err := decodeTaskFacadeInput(family, profile, arguments)
		if err != nil {
			return ReadyCall{}, err
		}
		return NewTaskReadyCall(callID, input)
	case CapabilityQuestion:
		input, err := DecodeQuestionInput(arguments)
		if err != nil {
			return ReadyCall{}, err
		}
		return NewQuestionReadyCall(callID, input)
	case CapabilitySkill:
		input, err := DecodeSkillInput(arguments)
		if err != nil {
			return ReadyCall{}, err
		}
		return NewSkillReadyCall(callID, input)
	case CapabilityReadArtifact:
		input, err := DecodeReadArtifactInput(arguments)
		if err != nil {
			return ReadyCall{}, err
		}
		return NewReadArtifactReadyCall(callID, input)
	case CapabilityExec:
		input, decodeErr := DecodeExecInput(arguments)
		if decodeErr != nil {
			return ReadyCall{}, decodeErr
		}
		return NewExecReadyCall(callID, input)
	case CapabilityRead:
		input, decodeErr := DecodeReadInput(arguments)
		if decodeErr != nil {
			return ReadyCall{}, decodeErr
		}
		return NewReadReadyCall(callID, input)
	case CapabilityGlob:
		input, decodeErr := DecodeGlobInput(arguments)
		if decodeErr != nil {
			return ReadyCall{}, decodeErr
		}
		return NewGlobReadyCall(callID, input)
	case CapabilityGrep:
		input, decodeErr := DecodeGrepInput(arguments)
		if decodeErr != nil {
			return ReadyCall{}, decodeErr
		}
		return NewGrepReadyCall(callID, input)
	case CapabilityWrite:
		input, err := DecodeWriteInput(arguments)
		if err != nil {
			return ReadyCall{}, err
		}
		return NewWriteReadyCall(callID, input)
	case CapabilityPatch:
		if wireKind == WireStructured {
			return decodeEdit(callID, arguments)
		}
		return decodePatch(callID, arguments)
	default:
		return ReadyCall{}, errors.New("tool facade capability is unsupported")
	}
}

// Validate 拒绝未经目录构造器校验的零值。
func (snapshot CatalogSnapshot) Validate() error {
	if snapshot.data == nil {
		return errors.New("tool catalog snapshot is invalid")
	}
	return nil
}

// ValidateForWorkMode 校验当前声明目录与请求冻结模式匹配。
func (snapshot CatalogSnapshot) ValidateForWorkMode(mode domain.WorkMode) error {
	if err := snapshot.Validate(); err != nil {
		return err
	}
	if snapshot.data.mode != mode || snapshot.data.role != "" {
		return errors.New("tool catalog does not match work mode")
	}
	return nil
}

func (s CatalogSnapshot) AgentRole() domain.AgentRole {
	if s.data == nil {
		return ""
	}
	return s.data.role
}
func (s CatalogSnapshot) ValidateExecution(mode domain.WorkMode, role domain.AgentRole) error {
	if role == "" {
		return s.ValidateForWorkMode(mode)
	}
	if !role.Valid() || mode != domain.WorkModeDefault || role != s.AgentRole() {
		return errors.New("invalid agent tool catalog")
	}
	return nil
}
func cloneFacades(source []Facade) []Facade {
	result := make([]Facade, len(source))
	for index := range source {
		result[index] = source[index].clone()
	}
	return result
}

func sortFacades(facades []Facade) {
	sort.Slice(facades, func(left int, right int) bool {
		if facades[left].capability != facades[right].capability {
			return facades[left].capability < facades[right].capability
		}
		if facades[left].name != facades[right].name {
			return facades[left].name < facades[right].name
		}
		return facades[left].family < facades[right].family
	})
}

func buildSkillSchema() (codec.CanonicalJSON, error) {
	return codec.ParseCanonical([]byte(`{"additionalProperties":false,"properties":{"args":{"type":"string"},"resource":{"type":"string"},"skill":{"type":"string"}},"required":["skill"],"type":"object"}`), maxCatalogBytes)
}
