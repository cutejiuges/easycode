package architecture_test

import (
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const internalPath = modulePath + "/internal/"

func TestContractBoundaries(t *testing.T) {
	repo := loadRepositorySource(t)
	assertNoViolations(t, contractViolations(repo.packages, approvedPlaceholders()))
}

type reportViolation func(rule, symbol string)

func contractViolations(packages map[string]*sourcePackage, approved map[string]placeholder) []string {
	var failures []string
	approved = maps.Clone(approved)
	reachable := hostDependencies(packages)
	for path, pkg := range packages {
		local := strings.TrimPrefix(path, internalPath)
		layer, _, _ := strings.Cut(local, "/")
		core := slices.Contains([]string{"domain", "protocol", "tool", "session", "provider"}, layer)
		types := make(map[string][]ast.Expr)
		for _, file := range pkg.files {
			for _, spec := range file.Scope.Objects {
				typ, ok := spec.Decl.(*ast.TypeSpec)
				if !ok {
					continue
				}
				// 命名结构体由自己的字段守卫检查。其他定义和别名保留各平台的所有候选。
				if _, structure := typ.Type.(*ast.StructType); !structure || typ.Assign.IsValid() {
					types[typ.Name.Name] = append(types[typ.Name.Name], typ.Type)
				}
			}
		}
		for name, file := range pkg.files {
			report := func(rule, symbol string) {
				failures = append(failures, rule+" "+name+" "+symbol)
			}
			imports := importsByName(file)
			checkPlaceholder(file, approved[name], imports, report)
			delete(approved, name)
			checkImports(file, local, imports, reachable[path], report)
			if core || layer == "context" || layer == "runtime" || layer == "app" {
				checkDeclarations(file, local, core, types, imports, report)
			}
		}
	}
	for name, entry := range approved {
		failures = append(failures, "placeholder "+name+" "+entry.stage)
	}
	slices.Sort(failures)
	return slices.Compact(failures)
}

func resourceImport(path string) bool {
	switch path {
	case "os", "os/exec", "net", "net/http", "database/sql", "syscall", "golang.org/x/sys/unix", "golang.org/x/sys/windows",
		"resty.dev/v3", "github.com/coder/websocket", "github.com/charmbracelet/bubbletea", "github.com/charmbracelet/x/term":
		return true
	}
	return false
}

func checkImports(file *ast.File, pkg string, imports map[string]string, reachable bool, report reportViolation) {
	const sonic = "github.com/bytedance/sonic"
	host := inPackage(pkg, "app") || inPackage(pkg, "runtime")
	core := inPackage(pkg, "domain") || inPackage(pkg, "protocol")
	for _, imp := range file.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		dot := imp.Name != nil && imp.Name.Name == "."
		if core && resourceImport(path) || dot && (path == "path/filepath" || resourceImport(path)) {
			report("core-resource", path)
		}
		if dot && (host || inPackage(pkg, "context") || sharedProvider(pkg)) && (path == internalPath+"domain" || path == internalPath+"provider") {
			report("provider-flow", path)
		}
		if dot && (path == "encoding/json" || path == sonic) {
			report("json-entry", path)
		}
		if reachable && path == internalPath+"telemetry" {
			report("placeholder-import", path)
		}
	}
	for node := range ast.Preorder(file) {
		if spec, ok := node.(*ast.TypeSpec); ok && pkg == "subagent" {
			switch spec.Name.Name {
			case "Control", "ForkMode", "SpawnRequest", "Mailbox":
				report("subagent-placeholder", spec.Name.Name)
			}
		}
		if host {
			checkReservedIdentity(node, imports, report)
		}
		ref, ok := node.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		owner, ok := ref.X.(*ast.Ident)
		// 同名局部变量在当前文件有声明，导入限定名没有。
		if !ok || owner.Obj != nil {
			continue
		}
		name := ref.Sel.Name
		path := imports[owner.Name]
		if core && path == "path/filepath" && constructorIOCall(path, name) {
			report("core-resource", path+"."+name)
		}
		switch path {
		case "encoding/json":
			switch name {
			case "Marshal", "MarshalIndent", "Unmarshal", "NewEncoder", "NewDecoder", "Valid", "Compact", "Indent", "HTMLEscape", "Encoder", "Decoder":
				if pkg != "codec" {
					report("json-entry", path+"."+name)
				}
			}
		case sonic:
			if pkg != "codec" {
				report("json-entry", path+"."+name)
			} else if name != "Config" && name != "API" {
				report("mutable-codec", path+"."+name)
			}
		}
	}
}

func checkDeclarations(file *ast.File, pkg string, core bool, types map[string][]ast.Expr, imports map[string]string, report reportViolation) {
	checkType := func(name string, expr ast.Expr) {
		if core && dynamicType(expr, types, make(map[string]bool)) {
			report("dynamic-type", name)
		}
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Name.IsExported() {
				// 类型形参的 any 约束不属于值签名。
				checkType(name, &ast.FuncType{Params: d.Type.Params, Results: d.Type.Results})
			}
			if pkg == "provider" && !validPreparedConstructor(d, imports) {
				report("prepared-constructor", name)
			}
			checkCurrentFunction(d, report)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					checkCurrentType(pkg, s, report)
					checkBoundaryFields(s, checkType)
				case *ast.ValueSpec:
					if d.Tok == token.CONST && (pkg == "provider" || pkg == "session" || pkg == "session/catalog") {
						for _, id := range s.Names {
							if formatMarker(id.Name) {
								report("format-marker", id.Name)
							}
						}
					}
				}
			}
		}
	}
}

func checkBoundaryFields(s *ast.TypeSpec, check func(string, ast.Expr)) {
	name := s.Name.Name
	switch typ := s.Type.(type) {
	case *ast.StructType:
		for _, field := range typ.Fields.List {
			if len(field.Names) == 0 {
				check(name, field.Type)
			}
			for _, id := range field.Names {
				if id.IsExported() || name == "RecordDraft" {
					check(name+"."+id.Name, field.Type)
				}
			}
		}
	case *ast.InterfaceType:
		check(name, typ)
	default:
		if s.Name.IsExported() {
			check(name, typ)
		}
	}
}

// 仅递归检查值类型，忽略外包限定名和类型形参。本包类型按名称防环。
func dynamicType(expr ast.Expr, types map[string][]ast.Expr, seen map[string]bool) bool {
	found := false
	ast.Inspect(expr, func(node ast.Node) bool {
		if found {
			return false
		}
		switch n := node.(type) {
		case *ast.SelectorExpr:
			return false
		case *ast.Field:
			found = dynamicType(n.Type, types, seen)
			return false
		case *ast.Ident:
			if n.Obj != nil {
				if _, param := n.Obj.Decl.(*ast.Field); param {
					return false
				}
			}
			if !seen[n.Name] {
				seen[n.Name] = true
				defs := types[n.Name]
				found = n.Name == "any" && len(defs) == 0
				for _, def := range defs {
					if dynamicType(def, types, seen) {
						found = true
						break
					}
				}
			}
		case *ast.InterfaceType:
			found = len(n.Methods.List) == 0
		}
		return !found
	})
	return found
}

func validPreparedConstructor(d *ast.FuncDecl, imports map[string]string) bool {
	var slot int
	switch d.Name.Name {
	case "NewPreparedSampleWithDiscard", "NewPreparedToolOutputsWithDiscard":
		return false
	case "NewPreparedSample":
		slot = 4
	case "NewPreparedToolOutputs":
		slot = 1
	default:
		return true
	}
	var params []ast.Expr
	for _, f := range d.Type.Params.List {
		for range max(1, len(f.Names)) {
			params = append(params, f.Type)
		}
	}
	if slot == 4 {
		if len(params) != 7 {
			return false
		}
		ready, ok := params[6].(*ast.Ellipsis)
		if !ok || constructorType(ready.Elt, "", imports) != internalPath+"tool.ReadyCall" {
			return false
		}
	} else if len(params) != 3 {
		return false
	}
	for _, param := range params[slot : slot+2] {
		callback, ok := param.(*ast.FuncType)
		if !ok || callback.Params.NumFields() != 0 || callback.Results.NumFields() != 0 {
			return false
		}
	}
	return true
}
