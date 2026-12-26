# Architecture Decision Records

本目录记录已经作出的重要架构决策。ADR 一经接受不直接改写结论；后续发生变化时新增 ADR，并将旧记录标记为 superseded。

## 与当前实现的关系

已接受代表该决策的理由获准，不表示其中所有阶段目标均已实现。各 ADR 的当前对照说明已落地与后续范围，完整状态见[能力清单](../../roadmap/capability-status.md)。ADR-0001/0005/0006/0008 中的内部格式数字和强制版本化条款已部分 superseded，当前以[单当前契约](../../../openspec/specs/architecture/single-current-contract/spec.md)及根 AGENTS 为准；保留原正文用于解释演进。[ADR-0003](0003-session-thread-tree.md) 的线程树已支持根线程、原生分支和跨协议摘要分支。Subagent 仍属规划。

## 命名

```text
NNNN-short-decision-title.md
```

例如：`0001-use-go-resty-sonic-and-bubble-tea.md`。

## 已接受记录

- [ADR-0001：使用 Go、Resty v3、Sonic 和 Bubble Tea](0001-use-go-resty-sonic-and-bubble-tea.md)
- [ADR-0002：保留 Provider 原生历史并提供单向语义投影](0002-provider-native-history-and-semantic-projection.md)
- [ADR-0003：使用 Session 线程树组织会话](0003-session-thread-tree.md)
- [ADR-0004：首版 OpenAI Wire 仅支持 Responses](0004-openai-responses-first-wire-scope.md)
- [ADR-0005：私有命令输出与独立宿主查询](0005-private-command-output-and-host-queries.md)

- [ADR-0006：统一工具记录与结果预算](0006-tool-transcript-and-result-budget.md)
- [ADR-0007：完整验证后才修复 Session 尾部](0007-validate-before-journal-repair.md)
- [ADR-0008：保留完整原生历史，以 durable checkpoint 切换有效窗口](0008-durable-context-checkpoints.md)
- [ADR-0009：缓存策略与原生瞬态续写分离](0009-provider-cache-and-transient-continuation.md)
- [ADR-0010：原始调用、检查候选与有效执行输入分别建模](0010-pre-tool-use-input-selection.md)

## 模板

```text
# ADR-NNNN：决策标题

- 状态：proposed / accepted / deprecated / superseded
- 日期：YYYY-MM-DD
- Roadmap 阶段：P0-P8
- 替代：可选，填写被替代或替代本记录的 ADR

## 背景

## 约束

## 候选方案

## 最终决策

## 代价与风险

## Provider 与缓存影响

## Session/协议迁移影响

## 验证与回归测试

## 回滚或替代方案
```

## 必须创建 ADR 的场景

- 改变 Provider Kernel、native history 或 RuntimeEvent 边界。
- 改变 cache segment、canonical serialization 或失效策略。
- 改变 session/protocol schema 或事实源。
- 引入新的顶层 package、跨进程服务或反转现有依赖方向。
- 改变工具安全、sandbox、hook/plugin trust 模型。
- 改变首版支持的 provider wire 或跨 provider 恢复策略。

ADR 只记录已经接受且需要长期保留理由的架构决策，不承担需求、任务和实施进度管理。所有契约变更必须先通过 OpenSpec 的 `explore -> propose -> review/confirm -> apply -> verify -> archive` 流程；相关 OpenSpec change 应在 proposal/design 中引用 ADR，ADR 也应回链对应 change。流程细则见仓库根目录 `AGENTS.md`。
