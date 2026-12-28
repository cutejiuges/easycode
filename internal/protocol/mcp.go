package protocol

import (
	"errors"
	"slices"

	"easycode/internal/codec"
)

type MCPAction string

const (
	MCPReviewDownload MCPAction = "review_download"
	MCPReviewUpdate   MCPAction = "review_update"
	MCPDownload       MCPAction = "download"
	MCPUpdate         MCPAction = "update"
	MCPCollect        MCPAction = "collect"
	MCPConnect        MCPAction = "connect"
	MCPRefresh        MCPAction = "refresh"
	MCPReviewShare    MCPAction = "review_share"
	MCPShare          MCPAction = "share"
	MCPRevoke         MCPAction = "revoke"
	MCPDisconnect     MCPAction = "disconnect"
	MCPDiscard        MCPAction = "discard"
)

// MCPControl 只接收本次视图的引用，实际路径、参数和依赖由宿主解析。
type MCPControl struct {
	Activation   string    `json:"activation"`
	Expected     uint64    `json:"expected"`
	Server       string    `json:"server"`
	Action       MCPAction `json:"action"`
	Confirmation string    `json:"confirmation,omitempty"`
	Program      string    `json:"program,omitempty"`
	Previous     bool      `json:"previous,omitempty"`
	Items        []uint16  `json:"items,omitempty"`
}

func (c MCPControl) ReadOnlyPlanAction() bool {
	return c.Action == MCPDisconnect || c.Action == MCPRevoke || c.Action == MCPDiscard
}

func (c MCPControl) Validate() error {
	invalid := errors.New("invalid MCP control")
	if !fixedHex(c.Activation, 32) || !fixedHex(c.Server, 64) || c.Expected == 0 {
		return invalid
	}
	switch c.Action {
	case MCPReviewDownload, MCPReviewUpdate, MCPCollect:
		if !fixedHex(c.Program, 64) || c.Previous && c.Action != MCPCollect {
			return invalid
		}
	case MCPDownload, MCPUpdate, MCPConnect, MCPShare, MCPDiscard:
		if !fixedHex(c.Confirmation, 32) {
			return invalid
		}
	case MCPRefresh, MCPRevoke, MCPDisconnect:
	case MCPReviewShare:
		if len(c.Items) == 0 || len(c.Items) > 64 {
			return invalid
		}
		for i, item := range c.Items {
			if item >= 256 || i > 0 && c.Items[i-1] >= item {
				return invalid
			}
		}
	default:
		return invalid
	}
	if c.Action != MCPReviewShare && c.Items != nil ||
		(c.Action != MCPReviewDownload && c.Action != MCPReviewUpdate && c.Action != MCPCollect) && (c.Program != "" || c.Previous) ||
		(c.Action != MCPDownload && c.Action != MCPUpdate && c.Action != MCPConnect && c.Action != MCPShare && c.Action != MCPDiscard) && c.Confirmation != "" {
		return invalid
	}
	return nil
}

func NewManageMCPCommand(id RequestID, c MCPControl) (Command, error) {
	c.Items = slices.Clone(c.Items)
	cmd := Command{kind: CommandManageMCP, requestID: id, mcpControl: &c}
	return cmd, cmd.Validate()
}

func DecodeManageMCPCommand(id RequestID, raw []byte) (Command, error) {
	var c MCPControl
	if len(raw) > 4096 || codec.UnmarshalRecord(raw, &c) != nil {
		return Command{}, errors.New("invalid MCP command")
	}
	return NewManageMCPCommand(id, c)
}

func (cmd Command) MCPControl() MCPControl {
	if cmd.mcpControl == nil {
		return MCPControl{}
	}
	c := *cmd.mcpControl
	c.Items = slices.Clone(c.Items)
	return c
}

// MCPView 仅供本次交互展示，不包含连接、配置文件内容或可执行策略。
type MCPView struct {
	Activation, Target                    string
	Generation                            uint64
	Supported, Busy                       bool
	Problems                              []string
	Servers                               []MCPServer
	Review                                MCPReview
	Shared, MessagesBytes, ResponsesBytes int
}

type MCPProgram struct{ Ref, Path, Installer string }
type MCPPackage struct {
	Release, Entry string
	Count          int
	Invalid        bool
}

type MCPServer struct {
	CurrentCopy, PreparedCopy                                                    MCPPackage
	Disconnected                                                                 bool
	Ref, Source, Name, Command, ReadRoot, ScriptRoot, Problem, Selected, Pending string
	Arguments                                                                    []string
	Programs                                                                     []MCPProgram
	Package, Connected, Stale                                                    bool
	Shared                                                                       int
	Tools                                                                        []MCPTool
	Changes                                                                      []string
	Changed                                                                      <-chan struct{}
}
type MCPTool struct {
	Name, ModelName, Description, Input, Output, Disabled string
	MessagesBytes, ResponsesBytes                         int
	Shared, Narrowed                                      bool
}

// MCPPreparation 只投影当前面板的阶段与累计读数，不能作为下载或启动凭据。
type MCPPreparation struct {
	Phase    MCPPreparationPhase
	Requests int
	Bytes    int64
}
type MCPPreparationPhase uint8

const (
	MCPResolving MCPPreparationPhase = iota + 1
	MCPInstalling
	MCPVerifying
)

type MCPReview struct {
	Progress    <-chan MCPPreparation
	Ref, Server string
	Action      MCPAction
	Details     []string
	Items       []uint16
}
type MCPReceipt struct {
	RequestID  RequestID
	Generation uint64
	Action     MCPAction
}
