package protocol

import (
	"context"
	"errors"
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// TranscriptCursor 使用原生提交 seq 与提交内位置，状态更新不改变游标。
type TranscriptCursor struct {
	Sequence uint64 `json:"sequence"`
	Item     uint64 `json:"item"`
}

func (c TranscriptCursor) Valid() bool { return c.Sequence > 0 }
func (c TranscriptCursor) Before(other TranscriptCursor) bool {
	return c.Sequence < other.Sequence || (c.Sequence == other.Sequence && c.Item < other.Item)
}

// TranscriptListMode 将默认主线与详细记录的筛选语义分开。
type TranscriptListMode string

const (
	TranscriptMain   TranscriptListMode = "main"
	TranscriptDetail TranscriptListMode = "detail"
)

// TranscriptListQuery 的零 Before 指向最新逻辑页。
type TranscriptListQuery struct {
	Agent     string             `json:"agent,omitempty"`
	Mode      TranscriptListMode `json:"mode"`
	ThreadID  domain.ThreadID    `json:"thread_id"`
	Before    TranscriptCursor   `json:"before"`
	FromStart bool               `json:"from_start"`
	Newer     bool               `json:"newer"`
	Through   uint64             `json:"through"`
	Limit     uint32             `json:"limit"`
}

func (q TranscriptListQuery) Validate() error {
	if q.Agent != "" && (q.Mode != TranscriptDetail || q.Before.Valid() || q.Newer || !validUUIDv7Text(q.Agent)) {
		return errors.New("invalid transcript agent anchor")
	}
	if q.FromStart && (q.Mode != TranscriptMain || q.Before.Valid() || q.Newer) || (q.Mode != TranscriptMain && q.Mode != TranscriptDetail) || !q.ThreadID.Valid() || q.Limit == 0 || q.Limit > 50 || (q.Before.Sequence == 0 && q.Before.Item != 0) {
		return errors.New("invalid transcript list query")
	}
	return nil
}

// TranscriptResultNotes 供列表、结果正文与保存输出共用，独立于保存流的完整性。
type TranscriptResultNotes struct {
	Agent              *AgentHistory `json:"agent,omitempty"`
	CommandSequence    uint64        `json:"command_sequence"`
	ModelShortened     bool          `json:"model_shortened"`
	CoverageIncomplete bool          `json:"coverage_incomplete"`
	SummaryOnly        bool          `json:"summary_only"`
}

// ValidFor 仅允许对应能力携带专属提示，后台结论的展示不决定模型交付。
func (n TranscriptResultNotes) ValidFor(tool ToolName) bool {
	return (n.Agent == nil || tool == ToolAgent && n.Agent.valid()) && (n.CommandSequence == 0 || tool == ToolShell && !n.ModelShortened) &&
		(!n.CoverageIncomplete || tool == ToolGlob || tool == ToolGrep) &&
		(!n.SummaryOnly || tool == ToolPatch || tool == ToolWrite)
}

// TranscriptPrompt 是同轮最近一次真实提问的短引用，不包含附件。
type TranscriptPrompt struct {
	Cursor  TranscriptCursor `json:"cursor"`
	InputID domain.InputID   `json:"input_id"`
	TurnID  domain.TurnID    `json:"turn_id"`
	Text    string           `json:"text"`
}

// TranscriptThinking 仅包含同一采样中可公开展示的思考片段，不占独立主线位置。
type TranscriptThinking struct {
	Cursor TranscriptCursor       `json:"cursor"`
	Source domain.ReasoningSource `json:"source"`
	Text   string                 `json:"text"`
	More   bool                   `json:"more"`
}

// TranscriptListItem 只携带短摘要，完整正文必须通过范围查询获取。
type TranscriptListItem struct {
	Thinking           *TranscriptThinking          `json:"thinking,omitempty"`
	Command            string                       `json:"command,omitempty"`
	CommandMore        bool                         `json:"command_more,omitempty"`
	PreviewMore        bool                         `json:"preview_more,omitempty"`
	Presentation       domain.AssistantPresentation `json:"presentation,omitempty"`
	Prompt             TranscriptPrompt             `json:"prompt"`
	TextBytes          uint64                       `json:"text_bytes"`
	SessionStartSource domain.SessionStartSource    `json:"session_start_source,omitempty"`
	Files              domain.FileSummary           `json:"files"`
	HookSource         *domain.HookMessageSource    `json:"hook_source,omitempty"`
	StopHook           *StopHookCommittedPayload    `json:"stop_hook,omitempty"`
	Reasoning          *ReasoningSummaryPayload     `json:"reasoning,omitempty"`
	PostHook           *HookActivityPayload         `json:"post_hook,omitempty"`
	PreHook            *HookActivityPayload         `json:"pre_hook,omitempty"`
	ExecutionAdmitted  bool                         `json:"execution_admitted"`
	DetailSequence     uint64                       `json:"detail_sequence"`
	CompactionID       domain.CompactionID          `json:"compaction_id,omitempty"`
	Preview            string                       `json:"preview"`
	Stdout             ToolOutputSummary            `json:"stdout"`
	Stderr             ToolOutputSummary            `json:"stderr"`
	MCP                ToolOutputSummary            `json:"mcp"`
	Search             ToolOutputSummary            `json:"search"`
	TranscriptResultNotes
	Cursor   TranscriptCursor      `json:"cursor"`
	Kind     domain.TranscriptKind `json:"kind"`
	TurnID   domain.TurnID         `json:"turn_id"`
	InputID  domain.InputID        `json:"input_id"`
	Text     string                `json:"text"`
	More     bool                  `json:"more"`
	Activity ToolActivityPayload   `json:"activity"`
}

const sessionStartTranscriptSummary = "SessionStart context saved"

// NewImportedSummaryTranscriptListItem 只允许指向摘要分支的独立首条记录。
func NewImportedSummaryTranscriptListItem() TranscriptListItem {
	return TranscriptListItem{Kind: domain.TranscriptImportedSummary, Cursor: TranscriptCursor{Sequence: 1}, Text: "Summary imported", More: true}
}

// NewSessionStartTranscriptListItem 只展示事件来源和位置，正文由详情范围查询读取。
func NewSessionStartTranscriptListItem(cursor TranscriptCursor, target domain.SessionStartTarget) (TranscriptListItem, error) {
	if err := target.Validate(); err != nil {
		return TranscriptListItem{}, err
	}
	item := TranscriptListItem{
		Cursor: cursor, Kind: domain.TranscriptSessionStartContext, TurnID: target.TurnID,
		CompactionID: target.CompactionID, SessionStartSource: target.Source, Text: sessionStartTranscriptSummary, More: true,
	}
	return item, item.Validate()
}

// UnmarshalJSON 保持可选活动对象的缺省语义，显式 null 不得伪装成没有该分支。
func (v *TranscriptListItem) UnmarshalJSON(data []byte) error {
	members, err := codec.ObjectMembers(data)
	if err != nil {
		return err
	}
	for _, name := range []string{"pre_hook", "post_hook", "presentation", "thinking", "agent"} {
		if _, present := members[name]; present {
			if err := codec.ValidateObjectFields(data, name); err != nil {
				return err
			}
		}
	}
	type current TranscriptListItem
	var value current
	if err := codec.UnmarshalRecord(data, &value); err != nil {
		return err
	}
	*v = TranscriptListItem(value)
	return v.Validate()
}

func (v TranscriptListItem) Validate() error {
	if p := v.Thinking; p != nil {
		if (v.Kind != domain.TranscriptAssistant && v.Kind != domain.TranscriptCall && v.Kind != domain.TranscriptNotRun) ||
			p.Cursor.Sequence != v.Cursor.Sequence || p.Cursor == v.Cursor || !p.Source.Valid() || len(p.Text) == 0 || len(p.Text) > 4096 || !utf8.ValidString(p.Text) {
			return errors.New("invalid inline reasoning")
		}
	}
	if (v.Command != "" || v.CommandMore) && (v.Kind != domain.TranscriptCall || v.Activity.Tool != ToolShell || len(v.Command) == 0 || len(v.Command) > 4096 || !utf8.ValidString(v.Command)) {
		return errors.New("invalid command preview")
	}
	if v.PreviewMore && (v.Kind != domain.TranscriptCall || v.Preview == "") {
		return errors.New("invalid result preview")
	}
	if !v.Presentation.ValidFor(v.Kind) {
		return errors.New("invalid assistant presentation")
	}
	if p := v.Prompt; p != (TranscriptPrompt{}) && (v.Kind != domain.TranscriptAssistant && v.Kind != domain.TranscriptCall && v.Kind != domain.TranscriptNotRun || !p.Cursor.Valid() || !p.Cursor.Before(v.Cursor) || !p.InputID.Valid() || p.TurnID != v.TurnID || len(p.Text) > 256 || !utf8.ValidString(p.Text)) {
		return errors.New("invalid main prompt reference")
	}
	if v.TextBytes != 0 && (v.Kind != domain.TranscriptUser && v.Kind != domain.TranscriptAssistant || v.TextBytes < uint64(len(v.Text)) || !v.More && v.TextBytes != uint64(len(v.Text))) {
		return errors.New("invalid main text size")
	}
	if v.Files.Validate() != nil || v.Kind != domain.TranscriptUser && v.Files.Total() != 0 {
		return errors.New("invalid transcript file summary")
	}
	if v.Kind != domain.TranscriptCall && v.ExecutionAdmitted {
		return errors.New("non-call transcript has execution admission")
	}
	if v.PreHook != nil {
		if v.Kind != domain.TranscriptCall || v.PreHook.Reference.Event != domain.HookPreToolUse || v.PreHook.Validate() != nil || v.PreHook.InvocationID() != v.Activity.InvocationID || v.PreHook.PreInput.Sequence() == 0 || v.DetailSequence < v.PreHook.PreInput.Sequence() {
			return errors.New("invalid transcript pre hook summary")
		}
	}
	if v.StopHook != nil {
		sample, _ := v.StopHook.Target.AssistantSample()
		if v.StopHook.Validate() != nil || sample.TurnID != v.TurnID || v.DetailSequence != v.StopHook.DetailSequence || (v.Kind != domain.TranscriptAssistant && v.Kind != domain.TranscriptReasoning && v.Kind != domain.TranscriptHook) {
			return errors.New("invalid transcript stop summary")
		}
	}
	if (v.HookSource != nil) != (v.Kind == domain.TranscriptHook) {
		return errors.New("invalid transcript hook source")
	}
	if v.PostHook != nil {
		if v.Kind != domain.TranscriptCall || v.DetailSequence == 0 || v.PostHook.Validate() != nil || v.PostHook.InvocationID() != v.Activity.InvocationID || !v.PostHook.Reference.Event.Post() || v.PostHook.StdoutBytes != 0 || v.PostHook.StderrBytes != 0 || v.Activity.Tool != ToolPatch && v.Activity.Tool != ToolWrite && v.Activity.Tool != ToolShell || v.PostHook.Reference.Event == domain.HookPostToolUse && v.Activity.Status != "success" || v.PostHook.Reference.Event == domain.HookPostToolUseFailure && v.Activity.Status != "error" && v.Activity.Status != "conflict" {
			return errors.New("invalid transcript post hook summary")
		}
		switch v.PostHook.State {
		case HookActivityChecking, HookActivityCompleted, HookActivitySkipped, HookActivityState(domain.HookCancel), HookActivityState(domain.HookUncertain):
		default:
			return errors.New("invalid transcript post hook state")
		}
	}
	if v.Kind != domain.TranscriptCall && v.StopHook == nil && v.DetailSequence != 0 {
		return errors.New("invalid transcript detail sequence")
	}
	if len(v.Preview) > 4096 || !utf8.ValidString(v.Preview) {
		return errors.New("invalid transcript preview")
	}
	if v.Kind != domain.TranscriptCall && (v.Preview != "" || v.Stdout != (ToolOutputSummary{}) || v.Stderr != (ToolOutputSummary{}) || v.MCP != (ToolOutputSummary{}) || v.Search != (ToolOutputSummary{}) || v.TranscriptResultNotes != (TranscriptResultNotes{})) {
		return errors.New("invalid text transcript metadata")
	}
	if v.Stdout.Validate() != nil || v.Stderr.Validate() != nil || v.MCP.Validate() != nil || v.Search.Validate() != nil || !v.Cursor.Valid() || len(v.Text) > 512 || !utf8.ValidString(v.Text) {
		return errors.New("invalid transcript list item")
	}
	if v.Kind != domain.TranscriptReasoning && v.Reasoning != nil {
		return errors.New("unexpected reasoning transcript metadata")
	}
	if v.Kind == domain.TranscriptSessionStartContext {
		compact := v.SessionStartSource == domain.SessionStartCompact
		if !v.SessionStartSource.Valid() || v.InputID != "" || v.Activity != (ToolActivityPayload{}) ||
			compact && (v.TurnID != "" || !v.CompactionID.Valid()) ||
			!compact && (!v.TurnID.Valid() || v.CompactionID != "") ||
			v.Text != sessionStartTranscriptSummary || !v.More {
			return errors.New("invalid session start transcript item")
		}
		return nil
	}
	if v.SessionStartSource != "" {
		return errors.New("unexpected session start transcript source")
	}
	if v.Kind == domain.TranscriptImportedSummary {
		if v.Cursor != (TranscriptCursor{Sequence: 1}) || v.Text != "Summary imported" || !v.More ||
			v.TurnID != "" || v.InputID != "" || v.CompactionID != "" || v.Activity != (ToolActivityPayload{}) {
			return errors.New("invalid imported summary transcript item")
		}
		return nil
	}
	if v.Kind == domain.TranscriptCompaction {
		if !v.CompactionID.Valid() || v.TurnID != "" || v.InputID != "" || v.Activity != (ToolActivityPayload{}) {
			return errors.New("invalid compaction transcript item")
		}
		return nil
	}
	if !v.TurnID.Valid() || v.CompactionID != "" {
		return errors.New("invalid transcript identity")
	}
	switch v.Kind {
	case domain.TranscriptHook:
		if v.InputID != "" || v.Activity != (ToolActivityPayload{}) || v.HookSource.Validate() != nil {
			return errors.New("invalid hook transcript item")
		}
		sample, _ := v.HookSource.Identity.Target.AssistantSample()
		if sample.TurnID != v.TurnID || v.StopHook != nil && (v.HookSource.Identity.Target != v.StopHook.Target || v.HookSource.Identity.PlanDigest != v.StopHook.PlanDigest) {
			return errors.New("hook transcript scope mismatch")
		}
	case domain.TranscriptReasoning:
		if v.Reasoning == nil || v.Reasoning.Validate() != nil || v.InputID != "" || v.Activity != (ToolActivityPayload{}) || v.Reasoning.TotalBytes < uint64(len(v.Text)) || v.More != (v.Reasoning.TotalBytes > uint64(len(v.Text))) {
			return errors.New("invalid reasoning transcript item")
		}
		if v.Reasoning.Availability == domain.ReasoningUnavailable && (v.Text != "" || v.More) {
			return errors.New("unavailable reasoning has text")
		}
	case domain.TranscriptUser:
		if !v.InputID.Valid() || v.Activity != (ToolActivityPayload{}) {
			return errors.New("invalid user transcript item")
		}
	case domain.TranscriptPromptContext, domain.TranscriptAsyncHookContext, domain.TranscriptAgentReport:
		if v.Kind == domain.TranscriptPromptContext && !v.InputID.Valid() || v.Kind != domain.TranscriptPromptContext && v.InputID != "" ||
			v.Activity != (ToolActivityPayload{}) || !v.More || v.Text != savedContextSummary(v.Kind) {
			return errors.New("invalid saved context transcript item")
		}
	case domain.TranscriptAssistant:
		if v.InputID != "" || v.Activity != (ToolActivityPayload{}) {
			return errors.New("invalid assistant transcript item")
		}
	case domain.TranscriptNotRun:
		if v.InputID != "" || v.Text == "" || len(v.Text) > 512 || v.More || v.Activity != (ToolActivityPayload{}) {
			return errors.New("invalid unexecuted transcript item")
		}
	case domain.TranscriptCall:
		if v.InputID != "" || v.Text != "" || v.More {
			return errors.New("invalid call transcript item")
		}
		if v.Activity.Tool != ToolShell && (v.Stdout != (ToolOutputSummary{}) || v.Stderr != (ToolOutputSummary{})) {
			return errors.New("invalid command output metadata")
		}
		if v.Activity.Tool != ToolMCP && v.MCP != (ToolOutputSummary{}) {
			return errors.New("invalid MCP transcript output")
		}
		if v.Activity.Tool != ToolGlob && v.Activity.Tool != ToolGrep && v.Search != (ToolOutputSummary{}) {
			return errors.New("invalid search output metadata")
		}
		if (v.Agent != nil) != (v.Activity.Tool == ToolAgent && v.Activity.Status == "backgrounded") || v.Agent != nil && v.Agent.Started <= v.Cursor.Sequence {
			return errors.New("invalid agent history")
		}
		if !v.TranscriptResultNotes.ValidFor(v.Activity.Tool) || v.CommandSequence != 0 && (v.CommandSequence <= v.Cursor.Sequence || v.Activity.Status == "running" || v.Activity.Status == "waiting" || v.Activity.Status == "backgrounded") {
			return errors.New("invalid transcript result metadata")
		}
		kind := EventToolTerminal
		if v.Activity.Status == "waiting" {
			kind = EventToolReady
		} else if v.Activity.Status == "running" {
			kind = EventToolStarted
		}
		return validateToolActivity(v.Activity, kind)
	default:
		return errors.New("invalid transcript item kind")
	}
	return nil
}

// TranscriptListPage 按稳定位置倒序返回最多五十项，供主线或详细记录复用。
type TranscriptListPage struct {
	Items      []TranscriptListItem `json:"items"`
	NextBefore TranscriptCursor     `json:"next_before"`
}

func (p TranscriptListPage) Validate() error {
	if len(p.Items) > 50 || (p.NextBefore.Sequence == 0 && p.NextBefore.Item != 0) {
		return errors.New("invalid transcript list page")
	}
	for i, item := range p.Items {
		if item.Validate() != nil || (i > 0 && !item.Cursor.Before(p.Items[i-1].Cursor)) {
			return errors.New("invalid transcript page order")
		}
	}
	if p.NextBefore.Valid() && (len(p.Items) == 0 || p.NextBefore != p.Items[len(p.Items)-1].Cursor) {
		return errors.New("invalid transcript next cursor")
	}
	return nil
}
func NewTranscriptListPage(p TranscriptListPage) (TranscriptListPage, error) {
	p.Items = append([]TranscriptListItem(nil), p.Items...)
	return p, p.Validate()
}

// TranscriptBodySource 区分用户/assistant 正文、工具输入摘要和冻结结果。
type TranscriptBodySource string

const (
	TranscriptMainUserText TranscriptBodySource = "main_user_text"
	TranscriptText         TranscriptBodySource = "text"
	TranscriptInput        TranscriptBodySource = "input"
	TranscriptResult       TranscriptBodySource = "result"
	TranscriptPostHooks    TranscriptBodySource = "post_hooks"
	TranscriptPreHooks     TranscriptBodySource = "pre_hooks"
	TranscriptStopHooks    TranscriptBodySource = "stop_hooks"
)

func (s TranscriptBodySource) Valid() bool {
	return s == TranscriptMainUserText || s == TranscriptText || s == TranscriptInput || s == TranscriptResult || s == TranscriptPostHooks || s == TranscriptPreHooks || s == TranscriptStopHooks
}

// StopHookQueryTarget 把详情读取绑定到保存的计划与精确答复身份。
type StopHookQueryTarget struct {
	Target     domain.HookTarget `json:"target"`
	PlanDigest string            `json:"plan_digest"`
}

func (v StopHookQueryTarget) Validate() error {
	if !v.Target.ValidFor(domain.HookStop) || !domain.ValidHookDigest(v.PlanDigest) {
		return errors.New("invalid stop query target")
	}
	return nil
}

type TranscriptBodyQuery struct {
	StopHook       *StopHookQueryTarget `json:"stop_hook,omitempty"`
	DetailSequence uint64               `json:"detail_sequence"`
	ThreadID       domain.ThreadID      `json:"thread_id"`
	Cursor         TranscriptCursor     `json:"cursor"`
	Source         TranscriptBodySource `json:"source"`
	OriginalInput  bool                 `json:"original_input"` // 仅输入查询可声明已绑定前置检查的原始请求。
	Offset         uint64               `json:"offset"`
	Backward       bool                 `json:"backward"`
	Limit          uint32               `json:"limit"`
}

func (q TranscriptBodyQuery) Validate() error {
	if q.OriginalInput && q.Source != TranscriptInput {
		return errors.New("invalid transcript input binding")
	}
	if (q.StopHook != nil) != (q.Source == TranscriptStopHooks) || q.StopHook != nil && q.StopHook.Validate() != nil {
		return errors.New("invalid stop query binding")
	}
	if (q.Source == TranscriptPostHooks || q.Source == TranscriptPreHooks || q.Source == TranscriptStopHooks) && q.DetailSequence == 0 || q.Source != TranscriptPostHooks && q.Source != TranscriptPreHooks && q.Source != TranscriptStopHooks && q.Source != TranscriptResult && q.DetailSequence != 0 {
		return errors.New("invalid transcript detail sequence")
	}
	if !q.ThreadID.Valid() || !q.Cursor.Valid() || !q.Source.Valid() || q.Limit == 0 || q.Limit > 64<<10 {
		return errors.New("invalid transcript body query")
	}
	return nil
}

// TranscriptBodyPage 保持 UTF-8 边界与实际正文偏移，不以屏幕行号分页。
type TranscriptBodyPage struct {
	TranscriptResultNotes
	DetailSequence uint64 `json:"detail_sequence"`
	Offset         uint64 `json:"offset"`
	NextOffset     uint64 `json:"next_offset"`
	TotalBytes     uint64 `json:"total_bytes"`
	Text           string `json:"text"`
}

func (p TranscriptBodyPage) Validate() error {
	if p.Offset > p.NextOffset || p.NextOffset > p.TotalBytes || p.NextOffset-p.Offset != uint64(len(p.Text)) || len(p.Text) > 64<<10 || !utf8.ValidString(p.Text) || (p.Offset == p.NextOffset && p.NextOffset != p.TotalBytes) {
		return errors.New("invalid transcript body page")
	}
	return nil
}
func NewTranscriptBodyPage(p TranscriptBodyPage) (TranscriptBodyPage, error) { return p, p.Validate() }

// TranscriptQueries 是唯一浏览端口；不会产生 Provider 请求或执行工具。
type TranscriptQueries interface {
	ListTranscript(context.Context, TranscriptListQuery) (TranscriptListPage, error)
	ReadTranscriptBody(context.Context, TranscriptBodyQuery) (TranscriptBodyPage, error)
	ReadToolOutput(context.Context, ToolOutputQuery) (ToolOutputPage, error)
}

func decodeTranscriptValue[T interface{ Validate() error }](data []byte) (T, error) {
	var value T
	if err := codec.UnmarshalRecord(data, &value); err != nil {
		return value, err
	}
	return value, value.Validate()
}

// TranscriptQueryError 是稳定查询分类，不依赖错误文本匹配。
type TranscriptQueryError string

const TranscriptChanged TranscriptQueryError = "transcript_changed"

func (e TranscriptQueryError) Error() string { return string(e) }

// NewSavedContextListItem 仅展示真实来源，已提交正文通过详情读取。
func NewSavedContextListItem(cursor TranscriptCursor, kind domain.TranscriptKind, turn domain.TurnID, input domain.InputID) (TranscriptListItem, error) {
	text := savedContextSummary(kind)
	if text == "" {
		return TranscriptListItem{}, errors.New("invalid saved context source")
	}
	item := TranscriptListItem{Kind: kind, Cursor: cursor, TurnID: turn, InputID: input, More: true, Text: text}
	return item, item.Validate()
}

func savedContextSummary(kind domain.TranscriptKind) string {
	switch kind {
	case domain.TranscriptPromptContext:
		return "UserPromptSubmit · Saved model context"
	case domain.TranscriptAgentReport:
		return "Background agent · Added to context"
	case domain.TranscriptAsyncHookContext:
		return "Async hook · Saved model context"
	}
	return ""
}
