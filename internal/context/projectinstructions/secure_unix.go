//go:build darwin || linux

package projectinstructions

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func loadHierarchy(
	startupDirectory string,
	maxBytes int,
	hooks loaderHooks,
) ([]discoveredDocument, error) {
	fd, err := unix.Open(startupDirectory, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open startup directory: %w", err)
	}
	directories := []*os.File{os.NewFile(uintptr(fd), "startup-directory")}
	defer func() { closeDirectories(directories) }()
	for {
		current := directories[len(directories)-1]
		boundary, boundaryErr := hasProjectBoundary(current, hooks)
		if boundaryErr != nil {
			return nil, boundaryErr
		}
		if boundary {
			return readInstructionHierarchy(startupDirectory, directories, maxBytes, hooks)
		}
		parentFD, parentErr := unix.Openat(
			int(current.Fd()), "..", unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0,
		)
		if parentErr != nil {
			return nil, fmt.Errorf("open project instruction parent directory: %w", parentErr)
		}
		parent := os.NewFile(uintptr(parentFD), "project-instruction-parent")
		directories = append(directories, parent)
		same, compareErr := sameFileDescriptor(current, parent)
		if compareErr != nil {
			return nil, compareErr
		}
		if same {
			return readInstructionHierarchy(startupDirectory, directories[:1], maxBytes, hooks)
		}
	}
}

func readInstructionHierarchy(
	startupDirectory string,
	directories []*os.File,
	maxBytes int,
	hooks loaderHooks,
) ([]discoveredDocument, error) {
	var documents []discoveredDocument
	var components []string
	root := len(directories) - 1
	for distance := root; distance >= 0; distance-- {
		document, exists, err := readDirectoryInstruction(directories[distance], maxBytes, hooks)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		if distance < root {
			if components == nil {
				components, err = projectDirectoryNames(startupDirectory, directories)
				if err != nil {
					return nil, err
				}
			}
			document.source = strings.Join(components[:root-distance], "/") + "/" + document.source
		}
		documents = append(documents, document)
	}
	return documents, nil
}

// 启动目录的祖先链接可能跨越多层。解析结果只提供候选名，逐层用已打开的父子目录核实。
func projectDirectoryNames(startupDirectory string, directories []*os.File) ([]string, error) {
	resolved, err := filepath.EvalSymlinks(startupDirectory)
	if err != nil {
		return nil, errUnsafePath
	}
	names := make([]string, len(directories)-1)
	for i := range names {
		name := filepath.Base(resolved)
		if name == "/" {
			return nil, errUnsafePath
		}
		var child, entry unix.Stat_t
		if err := unix.Fstat(int(directories[i].Fd()), &child); err != nil {
			return nil, err
		}
		if err := unix.Fstatat(int(directories[i+1].Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW); err != nil || !sameStat(child, entry) {
			return nil, errUnsafePath
		}
		names[len(names)-1-i] = name
		resolved = filepath.Dir(resolved)
	}
	return names, nil
}

func closeDirectories(directories []*os.File) {
	for _, directory := range directories {
		_ = directory.Close()
	}
}

func readDirectoryInstruction(
	directory *os.File,
	maxBytes int,
	hooks loaderHooks,
) (discoveredDocument, bool, error) {
	for _, name := range [...]string{"AGENTS.md", "CLAUDE.md"} {
		file, exists, err := openRegularAt(directory, name, hooks)
		if err != nil {
			return discoveredDocument{}, false, err
		}
		if !exists {
			continue
		}
		if hooks.afterOpenFile != nil {
			hooks.afterOpenFile(name, file)
		}
		content, readErr := readInstructionFile(file, maxBytes)
		closeErr := file.Close()
		if readErr != nil {
			return discoveredDocument{}, false, readErr
		}
		if closeErr != nil {
			return discoveredDocument{}, false, closeErr
		}
		return discoveredDocument{source: name, content: content}, true, nil
	}
	return discoveredDocument{}, false, nil
}

func hasProjectBoundary(directory *os.File, hooks loaderHooks) (bool, error) {
	var before unix.Stat_t
	err := unix.Fstatat(int(directory.Fd()), ".git", &before, unix.AT_SYMLINK_NOFOLLOW)
	if missing(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !regularOrDirectory(uint32(before.Mode)) {
		return false, errUnsafePath
	}
	if hooks.beforeOpenName != nil {
		hooks.beforeOpenName(".git")
	}
	fd, err := unix.Openat(int(directory.Fd()), ".git", unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) {
			return false, errUnsafePath
		}
		return false, err
	}
	marker := os.NewFile(uintptr(fd), ".git")
	defer func() { _ = marker.Close() }()
	var after unix.Stat_t
	if err := unix.Fstat(fd, &after); err != nil {
		return false, err
	}
	if !regularOrDirectory(uint32(after.Mode)) || !sameStat(before, after) {
		return false, errUnsafePath
	}
	return true, nil
}

func openRegularAt(
	directory *os.File,
	name string,
	hooks loaderHooks,
) (*os.File, bool, error) {
	var before unix.Stat_t
	err := unix.Fstatat(int(directory.Fd()), name, &before, unix.AT_SYMLINK_NOFOLLOW)
	if missing(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if before.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil, false, errUnsafePath
	}
	if hooks.beforeOpenName != nil {
		hooks.beforeOpenName(name)
	}
	fd, err := unix.Openat(int(directory.Fd()), name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.EISDIR) {
			return nil, false, errUnsafePath
		}
		return nil, false, err
	}
	file := os.NewFile(uintptr(fd), name)
	var after unix.Stat_t
	if err := unix.Fstat(fd, &after); err != nil {
		_ = file.Close()
		return nil, false, err
	}
	if after.Mode&unix.S_IFMT != unix.S_IFREG || !sameStat(before, after) {
		_ = file.Close()
		return nil, false, errUnsafePath
	}
	return file, true, nil
}

func sameFileDescriptor(first *os.File, second *os.File) (bool, error) {
	var firstStat unix.Stat_t
	if err := unix.Fstat(int(first.Fd()), &firstStat); err != nil {
		return false, err
	}
	var secondStat unix.Stat_t
	if err := unix.Fstat(int(second.Fd()), &secondStat); err != nil {
		return false, err
	}
	return sameStat(firstStat, secondStat), nil
}

func sameStat(first unix.Stat_t, second unix.Stat_t) bool {
	return first.Dev == second.Dev && first.Ino == second.Ino
}

func regularOrDirectory(mode uint32) bool {
	kind := mode & unix.S_IFMT
	return kind == unix.S_IFREG || kind == unix.S_IFDIR
}
