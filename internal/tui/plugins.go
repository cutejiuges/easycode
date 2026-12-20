package tui

import (
	"fmt"
	"slices"
	"strings"

	"easycode/internal/domain"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type pluginBrowser struct {
	entries         []domain.PluginListEntry
	open, detail    bool
	selected, skill int
	returnEvent     domain.HookEvent
	priorHookRows   int
}

// WithPlugins 接收与 Skills 同次发布的最终快照；构造、导航和渲染均无 I/O。
func (m Model) WithPlugins(entries []domain.PluginListEntry) Model {
	values := make([]domain.PluginListEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Validate() != nil {
			m.errorSummary = "plugin_snapshot_invalid"
			return m
		}
		values = append(values, entry.Clone())
	}
	m.directory.plugins = pluginBrowser{entries: values}
	return m
}
func (m directoryState) selectedPluginSkills() []domain.SkillListEntry {
	if len(m.plugins.entries) == 0 {
		return nil
	}
	id := m.plugins.entries[m.plugins.selected].ID
	var entries []domain.SkillListEntry
	for _, entry := range m.skills {
		if entry.Source.Scope == "plugin" && entry.Source.Directory == id {
			entries = append(entries, entry)
		}
	}
	return entries
}

func (m Model) pluginDetailRows() int {
	if len(m.directory.plugins.entries) == 0 {
		return 0
	}
	entry := m.directory.plugins.entries[m.directory.plugins.selected]
	rows := len(m.directory.selectedPluginSkills()) + len(entry.Diagnostics) + len(m.hooks.pluginEvents(entry.ID))
	if entry.Omitted > 0 {
		rows++
	}
	return rows
}
func (m Model) handlePluginsKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Paste {
		return m, nil
	}
	if key.Type == tea.KeyCtrlC {
		m.directory.plugins.open = false
		return m.handleCancelKey()
	}
	rows := 0
	if m.directory.plugins.detail && (key.Type == tea.KeyDown || key.Type == tea.KeyPgDown) {
		rows = m.pluginDetailRows()
	}
	skill, plugin := m.directory.navigatePlugins(key, rows, m.heightOrDefault())
	if plugin != "" {
		m.directory.leaveForHooks(m.hooks.pluginEvents(plugin))
		return m.openHooks(plugin)
	}
	if skill != "" {
		m.insertSkill(skill)
	}
	return m, nil
}

func (d *directoryState) navigatePlugins(key tea.KeyMsg, rows, height int) (skill, pluginID string) {
	switch key.Type {
	case tea.KeyEsc:
		if d.plugins.detail {
			d.plugins.detail = false
		} else {
			d.plugins.open = false
		}
	case tea.KeyUp:
		if d.plugins.detail {
			d.plugins.skill = max(0, d.plugins.skill-1)
		} else {
			d.plugins.selected = max(0, d.plugins.selected-1)
		}
	case tea.KeyDown:
		if d.plugins.detail {
			d.plugins.skill = min(max(0, rows-1), d.plugins.skill+1)
		} else {
			d.plugins.selected = min(max(0, len(d.plugins.entries)-1), d.plugins.selected+1)
		}
	case tea.KeyPgUp:
		if d.plugins.detail {
			d.plugins.skill = max(0, d.plugins.skill-max(1, height-2))
		}
	case tea.KeyPgDown:
		if d.plugins.detail {
			d.plugins.skill = min(max(0, rows-1), d.plugins.skill+max(1, height-2))
		}
	case tea.KeyRunes:
		if d.plugins.detail && len(d.plugins.entries) > 0 && string(key.Runes) == "h" {
			e := d.plugins.entries[d.plugins.selected]
			if e.Hooks > 0 {
				return "", e.ID
			}
		}
	case tea.KeyEnter:
		if len(d.plugins.entries) == 0 {
			return "", ""
		}
		if !d.plugins.detail {
			d.plugins.detail, d.plugins.skill = true, 0
			return "", ""
		}
		entries := d.selectedPluginSkills()
		plugin := d.plugins.entries[d.plugins.selected]
		if d.plugins.skill >= len(entries) || (plugin.Status != domain.PluginAvailable && plugin.Status != domain.PluginPartial) || !explicitSkillEntry(entries[d.plugins.skill]) {
			return "", ""
		}
		return entries[d.plugins.skill].Name, ""
	}
	return "", ""
}

func (m Model) renderPlugins() string {
	title := "Plugins · Skills only"
	for _, entry := range m.directory.plugins.entries {
		if entry.HookBinding {
			title = "Plugins · Local contributions"
			break
		}
	}
	controls := "Enter: details · Esc: back · Ctrl+C: stop"
	var lines []string
	selectedRow := 0
	if len(m.directory.plugins.entries) == 0 {
		lines = []string{"No local plugins configured.", "Restart with --plugin-dir PATH to load a local package."}
	} else if m.directory.plugins.detail {
		entry := m.directory.plugins.entries[m.directory.plugins.selected]
		title = "Plugin details · Skills only"
		controls = "Enter: use in composer · Esc: back · Ctrl+C: stop"
		lines = []string{pluginLabel(entry), entry.Description}
		skills := m.directory.selectedPluginSkills()
		if entry.HookBinding {
			title = "Plugin details · " + entry.ID
			controls = "Esc: back"
			if entry.Hooks > 0 {
				controls = "h: view /hooks · " + controls
			}
			if len(skills) > 0 {
				controls = "Enter: use skill · " + controls
			}
		}
		for i, skill := range skills {
			marker := "  "
			if i == m.directory.plugins.skill {
				marker, selectedRow = "> ", len(lines)
			}
			state := skill.Status
			if skill.Status == "available" && !skill.Metadata.UserInvocable {
				state += " · model only"
			}
			if skill.Metadata.DisableModelInvocation {
				state += " · manual"
			}
			line := fmt.Sprintf("%s%s %s [%s]", marker, skill.Name, skill.Metadata.ArgumentHint, state)
			if skill.Metadata.Description != "" {
				line += " " + skill.Metadata.Description
			}
			lines = append(lines, line)
			if skill.Code != "" {
				lines = append(lines, "  "+skill.Code)
			}
		}
		base := len(skills)
		hookRows := m.hooks.pluginEvents(entry.ID)
		for i, row := range hookRows {
			marker := "  "
			if m.directory.plugins.skill == base+i {
				marker = "> "
				selectedRow = len(lines)
			}
			lines = append(lines, fmt.Sprintf("%s%s · %d declared · %s · h: /hooks", marker, row.event, row.count, entry.ID))
		}
		base += len(hookRows)
		for i, diagnostic := range entry.Diagnostics {
			if m.directory.plugins.skill == base+i {
				selectedRow = len(lines)
			}
			lines = append(lines, diagnostic.Skill+" "+diagnostic.Code)
		}
		if entry.Omitted > 0 {
			if m.directory.plugins.skill == base+len(entry.Diagnostics) {
				selectedRow = len(lines)
			}
			lines = append(lines, fmt.Sprintf("%d more diagnostics omitted", entry.Omitted))
		}
	} else {
		for i, entry := range m.directory.plugins.entries {
			marker := "  "
			if i == m.directory.plugins.selected {
				marker, selectedRow = "> ", len(lines)
			}
			lines = append(lines, marker+pluginLabel(entry))
			for _, diagnostic := range entry.Diagnostics {
				lines = append(lines, "  "+diagnostic.Code)
			}
		}
	}
	width, height := m.widthOrDefault(), m.heightOrDefault()
	if height < 3 {
		if height == 1 {
			return ansi.Truncate("Esc ^C", width, "")
		}
		return ansi.Truncate("Esc:back", width, "") + "\n" + ansi.Truncate("^C:stop", width, "")
	}
	if width < 48 {
		controls = "Esc:back · ^C:stop · Enter"
	}
	space := height - 2
	start := min(max(0, selectedRow-space+1), max(0, len(lines)-space))
	lines = append([]string{title, controls}, lines[start:min(len(lines), start+space)]...)
	for i, line := range lines {
		lines[i] = ansi.Truncate(strings.ReplaceAll(safeComposerText(line), "\n", " ↵ "), width, "")
	}
	return strings.Join(lines, "\n")
}
func pluginLabel(entry domain.PluginListEntry) string {
	name := entry.ID
	if name == "" {
		name = fmt.Sprintf("Argument %d", entry.Argument)
	}
	if entry.Version != "" {
		name += " " + entry.Version
	}
	if entry.HookBinding {
		return fmt.Sprintf("%s · %s [%s] · %d skills · %d hooks", name, entry.Format, entry.Status, entry.Available, entry.Hooks)
	}
	return fmt.Sprintf("%s · %s [%s] · %d skills · Skills only", name, entry.Format, entry.Status, entry.Available)
}

// leaveForHooks 记住当前摘要的事件。技能和诊断顺序固定，只有中间的摘要行数可变。
func (d *directoryState) leaveForHooks(rows []pluginHookCount) {
	p := &d.plugins
	p.open = false
	p.priorHookRows = len(rows)
	if i := p.skill - len(d.selectedPluginSkills()); i >= 0 && i < len(rows) {
		p.returnEvent = rows[i].event
	}
}

func (d *directoryState) returnFromHooks(id string, rows []pluginHookCount) {
	p := &d.plugins
	if !p.detail || p.entries[p.selected].ID != id {
		return
	}
	base := len(d.selectedPluginSkills())
	switch {
	case p.returnEvent != "":
		// 摘要全部移除时停在技能之后，不能让 Enter 意外填入最后一个技能。
		index := slices.IndexFunc(rows, func(row pluginHookCount) bool { return row.event == p.returnEvent })
		if index < 0 {
			index = min(p.skill-base, max(0, len(rows)-1))
		}
		p.skill = base + index
	case p.skill >= base:
		p.skill += len(rows) - p.priorHookRows
	}
	p.open, p.returnEvent, p.priorHookRows = true, "", 0
}

func (p *pluginBrowser) updateHookCounts(counts map[string]int) {
	changed := false
	for i, entry := range p.entries {
		if !entry.HookBinding || entry.Hooks == counts[entry.ID] {
			continue
		}
		if !changed {
			p.entries = slices.Clone(p.entries)
			changed = true
		}
		p.entries[i] = entry.WithHookCount(counts[entry.ID])
	}
}
