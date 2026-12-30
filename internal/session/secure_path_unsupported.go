//go:build !darwin && !linux

package session

import (
	"context"
	"fmt"
	"io/fs"
	"os"
)

func requireAbsentAt(*os.File, string) error {
	return fmt.Errorf("secure session paths are unsupported on this platform")
}

type secureRoot struct{}

func openOrCreateSecureRoot(string, securePathHooks) (*secureRoot, error) {
	return nil, fmt.Errorf("secure session paths are unsupported on this platform")
}

func (*secureRoot) openDirectory(context.Context, string, directoryAccess) (*os.File, error) {
	return nil, fmt.Errorf("secure session paths are unsupported on this platform")
}

func (*secureRoot) openJournal(context.Context, *os.File, string, int, fs.FileMode) (*os.File, error) {
	return nil, fmt.Errorf("secure session paths are unsupported on this platform")
}

func (*secureRoot) enumerateJournals(context.Context) ([]JournalLocation, error) {
	return nil, fmt.Errorf("secure session enumeration is unsupported on this platform")
}

func (*secureRoot) Close() error { return nil }

// StorageSupported 表示构建包含完整本地会话存储适配，不检查运行环境。
const StorageSupported = false
