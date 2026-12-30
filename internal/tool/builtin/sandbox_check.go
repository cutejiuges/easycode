package builtin

// SandboxEvidence 只包含一次固定检查所得的有限事实。普通工具不生成、存储或消费本报告。
type SandboxEvidence struct {
	Installation                         InstallationKind
	Isolation                            IsolationKind
	Rule, Tool                           ComponentState
	Stage                                CheckStage
	Shell                                ShellState
	ExitCode                             int
	ExitKnown, Uncertain, CleanupUnknown bool
}

type InstallationKind uint8

const (
	UncheckedInstall InstallationKind = iota
	UserInstall
	PackageInstall
	SystemInstall
	OtherInstall
)

type IsolationKind uint8

const (
	NoIsolationSelected IsolationKind = iota
	NativeIsolation
	DistributionIsolation
)

type ComponentState uint8

const (
	NotChecked ComponentState = iota
	Missing
	Observed
)

type ShellState uint8

const (
	NotStarted ShellState = iota
	StartUnknown
	Started
)

type CheckStage uint8

const (
	CheckNotRun CheckStage = iota
	CheckUnsupported
	CheckAccount
	CheckWorkspace
	CheckProgram
	CheckSources
	CheckPreparation
	CheckHandoff
	CheckView
	CheckLaunch
	CheckExit
)
