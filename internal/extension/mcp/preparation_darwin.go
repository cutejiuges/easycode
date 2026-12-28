package mcp

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"easycode/internal/executor/stdio"
	"easycode/internal/extension/localfile"
	"easycode/internal/protocol"
)

// 安装锁只含可公开核验的包身份，不保留暂存位置、命令行或用户配置。
type distribution struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Digest   string   `json:"digest"`
	Location string   `json:"location"`
	Requires []string `json:"requires"`
}

type packageLock struct {
	verified [32]byte
	Entry    string         `json:"entry"`
	Packages []distribution `json:"packages"`
}

type downloadReview struct {
	updates chan protocol.MCPPreparation
	current protocol.MCPPreparation
	consent
	interpreter, installer programRef
}

// 面板只关心最近的进度。每个阶段由同一准备操作顺序推进，终态用原管理回执交付。
func (r *downloadReview) report(phase protocol.MCPPreparationPhase) {
	if r.updates == nil {
		return
	}
	r.current.Phase = phase
	select {
	case <-r.updates:
	default:
	}
	r.updates <- r.current
}

func (r *downloadReview) fetched(bytes int64) {
	r.current.Requests++
	r.current.Bytes = bytes
	r.report(protocol.MCPResolving)
}

type preparation struct {
	review                 *downloadReview
	form                   launchForm
	source                 Declaration
	loc                    Locations
	registry               *registry
	private, work, project string
	tools                  *localView
	budget                 expansion
}

type solver interface {
	install(context.Context, *preparation) (packageLock, error)
}

func packageTransport() http.RoundTripper {
	d := packageDialer{resolve: net.DefaultResolver.LookupNetIP, connect: (&net.Dialer{}).DialContext}
	return &http.Transport{DialContext: d.dial, DisableCompression: true, MaxIdleConns: 3,
		MaxResponseHeaderBytes: 64 << 10, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
}

func (r *downloadReview) prepare(ctx context.Context, loc Locations, key reviewKey, private string, transport http.RoundTripper) (packageLock, error) {
	var empty packageLock
	if err := r.accept(ctx, loc, key); err != nil {
		return empty, err
	}
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	form := r.source.entry
	var strategy solver
	plan := snapshotPlan{programs: []programInput{{program: r.interpreter, target: form.runtime}}}
	switch form.kind {
	case npmPackage:
		current, f, e := openProgram(ctx, loc, r.installer.requested, true)
		if e != nil {
			return empty, UnsafeProgram
		}
		f.Close()
		if !r.installer.same(current) || filepath.Base(current.path) != "npm-cli.js" {
			return empty, SourceChanged
		}
		plan.inputs = []snapshotInput{{base: filepath.Dir(filepath.Dir(filepath.Dir(current.path))), relative: "npm", target: "npm", scope: toolFiles}}
		strategy = &npmSolver{}
	case wheelPackage:
		plan.programs = append(plan.programs, programInput{program: r.installer, target: "uv"})
		strategy = &wheelSolver{}
	default:
		return empty, DeniedDownload
	}
	private = localfile.SystemPath(private)
	tools, err := plan.mount(ctx, loc, private)
	if err != nil {
		return empty, err
	}
	defer tools.image.Close()
	if err = tools.check(ctx, loc, true); err != nil {
		return empty, err
	}
	work := filepath.Join(private, "work")
	p := &preparation{review: r, form: form, source: r.source, loc: loc, private: private, work: work, project: filepath.Join(work, "project"), tools: tools}
	for _, dir := range []string{work, p.project, work + "/tmp", work + "/home", private + "/downloads"} {
		if os.Mkdir(dir, 0700) != nil {
			return empty, UnsafeTree
		}
	}
	p.registry = openRegistry(form.kind, form.distribution, transport)
	defer p.registry.close()
	p.registry.fetched = r.fetched
	p.registry.check = func(ctx context.Context) error { return r.source.recheck(ctx, loc) }
	lock, err := strategy.install(ctx, p)
	if err != nil {
		return empty, err
	}
	r.report(protocol.MCPVerifying)
	if err = ctx.Err(); err != nil {
		return empty, err
	}
	if err = tools.check(ctx, loc, true); err != nil {
		return empty, err
	}
	if err = tools.image.Close(); err != nil {
		return empty, Unavailable
	}
	if err = r.source.recheck(ctx, loc); err != nil {
		return empty, err
	}
	return lock, nil
}

func (v *localView) executable(i int) string {
	p := v.programs[i]
	if p.ownedBySystem {
		return p.path
	}
	return filepath.Join(v.image.Path(), p.Path)
}

func (p *preparation) command(index int, args []string) stdio.Preparation {
	return stdio.Preparation{Program: stdio.Program{Path: p.tools.executable(index), Directory: p.project, Args: args}, Temporary: p.work,
		Environment: []string{"HOME=" + p.work + "/home", "TMPDIR=" + p.work + "/tmp", "PATH=" + p.tools.image.Path()}}
}

type pipeHandler func(context.Context, io.Reader, io.Writer) error

// 只有求解阶段有查询管道。取消时唤醒读写，等待唯一进程所有者完成整组回收。
func (p *preparation) run(ctx context.Context, cmd stdio.Preparation, exchange pipeHandler) error {
	if err := p.source.recheck(ctx, p.loc); err != nil {
		return err
	}
	proc, err := stdio.StartPreparation(ctx, cmd)
	if err != nil {
		return Unavailable
	}
	stopped := make(chan struct{})
	interrupt := context.AfterFunc(ctx, func() { defer close(stopped); proc.Output().Close(); proc.Stop() })
	if exchange != nil {
		err = exchange(ctx, proc.Output(), proc.Input())
	} else {
		proc.Input().Close()
		var n int64
		n, err = io.Copy(io.Discard, io.LimitReader(proc.Output(), (1<<20)+1))
		if n > 1<<20 || err != nil {
			err = BadPackage
		}
	}
	proc.Output().Close()
	if err != nil {
		proc.Stop()
	}
	exit := proc.Wait(context.WithoutCancel(ctx))
	if !interrupt() {
		<-stopped
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if exit != nil {
		return BadPackage
	}
	return nil
}

func (p *preparation) seal(ctx context.Context, folder string, files map[string][32]byte) (*stdio.Image, error) {
	plan := snapshotPlan{inputs: []snapshotInput{{base: p.private, relative: folder, target: "files", scope: dependencies}}}
	v, err := plan.mount(ctx, p.loc, p.private)
	if err != nil {
		return nil, err
	}
	items := v.inputs[0].items
	if len(items) == len(files) {
		valid := true
		for _, it := range items {
			if it.Directory || files[it.Path] != it.Hash {
				valid = false
				break
			}
		}
		if valid {
			return v.image, nil
		}
	}
	v.image.Close()
	return nil, Integrity
}

func writePrivate(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return UnsafeTree
	}
	_, err = f.Write(data)
	if f.Close() != nil || err != nil {
		return UnsafeTree
	}
	return nil
}

func readPrivate(ctx context.Context, path string, maxSize int64) ([]byte, error) {
	f, err := localfile.Open(ctx, path, false, localfile.Options{})
	if err != nil {
		return nil, UnsafeTree
	}
	defer f.Close()
	st, err := ownedObject(f, false, false)
	if err != nil || st.Size > maxSize {
		return nil, UnsafeTree
	}
	b, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil || int64(len(b)) != st.Size {
		return nil, UnsafeTree
	}
	return b, nil
}
