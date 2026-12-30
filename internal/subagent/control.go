// Package subagent 管理单棵执行树的前台名额和委派额度。
package subagent

import (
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
	active *Reservation
}

// NewTree 将准入范围绑定到当前宿主接管的普通父线程，子线程没有派生权。
func NewTree(parent domain.ThreadID) *Tree { return &Tree{parent: parent} }

// Turn 由根回合持有，所有阶段共用同一账本。
type Turn struct {
	starts int
	used   uint64
	seen   [MaxStarts]position
}

// 父日志的 ready 序号唯一标识本回合已提交的调用，重入时换子 ID 也不能再次执行。
type position struct {
	ready uint64
	child domain.ThreadID
}

// Reservation 以指针身份阻止过期确认和释放。采样与补差由单个子回合串行执行。
type Reservation struct {
	tree                *Tree
	turn                *Turn
	position            position
	confirmed, finished bool
	used                uint64
	pending             uint64
}

func (t *Tree) Reserve(turn *Turn, parent domain.ThreadID, ready uint64, child domain.ThreadID) (*Reservation, bool) {
	if parent != t.parent || ready == 0 || !parent.Valid() || !child.Valid() || parent == child {
		return nil, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.active != nil || turn.starts >= MaxStarts || turn.used >= TurnTokens {
		return nil, false
	}
	for _, id := range turn.seen {
		if id.child == child || id.ready == ready {
			return nil, false
		}
	}
	r := &Reservation{tree: t, turn: turn, position: position{ready: ready, child: child}}
	t.active = r
	return r, true
}

// Confirm 只在父 started 耐久后记一次。
func (r *Reservation) Confirm() bool {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if r.tree.active != r || r.confirmed {
		return false
	}
	r.confirmed = true
	r.turn.seen[r.turn.starts] = r.position
	r.turn.starts++
	return true
}

// Finish 由唯一收尾方调用，禁止重复交付。
func (r *Reservation) Finish() bool {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if r.tree.active != r || !r.confirmed || r.finished {
		return false
	}
	r.finished = true
	return true
}

// Release 在未提交保留被取消或实际执行和资源清理结束后归还名额。
func (r *Reservation) Release() {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if r.tree.active == r {
		r.tree.active = nil
	}
}

// Charge 在进入采样时一起扣除两层预留。未发起操作从不调用本方法。
func (r *Reservation) Charge(input, output uint64) bool {
	r.tree.mu.Lock()
	defer r.tree.mu.Unlock()
	if r.tree.active != r || !r.confirmed || r.finished || r.pending != 0 {
		return false
	}
	left := min(ChildTokens-r.used, TurnTokens-r.turn.used)
	if input == 0 || output == 0 || input > left || output > left-input {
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
	if r.tree.active != r || r.pending == 0 {
		return
	}
	if n > r.pending {
		diff := n - r.pending
		r.used += min(diff, ChildTokens-r.used)
		r.turn.used += min(diff, TurnTokens-r.turn.used)
	}
	r.pending = 0
}
