## Why

`easycode doctor` 能确认本地配置有效，用户仍缺少一种无需带上项目上下文就能验证目标模型的方法。[近期计划 F02](../../../../docs/roadmap/feature-development-plan.md) 将验证范围限定为一次主动的基础文本生成，帮助用户在首次对话前区分鉴权、连接、协议和断流问题。

## What Changes

- 增加独立命令 `easycode provider probe [--config PATH]`。根帮助与离线检查提供入口，只有用户明确执行才联网。联网前说明协议、配置来源、环境覆盖和可能计费的输出上限，提示无法交付即停止。
- 在一次配置加载中选定服务、凭据、实际模型和传输策略。用固定输入发起至多一次原生流式生成。探测有单独的低上限，同时遵守更小的显式输出限额。不读取项目、历史或 stdin，不装配聊天、工具、插件或 Hook，不创建会话。
- 复用 OpenAI Responses 与 Anthropic Messages 的鉴权、传输和原生事件归并。成功要求合法终态和有效助手文本。单独报告配置策略、升级尝试、实际生成路径及安全回退，区分未发起、送达不明、代理与服务拒绝、无有效事件、提前断流及生成未完成。
- 提供有界英文报告和可操作的修复建议。保留取消和清理证据，禁止输出配置原值、服务正文、推理和底层错误，覆盖依赖直接产生的日志。生成可能送达后，各层均不得自动重发。
- 结论仅覆盖本次基础文本生成。保持 `doctor` 离线，不增加登录、模型发现、自动探测、JSON 输出、TUI 命令、配置写回或对工具、推理、缓存等远端能力的推断。

## Capabilities

### New Capabilities

- `cli/provider-probe` 规定显式调用、参数、计费提示、输出通道、诊断、隐私和退出码。
- `provider/connectivity-probe` 规定独立操作、最小请求、两种协议的成功证据、错误分类、资源边界与不重放保证。

### Modified Capabilities

- `cli/command-discovery` 在离线根帮助中区分本地检查和可能付费的在线验证。
- `cli/configuration-doctor` 在有效配置报告末尾提供静态的下一步提示，保持零网络访问。
- `provider/http-stream-transport` 在解压前保留状态与响应类型，约束底层重发、日志与响应体关闭失败。
- `provider/openai-websocket` 允许独立探测使用显式启用的完整生成，区分升级、写入及读流失败，保留生成前回退限制。
- `provider/openai-responses-text` 界定 Responses 会话编译规则的适用范围，保留普通生成的工具、推理、缓存和续写约束。
- `provider/anthropic-messages-text` 区分 Messages 探测与会话编译，保留普通采样及摘要的历史、工具和缓存约束。

## Impact

`cmd/easycode` 负责发现、提示和报告，`internal/app` 复用既有 Provider 绑定并拥有单次实例，`internal/provider` 共享消费和清理，两家适配器保有 wire 和终态语义，`internal/provider/transport` 保有网络事实。沿用 `internal/config` 的单次安全加载与 `internal/codec`，无需新依赖。实施时同步使用指南、架构和能力清单，补充有限的本地模拟服务回归。普通聊天、压缩、恢复、缓存指纹、Session 记录、Runtime 协议与 headless JSONL 均保持原契约。
