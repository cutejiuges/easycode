package domain

import "fmt"

// WorkMode 是交互宿主为一次普通操作冻结的工作方式。
type WorkMode string

const (
	WorkModeDefault WorkMode = "default"
	WorkModePlan    WorkMode = "plan"
)

// Validate 拒绝未识别的工作方式。
func (mode WorkMode) Validate() error {
	switch mode {
	case WorkModeDefault, WorkModePlan:
		return nil
	default:
		return fmt.Errorf("work mode is invalid")
	}
}
