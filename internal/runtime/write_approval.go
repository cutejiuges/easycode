package runtime

import (
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

func approvalPresentation(request tool.ApprovalRequest) (protocol.ApprovalPresentation, error) {
	if request.Capability() == tool.CapabilityPatch {
		return protocol.NewPatchApprovalPresentation(request.Diff())
	}
	m := request.WriteMetadata()
	if m.Operation() == tool.WriteCreate {
		p, err := protocol.NewWriteCreateApprovalPresentation(request.Diff(), m.Bytes(), m.Lines(), request.Directories())
		if err != nil {
			return p, err
		}
		switch request.CreateSource() {
		case tool.FacadeOpenAIPatch:
			p.WriteCreate.Source = "apply_patch"
		case tool.FacadeAnthropicEdit:
			p.WriteCreate.Source = "Edit"
		}
		return p, p.Validate()
	}
	return protocol.NewWriteOverwriteApprovalPresentation(request.Diff(), m.Bytes(), m.Lines())
}
