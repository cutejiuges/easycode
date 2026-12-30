package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "easycode"

type repositorySource struct {
	root     string
	packages map[string]*sourcePackage
}

type sourcePackage struct {
	files   map[string]*ast.File
	imports map[string]struct{}
}

func TestDependencyDirections(t *testing.T) {
	repository := loadRepositorySource(t)
	violations := dependencyViolations(repository.packages)
	violations = append(violations, importCycleViolations(repository.packages)...)
	assertNoViolations(t, violations)
}

func TestProductionPackageVariables(t *testing.T) {
	repository := loadRepositorySource(t)
	var violations []string
	for _, pkg := range repository.packages {
		violations = append(violations, packageVariableViolations(pkg)...)
	}
	assertNoViolations(t, violations)
}

func loadRepositorySource(t *testing.T) repositorySource {
	t.Helper()
	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatalf("读取工作目录: %v", err)
	}
	root := filepath.Clean(filepath.Join(workingDirectory, "..", ".."))
	packages := make(map[string]*sourcePackage)
	for _, topLevel := range []string{"internal", "cmd"} {
		err = filepath.WalkDir(filepath.Join(root, topLevel), func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" || entry.Name() == "testsupport" || entry.Name() == "testutil" {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			relative, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			directory := filepath.ToSlash(filepath.Dir(relative))
			packagePath := modulePath + "/" + directory
			parsed, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
			if parseErr != nil {
				return parseErr
			}
			current := packages[packagePath]
			if current == nil {
				current = &sourcePackage{files: make(map[string]*ast.File), imports: make(map[string]struct{})}
				packages[packagePath] = current
			}
			current.files[filepath.ToSlash(relative)] = parsed
			for _, imported := range parsed.Imports {
				value, unquoteErr := strconv.Unquote(imported.Path.Value)
				if unquoteErr != nil {
					return unquoteErr
				}
				if strings.HasPrefix(value, modulePath+"/") {
					current.imports[value] = struct{}{}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("扫描 %s 源码: %v", topLevel, err)
		}
	}
	return repositorySource{root: root, packages: packages}
}

// 按导入声明保留源码位置。内部图仍取所有平台的并集，供环和占位可达性检查使用。
func dependencyViolations(packages map[string]*sourcePackage) []string {
	var violations []string
	for source, pkg := range packages {
		for name, file := range pkg.files {
			for _, decl := range file.Imports {
				target, _ := strconv.Unquote(decl.Path.Value)
				if strings.HasPrefix(target, modulePath+"/") && forbiddenDependency(source, target) {
					violations = append(violations, "dependency "+name+" "+target)
				}
			}
		}
	}
	return violations
}

func inPackage(path, root string) bool { return path == root || strings.HasPrefix(path, root+"/") }

func sharedProvider(src string) bool {
	return inPackage(src, "provider") && !inPackage(src, "provider/anthropic") &&
		!inPackage(src, "provider/openai") && !inPackage(src, "provider/transport")
}

func forbiddenDependency(source, target string) bool {
	if strings.Contains(target+"/", "/testsupport/") || strings.Contains(target+"/", "/testutil/") {
		return true
	}
	src := strings.TrimPrefix(source, internalPath)
	dst, internal := strings.CutPrefix(target, internalPath)
	if inPackage(target, modulePath+"/cmd") || inPackage(dst, "app") {
		return source != modulePath+"/cmd/easycode"
	}
	if !internal {
		return false
	}
	layer, _, _ := strings.Cut(src, "/")
	to, _, _ := strings.Cut(dst, "/")
	if src == "executor/linuxinstall" {
		return dst != "executor/linuxfs"
	}
	if src == "executor/linuxfs" {
		return true
	}
	if dst == "executor/linuxinstall" || dst == "executor/linuxfs" {
		return src != "tool/builtin" && (src != "app" || dst != "executor/linuxinstall")
	}
	if inPackage(src, "executor/stdio") {
		return dst != "extension/localfile" && dst != "codec"
	}
	if inPackage(src, "executor/process") || inPackage(src, "extension/localfile") {
		return true
	}
	if inPackage(src, "session/catalog") {
		return dst != "session" && dst != "domain" && dst != "codec"
	}
	// 共享流程只允许已绑定的 Provider 操作。精确传输入口供 Provider 自身使用。
	shared := sharedProvider(src)
	if strings.HasPrefix(dst, "provider/") && (layer == "runtime" || layer == "context" || shared) {
		return !shared || dst != "provider/transport"
	}
	executor := inPackage(dst, "executor/stdio") || inPackage(dst, "tool/builtin") || inPackage(dst, "executor/process")
	switch layer {
	case "domain":
		return dst != "codec"
	case "protocol":
		return dst != "domain" && dst != "codec"
	case "runtime":
		return to == "tui" || to == "headless" || executor || inPackage(dst, "session/artifact") || inPackage(dst, "session/catalog")
	case "headless", "tui":
		return to == "provider" || to == "session" || to == "runtime" || executor || (to != layer && (to == "tui" || to == "headless"))
	case "subagent":
		return dst != "domain"
	case "provider", "session", "tool", "context", "extension":
		return to == "runtime" || to == "tui" || to == "headless"
	}
	return false
}

func importCycleViolations(packages map[string]*sourcePackage) []string {
	const (
		unvisited = iota
		visiting
		visited
	)
	state := make(map[string]int, len(packages))
	stack := make([]string, 0, len(packages))
	var violations []string
	var visit func(string)
	visit = func(packagePath string) {
		state[packagePath] = visiting
		stack = append(stack, packagePath)
		current := packages[packagePath]
		for imported := range current.imports {
			if packages[imported] == nil {
				continue
			}
			switch state[imported] {
			case unvisited:
				visit(imported)
			case visiting:
				violations = append(violations, "检测到内部包循环依赖: "+strings.Join(append(stack, imported), " -> "))
			}
		}
		stack = stack[:len(stack)-1]
		state[packagePath] = visited
	}
	for _, packagePath := range slices.Sorted(maps.Keys(packages)) {
		if state[packagePath] == unvisited {
			visit(packagePath)
		}
	}
	return violations
}

func packageVariableViolations(current *sourcePackage) []string {
	var violations []string
	for relative, file := range current.files {
		imports := importsByName(file)
		for _, declaration := range file.Decls {
			general, ok := declaration.(*ast.GenDecl)
			if !ok || general.Tok != token.VAR {
				continue
			}
			for _, spec := range general.Specs {
				valueSpec := spec.(*ast.ValueSpec)
				if allowedPackageVariable(valueSpec, imports) {
					continue
				}
				names := make([]string, 0, len(valueSpec.Names))
				for _, name := range valueSpec.Names {
					names = append(names, name.Name)
				}
				violations = append(violations, relative+": 非法生产包级 var "+strings.Join(names, ","))
			}
		}
	}
	return violations
}

// 同一组声明只能是接口断言或私有哨兵错误。两者都要求每个名字对应一个单参数调用。
func allowedPackageVariable(spec *ast.ValueSpec, imports map[string]string) bool {
	if len(spec.Names) == 0 || len(spec.Names) != len(spec.Values) {
		return false
	}
	assertion := spec.Names[0].Name == "_"
	for i, name := range spec.Names {
		call, ok := spec.Values[i].(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			return false
		}
		if !assertion {
			ref, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || name.Name == "_" || name.IsExported() || ref.Sel.Name != "New" || !namedSelector(ref, imports, "errors") {
				return false
			}
			continue
		}
		arg, ok := call.Args[0].(*ast.Ident)
		if spec.Type == nil || name.Name != "_" || !ok || arg.Name != "nil" {
			return false
		}
		if _, ok := ast.Unparen(call.Fun).(*ast.StarExpr); !ok {
			return false
		}
	}
	return true
}

func assertNoViolations(t *testing.T, violations []string) {
	t.Helper()
	if len(violations) == 0 {
		return
	}
	slices.Sort(violations)
	t.Fatalf("架构守卫发现 %d 个违规:\n%s", len(violations), strings.Join(violations, "\n"))
}
