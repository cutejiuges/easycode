package tool

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/secret"
)

const MCPResultBytes = 1 << 20

type MCPRepresentation string

const (
	MCPText       MCPRepresentation = "text"
	MCPStructured MCPRepresentation = "structured"
)

type MCPResultMetadata struct {
	Representation MCPRepresentation `json:"representation"`
	Bytes          int               `json:"bytes"`
	Saving         ArtifactSaving    `json:"saving"`
}

func (r InvocationResult) MCPMetadata() MCPResultMetadata { return r.mcpMetadata }
func (r InvocationResult) MCPInput() MCPInput             { return r.mcpInput }

// DecodeMCPReply 在连接所有者交还控制权前裁决是否有可信终态。错误正文不可向外传递。
func DecodeMCPReply(raw []byte) MCPReply {
	fields, err := codec.ObjectMembers(raw)
	content, structured, failed := fields["content"], fields["structuredContent"], fields["isError"]
	var r MCPReply
	if err != nil || len(content) == 0 || content[0] != '[' || codec.Unmarshal(content, &r.content) != nil ||
		(structured != nil && (len(structured) == 0 || structured[0] != '{')) ||
		(failed != nil && !bytes.Equal(failed, []byte("true")) && !bytes.Equal(failed, []byte("false"))) {
		return MCPReply{Failure: MCPUncertain}
	}
	r.failed = bytes.Equal(failed, []byte("true"))
	r.structured = structured
	return r
}

func (v MCPInvocation) failure(status ResultStatus, code, message string) InvocationResult {
	m := MCPResultMetadata{Saving: ArtifactSaving{status: ArtifactNotNeeded}}
	r, _ := v.bindResult(status, code, ModelPreview{text: message}, m)
	return r
}

// Result 将已有结果绑定到原调用。内联正文可按当时的输出约束重验，摘要不能代替完整正文。
func (v MCPInvocation) Result(status ResultStatus, code string, p ModelPreview, m MCPResultMetadata) (InvocationResult, error) {
	if output := v.input.Definition().output.root; status == ResultSuccess && output != nil {
		if m.Representation != MCPStructured || m.Saving.Status() == ArtifactNotNeeded && !output.accepts([]byte(p.text)) {
			return InvocationResult{}, errors.New("MCP result violates output schema")
		}
	}
	return v.bindResult(status, code, p, m)
}

func (v MCPInvocation) bindResult(status ResultStatus, code string, p ModelPreview, m MCPResultMetadata) (InvocationResult, error) {
	return initializeResultBudget(InvocationResult{invocationID: v.id, providerCallID: v.call, capability: CapabilityMCP, wireKind: WireStructured, status: status, code: code, preview: p, mcpInput: v.input, mcpMetadata: m})
}

func (m MCPResultMetadata) Validate(id InvocationID, status ResultStatus, code string, preview ModelPreview) error {
	invalid := errors.New("invalid MCP result")
	if m.Saving.Validate() != nil || m.Saving.Status() == ArtifactPartial || secret.SensitiveText(preview.text) {
		return invalid
	}
	if status != ResultSuccess {
		if m.Representation != "" || m.Bytes != 0 || m.Saving.Status() != ArtifactNotNeeded {
			return invalid
		}
		switch status {
		case ResultError:
			switch code {
			case "mcp_unavailable", "mcp_definition_changed", "mcp_rpc_error", "mcp_tool_error", "mcp_result_withheld", "mcp_content_unsupported", "result_budget_exceeded":
				return nil
			}
		case ResultCancelled:
			switch code {
			case "cancelled_before_execution", "mcp_cancelled_before_send", "user_aborted", "session_interrupted_before_execution", "session_interrupted_before_approval", "cancelled":
				return nil
			}
		case ResultDenied:
			if code == "approval_denied" || code == "mcp_definition_changed" {
				return nil
			}
		case ResultOutcomeUncertain:
			if code == "outcome_uncertain" || code == "invalid_tool_result" {
				return nil
			}
		}
		return invalid
	}
	if m.Representation != MCPText && m.Representation != MCPStructured || m.Bytes < 0 || m.Bytes > MCPResultBytes {
		return invalid
	}
	if d, ok := m.Saving.Descriptor(); ok && (d.Stream() != ArtifactMCPResult || d.InvocationID() != id || d.SavedBytes() != int64(m.Bytes)) {
		return invalid
	}
	if m.Saving.Status() == ArtifactNotNeeded {
		if len(preview.text) != m.Bytes && !(m.Bytes == 0 && preview.text == emptyMCPText) {
			return invalid
		}
		if m.Representation == MCPStructured {
			if _, err := codec.ParseCanonical([]byte(preview.text), MCPResultBytes); err != nil || !strings.HasPrefix(preview.text, "{") {
				return invalid
			}
		}
	} else {
		prefix, ok := strings.CutSuffix(preview.text, m.notice())
		if !ok || len(prefix) >= m.Bytes || m.Representation == MCPStructured && prefix != "" {
			return invalid
		}
	}
	return nil
}

// deliver 只选择一种已通过全量披露检查的表示。失败状态不受成功输出约束影响。
func (r MCPReply) deliver(d MCPDefinition) (string, MCPRepresentation, string) {
	if r.failed {
		return "", "", "mcp_tool_error"
	}
	unsupported := false
	parts := make([]string, 0, len(r.content))
	for _, item := range r.content {
		canonical, err := codec.CanonicalizeJSON(item, MCPResultBytes)
		if err != nil || secret.SensitiveText(string(canonical.Bytes())) {
			return "", "", "mcp_result_withheld"
		}
		var block struct {
			Type string  `json:"type"`
			Text *string `json:"text"`
		}
		if codec.UnmarshalExactFields(item, &block) != nil || block.Type != "text" || block.Text == nil {
			unsupported = true
			continue
		}
		if secret.SensitiveText(*block.Text) {
			return "", "", "mcp_result_withheld"
		}
		parts = append(parts, *block.Text)
	}
	var body string
	if r.structured != nil {
		c, err := codec.CanonicalizeJSON(r.structured, MCPResultBytes)
		if err != nil || secret.SensitiveText(string(c.Bytes())) {
			return "", "", "mcp_result_withheld"
		}
		body = string(c.Bytes())
	}
	if unsupported {
		return "", "", "mcp_content_unsupported"
	}
	if d.output.root != nil && !d.output.root.accepts(r.structured) {
		return "", "", "mcp_result_withheld"
	}
	if r.structured != nil {
		return body, MCPStructured, ""
	}
	body = strings.Join(parts, "\n")
	if len(body) > MCPResultBytes || secret.SensitiveText(body) {
		return "", "", "mcp_result_withheld"
	}
	return body, MCPText, ""
}

const emptyMCPText = "MCP service returned no text."

func (m MCPResultMetadata) notice() string {
	hint := "Full result unavailable."
	if d, ok := m.Saving.Descriptor(); ok {
		hint = fmt.Sprintf("ReadArtifact artifact_id=%s with offset and limit in bytes.", d.ID())
	}
	return fmt.Sprintf("\n[MCP %s result shortened (%d bytes total). %s]", m.Representation, m.Bytes, hint)
}

func (v MCPInvocation) Finish(ctx context.Context, r MCPReply, limit int, store TextOutputStore) InvocationResult {
	switch r.Failure {
	case "":
	case MCPRPCError:
		return v.failure(ResultError, string(r.Failure), "MCP service returned a protocol error. Verify effects before retrying.")
	case MCPBeforeSend:
		return v.failure(ResultCancelled, string(r.Failure), "MCP call cancelled before sending.")
	case MCPChanged, MCPUnavailable:
		return v.failure(ResultError, string(r.Failure), "MCP tool unavailable. Refresh or reconnect before retrying.")
	default:
		return v.failure(ResultOutcomeUncertain, "outcome_uncertain", "MCP outcome is uncertain. Verify effects before retrying.")
	}
	body, representation, code := r.deliver(v.input.Definition())
	if code != "" {
		return v.failure(ResultError, code, "MCP service responded: "+code+". Check effects before retrying.")
	}
	m := MCPResultMetadata{representation, len(body), ArtifactSaving{status: ArtifactNotNeeded}}
	preview := body
	if body == "" {
		preview = emptyMCPText
	}
	reason := BudgetPreserved
	if len(preview) > limit {
		reason = BudgetShortened
		m.Saving = v.save(ctx, body, store)
		notice := m.notice()
		end := max(0, limit-len(notice))
		if representation == MCPStructured {
			end = 0
		}
		for end > 0 && !utf8.RuneStart(body[end]) {
			end--
		}
		preview = body[:end] + notice
	}
	result, err := v.bindResult(ResultSuccess, "ok", ModelPreview{text: preview}, m)
	if err != nil {
		return v.failure(ResultError, "mcp_result_withheld", "MCP service responded. Result withheld.")
	}
	result, _ = FinalizeResult(result, limit, reason)
	return result
}

func (v MCPInvocation) save(ctx context.Context, body string, store TextOutputStore) ArtifactSaving {
	unavailable := ArtifactSaving{status: ArtifactUnavailable, reason: "storage_unavailable"}
	if store == nil {
		return unavailable
	}
	capture, err := store.StartTextCapture(ctx, v.id, CapabilityMCP)
	if err != nil {
		return unavailable
	}
	defer capture.Close()
	if capture.WriteText(body) != nil {
		return unavailable
	}
	saving := capture.Finish(true, true)
	if saving.Status() != ArtifactComplete && saving.Status() != ArtifactUnavailable {
		return unavailable
	}
	return saving
}
