package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"easycode/internal/codec"
)

const (
	MaxHookConfigBytes  = 64 << 10
	MaxHookCommandBytes = 8 << 10
	MaxHookInputBytes   = 512 << 10
	MaxHookOutputBytes  = 16 << 10
	// HookOutputOverflowBytes 只表示观测量超限，不累计无界输出。
	HookOutputOverflowBytes    = MaxHookOutputBytes + 1
	MaxHookMatches             = 8
	MaxHooksPerSource          = 32
	MaxHooks                   = 64
	HookShellPolicy            = "posix-sh-nonlogin"
	HookEnvironmentPolicy      = "minimal-command-environment"
	HookSandboxPolicy          = "darwin-hook-workspace-readonly-offline"
	HookDelegatedSandboxPolicy = "darwin-hook-delegated-offline"
	HookDelegatedPath          = "PATH=/usr/bin:/bin"
	HookDelegatedLocale        = "LC_ALL=C"
)

// HookSource 是不含宿主路径的配置来源。
type HookSource string

const (
	HookSourceUser    HookSource = "user"
	HookSourceProject HookSource = "project"
	HookSourcePlugin  HookSource = "plugin"
)

func (s HookSource) Valid() bool {
	return s == HookSourceUser || s == HookSourceProject || s == HookSourcePlugin
}

// HookCapability 只描述当前实际接入的三项独占能力。
type HookCapability string

const (
	HookPatch HookCapability = "fs.patch"
	HookWrite HookCapability = "fs.write"
	HookExec  HookCapability = "process.exec"
)

func (c HookCapability) Valid() bool { return c == HookPatch || c == HookWrite || c == HookExec }

// HookMatcher 是规范化的能力集合，不执行任意正则表达式。
type HookMatcher uint8

func ParseHookMatcher(text string) (HookMatcher, error) {
	if text == "*" {
		return 7, nil
	}
	seen := make(map[string]bool)
	var m HookMatcher
	for _, name := range strings.Split(text, "|") {
		if seen[name] {
			return 0, HookConfigInvalid
		}
		seen[name] = true
		switch name {
		case "Edit", "apply_patch":
			m |= 1
		case "Write":
			m |= 2
		case "Bash", "exec_command":
			m |= 4
		default:
			return 0, HookConfigInvalid
		}
	}
	return m, nil
}
func (m HookMatcher) Valid() bool { return m > 0 && m <= 7 }
func (m HookMatcher) Matches(c HookCapability) bool {
	switch c {
	case HookPatch:
		return m&1 != 0
	case HookWrite:
		return m&2 != 0
	case HookExec:
		return m&4 != 0
	default:
		return false
	}
}
func (m HookMatcher) String() string {
	names := make([]string, 0, 3)
	for _, c := range []HookCapability{HookPatch, HookWrite, HookExec} {
		if m.Matches(c) {
			names = append(names, string(c))
		}
	}
	return strings.Join(names, "|")
}

// HookCode 是控制流使用的封闭错误分类，不保存脚本自由文本。
type HookCode string

const (
	HookQueueFull                HookCode = "hook_queue_full"
	HookStopLimitExceeded        HookCode = "stop_hook_limit_exceeded"
	HookSampleLimitExceeded      HookCode = "tool_loop_limit_exceeded"
	HookStopInterrupted          HookCode = "session_interrupted_before_stop_hook"
	HookFeedbackEncodingFailed   HookCode = "hook_feedback_encoding_failed"
	HookOK                       HookCode = "ok"
	HookConfigInvalid            HookCode = "hook_config_invalid"
	HookInputLimit               HookCode = "hook_input_limit"
	HookMatchLimit               HookCode = "hook_match_limit"
	HookPlanLimit                HookCode = "hook_plan_limit"
	HookTrustRequired            HookCode = "hook_trust_required"
	HookTrustDenied              HookCode = "hook_trust_denied"
	HookDenied                   HookCode = "hook_denied"
	HookExitFailed               HookCode = "hook_exit_failed"
	HookStartFailed              HookCode = "hook_start_failed"
	HookOutputInvalid            HookCode = "hook_output_invalid"
	HookOutputLimit              HookCode = "hook_output_limit"
	HookIOFailed                 HookCode = "hook_io_failed"
	HookTimedOut                 HookCode = "hook_timed_out"
	HookUnsupported              HookCode = "unsupported_platform"
	HookSandboxUnavailable       HookCode = "sandbox_unavailable"
	HookCancelled                HookCode = "cancelled"
	HookOutcomeUncertain         HookCode = "hook_outcome_uncertain"
	HookInterrupted              HookCode = "session_interrupted_before_hook"
	HookPostInterrupted          HookCode = "session_interrupted_before_post_hook"
	HookFeedbackNotAllowed       HookCode = "hook_feedback_not_allowed"
	HookFeedbackBudgetExceeded   HookCode = "hook_feedback_budget_exceeded"
	HookExecutionBudgetExhausted HookCode = "hook_execution_budget_exhausted"
	HookToolNotSuccessful        HookCode = "tool_not_successful"
	HookEventUnmatched           HookCode = "hook_event_unmatched"
)

func (c HookCode) Error() string { return string(c) }
func (c HookCode) Valid() bool {
	switch c {
	case HookQueueFull, HookStopLimitExceeded, HookSampleLimitExceeded, HookStopInterrupted, HookFeedbackEncodingFailed, HookOK, HookConfigInvalid, HookInputLimit, HookMatchLimit, HookPlanLimit, HookTrustRequired, HookTrustDenied,
		HookDenied, HookExitFailed, HookStartFailed, HookOutputInvalid, HookOutputLimit, HookIOFailed,
		HookTimedOut, HookUnsupported, HookSandboxUnavailable, HookCancelled, HookOutcomeUncertain, HookInterrupted,
		HookPostInterrupted, HookFeedbackNotAllowed, HookFeedbackBudgetExceeded, HookExecutionBudgetExhausted, HookToolNotSuccessful, HookEventUnmatched:
		return true
	default:
		return false
	}
}

// HookReference 是可持久化且不能用于重新执行命令的声明引用。
type HookReference struct {
	Event          HookEvent          `json:"event"`
	Feedback       HookFeedbackPolicy `json:"feedback"`
	Source         HookSource         `json:"source"`
	PluginID       string             `json:"plugin_id,omitempty"`
	Async          bool               `json:"async,omitempty"`
	Revision       string             `json:"source_revision"`
	ID             string             `json:"id"`
	Fingerprint    string             `json:"command_fingerprint"`
	TimeoutSeconds int                `json:"timeout"`
}

func NewHookReference(source HookSource, event HookEvent, feedback HookFeedbackPolicy, revision, id, fingerprint string, timeout int) (HookReference, error) {
	r := HookReference{Event: event, Feedback: feedback, Source: source, Revision: revision, ID: id, Fingerprint: fingerprint, TimeoutSeconds: timeout}
	return r, r.Validate()
}
func (r HookReference) Validate() error {
	if !r.Feedback.ValidMode(r.Event, r.Async) || !r.Source.Valid() || (r.Source == HookSourcePlugin && ValidateSkillName(r.PluginID) != nil || r.Source != HookSourcePlugin && r.PluginID != "") || !ValidHookDigest(r.Revision) || ValidateSkillName(r.ID) != nil ||
		!ValidHookDigest(r.Fingerprint) || r.TimeoutSeconds < 1 || r.TimeoutSeconds > 30 {
		return HookConfigInvalid
	}
	return nil
}

// SourceID 在插件间区分同名声明；不包含绝对路径。
func (r HookReference) SourceID() string {
	if r.Source == HookSourcePlugin {
		return string(r.Source) + ":" + r.PluginID
	}
	return string(r.Source)
}
func (r HookReference) Key() string {
	return r.SourceID() + ":" + strconv.FormatBool(r.Async) + ":" + r.Revision + ":" + string(r.Event) + ":" + string(r.Feedback) + ":" + r.ID + ":" + r.Fingerprint
}

// HookDeclaration 只在当前进程保存受审查的命令，不进入 Session。
type HookDeclaration struct {
	Reference   HookReference `json:"reference"`
	Scope       HookScope     `json:"scope"`
	Command     string        `json:"command"`
	Delegatable bool          `json:"-"`
}

func NewHookDeclaration(source HookSource, event HookEvent, feedback HookFeedbackPolicy, revision, id string, matcher HookMatcher, command string, timeout int) (HookDeclaration, error) {
	scope, err := NewToolHookScope(matcher)
	if err != nil {
		return HookDeclaration{}, HookConfigInvalid
	}
	return newScopedHookDeclaration(source, event, feedback, revision, id, scope, command, timeout)
}

// NewStopHookDeclaration 构造无工具 matcher 的回合检查声明。
func NewStopHookDeclaration(source HookSource, feedback HookFeedbackPolicy, revision, id, command string, timeout int) (HookDeclaration, error) {
	return newScopedHookDeclaration(source, HookStop, feedback, revision, id, NewStopHookScope(), command, timeout)
}

// NewPreCompactHookDeclaration 构造与压缩触发范围绑定的检查声明。
func NewPreCompactHookDeclaration(source HookSource, feedback HookFeedbackPolicy, revision, id string, scope HookScope, command string, timeout int) (HookDeclaration, error) {
	return newScopedHookDeclaration(source, HookPreCompact, feedback, revision, id, scope, command, timeout)
}

// NewPostCompactHookDeclaration 构造只观察已安装摘要的压缩检查声明。
func NewPostCompactHookDeclaration(source HookSource, feedback HookFeedbackPolicy, revision, id string, scope HookScope, command string, timeout int) (HookDeclaration, error) {
	return newScopedHookDeclaration(source, HookPostCompact, feedback, revision, id, scope, command, timeout)
}

// NewSessionStartHookDeclaration 构造按实际会话来源匹配的命令声明。
func NewSessionStartHookDeclaration(source HookSource, feedback HookFeedbackPolicy, revision, id string, scope HookScope, command string, timeout int) (HookDeclaration, error) {
	return newScopedHookDeclaration(source, HookSessionStart, feedback, revision, id, scope, command, timeout)
}

// NewUserPromptSubmitHookDeclaration 构造仅允许本地提交控制的命令声明。
func NewUserPromptSubmitHookDeclaration(source HookSource, feedback HookFeedbackPolicy, revision, id, command string, timeout int) (HookDeclaration, error) {
	return newScopedHookDeclaration(source, HookUserPromptSubmit, feedback, revision, id, NewUserPromptSubmitHookScope(), command, timeout)
}

func newScopedHookDeclaration(source HookSource, event HookEvent, feedback HookFeedbackPolicy, revision, id string, scope HookScope, command string, timeout int) (HookDeclaration, error) {
	return NewHookCommand(HookReference{Source: source, Event: event, Feedback: feedback, Revision: revision, ID: id, TimeoutSeconds: timeout}, scope, command)
}

// NewHookCommand 根据规范来源及实际执行策略计算指纹，委托资格仅在安全读取后另行设置。
func NewHookCommand(ref HookReference, scope HookScope, command string) (HookDeclaration, error) {
	if !scope.ValidFor(ref.Event) || strings.TrimSpace(command) == "" || len(command) > MaxHookCommandBytes || !utf8.ValidString(command) || strings.ContainsRune(command, 0) {
		return HookDeclaration{}, HookConfigInvalid
	}
	w := struct {
		Event                       HookEvent          `json:"event"`
		Feedback                    HookFeedbackPolicy `json:"feedback"`
		Source                      HookSource         `json:"source"`
		PluginID                    string             `json:"plugin_id,omitempty"`
		Async                       bool               `json:"async,omitempty"`
		ID                          string             `json:"id"`
		Scope                       HookScope          `json:"scope"`
		Command                     string             `json:"command"`
		Timeout                     int                `json:"timeout"`
		Shell, Environment, Sandbox string
	}{ref.Event, ref.Feedback, ref.Source, ref.PluginID, ref.Async, ref.ID, scope, command, ref.TimeoutSeconds, HookShellPolicy, HookEnvironmentPolicy, HookSandboxPolicy}
	d := HookDeclaration{Reference: ref, Scope: scope, Command: command}
	if d.FileApprovalOnly() {
		// 资格取决于实际来源文件；普通信任与委托共用的内容身份不依赖该动态结果。
		w.Environment += "|" + HookDelegatedPath + "|" + HookDelegatedLocale
		w.Sandbox += "|" + HookDelegatedSandboxPolicy
	}
	b, err := codec.MarshalStable(w)
	if err != nil {
		return HookDeclaration{}, HookConfigInvalid
	}
	ref.Fingerprint = HookDigest(b)
	if err := ref.Validate(); err != nil {
		return HookDeclaration{}, err
	}
	d.Reference = ref
	return d, nil
}

// FileApprovalOnly 排除通配、混合命令和异步声明；文件归属仍须配置加载器验证。
func (d HookDeclaration) FileApprovalOnly() bool {
	r := d.Reference
	m, ok := d.Scope.ToolMatcher()
	return r.Source == HookSourceUser && r.Event == HookPermissionRequest && !r.Async && ok && !m.Matches(HookExec)
}

func (d HookDeclaration) Validate() error {
	v, err := NewHookCommand(d.Reference, d.Scope, d.Command)
	if err != nil || v.Reference != d.Reference || d.Delegatable && !d.FileApprovalOnly() {
		return HookConfigInvalid
	}
	return nil
}

// HookDigest 使用固定内容生成不可路由格式版本的摘要。
func HookDigest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func ValidHookDigest(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// HookPlan 冻结单个真实调用已选中的全部检查，不持有命令正文。
type HookPlan struct {
	InvocationID string          `json:"invocation_id"`
	Event        HookEvent       `json:"event"`
	Capability   HookCapability  `json:"capability"`
	Hooks        []HookReference `json:"hooks"`
	Digest       string          `json:"plan_digest"`
}

func NewHookPlan(invocation string, capability HookCapability, refs []HookReference) (HookPlan, error) {
	if _, err := parseUUIDv7(invocation); err != nil || !capability.Valid() || len(refs) == 0 || len(refs) > MaxHookMatches {
		return HookPlan{}, HookConfigInvalid
	}
	if refs[0].Event.targetKind() != HookTargetToolCall {
		return HookPlan{}, HookConfigInvalid
	}
	if err := ValidateHookReferences(refs[0].Event, refs); err != nil {
		return HookPlan{}, err
	}
	p := HookPlan{invocation, refs[0].Event, capability, append([]HookReference(nil), refs...), ""}
	b, err := codec.MarshalStable(p)
	if err != nil {
		return HookPlan{}, HookConfigInvalid
	}
	p.Digest = HookDigest(b)
	return p, nil
}

// ValidateHookReferences 核对单个同步计划内的来源次序、修订和声明唯一性。
func ValidateHookReferences(event HookEvent, refs []HookReference) error {
	return validateOrderedChecks(event, refs, false)
}

// ValidateBackgroundReferences 检查已经接纳的异步子序列，允许未获信任的声明缺席。
func ValidateBackgroundReferences(event HookEvent, refs []HookReference) error {
	return validateOrderedChecks(event, refs, true)
}
func validateOrderedChecks(event HookEvent, refs []HookReference, async bool) error {
	if len(refs) > MaxHookMatches {
		return HookConfigInvalid
	}
	var order hookOrder
	for _, r := range refs {
		if r.Validate() != nil || r.Event != event || r.Async != async || !order.accept(r) {
			return HookConfigInvalid
		}
	}
	return nil
}

// hookOrder 基于完整来源身份比较；同一来源的原数组次序由装载阶段冻结。
type hookOrder struct {
	last  HookReference
	count int
	seen  map[string]bool
}

func (o *hookOrder) accept(r HookReference) bool {
	if r.SourceID() != o.last.SourceID() {
		if (r.Source == HookSourceUser && o.last.Source != "") || (o.last.Source == HookSourcePlugin && (r.Source != HookSourcePlugin || r.PluginID <= o.last.PluginID)) {
			return false
		}
		o.count = 0
		o.seen = make(map[string]bool)
	} else if o.last.Revision != r.Revision {
		return false
	}
	if o.seen[r.ID] || o.count >= MaxHooksPerSource {
		return false
	}
	o.seen[r.ID] = true
	o.last = r
	o.count++
	return true
}
func (p HookPlan) Clone() HookPlan { p.Hooks = append([]HookReference(nil), p.Hooks...); return p }
func (p HookPlan) Validate() error {
	v, err := NewHookPlan(p.InvocationID, p.Capability, p.Hooks)
	if err != nil || p.Event != v.Event || p.Digest != v.Digest {
		return HookConfigInvalid
	}
	return nil
}
func DecodeHookPlan(b []byte) (HookPlan, error) {
	var p HookPlan
	if len(b) > MaxHookConfigBytes || codec.UnmarshalRecord(b, &p) != nil {
		return HookPlan{}, HookConfigInvalid
	}
	return p, p.Validate()
}

// HookRunIdentity 精确关联一次检查；ordinal 来源于已冻结计划。
type HookRunIdentity struct {
	Async      bool       `json:"async,omitempty"`
	Event      HookEvent  `json:"event"`
	Target     HookTarget `json:"target"`
	PlanDigest string     `json:"plan_digest"`
	Ordinal    int        `json:"ordinal"`
	RunID      string     `json:"run_id"`
}

func NewHookRunIdentity(p HookPlan, ordinal int) (HookRunIdentity, error) {
	if p.Validate() != nil || ordinal < 0 || ordinal >= len(p.Hooks) {
		return HookRunIdentity{}, HookConfigInvalid
	}
	target, err := NewToolHookTarget(p.InvocationID, p.Capability)
	if err != nil {
		return HookRunIdentity{}, err
	}
	return newHookRunIdentity(target, p.Event, p.Digest, ordinal)
}

// NewPreCompactHookRunIdentity 关联当前压缩计划中的真实执行序号。
func NewPreCompactHookRunIdentity(target HookTarget, planDigest string, ordinal int) (HookRunIdentity, error) {
	return newHookRunIdentity(target, HookPreCompact, planDigest, ordinal)
}

// NewPostCompactHookRunIdentity 关联已安装 checkpoint 的检查计划和执行序号。
func NewPostCompactHookRunIdentity(target HookTarget, planDigest string, ordinal int) (HookRunIdentity, error) {
	return newHookRunIdentity(target, HookPostCompact, planDigest, ordinal)
}

// NewSessionStartHookRunIdentity 关联当前会话上下文计划和执行序号。
func NewSessionStartHookRunIdentity(target HookTarget, planDigest string, ordinal int) (HookRunIdentity, error) {
	return newHookRunIdentity(target, HookSessionStart, planDigest, ordinal)
}

// NewUserPromptSubmitHookRunIdentity 关联已领取输入、冻结计划及声明顺序。
func NewUserPromptSubmitHookRunIdentity(target HookTarget, planDigest string, ordinal int) (HookRunIdentity, error) {
	return newHookRunIdentity(target, HookUserPromptSubmit, planDigest, ordinal)
}

func newHookRunIdentity(target HookTarget, event HookEvent, digest string, ordinal int) (HookRunIdentity, error) {
	v := HookRunIdentity{Event: event, Target: target, PlanDigest: digest, Ordinal: ordinal}
	v.RunID = target.Key() + ":" + string(event) + ":" + digest + ":" + strconv.Itoa(ordinal)
	return v, v.Validate()
}
func (r HookRunIdentity) Validate() error {
	if !r.Target.ValidFor(r.Event) || !ValidHookDigest(r.PlanDigest) || r.Ordinal < 0 || r.Ordinal >= MaxHookMatches || r.RunID != r.Target.Key()+":"+string(r.Event)+":"+r.PlanDigest+":"+strconv.Itoa(r.Ordinal) {
		return HookConfigInvalid
	}
	return nil
}

// InvocationID 仅供已验证工具事件读取其真实调用，Stop 不制造工具身份。
func (r HookRunIdentity) InvocationID() string { id, _, _ := r.Target.ToolCall(); return id }

// HookOutcome 区分检查结果与目标工具执行结果。
type HookOutcome string

const (
	HookContinue  HookOutcome = "continue"
	HookBlock     HookOutcome = "denied"
	HookError     HookOutcome = "error"
	HookCancel    HookOutcome = "cancelled"
	HookUncertain HookOutcome = "outcome_uncertain"
)

func (s HookOutcome) ValidCode(c HookCode) bool {
	switch s {
	case HookContinue:
		return c == HookOK
	case HookBlock:
		return c == HookDenied || c == HookTrustDenied || c == HookTrustRequired
	case HookCancel:
		return c == HookCancelled || c == HookInterrupted
	case HookUncertain:
		return c == HookOutcomeUncertain
	case HookError:
		switch c {
		case HookConfigInvalid, HookInputLimit, HookMatchLimit, HookExitFailed, HookStartFailed, HookOutputInvalid, HookOutputLimit, HookIOFailed, HookTimedOut, HookUnsupported, HookSandboxUnavailable, HookFeedbackNotAllowed, HookFeedbackBudgetExceeded:
			return true
		}
	}
	return false
}

// HookRunResult 只包含允许持久化的执行统计，永不持有输出正文。
type HookRunResult struct {
	Permission       HookPermissionDecision `json:"permission,omitempty"`
	Identity         HookRunIdentity        `json:"identity"`
	Status           HookOutcome            `json:"status"`
	Code             HookCode               `json:"code"`
	ExitKnown        bool                   `json:"exit_known"`
	ExitCode         int                    `json:"exit_code"`
	TimedOut         bool                   `json:"timed_out"`
	Cancelled        bool                   `json:"cancelled"`
	StdoutBytes      int64                  `json:"stdout_bytes"`
	StderrBytes      int64                  `json:"stderr_bytes"`
	CleanupConfirmed bool                   `json:"cleanup_confirmed"`
	Origin           string                 `json:"origin"`
}

func NewHookRunResult(r HookRunResult) (HookRunResult, error) { return r, r.Validate() }
func (r HookRunResult) Validate() error {
	if r.Identity.Validate() != nil || !r.Status.ValidCode(r.Code) || !r.Permission.validFor(r.Identity.Event, r.Status) ||
		r.StdoutBytes < 0 || r.StderrBytes < 0 || r.StdoutBytes > HookOutputOverflowBytes || r.StderrBytes > HookOutputOverflowBytes ||
		!r.ExitKnown && r.ExitCode != 0 || r.ExitCode < -1 || r.ExitCode > 255 {
		return HookConfigInvalid
	}
	event := r.Identity.Event
	if (r.Identity.Async || event.Observer()) && (r.Status == HookBlock || r.Permission != "" || event == HookSessionEnd && r.Identity.Async) {
		return HookConfigInvalid
	}
	switch r.Origin {
	case "recovery":
		// 同步压缩用自己的关闭记录，纯观察从不恢复。
		if event.Observer() || !r.Identity.Async && (event == HookPreCompact || event == HookPostCompact) ||
			r.Status != HookUncertain || r.ExitKnown || r.TimedOut || r.Cancelled || r.StdoutBytes != 0 || r.StderrBytes != 0 || r.CleanupConfirmed {
			return HookConfigInvalid
		}
	case "execution":
		if !r.validExecutionEvidence() {
			return HookConfigInvalid
		}
	default:
		return HookConfigInvalid
	}
	return nil
}

// validExecutionEvidence 与进程所有者使用同一优先级。高优先级原因可以同时伴随超限和退出码。
func (r HookRunResult) validExecutionEvidence() bool {
	switch {
	case !r.CleanupConfirmed:
		return r.Code == HookOutcomeUncertain
	case r.Cancelled:
		return r.Code == HookCancelled
	case r.TimedOut:
		return r.Code == HookTimedOut
	case r.StdoutBytes == HookOutputOverflowBytes || r.StderrBytes == HookOutputOverflowBytes:
		return r.Code == HookOutputLimit
	}

	event := r.Identity.Event
	denyOnTwo := !r.Identity.Async && (event == HookPreToolUse || event == HookPermissionRequest || event == HookStop || event == HookUserPromptSubmit)
	switch r.Code {
	case HookOK:
		return r.ExitKnown && r.ExitCode == 0
	case HookDenied:
		return r.ExitKnown && (denyOnTwo && (r.ExitCode == 0 || r.ExitCode == 2) || event == HookPreCompact && r.ExitCode == 0)
	case HookExitFailed:
		return r.ExitKnown && r.ExitCode != 0 && !(r.ExitCode == 2 && denyOnTwo)
	case HookOutputInvalid, HookFeedbackNotAllowed:
		return r.ExitKnown && r.ExitCode == 0 && (r.Identity.Async || event != HookPostCompact)
	case HookFeedbackBudgetExceeded:
		return !r.Identity.Async && event.Post() && r.ExitKnown && r.ExitCode == 0
	case HookStartFailed, HookUnsupported, HookInputLimit:
		return (r.Code != HookInputLimit || r.Identity.Async || event != HookUserPromptSubmit) && !r.ExitKnown && r.StdoutBytes == 0 && r.StderrBytes == 0
	case HookSandboxUnavailable, HookIOFailed:
		return true
	default:
		return false
	}
}

func DecodeHookRunResult(b []byte) (HookRunResult, error) {
	var r HookRunResult
	if len(b) > MaxHookConfigBytes || codec.UnmarshalRecord(b, &r) != nil {
		return r, HookConfigInvalid
	}
	return r, r.Validate()
}

// HookGateDecision 保存聚合结果；未执行项不冒充完成。
type HookGateDecision struct {
	InvocationID    string      `json:"invocation_id"`
	PlanDigest      string      `json:"plan_digest"`
	Status          HookOutcome `json:"status"`
	Code            HookCode    `json:"code"`
	Completed       int         `json:"completed"`
	BlockingOrdinal *int        `json:"blocking_ordinal,omitempty"`
}

func NewHookGateDecision(p HookPlan, status HookOutcome, code HookCode, completed, blocking int) (HookGateDecision, error) {
	if p.Validate() != nil || p.Event != HookPreToolUse || completed < 0 || completed > len(p.Hooks) || status == HookContinue && completed != len(p.Hooks) || status != HookContinue && (blocking < 0 || blocking >= len(p.Hooks) || blocking != completed && blocking+1 != completed) {
		return HookGateDecision{}, HookConfigInvalid
	}
	d := HookGateDecision{InvocationID: p.InvocationID, PlanDigest: p.Digest, Status: status, Code: code, Completed: completed}
	if status != HookContinue {
		ordinal := blocking
		d.BlockingOrdinal = &ordinal
	}
	return d, d.Validate()
}
func (d HookGateDecision) Validate() error {
	_, err := parseUUIDv7(d.InvocationID)
	if err != nil || !ValidHookDigest(d.PlanDigest) || !d.Status.ValidCode(d.Code) || d.Completed < 0 || d.Completed > MaxHookMatches {
		return HookConfigInvalid
	}
	if d.Status == HookContinue {
		if d.BlockingOrdinal != nil || d.Completed == 0 {
			return HookConfigInvalid
		}
	} else if d.BlockingOrdinal == nil || *d.BlockingOrdinal < 0 || *d.BlockingOrdinal >= MaxHookMatches {
		return HookConfigInvalid
	}
	return nil
}
func (d HookGateDecision) Clone() HookGateDecision {
	if d.BlockingOrdinal != nil {
		n := *d.BlockingOrdinal
		d.BlockingOrdinal = &n
	}
	return d
}
func DecodeHookGateDecision(b []byte) (HookGateDecision, error) {
	var d HookGateDecision
	if len(b) > MaxHookConfigBytes || codec.UnmarshalRecord(b, &d) != nil {
		return d, HookConfigInvalid
	}
	return d, d.Validate()
}

// HookDiagnostic 只携带来源身份和安全分类。
type HookDiagnostic struct {
	Source HookSource
	Code   HookCode
}

// HookListEntry 是不触发 I/O 的本地检查状态投影。
type HookListEntry struct {
	Declaration HookDeclaration
	State       string
	Code        HookCode
	Delegated   bool
	Activity    HookActivitySummary
}

// HookSnapshot 持有不可变配置；授权由 Runtime 另行持有。
type HookSnapshot struct {
	declarations []HookDeclaration
	diagnostics  []HookDiagnostic
}

func NewHookSnapshot(ds []HookDeclaration, diagnostics []HookDiagnostic) (HookSnapshot, error) {
	if len(ds) > MaxHooks || len(diagnostics) > 2 {
		return HookSnapshot{}, HookConfigInvalid
	}
	var order hookOrder
	counts := make(map[HookSource]int)
	for _, d := range ds {
		if d.Validate() != nil || !order.accept(d.Reference) {
			return HookSnapshot{}, HookConfigInvalid
		}
		counts[d.Reference.Source]++
	}
	diagnosticSeen := make(map[HookSource]bool)
	for _, d := range diagnostics {
		if !d.Source.Valid() || d.Source == HookSourcePlugin || d.Code != HookConfigInvalid || diagnosticSeen[d.Source] || counts[d.Source] != 0 {
			return HookSnapshot{}, HookConfigInvalid
		}
		diagnosticSeen[d.Source] = true
	}
	return HookSnapshot{append([]HookDeclaration(nil), ds...), append([]HookDiagnostic(nil), diagnostics...)}, nil
}
func (s HookSnapshot) Declarations() []HookDeclaration {
	return append([]HookDeclaration(nil), s.declarations...)
}
func (s HookSnapshot) Diagnostics() []HookDiagnostic {
	return append([]HookDiagnostic(nil), s.diagnostics...)
}
func (s HookSnapshot) Clone() HookSnapshot {
	s.declarations = s.Declarations()
	s.diagnostics = s.Diagnostics()
	return s
}

// Enabled 按本次激活的停用项过滤，完整快照仍供审查与恢复使用。
func (s HookSnapshot) Enabled(disabled map[string]bool) HookSnapshot {
	if len(disabled) == 0 {
		return s
	}
	ds := make([]HookDeclaration, 0, len(s.declarations))
	for _, d := range s.declarations {
		if !disabled[d.Reference.Key()] {
			ds = append(ds, d)
		}
	}
	s.declarations = ds
	return s
}
func (s HookSnapshot) Match(event HookEvent, cap HookCapability) ([]HookDeclaration, error) {
	if event.targetKind() != HookTargetToolCall || !cap.Valid() {
		return nil, HookConfigInvalid
	}
	return s.match(event, func(scope HookScope) bool { return scope.Matches(cap) })
}

// StopChecks 返回完整冻结的完成检查；坏来源不能以部分配置放行。
func (s HookSnapshot) StopChecks() ([]HookDeclaration, error) {
	return s.match(HookStop, nil)
}

// UserPromptSubmitChecks 选择完整冻结的对话提交检查，不按正文匹配。
func (s HookSnapshot) UserPromptSubmitChecks() ([]HookDeclaration, error) {
	return s.match(HookUserPromptSubmit, nil)
}

// PreCompactChecks 只选择对应触发方式的声明，沿用冻结来源与共享匹配上限。
func (s HookSnapshot) PreCompactChecks(trigger CompactionTrigger) ([]HookDeclaration, error) {
	return s.compactionChecks(HookPreCompact, trigger)
}

// PostCompactChecks 只选择成功检查点所属触发方式的冻结声明。
func (s HookSnapshot) PostCompactChecks(trigger CompactionTrigger) ([]HookDeclaration, error) {
	return s.compactionChecks(HookPostCompact, trigger)
}

// SessionStartChecks 按实际会话来源选择完整的冻结命令。
func (s HookSnapshot) SessionStartChecks(source SessionStartSource) ([]HookDeclaration, error) {
	if !source.Valid() {
		return nil, HookConfigInvalid
	}
	return s.match(HookSessionStart, func(scope HookScope) bool { return scope.MatchesSessionStart(source) })
}

func (s HookSnapshot) compactionChecks(event HookEvent, trigger CompactionTrigger) ([]HookDeclaration, error) {
	if trigger != CompactionManual && trigger != CompactionAuto {
		return nil, HookConfigInvalid
	}
	return s.match(event, func(scope HookScope) bool { return scope.MatchesCompaction(trigger) })
}

func (s HookSnapshot) match(event HookEvent, matches func(HookScope) bool) ([]HookDeclaration, error) {
	checks, _, err := s.selectModes(event, matches, true)
	return checks, err
}

// HookSummary 仅由已验证标识生成不含脚本正文的模型反馈。
func HookSummary(ref HookReference, cap HookCapability, code HookCode) string {
	if ref.Validate() != nil || !cap.Valid() || !code.Valid() {
		return "Hook stopped: hook_config_invalid"
	}
	return fmt.Sprintf("Hook %s:%s stopped %s: %s. Detailed hook output was not recorded.", ref.SourceID(), ref.ID, cap, code)
}

// Target 返回工具计划的真实目标；无效计划返回不可执行的零值。
func (p HookPlan) Target() HookTarget {
	v, _ := NewToolHookTarget(p.InvocationID, p.Capability)
	return v
}
