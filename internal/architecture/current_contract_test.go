package architecture_test

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func importsByName(file *ast.File) map[string]string {
	result := make(map[string]string)
	for _, item := range file.Imports {
		value, _ := strconv.Unquote(item.Path.Value)
		name := path.Base(value)
		if value == "resty.dev/v3" {
			name = "resty"
		}
		if item.Name != nil {
			name = item.Name.Name
		}
		result[name] = value
	}
	return result
}

func namedSelector(selector *ast.SelectorExpr, imports map[string]string, path string) bool {
	qualifier, ok := selector.X.(*ast.Ident)
	return ok && qualifier.Obj == nil && imports[qualifier.Name] == path
}

type constructorFunction struct {
	decl          *ast.FuncDecl
	pkg, relative string
	imports       map[string]string
}

// 每个构建组合独立索引函数、字段与首返回值，互斥声明不会覆盖或串接。
type constructorIndex struct {
	functions map[string]constructorFunction
	types     map[string]string
}

func constructorViolations(repo repositorySource) []string {
	var failures []string
	targets := []string{"darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64", "freebsd/amd64"}
	views := make(map[string]constructorIndex)
	for _, target := range targets {
		views[target] = constructorIndex{make(map[string]constructorFunction), make(map[string]string)}
	}
	for pkg, source := range repo.packages {
		for relative, file := range source.files {
			imports := importsByName(file)
			covered := false
			for target, index := range views {
				ctx := build.Default
				ctx.GOOS, ctx.GOARCH, _ = strings.Cut(target, "/")
				ctx.CgoEnabled = false
				match, err := ctx.MatchFile(filepath.Join(repo.root, filepath.Dir(relative)), filepath.Base(relative))
				if err != nil {
					failures = append(failures, "build-constraint "+relative)
					break
				}
				if match {
					covered = true
					failures = append(failures, index.add(file, constructorFunction{nil, pkg, relative, imports})...)
				}
			}
			if !covered {
				failures = append(failures, "build-coverage "+relative)
			}
		}
	}
	for target, index := range views {
		for key, root := range index.functions {
			if strings.HasPrefix(root.decl.Name.Name, "New") {
				prefix := target + " " + root.relative + ":" + root.decl.Name.Name
				index.visit(key, make(map[string]bool), func(issue string) { failures = append(failures, prefix+" -> "+issue) })
			}
		}
	}
	slices.Sort(failures)
	return slices.Compact(failures)
}

func (index constructorIndex) add(file *ast.File, source constructorFunction) []string {
	qualify := func(x ast.Expr) string { return constructorType(x, source.pkg, source.imports) }
	for name, obj := range file.Scope.Objects {
		if spec, ok := obj.Decl.(*ast.TypeSpec); ok {
			if st, ok := spec.Type.(*ast.StructType); ok {
				for _, field := range st.Fields.List {
					for _, id := range field.Names {
						index.types[source.pkg+"."+name+"."+id.Name] = qualify(field.Type)
					}
				}
			}
		}
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Recv == nil && fn.Name.Name == "init" || fn.Name.Name == "_" {
			continue
		}
		owner := source.pkg
		if fn.Recv != nil {
			owner = qualify(fn.Recv.List[0].Type)
		}
		key := owner + "." + fn.Name.Name
		if _, exists := index.functions[key]; exists {
			return []string{"ambiguous declaration " + key}
		}
		source.decl = fn
		index.functions[key] = source
		if out := fn.Type.Results; out != nil && len(out.List) > 0 {
			index.types[key] = qualify(out.List[0].Type)
		}
	}
	return nil
}

func constructorIOCall(pkg, name string) bool {
	switch pkg {
	case "path/filepath":
		return slices.Contains([]string{"Abs", "Glob", "Walk", "WalkDir", "EvalSymlinks"}, name)
	case "net/http.Client":
		return name == "Do"
	case "syscall", "golang.org/x/sys/unix":
		return slices.Contains([]string{"Open", "Openat", "Close", "Fstat", "Fstatat", "Flock", "Mkdirat", "Renameat", "Renameat2", "RenameatxNp", "Unlinkat", "Read", "Write", "Fsync"}, name)
	case "os", "os.Root":
		switch name {
		case "OpenRoot", "OpenInRoot", "Open", "OpenFile", "Create", "ReadFile", "WriteFile", "ReadDir", "Mkdir", "MkdirAll", "Remove", "RemoveAll", "Rename", "Stat", "Lstat", "Getwd", "Chdir", "Chmod", "Chown", "Symlink", "Readlink", "CreateTemp", "MkdirTemp":
			return true
		}
	case "os.File", "io.Reader", "io.Writer", "net.Conn", "database/sql.DB", "os/exec.Cmd":
		return slices.Contains([]string{"Read", "ReadAt", "ReadDir", "Readdir", "Readdirnames", "Stat", "Write", "WriteAt", "WriteString", "Sync", "Close", "Start", "Run", "Output", "CombinedOutput", "Query", "Exec"}, name)
	case "net", "net/http", "database/sql":
		return slices.Contains([]string{"Dial", "DialTimeout", "Listen", "ListenPacket", "Get", "Post", "PostForm", "ListenAndServe", "Open"}, name)
	}
	return false
}

func TestAllConstructorsHaveExplicitLifecycle(t *testing.T) {
	assertNoViolations(t, constructorViolations(loadRepositorySource(t)))
}

// constructorType 解析显式类型，不把动态接口猜测为某个具体实现。
func constructorType(expression ast.Expr, pkg string, imports map[string]string) string {
	switch value := ast.Unparen(expression).(type) {
	case *ast.IndexExpr:
		return constructorType(value.X, pkg, imports)
	case *ast.IndexListExpr:
		return constructorType(value.X, pkg, imports)
	case *ast.StarExpr:
		return constructorType(value.X, pkg, imports)
	case *ast.Ident:
		return pkg + "." + value.Name
	case *ast.SelectorExpr:
		if owner, ok := value.X.(*ast.Ident); ok && imports[owner.Name] != "" {
			return imports[owner.Name] + "." + value.Sel.Name
		}
	}
	return ""
}

// 按词法声明绑定局部值，导入别名只在未被遮蔽的作用域有效。
func (index constructorIndex) visit(key string, seen map[string]bool, report func(string)) {
	fn, ok := index.functions[key]
	if !ok || seen[key] {
		return
	}
	seen[key] = true
	where := fn.relative + " " + key + " "
	type binding struct {
		target  string
		literal *ast.FuncLit
	}
	locals := make(map[token.Pos]binding)
	var resolve func(ast.Expr) string
	resolve = func(expr ast.Expr) string {
		switch x := ast.Unparen(expr).(type) {
		case *ast.Ident:
			if x.Obj == nil && (x.Name == "nil" || fn.imports[x.Name] != "") {
				return fn.imports[x.Name]
			}
			if x.Obj != nil && x.Obj.Kind == ast.Var {
				if local := locals[x.Obj.Pos()]; local.target != "" || local.literal != nil {
					return local.target
				}
				switch decl := x.Obj.Decl.(type) {
				case *ast.Field:
					return constructorType(decl.Type, fn.pkg, fn.imports)
				case *ast.ValueSpec:
					return constructorType(decl.Type, fn.pkg, fn.imports)
				}
				return ""
			}
			return fn.pkg + "." + x.Name
		case *ast.CompositeLit:
			return constructorType(x.Type, fn.pkg, fn.imports)
		case *ast.UnaryExpr:
			return resolve(x.X)
		case *ast.StarExpr:
			return resolve(x.X)
		case *ast.IndexExpr:
			return resolve(x.X)
		case *ast.IndexListExpr:
			return resolve(x.X)
		case *ast.CallExpr:
			return index.types[resolve(x.Fun)]
		case *ast.SelectorExpr:
			field := resolve(x.X) + "." + x.Sel.Name
			if typ, ok := index.types[field]; ok && index.functions[field].decl == nil {
				return typ
			}
			return field
		}
		return ""
	}
	// 保存函数值不会运行其函数体，仅在构造路径实际调用时沿静态绑定进入。
	value := func(expr ast.Expr) binding {
		expr = ast.Unparen(expr)
		lit, _ := expr.(*ast.FuncLit)
		if id, ok := expr.(*ast.Ident); ok && id.Obj != nil {
			lit = locals[id.Obj.Pos()].literal
		}
		return binding{resolve(expr), lit}
	}
	active := make(map[*ast.FuncLit]bool)
	var inspect func(ast.Node) bool
	inspect = func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.GoStmt:
			report(where + "goroutine")
		case *ast.ValueSpec:
			for i := range min(len(v.Names), len(v.Values)) {
				locals[v.Names[i].Pos()] = value(v.Values[i])
			}
		case *ast.AssignStmt:
			// 多值赋值先解析右侧。来源未知也要清除旧函数，接收者仍可按声明类型解析。
			values := make([]binding, len(v.Lhs))
			for i := range min(len(values), len(v.Rhs)) {
				values[i] = value(v.Rhs[i])
			}
			for i, left := range v.Lhs {
				if id, ok := left.(*ast.Ident); ok && id.Obj != nil {
					locals[id.Obj.Pos()] = values[i]
				}
			}
		case *ast.CallExpr:
			call := value(v.Fun)
			if lit := call.literal; lit != nil && !active[lit] {
				active[lit] = true
				ast.Inspect(lit.Body, inspect)
				delete(active, lit)
			}
			target := call.target
			index.visit(target, seen, report)
			if pos := strings.LastIndexByte(target, '.'); pos > 0 && constructorIOCall(target[:pos], target[pos+1:]) {
				report(where + "I/O " + target)
			}
		}
		return true
	}
	ast.Inspect(fn.decl.Body, inspect)
}

func TestConstructorBuildBoundaries(t *testing.T) {
	dir := t.TempDir()
	files := map[string]*ast.File{}
	for name, src := range map[string]string{
		"entry.go":       "package p; func NewThing(x T){helper(x)};func (T) OpenRoot(){}",
		"extra_plan9.go": "package p",
		"deferred.go":    `package p;import "os";func NewReader()func(){return func(){os.Open(".")}}`,
		"type.go":        `package p; import h "net/http"; type T struct{ c *h.Client }`,
		"h_linux.go": `package p; import u "golang.org/x/sys/unix"
			func helper(x T){
				x.c.Do(nil)
				open := func(){ u.Openat(0,".",0,0) }
				alias := open
				alias()
			}`,
		"h_darwin.go": `package p; import "os"; func helper(x T){ {os:=x;os.OpenRoot()};var run func();run=func(){os.OpenRoot(".")};run() }`,
		"h_windows.go": `package p; import "os/exec"
			type task func()
			func run(){ var c *exec.Cmd; func(){c.Run()}() }
			func helper(x T){ var f task=run; f() }`,
		"other.go":       "//go:build !darwin && !linux && !windows\npackage p; func helper(x T){go helper(x)}",
		"safe_darwin.go": `package p; import "os"; func NewLocal(){run:=func(){os.Open(".")}; run=onlyHere; run()};func onlyHere(){}`,
		"safe_linux.go":  `package p; import "os"; func onlyHere(){ os.Open(".") }`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = f
	}
	got := constructorViolations(repositorySource{dir, map[string]*sourcePackage{"p": {files: files}}})
	want := []string{
		"build-coverage extra_plan9.go",
		"darwin/arm64 entry.go:NewThing -> h_darwin.go p.helper I/O os.OpenRoot",
		"freebsd/amd64 entry.go:NewThing -> other.go p.helper goroutine",
		"linux/amd64 entry.go:NewThing -> h_linux.go p.helper I/O golang.org/x/sys/unix.Openat",
		"linux/amd64 entry.go:NewThing -> h_linux.go p.helper I/O net/http.Client.Do",
		"linux/arm64 entry.go:NewThing -> h_linux.go p.helper I/O golang.org/x/sys/unix.Openat",
		"linux/arm64 entry.go:NewThing -> h_linux.go p.helper I/O net/http.Client.Do",
		"windows/amd64 entry.go:NewThing -> h_windows.go p.run I/O os/exec.Cmd.Run",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("构造路径 %v，预期 %v", got, want)
	}
}
