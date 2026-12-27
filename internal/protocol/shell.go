package protocol

import (
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

const (
	CommandWatchCommands      CommandKind = "watch_commands"
	CommandBackgroundExec     CommandKind = "background_exec"
	CommandStopBackgroundExec CommandKind = "stop_background_exec"
	EventCommandUpdate        EventKind   = "command_update"
)

// ShellTarget 指向本次挂载内唯一一次执行，不包含系统进程号。
type ShellTarget struct {
	Activation RequestID        `json:"activation"`
	Session    domain.SessionID `json:"session"`
	Thread     domain.ThreadID  `json:"thread"`
	Turn       domain.TurnID    `json:"turn"`
	Invocation string           `json:"invocation"`
	Started    uint64           `json:"started"`
}

func (t ShellTarget) valid() bool {
	return t.Activation.Valid() && t.Session.Valid() && t.Thread.Valid() && t.Turn.Valid() && validUUIDv7Text(t.Invocation) && t.Started > 0
}

func NewWatchCommandsCommand(id RequestID) (Command, error) {
	c := Command{kind: CommandWatchCommands, requestID: id}
	return c, c.Validate()
}
func NewBackgroundExecCommand(id RequestID, t ShellTarget) (Command, error) {
	c := Command{kind: CommandBackgroundExec, requestID: id, shell: t}
	return c, c.Validate()
}
func NewStopBackgroundExecCommand(id RequestID, t ShellTarget) (Command, error) {
	c := Command{kind: CommandStopBackgroundExec, requestID: id, shell: t}
	return c, c.Validate()
}
func (c Command) ShellTarget() ShellTarget { return c.shell }

type ShellPhase string

const (
	ShellOffered      ShellPhase = "available"
	ShellTransferring ShellPhase = "transferring"
	ShellRunning      ShellPhase = "running"
	ShellStopping     ShellPhase = "stopping"
	ShellDraining     ShellPhase = "draining"
	ShellSaving       ShellPhase = "saving"
)

// ShellActivity 仅为当前项提供受限尾部。命令全文由宿主按调用身份查阅。
type ShellActivity struct {
	Target   ShellTarget         `json:"target"`
	Phase    ShellPhase          `json:"phase"`
	Waiting  bool                `json:"waiting"`
	Progress ToolActivityPayload `json:"progress"`
}

// CommandUpdatePayload 的结算序号只在持久化和安装完成后推进。
type CommandUpdatePayload struct {
	Revision uint64         `json:"revision"`
	Finished uint64         `json:"finished"`
	Current  *ShellActivity `json:"current,omitempty"`
}

func (p CommandUpdatePayload) validate(s domain.SessionID, t domain.ThreadID) error {
	if !s.Valid() || !t.Valid() || p.Revision == 0 {
		return fmt.Errorf("invalid command observation")
	}
	a := p.Current
	if a == nil {
		return nil
	}
	if !a.Target.valid() || a.Target.Started <= p.Finished || a.Target.Session != s || a.Target.Thread != t || a.Target.Invocation != a.Progress.InvocationID || a.Progress.Tool != ToolShell || validateToolActivity(a.Progress, EventToolProgress) != nil {
		return fmt.Errorf("invalid command activity")
	}
	switch a.Phase {
	case ShellOffered, ShellTransferring:
		if a.Waiting {
			return fmt.Errorf("unexpected pending mutation")
		}
	case ShellRunning, ShellStopping, ShellDraining, ShellSaving:
	default:
		return fmt.Errorf("invalid command phase")
	}
	return nil
}
func NewCommandUpdateItem(id RequestID, s domain.SessionID, t domain.ThreadID, p CommandUpdatePayload) (ControlItem, error) {
	if !id.Valid() || p.validate(s, t) != nil {
		return ControlItem{}, fmt.Errorf("invalid command update")
	}
	e := newEvent(EventCommandUpdate)
	e.SessionID, e.ThreadID = s, t
	raw, err := codec.MarshalStable(p)
	if err != nil {
		return ControlItem{}, err
	}
	e.Payload = raw
	return ControlItem{kind: ControlItemContextEvent, requestID: id, event: e}, nil
}
func DecodeCommandUpdate(e Event) (CommandUpdatePayload, error) {
	var p CommandUpdatePayload
	if e.Kind != EventCommandUpdate || e.TurnID != "" || e.ItemID != "" || e.CompactionID != "" || e.CallID != "" || e.Timestamp.IsZero() || codec.ValidateBoundedJSON(e.Payload, 64<<10, 8, true) != nil || codec.UnmarshalRecord(e.Payload, &p) != nil {
		return p, fmt.Errorf("invalid command update encoding")
	}
	return p, p.validate(e.SessionID, e.ThreadID)
}

// CommandQuery 同时取得当前列表和从已读序号开始的一页本地通知。
type CommandQuery struct {
	ThreadID       domain.ThreadID
	Active         string
	After, Through uint64
}

const RecentCommands = 8

type CommandRow struct {
	Call    TranscriptListItem
	Command string
}
type CommandPage struct {
	Rows, Notices []CommandRow
}
