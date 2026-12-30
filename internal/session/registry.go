package session

// Cardinality 描述当前 kind 在一个 thread 中的出现次数约束。
type Cardinality string

const (
	CardinalityExactlyOne Cardinality = "exactly_one"
	CardinalityMany       Cardinality = "many"
)

// Placement 描述记录在 Session lifecycle 中允许出现的位置。
type Placement string

const (
	PlacementBackgroundFinish   Placement = "background_finish"
	PlacementHookRun            Placement = "hook_run"
	PlacementCompactionStart    Placement = "compaction_start"
	PlacementCompactionHook     Placement = "compaction_hook"
	PlacementCompactionTerminal Placement = "compaction_terminal"
	PlacementSessionStartHook   Placement = "session_start_hook"
	PlacementInitialMetadata    Placement = "initial_metadata"
	PlacementIdleThread         Placement = "idle_thread"
	PlacementTurnStart          Placement = "turn_start"
	PlacementActiveTurn         Placement = "active_turn"
	PlacementTurnTerminal       Placement = "turn_terminal"
)

// Descriptor 是一种已知 event kind 的唯一当前语义声明。
type Descriptor struct {
	Kind        EventKind
	Cardinality Cardinality
	Placement   Placement
}

func descriptorByKind(kind EventKind) (Descriptor, bool) {
	switch kind {
	case EventHookRunStarted, EventHookRunFinished:
		return Descriptor{Kind: kind, Cardinality: CardinalityMany, Placement: PlacementHookRun}, true
	case EventSessionStartHookPlanned, EventSessionStartHookStarted, EventSessionStartHookFinished, EventSessionStartHookClosed:
		return Descriptor{Kind: kind, Cardinality: CardinalityMany, Placement: PlacementSessionStartHook}, true
	case EventPromptSubmitHookPlanned, EventPromptSubmitHookDecided, EventPromptSubmitHookClosed,
		EventTurnStopHookPlanned, EventTurnStopHookDecided, EventToolPostHookPlanned, EventToolPostHookCompleted, EventToolHookGatePlanned, EventHookExecutionStarted, EventHookExecutionFinished, EventToolHookGateDecided:
		return Descriptor{Kind: kind, Cardinality: CardinalityMany, Placement: PlacementActiveTurn}, true
	case EventCompactionStarted, EventForkSummaryStarted:
		return Descriptor{Kind: kind, Cardinality: CardinalityMany, Placement: PlacementCompactionStart}, true
	case EventPreCompactHookStarted, EventPreCompactHookFinished, EventPreCompactHookDecided,
		EventPostCompactHookStarted, EventPostCompactHookFinished, EventPostCompactHookClosed:
		return Descriptor{Kind: kind, Cardinality: CardinalityMany, Placement: PlacementCompactionHook}, true
	case EventCompactionCompleted, EventCompactionFailed, EventForkSummaryFinished:
		return Descriptor{Kind: kind, Cardinality: CardinalityMany, Placement: PlacementCompactionTerminal}, true
	case EventAgentFinished:
		return Descriptor{Kind: kind, Cardinality: CardinalityExactlyOne, Placement: PlacementIdleThread}, true
	case EventAgentCreated, EventSessionMeta, EventThreadMeta, EventThreadSummaryForked:
		return Descriptor{Kind: kind, Cardinality: CardinalityExactlyOne, Placement: PlacementInitialMetadata}, true
	case EventThreadForked:
		return Descriptor{Kind: kind, Cardinality: CardinalityExactlyOne, Placement: PlacementIdleThread}, true
	case EventSessionTitleUpdated:
		return Descriptor{Kind: kind, Cardinality: CardinalityMany, Placement: PlacementIdleThread}, true
	case EventTurnStarted:
		return Descriptor{
			Kind:        EventTurnStarted,
			Cardinality: CardinalityMany, Placement: PlacementTurnStart,
		}, true
	case EventProviderNativeCommit:
		return Descriptor{
			Kind:        EventProviderNativeCommit,
			Cardinality: CardinalityMany, Placement: PlacementActiveTurn,
		}, true
	case EventTurnInputsCommitted:
		return Descriptor{Kind: EventTurnInputsCommitted, Cardinality: CardinalityMany, Placement: PlacementActiveTurn}, true
	case EventSampleUsage:
		return Descriptor{
			Kind:        EventSampleUsage,
			Cardinality: CardinalityMany, Placement: PlacementActiveTurn,
		}, true
	case EventToolBatchRejected:
		return Descriptor{Kind: EventToolBatchRejected, Cardinality: CardinalityMany, Placement: PlacementActiveTurn}, true
	case EventToolCallReady:
		return Descriptor{
			Kind:        EventToolCallReady,
			Cardinality: CardinalityMany, Placement: PlacementActiveTurn,
		}, true
	case EventToolExecutionStarted:
		return Descriptor{
			Kind:        EventToolExecutionStarted,
			Cardinality: CardinalityMany, Placement: PlacementActiveTurn,
		}, true
	case EventToolApprovalDecided:
		return Descriptor{Kind: EventToolApprovalDecided, Cardinality: CardinalityMany, Placement: PlacementActiveTurn}, true
	case EventBackgroundAgentFinished, EventBackgroundExecFinished:
		return Descriptor{Kind: kind, Cardinality: CardinalityMany, Placement: PlacementBackgroundFinish}, true
	case EventToolCallResult:
		return Descriptor{
			Kind:        EventToolCallResult,
			Cardinality: CardinalityMany, Placement: PlacementActiveTurn,
		}, true
	case EventTurnCompleted:
		return Descriptor{
			Kind:        EventTurnCompleted,
			Cardinality: CardinalityMany, Placement: PlacementTurnTerminal,
		}, true
	case EventTurnFailed:
		return Descriptor{
			Kind:        EventTurnFailed,
			Cardinality: CardinalityMany, Placement: PlacementTurnTerminal,
		}, true
	default:
		return Descriptor{}, false
	}
}
