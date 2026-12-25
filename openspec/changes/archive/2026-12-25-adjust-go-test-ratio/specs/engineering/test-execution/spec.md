## MODIFIED Requirements

### Requirement: Repository test size obeys a persistent ratio gate

仓库 SHALL 对被验证的完整源码快照执行业务 Go 与测试 Go 的物理行数约束 `5 × P >= 6 × T`，即业务 Go 与测试 Go 的比例至少为 1.2∶1。`make verify` MUST 持续执行这一硬校验，独立 `make test-ratio` SHALL 使用相同统计实现。T MUST 包含所有 `_test.go` 及测试专属 Go 支持代码。P MUST 排除这些代码以及固定 fixture、第三方或生成产物。统计 SHALL 包含所有平台的源码及本地未忽略的新文件，不依赖当前 build tag 或本次增量。

测试专属 Python/Shell 脚本、冒烟、runner、度量工具及支持代码 SHALL 单列总行数并受一个版本管理的总预算约束。fixture 的数量及字节另列。质量门 MUST 只读检查，不自动刷新预算，不提供降低阈值、仅告警、包级豁免或按 PR 重置基线的执行选项。脚本预算增长 MUST 在对应已批准的变更中说明必要风险和成本。搬文件、改名、压行、生成测试、扩大排除或增加无业务价值的生产代码 MUST NOT 被用作达标手段。

#### Scenario: Enforce the exact ratio boundary
- **WHEN** 检查得到 `5 × P = 6 × T`
- **THEN** 比例检查通过
- **WHEN** 检查得到 `5 × P < 6 × T`
- **THEN** 检查非零退出，报告 P、T、实际比例、允许的测试上限及超额行数，不能由显示舍入判为通过

#### Scenario: Count test support without changing the denominator
- **WHEN** 公共测试 helper 从 `_test.go` 移到测试专属普通 Go 文件
- **THEN** 这些行仍属于 T，不增加 P。同一文件快照在不同宿主平台得到相同计数
- **THEN** 未忽略的新测试文件不能因尚未加入 Git index 而被漏计

#### Scenario: Reject script growth and accounting evasion
- **WHEN** 测试脚本总量超过已验收预算
- **THEN** 质量门失败且预算文件不被修改
- **WHEN** 测试在 Go、脚本或数据文件之间迁移
- **THEN** 评审同时记录两侧变化及实际承接入口。新增可执行测试逻辑仍需纳入适当统计，不能伪装为 fixture 排除

#### Scenario: Keep the target when simplification is insufficient
- **WHEN** 精简尚未达到 6∶5，或删除业务代码后最终比例跌破门槛
- **THEN** 该快照不能作为通过质量门的完成交付
- **THEN** 不自动下调门槛或删除独立关键风险保障。需要改变既定取舍时提交明确的规范变更

## RENAMED Requirements

- FROM: `### Requirement: Repository test size obeys a persistent three-to-two gate`
- TO: `### Requirement: Repository test size obeys a persistent ratio gate`
