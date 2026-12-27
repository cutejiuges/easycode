## Why

同一条编程请求有时直接进入文件审批，有时模型先用 `exec_command` 查看当前目录。已用本机程序做过对照，省略工作目录能进入审批，提供 `workdir: "."` 却得到 `Responses ready call is invalid`，用户无法判断哪个参数出了问题。

## What Changes

- 对已声明的 OpenAI `exec_command` 与 Anthropic `Bash`，将整个 `workdir` 恰为 `.` 的输入解释为工作区根，与省略和空字符串得到相同的执行候选。保留原生参数和逐次审批。
- 先核对工具身份与协议类型。只有完整且匹配的结构化 Exec 调用才细分参数总尺寸、对象结构、命令、工作目录和超时错误。工作目录提示给出根目录和合法子目录两个示例。继续使用 `stream_protocol_error`，不回显输入值、原始 JSON 或底层错误。拒绝的样本不执行、不重发。
- 保持子目录校验、实际目录句柄、沙箱、Hook 改写、Session 唯一结构和其他工具的路径规则。保持工具声明及稳定前缀不变。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `tool/command-execution` — 明确两家工具的工作区根写法、原生记录与执行值的关系，以及完整参数校验失败时的安全提示。

## Impact

涉及 `internal/tool` 的输入解码、两家 Provider 的调用形态校验、归并错误和现有恢复、审批回归。TUI 与 headless 复用已有错误摘要，用户可见文案会更具体。在现有目录查找处同时核对实际调用类型，调整进程内解码参数及调用点。没有新增依赖、服务配置、事件、磁盘字段或工具权限。独立于两个交互变更，可先实施。
