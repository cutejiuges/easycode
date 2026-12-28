# tool/approval Specification

## Purpose

定义工具调用在产生副作用前的权限决策、交互批准、durable 事实和恢复边界，使交互式宿主能够安全询问用户，而 headless 与异常恢复路径始终失败关闭。

## Requirements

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

### Requirement: Approval resolution is correlated and exactly once

同一活动 approval request SHALL 由 Runtime 的单一 owner 管理。response MUST 包含匹配的 request ID、turn ID、invocation ID、candidate fingerprint 和 `allow_once`、`allow_session`、`deny` 或 `abort` 中一个当前 request 允许的决定；`deny` MAY 携带合法 UTF-8、去除外围空白后不超过 16 KiB 的反馈，其他决定 MUST NOT 携带反馈或修改后的工具输入。

owner MUST 原子接受至多一个 response。未知、过期、重复、identity 不匹配、fingerprint 不匹配、当前 request 未提供的决定或超限反馈 SHALL 在写 approval fact、生成 result 或启动 executor 前被拒绝。首版宿主不得原地修改候选；用户希望修改时必须拒绝并让模型产生新的 Provider tool call，新调用必须重新 strict decode、validate、准备候选、policy 和 approval。

Stop、interrupt 或 shutdown 先被接纳后，迟到的响应 MUST 被拒绝。审批 owner SHALL 在同一个接纳边界冻结终态、决定来源和是否发布过请求。内部中断的 abort 来源为 `interruption`，经允许选项提交且被接纳的显式 Abort 来源为 `interactive`。后到的取消不能改写已接纳响应，执行仍须满足 started 接收及 Sync 的独立门禁。Resolved 事件仅对应已发布的关联审批请求。同步 PermissionRequest 与人工响应 SHALL 由同一审批流程收口。Hook 在普通弹窗前确定批准或拒绝时，不创建可响应的人工等待，不发布 tool_approval_requested 或 tool_approval_resolved；脚本不能伪造用户响应。

durable allow 后、started 接纳前已确定取消或超时的 Patch、Write、Exec SHALL 写入关联的 `cancelled_before_execution` 结果。未收到 started 的调用不得执行。恢复 MUST 接受相同的已提交事实，同时禁止重放审批或启动执行器。

#### Scenario: Cancel after an allowed approval before started
- **WHEN** Patch、Write 或 Exec 的 allow 已 durable，started 接纳前发生确定取消
- **THEN** journal 保留原审批及匹配的取消结果，执行器零调用，重新加载及回放后可继续会话

#### Scenario: Resolve an approval once
- **WHEN** 活动 request 首次收到 identity、fingerprint 和决定均匹配的 `allow_once`
- **THEN** owner 接受该 response 并关闭 request 的等待状态
- **THEN** 后续重复 response 不产生第二个 approval fact或执行

#### Scenario: Reject a stale candidate response
- **WHEN** response 携带旧 candidate fingerprint 或其他 invocation 的 identity
- **THEN** owner 返回稳定英文拒绝且文件、Session ledger 和 session grant 均不改变

#### Scenario: Ask the model for a revised patch
- **WHEN** 用户选择 `deny` 并附加修改建议
- **THEN** 当前 patch 不执行，反馈进入匹配调用的有界拒绝结果
- **THEN** 模型只有通过新的 tool call 才能提交修改后的候选，并接受完整重验

#### Scenario: Do not install a grant from a late approval
- **WHEN** 活动工具等待审批且 Stop 已被接纳，随后收到原请求的 allow_session
- **THEN** 响应被拒绝，不写 allow_session、不安装 grant、不启动 executor，原调用按取消结果配对收口

#### Scenario: Associate an interactive abort with the offered decisions
- **WHEN** Exec 以关联匹配的显式 Abort 收口，另一次活动 Patch 或 Write 请求未提供 Abort
- **THEN** Exec 的 durable 审批来源为 interactive，Patch 或 Write 的未提供选项被拒绝

#### Scenario: Reject a response for an unseen candidate
- **WHEN** 受托声明已对本次 Write 作出有效单次批准，宿主随后提交同身份的人工响应
- **THEN** 响应被拒绝，不产生普通 resolved、第二份审批事实或 grant

#### Scenario: Reject a premature approval while a check is pending
- **WHEN** 受托项已允许，后一同步检查尚未收口时收到同身份的人工批准，随后该检查拒绝或失败
- **THEN** 不接受或暂存人工批准，按真实阻断原因关闭一次。无普通 requested 或 resolved、无 grant、无工具执行

#### Scenario: Reuse a grant without a phantom resolution
- **WHEN** 已有同能力 grant 满足本次合法 ask，且没有发布新的交互请求
- **THEN** 该候选仍需 durable approval fact，宿主不收到未匹配请求的 resolved

### Requirement: Final approval facts precede execution or denial output

每个进入 `ask` 的调用在终态 result 前 SHALL 具有唯一 `tool_approval_decided` fact。fact MUST 保存 approval request ID、invocation ID、candidate fingerprint、`allow_once`、`allow_session`、`allow_from_session`、`deny` 或 `abort` outcome、decision source、可选有界拒绝反馈以及不含绝对路径或文件正文的安全 metadata。

`allow_once`、`allow_session` 或 `allow_from_session` fact 必须成功 append/Sync 后才可尝试 `tool_execution_started`。`deny` fact 与对应 `tool_call_result(status=denied)` MUST 在同一 batch durable，且不得出现 execution started。`abort` SHALL 使当前调用及同一 turn 尚未执行的调用按既有取消规则获得配对 output，并以唯一取消终态关闭 turn。

`decision_source=hook` SHALL 仅对应进入真实 ask 的同步 PermissionRequest 最终裁决。允许仅为 `allow_once`，须有同一最终文件候选的有效委托及通过证据，拒绝仅为 `deny`。审批事实 MUST 能核对来源、审批身份、候选 fingerprint 与该次裁决证据。单次允许仅供本次调用的唯一执行准入使用，取消、冲突或失败后不得复用，重试或同指纹的新调用均须独立判定。Pre 建议、普通信任、异步结果、审批前门禁拒绝和建议后的人审均不得伪造 Hook 裁决。Hook 拒绝只使用稳定安全分类，不写入用户反馈或直接转发进程输出。

approval request RuntimeEvent、焦点、倒计时、按键和 diff 展开状态属于瞬态 UI，不得进入 JSONL。批准事实不替代路径、文件类型、base evidence 或平台 capability 检查。

#### Scenario: Persist allow before starting execution
- **WHEN** 用户批准一个 patch
- **THEN** 匹配 candidate fingerprint 的 allow fact 先成功 Sync
- **THEN** 只有随后 `tool_execution_started` 也成功 Sync 时 executor 才能被调用

#### Scenario: Persist denial without execution
- **WHEN** 用户拒绝一个 patch
- **THEN** deny fact 与 denied result 原子 durable，并生成匹配 Provider call ID 的拒绝 output
- **THEN** executor 调用次数为零且模型可以在下一 sample 选择替代方案

#### Scenario: Reject a mismatched delegated decision
- **WHEN** 审批来源为 hook，但记录声称允许 Exec、建立会话授权或使用另一候选的委托证据
- **THEN** 持久化或回放校验失败，禁止执行，不能从历史推导任何新授权

#### Scenario: Require a fresh decision for an identical retry
- **WHEN** 单次受托批准后执行前取消，后续新调用产生相同候选 fingerprint 且仍须 ask
- **THEN** 旧批准不能授权新调用。新请求重新执行适用检查，仅有本次有效代批或用户批准才可继续

#### Scenario: Approval does not bypass file safety
- **WHEN** 用户批准后目标文件或平台能力无法通过执行前安全验证
- **THEN** 调用返回 typed error或conflict result且不修改 workspace 外对象

### Requirement: Session grants are narrow and process-local

`allow_session` SHALL 只建立当前 Runtime 实例持有的、以 capability 区分的 workspace-wide grant：Patch 请求只授予 `fs.patch`，Write 请求只授予 `fs.write`；grant MUST NOT 写入用户或项目配置，不得跨进程、重启、resume、Provider 或 workspace 传播。通过全部前置检查且未被强制人审时，匹配 grant 的后续同 capability 调用 SHALL 跳过 PermissionRequest 和人工审批，但仍需生成新的候选、重新验证路径和 base evidence，并在副作用前 durable 写入 `allow_from_session` fact及该候选 fingerprint。

grant registry MUST 由 Runtime 实例持有，不得使用包级可变状态。关闭 Runtime、切换 workspace 或重新恢复 Session SHALL 清空 grant。

Write 与 Patch grants MUST NOT 互相授权或扩大到命令；Write grant SHALL 仍要求覆盖时完整 Read、每次候选重验和复用时 durable allow_from_session。grant 只在用户 allow_session fact 确定 durable 后生效。委托不建立、恢复、撤销或扩大 grant。

#### Scenario: Reuse a grant in the same Runtime
- **WHEN** 用户选择允许当前 Runtime 会话中的全部 workspace patch，随后模型提交另一个合法且未强制人审的 patch
- **THEN** 第二个调用不发布 approval request，但仍在 started 前写入自己的 `allow_from_session` fact

#### Scenario: Do not restore a session grant
- **WHEN** 带有历史 `allow_session` fact 的 thread 在新进程中 resume
- **THEN** 首个新 patch 必须重新判定审批，不能复用旧 grant 或委托，headless 按原规则拒绝

#### Scenario: Isolate Write permission from Patch
- **WHEN** Runtime 已有 Patch session grant，模型首次提出 Write
- **THEN** Write 仍须独立判定批准或按 headless 规则拒绝；反向亦然

#### Scenario: Force human review despite an applicable grant
- **WHEN** 已有 Write grant，PreToolUse 要求 ask 且受托 PermissionRequest 返回 allow
- **THEN** 本次仍需人审，不写 allow_from_session 或 Hook 代批事实，前一 grant 不被扩大或自动撤销

#### Scenario: Do not grant before durability
- **WHEN** Write allow_session decision 的 Sync 失败
- **THEN** 不安装 Write grant，且不准入 executor

### Requirement: Headless approval fails closed

无交互 approval responder 的 headless 宿主遇到 `ask` SHALL 自动产生 `deny`，使用稳定英文 code `approval_required` 和不含文件正文、命令输出或环境值的安全消息；不得等待 stdin、隐式批准、创建 session grant、启动 Patch/Write/Exec executor或改变 Tool Catalog。拒绝结果 SHALL 保持 Provider call/output pairing，并允许模型在剩余 sample 预算内响应；持续提出必须批准的 Patch、Write 或 Exec 仍受既有 tool-loop 上限约束。

上述失败关闭契约 SHALL 同样适用于 Write 的 create/overwrite，包括本来需要创建父目录的请求。

在配置、输入与匹配数量前检合法的 headless 路径中，若 mutation 调用匹配任一工具 Hook 声明，包括仅 PermissionRequest 或仅异步声明，系统 SHALL 在候选准备或普通 ask 前返回 denied/hook_trust_required，零 Hook/工具进程且不等待 stdin；该信任拒绝先于执行平台前检，不因 headless 所在平台改变为可执行信任流程。配置/输入/匹配前检本身失败时使用对应 error code。没有匹配 Hook 且到达普通 ask 的调用 SHALL 继续使用本条 approval_required 行为，不增加 headless 信任 flag、持久规则或外部协议命令。

#### Scenario: Reject a patch in print mode
- **WHEN** `--print` 或非交互 stream 模式中的模型请求一个需要批准的 patch
- **THEN** 系统生成 `approval_required` denied result且文件 bytes 不变
- **THEN** 进程不会无限等待用户输入

#### Scenario: Deny headless Write without filesystem changes
- **WHEN** --print、--json 或 stream-json 的合法 Write 候选需要 ask
- **THEN** 返回 approval_required 并保持原生配对，不等待 stdin，不创建目标、父目录或暂存资源

#### Scenario: Reject a command in headless mode
- **WHEN** `--print`、一次性`--json`或stream-json中的模型请求Exec
- **THEN** 系统生成`approval_required` denied result且子进程启动次数为零
- **THEN** stdout不出现交互提示或未版本化命令输出

#### Scenario: Reject hook trust in every headless entry
- **WHEN** print、一次性 JSON 或 stream-json 的合法 mutation 调用仅匹配 PermissionRequest、异步声明或其他工具 Hook
- **THEN** 原 call slot 得到 hook_trust_required，Hook/工具/候选/交互调用次数为零，stdout 不出现内部请求或进度

#### Scenario: Preserve ordinary headless denial
- **WHEN** headless mutation 调用没有匹配 Hook
- **THEN** 原有 approval_required、配对 output 和工具零执行语义不变

### Requirement: Cancellation and recovery never replay approval or tool effects

活动 approval 等待 SHALL 响应定向 interrupt、Runtime shutdown 和 turn context 取消，并由同一 owner 完成唯一 resolution与清理。取消不得遗留等待 goroutine、可再次消费的 response channel 或跨 turn 的活动 request。

恢复 SHALL NOT 重新显示旧 approval、恢复进程内 grant 或委托、重新运行审批脚本或自动执行任何 Patch、Write 或 Exec。只有 ready、没有 approval fact 的调用关闭为 `cancelled/session_interrupted_before_approval`；已有 allow fact但没有 started 的调用关闭为 `cancelled/session_interrupted_before_execution`；started 而没有 result 的 Patch/Write/Exec关闭为 `outcome_uncertain`。每种补偿都必须生成匹配原 Provider call ID 的 output并以 `turn_failed` 关闭旧 turn。

恢复 SHALL 清空 Write grant 和进程内 Read 证据，不检查旧候选文件、不查找进程 PID或清理暂存树。

#### Scenario: Interrupt a pending approval
- **WHEN** 用户在 Patch 或 Exec approval overlay 活跃时定向中断当前 turn
- **THEN** request 只被解决一次、对应executor不运行、全部 durable calls 获得配对取消 output
- **THEN** TUI 仅在清理完成后返回可输入状态且下一 turn 不会消费旧 response

#### Scenario: Recover before an approval decision
- **WHEN** 进程在 Patch 或 Exec ready durable 后、approval fact 前退出
- **THEN** resume 不弹出 approval且不调用对应executor
- **THEN** 调用以 `session_interrupted_before_approval` 补偿并关闭旧 turn

#### Scenario: Recover a completed check without an approval
- **WHEN** 同步 PermissionRequest 的允许建议已落盘，但进程在 tool_approval_decided 前退出
- **THEN** 按缺少批准收口，不能升级建议为批准，也不重询问或重跑

#### Scenario: Recover after approval but before execution
- **WHEN** journal 包含 allow fact但没有 execution started
- **THEN** resume 不复用批准执行 patch，而以 `session_interrupted_before_execution` 关闭调用

#### Scenario: Recover Write before execution
- **WHEN** Write 的 allow 已 durable 而 started 缺失
- **THEN** 本地以 `session_interrupted_before_execution` 关闭调用，不重询问、不创建目录或执行写入

#### Scenario: Recover after command acceptance
- **WHEN** journal包含Exec execution started但没有result
- **THEN** resume不启动命令并以`outcome_uncertain`关闭调用和旧turn

### Requirement: Exclusive tools share durable admission invariants

Patch、Write 与 Exec SHALL 共享批准事实、执行接收和结果持久化的不变量。deny MUST 优先于已有 session grant；grant 仅可满足未被强制人审的同 capability 审批，且 Patch/Write grant 均在 allow_session fact 成功 Sync 后生效。批准来源 MUST 反映实际决策来源。Exec SHALL 保持逐次人审，禁止委托批准或 session grant，不能因流程共享而扩大权限。

执行 started 接收前已观察到 turn 取消时 MUST 不接收 executor，且产生匹配原调用的取消结果。started 请求接收后 SHALL 按 writer 线性化返回确定提交结果；只有 started 成功 Sync 才能调用 executor。已知取消不得 poison 健康会话，无法确认 durable 结果才进入 poisoned 状态。批准 durable 与执行 durable 仍为不同事实。

Hook 命令信任 SHALL 是独立前置授权，不属于普通工具 approval outcome、decision source 或 session grant。对于命中同步 PreToolUse 的调用，完整 durable gate continue MUST 先于候选准备和普通审批。前置 deny/error 优先于已有 Patch/Write grant，且不得伪造普通 tool_approval_decided。进入真实 ask 才可用单独委托的 PermissionRequest 批准一次当前文件候选。普通 allow 不能授权 Hook，单独信任 Hook 不能批准任何工具。异步结果不得改变审批。

#### Scenario: Fail Patch grant persistence
- **WHEN** 用户选择 Patch allow_session，但批准事实 Sync 失败
- **THEN** grant 不安装，executor 不调用，会话进入既定 durable failure 收口

#### Scenario: Deny despite an existing grant
- **WHEN** 同 capability 已有 grant，但当前合法候选的 policy 决策为 deny
- **THEN** 不复用 grant 执行，记录与实际来源一致的拒绝事实和配对结果

#### Scenario: Cancel between approval and execution admission
- **WHEN** Patch、Write 或 Exec 的 allow 已 durable，而 started 请求被接收前 turn 取消
- **THEN** executor 调用次数为零，无 started fact，存在配对 cancelled result 和唯一 turn terminal
- **THEN** 已知取消不会把健康 journal 标记为 poisoned

#### Scenario: Cancel after started admission
- **WHEN** started 请求已被 writer 接收，随后调用方取消
- **THEN** owner 等待确定提交结果，只有成功 Sync 后才交给 executor 返回确定取消或执行结果
- **THEN** 不重试执行，也不把调用方超时当成未知提交结果

#### Scenario: Preserve capability restrictions
- **WHEN** 共用流程执行 Write 覆盖或 Exec 命令
- **THEN** Write 仍需有效完整 Read 证据与候选重验，Exec 仍需单次批准和平台 sandbox
- **THEN** Patch/Write grant 互不授权且均不能授权 Exec

#### Scenario: Block a granted Write before preparing a candidate
- **WHEN** 已有 Write session grant，但本次检查 deny
- **THEN** 不读取目标准备候选、不写普通 allow/started、不执行 Write，原 call slot 得到匹配拒绝结果

#### Scenario: Continue to ordinary Exec approval
- **WHEN** Exec 的全部同步 Hook 已信任且继续，或只返回有效 allow 建议
- **THEN** 仍请求普通单次审批；用户拒绝时 Exec 不执行，Hook 信任不能成为 Exec grant

### Requirement: Invalid post-execution results are uncertain outcomes

副作用 executor 返回的结果 SHALL 与原调用的 invocation ID、Provider call ID、capability、wire kind 和候选相关 metadata 一致，并通过当前结果 validator。执行已被接收后，非法或错配结果 MUST 归一为原调用的 `outcome_uncertain`，使用 `invalid_tool_result`，停止后续副作用并 poison Runtime；不得降级为可继续执行的普通错误。

健康 journal SHALL 保存该不确定结果并按模型调用顺序完成剩余调用的取消配对、原生 outputs 和唯一失败 terminal；journal 自身已失败时 MUST 保留 poisoned 状态，不声称已 durable 成功，也不得重试工具。

#### Scenario: Reject a result for a different call
- **WHEN** Patch、Write 或 Exec executor 返回结构合法但 Provider call ID、wire kind 或 capability 不匹配的结果
- **THEN** 当前调用记为 outcome_uncertain/invalid_tool_result，后续副作用执行次数为零
- **THEN** 在 journal 健康时，结果按原调用身份和顺序完成持久化与 Provider pairing

#### Scenario: Reject malformed metadata after execution
- **WHEN** executor 返回零值结果或不符合候选的成功 metadata
- **THEN** Runtime 不继续下一工具或 sample，不把失败转换为普通可重试 error

### Requirement: Planned PostToolUse trust precedes mutation approval and effects

命中同步 PostToolUse 的调用 SHALL 在原工具候选准备、普通 approval、grant 使用或 execution_started 前完成冻结计划与全部独立信任检查。事件、执行模式和 feedback 策略 MUST 属于授权身份，审查明确后置运行、只读沙箱及 model 模式内容发送/保存。Hook 信任不得批准原工具，普通 allow/session grant 不得授权 Hook 或模型披露。异步项仅使用当前实例显式预审的信任，未获信任时跳过观察，不阻断交互式调用。

headless 的合法匹配 Post 调用 SHALL 在平台执行前检与候选准备前返回 hook_trust_required，零脚本、零工具、零 stdin 等待；无匹配保持 approval_required。取消、错配或旧信任响应不产生授权、工具执行或反馈事实。

#### Scenario: Deny a post-only declaration before modification
- **WHEN** Write 只有同步 PostToolUse 且用户拒绝该声明的信任
- **THEN** 原 Write 不准备候选、不执行，调用得到配对信任拒绝；Post 计划明确 skipped

#### Scenario: Keep ordinary command approval
- **WHEN** Post 声明全部已信任且 Exec 准备合法，同步权限检查未阻断
- **THEN** Exec 仍需用户单次批准，不因 Post trust 或任何 Hook 建议得到命令 grant

#### Scenario: Reject post hooks in every headless entry
- **WHEN** print、一次性 JSON 或 stream-json 的 mutation 仅匹配 PostToolUse
- **THEN** 返回 hook_trust_required、零候选/工具/Hook 启动，外部输出无交互信息

### Requirement: Rewritten execution uses the final effective candidate throughout approval

同步 PreToolUse 全部通过后的调用 SHALL 使用最终有效参数重新准备当前能力候选，并按原有规则验证路径/FD/symlink、base evidence、完整内容/diff、目录范围、预算和 sandbox。审批展示、candidate fingerprint、安全 metadata、executor、执行结果 metadata 及 PermissionRequest、Post/Failure 的规范 tool_input MUST 全部绑定同一有效调用。原始 ready 与 Provider-native 参数保持原文，不得被覆盖。

Pre 未完整通过时只有检查候选 C，不得提前创建普通可执行候选或授予权限。已选参数 E 必须继续满足来源 facade 的数量、匹配模式与可表达范围；同 capability 和 wire kind 本身不足以证明合法。任何由旧输入派生的临时 policy、候选或展示评估不能授权 E；现有 Read 资格和 grant 继续按其真实目标/能力作用，不能借改写扩大或无条件丢弃。

Hook trust 不授权普通工具。Patch/Write grant SHALL 继续只作用于当前实例同能力/workspace，且仅在实际复用时对有效候选重验并写入独立 allow_from_session。拒绝优先，强制人审不可由 grant 或委托满足。受托文件审批 MUST 绑定 E 对应的最终不可变候选。Exec SHALL 每次人审，不能因替换获得 grant。旧原参数候选的 response、另一有效参数的 fingerprint、迟到/重复响应 MUST 在执行前拒绝；approval response 不得编辑参数。

#### Scenario: Approve the rewritten file and content
- **WHEN** Pre 改写 Write 目标或正文，全部检查通过且候选合法，最终由用户批准
- **THEN** 用户批准的目标、完整内容、fingerprint 与实际执行完全相同，原 ready 参数仍可审计

#### Scenario: Reject an approval for the original candidate
- **WHEN** 当前候选使用有效参数，但收到原参数候选或另一输入的响应
- **THEN** 不保存批准或建立 grant，不启动 executor

#### Scenario: Require ordinary approval after command replacement
- **WHEN** 已信任 Pre 改写 Exec 命令并通过且后续审批检查未阻断
- **THEN** 仍向用户展示完整有效命令并请求单次批准；拒绝时零命令执行

#### Scenario: Reuse only the applicable grant
- **WHEN** 已有 Patch grant 而本次有效调用为 Write，或有效候选被 policy deny
- **THEN** 不扩大授权；无匹配 grant 时按真实 ask 处理，deny 时拒绝且零目标工具副作用

#### Scenario: Do not approve a partially checked candidate
- **WHEN** 前项已保存替换，但后一项尚未信任或最终拒绝
- **THEN** 不存在 E、普通候选或审批；候选变化只作为检查审计，不能借原参数 grant 执行

#### Scenario: Reject a stale input-derived permission assessment
- **WHEN** 原参数已有临时展示/权限评估，而 gate 选择了不同 E
- **THEN** 重新准备并评估 E，不复用原输入结论或让旧 UI 数据改写当前批准

### Requirement: Input replacement never creates file evidence or bypasses preparation

改写后的 Write overwrite SHALL 要求针对最终实际目标的、已交付完整 Read 证据及当前 base 重验；Hook 的工作区读取、原目标 Read、同 sample 尚未交付 Read 或历史恢复均不能提供该资格。改写后的 Patch SHALL 保留单已有文件与当前匹配规则。路径穿越、宿主绝对路径、symlink 和执行前变化 MUST 由现有安全边界拒绝，不使用 Hook 声明替代校验。

所有原能力取消接收、started Sync、结果校验、uncertain poison 和 cleanup 所有权规则 SHALL 对有效调用同样成立。headless 的合法匹配依旧先返回 hook_trust_required，无匹配保持 approval_required，不新增允许信任或改写的 flag。

完整说明预算不足、Post 信任拒绝、普通 deny/abort 或 started 接收前取消 SHALL 保持无工具准入，使用有界未执行短说明；不因此运行 PostToolUseFailure。正常 started Sync 后的启动失败仍属于已准入尝试，完整说明必须反映 E 和真实错误，不能误报 OS 已启动。

#### Scenario: Require evidence for a new overwrite target
- **WHEN** 模型只完整读取 A，Hook 将 Write 的已有目标改为 B
- **THEN** 没有 B 的有效完整读取证据时拒绝覆盖，A/B bytes 均不改变

#### Scenario: Reject a substituted unsafe path
- **WHEN** 已通过 Hook 的有效目标在准备/执行边界被确定性替换为 symlink
- **THEN** 只接受已验证 FD 或返回冲突/错误，不访问工作区外替换目标

#### Scenario: Pass effective input to post checks
- **WHEN** 有效工具确定完成或发生符合准入条件的失败
- **THEN** 所选后置检查读取实际有效参数和真实结果，原 status/code 与选择规则保持

#### Scenario: Keep headless denied
- **WHEN** print、JSON 或 stream-json 的三能力调用匹配可改写 Pre
- **THEN** 返回 hook_trust_required，零脚本/候选/工具执行，外部协议不增加交互事件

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
