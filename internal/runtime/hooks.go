package runtime

import (
	"context"
	"crypto/rand"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

// HookRunner 只执行已获准入的命令。业务检查须先持久化，纯观察只在实例内准入。
type HookRunner interface {
	Preflight(context.Context) domain.HookCode
	Run(context.Context, domain.HookRunIdentity, domain.HookDeclaration, domain.HookInput, time.Duration) domain.HookExecution
}

// hookExecutionConfig 将本次操作启用的声明和执行策略一起冻结。信任在准入点复核。
type hookExecutionConfig struct {
	snapshot         domain.HookSnapshot
	cleanupUncertain *atomic.Bool
	runner           HookRunner
	workspace        string
	availability     domain.HookCode
	now              func() time.Time
}

func (r *Runtime) captureHookExecution() hookExecutionConfig {
	h := &r.hooks
	h.mu.Lock()
	defer h.mu.Unlock()
	return hookExecutionConfig{
		snapshot: h.snapshot.Enabled(h.disabled), cleanupUncertain: &h.cleanupUncertain,
		runner: h.runner, workspace: h.workspace, availability: h.availability, now: h.now,
	}
}

// beginSynchronousCheck 在启动事实和通知完成后复核执行资格。此时失败只保留已确认的前缀。
// 返回的动作只在对应 finished 已提交后发布本次检查结果。
func (r *Runtime) beginSynchronousCheck(id domain.HookRunIdentity, d domain.HookDeclaration) (func(domain.HookRunResult), error) {
	if err := r.requireExecution(); err != nil {
		return nil, err
	}
	b := &r.background
	job := &hookJob{id: id, declaration: d}
	b.syncStatus(job, "running", domain.HookOK)
	return func(result domain.HookRunResult) {
		phase := "failed"
		switch result.Status {
		case domain.HookContinue:
			phase = "completed"
			if id.Event == domain.HookPermissionRequest && result.Permission == domain.HookPermissionAllow {
				job.detail = "Suggested allow."
			}
		case domain.HookBlock:
			phase = "blocked"
		case domain.HookCancel:
			phase = "cancelled"
		}
		b.syncStatus(job, phase, result.Code)
	}, nil
}

// preflight 统一检查平台能力和实例清理状态，再向执行器核实现场条件。
func (cfg hookExecutionConfig) preflight(ctx context.Context) domain.HookCode {
	if cfg.availability != domain.HookOK {
		return cfg.availability
	}
	if cfg.cleanupUncertain.Load() {
		return domain.HookSandboxUnavailable
	}
	return cfg.runner.Preflight(ctx)
}

// runTimedHook 是一次命令的执行边界。所有者分别管理同步预算或异步期限。
// 并行检查可能在预检和执行之间报告清理异常，此时不得再启动进程。
func (cfg hookExecutionConfig) runTimedHook(ctx context.Context, remaining time.Duration, id domain.HookRunIdentity, declaration domain.HookDeclaration, input domain.HookInput) (domain.HookExecution, time.Duration) {
	if cfg.cleanupUncertain.Load() {
		return domain.HookExecution{Result: domain.HookRunResult{Identity: id, Origin: "execution", Status: domain.HookError, Code: domain.HookSandboxUnavailable, CleanupConfirmed: true}}, remaining
	}
	start := cfg.now()
	execution := cfg.runner.Run(ctx, id, declaration, input, min(time.Duration(declaration.Reference.TimeoutSeconds)*time.Second, remaining))
	left := remaining - max(0, cfg.now().Sub(start))
	result := execution.Result
	if _, err := domain.NewHookExecution(result, declaration.Reference.Feedback, execution.Feedback, execution.Replacement); err != nil || result.Identity != id || result.Origin != "execution" {
		execution = domain.HookExecution{Result: domain.HookRunResult{Identity: id, Origin: "execution", Status: domain.HookUncertain, Code: domain.HookOutcomeUncertain}}
	}
	if execution.Result.Status == domain.HookUncertain {
		cfg.cleanupUncertain.Store(true)
	}
	return execution, left
}

type hookTrustWait struct {
	request   protocol.HookTrustRequestedPayload
	turn      domain.TurnID
	cancelled <-chan struct{}
	decision  protocol.HookTrustDecision
	resolved  bool
	done      chan struct{}
}
type hookState struct {
	cleanupUncertain    atomic.Bool
	mu                  sync.Mutex
	snapshot            domain.HookSnapshot
	catalog             *HookCatalog
	version             protocol.HookGeneration
	disabled, delegated map[string]bool
	runner              HookRunner
	workspace           string
	availability        domain.HookCode
	trust               map[string]protocol.HookTrustDecision
	wait                *hookTrustWait
	now                 func() time.Time
}

// InstallHooks 在离线恢复之后、宿主 Start 之前安装未来调用的冻结来源。
func (r *Runtime) InstallHooks(snapshot domain.HookSnapshot, runner HookRunner, workspace string, availability domain.HookCode) error {
	return r.InstallHookCatalog(NewHookCatalog(snapshot, nil), runner, workspace, availability)
}

// InstallHookCatalog 从宿主当前快照初始化全新的实例授权边界。
func (r *Runtime) InstallHookCatalog(catalog *HookCatalog, runner HookRunner, workspace string, availability domain.HookCode) error {
	if r == nil || !r.beginPreparation() {
		return fault.New(fault.CodeInvalidConfiguration, "session preparation is closed")
	}
	defer r.endPreparation()
	if catalog == nil || r.active.Load() || runner == nil || !filepath.IsAbs(workspace) || !availability.Valid() {
		return fault.New(fault.CodeInvalidConfiguration, "invalid hook installation")
	}
	snapshot := catalog.snapshot.Load()
	s, err := domain.NewHookSnapshot(snapshot.Declarations(), snapshot.Diagnostics())
	if err != nil {
		return err
	}
	if err := r.checkHookBindings(s, availability, r.sessionStartSource); err != nil {
		return err
	}
	activation := domain.HookDigest([]byte(rand.Text()))
	r.hooks.mu.Lock()
	defer r.hooks.mu.Unlock()
	r.hooks.snapshot = s
	r.hooks.catalog = catalog
	r.hooks.version = protocol.HookGeneration{Activation: activation, Generation: 1}
	r.hooks.disabled = make(map[string]bool)
	r.hooks.delegated = make(map[string]bool)
	r.hooks.runner = runner
	r.hooks.workspace = workspace
	r.hooks.availability = availability
	r.hooks.trust = make(map[string]protocol.HookTrustDecision)
	r.hooks.now = time.Now
	return nil
}

// HookEntries 返回本地只读投影，不读取来源或执行能力检查。
func (r *Runtime) HookEntries() []domain.HookListEntry {
	return r.hookView().Entries
}

func (r *Runtime) hookView() protocol.HookView {
	r.hooks.mu.Lock()
	version := r.hooks.version
	var out []domain.HookListEntry
	for _, d := range r.hooks.snapshot.Declarations() {
		entry := domain.HookListEntry{Declaration: d, State: "untrusted", Code: domain.HookOK}
		key := d.Reference.Key()
		entry.Delegated = r.hooks.delegated[key]
		if r.hooks.cleanupUncertain.Load() {
			entry.State = "unsupported"
			entry.Code = domain.HookOutcomeUncertain
		} else if r.hooks.disabled[key] {
			entry.State = "disabled"
		} else if r.hooks.availability != domain.HookOK {
			entry.State = "unsupported"
			entry.Code = r.hooks.availability
		} else {
			switch r.hooks.trust[key] {
			case protocol.HookTrustSession:
				entry.State = "trusted"
			case protocol.HookTrustDeny:
				entry.State = "denied"
			}
		}
		out = append(out, entry)
	}
	for _, d := range r.hooks.snapshot.Diagnostics() {
		out = append(out, domain.HookListEntry{Declaration: domain.HookDeclaration{Reference: domain.HookReference{Source: d.Source}}, State: "invalid", Code: d.Code})
	}
	r.hooks.mu.Unlock()
	for i := range out {
		if out[i].State != "invalid" {
			out[i].Activity = r.hookActivity(out[i].Declaration.Reference)
		}
	}
	return protocol.HookView{Version: version, Entries: out, Busy: r.active.Load() || r.hookWorkBusy()}
}
