package tui

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"easycode/internal/domain"
)

const (
	maxCompletionBytes     = 2 << 20
	maxCompletionLineBytes = 16 << 10
)

type completionKind uint8

const (
	completionBuiltin completionKind = iota
	completionSkill
)

type completionIdentity struct {
	kind   completionKind
	name   string
	source domain.SkillSource
}

type completionCandidate struct {
	id                        completionIdentity
	description, hint         string
	searchDescription, origin string
}

// completionCatalog 发布后不可变；匹配只保存它的有界索引。
type completionCatalog struct {
	entries        []completionCandidate
	builtinCount   int
	bytes          int
	handoffEnabled bool
	planEnabled    bool
}

func explicitSkillEntry(e domain.SkillListEntry) bool {
	return e.Status == "available" && e.Metadata.UserInvocable &&
		e.Name == e.Metadata.Name && e.Source == e.Metadata.Source && e.Metadata.Validate() == nil
}

func builtinCompletionCandidates() []completionCandidate {
	items := []completionCandidate{
		{id: completionIdentity{kind: completionBuiltin, name: "cache"}, description: "Inspect prompt cache"},
		{id: completionIdentity{kind: completionBuiltin, name: changesCommandName}, description: "Review this turn’s file operations and commands"},
		{id: completionIdentity{kind: completionBuiltin, name: "compact"}, description: "Compact conversation context", hint: "[instructions]"},
		{id: completionIdentity{kind: completionBuiltin, name: contextCommandName}, description: "Inspect context budget"},
		{id: completionIdentity{kind: completionBuiltin, name: diffCommandName}, description: "Review Git changes in this workspace"},
		{id: completionIdentity{kind: completionBuiltin, name: "effort"}, description: "Set next operation reasoning effort", hint: "[level|auto|reset]"},
		{id: completionIdentity{kind: completionBuiltin, name: helpCommandName}, description: "Show help and shortcuts"},
		{id: completionIdentity{kind: completionBuiltin, name: "hooks"}, description: "Browse command hooks"},
		{id: completionIdentity{kind: completionBuiltin, name: "mcp"}, description: "Manage local MCP servers and tools"},
		{id: completionIdentity{kind: completionBuiltin, name: modelCommandName}, description: "Choose a profile and review how to continue", hint: "[current|profile]"},
		{id: completionIdentity{kind: completionBuiltin, name: "plugins"}, description: "Browse local plugins"},
		{id: completionIdentity{kind: completionBuiltin, name: "rename"}, description: "Rename the current conversation", hint: "[title]"},
		{id: completionIdentity{kind: completionBuiltin, name: "skills"}, description: "Browse local skills"},
		{id: completionIdentity{kind: completionBuiltin, name: statusCommandName}, description: "Show session, model and context"},
		{id: completionIdentity{kind: completionBuiltin, name: "tasks"}, description: "Inspect current task progress"},
		{id: completionIdentity{kind: completionBuiltin, name: usageCommandName}, description: "Show recorded tokens for this thread"},
	}
	if commandsSupported() {
		items = append(items, completionCandidate{id: completionIdentity{kind: completionBuiltin, name: commandsName}, description: "View or stop background commands"})
	}
	return items
}

func newCompletionCatalog(skills []domain.SkillListEntry, handoffEnabled, planEnabled bool) (*completionCatalog, error) {
	entries := builtinCompletionCandidates()
	if handoffEnabled {
		entries = append(entries,
			completionCandidate{id: completionIdentity{kind: completionBuiltin, name: resumeCommandName}, description: "Resume a previous conversation", hint: "[thread-id]"},
			completionCandidate{id: completionIdentity{kind: completionBuiltin, name: clearCommandName}, description: "Start a new session and keep the current one", hint: "[title]"},
			completionCandidate{id: completionIdentity{kind: completionBuiltin, name: newCommandName}, description: "Alias for /clear", hint: "[title]"},
			completionCandidate{id: completionIdentity{kind: completionBuiltin, name: branchCommandName}, description: "Branch the current conversation", hint: "[title]"},
			completionCandidate{id: completionIdentity{kind: completionBuiltin, name: forkCommandName}, description: "Alias for /branch", hint: "[title]"},
			completionCandidate{id: completionIdentity{kind: completionBuiltin, name: rewindCommandName}, description: "Branch before a previous prompt"},
		)
	}
	if planEnabled {
		entries = append(entries, completionCandidate{id: completionIdentity{kind: completionBuiltin, name: planCommandName}, description: "Plan without modifying the workspace", hint: "[off | review]"})
	}
	builtinCount := len(entries)
	maxCandidates := builtinCount + domain.MaxSkills
	bytes := 4096
	for _, e := range skills {
		// 先检查字节总量，再验证或派生字符串，避免超大来源先产生副本。
		cost := 512 + len(e.Name) + 2*len(e.Metadata.Description) + len(e.Metadata.ArgumentHint) +
			2*(len(e.Source.Scope)+len(e.Source.Kind)+len(e.Source.Directory))
		if e.Status != "available" || !e.Metadata.UserInvocable {
			continue
		}
		if cost > maxCompletionBytes-bytes {
			return nil, fmt.Errorf("completion metadata exceeds memory budget")
		}
		if !explicitSkillEntry(e) {
			continue
		}
		if len(entries) == maxCandidates {
			return nil, fmt.Errorf("completion catalog exceeds item limit")
		}
		entries = append(entries, completionCandidate{
			id:          completionIdentity{kind: completionSkill, name: e.Name, source: e.Source},
			description: e.Metadata.Description, hint: e.Metadata.ArgumentHint, origin: e.Source.ID(),
		})
		bytes += cost
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.id.kind != b.id.kind {
			return a.id.kind < b.id.kind
		}
		if a.id.name != b.id.name {
			return a.id.name < b.id.name
		}
		return a.origin < b.origin
	})
	for i := range entries {
		if i > 0 && entries[i].id.kind == completionSkill && entries[i-1].id.kind == completionSkill && entries[i].id.name == entries[i-1].id.name {
			return nil, fmt.Errorf("completion catalog has ambiguous skill names")
		}
		entries[i].searchDescription = strings.ToLower(entries[i].description)
	}
	return &completionCatalog{
		entries: entries, builtinCount: builtinCount, bytes: bytes,
		handoffEnabled: handoffEnabled, planEnabled: planEnabled,
	}, nil
}

type completionTarget struct {
	start, end int
	sigil      byte
	token      string
	query      string
}

func findCompletionTarget(text string, cursor int) (completionTarget, bool) {
	if cursor < 0 || cursor > len(text) {
		return completionTarget{}, false
	}
	start := len(text) - len(strings.TrimLeftFunc(text, unicode.IsSpace))
	if start == len(text) || (text[start] != '/' && text[start] != '$') || cursor <= start {
		return completionTarget{}, false
	}
	end := start + 1
	segment, colon := 0, false
	for end < len(text) {
		b := text[end]
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' {
			end++
			segment++
			if segment > 64 {
				return completionTarget{}, false
			}
			continue
		}
		if b == ':' && !colon && segment > 0 {
			colon, segment = true, 0
			end++
			continue
		}
		r, _ := utf8.DecodeRuneInString(text[end:])
		if !unicode.IsSpace(r) {
			return completionTarget{}, false
		}
		break
	}
	if cursor > end {
		return completionTarget{}, false
	}
	return completionTarget{start: start, end: end, sigil: text[start],
		token: strings.Clone(text[start:end]), query: strings.ToLower(strings.Clone(text[start+1 : cursor]))}, true
}

type completionMatch struct{ index, tier int }

func completionMatchTier(c completionCandidate, query string) int {
	switch {
	case c.id.name == query || query == "":
		return 0
	case strings.HasPrefix(c.id.name, query):
		return 1
	}
	pos := 0
	for i := 0; i < len(c.id.name) && pos < len(query); i++ {
		if c.id.name[i] == query[pos] {
			pos++
		}
	}
	if pos == len(query) {
		return 2
	}
	if strings.Contains(c.searchDescription, query) {
		return 3
	}
	return -1
}

func (c *completionCatalog) match(target completionTarget) []completionMatch {
	if c == nil {
		return nil
	}
	matches := make([]completionMatch, 0, len(c.entries))
	for i, candidate := range c.entries {
		if target.sigil == '$' && candidate.id.kind != completionSkill {
			continue
		}
		if target.sigil == '/' && candidate.id.kind == completionSkill && isBuiltinCompletionName(candidate.id.name, c.handoffEnabled, c.planEnabled) {
			continue
		}
		if tier := completionMatchTier(candidate, target.query); tier >= 0 {
			matches = append(matches, completionMatch{i, tier})
		}
	}
	// 目录已经按类别、名称、来源排序，稳定排序只需比较命中等级。
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].tier < matches[j].tier })
	return matches
}

func isBuiltinCompletionName(name string, handoffEnabled, planEnabled bool) bool {
	return domain.IsReservedSkillSlashName(name) || isHostSlashName(name, handoffEnabled, planEnabled)
}

func isHostSlashName(name string, handoffEnabled, planEnabled bool) bool {
	return name == modelCommandName || name == helpCommandName || name == changesCommandName || name == diffCommandName || isCommandsName(name) || name == statusCommandName || name == usageCommandName ||
		handoffEnabled && isHandoffCommandName(name) || planEnabled && name == planCommandName
}

func (c *composer) complete(target completionTarget, candidate completionCandidate) error {
	inserted := string(target.sigil) + candidate.id.name
	hasSeparator := target.end < len(c.text)
	if !hasSeparator {
		inserted += " "
	}
	if err := c.replace(target.start, target.end, inserted); err != nil {
		return err
	}
	if hasSeparator {
		// 空白可与后续组合字符形成一个字素，不能只跳过首个 rune。
		c.horizontal(1)
	}
	return nil
}
