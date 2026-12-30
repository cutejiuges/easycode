//go:build darwin || linux

package session

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"easycode/internal/domain"
	"golang.org/x/sys/unix"
)

func requireAbsentAt(dir *os.File, name string) error {
	var stat unix.Stat_t
	err := unix.Fstatat(int(dir.Fd()), name, &stat, unix.AT_SYMLINK_NOFOLLOW)
	if err == unix.ENOENT {
		return nil
	}
	if err == nil {
		return fs.ErrExist
	}
	return err
}

type secureRoot struct {
	file  *os.File
	hooks securePathHooks
}

func openOrCreateSecureRoot(rootPath string, hooks securePathHooks) (*secureRoot, error) {
	parentPath := filepath.Dir(rootPath)
	if err := os.MkdirAll(parentPath, 0o700); err != nil {
		return nil, fmt.Errorf("create session data root parent: %w", err)
	}
	parentFD, err := unix.Open(parentPath, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, fmt.Errorf("open session data root parent: %w", err)
	}
	parent := os.NewFile(uintptr(parentFD), parentPath)
	defer func() { _ = parent.Close() }()

	base := filepath.Base(rootPath)
	callSecurePathHook(hooks.beforeOpenRoot, rootPath)
	rootFD, err := unix.Openat(parentFD, base, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	created := false
	if errors.Is(err, fs.ErrNotExist) {
		if mkdirErr := unix.Mkdirat(parentFD, base, 0o700); mkdirErr != nil {
			return nil, fmt.Errorf("create session data root: %w", mkdirErr)
		}
		created = true
		rootFD, err = unix.Openat(parentFD, base, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	}
	if err != nil {
		return nil, fmt.Errorf("session data root must be a real directory: %w", err)
	}
	rootFile := os.NewFile(uintptr(rootFD), rootPath)
	info, statErr := rootFile.Stat()
	if statErr != nil {
		_ = rootFile.Close()
		return nil, fmt.Errorf("inspect session data root: %w", statErr)
	}
	if !info.IsDir() {
		_ = rootFile.Close()
		return nil, fmt.Errorf("session data root must be a real directory")
	}
	if permissionErr := validatePrivatePermissions(info, 0o700, "session data root"); permissionErr != nil {
		_ = rootFile.Close()
		return nil, permissionErr
	}
	if created {
		if syncErr := parent.Sync(); syncErr != nil {
			_ = rootFile.Close()
			return nil, fmt.Errorf("sync session data root parent: %w", syncErr)
		}
	}
	callSecurePathHook(hooks.afterOpenRoot, rootPath)
	return &secureRoot{file: rootFile, hooks: hooks}, nil
}

func (root *secureRoot) openDirectory(ctx context.Context, relative string, access directoryAccess) (*os.File, error) {
	if root == nil || root.file == nil {
		return nil, fmt.Errorf("session data root is closed")
	}
	currentFD, err := unix.Dup(int(root.file.Fd()))
	if err != nil {
		return nil, fmt.Errorf("duplicate session data root handle: %w", err)
	}
	unix.CloseOnExec(currentFD)
	current := os.NewFile(uintptr(currentFD), root.file.Name())
	shared := access == directoryCreateAgent
	currentRelative := ""
	for _, component := range splitPath(relative) {
		if currentRelative == "" {
			currentRelative = component
		} else {
			currentRelative = path.Join(currentRelative, component)
		}
		callSecurePathHook(root.hooks.beforeOpenComponent, currentRelative)
		nextFD, openErr := unix.Openat(currentFD, component, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
		created := false
		if access != directoryExisting && errors.Is(openErr, fs.ErrNotExist) {
			if shared {
				callSecurePathHook(root.hooks.beforeAgentMkdir, currentRelative)
			}
			if err := contextError(ctx); err != nil {
				return nil, errors.Join(err, current.Close())
			}
			if mkdirErr := unix.Mkdirat(currentFD, component, 0o700); mkdirErr != nil && !(shared && errors.Is(mkdirErr, fs.ErrExist)) {
				_ = current.Close()
				return nil, fmt.Errorf("create session directory: %w", mkdirErr)
			}
			created = true
			nextFD, openErr = unix.Openat(currentFD, component, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
		}
		if openErr != nil {
			_ = current.Close()
			return nil, fmt.Errorf("session directory must be a real directory: %w", openErr)
		}
		next := os.NewFile(uintptr(nextFD), currentRelative)
		if shared {
			err = root.confirmAgentDirectory(current, component, next)
		} else {
			err = checkSessionDirectory(next)
			if err == nil && created {
				if syncErr := current.Sync(); syncErr != nil {
					err = fmt.Errorf("sync session directory parent: %w", syncErr)
				}
			}
		}
		if err = errors.Join(err, current.Close()); err != nil {
			return nil, errors.Join(err, next.Close())
		}
		current = next
		currentFD = nextFD
		callSecurePathHook(root.hooks.afterOpenComponent, currentRelative)
	}
	return current, nil
}

func checkSessionDirectory(dir *os.File) error {
	info, err := dir.Stat()
	if err != nil {
		return fmt.Errorf("inspect session directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("session directory must be a real directory")
	}
	return validatePrivatePermissions(info, 0o700, "session directory")
}

// confirmAgentDirectory 对每个已打开的目录核验所有者和原目录项。即使同伴先建好，也要自行确认父项耐久。
func (root *secureRoot) confirmAgentDirectory(parent *os.File, name string, dir *os.File) error {
	var entry, held unix.Stat_t
	if err := unix.Fstat(int(dir.Fd()), &held); err != nil {
		return err
	}
	if err := unix.Fstatat(int(parent.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if entry.Dev != held.Dev || entry.Ino != held.Ino || held.Mode&unix.S_IFMT != unix.S_IFDIR || held.Uid != uint32(os.Geteuid()) || held.Mode&0o7777 != 0o700 {
		return fmt.Errorf("subagent directory identity or ownership changed")
	}
	if sync := root.hooks.syncAgentParent; sync != nil {
		return sync(parent)
	}
	return parent.Sync()
}

func (root *secureRoot) openJournal(
	ctx context.Context,
	directory *os.File,
	name string,
	flags int,
	permissions fs.FileMode,
) (*os.File, error) {
	if root == nil || directory == nil || name == "" || path.Base(name) != name {
		return nil, fmt.Errorf("session journal path is invalid")
	}
	relative := path.Join(directory.Name(), name)
	callSecurePathHook(root.hooks.beforeOpenJournal, relative)
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	fd, err := unix.Openat(
		int(directory.Fd()), name,
		flags|unix.O_CLOEXEC|unix.O_NOFOLLOW,
		uint32(permissions.Perm()),
	)
	if err != nil {
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.EISDIR) {
			return nil, fmt.Errorf("session journal must be a regular file: %w", err)
		}
		return nil, fmt.Errorf("open session journal: %w", err)
	}
	file := os.NewFile(uintptr(fd), name)
	callSecurePathHook(root.hooks.afterOpenJournal, relative)
	return file, nil
}

func (root *secureRoot) enumerateJournals(ctx context.Context) ([]JournalLocation, error) {
	years, err := readDirectoryNames(root.file)
	if err != nil {
		return nil, fmt.Errorf("read session data root: %w", err)
	}
	locations := make([]JournalLocation, 0)
	for _, year := range years {
		yearMatches, yearValid := classifyDecimalComponent(year, 4, 1, 9999)
		if !yearMatches {
			continue
		}
		if !yearValid {
			return nil, fmt.Errorf("session year directory is invalid")
		}
		yearDirectory, openErr := root.openDirectory(ctx, year, directoryExisting)
		if openErr != nil {
			return nil, openErr
		}
		months, readErr := readDirectoryNames(yearDirectory)
		_ = yearDirectory.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read session year directory: %w", readErr)
		}
		for _, month := range months {
			monthMatches, monthValid := classifyDecimalComponent(month, 2, 1, 12)
			if !monthMatches {
				continue
			}
			if !monthValid {
				return nil, fmt.Errorf("session month directory is invalid")
			}
			yearMonth := path.Join(year, month)
			monthDirectory, monthErr := root.openDirectory(ctx, yearMonth, directoryExisting)
			if monthErr != nil {
				return nil, monthErr
			}
			days, dayReadErr := readDirectoryNames(monthDirectory)
			_ = monthDirectory.Close()
			if dayReadErr != nil {
				return nil, fmt.Errorf("read session month directory: %w", dayReadErr)
			}
			for _, day := range days {
				dayMatches, _ := classifyDecimalComponent(day, 2, 1, 31)
				if !dayMatches {
					continue
				}
				if !validDateComponents(year, month, day) {
					return nil, fmt.Errorf("session day directory is invalid")
				}
				yearMonthDay := path.Join(yearMonth, day)
				dayDirectory, dayErr := root.openDirectory(ctx, yearMonthDay, directoryExisting)
				if dayErr != nil {
					return nil, dayErr
				}
				journals, journalReadErr := readDirectoryNames(dayDirectory)
				if journalReadErr != nil {
					_ = dayDirectory.Close()
					return nil, fmt.Errorf("read session day directory: %w", journalReadErr)
				}
				for _, journal := range journals {
					if err := contextError(ctx); err != nil {
						_ = dayDirectory.Close()
						return nil, err
					}
					threadID, candidate, candidateErr := parseJournalCandidate(journal, year, month, day)
					if candidateErr != nil {
						_ = dayDirectory.Close()
						return nil, candidateErr
					}
					if !candidate {
						continue
					}
					file, fileErr := root.openJournal(ctx, dayDirectory, journal, os.O_RDWR, 0)
					if fileErr != nil {
						_ = dayDirectory.Close()
						return nil, fileErr
					}
					validationErr := validatePrivateFile(file)
					closeErr := file.Close()
					if validationErr != nil {
						_ = dayDirectory.Close()
						return nil, validationErr
					}
					if closeErr != nil {
						_ = dayDirectory.Close()
						return nil, fmt.Errorf("close enumerated session journal: %w", closeErr)
					}
					locations = append(locations, JournalLocation{
						ThreadID: threadID, RelativePath: path.Join(yearMonthDay, journal),
					})
				}
				if closeErr := dayDirectory.Close(); closeErr != nil {
					return nil, fmt.Errorf("close session day directory: %w", closeErr)
				}
			}
		}
	}
	return locations, nil
}

func readDirectoryNames(directory *os.File) ([]string, error) {
	if directory == nil {
		return nil, fmt.Errorf("session directory is required")
	}
	if _, err := directory.Seek(0, 0); err != nil {
		return nil, err
	}
	entries, err := directory.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names, nil
}

func classifyDecimalComponent(value string, width int, minimum int, maximum int) (bool, bool) {
	if len(value) != width {
		return false, false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false, false
		}
	}
	parsed, err := strconv.Atoi(value)
	return true, err == nil && parsed >= minimum && parsed <= maximum
}

func validDateComponents(year string, month string, day string) bool {
	_, validDay := classifyDecimalComponent(day, 2, 1, 31)
	if !validDay {
		return false
	}
	yearValue, _ := strconv.Atoi(year)
	monthValue, _ := strconv.Atoi(month)
	dayValue, _ := strconv.Atoi(day)
	value := time.Date(yearValue, time.Month(monthValue), dayValue, 0, 0, 0, 0, time.UTC)
	return value.Year() == yearValue && int(value.Month()) == monthValue && value.Day() == dayValue
}

func parseJournalCandidate(name string, year string, month string, day string) (domain.ThreadID, bool, error) {
	if !strings.HasSuffix(name, ".jsonl") {
		return "", false, nil
	}
	threadID, err := domain.ParseThreadID(strings.TrimSuffix(name, ".jsonl"))
	if err != nil {
		return "", false, fmt.Errorf("session journal name is invalid")
	}
	timestamp, err := threadID.Time()
	if err != nil || timestamp.Format("2006") != year || timestamp.Format("01") != month || timestamp.Format("02") != day {
		return "", false, fmt.Errorf("session journal date does not match its identity")
	}
	return threadID, true, nil
}

func (root *secureRoot) Close() error {
	if root == nil || root.file == nil {
		return nil
	}
	file := root.file
	root.file = nil
	return file.Close()
}

// StorageSupported 表示构建包含完整本地会话存储适配，不检查运行环境。
const StorageSupported = true
