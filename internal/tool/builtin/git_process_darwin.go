package builtin

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"easycode/internal/domain"
	"easycode/internal/executor/process"
	"easycode/internal/extension/localfile"
	"golang.org/x/sys/unix"
)

// 禁止通过 PATH、xcrun 或系统安装代理发现可执行文件。
const gitExecutable = "/Library/Developer/CommandLineTools/usr/bin/git"

func trustedGitProgram(ctx context.Context, executable string) bool {
	// 可执行文件和可替换它的各级目录均须由系统持有。
	for path := executable; path != "/"; path = filepath.Dir(path) {
		file, err := localfile.Open(ctx, path, path != executable, localfile.Options{})
		if err != nil {
			return false
		}
		var stat unix.Stat_t
		err = unix.Fstat(int(file.Fd()), &stat)
		_ = file.Close()
		if err != nil || stat.Uid != 0 || stat.Mode&0022 != 0 || stat.Mode&0001 == 0 || path == executable && stat.Mode&unix.S_IFMT != unix.S_IFREG {
			return false
		}
	}
	return true
}

func (repo *gitRepository) prepareGit(ctx context.Context) error {
	if !trustedGitProgram(ctx, gitExecutable) || !trustedGitProgram(ctx, "/usr/bin/sandbox-exec") {
		return domain.GitUnsupported
	}
	repo.env = []string{
		"PATH=/usr/bin:/bin", "LC_ALL=C", "TERM=dumb", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=",
		"GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0",
	}
	keys, truncated, err := repo.run(ctx, nil, 16<<10, gitConfigArgs()...)
	if err != nil {
		return err
	}
	if truncated {
		return domain.GitScopeLost
	}
	if err := repo.disableFilters(string(keys)); err != nil {
		return err
	}
	return repo.prepareGitLinks(ctx)
}

func gitConfigArgs() []string {
	return []string{"config", "--null", "--no-includes", "--name-only", "--get-regexp",
		`^(filter\..*\.(clean|process)|include(if\..*)?\.path|core\.worktree)$`}
}

// disableFilters 仅读键名。驱动名可含等号，不能通过 -c key=value 拼接。
func (repo *gitRepository) disableFilters(keys string) error {
	seen := make(map[string]bool)
	count := 0
	for keys != "" {
		key, rest, ok := strings.Cut(keys, "\x00")
		driver, filter := strings.CutPrefix(key, "filter.")
		i := strings.LastIndexByte(driver, '.')
		if !ok || !filter || i <= 0 || driver[i:] != ".clean" && driver[i:] != ".process" || strings.ContainsAny(driver, "\r\n") {
			// 含重定向、外部引用或不能可靠覆盖的键时不授予仓库读取权限。
			return domain.GitScopeLost
		}
		keys = rest
		driver = driver[:i]
		if seen[driver] {
			continue
		}
		if len(seen) >= 64 {
			return domain.GitScopeLost
		}
		seen[driver] = true
		for _, suffix := range []string{".clean", ".process", ".required"} {
			value := ""
			if suffix == ".required" {
				value = "false"
			}
			index := strconv.Itoa(count)
			repo.env = append(repo.env, "GIT_CONFIG_KEY_"+index+"=filter."+driver+suffix, "GIT_CONFIG_VALUE_"+index+"="+value)
			count++
		}
	}
	repo.env = append(repo.env, "GIT_CONFIG_COUNT="+strconv.Itoa(count))
	repo.limited = count > 0
	return nil
}

type gitLauncher struct {
	repo      *gitRepository
	args      []string
	pipeInput bool
}

func (launcher gitLauncher) Start(ctx context.Context) (process.Handle, error) {
	repo := launcher.repo
	executable, err := os.Executable()
	if err != nil {
		return nil, process.SandboxUnavailable
	}
	id := repo.identity
	arguments := []string{"--internal-git-child", id.sandbox(repo.links...), id.admin, id.tree}
	cmd := exec.Command(executable, append(arguments, launcher.args...)...)
	cmd.Env = repo.env
	return (&darwinProcessLauncher{}).startChild(ctx, repo.directory, cmd, launcher.pipeInput, false)
}

// execGitChild 只允许已约束的内置操作。沙箱直接替换成 Git，子进程不报告 Shell 就绪。
func execGitChild(args []string) error {
	profile, admin, tree, operation := args[0], args[1], args[2], args[3:]
	if !filepath.IsAbs(admin) || !filepath.IsAbs(tree) || !validGitOperation(operation) {
		return process.SandboxUnavailable
	}
	command := []string{"sandbox-exec", "-p", profile, gitExecutable,
		"--no-pager", "--literal-pathspecs", "--no-optional-locks", "--git-dir=" + admin, "--work-tree=" + tree,
		"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.untrackedCache=false",
		"-c", "core.preloadIndex=false", "-c", "core.excludesFile=/dev/null", "-c", "core.attributesFile=/dev/null",
		"-c", "color.ui=false", "-c", "status.showStash=false"}
	if syscall.Exec("/usr/bin/sandbox-exec", append(command, operation...), os.Environ()) != nil {
		return process.SandboxUnavailable
	}
	return nil
}

func validGitOperation(args []string) bool {
	switch args[0] {
	case "config":
		return slices.Equal(args, gitConfigArgs())
	case "status":
		path := args[len(args)-1]
		return (path == "." || filepath.IsLocal(path) && filepath.Clean(path) == strings.TrimSuffix(path, "/")) && slices.Equal(args, gitStatusArgs(path))
	case "ls-files":
		return validGitAttrProbe(args) || slices.Equal(args, gitLinkArgs())
	case "ls-tree":
		return validGitAttrProbe(args)
	case "check-attr":
		if slices.Equal(args, gitAttrArgs("")) || slices.Equal(args, gitAttrArgs("--cached")) {
			return true
		}
		if len(args) > 3 {
			oid, ok := strings.CutPrefix(args[3], "--source=")
			return ok && gitObjectID(oid, false) && slices.Equal(args, gitAttrArgs(args[3]))
		}
	case "cat-file":
		return len(args) == 2 && (args[1] == "--batch" || args[1] == "--batch-check")
	}
	return false
}

// 子进程仅接受按同一目录链生成的精确规则路径，不能扩张为任意树枚举。
func validGitAttrProbe(args []string) bool {
	if len(args) < 6 {
		return false
	}
	head := ""
	if args[0] == "ls-tree" {
		head = args[3]
		if !gitObjectID(head, false) {
			return false
		}
	}
	last := args[len(args)-1]
	if len(last) > domain.MaxFilePathBytes+len(".gitattributes") || path.Clean(last) != last || strings.HasPrefix(last, "/") || strings.HasPrefix(last, "../") {
		return false
	}
	for part := range strings.SplitSeq(last, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	paths := gitAttrPaths(strings.Count(args[5], "../"), last)
	return slices.Equal(args, gitAttrProbeArgs(head, paths))
}

// sandbox 将工作区内的 .git 排除后再逐项授权。Git 需要进入工作树根，
// 仅该目录本身需要数据权限，中间祖先和管理目录本身只授权元数据。
func (id gitRepositoryIdentity) sandbox(links ...gitLink) string {
	var profile strings.Builder
	profile.WriteString(`(version 1)
(deny default)
(allow process-exec (literal "` + gitExecutable + `"))
(allow file-write* (literal "/dev/null"))
(allow file-read-data (literal "/") (literal ` + strconv.Quote(id.tree) + `))
(allow file-read-metadata (path-ancestors "` + gitExecutable + `") (path-ancestors ` + strconv.Quote(id.workspace) + `) (path-ancestors ` + strconv.Quote(id.admin) + `)
 (literal ` + strconv.Quote(id.admin) + `) (literal ` + strconv.Quote(id.common) + `))
(allow file-read* (literal "/dev/null") (literal "` + gitExecutable + `")
(require-all (subpath ` + strconv.Quote(id.workspace) + `) (require-not (subpath ` + strconv.Quote(id.common) + `))`)
	for _, link := range links {
		if link.admin != "" || link.external {
			profile.WriteString(" (require-not (subpath " + strconv.Quote(link.root) + "))")
		}
	}
	profile.WriteString(")")
	literal := func(path string) { profile.WriteString(" (literal " + strconv.Quote(path) + ")") }
	for path := id.workspace; path != id.tree; {
		path = filepath.Dir(path)
		literal(path + "/.gitignore")
		literal(path + "/.gitattributes")
	}
	for _, name := range []string{"/HEAD", "/index", "/commondir", "/gitdir", "/config.worktree"} {
		literal(id.admin + name)
	}
	for _, name := range []string{"/config", "/info/exclude", "/info/attributes", "/packed-refs", "/shallow"} {
		literal(id.common + name)
	}
	for _, path := range []string{id.common + "/objects", id.common + "/refs", id.admin + "/refs"} {
		profile.WriteString(" (subpath " + strconv.Quote(path) + ")")
	}
	profile.WriteString(")")
	for _, link := range links {
		if link.external {
			profile.WriteString("\n(allow file-read-metadata (literal " + strconv.Quote(link.root) + "))")
			profile.WriteString("\n(allow file-read* (literal " + strconv.Quote(link.root+"/.git") + "))")
		} else if link.admin != "" {
			link.writeProfile(&profile)
		}
	}
	return profile.String()
}

var errGitOutputLimit = errors.New("git output limit exceeded")

// gitOutput 不预分配整个上限，收到上限后的第一个字节才中止。诊断只扣减额度，不保存原文。
type gitOutput struct {
	data      []byte
	remaining int
	discard   bool
}

func (output *gitOutput) Write(chunk []byte) (int, error) {
	n := min(len(chunk), output.remaining)
	output.remaining -= n
	if !output.discard {
		output.data = append(output.data, chunk[:n]...)
	}
	if n < len(chunk) {
		return n, errGitOutputLimit
	}
	return n, nil
}

func (repo *gitRepository) run(ctx context.Context, input []byte, limit int, args ...string) ([]byte, bool, error) {
	if err := repo.checkScope(ctx); err != nil {
		return nil, false, err
	}
	deadline, ok := ctx.Deadline()
	remaining := time.Until(deadline)
	if !ok || remaining <= 0 {
		return nil, false, domain.GitTimedOut
	}
	if len(args) == 0 || len(input) > domain.MaxFilePathBytes+1 || limit <= 0 {
		return nil, false, domain.GitQueryFailed
	}
	const diagnostics = 16 << 10
	stdout := gitOutput{remaining: limit}
	stderr := gitOutput{remaining: diagnostics, discard: true}
	owner, err := process.New(process.Config{
		Launcher: gitLauncher{repo: repo, args: args, pipeInput: len(input) > 0},
		Clock:    process.WallClock{}, Timeout: remaining, Input: input, Stdout: &stdout, Stderr: &stderr,
	})
	if err != nil {
		return nil, false, domain.GitQueryFailed
	}
	result := owner.Run(ctx)
	// Owner 已将排空超时计入 Uncertain。屏障放行前的辅助进程也必须确认已回收。
	if result.Uncertain || errors.Is(result.StartError, errChildNotReaped) {
		return nil, false, domain.GitCleanupFailed
	}
	if err := repo.checkScope(ctx); err != nil {
		return nil, false, err
	}
	if result.TimedOut {
		return nil, false, domain.GitTimedOut
	}
	if !result.Started || !result.ExitKnown {
		return nil, false, domain.GitUnsupported
	}
	if result.StdinError != nil || result.StderrError != nil || stderr.remaining != diagnostics {
		return nil, false, domain.GitQueryFailed
	}
	if errors.Is(result.StdoutError, errGitOutputLimit) {
		switch result.ExitCode {
		case 0, 128 + int(unix.SIGTERM), 128 + int(unix.SIGKILL):
			return stdout.data, true, nil
		}
	}
	noMatch := args[0] == "config" && result.ExitCode == 1 && len(stdout.data) == 0
	if result.StdoutError != nil || result.ExitCode != 0 && !noMatch {
		return nil, false, domain.GitQueryFailed
	}
	return stdout.data, false, nil
}
