## Why

[第三迭代 F08](../../../../docs/roadmap/feature-development-plan.md#第三迭代--工作区审阅与模型选择) 要让使用多个自定义服务的人在启动、排查配置和新建会话时选中同一目标。现有恢复允许同协议同模型直接换地址，给模型起名字后，两个看起来相同的选项可能把同一段代码和对话发给不同服务。

## What Changes

- 用户可以在严格 JSON 中定义一组独立的 `profiles` 和可选的 `default_profile`。启动按 `--profile`、`EASYCODE_PROFILE`、文件默认项依次选定整组配置。命名项只使用自己的明文密钥或专用环境变量引用。单目标文件和纯环境启动保留原规则。
- 普通聊天、非交互启动、恢复选择器、离线 `doctor` 和显式 `provider probe` 共用解析结果。选择和浏览不联网、不申请交接许可、不写回设置。准备目标先检查协议和地址，再读取该项引用的密钥。
- 空闲时用 `/model` 浏览或用 `/model <name>` 直达确认页。默认动作是新建空白根，支持取消和返回原会话。`/model current` 与 `/status` 显示当前选择。原 `/new [标题]`、`/clear [标题]` 跟随已激活的配置。
- **BREAKING** 所有可写恢复入口增加有效服务匹配。即使模型同名，换服务也不能原地恢复。仅在当前交互线程、同 family、同 wire、同模型、不同服务时，可另行明确授权，把当前已提交历史带到绑定目标服务的独立分支。进入独立审阅前提示可能取消源后台工作并保存结算结果，退出审阅不会重启这些工作。授权仅供一次分支发布尝试。已发布的分支即使未进入也会保留，目标第一次生成仍需用户发起。
- **BREAKING** 根元数据、分支创建事实与私有 Catalog 使用含服务标识的唯一当前结构。既有缺字段的开发日志无法恢复，原文件保持不动。无迁移、旧 reader 或新版本字段。服务标识只比较实际 API 前缀，不含密钥，不保存服务地址。同一前缀允许轮换密钥，无法区分仅靠凭据路由的账号或租户。
- 本次不做活动会话原地换模、跨模型或跨协议历史转换、远程模型发现、登录、自动降级及配置写回。跨 Provider 摘要分支属于 F09。

## Capabilities

### New Capabilities

- `tui/model-selection` — 交互选择、目标辨识、独立确认、取消与激活后的反馈。

### Modified Capabilities

- `config/json-file` — 命名配置结构、优先级、凭据隔离、冻结、校验次序与脱敏来源。
- `cli/command-discovery` — 公开选择参数、帮助与启动前用法校验。
- `cli/configuration-doctor` — 离线报告选择来源及诊断下一步。
- `cli/provider-probe` — 复用目标、计费提示和实际探测的一致性。
- `session/jsonl-store` — 根及分支的服务绑定、严格解码与逐段回放。
- `session/catalog` — 私有快照投影当前线程的有效服务，精确筛选。
- `session/list-command` — 离线恢复指引补充服务匹配条件。
- `session/resume` — 显式、自动、选择器及非交互恢复在修改前核验实际服务。
- `session/fresh-session` — 目标配置、空白根隔离与一致交接。
- `session/branch` — 同服务继承与显式跨服务分支的授权及披露范围。
- `tui/session-picker` — 启动选择、当前目标兼容性和正确的返回指引。
- `tui/input-completion` — 命令目录、同名技能、受保护输入与焦点。
- `tui/session-status` — 按当前挂载显示配置名和来源。

## Impact

涉及 `cmd/easycode`、`internal/config`、`internal/app`、`internal/tui`、`internal/session` 及 Catalog，复用 Provider 装配、原生回放、独占租约和暂存发布。核对服务前缀拼接、当前固定样本、分支摘要、架构边界与脚本预算。无新外部依赖、模型工具、Runtime 命令或事件、外部 JSONL 版本或 Provider 请求字段。实施验收需覆盖双协议、同名不同服务、取消与故障、原生续写和缓存等价，再同步主规格和用户文档。
