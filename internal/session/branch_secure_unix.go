//go:build darwin || linux

package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"

	"golang.org/x/sys/unix"
)

func (root *secureRoot) publicationHooks() securePathHooks { return root.hooks }

func (root *secureRoot) syncJournalFile(file *os.File) error {
	if sync := root.hooks.syncJournalFile; sync != nil {
		return sync(file)
	}
	return file.Sync()
}

func (root *secureRoot) syncJournalDirectory(directory *os.File) error {
	if sync := root.hooks.syncJournalDirectory; sync != nil {
		return sync(directory)
	}
	return directory.Sync()
}

func (root *secureRoot) checkJournalRoute(relative string, directory *os.File, name string, file *os.File) error {
	// 日期路径每次都从原根句柄重新验证，禁止在被挪走的旧日期目录确认发布。
	rootFD, err := unix.Open(root.file.Name(), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("inspect canonical session data root: %w", err)
	}
	canonicalRoot := os.NewFile(uintptr(rootFD), "session-data-root")
	rootErr := sameJournalDirectory(root.file, canonicalRoot)
	if err := errors.Join(rootErr, canonicalRoot.Close()); err != nil {
		return err
	}
	canonicalDirectory, err := root.openDirectory(context.Background(), path.Dir(relative), directoryExisting)
	if err != nil {
		return err
	}
	resultErr := sameJournalDirectory(directory, canonicalDirectory)
	if err := errors.Join(resultErr, canonicalDirectory.Close()); err != nil {
		return err
	}
	return checkJournalEntry(directory, name, file)
}

func sameJournalDirectory(held, canonical *os.File) error {
	a, err := held.Stat()
	if err != nil {
		return err
	}
	b, err := canonical.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(a, b) || !a.IsDir() || a.Mode().Perm() != 0o700 {
		return fmt.Errorf("journal directory identity changed")
	}
	var stat unix.Stat_t
	if err := unix.Fstat(int(held.Fd()), &stat); err != nil {
		return err
	}
	if stat.Uid != uint32(os.Geteuid()) || stat.Mode&0o7777 != 0o700 {
		return fmt.Errorf("journal directory ownership is unsafe")
	}
	return nil
}

func checkJournalEntry(directory *os.File, name string, file *os.File) error {
	var entry, held unix.Stat_t
	if err := unix.Fstatat(int(directory.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("inspect journal entry: %w", err)
	}
	if err := unix.Fstat(int(file.Fd()), &held); err != nil {
		return fmt.Errorf("inspect held journal: %w", err)
	}
	if entry.Dev != held.Dev || entry.Ino != held.Ino || held.Mode&0o170000 != unix.S_IFREG ||
		held.Mode&0o7777 != 0o600 || held.Uid != uint32(os.Geteuid()) || held.Nlink != 1 {
		return fmt.Errorf("journal entry identity or ownership changed")
	}
	return nil
}

func unlinkJournalStage(directory *os.File, name string) error {
	if err := unix.Unlinkat(int(directory.Fd()), name, 0); err != nil {
		return fmt.Errorf("remove staged journal: %w", err)
	}
	return nil
}
