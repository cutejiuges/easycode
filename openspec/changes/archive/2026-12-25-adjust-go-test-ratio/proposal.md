## Why

全仓业务 Go 100,997 行，测试 Go 67,265 行。按原 3∶2 门槛，业务规模不变时只余 66 行测试空间。为后续功能和确有缺口的回归保留空间，按维护者要求调整最低比例，继续逐项评估测试价值。

## What Changes

- 全仓业务 Go 与测试 Go 最低比例改为 1.2∶1（6∶5），使用精确整数校验。
- 保持统计范围、4,933 行脚本上限、测试准入原则和验证流程。复用现有边界自检，不批量新增测试。
- 同步当前工程约束和维护文档，保留历次验收时的实际口径。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `engineering/test-execution` 调整全仓 Go 比例门槛及边界场景。

## Impact

影响 `scripts/test_size_policy.json`、已有规模自检、`AGENTS.md` 和引用当前比例的文档。沿用 `make test-ratio` 与 `make verify`。不改产品实现、依赖或发布流程。
