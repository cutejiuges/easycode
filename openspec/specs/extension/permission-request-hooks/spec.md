# extension/permission-request-hooks Specification

## Purpose

在合法工具候选真正需要审批时，让用户、项目和插件检查提出建议或拒绝。用户可以单独委托特定检查逐次批准文件操作，命令执行始终保留人工审批。

## Requirements

### Requirement: PermissionRequest observes only a real approval candidate

系统 SHALL 按 extension/command-hooks 的工具 matcher 和冻结来源顺序选择 PermissionRequest。仅在调用已有 durable ready、同步前置门禁通过、适用的后置信任完成、最终候选及安全检查通过、策略需要 ask 且没有可直接复用的同能力 grant 时触发。PreToolUse 的 ask 使本次 grant 不可复用。候选无效、策略拒绝、直接允许或已由 grant 满足时，均不得执行审批脚本。headless 的合法 mutation 匹配任一工具声明即按 tool/approval 在准备候选前拒绝，包括只匹配异步 PermissionRequest 的情况。

每个实际派发项 SHALL 接收同一不可变候选。最多 512 KiB 的严格 UTF-8 JSON stdin 顶层恰含 `hook_event_name`、`session_id`、`thread_id`、`turn_id`、`tool_use_id`、`tool_name`、`request_id`、`candidate_fingerprint`、`tool_input`、`candidate`。事件名固定 PermissionRequest，保留真实 Provider call ID 和 facade，使用最终规范参数。候选按能力严格区分，Patch 提供完整 diff，Write 提供 create/overwrite、完整展示与缺失父目录，Exec 提供相对 workdir、timeout、沙箱与保存预算摘要。字段必须与实际审批一致，禁止传入宿主绝对路径、额外的原文件快照、环境值、凭据、transcript 或原生项。按完整编码后的字节校验，禁止删减候选、截断或改用摘要。超限时不启动脚本，有同步项则拒绝本次审批，仅有异步项则跳过观察并保留原人工审批。

#### Scenario: Examine the rewritten file before opening a prompt
- **WHEN** PreToolUse 把 Write 目标由 A 换成 B，B 的覆盖证据及最终候选均有效且仍需审批
- **THEN** 检查只收到 B 的实际审批候选和匹配指纹，不读取旧目标补充上下文，不因脚本运行而修改目标

#### Scenario: Skip an unnecessary approval
- **WHEN** 文件操作由同能力 grant 满足且未强制人审，或目标缺少完整读取证据而无法准备覆盖候选
- **THEN** 两种情况均不启动 PermissionRequest，前者保留独立 grant 事实，后者保持原失败

#### Scenario: Reject an oversized candidate before dispatch
- **WHEN** 同步检查的完整候选输入编码超过上限
- **THEN** 以 hook_input_limit 拒绝本次审批，不派发截断输入、不开放人工放行、不启动目标工具

### Requirement: Delegating a file approval requires separate authority

委托 SHALL 仅在交互会话空闲时由用户在 `/hooks` 独立审查并显式授予。声明必须来自实际用户级配置、已获普通信任、同步执行，且整个 matcher 只含 Patch 的 `Edit`、`apply_patch` 或 Write 的 `Write` 字面名称。项目、插件、异步、通配、含 Exec 的混合声明均不得接受委托。配置、脚本输出、普通信任和历史记录不能自授。审查必须完整展示冻结内联命令、作用范围、候选披露、每次可批准一个调用及专用沙箱限制。

加载或重载时 SHALL 从实际读取用户配置的同一文件描述符核验文件归属、链接数和文件身份。只有归当前用户所有、硬链接数为一且与项目或插件声明文件不指向同一文件时，才具备委托资格。仅凭路径、来源标签、权限位或内容摘要均不能证明归属。归属不符、别名、硬链接或无法确认时只取消委托资格，不影响通过常规校验的声明加载、普通信任与建议或拒绝能力。资格随快照发布，独立于内容 revision，重载后即使内容未变也不得保留已失去资格的委托。

委托 SHALL 绑定当前会话和工作区实例、精确来源与 revision、声明身份、匹配范围、命令、执行环境和专用沙箱身份。撤销委托、重置、停用、撤回信任、身份变化或会话结束后失效。不得随配置、恢复、分支或历史审批传播。委托保持有效期间，每个候选仍需独立匹配、执行和裁决，不产生工具 grant。一次批准只覆盖该次 invocation、request 与最终候选的一次执行准入，重试、候选变化或相同指纹的新调用均不得复用。

受托命令 MUST 使用已审查的内联命令和独立受限执行环境。只允许读取及执行必要的受保护系统资源，并从 stdin 接收候选。不得读取或执行工作区、用户可变脚本或插件内容，不得依赖可变启动文件、继承工作区句柄、写文件或联网。无法建立此边界时拒绝审批，禁止降级为普通 Hook 沙箱或沿用上次决定。

#### Scenario: Separate trust from delegation
- **WHEN** 用户信任一个仅匹配 Write 的同步用户级声明，尚未在空闲时单独委托
- **THEN** 其 allow 只作为建议，仍须人审。用户显式委托后，下一合法 Write 才可依本次检查获得单次批准

#### Scenario: Exclude broader declarations
- **WHEN** 声明来自项目或插件，或用户声明使用星号、包含命令别名或开启异步
- **THEN** 不提供代批选项，伪造的委托请求被拒绝，不改变原信任状态

#### Scenario: Lose delegation eligibility without disabling ordinary checks
- **WHEN** 重载时用户文件内容不变，但实际打开的文件不归当前用户所有、有多个硬链接或与项目、插件声明为同一文件，普通来源校验仍通过
- **THEN** 新快照不保留或提供委托。仍受普通信任的声明可拒绝或建议，allow 不再代替人工审批

#### Scenario: Refuse a mutable dependency
- **WHEN** 已委托的内联命令尝试载入工作区脚本，或宿主无法提供受托沙箱
- **THEN** 不允许该脚本运行。同步检查失败时禁止目标工具执行，不改用普通沙箱重试

### Requirement: Synchronous decisions resolve once before the human prompt

同步项 SHALL 按冻结顺序判定，共用本次工具同步检查的执行额度。正常 exit 0 只接受空白、严格空对象或唯一 `hookSpecificOutput` 对象，后者恰含 `hookEventName=PermissionRequest` 与 `decision`，其中仅允许 `behavior=allow` 或 `behavior=deny`。空白和空对象表示无决定。拒绝未知、重复、缺失、null、错型、尾随值、错误事件、反馈、参数或权限改写与中断指令。正常有界且清理确认的 exit 2 表示拒绝，不解析 stdout。拒信、其他非零退出、非法输出、超限、超时或执行失败均不得放行或转为人工覆盖。取消、清理不确定与持久化失败遵循原优先级和停止规则。

任一同步拒绝或失败 MUST 阻止工具，先前 allow 不能短路后续检查。同步检查全部通过且已持久化收口后，只有具备有效委托且通过专用沙箱执行的同步用户声明的 allow 可以批准对应的单次 Patch 或 Write。强制人审及 Exec 始终需要用户批准。其他来源或未委托项的正常 allow 仅作建议，无有效代批时返回原人工审批。异步项只按 extension/async-hooks 观察真实 ask，不等待其结果，不接受其任何权限决定。

#### Scenario: Deny after an eligible allow
- **WHEN** 受托用户声明允许本次 Patch，后续项目或插件同步检查返回 deny 或 exit 2
- **THEN** 记录拒绝和唯一配对结果，不弹出可放行的提示，不执行 Patch 或建立 grant

#### Scenario: Fail closed on a proposed rewrite
- **WHEN** 同步审批脚本在 allow 中附带 updatedInput、updatedPermissions 或其他越权字段
- **THEN** 按 hook_output_invalid 阻断，原候选未改变，不执行工具

#### Scenario: Preserve mandatory review
- **WHEN** 受托声明对 Pre 要求人审的文件候选返回 allow，或 Exec 收到任意 allow
- **THEN** 若没有同步阻断，仍向用户展示完整最终候选，请求真实人工决定

#### Scenario: Ignore delayed authority
- **WHEN** 异步 PermissionRequest 在用户决定前后返回允许或拒绝
- **THEN** 该结果既不替代也不撤销审批，不能启动第二次请求或执行

### Requirement: Approval evidence survives interruption without granting authority

每次实际同步或异步执行 SHALL 在派发前成功 Sync `hook_run_started`，以 `hook_run_finished` 关闭。证据关联真实调用、审批身份、最终候选指纹、快照、声明、委托适用性与安全结果，不保存命令、候选正文、原始双流或可复用授权。没有启动的声明不得伪造运行。同步检查须在普通审批事实前关闭，收口前不开放人工等待。异步结算可迟到，不参与裁决。

进入 ask 后的最终 Hook 裁决 SHALL 以 `tool_approval_decided` 的 `decision_source=hook` 标明来源。allow_once 单独 Sync 后仍须执行准入 Sync，deny 与 denied result 同批持久化。同步拒信或检查错误须保留可区分的安全失败分类。无普通弹窗时不发送普通 requested/resolved。中断只收口一次，已提交的检查结果不能替代审批事实。恢复不得重询、重跑脚本、建立授权或执行工具。

#### Scenario: Recover between a decision and admission
- **WHEN** 已写入受托单次批准，执行 started 前进程退出
- **THEN** 恢复按 session_interrupted_before_execution 完成原生配对，不访问目标、重放审批或触发工具

#### Scenario: Interrupt an in-flight review
- **WHEN** 正在运行同步检查时接纳定向中断
- **THEN** 等待进程清理后按取消边界收口，不得把中断解释成批准或脚本拒绝，不接受迟到响应
