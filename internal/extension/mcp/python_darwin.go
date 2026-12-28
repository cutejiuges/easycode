package mcp

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/executor/stdio"
)

type pythonRuntime struct {
	library, framework, launcher string
}

func resolvePython(ctx context.Context, ref programRef) (pythonRuntime, error) {
	var py pythonRuntime
	base, ok := strings.CutSuffix(ref.path, "/Resources/Python.app/Contents/MacOS/Python")
	if !ok || !ref.ownedBySystem {
		return py, UnsafeProgram
	}
	ver := filepath.Base(base)
	if !strings.HasPrefix(ver, "3.") || !pythonVersion(ver) {
		return py, UnsafeProgram
	}
	py = pythonRuntime{library: base + "/lib/python" + ver, framework: base + "/Python3", launcher: base + "/bin/python" + ver}
	if !stdio.Protected(ctx, py.framework, false) || !stdio.Protected(ctx, py.library, true) || !stdio.Protected(ctx, py.launcher, false) {
		return py, UnsafeProgram
	}
	return py, nil
}

func (py pythonRuntime) authorize(program *stdio.Program) {
	program.Files = append(program.Files, py.framework, py.launcher)
	program.Trees = append(program.Trees, py.library)
}

// 仅用受保护解释器随附的打包库判定目标标签、约束与标记，不从任何候选中导入代码。
// 读取的元数据和写回的索引均限于宿主本次生成的数据文件。求解和安装始终由 uv 负责。
const wheelFilter = `
import json,sys
sys.path.append(sys.argv[1])
from pip._vendor.packaging.requirements import Requirement
from pip._vendor.packaging.tags import sys_tags
from pip._vendor.packaging.utils import parse_wheel_filename
from pip._vendor.packaging.specifiers import SpecifierSet
from pip._vendor.packaging.version import Version
from pip._vendor.packaging.markers import default_environment
env = default_environment()
env['extra'] = ''
python = env['python_full_version']
with open('candidate.json') as f:
    data = json.load(f)
out = []
if data['mode']=='index':
    order = {}
    for tag in sys_tags():
        if tag not in order: order[tag]=len(order)
    candidates = {}
    spec = SpecifierSet(data['constraint'])
    for row in data['files']:
        try:
            name,ver,build,tags = parse_wheel_filename(row['filename'])
            ranks = [order[t] for t in tags if t in order]
            if not ranks or name!=data['name'] or not spec.contains(ver): continue
            if not SpecifierSet(row.get('requires-python') or '').contains(python): continue
        except ValueError:
            continue
        choice = (min(ranks),row['filename'])
        if ver not in candidates or choice<candidates[ver]:
            candidates[ver]=choice
    for ver in sorted(candidates,reverse=True)[:3]:
        out.append({'name':candidates[ver][1],'constraint':str(ver)})
else:
    if not SpecifierSet(data['constraint']).contains(python): raise ValueError()
    for text in data.get('requires') or ():
        r=Requirement(text)
        if r.url: raise ValueError()
        if r.marker and not r.marker.evaluate(env): continue
        if r.extras: raise ValueError()
        out.append({'name':r.name,'constraint':str(r.specifier)})
with open('filtered.json','x') as f:
    json.dump(out,f)
`

type wheelQuery struct {
	Name       string `json:"name"`
	Constraint string `json:"constraint"`
}

type wheelInput struct {
	Mode       string      `json:"mode"`
	Name       string      `json:"name"`
	Constraint string      `json:"constraint"`
	Requires   []string    `json:"requires,omitempty"`
	Files      []wheelFile `json:"files,omitempty"`
}

func (w *wheelSolver) filter(ctx context.Context, p *preparation, input wheelInput) ([]wheelQuery, error) {
	path := w.python.library + "/site-packages"
	if !stdio.Protected(ctx, path+"/pip/_vendor/packaging", true) {
		return nil, NoProgram
	}
	raw, e := codec.MarshalStable(input)
	if e != nil || len(raw) > 16<<20 {
		return nil, PackageLimit
	}
	if writePrivate(p.project+"/candidate.json", raw) != nil {
		return nil, UnsafeTree
	}
	defer os.Remove(p.project + "/candidate.json")
	cmd := p.command(0, []string{"-I", "-S", "-B", "-c", wheelFilter, path})
	w.python.authorize(&cmd.Program)
	if err := p.run(ctx, cmd, nil); err != nil {
		return nil, err
	}
	out := p.project + "/filtered.json"
	defer os.Remove(out)
	b, err := readPrivate(ctx, out, 1<<20)
	var result []wheelQuery
	if err != nil || codec.UnmarshalRecord(b, &result) != nil || len(result) > maxDistributions {
		return nil, BadPackage
	}
	return result, nil
}
