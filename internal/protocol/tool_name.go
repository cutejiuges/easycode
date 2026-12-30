package protocol

// ToolName 是独立于 Provider wire 名称的当前产品能力。
type ToolName string

const (
	ToolQuestion     ToolName = "Question"
	ToolAgent        ToolName = "Agent"
	ToolTaskProgress ToolName = "TaskProgress"
	ToolRead         ToolName = "Read"
	ToolGlob         ToolName = "Glob"
	ToolMCP          ToolName = "MCP"
	ToolGrep         ToolName = "Grep"
	ToolPatch        ToolName = "Patch"
	ToolWrite        ToolName = "Write"
	ToolShell        ToolName = "Shell"
	ToolSkill        ToolName = "Skill"
	ToolReadArtifact ToolName = "ReadArtifact"
)

// Valid 只接受实际实现且具有消费者的能力名称。
func (name ToolName) Valid() bool {
	switch name {
	case ToolMCP, ToolRead, ToolGlob, ToolGrep, ToolPatch, ToolWrite, ToolShell, ToolReadArtifact, ToolSkill, ToolQuestion, ToolTaskProgress, ToolAgent:
		return true
	default:
		return false
	}
}
