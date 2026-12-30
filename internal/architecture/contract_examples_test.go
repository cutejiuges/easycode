package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"testing"
)

func TestContractBoundaryExamples(t *testing.T) {
	const ready = `import t "easycode/internal/tool"
`
	for _, tc := range []struct{ pkg, src, rule, symbol string }{
		{"runtime/sub", `import t "easycode/internal/provider/transport"`, "dependency", internalPath + "provider/transport"},
		{"session/sub", `import _ "easycode/internal/app/host"`, "dependency", internalPath + "app/host"},
		{"tui/view", `import . "easycode/internal/session/artifact/storage"`, "dependency", internalPath + "session/artifact/storage"},
		{"runtime", `import "easycode/internal/tool/builtin/fs"`, "dependency", internalPath + "tool/builtin/fs"},
		{"executor/linuxinstall", `import "easycode/internal/tool/builtin"`, "dependency", internalPath + "tool/builtin"},
		{"runtime", `import "easycode/internal/executor/linuxinstall"`, "dependency", internalPath + "executor/linuxinstall"},
		{"runtime/sub", `import . "easycode/internal/provider"`, "provider-flow", internalPath + "provider"},
		{"provider/shared", `import "easycode/internal/provider/openai/wire"`, "dependency", internalPath + "provider/openai/wire"},
		{"provider", `import "easycode/internal/provider/transport"`, "", ""},
		{"tui", `import "easycode/internal/providerx"`, "", ""},
		{"session/artifact", `import "easycode/internal/tool"`, "", ""},
		{"protocol/sub", `import _ "resty.dev/v3"`, "core-resource", "resty.dev/v3"},
		{"domain", `import . "path/filepath"`, "core-resource", "path/filepath"},
		{"domain", `import fp "path/filepath"; var walk=fp.WalkDir`, "core-resource", "path/filepath.WalkDir"},
		{"domain", `import "path/filepath"; var clean=filepath.Clean; func f(filepath local){filepath.Glob()}`, "", ""},
		{"tool", `type input map[string]any; func NewInput(data input){}`, "dynamic-type", "NewInput"},
		{"tool", `type box = map[string][]any; func NewInput(v func() struct{Data box}){}`, "dynamic-type", "NewInput"},
		{"tool", `type Sink interface{ Accept(x []interface{}) }`, "dynamic-type", "Sink"},
		{"session", `type RecordDraft struct{ payload map[string]any }`, "dynamic-type", "RecordDraft.payload"},
		{"provider", `func NewEntry[E any](v E) []any { return nil }`, "dynamic-type", "NewEntry"},
		{"provider", `import "encoding/json"; type Sample[E any] struct{ Raw json.RawMessage; Read func() E }`, "", ""},
		{"session/catalog", `import j "encoding/json"; var read = j.NewDecoder`, "json-entry", "encoding/json.NewDecoder"},
		{"app", `import . "encoding/json"`, "json-entry", "encoding/json"},
		{"app", `import j "encoding/json"; var raw j.RawMessage; func f(j local){ j.Unmarshal() }`, "", ""},
		{"codec", `import s "github.com/bytedance/sonic"; var cfg = s.ConfigFastest`, "mutable-codec", "github.com/bytedance/sonic.ConfigFastest"},
		{"codec", `import s "github.com/bytedance/sonic"; var f = s.Marshal`, "mutable-codec", "github.com/bytedance/sonic.Marshal"},
		{"codec", `import s "github.com/bytedance/sonic"; var cfg = s.Config{}.Froze()`, "", ""},
		{"session", "type Record struct{ X int `json:\"schema_version,omitempty\"` }", "format-marker", "Record.schema_version"},
		{"session/catalog", `const formatCanary=1`, "format-marker", "formatCanary"},
		{"provider", `type checkpointRecord struct{ PayloadVersion int }`, "format-marker", "checkpointRecord.PayloadVersion"},
		{"provider", `type CompactionSource struct{ promptRevision string }`, "format-marker", "CompactionSource.promptRevision"},
		{"provider", `type CompactionSource struct{ Conversion string; CommittedRevision uint64 }; type Opaque struct{ Version int }`, "", ""},
		{"headless", `type Record struct{ Version int }`, "", ""},
		{"tool", `type InputV2 struct{}`, "historical-type", "InputV2"},
		{"tool", `func decodeLegacy(){}`, "historical-function", "decodeLegacy"},
		{"tool", `func f(){ if x.Revision==1 {decodeOld()} else {decodeNow()} }`, "decoder-dispatch", "f"},
		{"session", `func read(){ switch record.Version { case 1: decodeHeader(); decodeFirst(); default: decodeHeader(); decodeSecond() } }`, "decoder-dispatch", "read"},
		{"tool", `func read() error { if revision==1 {return decodeOld()}; return decodeNow() }`, "decoder-dispatch", "read"},
		{"session", `func f(){ switch v.FormatVersion {case 1: old.Decode(); default: current.Decode()} }`, "decoder-dispatch", "f"},
		{"session", `func read(){ if v.ContentRevision > 0 { decodeMeta(); decodeBody() } else { decodeBody() } }`, "", ""},
		{"session", `func f(){ if v.Revision==1 {return}; switch v.Kind {case A: decodeA(); default: decodeB()} }`, "", ""},
		{"provider", `func NewPreparedSampleWithDiscard(){}`, "prepared-constructor", "NewPreparedSampleWithDiscard"},
		{"provider", `func NewPreparedToolOutputsWithDiscard(){}`, "prepared-constructor", "NewPreparedToolOutputsWithDiscard"},
		{"provider", ready + `func NewPreparedSample(a,b,c,d int, f func(), calls ...t.ReadyCall){}`, "prepared-constructor", "NewPreparedSample"},
		{"provider", `func NewPreparedToolOutputs(x, f func(), d int){}`, "prepared-constructor", "NewPreparedToolOutputs"},
		{"provider", ready + `func NewPreparedSample(a,b,c,d int, f,g func(), calls ...t.ReadyCall){}`, "", ""},
		{"provider", `func NewPreparedToolOutputs(x int, f,g func()){}`, "", ""},
		{"bridge", `import _ "easycode/internal/telemetry"`, "placeholder-import", "easycode/internal/telemetry"},
		{"app", `import d "easycode/internal/domain"; type ref d.ItemID`, "reserved-id", "domain.ItemID"},
		{"runtime", `import p "easycode/internal/protocol"; var v=p.Event{CallID:id}`, "reserved-id", "Event.CallID"},
		{"app", `import p "easycode/internal/protocol"; func f(v *p.Event){ _=v.ItemID }`, "reserved-id", "Event.ItemID"},
		{"runtime", `import p "easycode/internal/protocol"; func f(){e:=&p.Event{}; _=e.CallID}`, "reserved-id", "Event.CallID"},
		{"app", `func f(item Item){ _=item.CallID }`, "", ""},
		{"app", `// TODO(P6): 临时`, "placeholder", "TODO(P6)"},
		{"subagent", `type Control interface{}`, "subagent-placeholder", "Control"},
		{"subagent", `import _ "easycode/internal/session"`, "dependency", "easycode/internal/session"},
		{"subagent", "// TODO(P7): 缺少退出条件", "placeholder", "TODO(P7)"},
	} {
		name := "internal/" + tc.pkg + "/fixture_windows.go"
		rules := make(map[string]placeholder)
		if tc.pkg == "subagent" {
			name = "internal/subagent/control.go"
			rules[name] = approvedPlaceholders()[name]
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, "package "+path.Base(tc.pkg)+"\n"+tc.src, parser.ParseComments)
		if err != nil {
			t.Fatal(tc.src, err)
		}
		packages := map[string]*sourcePackage{
			internalPath + "runtime": {imports: map[string]struct{}{internalPath + "bridge": {}}},
			internalPath + tc.pkg:    {files: map[string]*ast.File{name: file}},
		}
		got := append(contractViolations(packages, rules), dependencyViolations(packages)...)
		var want []string
		if tc.rule != "" {
			want = []string{tc.rule + " " + name + " " + tc.symbol}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s 诊断 %v，预期 %v", tc.src, got, want)
		}
	}
}
