package runtime

import (
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

const agentProgressInterval = 100 * time.Millisecond

// 每个调用只保留一份无正文快照。普通进度允许丢弃，等待交付期间没有新进度，故保留原值重试。
type agentProgressSlot struct {
	id       string
	child    domain.ThreadID
	sequence uint64
	latest   protocol.ControlItem
	retry    bool
	next     time.Time
}

type agentProgressWindow struct {
	slots [2]agentProgressSlot
	timer *time.Timer
	due   <-chan time.Time
	first int
}

func (w *agentProgressWindow) hasEntries() bool { return w.slots[0].id != "" || w.slots[1].id != "" }

func (w *agentProgressWindow) update(p protocol.AgentProgress, item protocol.ControlItem, out chan<- protocol.ControlItem, now time.Time) {
	var available *agentProgressSlot
	for i := range w.slots {
		slot := &w.slots[i]
		if slot.id == p.InvocationID {
			if slot.child != p.Child || p.Sequence <= slot.sequence || slot.retry {
				return
			}
			available = slot
			break
		}
		if slot.id == "" && available == nil {
			available = slot
		}
	}
	if available == nil {
		return
	}
	available.id, available.child, available.sequence = p.InvocationID, p.Child, p.Sequence
	available.latest = item
	available.retry = p.Phase == protocol.AgentAwaitingDelivery
	w.publish(out, now)
}

// publish 轮换同时到期的两个调用，实际发送始终非阻塞。所有位置共用最早到期的计时器。
func (w *agentProgressWindow) publish(out chan<- protocol.ControlItem, now time.Time) {
	first := w.first
	var due time.Time
	attempted := false
	for offset := range w.slots {
		i := (first + offset) % len(w.slots)
		slot := &w.slots[i]
		if slot.latest.Kind() == "" {
			continue
		}
		if !now.Before(slot.next) {
			if !attempted {
				w.first = 1 - i
				attempted = true
			}
			tryProgress(out, slot.latest)
			slot.next = now.Add(agentProgressInterval)
			if !slot.retry {
				slot.latest = protocol.ControlItem{}
				continue
			}
		}
		if due.IsZero() || slot.next.Before(due) {
			due = slot.next
		}
	}
	if due.IsZero() {
		if w.timer != nil {
			w.timer.Stop()
		}
		w.due = nil
		return
	}
	if w.timer == nil {
		w.timer = time.NewTimer(due.Sub(now))
	} else {
		w.timer.Reset(due.Sub(now))
	}
	w.due = w.timer.C
}

func (w *agentProgressWindow) finish(id string) {
	for i := range w.slots {
		s := &w.slots[i]
		if s.id == id || s.retry {
			*s = agentProgressSlot{}
		}
	}
	if !w.hasEntries() {
		w.clear()
	}
}

func (w *agentProgressWindow) clear() {
	if w.timer != nil {
		w.timer.Stop()
	}
	*w = agentProgressWindow{timer: w.timer}
}
