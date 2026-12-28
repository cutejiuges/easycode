# EasyCode 文档索引

## 使用 EasyCode

- [快速开始](../README.md#快速开始) · [配置与使用](usage.md) · [当前能力与平台限制](roadmap/capability-status.md)
- [交互与帮助](usage.md#交互与帮助) · [查找更早的会话](usage.md#查找更早的会话) · [会话分支](usage.md#从已有对话创建分支) · [先规划再实施](usage.md#先规划再实施) · [状态与用量](usage.md#查看会话状态和用量)
- [连接本地 MCP 服务](usage.md#连接本地-mcp-服务) · [本地命令 Hooks](hooks.md) · [事件缺口](roadmap/capability-status.md#hook-后续缺口) · [验证入口](testing.md#命令-hook-关键回归)

## 规格与变更

[当前能力清单](roadmap/capability-status.md)记录已实现功能和验证证据。Roadmap 保留目标，ADR 记录历史决策。当前行为契约见 [OpenSpec 主规格](../openspec/specs/)，另见[进行中的变更](../openspec/changes/)及[已归档变更与验收](../openspec/changes/archive/)。

命令与 Skill 首词补全的交互规则见 [输入补全规格](../openspec/specs/tui/input-completion/spec.md)，验收见 [归档核对记录](../openspec/changes/archive/2026-11-06-add-command-and-skill-completion/archive.md)。

## 架构

- [总体架构设计](architecture/overall-architecture.md)
- [Tool 分层、批准、Hook 与恢复](architecture/tool-system.md)
- [架构决策记录与模板](architecture/adr/README.md)
- [Provider 原生历史与语义投影](architecture/adr/0002-provider-native-history-and-semantic-projection.md)
- [Session 线程树](architecture/adr/0003-session-thread-tree.md)
- [首版 OpenAI Responses Wire 范围](architecture/adr/0004-openai-responses-first-wire-scope.md)

## 规划与经验

- [产品与工程 Roadmap](roadmap/product-roadmap.md)
- [近期功能开发计划与第一迭代评审](roadmap/feature-development-plan.md)
- [架构治理与复审](roadmap/architecture-governance.md)
- [踩坑与经验记录](roadmap/pitfall-log.md)

## 工程约束

- [贡献约束](../AGENTS.md) · [测试与交付](testing.md) · [单人仓库主线保护](testing.md#g28-单人仓库主线保护方案)
