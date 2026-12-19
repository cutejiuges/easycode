package domain

import (
	"crypto/sha256"
	"encoding/hex"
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

// 工具范围的位值参与规范编码和声明指纹。
const (
	HookMatchPatch HookMatcher = 1
	HookMatchWrite HookMatcher = 2
	HookMatchExec  HookMatcher = 4
	HookMatchAll               = HookMatchPatch | HookMatchWrite | HookMatchExec
)

func (m HookMatcher) Valid() bool { return m != 0 && m&^HookMatchAll == 0 }
func (m HookMatcher) Matches(c HookCapability) bool {
	switch c {
	case HookPatch:
		return m&HookMatchPatch != 0
	case HookWrite:
		return m&HookMatchWrite != 0
	case HookExec:
		return m&HookMatchExec != 0
	default:
		return false
	}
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
