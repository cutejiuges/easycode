package builtin

import (
	"context"
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// 只检查标记是否存在，不读关联内容，不为外部仓库追加任何 Git 权限。
func (repo *gitRepository) nestedBoundary(ctx context.Context, parent string) (string, error) {
	current := repo.directory
	defer func() {
		if current != repo.directory {
			_ = current.Close()
		}
	}()
	for rest := parent; rest != ""; {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		part, tail, _ := strings.Cut(rest, "/")
		fd, err := openWorkspaceRelative(current, part, unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_RDONLY|unix.O_NOFOLLOW, nil)
		if err != nil {
			return "", err
		}
		if current != repo.directory {
			_ = current.Close()
		}
		current = os.NewFile(uintptr(fd), "git-descendant")
		var marker unix.Stat_t
		err = unix.Fstatat(int(current.Fd()), ".git", &marker, unix.AT_SYMLINK_NOFOLLOW)
		if !errors.Is(err, unix.ENOENT) {
			return parent[:len(parent)-len(tail)], err
		}
		rest = tail
	}
	return "", nil
}
