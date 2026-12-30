//go:build linux && (amd64 || arm64)

package builtin

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"easycode/internal/executor/linuxfs"
	"easycode/internal/executor/linuxinstall"
	"easycode/internal/executor/process"
	"golang.org/x/sys/unix"
)

// 从受信根逐级打开并核对目录。后续解析使用同一个父目录句柄。
func trustedLinuxDirectory(path string) (*os.File, error) {
	f, err := openLinuxPath("/")
	if err != nil {
		return nil, err
	}
	fd := int(f.Fd())
	rest := strings.TrimPrefix(path, "/")
	for {
		var st unix.Stat_t
		if unix.Fstat(fd, &st) != nil || st.Uid != 0 || st.Mode&0022 != 0 {
			_ = f.Close()
			return nil, process.SandboxUnavailable
		}
		if rest == "" {
			return f, nil
		}
		var name string
		name, rest, _ = strings.Cut(rest, "/")
		fd, err = unix.Openat(fd, name, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		f = os.NewFile(uintptr(fd), path)
	}
}

// 读根之外只接受已批准的单文件。每次交接及放行前都从实际映像复核来源。
func (b *linuxBubblewrap) verifyFiles(ctx context.Context, g *linuxGrant, table linuxfs.Mounts) error {
	for _, file := range []*os.File{b.rule, b.tool} {
		if err := verifyLinuxSystemFile(ctx, file.Name(), file, table, nil); err != nil {
			return err
		}
	}
	for _, source := range g.sources {
		if linuxDevice(source.target) != 0 {
			continue
		}
		if rel, ok := strings.CutPrefix(b.imagePath, source.path+"/"); ok {
			return verifyLinuxFile(b.image, source.file, rel, false)
		}
	}
	if b.imagePath == linuxPublicCLI {
		return verifyLinuxSystemFile(ctx, linuxPublicCLI, b.image, table, g.check)
	}
	dir, err := linuxinstall.OpenUserProgram(b.imagePath, b.image, table)
	if err != nil {
		if g.evidence != nil {
			g.evidence.Stage = CheckProgram
		}
		return process.SandboxUnavailable
	}
	if b.installDir == nil {
		b.installDir = dir
	} else {
		defer dir.Close()
		if !linuxfs.SameEntry(int(dir.Fd()), int(b.installDir.Fd())) {
			return process.SandboxUnavailable
		}
	}
	return checkLinuxStorage(ctx, dir, g.check)
}

func verifyLinuxSystemFile(ctx context.Context, path string, file *os.File, table linuxfs.Mounts, check func(context.Context, *os.File) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := trustedLinuxDirectory(filepath.Dir(path))
	if err != nil {
		return process.SandboxUnavailable
	}
	defer dir.Close()
	if check != nil {
		if err := checkLinuxStorage(ctx, dir, check); err != nil {
			return err
		}
	}
	mid, err := linuxfs.MountID(int(file.Fd()))
	if err != nil || checkSourceMount(table, linuxSource{path, path, file, mid}) != nil {
		return process.SandboxUnavailable
	}
	return verifyLinuxFile(file, dir, filepath.Base(path), true)
}

func verifyLinuxFile(file, dir *os.File, relative string, system bool) error {
	st, err := linuxfs.VerifyFile(file, dir, relative)
	if err != nil || system && (st.Uid != 0 || st.Mode&0022 != 0 || file.Name() != linuxSystemRule && st.Mode&5 != 5) {
		return process.SandboxUnavailable
	}
	return nil
}
