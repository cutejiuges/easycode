package domain

// HookActivitySummary 仅在当前实例展示安全的检查状态。
type HookActivitySummary struct {
	Phase, Target, Detail, RunID string
	Code                         HookCode
}

// ObservationTarget 绑定本次观察的规范输入摘要，不参与会话历史。
type ObservationTarget struct {
	Event HookEvent `json:"event"`
	Key   string    `json:"key"`
}

func (v ObservationTarget) Validate() error {
	if !v.Event.Observer() || !ValidHookDigest(v.Key) {
		return HookConfigInvalid
	}
	return nil
}
func NewObservationTarget(o ObservationTarget) (HookTarget, error) {
	t := HookTarget{kind: HookTargetObservation, observation: o}
	return t, t.Validate()
}

type observationTargetWire struct {
	Kind        HookTargetKind    `json:"kind"`
	Observation ObservationTarget `json:"observation"`
}
type observationScopeWire struct {
	Kind    HookTargetKind `json:"kind"`
	Event   HookEvent      `json:"event"`
	Matcher string         `json:"matcher"`
}

func (s HookSnapshot) HasAsync(event HookEvent) bool {
	for _, d := range s.declarations {
		if d.Reference.Event == event && d.Reference.Async {
			return true
		}
	}
	return false
}
func (s HookSnapshot) MatchesTool(capability HookCapability) bool {
	for _, d := range s.declarations {
		if d.Scope.Matches(capability) {
			return true
		}
	}
	return false
}

// MatchesObservation 让提醒、分派与实际启动共用同一字面范围。
func (scope HookScope) MatchesObservation(event HookEvent, filter string) bool {
	return scope.observer == event && event.validFilter(filter) && (scope.filter == "*" || scope.filter == filter)
}

// MatchesScope 在实际启动前按冻结输入复核声明范围。
func (v HookInput) MatchesScope(scope HookScope, target HookTarget) bool {
	if !scope.ValidFor(v.Event) || !target.ValidFor(v.Event) {
		return false
	}
	switch target.kind {
	case HookTargetToolCall:
		return scope.Matches(target.capability)
	case HookTargetCompaction:
		return scope.MatchesCompaction(target.scope.Trigger)
	case HookTargetSessionStart:
		return scope.MatchesSessionStart(target.sessionStart.Source)
	case HookTargetObservation:
		return v.observation != nil && scope.MatchesObservation(v.Event, v.observation.filter)
	default:
		return true
	}
}

// SelectChecks 一次选择事件的全部匹配项，检查总数后再按执行方式分派。
func (s HookSnapshot) SelectChecks(input HookInput, target HookTarget) (syncChecks, asyncChecks []HookDeclaration, err error) {
	if !input.MatchesTarget(target) {
		return nil, nil, HookConfigInvalid
	}
	return s.selectModes(input.Event, func(scope HookScope) bool {
		return input.MatchesScope(scope, target)
	}, false)
}

func (s HookSnapshot) selectModes(event HookEvent, matches func(HookScope) bool, syncOnly bool) (syncChecks, asyncChecks []HookDeclaration, err error) {
	if len(s.diagnostics) > 0 {
		return nil, nil, HookConfigInvalid
	}
	count := 0
	for _, d := range s.declarations {
		if d.Reference.Event != event || matches != nil && !matches(d.Scope) {
			continue
		}
		count++
		if !d.Reference.Async {
			syncChecks = append(syncChecks, d)
		} else if !syncOnly {
			asyncChecks = append(asyncChecks, d)
		}
	}
	// 纯后台超额只在派发时诊断，不能影响原本没有同步检查的业务决定。
	if count > MaxHookMatches && (!syncOnly || len(syncChecks) > 0) {
		return nil, nil, HookMatchLimit
	}
	return syncChecks, asyncChecks, nil
}

// NewIndependentHookIdentity 只为单独接纳的后台命令或实例观察生成身份。
func NewIndependentHookIdentity(target HookTarget, ref HookReference, activation string, ordinal int) (HookRunIdentity, error) {
	if ref.Validate() != nil || !ref.Async && !ref.Event.Observer() || activation == "" {
		return HookRunIdentity{}, HookConfigInvalid
	}
	id, err := newHookRunIdentity(target, ref.Event, HookDigest([]byte(activation+":"+ref.Key())), ordinal)
	id.Async = ref.Async
	return id, err
}
