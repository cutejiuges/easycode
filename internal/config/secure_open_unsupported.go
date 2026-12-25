//go:build !darwin && !linux

package config

import (
	"fmt"
	"os"
)

func openConfigFileNoFollow(string) (*os.File, error) {
	return nil, fmt.Errorf("secure configuration file opening is unsupported on this platform")
}

// SecureOpenSupported 表示构建包含安全配置打开适配，不检查运行环境。
const SecureOpenSupported = false
