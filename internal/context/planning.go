package context

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/context/estimate"
	"easycode/internal/domain"
	"easycode/internal/tool"
)

const (
	providerProfileRevision = "provider-profile-v1"
	currentInputRevision    = "current-input-v2"
)

// SourceKind 标识当前上下文计划中的来源类型。
type SourceKind string

const (
	SourceProviderProfile     SourceKind = "provider_profile"
	SourceToolCatalog         SourceKind = "tool_catalog"
	SourceMCPCatalog          SourceKind = "mcp_catalog"
	SourceSkillCatalog        SourceKind = "skill_catalog"
	SourceProjectInstructions SourceKind = "project_instructions"
	SourceCommittedHistory    SourceKind = "committed_history"
	SourceCurrentInput        SourceKind = "current_input"
)

// SourceLifecycle 描述来源在后续计划中的更新方式。
type SourceLifecycle string

const (
	SourceLifecycleReplace SourceLifecycle = "replace"
	SourceLifecycleAppend  SourceLifecycle = "append"
)

// BudgetDecisionState 描述显式上下文预算的判定结果。
type BudgetDecisionState string

const (
	BudgetNotEnforced   BudgetDecisionState = "not_enforced"
	BudgetWithinLimit   BudgetDecisionState = "within_limit"
	BudgetOverLimit     BudgetDecisionState = "over_limit"
	BudgetIndeterminate BudgetDecisionState = "indeterminate"
)

// Budget 保存可选的显式上下文窗口及预留量。
type Budget struct {
	enabled        bool
	window         uint64
	reservedOutput uint64
	safetyMargin   uint64
}

// DisabledBudget 创建不执行硬性上限判断的预算。
func DisabledBudget() Budget { return Budget{} }

// NewBudget 创建启用的显式上下文预算。
func NewBudget(window, reservedOutput, safetyMargin uint64) (Budget, error) {
	budget := Budget{enabled: true, window: window, reservedOutput: reservedOutput, safetyMargin: safetyMargin}
	if err := budget.Validate(); err != nil {
		return Budget{}, err
	}
	return budget, nil
}

// Enabled 判断是否配置了上下文窗口。
func (budget Budget) Enabled() bool { return budget.enabled }

// Window 返回配置的完整上下文窗口。
func (budget Budget) Window() uint64 { return budget.window }

// ReservedOutput 返回输出预留 token。
func (budget Budget) ReservedOutput() uint64 { return budget.reservedOutput }

// SafetyMargin 返回安全余量 token。
func (budget Budget) SafetyMargin() uint64 { return budget.safetyMargin }

// EffectiveInputLimit 返回输入可使用的 token 上限；未启用时返回 false。
func (budget Budget) EffectiveInputLimit() (uint64, bool) {
	if !budget.enabled || budget.Validate() != nil {
		return 0, false
	}
	return budget.window - budget.reservedOutput - budget.safetyMargin, true
}

// Validate 校验预算组合且拒绝任何可能溢出的预留量。
func (budget Budget) Validate() error {
	if !budget.enabled {
		if budget.window != 0 || budget.reservedOutput != 0 || budget.safetyMargin != 0 {
			return fmt.Errorf("disabled context budget contains values")
		}
		return nil
	}
	if budget.window == 0 {
		return fmt.Errorf("context window tokens must be positive")
	}
	if budget.reservedOutput > math.MaxUint64-budget.safetyMargin {
		return fmt.Errorf("context budget reserves overflow")
	}
	if budget.reservedOutput+budget.safetyMargin >= budget.window {
		return fmt.Errorf("context budget reserves must be less than the window")
	}
	return nil
}

// ProviderProfile 保存会影响稳定上下文身份的非敏感模型信息。
type ProviderProfile struct {
	role      domain.AgentRole
	family    domain.ProviderFamily
	model     string
	inference domain.InferenceSettings
	workMode  domain.WorkMode
}

// CurrentInput 表达没有额外正文的当前采样状态。
type CurrentInput struct{ sampling bool }

// NewSamplingInput 创建仅从候选或已提交历史估算的采样标记。
func NewSamplingInput() CurrentInput { return CurrentInput{sampling: true} }

// Validate 拒绝未显式初始化的采样标记。
func (input CurrentInput) Validate() error {
	if !input.sampling {
		return fmt.Errorf("sampling input is required")
	}
	return nil
}

// NewProviderProfile 创建不包含连接凭据的 Provider profile。
func NewProviderProfile(family domain.ProviderFamily, model string) (ProviderProfile, error) {
	settings, err := domain.DefaultInferenceSettings(family)
	if err != nil {
		return ProviderProfile{}, err
	}
	profile := ProviderProfile{family: family, model: strings.TrimSpace(model), inference: settings, workMode: domain.WorkModeDefault}
	if err := profile.Validate(); err != nil {
		return ProviderProfile{}, err
	}
	return profile, nil
}

// WithInferenceSettings 将同一冻结策略组合到 profile，不包含显示来源。
func (profile ProviderProfile) WithInferenceSettings(settings domain.InferenceSettings) (ProviderProfile, error) {
	resolved, err := domain.ResolveInferenceSettings(profile.family, settings)
	if err != nil {
		return ProviderProfile{}, err
	}
	profile.inference = resolved
	return profile, profile.Validate()
}

// WithWorkMode 返回绑定当前工作方式而保留已选推理策略的快照。
func (profile ProviderProfile) WithWorkMode(mode domain.WorkMode) (ProviderProfile, error) {
	profile.workMode = mode
	return profile, profile.Validate()
}

// WorkMode 返回普通请求使用的工作方式。
func (profile ProviderProfile) WorkMode() domain.WorkMode { return profile.workMode }

func (profile ProviderProfile) canonical() (codec.CanonicalJSON, string, error) {
	identity, err := profile.inference.RequestPolicyIdentity()
	if err != nil {
		return codec.CanonicalJSON{}, "", err
	}
	instructionsDigest := ""
	if instructions := ExecutionInstructions(profile.workMode, profile.role); instructions != "" {
		instructionsDigest = domain.ContentFingerprint([]byte(instructions))
	}
	value, err := codec.MarshalCanonical(struct {
		Family             domain.ProviderFamily `json:"family"`
		Model              string                `json:"model"`
		SchemaRevision     string                `json:"schema_revision"`
		Policy             json.RawMessage       `json:"request_policy,omitempty"`
		InstructionsDigest string                `json:"planning_instructions_digest,omitempty"`
	}{profile.family, profile.model, providerProfileRevision, identity, instructionsDigest}, MaxSegmentBytes)
	revision := providerProfileRevision
	if len(identity) != 0 || instructionsDigest != "" {
		revision = domain.ContentFingerprint(value.Bytes())
	}
	return value, revision, err
}

// Family 返回 Provider 家族。
func (profile ProviderProfile) Family() domain.ProviderFamily { return profile.family }

// Model 返回模型名。
func (profile ProviderProfile) Model() string { return profile.model }

// Validate 校验 profile 的非敏感稳定字段。
func (profile ProviderProfile) Validate() error {
	if !profile.family.Valid() {
		return fmt.Errorf("provider profile family is invalid")
	}
	if strings.TrimSpace(profile.model) == "" {
		return fmt.Errorf("provider profile model is required")
	}
	if profile.role != "" && (!profile.role.Valid() || profile.workMode != domain.WorkModeDefault) {
		return fmt.Errorf("invalid execution role")
	}
	if err := profile.workMode.Validate(); err != nil {
		return err
	}
	_, err := domain.ResolveInferenceSettings(profile.family, profile.inference)
	return err
}

// PlanningInput 是纯内存 planner 所需的完整强类型输入快照。
type PlanningInput struct {
	taskProgress        domain.TaskProgressState
	skillCatalog        domain.SkillCatalog
	profile             ProviderProfile
	toolCatalog         tool.CatalogSnapshot
	projectInstructions domain.ProjectInstructionsSnapshot
	history             domain.ActiveContextView
	footprint           domain.NativeHistoryFootprint
	currentInput        CurrentInput
	budget              Budget
}

// NewPlanningInput 校验并深拷贝上下文规划输入。
func NewPlanningInput(
	profile ProviderProfile,
	toolCatalog tool.CatalogSnapshot,
	projectInstructions domain.ProjectInstructionsSnapshot,
	history domain.ActiveContextView,
	footprint domain.NativeHistoryFootprint,
	currentInput CurrentInput,
	budget Budget,
) (PlanningInput, error) {
	input := PlanningInput{
		taskProgress: domain.NewNoTaskProgress(),
		profile:      profile, toolCatalog: toolCatalog.Clone(), projectInstructions: projectInstructions, history: history.Clone(), footprint: footprint,
		currentInput: currentInput, budget: budget,
	}
	cloned, err := projectInstructions.Clone()
	if err != nil {
		return PlanningInput{}, fmt.Errorf("project instructions are invalid: %w", err)
	}
	input.projectInstructions = cloned
	if err := input.Validate(); err != nil {
		return PlanningInput{}, err
	}
	return input, nil
}

// NewWindowPlanningInput 共用实际采样和离线预检的窗口规划，调用方只提供所属实例的快照。
func NewWindowPlanningInput(profile ProviderProfile, tools tool.CatalogSnapshot, project domain.ProjectInstructionsSnapshot, skills domain.SkillCatalog, tasks domain.TaskProgressState, view domain.ActiveContextView, footprint domain.NativeHistoryFootprint, budget Budget) (PlanningInput, error) {
	input, err := NewPlanningInput(profile, tools, project, view, footprint, NewSamplingInput(), budget)
	if err != nil {
		return PlanningInput{}, err
	}
	input, err = input.WithSkillCatalog(skills)
	if err != nil {
		return PlanningInput{}, err
	}
	return input.WithTaskProgress(tasks)
}

// Validate 校验来源之间的 Provider 和估算方法不变量。
func (input PlanningInput) Validate() error {
	if err := input.taskProgress.Validate(); err != nil {
		return fmt.Errorf("task progress planning input is invalid: %w", err)
	}
	if err := input.skillCatalog.Validate(); err != nil {
		return err
	}
	if err := input.profile.Validate(); err != nil {
		return err
	}
	if err := input.toolCatalog.ValidateExecution(input.profile.workMode, input.profile.role); err != nil {
		return fmt.Errorf("tool catalog is invalid: %w", err)
	}
	if _, err := input.toolCatalog.View(input.profile.family); err != nil {
		return fmt.Errorf("tool catalog Provider view is invalid: %w", err)
	}
	if err := input.currentInput.Validate(); err != nil {
		return err
	}
	if err := input.projectInstructions.Validate(); err != nil {
		return fmt.Errorf("project instructions are invalid: %w", err)
	}
	if err := input.history.Validate(); err != nil {
		return err
	}
	if input.history.History().Provider != input.profile.family || input.history.Revision() != input.footprint.Revision() {
		return fmt.Errorf("active context does not match profile or footprint revision")
	}
	if err := input.footprint.Validate(); err != nil {
		return err
	}
	if input.footprint.Family() != input.profile.family {
		return fmt.Errorf("native history footprint provider family does not match profile")
	}
	if input.footprint.Estimate().Method() != estimate.MethodByteHeuristic {
		return fmt.Errorf("native history footprint estimator method is unsupported")
	}
	if err := input.budget.Validate(); err != nil {
		return err
	}
	return nil
}

// PlannedSource 保存一个来源的有序元数据和估算。
type PlannedSource struct {
	kind      SourceKind
	lifecycle SourceLifecycle
	revision  string
	estimate  domain.TokenEstimate
}

// Kind 返回来源类型。
func (source PlannedSource) Kind() SourceKind { return source.kind }

// Revision 返回来源 schema 或已提交历史 revision。
func (source PlannedSource) Revision() string { return source.revision }

// Estimate 返回来源 token 估算。
func (source PlannedSource) Estimate() domain.TokenEstimate { return source.estimate }

func (source PlannedSource) validate() error {
	if !knownSourceKind(source.kind) || !knownSourceLifecycle(source.lifecycle) {
		return fmt.Errorf("planned context source metadata is invalid")
	}
	if strings.TrimSpace(source.revision) == "" {
		return fmt.Errorf("planned context source revision is required")
	}
	return source.estimate.Validate()
}

// BudgetDecision 保存不含 prompt 内容的预算判定。
type BudgetDecision struct {
	state          BudgetDecisionState
	effectiveLimit uint64
}

// State 返回预算判定状态。
func (decision BudgetDecision) State() BudgetDecisionState { return decision.state }

// EffectiveLimit 返回启用预算时的有效输入上限。
func (decision BudgetDecision) EffectiveLimit() (uint64, bool) {
	switch decision.state {
	case BudgetWithinLimit, BudgetOverLimit, BudgetIndeterminate:
		return decision.effectiveLimit, true
	default:
		return 0, false
	}
}

// ContextPlan 保存一次请求前的不可变上下文规划结果。
type ContextPlan struct {
	sources   []PlannedSource
	cachePlan Plan
	total     domain.TokenEstimate
	decision  BudgetDecision
}

// Sources 返回有序来源的独立切片。
func (plan ContextPlan) Sources() []PlannedSource {
	return append([]PlannedSource(nil), plan.sources...)
}

// CachePlan 返回不共享分段切片的缓存计划。
func (plan ContextPlan) CachePlan() Plan {
	return Plan{segments: cloneSegments(plan.cachePlan.segments)}
}

// TotalEstimate 返回全部来源合并后的估算。
func (plan ContextPlan) TotalEstimate() domain.TokenEstimate { return plan.total }

// Decision 返回预算判定。
func (plan ContextPlan) Decision() BudgetDecision { return plan.decision }

// Validate 校验来源顺序、cache plan 和判定状态。
func (plan ContextPlan) Validate() error {
	wantKinds := []SourceKind{SourceProviderProfile, SourceToolCatalog}
	wantLifecycles := []SourceLifecycle{SourceLifecycleReplace, SourceLifecycleReplace}
	for _, kind := range []SourceKind{SourceMCPCatalog, SourceProjectInstructions, SourceSkillCatalog} {
		for _, source := range plan.sources {
			if source.kind == kind {
				wantKinds = append(wantKinds, kind)
				wantLifecycles = append(wantLifecycles, SourceLifecycleReplace)
				break
			}
		}
	}
	wantKinds = append(wantKinds, SourceCommittedHistory, SourceCurrentInput)
	wantLifecycles = append(wantLifecycles, SourceLifecycleAppend, SourceLifecycleReplace)
	if len(plan.sources) != len(wantKinds) {
		return fmt.Errorf("context plan source count is invalid")
	}
	seen := make(map[SourceKind]struct{}, len(plan.sources))
	for index, source := range plan.sources {
		if err := source.validate(); err != nil {
			return err
		}
		if source.kind != wantKinds[index] || source.lifecycle != wantLifecycles[index] {
			return fmt.Errorf("context plan source order is invalid")
		}
		if _, exists := seen[source.kind]; exists {
			return fmt.Errorf("duplicate context source kind %q", source.kind)
		}
		seen[source.kind] = struct{}{}
	}
	if err := plan.cachePlan.Validate(); err != nil {
		return fmt.Errorf("context plan cache snapshot is invalid: %w", err)
	}
	if err := plan.total.Validate(); err != nil {
		return fmt.Errorf("context plan total estimate is invalid: %w", err)
	}
	switch plan.decision.state {
	case BudgetNotEnforced:
		if plan.decision.effectiveLimit != 0 {
			return fmt.Errorf("unenforced budget contains an effective limit")
		}
	case BudgetWithinLimit, BudgetOverLimit, BudgetIndeterminate:
		if plan.decision.effectiveLimit == 0 {
			return fmt.Errorf("enforced budget effective limit is invalid")
		}
	default:
		return fmt.Errorf("context budget decision state is invalid")
	}
	return nil
}

// Planner 以纯内存方式构造确定性上下文计划。
type Planner struct{}

// NewPlanner 创建无状态上下文 planner。
func NewPlanner() *Planner { return &Planner{} }

// Plan 按固定来源顺序构造不可变上下文计划。
func (*Planner) Plan(input PlanningInput) (ContextPlan, error) {
	if err := input.Validate(); err != nil {
		return ContextPlan{}, err
	}

	_, profileRevision, err := input.profile.canonical()
	if err != nil {
		return ContextPlan{}, err
	}
	toolView, err := input.toolCatalog.View(input.profile.family)
	if err != nil {
		return ContextPlan{}, err
	}
	profileEstimate, toolEstimate, projectEstimate := stableSourceEstimates(input.profile, toolView, input.projectInstructions)
	visibleEstimate, err := estimateActiveContext(input.history)
	if err != nil {
		return ContextPlan{}, err
	}
	historyEstimate, err := coverEstimates(visibleEstimate, input.footprint.Estimate())
	if err != nil {
		return ContextPlan{}, err
	}
	currentEstimate := mustEstimated(0)

	skillEstimate := mustEstimated(0)
	if input.skillCatalog.HasEntries() {
		skillEstimate = estimate.String(input.skillCatalog.RenderedText())
	}
	mcpEstimate := mustEstimated(0)
	if toolView.MCPBytes() > 0 {
		mcpEstimate = estimate.String(string(toolView.MCPDefinitions().Bytes()))
	}
	totalEstimate := sumEstimates(profileEstimate, toolEstimate, mcpEstimate, projectEstimate, skillEstimate, historyEstimate, currentEstimate)

	sources := []PlannedSource{
		{kind: SourceProviderProfile, lifecycle: SourceLifecycleReplace, revision: profileRevision, estimate: profileEstimate},
		{kind: SourceToolCatalog, lifecycle: SourceLifecycleReplace, revision: domain.ContentFingerprint(toolView.BuiltinDefinitions().Bytes()), estimate: toolEstimate},
	}
	if toolView.MCPBytes() > 0 {
		sources = append(sources, PlannedSource{kind: SourceMCPCatalog, lifecycle: SourceLifecycleReplace, revision: toolView.MCPFingerprint(), estimate: mcpEstimate})
	}
	if input.projectInstructions.HasDocuments() {
		sources = append(sources, PlannedSource{
			kind: SourceProjectInstructions, lifecycle: SourceLifecycleReplace,
			revision: input.projectInstructions.Revision(), estimate: projectEstimate,
		})
	}
	if input.skillCatalog.HasEntries() {
		sources = append(sources, PlannedSource{kind: SourceSkillCatalog, lifecycle: SourceLifecycleReplace, revision: input.skillCatalog.Revision(), estimate: skillEstimate})
	}
	sources = append(sources,
		PlannedSource{kind: SourceCommittedHistory, lifecycle: SourceLifecycleAppend, revision: strconv.FormatUint(input.footprint.Revision(), 10), estimate: historyEstimate},
		PlannedSource{kind: SourceCurrentInput, lifecycle: SourceLifecycleReplace, revision: currentInputRevision, estimate: currentEstimate},
	)
	cachePlan, err := buildCachePlan(input)
	if err != nil {
		return ContextPlan{}, err
	}
	decision := decideBudget(input.budget, totalEstimate)
	plan := ContextPlan{
		sources:   append([]PlannedSource(nil), sources...),
		cachePlan: cachePlan, total: totalEstimate, decision: decision,
	}
	if err := plan.Validate(); err != nil {
		return ContextPlan{}, err
	}
	return plan, nil
}

func buildCachePlan(input PlanningInput) (Plan, error) {
	profileJSON, profileRevision, err := input.profile.canonical()
	if err != nil {
		return Plan{}, err
	}
	toolView, err := input.toolCatalog.View(input.profile.family)
	if err != nil {
		return Plan{}, err
	}
	toolJSON, err := codec.MarshalCanonical(struct {
		Facade      json.RawMessage `json:"facade"`
		Fingerprint string          `json:"fingerprint"`
	}{
		Facade: json.RawMessage(toolView.BuiltinDefinitions().Bytes()), Fingerprint: domain.ContentFingerprint(toolView.BuiltinDefinitions().Bytes()),
	}, MaxSegmentBytes)
	if err != nil {
		return Plan{}, err
	}
	historyContent, err := semanticContent(input.history.History())
	if err != nil {
		return Plan{}, err
	}
	historyJSON, err := codec.MarshalCanonical(struct {
		TaskContentDigest string                    `json:"task_content_digest,omitempty"`
		Summary           string                    `json:"summary,omitempty"`
		History           []semanticContentMessage  `json:"history"`
		Revision          uint64                    `json:"native_revision"`
		Method            string                    `json:"estimate_method"`
		State             domain.TokenEstimateState `json:"estimate_state"`
		Tokens            uint64                    `json:"estimated_tokens"`
		HasTokens         bool                      `json:"has_estimated_tokens"`
	}{
		TaskContentDigest: input.taskProgress.ContentStamp(),
		Summary:           activeSummaryText(input.history), History: historyContent, Revision: input.footprint.Revision(),
		Method: input.footprint.Estimate().Method(), State: input.footprint.Estimate().State(),
		Tokens: tokenValue(input.footprint.Estimate()), HasTokens: hasTokenValue(input.footprint.Estimate()),
	}, MaxSegmentBytes)
	if err != nil {
		return Plan{}, err
	}
	inputJSON, err := codec.MarshalCanonical(struct {
		Sampling bool `json:"sampling"`
	}{true}, MaxSegmentBytes)
	if err != nil {
		return Plan{}, err
	}
	profile, err := NewSegment(string(SourceProviderProfile), StabilityStable, profileRevision, profileJSON)
	if err != nil {
		return Plan{}, err
	}
	toolSegment, err := NewSegment(string(SourceToolCatalog), StabilityStable, domain.ContentFingerprint(toolView.BuiltinDefinitions().Bytes()), toolJSON)
	if err != nil {
		return Plan{}, err
	}
	segments := []Segment{profile, toolSegment}
	if toolView.MCPBytes() > 0 {
		segment, e := NewSegment(string(SourceMCPCatalog), StabilitySessionStable, toolView.MCPFingerprint(), toolView.MCPDefinitions())
		if e != nil {
			return Plan{}, e
		}
		segments = append(segments, segment)
	}
	if input.projectInstructions.HasDocuments() {
		projectJSON, marshalErr := codec.MarshalCanonical(
			json.RawMessage(input.projectInstructions.CanonicalJSON()), MaxSegmentBytes,
		)
		if marshalErr != nil {
			return Plan{}, fmt.Errorf("project instruction cache segment is invalid: %w", marshalErr)
		}
		project, projectErr := NewSegment(
			string(SourceProjectInstructions), StabilityProjectStable,
			input.projectInstructions.Revision(), projectJSON,
		)
		if projectErr != nil {
			return Plan{}, projectErr
		}
		segments = append(segments, project)
	}
	if input.skillCatalog.HasEntries() {
		raw, e := codec.MarshalCanonical(json.RawMessage(input.skillCatalog.CanonicalJSON()), MaxSegmentBytes)
		if e != nil {
			return Plan{}, e
		}
		segment, e := NewSegment(string(SourceSkillCatalog), StabilityProjectStable, input.skillCatalog.Revision(), raw)
		if e != nil {
			return Plan{}, e
		}
		segments = append(segments, segment)
	}
	history, err := NewSegment(string(SourceCommittedHistory), StabilityTurnStable, strconv.FormatUint(input.footprint.Revision(), 10), historyJSON)
	if err != nil {
		return Plan{}, err
	}
	current, err := NewSegment(string(SourceCurrentInput), StabilityVolatile, currentInputRevision, inputJSON)
	if err != nil {
		return Plan{}, err
	}
	segments = append(segments, history, current)
	return NewPlan(segments...)
}

func estimateSemanticHistory(history domain.SemanticHistoryView) (domain.TokenEstimate, error) {
	var tokens uint64
	for _, item := range history.CheckpointContexts {
		value, _ := estimate.String(item.ModelText()).Tokens()
		tokens = estimate.SaturatingAdd(tokens, value)
	}
	for _, turn := range history.Turns {
		for _, message := range turn.Messages {
			text := message.Text
			if message.HasSkill {
				text += "\n" + message.Skill.Content
			}
			for _, file := range message.Files.Items() {
				rendered, err := file.RenderedText()
				if err != nil {
					return domain.TokenEstimate{}, err
				}
				text += "\n" + rendered
			}
			for _, attachment := range message.Prompt {
				text += attachment.ModelText()
			}
			value, _ := estimate.String(text).Tokens()
			tokens = estimate.SaturatingAdd(tokens, value)
		}
	}
	return mustEstimated(tokens), nil
}

// semanticContentMessage 只保留 cache 内容，不包含展示或恢复身份。
type semanticContentMessage struct {
	Kind semanticContentKind `json:"kind"`
	Role domain.SemanticRole `json:"role"`
	Text string              `json:"text"`
}

func semanticContent(history domain.SemanticHistoryView) ([]semanticContentMessage, error) {
	messages := make([]semanticContentMessage, 0)
	for _, item := range history.CheckpointContexts {
		messages = append(messages, semanticContentMessage{Kind: semanticText, Role: domain.SemanticSessionStartContext, Text: item.ModelText()})
	}
	for _, turn := range history.Turns {
		for _, message := range turn.Messages {
			messages = append(messages, semanticContentMessage{Kind: semanticText, Role: message.Role, Text: message.Text})
			if message.HasSkill {
				messages = append(messages, semanticContentMessage{Kind: semanticSkillAttachment, Role: message.Role, Text: message.Skill.Content})
			}
			for _, file := range message.Files.Items() {
				rendered, err := file.RenderedText()
				if err != nil {
					return nil, err
				}
				messages = append(messages, semanticContentMessage{Kind: semanticFileAttachment, Role: message.Role, Text: rendered})
			}
			for _, attachment := range message.Prompt {
				messages = append(messages, semanticContentMessage{Kind: semanticPromptContext, Role: message.Role, Text: attachment.ModelText()})
			}
		}
	}
	return messages, nil
}

func stableSourceEstimates(p ProviderProfile, v tool.FacadeView, project domain.ProjectInstructionsSnapshot) (domain.TokenEstimate, domain.TokenEstimate, domain.TokenEstimate) {
	instructions := estimate.String(ExecutionInstructions(p.workMode, p.role))
	tools := estimate.Bytes(v.BuiltinDefinitions().Bytes())
	documents := mustEstimated(0)
	if project.HasDocuments() {
		documents = estimate.String(project.RenderedText())
	}
	return instructions, tools, documents
}

// AgentInitialCost 只用冻结来源与首条可见输入筛除无法并行的任务。原生占用仍由完整计划核算。
func (p ProviderProfile) AgentInitialCost(v tool.FacadeView, project domain.ProjectInstructionsSnapshot, prompt string, b Budget) uint64 {
	instructions, tools, documents := stableSourceEstimates(p, v, project)
	lower := sumEstimates(instructions, tools, documents, estimate.String(prompt))
	n, known := lower.Tokens()
	if !known || decideBudget(b, lower).State() == BudgetOverLimit {
		return 0
	}
	return estimate.SaturatingAdd(n, p.InferenceSettings().MaxOutputTokens())
}

func coverEstimates(first, second domain.TokenEstimate) (domain.TokenEstimate, error) {
	if first.Method() != second.Method() {
		return domain.TokenEstimate{}, fmt.Errorf("token estimate methods do not match")
	}
	firstTokens, firstKnown := first.Tokens()
	secondTokens, secondKnown := second.Tokens()
	if !firstKnown || !secondKnown {
		return domain.NewUnknownTokenEstimate(first.Method())
	}
	if secondTokens > firstTokens {
		firstTokens = secondTokens
	}
	return domain.NewEstimatedTokenEstimate(first.Method(), firstTokens)
}

func sumEstimates(values ...domain.TokenEstimate) domain.TokenEstimate {
	var total uint64
	for _, value := range values {
		tokens, known := value.Tokens()
		if !known {
			unknown, _ := domain.NewUnknownTokenEstimate(estimate.MethodByteHeuristic)
			return unknown
		}
		total = estimate.SaturatingAdd(total, tokens)
	}
	return mustEstimated(total)
}

func decideBudget(budget Budget, total domain.TokenEstimate) BudgetDecision {
	limit, enabled := budget.EffectiveInputLimit()
	if !enabled {
		return BudgetDecision{state: BudgetNotEnforced}
	}
	tokens, known := total.Tokens()
	if !known {
		return BudgetDecision{state: BudgetIndeterminate, effectiveLimit: limit}
	}
	if tokens > limit {
		return BudgetDecision{state: BudgetOverLimit, effectiveLimit: limit}
	}
	return BudgetDecision{state: BudgetWithinLimit, effectiveLimit: limit}
}

func mustEstimated(tokens uint64) domain.TokenEstimate {
	value, _ := domain.NewEstimatedTokenEstimate(estimate.MethodByteHeuristic, tokens)
	return value
}

func activeSummaryText(view domain.ActiveContextView) string {
	summary, _ := view.Summary()
	return summary.Text()
}

func estimateActiveContext(view domain.ActiveContextView) (domain.TokenEstimate, error) {
	history, err := estimateSemanticHistory(view.History())
	if err != nil {
		return domain.TokenEstimate{}, err
	}
	return sumEstimates(history, estimate.String(activeSummaryText(view))), nil
}

func tokenValue(value domain.TokenEstimate) uint64 {
	tokens, _ := value.Tokens()
	return tokens
}

func hasTokenValue(value domain.TokenEstimate) bool {
	_, ok := value.Tokens()
	return ok
}

func knownSourceKind(kind SourceKind) bool {
	return kind == SourceProviderProfile || kind == SourceToolCatalog || kind == SourceMCPCatalog || kind == SourceProjectInstructions || kind == SourceSkillCatalog ||
		kind == SourceCommittedHistory || kind == SourceCurrentInput
}

func knownSourceLifecycle(lifecycle SourceLifecycle) bool {
	return lifecycle == SourceLifecycleReplace || lifecycle == SourceLifecycleAppend
}

// WithSkillCatalog 返回绑定稳定元数据目录的计划输入。
func (input PlanningInput) WithSkillCatalog(c domain.SkillCatalog) (PlanningInput, error) {
	if err := c.Validate(); err != nil {
		return PlanningInput{}, err
	}
	input.skillCatalog = c.Clone()
	return input, nil
}

// semanticContentKind 区分原文和附件；摘要由独立 summary 字段承载。
type semanticContentKind string

const (
	semanticText            semanticContentKind = "text"
	semanticSkillAttachment semanticContentKind = "skill_attachment"
	semanticPromptContext   semanticContentKind = "prompt_context"
	semanticFileAttachment  semanticContentKind = "file_attachment"
)
