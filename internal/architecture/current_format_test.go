package architecture_test

import (
	"go/ast"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

var obsoleteSuffix = regexp.MustCompile(`(Legacy|V[0-9]+)$`)

func formatMarker(name string) bool {
	value := strings.ToLower(strings.ReplaceAll(name, "_", ""))
	// Version 要匹配完整字段或词尾，Conversion 等普通业务词不能命中。
	if value == "version" || strings.HasSuffix(name, "Version") || strings.HasSuffix(strings.ToLower(name), "_version") {
		return true
	}
	for _, suffix := range []string{"schemaversion", "payloadversion", "formatversion", "canary", "formatrevision", "schemarevision", "payloadrevision", "promptrevision"} {
		if strings.HasSuffix(value, suffix) {
			return true
		}
	}
	return false
}

func checkCurrentType(pkg string, s *ast.TypeSpec, report reportViolation) {
	name := s.Name.Name
	if obsoleteSuffix.MatchString(name) {
		report("historical-type", name)
	}
	switch pkg + "." + name {
	case "session.Record", "session.checksumEnvelope", "session.NativeCommitPayload",
		"provider.NativeCommitEnvelope", "provider.CheckpointEnvelope", "provider.checkpointRecord",
		"provider.CompactionSource", "provider.compactionSourceRecord", "session/catalog.Entry",
		"protocol.Event", "protocol.Command", "context.ContextPlan":
	default:
		return
	}
	typ, ok := s.Type.(*ast.StructType)
	if !ok {
		return
	}
	for _, field := range typ.Fields.List {
		for _, id := range field.Names {
			if formatMarker(id.Name) {
				report("format-marker", name+"."+id.Name)
			}
		}
		if field.Tag != nil {
			tag, _ := strconv.Unquote(field.Tag.Value)
			key, _, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ",")
			if formatMarker(key) {
				report("format-marker", name+"."+key)
			}
		}
	}
}

func checkCurrentFunction(d *ast.FuncDecl, report reportViolation) {
	name := d.Name.Name
	if obsoleteSuffix.MatchString(name) && (strings.HasPrefix(name, "New") || decoderName(name)) {
		report("historical-function", name)
	}
	if d.Body == nil {
		return
	}
	ast.Inspect(d.Body, func(node ast.Node) bool {
		switch branch := node.(type) {
		case *ast.BlockStmt:
			// 提前返回与显式 else 都可以在两个解码器之间分派。
			for i, stmt := range branch.List {
				cond, ok := stmt.(*ast.IfStmt)
				if !ok || cond.Else != nil || i+1 == len(branch.List) || len(cond.Body.List) == 0 {
					continue
				}
				_, early := cond.Body.List[len(cond.Body.List)-1].(*ast.ReturnStmt)
				next, fallback := branch.List[i+1].(*ast.ReturnStmt)
				if early && fallback && routesByFormat(cond.Cond) && competingDecoders(cond.Body, next) {
					report("decoder-dispatch", name)
				}
			}
		case *ast.IfStmt:
			if branch.Else != nil && routesByFormat(branch.Cond) && competingDecoders(branch.Body, branch.Else) {
				report("decoder-dispatch", name)
			}
		case *ast.SwitchStmt:
			byFormat := routesByFormat(branch.Tag)
			var cases []ast.Node
			for _, statement := range branch.Body.List {
				clause := statement.(*ast.CaseClause)
				if branch.Tag == nil {
					for _, expr := range clause.List {
						byFormat = byFormat || routesByFormat(expr)
					}
				}
				cases = append(cases, clause)
			}
			if byFormat && competingDecoders(cases...) {
				report("decoder-dispatch", name)
			}
		}
		return true
	})
}

func routesByFormat(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	for node := range ast.Preorder(expr) {
		if id, ok := node.(*ast.Ident); ok && (formatMarker(id.Name) || strings.HasSuffix(strings.ToLower(id.Name), "revision")) {
			return true
		}
	}
	return false
}

func decoderName(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, "decode") || strings.HasPrefix(name, "unmarshal")
}

// 比较不同分支直接选择的解码器，正常 kind 分派和单纯 revision 比较均不命中。
func competingDecoders(branches ...ast.Node) bool {
	var previous []map[string]bool
	for _, branch := range branches {
		if branch == nil {
			continue
		}
		// 同一分支可能先解公共头部，再按版本选择实际解码器。
		targets := make(map[string]bool)
		ast.Inspect(branch, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.FuncLit, *ast.SwitchStmt:
				return false
			case *ast.CallExpr:
				switch fn := n.Fun.(type) {
				case *ast.Ident:
					if decoderName(fn.Name) {
						targets[fn.Name] = true
					}
				case *ast.SelectorExpr:
					if owner, ok := fn.X.(*ast.Ident); ok && decoderName(fn.Sel.Name) {
						targets[owner.Name+"."+fn.Sel.Name] = true
					}
				}
			}
			return true
		})
		if len(targets) == 0 {
			continue
		}
		// 两个分支各自选择不同的解码器才构成分派。只多读一段元数据不算。
		for _, other := range previous {
			common := 0
			for name := range other {
				if targets[name] {
					common++
				}
			}
			if common < min(len(other), len(targets)) {
				return true
			}
		}
		previous = append(previous, targets)
	}
	return false
}
