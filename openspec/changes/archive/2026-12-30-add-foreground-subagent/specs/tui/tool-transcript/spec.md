## MODIFIED Requirements

### Requirement: All current tools have consistent user-facing activity

Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question、TaskProgress、Agent、MCP SHALL 有稳定身份、可辨认名称、操作对象和等待/审批/执行/终态展示。相同能力在两家 Provider 下 MUST 使用一致交互；Exec 展示 Shell，不因 wire facade 名称宣称 Bash 专属语法。普通主线 SHALL 使用紧凑工具行与缩进结果，隐藏 seq、invocation ID、ledger、descriptor、fingerprint 及持续调试状态行。用户与 assistant 正文保持原有顺序与内容。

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

### Requirement: Foreground work occupies one expandable parent row

父工具行 SHALL 对两家显示同一种角色与简述，运行中原位更新读取、查找、搜索的有界汇总和耗时，终态区分成功、受限、失败、取消及不确定。从父调用即能显示角色与简述。父 started 仅表明准备中，运行阶段按匹配当前调用的进度更新。最终按可核验事实展示工具次数、耗时、归一化用量和截断状态，用量按已提交样本聚合，三项输入与输出均有值或明确不适用时才合计，禁止再次计入 reasoning，未知保持未知。Ctrl+O 通过现有详情导航查看原任务、计数与同一冻结预览。不得把子输出流、逐项子工具行、文件内容、子推理、内部产物或日志路径加入主线。

#### Scenario: Keep a compact row on a narrow terminal
- **WHEN** 子操作短时间产生多次进度，用户滚动、调整窗口并展开工具详情
- **THEN** 同一父行更新，文字安全换行，焦点与滚动定位遵循现有规则。禁止逐帧追加、阻塞渲染或从 render 读取磁盘

#### Scenario: Restore a completed delegation
- **WHEN** 父结果已确认后迟到旧进度，用户恢复并再次进入 Ctrl+O
- **THEN** 历史仅取父已冻结的任务与证据，不受迟到消息影响，不重算耗时、查子日志或恢复运行态

#### Scenario: Keep existing controls
- **WHEN** 前台等待时用户提交输入、执行中断或尝试命令后台快捷键
- **THEN** 输入与中断归父回合，不显示虚构的后台、进程、任务或接管入口，不改变 Ctrl+B、/ps 或 /tasks 的现有用途

#### Scenario: Keep the terminal row when progress is lost
- **WHEN** 任务简述包含较长中文，子进度被全部丢弃，结果正文超过主线预览限制
- **THEN** 主线安全截短简述并从已确认结果显示终态，不因缺进度停留在准备中。Ctrl+O 从父历史按调用查看完整任务及冻结预览。无统计凭据时明确不可用，不捏造数字
