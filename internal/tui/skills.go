package tui

import (
	"fmt"
	"strings"

	"easycode/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// WithSkills 接收启动时冻结的列表快照，不在渲染或按键时访问来源。
func (model Model) WithSkills(entries []domain.SkillListEntry) Model {
	model.editor.search = promptSearch{}
	model.directory.skills = append([]domain.SkillListEntry(nil), entries...)
	model.rebuildCompletion()
	return model
}

func (model *Model) rebuildCompletion() {
	catalog, err := newCompletionCatalog(model.directory.skills, model.handoffEnabled, model.workMode.enabled)
	model.editor.completion = completionState{catalog: catalog}
	if err != nil {
		model.errorSummary = "completion_unavailable: " + err.Error()
	}
}

func (d *directoryState) selectSkill(key tea.KeyMsg) string {
	switch key.Type {
	case tea.KeyEsc:
		d.skillsOpen = false
	case tea.KeyUp:
		d.skillSelection = max(0, d.skillSelection-1)
	case tea.KeyDown:
		d.skillSelection = min(max(0, len(d.skills)-1), d.skillSelection+1)
	case tea.KeyEnter:
		if len(d.skills) > 0 && explicitSkillEntry(d.skills[d.skillSelection]) {
			return d.skills[d.skillSelection].Name
		}
	}
	return ""
}

// insertSkill 只写入选中的显式调用，仍由用户决定何时发送。
func (m *Model) insertSkill(name string) {
	if err := m.editor.composer.replace(0, len(m.editor.composer.text), m.skillInvocationText(name)); err != nil {
		m.errorSummary = "invalid_input: " + err.Error()
		return
	}
	m.directory.skillsOpen = false
	m.directory.plugins.open = false
}

func (model Model) skillInvocationText(name string) string {
	return model.skillInvocationName(name) + " "
}

func (model Model) skillInvocationName(name string) string {
	if isBuiltinCompletionName(name, model.handoffEnabled, model.workMode.enabled) {
		return "$" + name
	}
	return "/" + name
}

func (model Model) renderSkills() string {
	width, height := model.widthOrDefault(), model.heightOrDefault()
	lines := []string{"Skills", "Enter: use in composer · Esc: back"}
	last := ""
	selectedRow := 0
	for i, e := range model.directory.skills {
		source := e.Source.ID()
		if source != last {
			lines = append(lines, "", source)
			last = source
		}
		marker := "  "
		if i == model.directory.skillSelection {
			marker = "> "
			selectedRow = len(lines)
		}
		state := e.Status
		if !e.Metadata.UserInvocable && e.Status == "available" {
			state += " · model only"
		}
		if e.Metadata.DisableModelInvocation {
			state += " · manual"
		}
		hint := ""
		if e.Metadata.ArgumentHint != "" {
			hint = " " + e.Metadata.ArgumentHint
		}
		name := "/" + e.Name
		if explicitSkillEntry(e) {
			name = model.skillInvocationName(e.Name)
		}
		line := fmt.Sprintf("%s%s%s [%s]", marker, name, hint, state)
		if e.Metadata.Description != "" {
			line += " " + e.Metadata.Description
		}
		lines = append(lines, line)
		if e.Code != "" {
			lines = append(lines, "  "+e.Code)
		}
	}
	if len(model.directory.skills) == 0 {
		lines = append(lines, "", "No local skills found.")
	}
	for i, line := range lines {
		lines[i] = ansi.Truncate(strings.ReplaceAll(safeComposerText(line), "\n", " ↵ "), width, "")
	}
	if len(lines) > height {
		start := 0
		target := selectedRow
		if target > height-4 {
			start = min(target-height+4, len(lines)-height)
		}
		lines = lines[start:min(len(lines), start+height)]
	}
	return strings.Join(lines, "\n")
}

// directoryState 维护同一挂载的技能和插件目录及返回位置。
type directoryState struct {
	skills         []domain.SkillListEntry
	skillsOpen     bool
	plugins        pluginBrowser
	skillSelection int
}
