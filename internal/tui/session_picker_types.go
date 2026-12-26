package tui

import (
	"time"

	"easycode/internal/domain"
)

// SessionEntry 是选择器允许展示和搜索的元数据。
type SessionEntry struct {
	ServiceMatched   bool
	ThreadID         domain.ThreadID
	ParentThreadID   domain.ThreadID
	UpdatedAt        time.Time
	Title            domain.SessionTitle
	Family           domain.ProviderFamily
	Wire, Model, CWD string
}

// PreviewMessage 保留原始消息身份以及展示截断状态。
type PreviewMessage struct {
	Files     domain.FileSummary
	TurnID    domain.TurnID
	Message   domain.SemanticMessage
	Truncated bool
}

// SessionPreview 仅供当前预览展示，不是恢复事实源。
type SessionPreview struct {
	Title                 domain.SessionTitle
	ParentThreadID        domain.ThreadID
	Messages              []PreviewMessage
	Incomplete, Truncated bool
}

// PickerOperation 区分启动选择器与交互会话支持的操作。
type PickerOperation uint8

const (
	PickerList PickerOperation = iota + 1
	PickerRefresh
	PickerPreview
	PickerResume
	PickerOpen
	PickerBranch
	PickerRewind
	PickerFresh
	PickerSelectModel
	PickerReviewTransfer
	PickerReviewSummary
	PickerGenerateSummary
)

// CreatesJournal 表示本次请求会发布新的正式日志。
func (op PickerOperation) CreatesJournal() bool {
	return op == PickerBranch || op == PickerFresh
}

// PreparesJournal 包含创建本身和创建前独占的选择、回溯、授权步骤。
// 是否需要占用会话交接许可由宿主单独决定。
func (op PickerOperation) PreparesJournal() bool {
	return op.CreatesJournal() || op == PickerRewind || op.ModelStep()
}

// ModelStep 包含模型选择器的准备步骤，创建仍走已有的交接路径。
func (op PickerOperation) ModelStep() bool {
	switch op {
	case PickerSelectModel, PickerReviewTransfer, PickerReviewSummary, PickerGenerateSummary:
		return true
	}
	return false
}

// RewindSelection 标识所选的完整回合及其首条已提交输入。
type RewindSelection struct {
	TurnID  domain.TurnID
	InputID domain.InputID
}

// RewindEntry 是历史选择器的有界候选投影。
type RewindEntry struct {
	RewindSelection
	Number            uint64
	Summary           string
	HasMultipleInputs bool
}

// RewindDraft 是激活历史分支后交付的原始输入及显式 Skill 标记。
type RewindDraft struct {
	Text     string
	HasSkill bool
}

// SessionPageSize 是交互选择器每次取回的最多行数。
const SessionPageSize = 50

// SessionSelection 以观察和匹配请求号绑定一次检索、取页或行操作。
// MatchID 为零时按 Search 和 Preferred 筛选，否则 Position 表示页起点或目标行。
type SessionSelection struct {
	SnapshotID, MatchID uint64
	Search              string
	Preferred           domain.ThreadID
	Position            int
}

// ModelProfile 仅供界面辨认声明，字段由宿主按各自展示规则投影。
type ModelProfile struct {
	Name, Provider, Model     string
	Effort, Window, Transport string
	Default                   bool
}

// ModelSelection 只展示受限来源，提交时由宿主按准备请求身份核对真实目标。
type ModelSelection struct {
	Target                     ModelProfile
	Origin, SourceOrigin, Wire string
	MayTransfer, MaySummarize  bool
	SourceSeq                  uint64
	TargetThread               domain.ThreadID
}

// PickerRequest 将请求身份、范围和目标绑定在一起。
type PickerRequest struct {
	Profile          string
	ModelSelectionID uint64
	ID               uint64
	Operation        PickerOperation
	All              bool
	List             SessionSelection
	Source           domain.ThreadID
	ThreadID         domain.ThreadID
	Title            domain.SessionTitle
	BrowseID         uint64
	RewindSelection  RewindSelection
}

// PickerStage 区分查询结果、待接管候选和宿主完成后的交付。
type PickerStage uint8

const (
	PickerCompleted PickerStage = iota
	PickerPrepared
	PickerActivated
	PickerCancelled
	PickerProgress
)

// CreationPublication 区分新根和分支创建的持久化结果。
type CreationPublication uint8

const (
	CreationNotPublished CreationPublication = iota
	CreationPublished
	CreationPublicationUncertain
)

// SummaryReview 只在源交接的本次准备中展示。零值正文表示仍须独立确认计费。
type SummaryReview struct {
	Text                  domain.ContextSummary
	Generated, Supplement bool
}

// SummaryProgress 不包含模型响应或目标凭据。
type SummaryProgress struct {
	ID         domain.CompactionID
	Generating bool
}

// PickerResult 是宿主已完成操作的投影，不携带存储句柄。
type PickerResult struct {
	Selection           ModelSelection
	Summary             SummaryReview
	Progress            SummaryProgress
	SummaryObserved     bool
	ActivatedConfig     *PickerConfig
	Request             PickerRequest
	Stage               PickerStage
	Entries             []SessionEntry
	Start, Selected     int
	ScopeCount, Total   int
	HasMore             bool
	Warning             string
	Preview             SessionPreview
	Chat                *Model
	Error               string
	Fatal               bool
	DirectoryMismatch   bool
	CreatedThreadID     domain.ThreadID
	CreatedSessionID    domain.SessionID
	SourceCWD           string
	CreationPublication CreationPublication
	RewindEntries       []RewindEntry
	RewindDraft         RewindDraft
}

// PickerHost 只向界面提供操作接收、结果和资源接收确认。
type PickerHost interface {
	Submit(PickerRequest) bool
	Results() <-chan PickerResult
	CancelPending()
	Accept(uint64) bool
	Stop()
}

// InteractivePickerHost 额外负责取消聊天内切换并确认候选与许可的清理。
type InteractivePickerHost interface {
	PickerHost
	CancelResume(PickerRequest)
}
