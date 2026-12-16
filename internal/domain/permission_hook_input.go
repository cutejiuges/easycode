package domain

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"easycode/internal/codec"
)

// PermissionCandidate 只记录普通审批已经冻结的展示，不保存文件快照和安全句柄。
type PermissionCandidate struct {
	Diff               string
	Operation          string
	MissingDirectories []string
	Summary            string
}

type permissionHookInput struct {
	requestID   string
	fingerprint string
	candidate   PermissionCandidate
	delegated   bool
}

type permissionWire struct {
	Event       HookEvent       `json:"hook_event_name"`
	SessionID   SessionID       `json:"session_id"`
	ThreadID    ThreadID        `json:"thread_id"`
	TurnID      TurnID          `json:"turn_id"`
	ToolUseID   string          `json:"tool_use_id"`
	ToolName    string          `json:"tool_name"`
	RequestID   string          `json:"request_id"`
	Fingerprint string          `json:"candidate_fingerprint"`
	Input       json.RawMessage `json:"tool_input"`
	Candidate   json.RawMessage `json:"candidate"`
}

type permissionPatch struct {
	Diff string `json:"diff"`
}
type permissionWrite struct {
	Operation    string   `json:"operation"`
	Presentation string   `json:"presentation"`
	Directories  []string `json:"missing_directories"`
}
type permissionExec struct {
	Workdir string `json:"workdir"`
	Timeout int    `json:"timeout_ms"`
	Summary string `json:"sandbox_and_storage"`
}

// NewPermissionHookInput 绑定最终有效调用，授权选择不进入传给命令的字节。
func NewPermissionHookInput(base HookInput, requestID, fingerprint string, candidate PermissionCandidate) (HookInput, error) {
	if base.Event != HookPreToolUse || base.Validate() != nil {
		return HookInput{}, HookConfigInvalid
	}
	candidate.MissingDirectories = append([]string{}, candidate.MissingDirectories...)
	base.Event = HookPermissionRequest
	base.CWD = ""
	base.rewrite = HookRewriteContext{}
	base.permission = &permissionHookInput{requestID: requestID, fingerprint: fingerprint, candidate: candidate}
	return base, base.Validate()
}

// WithDelegation 只允许已选文件候选在本次同步运行使用更严格的沙箱。
func (v HookInput) WithDelegation() (HookInput, error) {
	if v.Event != HookPermissionRequest || v.permission == nil || v.Input.Capability() == HookExec {
		return HookInput{}, HookConfigInvalid
	}
	p := *v.permission
	p.delegated = true
	v.permission = &p
	return v, nil
}
func (v HookInput) Delegated() bool { return v.permission != nil && v.permission.delegated }

func (c PermissionCandidate) encode(input HookToolInput) ([]byte, error) {
	if !utf8.ValidString(c.Diff) || len(c.Diff) > 256<<10 {
		return nil, HookConfigInvalid
	}
	switch input.Capability() {
	case HookPatch:
		if c.Diff == "" || c.Operation != "" || len(c.MissingDirectories) != 0 || c.Summary != "" {
			return nil, HookConfigInvalid
		}
		return codec.MarshalStable(permissionPatch{c.Diff})
	case HookWrite:
		if c.Diff == "" || c.Summary != "" || c.Operation != "create" && c.Operation != "overwrite" || c.Operation == "overwrite" && len(c.MissingDirectories) > 0 {
			return nil, HookConfigInvalid
		}
		for _, dir := range c.MissingDirectories {
			if !hookRelativePath(dir, false) || !strings.HasPrefix(input.write.FilePath, dir+"/") {
				return nil, HookConfigInvalid
			}
		}
		return codec.MarshalStable(permissionWrite{c.Operation, c.Diff, c.MissingDirectories})
	case HookExec:
		if c.Diff != "" || c.Operation != "" || len(c.MissingDirectories) != 0 || c.Summary == "" || len(c.Summary) > 1024 || !utf8.ValidString(c.Summary) {
			return nil, HookConfigInvalid
		}
		return codec.MarshalStable(permissionExec{input.exec.Workdir, input.exec.TimeoutMillis, c.Summary})
	}
	return nil, HookConfigInvalid
}

func (v HookInput) permissionBytes() ([]byte, error) {
	p := v.permission
	if p == nil || ValidateUUIDv7(p.requestID) != nil || !ValidHookDigest(p.fingerprint) || v.Response != nil || v.CWD != "" || p.delegated && v.Input.Capability() == HookExec {
		return nil, HookConfigInvalid
	}
	candidate, err := p.candidate.encode(v.Input)
	if err != nil {
		return nil, err
	}
	input, err := v.Input.MarshalJSON()
	if err != nil {
		return nil, err
	}
	b, err := codec.MarshalStable(permissionWire{v.Event, v.SessionID, v.ThreadID, v.TurnID, v.ToolUseID, v.ToolName, p.requestID, p.fingerprint, input, candidate})
	if err != nil || len(b) > MaxHookInputBytes {
		return nil, HookInputLimit
	}
	return b, nil
}

func decodePermissionHookInput(data []byte) (HookInput, error) {
	var w permissionWire
	if codec.UnmarshalRecord(data, &w) != nil || w.Event != HookPermissionRequest {
		return HookInput{}, HookConfigInvalid
	}
	input, err := DecodeHookToolInput(hookToolCapability(w.ToolName), w.Input)
	if err != nil {
		return HookInput{}, err
	}
	var c PermissionCandidate
	switch input.Capability() {
	case HookPatch:
		var patch permissionPatch
		if codec.UnmarshalRecord(w.Candidate, &patch) != nil {
			return HookInput{}, HookConfigInvalid
		}
		c.Diff = patch.Diff
	case HookWrite:
		var write permissionWrite
		if codec.UnmarshalRecord(w.Candidate, &write) != nil || write.Directories == nil {
			return HookInput{}, HookConfigInvalid
		}
		c.Operation, c.Diff, c.MissingDirectories = write.Operation, write.Presentation, write.Directories
	case HookExec:
		var command permissionExec
		if codec.UnmarshalRecord(w.Candidate, &command) != nil || command.Workdir != input.exec.Workdir || command.Timeout != input.exec.TimeoutMillis {
			return HookInput{}, HookConfigInvalid
		}
		c.Summary = command.Summary
	}
	v := HookInput{Event: w.Event, SessionID: w.SessionID, ThreadID: w.ThreadID, TurnID: w.TurnID, ToolUseID: w.ToolUseID, ToolName: w.ToolName, Input: input,
		permission: &permissionHookInput{requestID: w.RequestID, fingerprint: w.Fingerprint, candidate: c}}
	return v, v.Validate()
}
