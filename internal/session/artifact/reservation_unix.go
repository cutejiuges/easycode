//go:build darwin || linux

package artifact

import (
	"errors"
	"io"
	"os"
	"strings"

	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

const (
	pendingName     = "reservation.pending"
	reservationName = "reservation"
)

// 准备和发布使用同一把文件锁。返回本次持有的名字，供接收数据前的回滚使用。
func (c *Capture) reserve(spec reservationSpec) (string, error) {
	f, err := openObject(c.directory, pendingName, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return "", err
	}
	c.reservation = f
	if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return pendingName, tool.ArtifactReadUnavailable
	}
	n, err := f.WriteString(spec.wire)
	if err != nil || n != len(spec.wire) || f.Sync() != nil {
		return pendingName, tool.ArtifactReadUnavailable
	}
	if !sameEntry(c.directory, pendingName, f) || c.publish(c.directory, pendingName, reservationName) != nil {
		return pendingName, tool.ArtifactReadUnavailable
	}
	if c.syncDirectory(c.directory) != nil || c.syncDirectory(c.owner.thread) != nil ||
		!sameEntry(c.owner.thread, string(c.invocation), c.directory) {
		return reservationName, tool.ArtifactReadUnavailable
	}
	if err := c.owner.onlyReservation(c.directory, reservationName); err != nil {
		return reservationName, err
	}
	if !sameEntry(c.directory, reservationName, f) {
		return reservationName, tool.ArtifactReadUnavailable
	}
	return reservationName, nil
}

// 持有根对账锁且尚未打开任何流。名字被替换后不再尝试删除。
func (c *Capture) rollbackReservation(name string) error {
	thread := c.owner.thread
	if !sameEntry(thread, string(c.invocation), c.directory) {
		return tool.ArtifactReadUnavailable
	}
	if c.reservation != nil {
		if err := c.owner.removeReservation(c.directory, name, c.reservation); err != nil {
			return err
		}
	}
	if err := removeOwned(thread, string(c.invocation), c.directory, unix.AT_REMOVEDIR); err != nil {
		return err
	}
	return thread.Sync()
}

// 同步期间若出现其他对象，既不能开始写入，也不能撤走唯一计量依据。
func (s *Store) onlyReservation(dir *os.File, name string) error {
	entries, err := s.names(dir)
	if err != nil {
		return err
	}
	if len(entries) != 1 || entries[0] != name {
		return tool.ArtifactReadUnavailable
	}
	return nil
}

func (s *Store) removeReservation(dir *os.File, name string, file *os.File) error {
	if err := s.onlyReservation(dir, name); err != nil {
		return err
	}
	return removeOwned(dir, name, file, 0)
}

func sameEntry(parent *os.File, name string, owned *os.File) bool {
	_, err := checkEntry(parent, name, owned)
	return err == nil
}

func checkEntry(parent *os.File, name string, owned interface{ Fd() uintptr }) (unix.Stat_t, error) {
	var opened unix.Stat_t
	if err := unix.Fstat(int(owned.Fd()), &opened); err != nil {
		return opened, err
	}
	_, err := checkNamedEntry(parent, name, opened)
	return opened, err
}

func privateEntry(st unix.Stat_t) bool {
	return privateDirectory(st) || privateObject(st) && st.Nlink == 1
}

// 同一 inode 的权限或链接数也可能变化。先查名字，保留活跃暂存消失时的 ENOENT。
func checkNamedEntry(parent *os.File, name string, opened unix.Stat_t) (unix.Stat_t, error) {
	var entry unix.Stat_t
	if err := unix.Fstatat(int(parent.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return entry, err
	}
	if opened.Dev != entry.Dev || opened.Ino != entry.Ino || opened.Mode&unix.S_IFMT != entry.Mode&unix.S_IFMT ||
		!privateEntry(opened) || !privateEntry(entry) {
		return entry, tool.ArtifactReadUnavailable
	}
	return entry, nil
}

func removeOwned(parent *os.File, name string, owned *os.File, flags int) error {
	if !sameEntry(parent, name, owned) {
		return tool.ArtifactReadUnavailable
	}
	return unix.Unlinkat(int(parent.Fd()), name, flags)
}

// reservationState 的文件由本次对账或维护持有，关闭前不得释放取得的排他锁。
type reservationState struct {
	name   string
	file   *os.File
	spec   reservationSpec
	active bool
}

func (s *Store) inspectReservation(dir *os.File) (reservationState, error) {
	name := reservationName
	f, err := s.openQuota(dir, name)
	if errors.Is(err, unix.ENOENT) {
		name = pendingName
		f, err = s.openQuota(dir, name)
		if errors.Is(err, unix.ENOENT) {
			return reservationState{}, nil
		}
	}
	if err != nil {
		return reservationState{}, err
	}
	state := reservationState{name: name, file: f}
	command, search := commandReservation(), searchReservation()
	data, err := io.ReadAll(io.LimitReader(f, int64(max(len(command.wire), len(search.wire)))+1))
	if err != nil {
		return state, err
	}
	if name == pendingName {
		if !strings.HasPrefix(command.wire, string(data)) && !strings.HasPrefix(search.wire, string(data)) {
			return state, tool.ArtifactReadCorrupt
		}
	} else {
		var ok bool
		state.spec, ok = decodeReservation(string(data))
		if !ok {
			return state, tool.ArtifactReadCorrupt
		}
	}
	err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if name == reservationName && errors.Is(err, unix.EWOULDBLOCK) {
		state.active = true
		return state, nil
	}
	return state, err
}
