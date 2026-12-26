package config

import (
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
)

// FieldSource 仅表示合并时选中的来源，空值表示未进入合并。
type FieldSource string

const (
	SourceFile        FieldSource = "file"
	SourceEnvironment FieldSource = "environment"
	SourceOverride    FieldSource = "environment override"
	SourceMissing     FieldSource = "missing"
	SourceReference   FieldSource = "dedicated environment reference"
)

// CheckStage 按实际校验顺序排列。失败时只有此前的阶段通过。
type CheckStage uint8

const (
	CheckFile CheckStage = iota
	CheckStructure
	CheckConstraints
	CheckPermissions
	CheckSelection
	CheckProvider
	CheckBaseURL
	CheckAPIKey
	CheckModel
	CheckInference
	CheckCache
	CheckBudget
	ChecksPassed
)

// Inspection 只保留允许公开的选择、来源、校验进度和已确认策略。
type Inspection struct {
	Explicit, FileLoaded             bool
	Selection                        ProfileSource
	Stage                            CheckStage
	Provider, BaseURL, APIKey, Model FieldSource
	Family                           domain.ProviderFamily
	Settings                         ProviderSettings
	Budget                           contextplan.Budget
	SummaryOutput                    uint64
}

// Inspect 与普通启动共用一次加载，遇错保留已完成的脱敏结论。
func Inspect(selection Selection) (Inspection, error) {
	_, report, err := LoadProvider(selection)
	return report, err
}

// Passed 只在检查已实际通过时为真，未检查和失败均不算通过。
func (report Inspection) Passed(step CheckStage) bool {
	return report.Stage > step
}

func fieldSource(inFile, inEnv bool) FieldSource {
	switch {
	case inFile && inEnv:
		return SourceOverride
	case inEnv:
		return SourceEnvironment
	case inFile:
		return SourceFile
	default:
		return SourceMissing
	}
}
