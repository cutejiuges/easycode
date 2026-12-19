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

// HookDiagnostic 只携带来源身份和安全分类。
type HookDiagnostic struct {
	Source HookSource
	Code   HookCode
}

// HookListEntry 是不触发 I/O 的本地检查状态投影。
type HookListEntry struct {
	Declaration HookDeclaration
	State       string
	Code        HookCode
	Delegated   bool
	Activity    HookActivitySummary
}

// HookSnapshot 持有不可变配置；授权由 Runtime 另行持有。
type HookSnapshot struct {
	declarations []HookDeclaration
	diagnostics  []HookDiagnostic
}

func NewHookSnapshot(ds []HookDeclaration, diagnostics []HookDiagnostic) (HookSnapshot, error) {
	if len(ds) > MaxHooks || len(diagnostics) > 2 {
		return HookSnapshot{}, HookConfigInvalid
	}
	var order hookOrder
	counts := make(map[HookSource]int)
	for _, d := range ds {
		if d.Validate() != nil || !order.accept(d.Reference) {
			return HookSnapshot{}, HookConfigInvalid
		}
		counts[d.Reference.Source]++
	}
	diagnosticSeen := make(map[HookSource]bool)
	for _, d := range diagnostics {
		if !d.Source.Valid() || d.Source == HookSourcePlugin || d.Code != HookConfigInvalid || diagnosticSeen[d.Source] || counts[d.Source] != 0 {
			return HookSnapshot{}, HookConfigInvalid
		}
		diagnosticSeen[d.Source] = true
	}
	return HookSnapshot{append([]HookDeclaration(nil), ds...), append([]HookDiagnostic(nil), diagnostics...)}, nil
}
func (s HookSnapshot) Declarations() []HookDeclaration {
	return append([]HookDeclaration(nil), s.declarations...)
}
func (s HookSnapshot) Diagnostics() []HookDiagnostic {
	return append([]HookDiagnostic(nil), s.diagnostics...)
}
func (s HookSnapshot) Clone() HookSnapshot {
	s.declarations = s.Declarations()
	s.diagnostics = s.Diagnostics()
	return s
}

// Enabled 按本次激活的停用项过滤，完整快照仍供审查与恢复使用。
func (s HookSnapshot) Enabled(disabled map[string]bool) HookSnapshot {
	if len(disabled) == 0 {
		return s
	}
	ds := make([]HookDeclaration, 0, len(s.declarations))
	for _, d := range s.declarations {
		if !disabled[d.Reference.Key()] {
			ds = append(ds, d)
		}
	}
	s.declarations = ds
	return s
}
func (s HookSnapshot) Match(event HookEvent, cap HookCapability) ([]HookDeclaration, error) {
	if event.targetKind() != HookTargetToolCall || !cap.Valid() {
		return nil, HookConfigInvalid
	}
	return s.match(event, func(scope HookScope) bool { return scope.Matches(cap) })
}

// StopChecks 返回完整冻结的完成检查；坏来源不能以部分配置放行。
func (s HookSnapshot) StopChecks() ([]HookDeclaration, error) {
	return s.match(HookStop, nil)
}

// UserPromptSubmitChecks 选择完整冻结的对话提交检查，不按正文匹配。
func (s HookSnapshot) UserPromptSubmitChecks() ([]HookDeclaration, error) {
	return s.match(HookUserPromptSubmit, nil)
}

// PreCompactChecks 只选择对应触发方式的声明，沿用冻结来源与共享匹配上限。
func (s HookSnapshot) PreCompactChecks(trigger CompactionTrigger) ([]HookDeclaration, error) {
	return s.compactionChecks(HookPreCompact, trigger)
}

// PostCompactChecks 只选择成功检查点所属触发方式的冻结声明。
func (s HookSnapshot) PostCompactChecks(trigger CompactionTrigger) ([]HookDeclaration, error) {
	return s.compactionChecks(HookPostCompact, trigger)
}

// SessionStartChecks 按实际会话来源选择完整的冻结命令。
func (s HookSnapshot) SessionStartChecks(source SessionStartSource) ([]HookDeclaration, error) {
	if !source.Valid() {
		return nil, HookConfigInvalid
	}
	return s.match(HookSessionStart, func(scope HookScope) bool { return scope.MatchesSessionStart(source) })
}

func (s HookSnapshot) compactionChecks(event HookEvent, trigger CompactionTrigger) ([]HookDeclaration, error) {
	if trigger != CompactionManual && trigger != CompactionAuto {
		return nil, HookConfigInvalid
	}
	return s.match(event, func(scope HookScope) bool { return scope.MatchesCompaction(trigger) })
}

func (s HookSnapshot) match(event HookEvent, matches func(HookScope) bool) ([]HookDeclaration, error) {
	checks, _, err := s.selectModes(event, matches, true)
	return checks, err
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
