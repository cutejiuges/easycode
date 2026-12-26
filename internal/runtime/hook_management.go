package runtime

import (
	"context"
	"maps"
	"slices"
	"sync/atomic"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

// HookCatalog 由一个交互宿主持有；只发布冻结配置，不在激活之间共享授权。
type HookCatalog struct {
	snapshot atomic.Pointer[domain.HookSnapshot]
	capture  func(context.Context) (domain.HookSnapshot, []string, error)
}

func NewHookCatalog(initial domain.HookSnapshot, capture func(context.Context) (domain.HookSnapshot, []string, error)) *HookCatalog {
	c := &HookCatalog{capture: capture}
	c.snapshot.Store(&initial)
	return c
}

// HookView 在浏览和状态刷新时仅读内存。实际操作由控制循环重新核对。
func (s *ChatSession) HookView() protocol.HookView {
	v := s.runtime.hookView()
	s.mu.Lock()
	v.Busy = v.Busy || !s.runningLocked() || !s.interactive || s.appendAdmissions != 0 || s.workModePending || s.resumePermit != nil
	s.mu.Unlock()
	return v
}

type hookChange struct {
	permit    *ResumePermit
	candidate domain.HookSnapshot
}

func (request loopCommandRequest) controlsHooks(p *ResumePermit) bool {
	return p != nil && p.intent == hookAdministration && request.command.Kind() == protocol.CommandManageHooks && request.hookChange != nil && request.hookChange.permit == p
}

// ManageHooks 在同一空闲许可内读取候选和提交，禁止外部命令携带候选配置或绕开交接检查。
func (s *ChatSession) ManageHooks(ctx context.Context, command protocol.Command) (protocol.HookReceipt, error) {
	control := command.HookControl()
	reply := protocol.HookReceipt{RequestID: command.RequestID(), Expected: control.Expected}
	if ctx == nil || command.Kind() != protocol.CommandManageHooks || command.Validate() != nil {
		return reply, fault.New(fault.CodeInvalidInput, "invalid hook operation")
	}
	if s.runtime.active.Load() || s.runtime.hookWorkBusy() {
		return reply, fault.New(fault.CodeSessionBusy, "session is not idle for hook management")
	}
	permit, err := s.reserveIdle(ctx, hookAdministration)
	if err != nil {
		return reply, err
	}
	defer permit.Release(context.Background())
	r := s.runtime
	r.hooks.mu.Lock()
	version, catalog, before := r.hooks.version, r.hooks.catalog, r.hooks.snapshot
	r.hooks.mu.Unlock()
	if version != control.Expected || catalog == nil {
		return reply, fault.New(fault.CodeInvalidInput, "hook selection expired")
	}
	change := &hookChange{permit: permit}
	if control.Action == protocol.HookReload {
		if catalog.capture == nil {
			return reply, fault.New(fault.CodeInvalidConfiguration, "hook reload unavailable")
		}
		candidate, invalid, loadErr := catalog.capture(ctx)
		if ctx.Err() != nil {
			return reply, ctx.Err()
		}
		for _, id := range invalid {
			reply.Sources = append(reply.Sources, "plugin:"+id)
		}
		for _, d := range candidate.Diagnostics() {
			reply.Sources = append(reply.Sources, string(d.Source))
		}
		if loadErr != nil || len(reply.Sources) != 0 {
			return reply, fault.New(fault.CodeInvalidConfiguration, "hook reload rejected")
		}
		change.candidate = candidate
	}
	if control.Action == protocol.HookReload || control.Action == protocol.HookEnable {
		if err := ctx.Err(); err != nil {
			return reply, err
		}
		if !permit.Valid() {
			return reply, fault.New(fault.CodeSessionBusy, "hook operation rejected")
		}
		if err := r.checkHookChange(control, change.candidate); err != nil {
			return reply, err
		}
	}
	result, err := s.loop.submitRequest(ctx, loopCommandRequest{command: command, hookChange: change, hostStopped: s.stop})
	if err != nil {
		return reply, err
	}
	if result.Status() != protocol.CommandStatusAccepted {
		return reply, fault.New(fault.CodeSessionBusy, "hook operation rejected")
	}
	if control.Action == protocol.HookReload {
		reply.Sources = changedHookSources(before, change.candidate)
	}
	return reply, nil
}

// checkHookChange 在管理许可内预演启用集合，不触碰共享目录、授权或待交付反馈。
func (r *Runtime) checkHookChange(control protocol.HookControl, candidate domain.HookSnapshot) error {
	h := &r.hooks
	h.mu.Lock()
	if control.Action == protocol.HookEnable {
		if _, ok := h.find(control.Reference); !ok || !h.disabled[control.Reference.Key()] || h.cleanupUncertain.Load() || h.availability != domain.HookOK {
			h.mu.Unlock()
			return fault.New(fault.CodeSessionBusy, "hook operation rejected")
		}
	}
	current, availability, disabled := h.snapshot, h.availability, maps.Clone(h.disabled)
	h.mu.Unlock()
	if control.Action == protocol.HookEnable {
		candidate = current
		delete(disabled, control.Reference.Key())
	} else {
		kept := hookReferences(candidate)
		for _, d := range current.Declarations() {
			if _, exists := kept[d.Reference]; !exists {
				delete(disabled, d.Reference.Key())
			}
		}
	}
	return r.checkHookBindings(candidate.Enabled(disabled), availability, r.sessionStartSource)
}

func changedHookSources(before, after domain.HookSnapshot) []string {
	index := func(s domain.HookSnapshot) map[string]string {
		out := make(map[string]string)
		for _, d := range s.Declarations() {
			if d.Delegatable {
				out[d.Reference.SourceID()] = d.Reference.Revision + ":delegatable"
			} else if _, ok := out[d.Reference.SourceID()]; !ok {
				out[d.Reference.SourceID()] = d.Reference.Revision
			}
		}
		for _, d := range s.Diagnostics() {
			out[string(d.Source)] = string(d.Code)
		}
		return out
	}
	old, next := index(before), index(after)
	var changes []string
	for id, v := range old {
		if next[id] != v {
			changes = append(changes, id)
		}
	}
	for id := range next {
		if old[id] == "" {
			changes = append(changes, id)
		}
	}
	slices.Sort(changes)
	return changes
}

// applyHookChange 只在管理许可仍有效的控制循环内调用。反馈另由其所有者在许可释放之前清除。
func (r *Runtime) applyHookChange(control protocol.HookControl, change *hookChange) bool {
	if r.active.Load() || r.hookWorkBusy() {
		return false
	}
	h := &r.hooks
	h.mu.Lock()
	if h.version != control.Expected || h.wait != nil || h.catalog == nil {
		h.mu.Unlock()
		return false
	}
	var drop []domain.HookReference
	if control.Action == protocol.HookReload {
		drop = h.publish(change.candidate)
	} else {
		d, ok := h.find(control.Reference)
		if !ok || !h.manage(d, control.Action) {
			h.mu.Unlock()
			return false
		}
		if control.Action == protocol.HookReset || control.Action == protocol.HookDisable || control.Action == protocol.HookReviewDeny {
			drop = []domain.HookReference{d.Reference}
		}
	}
	h.version.Generation++
	h.mu.Unlock()
	for _, ref := range drop {
		r.dropHookFeedback(ref, control.Action == protocol.HookReload)
	}
	return true
}

func (h *hookState) find(ref domain.HookReference) (domain.HookDeclaration, bool) {
	for _, d := range h.snapshot.Declarations() {
		if d.Reference == ref {
			return d, true
		}
	}
	return domain.HookDeclaration{}, false
}

func (h *hookState) manage(d domain.HookDeclaration, action protocol.HookAction) bool {
	key := d.Reference.Key()
	if h.cleanupUncertain.Load() || h.availability != domain.HookOK || h.disabled[key] != (action == protocol.HookEnable) {
		return false
	}
	switch action {
	case protocol.HookReviewTrust:
		if h.trust[key] == protocol.HookTrustDeny {
			return false
		}
		h.trust[key] = protocol.HookTrustSession
	case protocol.HookReviewDeny:
		h.trust[key] = protocol.HookTrustDeny
		delete(h.delegated, key)
	case protocol.HookReset, protocol.HookDisable, protocol.HookEnable:
		delete(h.trust, key)
		delete(h.delegated, key)
		if action == protocol.HookDisable {
			h.disabled[key] = true
		} else {
			delete(h.disabled, key)
		}
	case protocol.HookDelegate:
		if !d.Delegatable || h.trust[key] != protocol.HookTrustSession {
			return false
		}
		h.delegated[key] = true
	case protocol.HookRevoke:
		if !h.delegated[key] {
			return false
		}
		delete(h.delegated, key)
	default:
		return false
	}
	return true
}

func hookReferences(next domain.HookSnapshot) map[domain.HookReference]bool {
	kept := make(map[domain.HookReference]bool)
	for _, d := range next.Declarations() {
		kept[d.Reference] = d.Delegatable
	}
	return kept
}

func (h *hookState) publish(next domain.HookSnapshot) []domain.HookReference {
	kept := hookReferences(next)
	var drop []domain.HookReference
	for _, old := range h.snapshot.Declarations() {
		key := old.Reference.Key()
		eligible, exists := kept[old.Reference]
		if !eligible {
			delete(h.delegated, key)
		}
		if !exists {
			delete(h.trust, key)
			delete(h.disabled, key)
			drop = append(drop, old.Reference)
		}
	}
	h.snapshot = next
	h.catalog.snapshot.Store(&next)
	return drop
}

func (r *Runtime) hookTrusted(d domain.HookDeclaration) bool {
	return r.hookTrustDecision(d) == protocol.HookTrustSession
}

func (r *Runtime) hookTrustDecision(d domain.HookDeclaration) protocol.HookTrustDecision {
	r.hooks.mu.Lock()
	defer r.hooks.mu.Unlock()
	return r.hooks.trust[d.Reference.Key()]
}
func (r *Runtime) hookDelegated(ref domain.HookReference) bool {
	r.hooks.mu.Lock()
	defer r.hooks.mu.Unlock()
	key := ref.Key()
	return r.hooks.delegated[key] && r.hooks.trust[key] == protocol.HookTrustSession
}
