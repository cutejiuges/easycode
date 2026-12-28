## MODIFIED Requirements

### Requirement: Policy decisions are typed and bound to an immutable candidate

Tool Policy SHALL 对完整、已验证且已经 durable 的调用输出封闭的 `allow`、`ask` 或 `deny` 决策。`ask` SHALL 只在系统已从安全句柄或冻结执行计划生成可执行候选后产生；approval request MUST 携带合法 request、session、thread、turn、invocation 和 Provider call identity、capability、稳定英文 reason、与能力匹配的目标（内置变更使用规范化 workspace 相对目标，MCP 使用来源与工具身份）、候选 fingerprint、受控展示数据及内核允许的有序 decisions。

Patch候选 fingerprint MUST 由 capability、规范化 typed input、目标范围、base evidence 和将要写入的确定 bytes 派生；Exec候选 fingerprint MUST由capability、规范化command、相对workdir、timeout、shell/environment/sandbox profile和输出预算派生。两者均不得包含时间、随机 approval ID、UI 状态、Provider wire、绝对workspace或环境实际值。宿主只能展示 request 中的 decisions，不得自行添加持久规则、扩大路径、修改命令或把批准解释为绕过安全边界。

当前 `fs.read`、`fs.glob` 与 `fs.grep` SHALL 继续自动允许。每个已有文件 Patch 或普通 Write 候选 SHALL 在没有匹配进程内 session grant 或同步 PreToolUse 强制人审时进入 `ask`。每个合法 `process.exec` 候选 SHALL 始终返回 `ask`，人工选项仅为 `allow_once`、`deny`、`abort`。非法调用 SHALL `deny`，且不得产生 approval request。

编辑入口的只创建请求 MUST 强制人工确认。用户看见真实来源、只创建限制、目标、目录、完整安全展示和实际改写后内容。仅提供按序 `allow_once`、`deny`，默认拒绝，退出或中断不得批准。禁止截断后批准、策略直接放行、消费或发放会话授权、委托自动放行。已有权限检查和同步拒绝仍有效。

`ask` SHALL 先按 extension/permission-request-hooks 处理适用的 PermissionRequest。只有全部同步检查通过且已确定收口、仍需用户决定时才发布普通审批请求。同步拒绝或失败均禁止执行和人工覆盖，异步观察不参与裁决。只有具备委托资格、已受信且获独立委托的用户级同步声明可单次批准未被强制人审的 Patch 或 Write，其他 allow 建议不能替代人工决定。

Write 候选 SHALL 绑定 create/overwrite、完整最终内容、实际文件/祖先证据、目录清单与权限计划；完整 Read 是覆盖的独立前置条件。只有候选合法才能 ask；Write presentation 必须与其操作分支一致。Exec 候选 SHALL 绑定规范化 command、相对 workdir、timeout 与 sandbox profile；其 presentation 必须与候选一致。人工和受托审批均要求完整候选。Patch diff 或 Write 展示超过各自 256 KiB 上限时在 ask 前按对应工具规则失败，不得截断、摘要或以脚本审批绕过展示限制。

#### Scenario: Ask for a validated patch
- **WHEN** 一个已 durable 的 `fs.patch` 调用已从安全打开的目标文件生成 base evidence、最终 bytes 和 diff，尚无适用授权且仍需人审
- **THEN** Runtime 发布包含相同 invocation ID、规范化目标、candidate fingerprint 和允许决定集合的 typed approval request
- **THEN** 文件内容保持不变且没有 `tool_execution_started`

#### Scenario: Ask for a frozen command
- **WHEN** 交互式 `process.exec` 调用已 durable，冻结了 command、相对 workdir、timeout、environment 和 sandbox profile，且审批检查未阻断
- **THEN** Runtime发布绑定完整命令展示和candidate fingerprint的typed approval request
- **THEN** 没有`tool_execution_started`且不存在目标命令进程

#### Scenario: Keep read-only calls allowed
- **WHEN** Policy 评估合法的 Read、Glob 或 Grep ready call
- **THEN** 决策为 `allow` 且不创建 approval request

#### Scenario: Deny an invalid candidate
- **WHEN** patch或exec候选无法通过输入、目标、base evidence、sandbox或预算验证
- **THEN** 决策失败关闭且系统不发布可批准的请求

#### Scenario: Ask to create or overwrite
- **WHEN** 一个合法 Write 候选没有匹配的 Write grant 且仍需人审
- **THEN** 仅在完整展示已准备后请求批准，并明确 create 或 overwrite 与目录范围
- **THEN** Write session allow 不能绕过完整 Read、preview 预算或执行前重验

#### Scenario: Never delegate a truncated candidate
- **WHEN** 已委托的声明匹配某次 Patch 或 Write，但完整审批展示超过该工具上限
- **THEN** 在 ask 前分别返回 patch_preview_too_large 或 write_preview_too_large，不派发 PermissionRequest、不开放人工等待、不调用执行器

#### Scenario: Create only after reviewing this exact candidate
- **WHEN** 已有 Patch 和 Write 会话许可或受托审批建议，而新请求经编辑入口提出创建
- **THEN** 每次仍需本人明确批准同一候选，拒绝、失效或超限均无发布。无交互模式保持拒绝，普通 Write 的授权范围不变

MCP SHALL 对可执行候选逐次 `ask`，仅允许有序的 `allow_once`、`deny`、`abort`，默认拒绝。必须绑定不可变的来源、服务与原名、模型名、定义、激活与实例、发现与选择代次、启动范围、规范参数、限时和实际结果额度。反馈仅随拒绝提交，不得改参。不得自动放行、发放或消费 session grant、委托、触发工具 Hook，不能把启动或目录确认作为允许调用的依据。

#### Scenario: Ask twice even for identical calls
- **WHEN** 同一服务同一参数在两个不同调用中出现，第一次已批准
- **THEN** 第二次仍要求独立人工决定。旧请求与候选不能替代，尚未确认时无发送

## ADDED Requirements

### Requirement: Revocation and approval have one acceptance order

同一审批等待 SHALL 在同一接纳边界裁决答复、中断与来源失效，答复接纳时必须核对当前资格。以此顺序为准，不能以界面事件或唤醒送达先后代替。合法答复先到则按真实决定确认，实际发送仍须独立校验资格。失效先到必须撤下等待，以专属来源 `mcp_invalidation` 的 `deny` 与 `denied / mcp_definition_changed` 同批收口，不得写入用户反馈、虚假人审或中断。该来源只可用于已经询问的 MCP 候选，不能允许执行或用于内置能力。已发布的审批必须得到对应的关闭通知。禁止以撤销绕过已批准后或已执行后的结算要求。

#### Scenario: Invalidate an outstanding request
- **WHEN** 审批面板打开时目录先失效，随后原请求得到 Yes
- **THEN** 只记录一次自动失效拒绝与匹配结果，不伪造用户决定，不发送请求并关闭对应提示

#### Scenario: Lose eligibility after an accepted approval
- **WHEN** 已受理的允许决定完成持久化，执行接纳前服务退出
- **THEN** 保留真实允许证据，补齐 `cancelled_before_execution`，未执行且不重新询问

#### Scenario: Do not approve an invalidated selection with identical bytes
- **WHEN** 已受理失效但界面尚未关闭时收到旧确认，随后同名同定义重新共享
- **THEN** 旧确认不能授权新选择，即使内容摘要相同也不能复用。只保留原候选的失效决定与对应结果
