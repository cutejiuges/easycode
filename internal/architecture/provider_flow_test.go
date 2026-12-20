package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestProviderFlowDependsOnBoundStrategies(t *testing.T) {
	repository := loadRepositorySource(t)
	var violations []string
	for path, pkg := range repository.packages {
		name := strings.TrimPrefix(path, internalPath)
		for fileName, file := range pkg.files {
			for _, violation := range providerFlowViolations(name, file) {
				violations = append(violations, fileName+": "+violation)
			}
		}
	}
	assertNoViolations(t, violations)
}

func providerFlowViolations(pkg string, file *ast.File) []string {
	layer, _, _ := strings.Cut(pkg, "/")
	if layer != "app" && layer != "runtime" && layer != "context" && !sharedProvider(pkg) {
		return nil
	}
	imports := importsByName(file)
	var violations []string
	for _, decl := range file.Decls {
		fn, _ := decl.(*ast.FuncDecl)
		binding := fn != nil && isProviderBinding(pkg, fn)
		for node := range ast.Preorder(decl) {
			if ref, ok := node.(*ast.SelectorExpr); ok && layer != "app" && namedSelector(ref, imports, internalPath+"domain") &&
				(ref.Sel.Name == "ProviderAnthropic" || ref.Sel.Name == "ProviderOpenAI") {
				violations = append(violations, "共享流程直接引用具体 Provider 家族")
			}
			if expr, ok := node.(*ast.TypeAssertExpr); ok && !binding && (layer == "app" || layer == "runtime") {
				if selector, ok := expr.Type.(*ast.SelectorExpr); ok && namedSelector(selector, imports, internalPath+"provider") {
					violations = append(violations, "装配下游再次探测 Provider 操作 "+selector.Sel.Name)
				}
			}
		}
	}
	return violations
}

func isProviderBinding(pkg string, fn *ast.FuncDecl) bool {
	if fn.Recv != nil {
		return pkg == "app" && fn.Name.Name == "bindSession" && constructorType(fn.Recv.List[0].Type, pkg, nil) == "app.providerBinding"
	}
	return pkg == "app" && fn.Name.Name == "bindTranscriptProjector" ||
		pkg == "runtime" && fn.Name.Name == "bindProviderOperations"
}

func TestProviderFlowCheckDistinguishesIdentityAndDispatch(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "", `package runtime
import (
	d "easycode/internal/domain"
	p "easycode/internal/provider"
)
func same(left, right d.ProviderFamily) bool { return left == right }
func bindProviderOperations(c p.Conversation) { _, _ = c.(p.ToolResultPreparer) }
func choose(c p.Conversation) bool { return c.Family() == d.ProviderOpenAI }
func run(c p.Conversation) { _, _ = c.(p.ToolResultPreparer) }
func (other) bindProviderOperations(c p.Conversation) { _, _ = c.(p.ToolResultPreparer) }
`, 0)
	if err != nil {
		t.Fatal(err)
	}
	for pkg, want := range map[string]int{"runtime": 3, "runtime/sub": 4, "provider/openai": 0} {
		if got := providerFlowViolations(pkg, file); len(got) != want {
			t.Errorf("%s 分派和探测诊断 %v，预期 %d 条", pkg, got, want)
		}
	}
}
