package session

import (
	"errors"

	"easycode/internal/tool"
)

// ApprovalDecisionSource 区分用户、宿主策略和已有授权，不携带用户或进程身份。
type ApprovalDecisionSource string

const (
	ApprovalSourceMCPInvalidation ApprovalDecisionSource = "mcp_invalidation"
	ApprovalSourceHook            ApprovalDecisionSource = "hook"
	ApprovalSourceInteractive     ApprovalDecisionSource = "interactive"
	ApprovalSourcePolicy          ApprovalDecisionSource = "policy"
	ApprovalSourceSessionGrant    ApprovalDecisionSource = "session_grant"
	ApprovalSourceHeadless        ApprovalDecisionSource = "headless"
	ApprovalSourceInterruption    ApprovalDecisionSource = "interruption"
)

func (source ApprovalDecisionSource) Valid() bool {
	switch source {
	case ApprovalSourceMCPInvalidation, ApprovalSourceHook, ApprovalSourceInteractive, ApprovalSourcePolicy, ApprovalSourceSessionGrant, ApprovalSourceHeadless, ApprovalSourceInterruption:
		return true
	default:
		return false
	}
}

// ApprovalMetadataPayload 只保存可校验的相对目标与时间预算，不重复命令、diff或环境正文。
type ApprovalMetadataPayload struct {
	Capability    tool.CapabilityID       `json:"capability"`
	RelativePath  *string                 `json:"relative_path,omitempty"`
	MCP           *tool.MCPApprovalTarget `json:"mcp,omitempty"`
	TimeoutMillis int                     `json:"timeout_ms"`
}

// NewApprovalMetadata 从唯一当前invocation提取安全展示元数据。
func NewApprovalMetadata(invocation tool.Invocation) (ApprovalMetadataPayload, error) {
	if invocation.Validate() != nil {
		return ApprovalMetadataPayload{}, errors.New("approval invocation is invalid")
	}
	var path string
	metadata := ApprovalMetadataPayload{Capability: invocation.Capability(), RelativePath: &path}
	if exec, ok := invocation.Exec(); ok {
		path, metadata.TimeoutMillis = exec.Input().Workdir(), exec.Input().TimeoutMillis()
	} else if patch, ok := invocation.Patch(); ok {
		path = patch.Input().FilePath()
	} else if write, ok := invocation.Write(); ok {
		path = write.Input().FilePath()
	}
	if err := metadata.Validate(); err != nil {
		return ApprovalMetadataPayload{}, err
	}
	return metadata, nil
}

func (metadata ApprovalMetadataPayload) Validate() error {
	if metadata.Capability == tool.CapabilityMCP {
		if metadata.RelativePath != nil || metadata.MCP == nil || !metadata.MCP.Valid() || metadata.TimeoutMillis != tool.MCPTimeoutMillis {
			return errors.New("invalid MCP approval metadata")
		}
		return nil
	}
	if metadata.MCP != nil || metadata.RelativePath == nil {
		return errors.New("missing relative approval target")
	}
	return tool.ValidateApprovalTarget(metadata.Capability, *metadata.RelativePath, metadata.TimeoutMillis)
}

func NewMCPApprovalMetadata(v tool.MCPInvocation, allowance int) (ApprovalMetadataPayload, error) {
	target, _, err := v.Approval(allowance)
	return ApprovalMetadataPayload{Capability: tool.CapabilityMCP, MCP: &target, TimeoutMillis: tool.MCPTimeoutMillis}, err
}
