package tui

import (
	"fmt"
	"strings"

	"easycode/internal/domain"
	"github.com/charmbracelet/x/ansi"
)

func (p ModelProfile) settings() string {
	return "Effort: " + p.Effort + "    Window: " + p.Window + "    Transport: " + p.Transport
}

// modelListLayout 为焦点项的完整声明留出空间，翻页与渲染使用同一行数。
func (m StartupModel) modelListLayout() (int, []string) {
	if m.width < 14 || m.height < 6 {
		return 0, nil
	}
	selected := m.config.Profiles[m.models.index]
	text := "Declared · " + selected.Name + "   " + selected.Provider + " / " + selected.Model + "\n" + selected.settings()
	details := wrapPicker(ansi.Wordwrap(text, m.width, ""), m.width)
	if len(details) > m.height-4 {
		details = []string{selected.Name, "Enlarge for details"}
	}
	return m.height - len(details) - 3, details
}

func (m StartupModel) modelView() string {
	p := m.models
	if p.page != modelList {
		dialog := m.modelDialog()
		if p.page == modelTarget && p.selection.MaySummarize && p.choice == 2 {
			dialog.hint = "Enter checks history · Esc back"
		}
		return m.presentation.stamp() + dialog.view(p.choice, p.scroll, m.width, m.height)
	}
	rows, details := m.modelListLayout()
	if rows == 0 {
		return pickerWrapped("Enlarge terminal · Esc back", m.width, m.height, 0)
	}
	profiles := m.config.Profiles
	lines := []string{
		fmt.Sprintf("Select model   %d of %d", p.index+1, len(profiles)),
		"Choose a profile and review how to continue.",
	}
	start := min(max(0, p.index-rows/2), max(0, len(profiles)-rows))
	for i := start; i < min(len(profiles), start+rows); i++ {
		profile := profiles[i]
		label := "  "
		if p.index == i {
			label = "> "
		}
		label += profile.Name
		if profile.Name == m.config.Profile {
			label += "  (current)"
		}
		if profile.Default {
			label += "  (file default)"
		}
		lines = append(lines, ansi.Truncate(label+"   "+profile.Provider+" / "+profile.Model, m.width, "…"))
	}
	lines = append(lines, details...)
	return fitPickerLines(append(lines, "↑↓ select · Enter review · PgUp/PgDn page · Esc back"), m.width)
}

func (p modelPicker) dialog(config PickerConfig, source domain.ThreadID, width, height int) modelDialog {
	s, current := p.selection, config.Profile
	target := s.Target
	from := "From   " + current + "   " + s.SourceOrigin
	to := "To     " + target.Name + "   " + s.Origin
	if s.MaySummarize {
		from, to = s.summaryEndpoints(config)
	}
	model := target.Provider + " / " + s.Wire + " / " + target.Model
	actions := []string{"Cancel", "Start new session"}
	lines := []string{
		"Use " + target.Name + "    " + model,
		from, to, target.settings(), "",
		"Start new session keeps this workspace and its project instructions.",
		"The original session stays available. No conversation history is copied.",
		"Default mode starts with the selected effort and fresh approvals.",
		"File defaults stay unchanged. Temporary effort does not carry over.",
		"Starting or reviewing can stop background work and record its outcome.",
		"Stopped work will not restart if you go back.",
	}
	if p.page == modelAuthorization {
		actions = []string{"Cancel", "Authorize and create branch"}
		lines = []string{
			"Authorize a separate branch with history?", model, from,
			fmt.Sprintf("Source thread   %s   through seq %d", source, s.SourceSeq),
			to, "New branch      " + string(s.TargetThread), "",
			"A full committed copy will be saved locally. The original stays on " + current + ".",
			"Chat and manual or automatic compaction may send the active window to " + target.Name + ", including user and assistant messages, file contents, tool results, hook feedback, task progress, summaries, signatures and private reasoning data.",
			"Automatic compaction may be the first request. The service may reject this history.",
			"The API prefix identifies the destination. Accounts at that prefix cannot be distinguished.",
			"Tool permissions do not transfer. This approval creates one branch only.",
			"The saved branch can be resumed even if you cancel entry. Resume, --continue and child branches keep that destination.",
		}
	} else if s.MayTransfer {
		actions = append(actions, "Review history transfer")
	} else if s.MaySummarize {
		actions = append(actions, "Continue with a summary")
		lines = append(lines, "Continue with a summary lets you review the text before saving a separate branch.")
		lines = append(lines, "Generating a new summary requires separate approval.")
	}
	body := wrapPicker(ansi.Wordwrap(strings.Join(lines, "\n"), max(1, width), ""), width)
	return layoutModelDialog(body, actions, width, height)
}

func layoutModelDialog(body, actions []string, width, height int) modelDialog {
	rows := height - 1
	for _, action := range actions {
		rows -= len(wrapPicker("  "+action, width))
	}
	if width < 14 {
		rows = 0
	}
	return modelDialog{body: body, actions: actions, rows: rows}
}

func (d modelDialog) view(choice, scroll, width, height int) string {
	if d.rows <= 0 {
		return pickerWrapped("Enlarge terminal · Esc back", width, height, 0)
	}
	lines := append([]string{}, visibleLines(d.body, scroll, d.rows)...)
	for i, action := range d.actions {
		prefix := "  "
		if i == choice {
			prefix = "> "
		}
		lines = append(lines, wrapPicker(prefix+action, width)...)
	}
	hint := "Tab choose · Enter confirm · Esc cancel"
	if d.hint != "" {
		hint = d.hint
	}
	if !d.complete(scroll) {
		hint = "↓ Read more · PgDn scroll · Esc cancel"
	}
	return fitPickerLines(append(lines, hint), width)
}
