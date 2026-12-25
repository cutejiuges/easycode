## Why

首次使用者从根帮助找不到会话选择器和离线列表，输错命令还会进入聊天启动。空配置时，缺少 Provider 被报告为推理配置错误，用户很难判断第一步该改什么。

## What Changes

- 让根帮助展示已交付的启动方式、会话子命令和配置入口，区分 `resume`、`--resume`、`--continue` 与 `sessions list`。统一根命令和子命令的插件说明。
- **BREAKING** 普通交互启动拒绝未消费的位置参数。根命令与 `resume` 拒绝显式空白或空的 `--config`，防止误用默认配置。多个非空路径仍取最后一次。
- 能从参数判定的用法错误在读取 stdin 前退出。一次性 prompt 沿用有界读取及内容校验，区分非法内容与 I/O 失败。保留显式帮助、版本和流式控制的既有行为。
- 拒绝显式空恢复目标，避免误建或续写会话。早期诊断沿用已选输出模式的通道隔离，macOS 和 Linux 上的本地用法及帮助输出可响应取消。

- 保留文件读取、安全校验、严格解码和环境覆盖顺序。文件内独立约束在覆盖前检查，合并后的基础字段先于依赖最终 Provider 的策略报错，提供稳定、脱敏的英文修复指引。
- 保持现有 headless 输出通道、事件结构与写入失败规则。本项不注册未交付命令，不探测服务。

## Capabilities

### New Capabilities

- `cli/command-discovery` 规定首参数路由、帮助内容、用法错误与无副作用边界。

### Modified Capabilities

- `headless/text-output` 明确交互默认和两种一次性模式对位置参数的不同处理。
- `config/json-file` 规定合并后校验顺序、首个配置错误与安全提示。

## Impact

影响 `cmd/easycode` 的路由、帮助与解析错误，以及 `internal/config` 的共享校验路径。沿用现有应用出口、错误码与 JSONL 协议。更新使用文档及相应 CLI、配置回归，不改 Provider、Session、插件加载或依赖库。F01b 在此基础上独立增加离线诊断。
