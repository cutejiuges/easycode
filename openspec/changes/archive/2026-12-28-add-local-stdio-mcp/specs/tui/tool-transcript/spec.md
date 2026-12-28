## MODIFIED Requirements

### Requirement: All current tools have consistent user-facing activity

Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question、TaskProgress、MCP SHALL 有稳定身份、可辨认名称、操作对象和等待/审批/执行/终态展示。相同能力在两家 Provider 下 MUST 使用一致交互；Exec 展示 Shell，不因 wire facade 名称宣称 Bash 专属语法。普通主线 SHALL 使用紧凑工具行与缩进结果，隐藏 seq、invocation ID、ledger、descriptor、fingerprint 及持续调试状态行。用户与 assistant 正文保持原有顺序与内容。

终态 SHALL 依据成功持久化的结果；非零 exit、权限拒绝、冲突、取消和 outcome_uncertain 必须可区分。未确定 cleanup 完成不能恢复新 turn admission。运行进度允许合并，不能冒充完整历史输出或覆盖终态。

MCP 的执行行 SHALL 只用当前运行调用的 `mcp_call_progress` 更新数值，不追加主线项、不跳转阅读位置、不刷新详情分页。Shell 进度仍只用于命令。无数值时保留运行状态，有总量时显示当前值与总量，不推断百分比或成败。每次调用只保留最新一项，刷新间隔至少 100 ms。终态即时覆盖，清除待发进度。服务消息、RPC 标识、令牌和 Shell 计数不得显示，历史详情不回放数值。

#### Scenario: Show equivalent provider activity
- **WHEN** 两家 Provider 分别请求同样的读取、搜索、修改和命令
- **THEN** 主线呈现相同能力名称和状态规则，仅实际输入/结果不同

#### Scenario: Show nonzero command completion
- **WHEN** 命令确定退出且 exit code 为 1
- **THEN** 用户看到失败退出与退出码，不显示为成功测试或进程启动失败

#### Scenario: Show equivalent task update activity
- **WHEN** Anthropic 使用 TodoWrite、OpenAI 使用 update_plan 更新等价任务清单
- **THEN** 两者显示同一 TaskProgress 能力和真实保存状态，模型工具名差异不改变交互，只有成功结果 Sync 后才改变当前任务清单

#### Scenario: Recognize a service and its original tool
- **WHEN** 两家模型分别调用同一项具有缩短模型名的工具
- **THEN** 主线按真实服务名、原名、MCP 身份和当前状态显示，不显示 RPC ID、启动路径或执行凭证

#### Scenario: Display numeric progress without leaking server text
- **WHEN** 运行中连续收到带外部文字的进度，最后一次刷新前先收到持久化失败终态
- **THEN** 主线只显示已接纳的数值或运行状态，随即切换至失败，不被待发提示覆盖，回放无进度消息

## ADDED Requirements

### Requirement: Historical MCP details do not require a live connection

主线 SHALL 区分等待、拒绝、服务失效、执行成功、服务错误、结果未交付、取消、不确定和整批未执行。Ctrl+O 详情使用同一已提交来源和已有分页预算，展示有限的安全参数、结果表示、预览、保存范围及授权读取状态。外部文字不得触发终端控制、链接执行或再次调用。持久化后不因连接、目录或目标改变而改写展示。`/changes` 不猜测 MCP 内部文件或命令效果。

#### Scenario: Review a previous long response after disconnect
- **WHEN** 当前连接已断开，用户打开已确认调用详情并翻页
- **THEN** 使用原服务与原工具身份，按原引用授权读取内容，离开后恢复原锚点，不重连或重新取得执行资格

#### Scenario: Explain a lost result
- **WHEN** 调用可能已送达但没有可信终态
- **THEN** 主线和详情明确说明效果不确定，提示先核实，不显示为普通拒绝或确认未执行
