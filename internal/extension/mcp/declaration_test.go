//go:build darwin || linux

package mcp

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDeclarationBoundaries(t *testing.T) {
	loc := Locations{Home: t.TempDir(), Workspace: t.TempDir()}
	user := filepath.Join(loc.Home, ".config/easycode/mcp.json")
	project := filepath.Join(loc.Workspace, ".easycode/mcp.json")
	write := func(file, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	load := func() (Inventory, map[ServerID]Declaration) {
		t.Helper()
		inv, err := Load(t.Context(), loc)
		if err != nil {
			t.Fatal(err)
		}
		items := make(map[ServerID]Declaration)
		for _, s := range inv.Servers {
			items[s.ID] = s
		}
		return inv, items
	}
	write(user, `{"mcpServers":{
		"same":{"command":"/opt/local/bin/notes-mcp"},
		"notes":{"command":"npx","args":["-y","@demo/notes@1.2.3","--","a b","c"]},
		"clock":{"command":"uvx","args":["--from","example_clock==2.0.1","clock-mcp"]},
		"js":{"command":"node","args":["~/tools/lookup.mjs"]},
		"py":{"command":"~/tools/clock.py"},
		"native":{"command":"/opt/local/bin/other-mcp","readRoot":"docs"}
	}}`)
	write(project, `{"mcpServers":{
		"same":{"command":"uvx","args":["other"]},
		"script":{"command":"python3","args":["~/tools/clock.py"]},
		"shell":{"command":"/bin/sh","args":["-c","echo"]},
		"flag":{"command":"npx","args":["--call","a"]},
		"git":{"command":"uvx","args":["--from","git+file:x","other"]}
	}}`)
	inv, items := load()
	if len(items) != 11 || len(inv.Problems) != 0 {
		t.Fatalf("inventory size %d, sources %v", len(items), inv.Problems)
	}
	for id, item := range items {
		switch {
		case id.Name == "same":
			if item.Problem != Conflict {
				t.Fatal("shadowed declaration")
			}
		case id.Source == Project:
			if item.Problem != UnsupportedLaunch {
				t.Fatal(id)
			}
		case item.Problem != "":
			t.Fatal(id, item.Problem)
		}
	}
	entry := func(s string) launchForm { return items[ServerID{User, s}].entry }
	n, c := entry("notes"), entry("clock")
	if n.distribution != "@demo/notes" || n.version != "1.2.3" || !slices.Equal(n.args, []string{"a b", "c"}) || c.distribution != "example-clock" || c.entry != "clock-mcp" || c.version != "2.0.1" || entry("js").kind != nodeScript || entry("py").kind != pythonScript || entry("native").kind != native {
		t.Fatal("incorrect launch selection")
	}
	for _, config := range []string{`{"command":"npx","env":{}}`, `{"command":"node","args":[null]}`, `{"command":"node","command":"uvx"}`, `{"command":"npx","args":["--api-key","private"]}`, `{"command":"/opt/server","readRoot":"../docs"}`} {
		write(project, `{"mcpServers":{"bad":`+config+`}}`)
		inv, items = load()
		if len(items) != 6 || inv.Problems[Project] != InvalidConfig || items[ServerID{User, "same"}].Problem != "" {
			t.Fatal("invalid source did not remain isolated")
		}
	}
	if err := os.Remove(project); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(user, project); err != nil {
		t.Fatal(err)
	}
	if inv, _ = load(); len(inv.Servers) != 0 || len(inv.Problems) != 2 {
		t.Fatal("hard-linked declaration accepted")
	}
}
