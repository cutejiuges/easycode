package domain

import (
	"errors"
	"unicode/utf8"

	"easycode/internal/codec"
)

// TranscriptKind 是展示投影的封闭种类，不承载原生 wire 或执行结果。
type TranscriptKind string

const (
	TranscriptPromptContext       TranscriptKind = "prompt_context"
	TranscriptAgentReport         TranscriptKind = "subagent_result_context"
	TranscriptAsyncHookContext    TranscriptKind = "async_hook_context"
	TranscriptHook                TranscriptKind = "hook"
	TranscriptSessionStartContext TranscriptKind = "session_start_context"
	TranscriptUser                TranscriptKind = "user"
	TranscriptImportedSummary     TranscriptKind = "imported_summary"
	TranscriptCompaction          TranscriptKind = "compaction"
	TranscriptAssistant           TranscriptKind = "assistant"
	TranscriptNotRun              TranscriptKind = "not_run"
	TranscriptCall                TranscriptKind = "call"
	TranscriptReasoning           TranscriptKind = "reasoning"
)

// TranscriptPosition 用原生提交序号及提交内位置定位内容，均从零开始。
// Entry 包括没有可见内容的原生提交；宿主将其对应到 journal seq。
type TranscriptPosition struct {
	Entry uint64 `json:"entry"`
	Item  uint64 `json:"item"`
}

// AssistantPresentation 只描述已提交正文的展示用途，不能用于判断轮是否完成。
type AssistantPresentation string

const (
	AssistantNeutral  AssistantPresentation = ""
	AssistantProgress AssistantPresentation = "progress"
	AssistantAnswer   AssistantPresentation = "answer"
)

// ValidFor 限制非中性分类只能用于助手正文。
func (p AssistantPresentation) ValidFor(k TranscriptKind) bool {
	return p == AssistantNeutral || k == TranscriptAssistant && (p == AssistantProgress || p == AssistantAnswer)
}

// TranscriptItem 只包含允许展示的内容与调用关联；调用名称仅用于核验身份。
type TranscriptItem struct {
	Presentation AssistantPresentation `json:"presentation,omitempty"`
	Prompt       *PromptReceipt        `json:"prompt_context,omitempty"`
	Agent        *AgentDelivery        `json:"subagent_delivery,omitempty"`
	Async        *AsyncHookContext     `json:"async_hook_context,omitempty"`
	Files        FileAttachments       `json:"files,omitempty,omitzero"`
	HookSource   *HookMessageSource    `json:"hook_source,omitempty"`
	SessionStart *SessionStartContext  `json:"session_start,omitempty"`
	Reasoning    *ReasoningBody        `json:"reasoning,omitempty"`
	Skill        SkillAttachment       `json:"skill,omitempty,omitzero"`
	HasSkill     bool                  `json:"has_skill,omitempty"`
	Kind         TranscriptKind        `json:"kind"`
	Position     TranscriptPosition    `json:"position"`
	TurnID       TurnID                `json:"turn_id"`
	InputID      InputID               `json:"input_id"`
	Text         string                `json:"text"`
	CallID       string                `json:"call_id"`
	CallName     string                `json:"call_name"`
}

// NewTranscriptUser 构造保留原始空白的用户正文投影。
func NewTranscriptUser(position TranscriptPosition, turn TurnID, input InputID, text string) (TranscriptItem, error) {
	v := TranscriptItem{Kind: TranscriptUser, Position: position, TurnID: turn, InputID: input, Text: text}
	return v, v.Validate()
}

// NewTranscriptAssistant 构造不含私有推理的可见文本段。
func NewTranscriptAssistant(position TranscriptPosition, turn TurnID, text string, presentation AssistantPresentation) (TranscriptItem, error) {
	v := TranscriptItem{Kind: TranscriptAssistant, Position: position, TurnID: turn, Text: text, Presentation: presentation}
	return v, v.Validate()
}

// NewTranscriptCall 构造完整调用的锚点，不接收参数或原始 JSON。
func NewTranscriptCall(position TranscriptPosition, turn TurnID, callID, name string) (TranscriptItem, error) {
	v := TranscriptItem{Kind: TranscriptCall, Position: position, TurnID: turn, CallID: callID, CallName: name}
	return v, v.Validate()
}

// NewTranscriptReasoning 构造仅含允许正文或不可用状态的推理项。
func NewTranscriptReasoning(position TranscriptPosition, turn TurnID, body ReasoningBody) (TranscriptItem, error) {
	v := TranscriptItem{Kind: TranscriptReasoning, Position: position, TurnID: turn, Reasoning: &body}
	return v, v.Validate()
}

// Validate 拒绝未知种类、无效身份和跨种类字段，不改变正文。
func (v TranscriptItem) Validate() error {
	if !v.Presentation.ValidFor(v.Kind) {
		return errors.New("invalid assistant presentation")
	}
	if (v.Prompt != nil) != (v.Kind == TranscriptPromptContext) || (v.Agent != nil) != (v.Kind == TranscriptAgentReport) || (v.Async != nil) != (v.Kind == TranscriptAsyncHookContext) {
		return errors.New("unexpected transcript hook context")
	}
	if v.Files.Len() > 0 && (v.Kind != TranscriptUser || ValidateFileAttachments(v.Text, v.Files) != nil) {
		return errors.New("invalid transcript file attachments")
	}
	if v.Kind != TranscriptHook && v.HookSource != nil {
		return errors.New("unexpected transcript hook source")
	}
	if v.Kind != TranscriptSessionStartContext && v.SessionStart != nil {
		return errors.New("unexpected transcript session start context")
	}
	if v.HasSkill {
		if v.Kind != TranscriptUser || v.Skill.Validate() != nil {
			return errors.New("invalid transcript skill")
		}
	} else if v.Skill != (SkillAttachment{}) {
		return errors.New("unexpected transcript skill")
	}
	if (v.Kind != TranscriptSessionStartContext && !v.TurnID.Valid()) || !utf8.ValidString(v.Text) {
		return errors.New("invalid transcript item")
	}
	if v.Kind != TranscriptReasoning && v.Reasoning != nil {
		return errors.New("unexpected transcript reasoning")
	}
	switch v.Kind {
	case TranscriptPromptContext:
		if v.Prompt.Validate() != nil || v.InputID != v.Prompt.InputID || v.CallID != "" || v.CallName != "" || v.Prompt.Bytes != len(v.Text) || v.Prompt.Digest != HookDigest([]byte(v.Text)) {
			return errors.New("invalid prompt context")
		}
	case TranscriptAgentReport:
		if v.TurnID != v.Agent.TurnID || v.InputID != "" || v.CallID != "" || v.CallName != "" || (AgentContext{Delivery: *v.Agent, Text: v.Text}).Validate() != nil {
			return errors.New("invalid transcript subagent context")
		}
	case TranscriptAsyncHookContext:
		if v.Async.Validate() != nil || v.TurnID != v.Async.Delivery.TurnID || v.InputID != "" || v.CallID != "" || v.CallName != "" || v.Text != v.Async.ModelText() {
			return errors.New("invalid async context")
		}
	case TranscriptSessionStartContext:
		if v.SessionStart == nil || v.SessionStart.Validate() != nil || v.SessionStart.Target.TurnID != v.TurnID ||
			v.Text != sessionStartModelText(*v.SessionStart) || v.InputID != "" || v.CallID != "" || v.CallName != "" {
			return errors.New("invalid transcript session start context")
		}
	case TranscriptReasoning:
		if v.Reasoning == nil || v.Reasoning.Validate() != nil || v.Text != "" || v.InputID != "" || v.CallID != "" || v.CallName != "" {
			return errors.New("invalid transcript reasoning")
		}
	case TranscriptHook:
		if v.HookSource == nil || v.HookSource.Validate() != nil || v.InputID != "" || v.CallID != "" || v.CallName != "" {
			return errors.New("invalid transcript hook source")
		}
		sample, _ := v.HookSource.Identity.Target.AssistantSample()
		if sample.TurnID != v.TurnID {
			return errors.New("transcript hook turn mismatch")
		}
	case TranscriptUser:
		if !v.InputID.Valid() || v.CallID != "" || v.CallName != "" {
			return errors.New("invalid transcript user")
		}
	case TranscriptAssistant:
		if v.InputID != "" || v.CallID != "" || v.CallName != "" {
			return errors.New("invalid transcript assistant")
		}
	case TranscriptNotRun:
		if v.InputID != "" || v.Text == "" || len(v.Text) > 512 || v.CallID != "" || v.CallName != "" {
			return errors.New("invalid unexecuted transcript item")
		}
	case TranscriptCall:
		if v.InputID != "" || v.Text != "" || !validTranscriptIdentity(v.CallID) || !validTranscriptIdentity(v.CallName) {
			return errors.New("invalid transcript call")
		}
	default:
		return errors.New("invalid transcript kind")
	}
	return nil
}

func validTranscriptIdentity(value string) bool {
	return value != "" && len(value) <= 512 && utf8.ValidString(value)
}

// DecodeTranscriptItem 严格解码唯一当前展示值，拒绝私有字段与不完整结构。
func DecodeTranscriptItem(data []byte) (TranscriptItem, error) {
	var v TranscriptItem
	fields, err := codec.ObjectMembers(data)
	if err != nil {
		return TranscriptItem{}, errors.New("invalid transcript encoding")
	}
	if _, present := fields["presentation"]; present && codec.ValidateObjectFields(data, "presentation") != nil {
		return TranscriptItem{}, errors.New("invalid assistant presentation")
	}
	var position TranscriptPosition
	if err := codec.DecodeObject(fields["position"], &position, "entry", "item"); err != nil {
		return TranscriptItem{}, errors.New("invalid transcript position")
	}
	if err := codec.DecodeObject(data, &v, "kind", "position", "turn_id", "input_id", "text", "call_id", "call_name"); err != nil {
		return TranscriptItem{}, errors.New("invalid transcript encoding")
	}
	if v.Kind == TranscriptReasoning {
		raw, exists := fields["reasoning"]
		if !exists {
			return TranscriptItem{}, errors.New("transcript reasoning is required")
		}
		body, err := DecodeReasoningBody(raw)
		if err != nil {
			return TranscriptItem{}, err
		}
		v.Reasoning = &body
	} else if _, exists := fields["reasoning"]; exists {
		return TranscriptItem{}, errors.New("unexpected transcript reasoning")
	}
	if err := v.Validate(); err != nil {
		return TranscriptItem{}, err
	}
	return v, nil
}

// TranscriptView 是纯内存独立展示快照，不能用于构造 Provider 请求。
type TranscriptView struct {
	Provider ProviderFamily   `json:"provider"`
	Items    []TranscriptItem `json:"items"`
}

// NewTranscriptView 校验顺序并复制条目集合，字符串无需重复复制。
func NewTranscriptView(family ProviderFamily, items []TranscriptItem) (TranscriptView, error) {
	v := TranscriptView{Provider: family, Items: append([]TranscriptItem{}, items...)}
	for i := range v.Items {
		v.Items[i].Files = v.Items[i].Files.Clone()
		if v.Items[i].Prompt != nil {
			proof := *v.Items[i].Prompt
			v.Items[i].Prompt = &proof
		}
		if v.Items[i].Agent != nil {
			d := *v.Items[i].Agent
			v.Items[i].Agent = &d
		}
		if v.Items[i].Async != nil {
			delivery := v.Items[i].Async.Clone()
			v.Items[i].Async = &delivery
		}
		if v.Items[i].HookSource != nil {
			source := *v.Items[i].HookSource
			v.Items[i].HookSource = &source
		}
		if v.Items[i].SessionStart != nil {
			context := v.Items[i].SessionStart.Clone()
			v.Items[i].SessionStart = &context
		}
		if v.Items[i].Reasoning != nil {
			body := *v.Items[i].Reasoning
			v.Items[i].Reasoning = &body
		}
	}
	if err := v.Validate(); err != nil {
		return TranscriptView{}, err
	}
	return v, nil
}

// Validate 校验稳定顺序以及输入身份唯一性；调用身份由宿主按提交关联。
func (v TranscriptView) Validate() error {
	if !v.Provider.Valid() || v.Items == nil {
		return errors.New("invalid transcript view")
	}
	inputs := make(map[InputID]struct{})
	for i, item := range v.Items {
		if err := item.Validate(); err != nil {
			return err
		}
		if i > 0 {
			previous := v.Items[i-1].Position
			if item.Position.Entry < previous.Entry || (item.Position.Entry == previous.Entry && item.Position.Item <= previous.Item) {
				return errors.New("invalid transcript order")
			}
		}
		if item.Kind == TranscriptPromptContext {
			if i == 0 || v.Items[i-1].Position.Entry != item.Position.Entry || v.Items[i-1].InputID != item.InputID || v.Items[i-1].TurnID != item.TurnID {
				return errors.New("orphan prompt context")
			}
		}
		if item.Kind == TranscriptUser {
			if _, exists := inputs[item.InputID]; exists {
				return errors.New("duplicate transcript input")
			}
			inputs[item.InputID] = struct{}{}
		}
	}
	return nil
}

// NewTranscriptPromptContext 在原始用户项之后单独定位已交付附件。
func NewTranscriptPromptContext(position TranscriptPosition, turn TurnID, value PromptAttachment) (TranscriptItem, error) {
	proof := value.Receipt()
	item := TranscriptItem{Position: position, Kind: TranscriptPromptContext, TurnID: turn, InputID: value.InputID, Text: value.ModelText(), Prompt: &proof}
	return item, item.Validate()
}

// NewTranscriptAsyncContext 保存独立原生交付的位置，不产生用户输入身份。
func NewTranscriptAsyncContext(position TranscriptPosition, value AsyncHookContext) (TranscriptItem, error) {
	value = value.Clone()
	item := TranscriptItem{Position: position, Kind: TranscriptAsyncHookContext, TurnID: value.Delivery.TurnID, Text: value.ModelText(), Async: &value}
	return item, item.Validate()
}

// NewTranscriptHook 保留反馈的真实原生位置及检查来源。
func NewTranscriptHook(position TranscriptPosition, feedback StopFeedback) (TranscriptItem, error) {
	source, err := NewHookMessageSource(feedback)
	if err != nil {
		return TranscriptItem{}, err
	}
	sample, _ := source.Identity.Target.AssistantSample()
	v := TranscriptItem{Kind: TranscriptHook, Position: position, TurnID: sample.TurnID, Text: feedback.Text, HookSource: &source}
	return v, v.Validate()
}

// NewTranscriptSessionStartContext 保留独立来源及真实原生位置供详情读取。
func NewTranscriptSessionStartContext(position TranscriptPosition, value SessionStartContext) (TranscriptItem, error) {
	value = value.Clone()
	item := TranscriptItem{Kind: TranscriptSessionStartContext, Position: position, TurnID: value.Target.TurnID, Text: sessionStartModelText(value), SessionStart: &value}
	return item, item.Validate()
}
