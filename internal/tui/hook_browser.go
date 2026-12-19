package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type hookManager interface {
	HookView() protocol.HookView
	ManageHooks(context.Context, protocol.Command) (protocol.HookReceipt, error)
}

type hookBrowser struct {
	entries                        []domain.HookListEntry
	version                        protocol.HookGeneration
	epoch, serial                  uint64
	busy, open, detail, activity   bool
	event                          domain.HookEvent
	scope                          domain.HookScope
	plugin                         string
	selected, scroll, reviewScroll int
	action                         protocol.HookAction
	choice                         int
	pending                        protocol.RequestID
	cancel                         context.CancelFunc
	notice                         string
}

type hookRefreshMsg struct{ epoch uint64 }
type hookResultMsg struct {
	receipt protocol.HookReceipt
	action  protocol.HookAction
	err     error
}

func (m Model) openHooks() (tea.Model, tea.Cmd) {
	b := m.hooks
	m.hooks = hookBrowser{entries: b.entries, open: true, epoch: b.epoch + 1, serial: b.serial, plugin: b.plugin}
	if target, ok := m.session.(hookSession); ok {
		m.hooks.entries = target.HookEntries()
	}
	return m.refreshHooks()
}

// refreshHooks 只拉取本实例的内存状态，浏览不读取文件。所有选择由完整声明身份重新定位。
func (m Model) refreshHooks() (tea.Model, tea.Cmd) {
	host, ok := m.session.(hookManager)
	if !ok {
		return m, nil
	}
	b := &m.hooks
	if b.pending == "" {
		b.install(host.HookView())
		m.updatePluginHooks()
	}
	epoch := b.epoch
	return m, tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return hookRefreshMsg{epoch} })
}

func (b *hookBrowser) install(view protocol.HookView) {
	if b.version.Activation != "" && (view.Version.Activation != b.version.Activation || view.Version.Generation < b.version.Generation) {
		return
	}
	if view.Version != b.version || view.Busy {
		b.clearConfirmation()
	}
	var key hookRow
	if b.detail && b.selected < len(b.entries) {
		key.ref = b.entries[b.selected].Declaration.Reference
	} else if rows := b.rows(); b.selected < len(rows) {
		key = rows[b.selected]
	}
	b.entries, b.version, b.busy = view.Entries, view.Version, view.Busy
	if b.detail {
		for i, e := range b.entries {
			if e.Declaration.Reference == key.ref {
				b.selected = i
				return
			}
		}
		// 回退到列表前撤销原声明的确认，不能让新选中的行接收旧操作。
		b.clearConfirmation()
		b.detail, b.activity, b.selected, b.scroll = false, false, 0, 0
	}
	for {
		rows := b.rows()
		if len(rows) > 0 {
			b.selected = 0
			for i, row := range rows {
				if row.same(key) {
					b.selected = i
					break
				}
			}
			return
		}
		if !b.ascend() {
			b.selected = 0
			return
		}
	}
}

func (b *hookBrowser) clearConfirmation() {
	b.action, b.choice, b.reviewScroll = "", 0, 0
}

// hookRow 的选择身份不含状态、计数和显示文本，刷新时不复用已失效的行号。
type hookRow struct {
	label string
	event domain.HookEvent
	scope domain.HookScope
	ref   domain.HookReference
}

func (r hookRow) same(other hookRow) bool {
	return r.event == other.event && r.scope == other.scope && r.ref == other.ref
}

func (b hookBrowser) matches(d domain.HookDeclaration) bool {
	return (b.plugin == "" || d.Reference.PluginID == b.plugin) && (b.event == "" || b.event == d.Reference.Event) && (b.scope == (domain.HookScope{}) || b.scope == d.Scope)
}

func (b hookBrowser) rows() []hookRow {
	var rows []hookRow
	if b.event == "" {
		counts := make(map[domain.HookEvent]int)
		attention := make(map[domain.HookEvent]int)
		first := make(map[domain.HookEvent]domain.HookListEntry)
		var errors []hookRow
		for _, e := range b.entries {
			r := e.Declaration.Reference
			if !b.matches(e.Declaration) {
				continue
			}
			if e.State == "invalid" {
				errors = append(errors, hookRow{ref: r, label: fmt.Sprintf("%s · %s · repair configuration", r.SourceID(), e.Code)})
				continue
			}
			counts[r.Event]++
			first[r.Event] = e
			if e.State != "trusted" || e.Activity.Code != "" && e.Activity.Code != domain.HookOK {
				attention[r.Event]++
			}
		}
		rows = append(rows, errors...)
		for _, event := range domain.HookEvents() {
			if counts[event] == 0 && (len(counts) > 0 || len(errors) > 0) {
				continue
			}
			label := fmt.Sprintf("%s (%d) · %s", event, counts[event], hookPurpose(event))
			if counts[event] == 1 {
				e := first[event]
				d := e.Declaration
				label = fmt.Sprintf("%s:%s · %s (1) [%s] · %s · %s", d.Reference.SourceID(), d.Reference.ID, event, e.State, hookPurpose(event), hookScopeLabel(d))
			} else if n := attention[event]; n > 0 {
				label += fmt.Sprintf(" · %d to review", n)
			}
			rows = append(rows, hookRow{event: event, label: label})
		}
		return rows
	}
	scopes := make(map[domain.HookScope]int)
	for _, e := range b.entries {
		d, r := e.Declaration, e.Declaration.Reference
		if !b.matches(d) {
			continue
		}
		if b.scope == (domain.HookScope{}) && b.event != domain.HookStop && b.event != domain.HookUserPromptSubmit {
			scope := d.Scope
			if _, ok := scopes[scope]; !ok {
				rows = append(rows, hookRow{scope: scope})
			}
			scopes[scope]++
			continue
		}
		rows = append(rows, hookRow{ref: r, label: fmt.Sprintf("%s · %s [%s] · %s", r.SourceID(), r.ID, e.State, hookMode(r))})
	}
	for i, r := range rows {
		if r.scope != (domain.HookScope{}) {
			rows[i].label = fmt.Sprintf("%s (%d)", hookMatcherLabel(r.scope), scopes[r.scope])
		}
	}
	return rows
}

func (b *hookBrowser) enter() {
	if b.detail {
		if b.entries[b.selected].State != "invalid" && b.entries[b.selected].State != "unsupported" {
			b.activity = true
			b.scroll = 0
		}
		return
	}
	rows := b.rows()
	if b.selected >= len(rows) {
		return
	}
	row := rows[b.selected]
	b.notice = ""
	switch {
	case row.event != "":
		// 唯一声明直接显示完整范围和详情，多条声明才需要逐级选择。
		index, count := 0, 0
		for i, e := range b.entries {
			if b.matches(e.Declaration) && e.Declaration.Reference.Event == row.event {
				index, count = i, count+1
			}
		}
		if count == 1 {
			b.detail, b.selected = true, index
			return
		}
		if count > 0 {
			b.event, b.selected = row.event, 0
		}
	case row.scope != (domain.HookScope{}):
		b.scope, b.selected = row.scope, 0
	default:
		for i, e := range b.entries {
			if e.Declaration.Reference == row.ref {
				b.selected, b.detail = i, true
				return
			}
		}
	}
}

func (b *hookBrowser) ascend() bool {
	var previous hookRow
	switch {
	case b.activity:
		b.activity = false
		b.scroll = 0
		return true
	case b.detail:
		r := b.entries[b.selected].Declaration.Reference
		previous.ref = r
		if b.event == "" && r.Event != "" {
			previous = hookRow{event: r.Event}
		}
		b.detail = false
	case b.scope != (domain.HookScope{}):
		previous.scope, b.scope = b.scope, domain.HookScope{}
	case b.event != "":
		previous.event, b.event = b.event, ""
	default:
		return false
	}
	b.selected, b.scroll = 0, 0
	for i, row := range b.rows() {
		if row.same(previous) {
			b.selected = i
			break
		}
	}
	return true
}

func (m Model) handleHooksKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	b := &m.hooks
	if key.Paste {
		return m, nil
	}
	if b.pending != "" {
		if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
			b.cancel()
			b.notice = "Cancelling…"
		}
		return m, nil
	}
	if page := m.hookNoticePage(); len(page) > 0 {
		switch key.Type {
		case tea.KeyEnter, tea.KeyEsc, tea.KeyCtrlC:
			b.notice, b.scroll = "", 0
		default:
			b.scroll = scrollHookPage(key.Type, b.scroll, len(page), m.heightOrDefault()-1)
		}
		return m, nil
	}
	if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
		if b.action != "" {
			b.clearConfirmation()
			return m, nil
		}
		if key.Type == tea.KeyEsc && b.ascend() {
			return m, nil
		}
		b.open = false
		if b.plugin != "" {
			m.directory.plugins.open = true
			b.plugin = ""
		}
		if key.Type == tea.KeyCtrlC && m.hasActiveOperation() {
			return m.handleCancelKey()
		}
		return m, nil
	}
	if b.action != "" {
		return m.handleHookConfirmation(key)
	}
	if key.Type == tea.KeyEnter && m.canReviewHook() {
		b.enter()
		return m, nil
	}
	if key.Type == tea.KeyRunes && !m.hooksBusy() && m.canReviewHook() {
		if b.chooseAction(string(key.Runes)) {
			return m.submitHookAction(protocol.HookReset)
		}
		return m, nil
	}
	if b.detail {
		b.scroll = scrollHookPage(key.Type, b.scroll, len(m.hookDetailLines()), m.heightOrDefault())
		return m, nil
	}
	b.navigate(key, m.widthOrDefault(), m.heightOrDefault())
	return m, nil
}
func (b *hookBrowser) navigate(key tea.KeyMsg, width, height int) {
	step := 1
	switch key.Type {
	case tea.KeyPgUp, tea.KeyPgDown:
		step = max(1, height-4)
	case tea.KeyUp, tea.KeyDown:
	default:
		return
	}
	if key.Type == tea.KeyUp || key.Type == tea.KeyPgUp {
		step = -step
	}
	_, offsets := b.wrappedRows(width)
	if b.selected < len(offsets) {
		goal := offsets[b.selected] + step
		for (step > 0 && b.selected+1 < len(offsets) && offsets[b.selected] < goal) || (step < 0 && b.selected > 0 && offsets[b.selected] > goal) {
			if step > 0 {
				b.selected++
			} else {
				b.selected--
			}
		}
	}
}

func (m Model) canReviewHook() bool { return m.widthOrDefault() >= 20 && m.heightOrDefault() >= 6 }
func (m Model) hooksBusy() bool {
	return m.controlBusy() || slices.ContainsFunc(m.queue.inputs, func(v inputPreview) bool { return v.state == "" || v.state == protocol.InputClaimed })
}

func (b hookBrowser) wrappedRows(width int) ([]string, []int) {
	var lines []string
	var offsets []int
	for i, row := range b.rows() {
		prefix := "  "
		if i == b.selected {
			prefix = "> "
		}
		offsets = append(offsets, len(lines))
		lines = append(lines, wrapApprovalDiff(commandDisplayText(prefix+row.label), width)...)
	}
	return lines, offsets
}

func (m Model) renderHooks() string {
	b, w, h := m.hooks, m.widthOrDefault(), m.heightOrDefault()
	if b.action != "" {
		return m.renderHookConfirmation()
	}
	if b.detail {
		return hookWindow(m.hookDetailLines(), b.scroll, h)
	}
	if page := m.hookNoticePage(); len(page) > 0 {
		if h == 1 {
			return truncateRunes("Esc:back", w)
		}
		return hookWindow(page, b.scroll, h-1) + "\n" + truncateRunes("Esc:back PgDn:scroll", w)
	}
	title := "Hooks · Local checks"
	if b.plugin != "" {
		title += " · " + b.plugin
	}
	if b.event != "" {
		title = "Hooks · " + string(b.event)
		if b.scope != (domain.HookScope{}) {
			title += " · " + hookMatcherLabel(b.scope)
		}
	}
	help := "Enter: inspect · Esc: back"
	if !m.hooksBusy() && m.canReviewHook() {
		help += " · R: reload"
	} else {
		help += " · Read only"
	}
	if b.pending != "" {
		help = "Reloading… Esc: cancel"
	}
	var header []string
	if b.notice != "" {
		header = append(header, b.notice)
	}
	header = append(header, title, help)
	if len(b.entries) == 0 {
		header = append(header, "No local hooks found. Set ~/.config/easycode/hooks.json or .easycode/hooks.json.")
	}
	head := hookLines(header, w)
	rows, offsets := b.wrappedRows(w)
	space := max(1, h-len(head))
	start := 0
	if b.selected < len(offsets) {
		end := len(rows)
		if b.selected+1 < len(offsets) {
			end = offsets[b.selected+1]
		}
		start = min(offsets[b.selected], max(0, end-space))
	}
	if len(head) >= h {
		head = head[:max(0, h-1)]
	}
	return strings.Join(append(head, rows[start:min(len(rows), start+space)]...), "\n")
}

// 重载影响多个来源时，允许浏览完整回执，不让列表截掉错误来源或接收翻页按键。
func (m Model) hookNoticePage() []string {
	b := m.hooks
	if b.detail || b.notice == "" || b.pending != "" || b.action != "" {
		return nil
	}
	lines := hookLines([]string{b.notice}, m.widthOrDefault())
	if len(lines) > m.heightOrDefault()-3 {
		return lines
	}
	return nil
}

// 先按当前尺寸收紧原锚点，使读到末尾或扩宽终端后仍可立即向上滚动。
func scrollHookPage(key tea.KeyType, scroll, count, height int) int {
	height = max(1, height)
	last := max(0, count-height)
	scroll = min(scroll, last)
	switch key {
	case tea.KeyUp:
		scroll--
	case tea.KeyDown:
		scroll++
	case tea.KeyPgUp:
		scroll -= height
	case tea.KeyPgDown:
		scroll += height
	}
	return min(last, max(0, scroll))
}

func hookWindow(lines []string, scroll, height int) string {
	scroll = min(max(0, scroll), max(0, len(lines)-height))
	return strings.Join(lines[scroll:min(len(lines), scroll+height)], "\n")
}
func hookLines(lines []string, width int) []string {
	var out []string
	for _, line := range lines {
		out = append(out, wrapApprovalDiff(safeComposerText(line), max(1, width))...)
	}
	return out
}

// chooseAction 仅重置操作可直接提交，其余选择须先展示确认。
func (b *hookBrowser) chooseAction(key string) bool {
	switch key {
	case "R":
		b.action = protocol.HookReload
	default:
		if !b.detail || b.activity {
			return false
		}
		e := b.entries[b.selected]
		if e.State == "invalid" || e.State == "unsupported" {
			return false
		}
		switch key {
		case "r":
			if e.State != "disabled" {
				return true
			}
		case "v":
			if e.State == "trusted" || e.State == "untrusted" {
				b.action = protocol.HookReviewTrust
			}
		case "d":
			b.action = protocol.HookDisable
			if e.State == "disabled" {
				b.action = protocol.HookEnable
			}
		case "a":
			if e.Delegated {
				b.action = protocol.HookRevoke
			} else if e.Declaration.Delegatable && e.State == "trusted" {
				b.action = protocol.HookDelegate
			}
		}
	}
	if b.action != "" {
		b.choice, b.reviewScroll = 0, 0
	}
	return false
}
