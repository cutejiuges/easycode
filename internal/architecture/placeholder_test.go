package architecture_test

import (
	"go/ast"
	"go/token"
	"regexp"
	"strings"
)

type placeholder struct {
	stage, symbol string
}

func approvedPlaceholders() map[string]placeholder {
	return map[string]placeholder{
		"internal/domain/types.go":      {"P3", "ItemID,CallID"},
		"internal/protocol/event.go":    {"P3", "Event"},
		"internal/extension/mcp/mcp.go": {"P6", "Client"},
		"internal/subagent/control.go":  {"P7", "Control"},
		"internal/telemetry/logger.go":  {"P8", "NewLogger"},
	}
}

var stageTODO = regexp.MustCompile(`TODO\((P[0-9]+)\)`)

func checkPlaceholder(file *ast.File, entry placeholder, imports map[string]string, report reportViolation) {
	count := 0
	for _, group := range file.Comments {
		for _, comment := range group.List {
			for _, match := range stageTODO.FindAllStringSubmatch(comment.Text, -1) {
				count++
				if match[1] != entry.stage || !strings.Contains(comment.Text, "由后续 OpenSpec 同时提供真实消费者、验证与测试时启用，否则删除") {
					report("placeholder", match[0])
				}
			}
		}
	}
	if entry.stage == "" {
		return
	}
	if count != 1 {
		report("placeholder", entry.stage)
	}
	for _, name := range strings.Split(entry.symbol, ",") {
		obj := file.Scope.Lookup(name)
		if name == "NewLogger" {
			if obj == nil || obj.Kind != ast.Fun {
				report("placeholder", name)
			}
		} else if obj == nil || obj.Kind != ast.Typ {
			report("placeholder", name)
		} else if name == "Event" {
			checkEventFields(obj.Decl.(*ast.TypeSpec), imports, report)
		}
	}
}

func checkEventFields(spec *ast.TypeSpec, imports map[string]string, report reportViolation) {
	required := map[string]bool{"ItemID": true, "CallID": true}
	if typ, ok := spec.Type.(*ast.StructType); ok {
		for _, field := range typ.Fields.List {
			for _, id := range field.Names {
				if constructorType(field.Type, "", imports) == internalPath+"domain."+id.Name {
					delete(required, id.Name)
				}
			}
		}
	}
	for name := range required {
		report("placeholder", "Event."+name)
	}
}

// 取各平台导入边的并集。违规定位到首次引用保留包的那条边。
func hostDependencies(packages map[string]*sourcePackage) map[string]bool {
	visited := make(map[string]bool)
	var visit func(string)
	visit = func(path string) {
		if visited[path] || packages[path] == nil {
			return
		}
		visited[path] = true
		for child := range packages[path].imports {
			visit(child)
		}
	}
	visit(internalPath + "runtime")
	visit(internalPath + "app")
	return visited
}

func reservedID(name string) bool { return name == "ItemID" || name == "CallID" }

// 取址、解引用及括号不改变预留字段的归属。
func identityOperand(expr ast.Expr) ast.Expr {
	switch v := ast.Unparen(expr).(type) {
	case *ast.StarExpr:
		return identityOperand(v.X)
	case *ast.UnaryExpr:
		if v.Op == token.AND {
			return identityOperand(v.X)
		}
	}
	return ast.Unparen(expr)
}

func checkReservedIdentity(node ast.Node, imports map[string]string, report reportViolation) {
	event := func(expr ast.Expr) bool { return constructorType(expr, "", imports) == internalPath+"protocol.Event" }
	switch ref := node.(type) {
	case *ast.CompositeLit:
		if !event(ref.Type) {
			return
		}
		for _, element := range ref.Elts {
			if pair, ok := element.(*ast.KeyValueExpr); ok {
				if key, ok := pair.Key.(*ast.Ident); ok && reservedID(key.Name) {
					report("reserved-id", "Event."+key.Name)
				}
			}
		}
	case *ast.SelectorExpr:
		if !reservedID(ref.Sel.Name) {
			return
		}
		receiver := identityOperand(ref.X)
		if literal, ok := receiver.(*ast.CompositeLit); ok && event(literal.Type) {
			report("reserved-id", "Event."+ref.Sel.Name)
		}
		owner, ok := receiver.(*ast.Ident)
		if !ok {
			return
		}
		if owner.Obj == nil {
			if imports[owner.Name] == internalPath+"domain" {
				report("reserved-id", "domain."+ref.Sel.Name)
			}
			return
		}
		var typ ast.Expr
		var values []ast.Expr
		switch decl := owner.Obj.Decl.(type) {
		case *ast.Field:
			typ = decl.Type
		case *ast.ValueSpec:
			typ, values = decl.Type, decl.Values
		case *ast.AssignStmt:
			values = decl.Rhs
		}
		if typ == nil && len(values) == 1 {
			if value, ok := identityOperand(values[0]).(*ast.CompositeLit); ok {
				typ = value.Type
			}
		}
		if event(typ) {
			report("reserved-id", "Event."+ref.Sel.Name)
		}
	}
}
