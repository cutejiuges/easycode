## Why

[第八阶段 R07](../../../../docs/roadmap/architecture-governance.md#复审后的治理计划) 的 `2P−3T` 仅余 92。两家 Provider 测试有 43 处相同的默认采样与完整工具目录装配，其中 9 处忽略目录绑定错误。部分测试还丢弃了显式推理设置、技能目录或摘要输入的构造错误，零值可能被当成默认设置或空目录，掩盖测试的实际前提。

## What Changes

- 让正向用例在所需的推理设置、显式缓存策略、采样输入、完整工具目录及直接派生的技能或摘要输入装配失败时就地失败。保留有意使用默认配置、定制目录和模式错配的对照。
- 复用现有测试支持包中的目录构造，消除重复的默认采样装配。各家在包内复用 Exec、ReadArtifact、Pre 改写和 Post 共有的历史准备，压缩续轮直接消费有效记录。保留各家的线程身份、原生断言和固定字节检查。在独立副本中分别验证原生正文、调用事实和输入关联的拒绝位置。
- 以同一生产树前后的净测试行数、实际执行集合、故障探测结果和耗时对照验收。独立保留两个 Provider、各测试入口、原有矩阵、固定 fixture、子进程和并发资源验证。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `engineering/test-execution` 补充双 Provider 采样测试的装配失败语义与恢复对照的有效性要求。既有通用精简规则允许复用准备步骤，本次要求有效输入的准备失败在执行目标行为前可见，防止零值或后续异常代替实际断言。

## Impact

- 仅涉及 [Provider 测试支持](../../../../internal/provider/testsupport/)、OpenAI 和 Anthropic 包内测试及验收文档。共享入口仅供测试，全部计入 T。无生产接口、业务协议、脚本、固定 fixture、比例政策、race 清单、CI 或钩子变更。
- [G20](../2026-12-19-cancel-single-headless-io/proposal.md) 自行负责新增的单次管道回归。两项可以独立评审和验证，G21 不修改 CLI、App、Headless 或 Session 的测试，不将当前未实现的 G20 结果记入节省。
