package runtime

import "easycode/internal/fault"

// 同一会话允许在启动前串行安装和恢复。运行权贯穿空闲期与退出清理，只交接一次。
// active 只描述短期操作，仍供空闲查询、交接许可和工作模式切换使用。
const (
	controlAvailable uint32 = iota
	controlPreparing
	controlRunning
	controlRetired
)

// blockExecution 永久禁止本实例接纳新执行，不更改 writer 的健康状态。
// 已接纳任务仍由原持有者等待，补记和封存资格由提交者依据实际证据判断。
func (r *Runtime) blockExecution() {
	r.executionBlocked.Store(true)
	if r.agent != nil && r.agent.abort != nil {
		r.agent.abort()
	}
}

func (r *Runtime) executionUnavailable() bool {
	return r.executionBlocked.Load() || r.commands.uncertain.Load() || r.journal.Poisoned()
}

// requireExecution 用在新工作交接点。已经接纳的任务仍须由原持有者归还。
func (r *Runtime) requireExecution() error {
	if r.executionUnavailable() {
		return fault.New(fault.CodeSessionWrite, "session cannot continue")
	}
	return nil
}

func (r *Runtime) beginPreparation() bool {
	return r.control.CompareAndSwap(controlAvailable, controlPreparing)
}

func (r *Runtime) endPreparation() {
	r.control.Store(controlAvailable)
}

// claimHealthySession 在独占之后检查前一次恢复留下的状态，失败时不取得清理权。
func (r *Runtime) claimHealthySession(next uint32) error {
	if !r.control.CompareAndSwap(controlAvailable, next) {
		return fault.New(fault.CodeSessionBusy, "runtime control is already claimed")
	}
	if err := r.requireExecution(); err != nil {
		r.control.Store(controlAvailable)
		return err
	}
	return nil
}

// beginRecovery 与启动争用同一个接管点。恢复不建立在线回合。
func (r *Runtime) beginRecovery() error {
	if err := r.claimHealthySession(controlPreparing); err != nil {
		return err
	}
	if !r.active.CompareAndSwap(false, true) {
		r.endPreparation()
		return fault.New(fault.CodeSessionBusy, "conversation already has an active turn")
	}
	return nil
}

func (r *Runtime) endRecovery() {
	r.active.Store(false)
	r.endPreparation()
}
