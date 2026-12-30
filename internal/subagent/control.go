// Package subagent 管理单棵执行树的前台名额和委派额度。
package subagent

import (
	"context"
	"sync"
	"time"

	"easycode/internal/domain"
)

const (
	MaxStarts   = domain.MaxAgentStarts
	TurnTokens  = 262144
	ChildTokens = 131072
	Timeout     = 120 * time.Second
)

// Tree 只由普通根持有。子操作仅取得本次委派，不能继续派生。
type Tree struct {
	parent domain.ThreadID
	mu     sync.Mutex
	active [2]*Reservation
}

// NewTree 将准入范围绑定到当前宿主接管的普通父线程，子线程没有派生权。
func NewTree(parent domain.ThreadID) *Tree { return &Tree{parent: parent} }

// Turn 由根回合持有，所有阶段共用同一账本。
type Turn struct {
	starts int
	used   uint64
	seen   [MaxStarts]Position
}

// Position 用父日志的 ready 序号唯一标识本回合已提交的调用，重入时换子 ID 也不能再次执行。
type Position struct {
	Ready uint64
	Child domain.ThreadID
}

// Reservation 以指针身份阻止过期确认和释放。采样与补差由单个子回合串行执行。
type Reservation struct {
	handed              bool
	tree                *Tree
	turn                *Turn
	position            Position
	index               int
	start               time.Time
	limit               uint64
	confirmed, finished bool
	used                uint64
	pending             uint64
	sealed              <-chan struct{}
	control             ExecutionControl
}

// CanPair 只试算已知首轮成本，零表示无法取得下界。派发前由回合唯一提交者决定分组。
func (t *Tree) CanPair(turn *Turn, first, second uint64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	a, b := shares(TurnTokens - turn.used)
	return t.active == [2]*Reservation{} && turn.starts+2 <= MaxStarts && first > 0 && second > 0 && first <= a && second <= b
}

func shares(left uint64) (uint64, uint64) {
	return min(ChildTokens, left-left/2), min(ChildTokens, left/2)
}

// Reserve 整批保留名额。任何旧批成员仍在关闭时，都不能开始下一批。
func (t *Tree) Reserve(turn *Turn, parent domain.ThreadID, start time.Time, calls ...Position) []*Reservation {
	if parent != t.parent || !parent.Valid() || len(calls) == 0 || len(calls) > len(t.active) {
		return nil
	}
	for i, id := range calls {
		if id.Ready == 0 || !id.Child.Valid() || id.Child == parent || i > 0 && (id.Child == calls[0].Child || id.Ready <= calls[0].Ready) {
			return nil
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.active != [2]*Reservation{} || turn.starts+len(calls) > MaxStarts || turn.used >= TurnTokens {
		return nil
	}
	for _, call := range calls {
		for _, id := range turn.seen[:turn.starts] {
			if id.Child == call.Child || id.Ready == call.Ready {
				return nil
			}
		}
	}
	for i, call := range calls {
		t.active[i] = &Reservation{tree: t, turn: turn, position: call, index: i, start: start, limit: min(ChildTokens, TurnTokens-turn.used)}
	}
	batch := t.active
	return batch[:len(calls)]
}

// Start 返回保留起点，准入等待也计入本项期限。
func (r *Reservation) Start() time.Time { return r.start }

// Deadline 在保留时固定，派发不能刷新时限。
func (r *Reservation) Deadline() time.Time { return r.start.Add(Timeout) }

func (r *Reservation) current() bool { return r.tree.active[r.index] == r }

// Child 是保留时核验过的子身份。
func (r *Reservation) Child() domain.ThreadID { return r.position.Child }

// Blocked 与父 writer 观察同一撤销信号，不等执行上下文的取消传播完成。
func (r *Reservation) Blocked() bool { return signalClosed(r.sealed) }

func signalClosed(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// ExecutionControl 将一次父调用的取消权绑定到已保留的位置，零值表示不能停止。
type ExecutionControl struct {
	Invocation string
	Done       <-chan struct{}
	Cancel     context.CancelFunc
}

// TakeStop 与终态撤销共用树锁。取走后由调用者在锁外立即发出取消。
// 封锁信号先于父执行失效标记到达，须把观察到的封锁一同交回。
func (t *Tree) TakeStop(invocation string, child domain.ThreadID, revoked ...<-chan struct{}) (cancel context.CancelFunc, blocked bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, r := range t.active {
		if r == nil {
			continue
		}
		if r.handed || r.position.Child != child || r.control.Invocation != invocation || r.control.Cancel == nil {
			if r.Blocked() {
				return nil, true
			}
			continue
		}
		for _, signal := range revoked {
			if signalClosed(signal) {
				return nil, false
			}
		}
		if blocked = r.Blocked(); blocked || signalClosed(r.control.Done) || !time.Now().Before(r.Deadline()) {
			return nil, blocked
		}
		cancel = r.control.Cancel
		r.control = ExecutionControl{}
		return cancel, false
	}
	return nil, false
}

// WithdrawStop 在子结论确定时收回停止资格，名额与账本仍由执行者持有。
func (r *Reservation) WithdrawStop() {
	r.tree.mu.Lock()
	r.control = ExecutionControl{}
	r.tree.mu.Unlock()
}

// Confirm 只在父 started 耐久后记一次，交给执行者前固定本批停止信号。
func (r *Reservation) Confirm(sealed <-chan struct{}, control ExecutionControl) bool {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if !r.current() || r.confirmed {
		return false
	}
	if r.index == 1 {
		first := r.tree.active[0]
		if first == nil || !first.confirmed || first.finished || first.used != 0 {
			return false
		}
		first.limit, r.limit = shares(TurnTokens - r.turn.used)
	}
	r.confirmed, r.sealed, r.control = true, sealed, control
	r.turn.seen[r.turn.starts] = r.position
	r.turn.starts++
	return true
}

// Finish 由唯一收尾方调用，禁止重复交付。
func (r *Reservation) Finish() bool {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if !r.current() || !r.confirmed || r.finished {
		return false
	}
	r.finished = true
	r.control = ExecutionControl{}
	return true
}

// Release 在未提交保留被取消或实际执行和资源清理结束后归还名额。
func (r *Reservation) Release() {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if r.current() {
		r.tree.active[r.index] = nil
	}
}

// Charge 在进入采样时一起扣除两层预留。未发起操作从不调用本方法。
func (r *Reservation) Charge(ctx context.Context, input, output uint64) bool {
	done := ctx.Done()
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if !r.current() || !r.confirmed || r.finished || r.pending != 0 {
		return false
	}
	left := min(r.limit-r.used, TurnTokens-r.turn.used)
	if input == 0 || output == 0 || input > left || output > left-input || signalClosed(done) || r.Blocked() {
		return false
	}
	r.pending = input + output
	r.turn.used += r.pending
	r.used += r.pending
	return true
}

// Settle 只有已提交采样可以补差，断流保留预留，饱和计数防止回绕。
func (r *Reservation) Settle(usage domain.SampleUsage) {
	n, _ := usage.CountTokens()
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if !r.current() || r.finished || r.pending == 0 {
		return
	}
	if n > r.pending {
		diff := n - r.pending
		r.used += min(diff, r.limit-r.used)
		r.turn.used += min(diff, TurnTokens-r.turn.used)
	}
	r.pending = 0
}

// ClaimBackground 与前台停止和子终态串行裁决。转移后保留同一执行的取消权。
func (r *Reservation) ClaimBackground(revoked ...<-chan struct{}) bool {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if r.handed || !r.runnable() {
		return false
	}
	for _, ch := range revoked {
		if signalClosed(ch) {
			return false
		}
	}
	r.handed = true
	return true
}

func (r *Reservation) runnable() bool {
	return r.current() && r.control.Cancel != nil && !r.Blocked() && !signalClosed(r.control.Done) && time.Now().Before(r.Deadline())
}

func (r *Reservation) Runnable() bool {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	return r.runnable()
}

// CancelForeground 在确认前也允许原调用撤销，不能越过交接点。
func (r *Reservation) CancelForeground() bool {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if r.handed {
		return false
	}
	r.control = ExecutionControl{}
	return true
}

// TakeBackgroundStop 先撤销资格，调用者在锁外执行取消。
func (r *Reservation) TakeBackgroundStop(revoked ...<-chan struct{}) context.CancelFunc {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if !r.handed || !r.runnable() {
		return nil
	}
	for _, ch := range revoked {
		if signalClosed(ch) {
			return nil
		}
	}
	cancel := r.control.Cancel
	r.control = ExecutionControl{}
	return cancel
}
