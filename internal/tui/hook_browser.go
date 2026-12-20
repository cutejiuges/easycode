package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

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
	pending                        *hookRequest
	notice                         string
}

func (b *hookBrowser) begin(plugin string, host hookManager, static hookEntrySource) (bool, tea.Cmd) {
	b.open, b.plugin = true, plugin
	b.epoch++
	if host != nil {
		// 旧声明仍可展示，只有接受本次浏览的快照才能管理。
		b.busy = true
		return b.refresh(b.epoch, host)
	}
	if static != nil {
		b.setEntries(static.HookEntries())
		return true, nil
	}
	return false, nil
}

// leave 消费一次返回目标。声明、版本和请求序号属于聊天，选择与忙碌只属于本次浏览。
func (b *hookBrowser) leave() string {
	plugin := b.plugin
	*b = hookBrowser{entries: b.entries, version: b.version, epoch: b.epoch, serial: b.serial}
	return plugin
}

func (b *hookBrowser) retire() {
	if b.pending != nil {
		b.pending.handle.revoke()
	}
	b.leave()
}

// refresh 只有当前浏览期能延续原刷新链。在途时由回执负责读取下一份快照。
func (b *hookBrowser) refresh(epoch uint64, host hookManager) (bool, tea.Cmd) {
	if !b.open || epoch != b.epoch || host == nil {
		return false, nil
	}
	updated := b.pending == nil && b.install(host.HookView())
	return updated, tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return hookRefreshMsg{epoch} })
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

// detailParent 单条声明可从事件直接进入，返回时仍按该事件定位。
func (b hookBrowser) detailParent(ref domain.HookReference) hookRow {
	if b.event == "" && ref.Event != "" {
		return hookRow{event: ref.Event}
	}
	return hookRow{ref: ref}
}

func (b *hookBrowser) ascend() bool {
	var previous hookRow
	switch {
	case b.activity:
		b.activity = false
		b.scroll = 0
		return true
	case b.detail:
		previous = b.detailParent(b.entries[b.selected].Declaration.Reference)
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

// hookLayout 是本帧的尺寸与外部限制。面板不持有宿主或另一份聊天状态。
type hookLayout struct {
	width, height    int
	managed, blocked bool
}

func hookReviewFits(width, height int) bool { return width >= 20 && height >= 6 }

// managing 只报告已提交的操作，浏览快照的 Busy 不约束其他控制。
func (b hookBrowser) managing() bool {
	return b.pending != nil
}

func (b hookBrowser) canManage(l hookLayout) bool {
	return b.open && !b.busy && l.managed && !l.blocked && hookReviewFits(l.width, l.height)
}

// hookKeyResult 仅返回需由根交付的请求、返回目标或停止意图。
type hookKeyResult struct {
	request *hookRequest
	plugin  string
	stop    bool
}

func (b *hookBrowser) handleKey(key tea.KeyMsg, l hookLayout) hookKeyResult {
	if key.Paste {
		return hookKeyResult{}
	}
	exit := key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC
	if b.pending != nil {
		if exit {
			b.pending.handle.revoke()
			b.notice = "Cancelling…"
		}
		return hookKeyResult{}
	}
	if page := b.noticePage(l); len(page) > 0 {
		if exit || key.Type == tea.KeyEnter {
			b.notice, b.scroll = "", 0
		} else {
			b.scroll = scrollHookPage(key.Type, b.scroll, len(page), l.height-1)
		}
		return hookKeyResult{}
	}
	if exit {
		if b.action != "" {
			b.clearConfirmation()
			return hookKeyResult{}
		}
		if key.Type == tea.KeyEsc && b.ascend() {
			return hookKeyResult{}
		}
		return hookKeyResult{plugin: b.leave(), stop: key.Type == tea.KeyCtrlC}
	}
	switch {
	case b.action != "":
		if b.canManage(l) {
			return hookKeyResult{request: b.confirm(key, l)}
		}
	case key.Type == tea.KeyEnter && hookReviewFits(l.width, l.height):
		b.enter()
	case key.Type == tea.KeyRunes && b.canManage(l):
		action := b.actionFor(string(key.Runes))
		if action == protocol.HookReset {
			return hookKeyResult{request: b.submit(action)}
		}
		b.action = action
	case b.detail:
		b.scroll = scrollHookPage(key.Type, b.scroll, len(b.detailLines(l)), l.height)
	default:
		b.navigate(key, l.width, l.height)
	}
	return hookKeyResult{}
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

func (b hookBrowser) render(l hookLayout) string {
	w, h := l.width, l.height
	if b.action != "" {
		return b.renderConfirmation(l)
	}
	if b.detail {
		return hookWindow(b.detailLines(l), b.scroll, h)
	}
	if page := b.noticePage(l); len(page) > 0 {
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
	if b.canManage(l) {
		help += " · R: reload"
	} else {
		help += " · Read only"
	}
	if b.pending != nil {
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
func (b hookBrowser) noticePage(l hookLayout) []string {
	if b.detail || b.notice == "" || b.pending != nil || b.action != "" {
		return nil
	}
	lines := hookLines([]string{b.notice}, l.width)
	if len(lines) > l.height-3 {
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

// actionFor 让详情帮助与按键使用相同的声明限制。整份重载不依赖选中行。
func (b hookBrowser) actionFor(key string) protocol.HookAction {
	if key == "R" {
		return protocol.HookReload
	}
	if !b.detail || b.activity {
		return ""
	}
	e := b.entries[b.selected]
	if e.State == "invalid" || e.State == "unsupported" || (e.State == "disabled" && key != "d") {
		return ""
	}
	switch key {
	case "r":
		return protocol.HookReset
	case "v":
		if e.State == "trusted" || e.State == "untrusted" {
			return protocol.HookReviewTrust
		}
	case "d":
		if e.State == "disabled" {
			return protocol.HookEnable
		}
		return protocol.HookDisable
	case "a":
		if e.Delegated {
			return protocol.HookRevoke
		}
		if e.Declaration.Delegatable && e.State == "trusted" {
			return protocol.HookDelegate
		}
	}
	return ""
}
