package tui

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"easycode/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/rivo/uniseg"
)

// PickerConfig 是当前激活目标的兼容性与启动时冻结的目录投影。
type PickerConfig struct {
	Profiles               []ModelProfile
	Profile, ProfileSource string
	ExplicitConfig         bool
	Family                 domain.ProviderFamily
	Wire, Model, CWD       string
	All                    bool
	Location               *time.Location
}

// pickerModel 只持有选择器投影和键盘意图，终端外层发起宿主操作。
type pickerModel struct {
	config                                           PickerConfig
	source, anchor                                   domain.ThreadID
	snapshotID                                       uint64
	window                                           sessionWindow
	query, inputFailure                              string
	all, current, refreshing, busy                   bool
	warning, pendingWarning, refreshFailure, failure string
	previewText                                      string
	preview                                          []string
	previewOpen, details                             bool
	confirm, confirmProceed                          bool
	scroll, width, height                            int
}

type pickerAction struct {
	operation           PickerOperation
	close, cancel, page bool
	start               int
}

func (m pickerModel) selection() (SessionEntry, bool) {
	if !m.current {
		return SessionEntry{}, false
	}
	return m.window.at(m.window.index)
}

func (m *pickerModel) key(v tea.KeyMsg) pickerAction {
	if v.Paste {
		v.Type, v.Alt = tea.KeyRunes, false
	}
	if v.Alt {
		return pickerAction{}
	}
	if v.Type == tea.KeyEsc {
		switch {
		case m.details:
			m.details = false
		case m.previewOpen:
			cancel := m.busy
			m.previewText, m.preview = "", nil
			m.previewOpen, m.busy, m.failure = false, false, ""
			return pickerAction{cancel: cancel}
		case m.confirm:
			m.confirm = false
		case m.query != "":
			m.query, m.inputFailure = "", ""
			return pickerAction{operation: PickerList}
		default:
			return pickerAction{close: true}
		}
		return pickerAction{}
	}
	if m.previewOpen || m.details {
		m.scrollKey(v.Type)
		return pickerAction{}
	}
	if m.confirm {
		if !m.confirmFits() {
			return pickerAction{}
		}
		switch v.Type {
		case tea.KeyLeft, tea.KeyRight, tea.KeyTab:
			m.confirmProceed = !m.confirmProceed
		case tea.KeyEnter:
			m.confirm = false
			if m.confirmProceed {
				return pickerAction{operation: PickerResume}
			}
		default:
			m.scrollKey(v.Type)
		}
		return pickerAction{}
	}
	switch v.Type {
	case tea.KeyCtrlA:
		m.all = !m.all
		return pickerAction{operation: PickerList}
	case tea.KeyCtrlR:
		return pickerAction{operation: PickerRefresh}
	case tea.KeyBackspace, tea.KeyCtrlH:
		if m.query != "" {
			g := uniseg.NewGraphemes(m.query)
			end := 0
			for g.Next() {
				end, _ = g.Positions()
			}
			m.query, m.inputFailure = m.query[:end], ""
			return pickerAction{operation: PickerList}
		}
	case tea.KeyRunes, tea.KeySpace:
		before := m.query
		m.addQuery(v)
		if m.query != before {
			return pickerAction{operation: PickerList}
		}
	default:
		if m.current && m.window.total > 0 {
			if h := m.layout().rows; h > 0 {
				return m.listKey(v.Type, h)
			}
		}
	}
	return pickerAction{}
}

func (m *pickerModel) listKey(key tea.KeyType, h int) pickerAction {
	switch key {
	case tea.KeyUp:
		return m.move(-1)
	case tea.KeyDown:
		return m.move(1)
	case tea.KeyPgUp:
		return m.move(-h)
	case tea.KeyPgDown:
		return m.move(h)
	}
	if m.window.locating {
		return pickerAction{}
	}
	m.scroll = 0
	switch key {
	case tea.KeyTab:
		m.details = true
	case tea.KeyCtrlV:
		m.previewOpen = true
		return pickerAction{operation: PickerPreview}
	case tea.KeyEnter:
		if action := m.choose(); action.operation != 0 {
			return action
		}
	}
	if (m.details || m.confirm) && m.window.loading {
		m.window.loading = false
		return pickerAction{cancel: true}
	}
	return pickerAction{}
}

func (m *pickerModel) choose() pickerAction {
	entry, ok := m.selection()
	if !ok {
		return pickerAction{}
	}
	if m.source.Valid() && (entry.CWD != m.config.CWD || !m.compatible(entry)) {
		m.details = true
		m.scroll = 0
		return pickerAction{}
	}
	if !m.compatible(entry) {
		m.failure = m.compatibilityDifference(entry)
		return pickerAction{}
	}
	if entry.CWD != m.config.CWD {
		m.confirm = true
		m.scroll = 0
		m.confirmProceed = false
		return pickerAction{}
	}
	return pickerAction{operation: PickerResume}
}

func (m *pickerModel) scrollKey(key tea.KeyType) {
	switch key {
	case tea.KeyUp, tea.KeyDown, tea.KeyPgUp, tea.KeyPgDown:
		lines, height := m.panelLines()
		m.scroll = scrollLines(key, m.scroll, len(lines), height)
	}
}

func (m *pickerModel) addQuery(key tea.KeyMsg) {
	runes := key.Runes
	if key.Type == tea.KeySpace {
		runes = []rune{' '}
	}
	// 在构造字符串前按码点拒绝整次超限粘贴，不改变已有选择。
	if len(runes) > 256-utf8.RuneCountInString(m.query) {
		m.inputFailure = "Search is limited to 256 Unicode characters"
		return
	}
	var text strings.Builder
	text.WriteString(m.query)
	for _, r := range runes {
		if key.Paste && (r == '\r' || r == '\n' || r == '\t') {
			r = ' '
		}
		if !utf8.ValidRune(r) || unicode.IsControl(r) {
			m.inputFailure = "Search contains invalid characters"
			return
		}
		text.WriteRune(r)
	}
	m.query, m.inputFailure = text.String(), ""
}

func (m pickerModel) compatible(e SessionEntry) bool {
	return e.ServiceMatched && e.Family == m.config.Family && e.Wire == m.config.Wire && e.Model == m.config.Model
}
