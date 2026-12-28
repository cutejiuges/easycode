package mcp

import (
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/mod/semver"
	"golang.org/x/text/unicode/norm"
)

type entryKind uint8

const (
	native entryKind = iota + 1
	nodeScript
	pythonScript
	npmPackage
	wheelPackage
)

// 声明、解释器、包选择和转交服务的参数有不同的信任边界。
type launchForm struct {
	kind         entryKind
	runtime      string
	entry        string
	codeRoot     string
	distribution string
	version      string
	args         []string
}

func classify(loc Locations, source Source, s declarationSpec) (launchForm, bool) {
	cmd, args := s.Command, s.Args
	var f launchForm
	switch cmd {
	case "npx":
		f.kind = npmPackage
		f.runtime = "node"
		if len(args) > 0 && (args[0] == "-y" || args[0] == "--yes") {
			args = args[1:]
		}
		if len(args) == 0 {
			return f, false
		}
		name := args[0]
		if i := strings.LastIndexByte(name, '@'); i > 0 {
			name, f.version = name[:i], name[i+1:]
			if f.version != "latest" && !exactNPMVersion(f.version) {
				return f, false
			}
		}
		if !npmName(name) {
			return f, false
		}
		f.distribution = name
		args = args[1:]
	case "uvx":
		f.kind = wheelPackage
		f.runtime = "python3"
		if len(args) == 0 {
			return f, false
		}
		var name string
		var pinned bool
		if args[0] == "--from" {
			if len(args) < 3 {
				return f, false
			}
			name, f.version, pinned = strings.Cut(args[1], "==")
			f.entry = args[2]
			args = args[3:]
		} else {
			name, f.version, pinned = strings.Cut(args[0], "@")
			f.entry = name
			args = args[1:]
		}
		if !pythonName(name) || !pythonName(f.entry) || pinned && !(f.version == "latest" && s.Args[0] != "--from" || pythonVersion(f.version)) {
			return f, false
		}
		f.distribution = normalizeDistribution(name)
	default:
		switch cmd {
		case "node", "python", "python3":
			if len(args) == 0 {
				return f, false
			}
			f.runtime = cmd
			cmd, args = args[0], args[1:]
		}
		switch filepath.Ext(cmd) {
		case ".js", ".mjs", ".cjs":
			if f.runtime != "" && f.runtime != "node" {
				return f, false
			}
			f.kind, f.runtime = nodeScript, "node"
		case ".py":
			if f.runtime == "node" {
				return f, false
			}
			if f.runtime == "" {
				f.runtime = "python3"
			}
			f.kind = pythonScript
		default:
			if f.runtime != "" || !nativeCommand(cmd) || within(loc.Workspace, cmd) {
				return f, false
			}
			f.kind, f.entry = native, cmd
		}
		if f.kind != native {
			if source != User {
				return f, false
			}
			f.entry = scriptPath(loc, cmd)
			if f.entry == "" {
				return f, false
			}
			if s.ScriptRoot != nil {
				f.codeRoot = scriptPath(loc, *s.ScriptRoot)
				if f.codeRoot == "" || !strings.HasPrefix(f.entry, f.codeRoot+"/") || f.entry == f.codeRoot || within(f.codeRoot, loc.Workspace) {
					return f, false
				}
			}
		}
	}
	if f.codeRoot == "" && s.ScriptRoot != nil {
		return f, false
	}
	if len(args) > 0 && args[0] == "--" && (f.kind == npmPackage || f.kind == wheelPackage) {
		args = args[1:]
	}
	f.args = args
	return f, true
}

func within(dir, path string) bool {
	rel, err := filepath.Rel(strings.ToLower(norm.NFC.String(dir)), strings.ToLower(norm.NFC.String(path)))
	return err == nil && filepath.IsLocal(rel)
}

func scriptPath(loc Locations, s string) string {
	if after, found := strings.CutPrefix(s, "~/"); found {
		s = loc.Home + "/" + after
	}
	if !filepath.IsAbs(s) || filepath.Clean(s) != s || !strings.HasPrefix(s, loc.Home+"/") || s == loc.Home || within(loc.Workspace, s) || strings.ContainsAny(s, "\\:") {
		return ""
	}
	return s
}

func nativeCommand(cmd string) bool {
	if !filepath.IsAbs(cmd) || filepath.Clean(cmd) != cmd || cmd == "/" || strings.ContainsAny(cmd, "\\:") {
		return false
	}
	name := strings.ToLower(filepath.Base(cmd))
	switch name {
	case "sh", "bash", "dash", "csh", "tcsh", "ksh", "zsh", "fish", "env", "command", "exec", "xargs", "osascript", "open", "launchctl", "sudo", "sandbox-exec", "node", "nodejs", "npm", "npx", "corepack", "yarn", "pnpm", "deno", "bun", "bunx", "uv", "uvx", "ruby", "perl", "php", "lua", "java", "swift", "go", "xcrun", "make", "tclsh", "expect", "busybox":
		return false
	}
	return !strings.HasPrefix(name, "python") && !strings.HasPrefix(name, "pip") && !strings.HasPrefix(name, "pypy")
}

func npmName(s string) bool {
	if len(s) > 214 {
		return false
	}
	if after, scoped := strings.CutPrefix(s, "@"); scoped {
		scope, base, found := strings.Cut(after, "/")
		if !found || !npmPart(scope) {
			return false
		}
		s = base
	}
	return npmPart(s) && s != "node_modules" && s != "favicon.ico"
}

func npmPart(s string) bool {
	return s != "" && s[0] != '.' && s[0] != '_' && s[0] != '-' && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-_.") == ""
}

func exactNPMVersion(s string) bool {
	release, _, _ := strings.Cut(s, "-")
	release, _, _ = strings.Cut(release, "+")
	return strings.Count(release, ".") == 2 && semver.IsValid("v"+s)
}

func pythonName(s string) bool {
	if s == "" || len(s) > 255 || strings.Trim(s, "-_ .") != s {
		return false
	}
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.") == ""
}

func normalizeDistribution(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == '_' || r == '-' || r == '.' }), "-")
}

func pythonVersion(s string) bool {
	ok, _ := regexp.MatchString(`(?i)^v?([0-9]+!)?[0-9]+(\.[0-9]+)*([-_.]?(a|b|c|rc|alpha|beta|pre|preview)[-_.]?[0-9]*)?(-[0-9]+|[-_.]?(post|rev|r)[-_.]?[0-9]*)?([-_.]?dev[-_.]?[0-9]*)?(\+[a-z0-9]+([-_.][a-z0-9]+)*)?$`, s)
	return ok
}
