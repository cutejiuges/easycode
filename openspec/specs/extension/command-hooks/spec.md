# extension/command-hooks Specification

## Purpose

定义本地同步命令 Hook 的共同来源、配置、信任、受限执行与失败行为。工具、输入、回合完成、压缩和会话激活检查共用权限、隐私与取消清理边界。

## Requirements

### Requirement: Command hook configuration is bounded strict and frozen

系统 SHALL 显式加载用户 `~/.config/easycode/hooks.json` 与启动 workspace 根 `.easycode/hooks.json`，并纳入 extension/local-plugins 中显式绑定的插件文件。顶层仅允许 hooks 对象，按 PreToolUse、PostToolUse、PostToolUseFailure、Stop、PreCompact、PostCompact、SessionStart、UserPromptSubmit、PermissionRequest、SessionEnd、Notification、StopFailure、Interrupt、PreModelRequest、PostModelRequest、SubagentStart、SubagentStop 的固定顺序规范化实际声明的事件数组。Stop 和 UserPromptSubmit 的 group 只有 hooks，其他事件要求 matcher 与 hooks。四种工具事件包括 PermissionRequest，其余新增事件的单一字面 matcher 及星号分别按 extension/lifecycle-hooks、extension/model-request-hooks 校验。单条必需 id、type、command，type 必为 command，可选 timeout、feedback 和布尔 async，SessionEnd 禁止 async 字段。缺失用户或项目文件表示该来源为空；重复/未知字段、非 UTF-8、大小写别名、null、尾随 JSON、错误类型与未支持事件或行为 MUST 使整个来源无效。timeout 除 SessionEnd 默认 1 秒外省略为 5 秒，只允许整数 1..30；id 为 1..64 字节小写 ASCII 字母/数字/单连字符、首尾字母数字且来源内唯一，command 非空且最多 8 KiB。

每来源 SHALL 最多 64 KiB 和 32 条 Hook，合并最多 64 条；单调用每事件最多匹配 8 条。工具事件的 matcher MUST 是 `*` 或以 `|` 分隔的非重复字面名称：Edit/apply_patch 对应 fs.patch，Write 对应 fs.write，Bash/exec_command 对应 process.exec。空分支、未知名称或正则语法 MUST 拒绝；别名命中相同能力不得重复执行一条声明。工具事件的 `*` SHALL 仅指上述三项能力。两个压缩事件的 matcher SHALL 仅接受单一字面 `manual`、`auto` 或 `*`，其中 `*` 匹配两种压缩触发。SessionStart 的 matcher SHALL 仅接受单一字面 `startup`、`resume`、`compact` 或 `*`，其中 `*` 匹配三个已支持来源。

同一事件 SHALL 按用户来源、项目来源、插件 ID 的 ASCII 顺序及各来源数组位置稳定选择，分别按原序执行同步项和派发异步项。source revision SHALL 由完整规范内容派生；绝对路径、时间、inode、执行或信任身份不得参与内容 revision。相同内容和数组顺序 MUST 产生相同 bytes/revision，getter 返回值修改不得改变快照。快照只在启动或显式重载成功时发布，磁盘编辑本身不改变运行语义。


所有反馈省略时规范化为 none。同步 PreToolUse、PostToolUse、PostToolUseFailure、Stop、PreCompact、SessionStart、UserPromptSubmit 及 extension/async-hooks 指定的五种异步声明 SHALL 允许显式 model。其他组合只允许 none。async 缺省为同步。声明总数和来源内 id 唯一性跨十七种事件计算。source revision 覆盖全部规范声明，命令指纹绑定事件、匹配范围、执行模式、命令、超时和反馈。单目标单事件 8 条上限在分流前计算，不截取前八条。包含同步门禁时超限按对应目标拒绝，只有异步项或只有观察项时整组跳过并报告安全诊断。无交互 mutation 按 tool/approval 的前检次序拒绝。

#### Scenario: Load two ordered sources
- **WHEN** 用户和项目各有合法的匹配 Hook，文件对象键顺序不同
- **THEN** 用户项先于项目项执行，数组顺序保留，规范 bytes 与 revision 可重复

#### Scenario: Refuse a partial snapshot
- **WHEN** 首次加载的用户或项目来源损坏、超限或包含未支持事件，另一个来源合法
- **THEN** 三项 mutation 调用以 hook_config_invalid 阻断，不从合法来源组成部分放行；已保存答复、只读工具与配置浏览仍可用，但最终完成边界 MUST 以 hook_config_invalid 失败且零 Stop 执行。接纳的压缩同样以 hook_config_invalid 收口且零 PreCompact 执行，不能通过损坏来源推断没有 Stop 或 PreCompact。待发送用户提交以 hook_config_invalid 拒绝且零 UserPromptSubmit 执行

#### Scenario: Match aliases only once
- **WHEN** matcher 为 Bash|exec_command，当前 ready 调用属于 process.exec
- **THEN** 该声明只执行一次，输入中的真实 facade 名不被替换

#### Scenario: Freeze startup content
- **WHEN** 快照建立后磁盘配置发生编辑
- **THEN** 当前进程继续使用已捕获声明，getter、浏览和调用不重读配置；重启或显式重载成功才建立新快照

#### Scenario: Freeze both events and disclosure mode
- **WHEN** 同一配置声明两个事件且 PostToolUse 省略 feedback，随后仅更改为 model
- **THEN** 首次规范值为 none，第二次 source revision/command fingerprint 改变，旧信任不适用；对象键顺序不影响 bytes

#### Scenario: Reject frontloaded disclosure on PreToolUse
- **WHEN** PreToolUse 声明包含不支持的 feedback 值或十七个事件合计超出来源数量上限
- **THEN** 整个来源无效且工具与 Hook 均不执行

#### Scenario: Freeze failure declarations in the same source
- **WHEN** 同一来源同时配置三事件，失败声明使用 feedback=model，且对象键顺序不同
- **THEN** 规范顺序固定、revision 相同；三事件合计数量/id 约束和每事件匹配上限均生效

#### Scenario: Reject duplicate ids across success and failure
- **WHEN** 同来源成功和失败声明使用相同 id
- **THEN** 整个来源无效，不以另一事件或合法来源部分放行 mutation

同步 Stop SHALL 仅按回合完成事件选择，不与任一工具能力匹配。每候选最多 8 项，保持 用户、项目、插件及数组顺序；十七事件共享来源计数/id 唯一规则。合法无诊断且 Stop 为空时保留无 Stop 快速路径，既有工具 matcher 的 * 仍只指三种 mutation。

#### Scenario: Load a completion hook without a matcher
- **WHEN** Stop group 只含合法 hooks，feedback 省略
- **THEN** 规范化为 feedback=none 并保持顺序；任何 Stop matcher、十七事件重复 id 或合计超限使来源无效

#### Scenario: Preserve a valid tool-only configuration
- **WHEN** 全部来源合法且未配置 Stop
- **THEN** 聊天完成沿既有无 Stop 路径，不新增 Stop facts 或请求内容

#### Scenario: Freeze compaction declarations with other events

- **WHEN** 一个合法来源同时配置工具、Stop 与 PreCompact，PreCompact 使用 `manual` 并省略 feedback
- **THEN** 规范顺序不受 JSON 键顺序影响，PreCompact 规范化为 feedback=none，其 id 和数量纳入该来源全部事件的共享约束
- **THEN** 将 PreCompact matcher 改为 `manual|auto` 使整个来源无效

#### Scenario: Freeze an observation hook with the shared source

- **WHEN** 同一来源同时含两个压缩事件，PostCompact 缺省 feedback 且 trigger matcher 是 `*`
- **THEN** PostCompact 以 none 规范化，参与同一来源的顺序、revision、条数和 ID 约束，独立于 PreCompact 匹配
- **THEN** 将 PostCompact feedback 改为 model 时拒绝整个来源

#### Scenario: Freeze SessionStart declarations with existing events

- **WHEN** 同一来源混合三种 SessionStart matcher、PostCompact 及工具检查，且仅交换对象键顺序
- **THEN** 得到相同规范 bytes 和 revision，配置位置仍决定同一事件的执行顺序
- **THEN** matcher 为 clear、fork、正则或包含多个分支时，整个来源无效

#### Scenario: Freeze prompt checks in the common event inventory

- **WHEN** 同一来源合法配置 UserPromptSubmit 和已有事件，并且只交换 JSON 对象键顺序
- **THEN** 规范 bytes 与 revision 保持一致，UserPromptSubmit 参与共享来源数量、ID 唯一性和命令指纹约束
- **THEN** 给 UserPromptSubmit 添加 matcher 或未知 feedback 值 时整个来源无效

#### Scenario: Normalize a mixed event catalog
- **WHEN** 用户、项目及两个插件都匹配同一目标，其中包含同步和异步声明
- **THEN** 先对整组计数，再分别按来源和序位运行。相同插件 ID 不靠 CLI 参数顺序决胜，只改变 async 也使相关指纹变化

### Requirement: Hook source checks bind to opened descriptors

配置读取 MUST 逐段拒绝 symlink，并由同一实际 FD 校验常规文件、大小及权限；源文件与受信任来源目录不得允许 group/other 写入。特殊文件、目录穿越、读取失败或捕获过程中检测到变化 MUST 使来源无效，不回显路径目标或内容，不退回普通路径读取。支持平台的既有系统路径别名可按固定规则处理，其他平台无法提供安全打开时 MUST 失败关闭。

#### Scenario: Replace a configuration path at open
- **WHEN** 确定性注入将配置或来源目录替换为 symlink 或特殊文件
- **THEN** 系统拒绝或仅读取已完成句柄校验的原对象，不读取未经校验的替换目标

#### Scenario: Reject writable source authority
- **WHEN** 实际打开的 Hook 文件或受信任来源目录允许 group/other 写入
- **THEN** 来源无效，任何 Hook 启动次数为零

### Requirement: Every hook needs narrowly bound process-local trust

用户、项目及插件来源 SHALL 均默认未信任。每条信任 MUST 绑定当前 Session/workspace 实例、来源身份与 revision、Hook id、事件、规范作用域、同步或异步、feedback 策略、命令 fingerprint 以及 shell/environment/sandbox 身份；不得从项目打开、Skill 使用、普通工具批准、其他 Hook 或历史 Session 推导授权。指纹 SHALL 包含规范 matcher、命令和 timeout，不含宿主环境实际值。

交互审查 MUST 提供完整命令、来源、事件、作用能力、回合完成范围、压缩触发范围、SessionStart 来源或提示词明文披露范围、超时、只读/禁网限制和脚本依赖可变化的审查；仅接受本进程会话信任或拒绝，默认拒绝。响应 MUST 关联活动 request/session/thread、封闭 tool_call、turn_stop、compaction、session_start、user_prompt_submit、审批候选或空闲预审声明目标及快照身份。工具与 Stop 使用真实 turn 关联，PreCompact 使用真实 compaction ID 及其作用域，手动无 TurnID、自动绑定真实 turn 与采样下标；过期、重复、错配或取消后的响应在授权和执行前拒绝。明确拒绝的声明不可通过再次预审直接转成信任，按 runtime/input-control 的空闲规则 reset 才可重新审查。停用、来源变化或激活结束按对应规则清除决定。重置不建立信任或重试工具。

信任和拒绝 MUST 由实例持有，不写配置或 Session，不跨重启、resume、Provider/workspace/Session 实例复用。信任不冻结所引用脚本的完整依赖内容，不得声称命令摘要证明了所有未来脚本 bytes。


PostToolUse 和 PostToolUseFailure 的全部同步匹配声明 SHALL 在原工具候选准备及副作用前独立审查；审查明确成功后执行以及 feedback=model 的内容将发送给 Provider 并保存到 Session。前置信任不能授权后置事件，即使 shell 命令相同。拒绝或无交互信任 MUST 在原工具执行前失败关闭，不能先修改后再询问。

PreToolUse 审查 SHALL 明确同步脚本可以在原 facade 匹配范围内提出三能力规范参数的完整替换，已接纳候选会作为必要事实保存，只有 gate 通过才选择工具有效参数；原调用结果按真实准入/恢复状态提供完整或有界短说明。该能力不授予普通工具权限、不恢复 grant、不允许审批中编辑。拒绝、headless 或未完成信任时不能接纳替换或启动对应脚本。

#### Scenario: Trust one declaration
- **WHEN** 用户信任一条合法请求，随后相同快照的另一 Hook 被匹配
- **THEN** 另一 Hook 仍未信任，且普通 Patch/Write/Exec 审批均未因此授权

#### Scenario: Reject an old response
- **WHEN** 请求已取消或 turn/指纹变化后收到旧确认
- **THEN** 内存 trust、journal 与进程启动次数均不改变

#### Scenario: Reconsider a denial
- **WHEN** 空闲时用户对匹配快照的单项执行 reset，随后模型发出新的真实工具调用
- **THEN** 下一调用重新请求信任，不复用旧响应，不自动重试原调用

#### Scenario: Restore without trust
- **WHEN** 历史含已运行 Hook 的会话在新进程恢复
- **THEN** 历史事实不建立当前授权；未来调用仍须重新信任

#### Scenario: Isolate trust across events
- **WHEN** PreToolUse 同一命令已获信任而 PostToolUse 或其 feedback 策略尚未信任
- **THEN** 仍须独立审查；拒绝时原工具执行次数为零

以下既有门禁的信任顺序仅适用于同步声明。Stop 的 mode/platform/input/执行额度前检 SHALL 遵循 extension/stop-hooks 的固定顺序；headless 在门禁不新增 Stop 专用正文投影或平台检查；既有启动 availability 探测不计入该门禁，已保存平台不可用快照不能覆盖 headless 的 hook_trust_required。其信任始终是已配置声明的进程内授权，不因 pending 用户输入、摘要或反馈交付产生任何普通工具权限。

Stop SHALL 在本次成功无 calls sample 与计划已 Sync/finalize、输入及平台预检通过后审查全部同步声明，全部信任前零同步 Stop 命令。Stop response MUST 精确关联 sample target 和 plan，不能复用工具信任响应。审查明确读取最终答复、model 内容将发送给 Provider 并存入 Session，以及先前已执行工具不会回滚。headless 无交互直接以 hook_trust_required 失败；信任不从历史恢复。

#### Scenario: Deny a completion review
- **WHEN** 用户在 Stop 审查接受默认拒绝
- **THEN** 已提交答复保留，零 Stop/后续采样，以唯一失败终态结束；此前工具事实不改写

#### Scenario: Reject a tool response for a stop target
- **WHEN** 用同一声明的旧 tool_call 响应回答 turn_stop 请求
- **THEN** 授权和执行次数不变，不能把 TurnID 作为 invocation 接受

#### Scenario: Review input replacement authority
- **WHEN** 用户首次审查一个 PreToolUse 声明
- **THEN** 可查看参数替换及保存/模型说明用途，Enter/Esc 仍默认拒绝，普通工具权限独立

同步 PreCompact SHALL 在基础压缩预检接纳且检查计划已 Sync 后，按 extension/pre-compact-hooks 的平台与输入前检以及逐项信任顺序工作。审查明确运行在本次摘要请求之前、可阻止压缩。feedback=model 的合法摘要重点将发给本次摘要 Provider，生成的摘要可能保留这些内容。全部匹配同步声明通过信任前零同步脚本。无交互或拒绝时停止本次压缩，信任和拒绝不从历史恢复。

#### Scenario: Require all compaction trust before running the first declaration

- **WHEN** 第一条 PreCompact 声明已受信任而第二条被拒绝
- **THEN** 当前未通过审查的声明不获授权，本次拒绝后零 PreCompact 进程和摘要请求

SessionStart 的信任 SHALL 按 extension/session-start-context 精确绑定新建或恢复的实际首轮，或本次成功压缩的 CompactionID、scope、checkpoint 序号与原生来源。审查同时显示命令、读取范围及显式模型披露将保存到 Session 的事实。同命令的 PostCompact 或之前的目标响应不能授权本次。

#### Scenario: Reject a PostCompact response for SessionStart

- **WHEN** 已安装同一 checkpoint 且两个阶段使用相同命令，旧 PostCompact 审查响应在 SessionStart 审查阶段到达
- **THEN** 当前信任请求与计划保持原身份，旧响应零授权和零执行

UserPromptSubmit 现场信任请求 SHALL 绑定实际已领取的 turn、采样位置、InputID 与匹配计划。审查说明脚本读取提交明文、同步时可阻止提交、显式模型披露会进入 Session 及 Provider，并且使用只读禁网 sandbox。当前实例中该声明的后续匹配沿用已作出的信任或拒绝，直到决定按上述规则失效。按声明获准后才可启动当前检查，信任不跨事件、快照或会话实例复用。

#### Scenario: Reject a response from an older prompt

- **WHEN** 当前正在审查一条提示词，前一个输入的响应迟到，且两次使用同一命令声明
- **THEN** 当前信任请求保持原身份，该响应无授权效果，未获授权的命令启动次数为零

同步 PermissionRequest SHALL 先有真实审批候选才可现场审查。异步声明和八类纯观察事件只用当前激活实例的预审信任。空闲预审按声明展示所有匹配范围、传入字段、命令限制、可能的控制作用和正文去向，不制造调用、审批或会话结束。通配声明审查展示全部触发范围，即使当前只命中其中之一。普通信任不授予代批。委托另按 extension/permission-request-hooks 单独确认。空闲预审、委托和停用面板中退出、取消或未确认只返回原视图，不保存拒绝、不改变授权，主动选择拒绝才记录该决定。实际触发的信任问题继续按默认拒绝处理。

#### Scenario: Refuse a stale pre-review
- **WHEN** 已打开的审查响应在来源替换或激活实例切换后到达
- **THEN** 不建立当前信任或委托，不派发进程，不影响同名声明

### Requirement: Hook commands execute with explicit restricted lifecycle

以下特定事件的门禁、前检与共享额度适用于同步声明。四种同步工具 Hook SHALL 以 mutation 调用完整 ready 已 Sync 为前提。前后置分支要求对应计划已 Sync，PermissionRequest 要求最终审批候选就绪。每项均须在 Hook 执行 started 已成功 Sync 后启动；Stop SHALL 另要求成功无 calls sample、回合计划及对应 Hook started 均已 Sync，且 sample 已 finalize。PreCompact SHALL 在本次 compaction 已接纳、压缩计划和对应检查准入已 Sync、全部匹配声明已获信任后运行。受托执行使用更严的专用沙箱，禁止继承工作区句柄。普通执行 MUST 使用非 login `/bin/sh`、最小环境、实际目录 FD 绑定的 workspace 根、工作区只读且禁网 sandbox；仅 `/dev/null` 必需行为允许文件写入。不得继承 Provider 凭据、敏感 Header/Cookie、Session 路径、内部控制变量或真实 home 写权限。命令参数不得由模型输入或环境插值形成；工具参数和压缩检查输入各自只通过 typed stdin 传递。

首批真实执行平台 SHALL 为 Darwin；交互运行路径中其他平台或 sandbox 不可兑现时 MUST 在信任请求与命令启动前返回 unsupported_platform 或 sandbox_unavailable，禁止无 sandbox fallback。headless 匹配项 SHALL 先按各事件的无交互信任规则拒绝或跳过，不进入平台执行前检。每条工具调用全部同步 Hook 的执行时间预算 SHALL 为 30 秒；单项期限不超过配置值及剩余预算，信任等待不计入执行预算但必须可取消。

唯一 owner MUST 管理 stdin writer、stdout/stderr readers、退出观察、直接进程 Wait 与受控进程组清理。取消/超时先 TERM，250 ms 后需要时升级 KILL，保留有界原组检查和 1 秒输出排空；清理完成前不得报告最终 Done、释放 thread lease 或接收下一 turn。不得把受控进程组描述为任意脱离子孙进程容器。


PreToolUse 保持候选/普通审批前门禁；后置 started SHALL 另要求原工具执行尝试准入与和该事件一致的确定 tool_call_result 已 Sync：PostToolUse 为 success，PostToolUseFailure 为 error/conflict，且失败事件不选择原结果 cancelled 或 outcome_uncertain。tool_execution_started 只证明尝试准入，不证明进程已经启动；准入后的启动错误仍可形成确定 failure。事件选择仅依赖原工具 durable 事实，当前取消、恢复模式、输入及时间预算只影响检查启动与终态，不改变 success/failure/none 选择。每调用同步 Hook 的 30 秒执行预算由 Pre、PermissionRequest 与实际选中的后置事件共用，不因事件切换重新计时。正常非零 Exec exit 仍按其真实 ResultSuccess 处理。Hook input 过大或执行错误在 Post 阶段只记录检查失败，MUST NOT 重写真实工具结果。

PostToolUseFailure SHALL 使用同一只读/禁网进程生命周期、输入/输出上限、故障优先级和最终完成信号，不为失败分支重置执行预算或创建独立 cleanup owner。准备失败、拒绝、当前 turn 取消、poison 和原结果不确定均不启动失败检查。原 error 已 durable 后的当前取消保留 failure 选择，只收口 cancelled；原 result 自身 cancelled 才选择 none。正常非零退出的 Exec 仍只运行 PostToolUse。当前两个同步后置分支都 SHALL 串行运行所选分支的连续前缀，不引入并发执行或异步回写。

#### Scenario: Run a read-only local check
- **WHEN** 已信任 Hook 在具备安全 adapter 的平台运行
- **THEN** 能从 stdin 读到请求并读取工作区，写工作区、联网及访问 Session/真实 home 均被 sandbox 拒绝

#### Scenario: Cancel a blocked stdin writer
- **WHEN** 子进程不读 stdin 且 turn 被取消
- **THEN** owner 终止受控进程、解除 writer 阻塞并等待全部 owned 资源，不遗留后台 goroutine

#### Scenario: Retain ownership after shutdown timeout
- **WHEN** shutdown 超时而进程 Wait 或 reader 清理尚未完成
- **THEN** owner 与 lease 仍被持有、下一 turn 被拒绝；最终清理确认后才关闭 Done

#### Scenario: Share the execution budget across phases
- **WHEN** 前置检查已消耗同调用执行预算而成功工具之后到达 PostToolUse
- **THEN** 后置执行期限只使用剩余预算，耗尽项不启动且保留工具成功

#### Scenario: Keep one budget and cleanup owner for failure checks
- **WHEN** 原工具确定失败后进入已信任失败检查，而 Pre 已消耗部分时间额度
- **THEN** 仅使用剩余额度；取消时仍等待所有 owned 资源，不启动另一后置分支

#### Scenario: Cancel admission without reclassifying the original error
- **WHEN** 执行尝试准入与原 error 已 durable，当前 turn 在匹配失败检查启动前取消
- **THEN** failure 选择保持，零新脚本，仅保存适用的取消终态，不能改成 none 或以不可取消 context 继续启动

Stop SHALL 复用同一只读/禁网执行和清理 owner，但具有同 turn 全部候选累计 30 秒执行额度，续轮不重置；不是单工具 30 秒额度的延长或共享授权。未启动时额度耗尽不伪造 timeout/started。已接收的执行必须交付一次真实结果并清理，shutdown 超时不能释放 lease 或交给新 turn。Stop 读取不生成 Write 的完整 Read 证据。

#### Scenario: Bound completion checks across continuations
- **WHEN** 首次 Stop 消耗部分 30 秒额度，反馈后再次检查
- **THEN** 只使用剩余额度，耗尽则零新执行且失败，不悄悄跳过检查宣告通过

PreCompact SHALL 复用同一只读/禁网命令及清理 owner，按冻结声明顺序串行运行。全部同步声明共享独立的 30 秒进程阶段额度，审查等待和 Provider 摘要阶段不计入。取消/超时与清理未完成时不得发摘要请求、确认旧窗口已替换、提前报告终态或释放 lease。

#### Scenario: Wait for compaction hook cleanup on cancellation

- **WHEN** 已开始的 PreCompact 命令收到取消但 Wait 或双流尚未清理
- **THEN** 后续脚本与摘要请求不启动，保留资源所有权，清理确认后才报告确定终态

SessionStart SHALL 先验证原操作的真实接纳边界，执行计划和本项 started 已 Sync、全部同步声明已获信任后才能派发。复用当前 runner 和独立每次触发的 30 秒总执行额度。在非交互场景 SHALL 按 extension/session-start-context 跳过。

#### Scenario: Retain the operation owner during SessionStart cancellation

- **WHEN** 首轮或已安装 checkpoint 的 SessionStart 正清理运行中的进程与双流
- **THEN** 同一操作保有执行取消与清理责任，后续请求和新操作等待清理完成

所有可执行分支 SHALL 共用执行前的实际能力检查、严格封闭输入、双流限制和等待清理。预审与上次 availability 不能替代当次前检。真实审批和八种原有事件的后台执行以各自耐久准入为前提。生命周期、模型请求与子代理的八种纯观察按各自规格在实例内确认接纳及期限，禁止借用审批或工具的持久化记录，观察失败不得反向改变已提交结果。

#### Scenario: Lose a capability after opening the browser
- **WHEN** 浏览时平台可用，但同步 Stop 即将审查时沙箱已失效
- **THEN** 以实际前检失败收口，不再请求信任，无命令、无回退执行

### Requirement: Hook wire uses typed input and strict bounded control output

同步控制分支遵循下列约束，异步只按 extension/async-hooks 接受相应观察输出。PreToolUse stdin SHALL 是最多 512 KiB 的 UTF-8 JSON，含 PreToolUse 事件、session/thread/turn、tool_use_id、真实 tool_name、安全 cwd 和三分支 typed tool_input。Patch SHALL 包含 file_path 与有序 replacements 的 old_text/new_text/replace_all/line_based，Write 为 file_path/content，Exec 为 command/workdir/timeout_ms。不得发送 transcript 路径、完整历史、opaque reasoning 或凭据；超限以 hook_input_limit 阻断，不截断输入或启动进程。

各事件 stdout/stderr SHALL 各最多捕获 16 KiB。PreToolUse exit 0 且 stdout 为空白或严格空对象表示继续；非空结构化结果 SHALL 仅接受唯一 hookSpecificOutput，包含精确 hookEventName=PreToolUse 及至少一项有效效果。按 extension/pre-tool-use-input-rewrite 校验 permissionDecision、permissionDecisionReason、updatedInput 和 additionalContext 的组合与预算。deny 与其他作用互斥，ask 强制人审，allow 仅作建议。在清理确认且 I/O 正常有界时，PreToolUse exit 2 SHALL 以 hook_denied 阻断且不解析 stdout JSON；PreToolUse 其他非零退出 SHALL 以 hook_exit_failed 阻断。PreToolUse exit 0 的越权组合、旧 decision shape、async、未知/重复字段、尾随值和非法 UTF-8 MUST 以 hook_output_invalid 阻断。

多原因同时出现时 MUST 按 cleanup 不确定、turn 取消、timeout、输出超限/I/O 失败、exit 2、其他非零、exit 0 输出解析的顺序选择唯一分类，不能因退出码 2 掩盖清理不确定或因截断后的 JSON 放行。

原始 stdout/stderr/自由文本 reason MUST NOT 自动进入 Session、diagnostic、错误、模型 preview 或 artifact。对未被严格接纳为必要执行参数的输出，仅发布宿主生成、最多 1 KiB 的检查身份与稳定 code 摘要；已接纳参数的说明另遵循 extension/pre-tool-use-input-rewrite 的封闭选择与预算规则。超过任一输出上限 MUST 清理进程并报告 hook_output_limit，不得将截断后恰好合法的 JSON 当作成功。该输入和输出 SHALL 声明为 EasyCode 支持子集，不承诺完整 Claude/Codex 脚本兼容。


以上 permissionDecision/exit 2 阻断语义及后续阻断场景仅描述同步 PreToolUse。PermissionRequest 另按专属规则解释 exit 2。PostToolUse exit 2 SHALL 为 error/hook_exit_failed，其 validator 必须接受已知 exit_code=2；Pre 的相同组合仍必须拒绝，不能为共享 parser 全局放宽。三个事件均按 cleanup 不确定、取消、实际超时、输出超限/I/O、普通退出与解析的优先级校验。未启动后缀使用独立 disposition，不伪造执行统计。PostToolUse SHALL 遵循 extension/post-tool-use 的独立成功后事件和结构化披露规则；只有显式 feedback=model、已信任且完整通过预算/身份验证的 additionalContext 可以成为冻结模型反馈。原始 stdout/stderr、未授权正文与执行错误仍 MUST NOT 被当成反馈保存或回显；同步 PreToolUse 仅允许显式 model 的受限反馈。

PostToolUseFailure SHALL 使用 extension/post-tool-use-failure 定义的独立严格 stdin，而不是成功 tool_response。该事件与成功 Post 共享输出与披露约束，但 hookEventName 必须精确等于实际执行事件。同步 PreToolUse 只允许上述封闭效果；其他事件 MUST NOT 接受 updatedInput，不得因共享解析器扩大其输出权限。失败检查 exit 2 只表示 hook_exit_failed，不自动重试、拦截或改写已保存原结果。

原始双流禁存规则不禁止已严格接纳的规范参数作为必要执行事实及冻结结果说明保存；该例外 SHALL 仅限实际三能力 typed input，不能据此保存整个 stdin、未知输出字段、reason 或未单独授权的 additionalContext。完整替换与 deny 混合、对象字段不完整或类型错误 MUST 使用 hook_output_invalid，目标工具零执行。

updatedInput 的来源 profile、规范 16 KiB 大小及当前 finished 完整编码 SHALL 在 effect 接纳前核验；原始流计数不替代规范大小，HTML/Unicode 转义不能扩大持久化额度。本文的替换子集 SHALL 明确区别于 Claude 并行共享输入及 Codex allow+updatedInput 的 wire 规则，不按同名字段声称脚本可直接通用，allow/ask 也不构成自动授权。

#### Scenario: Continue with empty output
- **WHEN** exit 0 且 stdout 只有空白或为一个严格空对象
- **THEN** 当前 Hook 继续，但不授予普通工具执行权限

#### Scenario: Reject unsupported approval output
- **WHEN** PreToolUse stdout 含 permissionDecision=allow 且夹带权限更新，或 deny 同时附加 additionalContext
- **THEN** 当前调用以 hook_output_invalid 阻断，没有参数改写或工具自动批准

#### Scenario: Do not persist secret-looking output
- **WHEN** exit 2 的 stderr 或 structured deny reason 含合成 secret 哨兵
- **THEN** Session、模型结果、错误、日志、artifact 与界面 snapshot 均不含哨兵，只包含安全摘要

#### Scenario: Fail closed on timeout or malformed output
- **WHEN** PreToolUse Hook 超时、普通非零退出、输出超限或 JSON 解析失败
- **THEN** 对应调用阻断，目标工具不执行；结果使用稳定 typed code，不默默放行

#### Scenario: Validate exit two according to the event
- **WHEN** 同一 exit_known=true/exit_code=2 分别作为 PreToolUse 与 PostToolUse 结果
- **THEN** Pre 仅接受 denied/hook_denied，Post 接受 error/hook_exit_failed；事件错配的 status/code 组合拒绝

#### Scenario: Separate execution failure from an unstarted budget suffix
- **WHEN** Post 尚未 started 时同调用检查预算已经耗尽
- **THEN** 不构造 timed_out 运行结果，不启动进程，只以 hook_execution_budget_exhausted 收口未启动后缀

#### Scenario: Validate all three events independently
- **WHEN** 相同退出码 2 或带 additionalContext 的 stdout 分别用于三个事件
- **THEN** 同步 Pre 保持 exit 2 拒绝和显式 model 才能披露的规则，两个 Post 只按各自事件接收显式 model 内容，非零退出均为检查失败

本条三个工具事件 wire 约束 SHALL 保持事件隔离；Stop 输入/输出仅按 extension/stop-hooks 校验。Stop 的结构化 block 不能扩大 Pre 的 additionalContext 权限，也不能把两个 Post 的 exit 2 重分类为阻断。只有已信任 Stop 的显式 model reason 可成为独立冻结反馈；原始双流和未授权 reason 仍不得持久化或展示。

#### Scenario: Keep all four parsers independent
- **WHEN** 同一 stdout JSON/退出码用于四事件
- **THEN** 各按实际事件严格验证，不以新增 Stop block 规则改变其余三个事件结果

#### Scenario: Accept a bounded standalone replacement
- **WHEN** 已信任 Pre 正常 exit 0，仅返回正确事件和同能力完整 updatedInput，全部输入/输出边界合法
- **THEN** 参数进入严格验证与 durable 接纳路径，尚不表示原工具已获批准或执行

#### Scenario: Reject control output in another event
- **WHEN** PostToolUse、PostToolUseFailure、Stop 或 PreCompact 输出 updatedInput，或 Pre 将 deny 与替换混用
- **THEN** 按真实事件拒绝非法输出，不改写参数或扩大其他事件权限

PreCompact 输入/输出 SHALL 按 extension/pre-compact-hooks 的独立封闭分支校验。受信任的 `feedback: model` 声明只有在 exit 0、允许继续、专属 `summaryInstructions` 验证成功且整体压缩预算通过时才向本次摘要请求贡献文本。`continue:false` 仅在其专属 exit 0 分支阻止压缩，退出码 2 仍为执行失败。新分支不得放宽其他事件的控制及披露字段。PreCompact 原始双流和接纳文本均不直接保存或展示，只保存安全状态和摘要统计。

#### Scenario: Isolate compaction controls from existing hook outputs

- **WHEN** 同一 `summaryInstructions` 响应分别交给已信任 PreCompact 和其余事件，或 PreCompact 收到其他事件的 `additionalContext`
- **THEN** 仅合法 PreCompact 的摘要重点进入本次摘要路径，各事件仍保留严格校验

SessionStart SHALL 使用 extension/session-start-context 的封闭 stdin 与结构化 output 子集。已审查的 model 结果只有实际纳入严格原生交付时才保存其规范正文，跳过的结果仅有安全状态及验证所需摘要。

#### Scenario: Require explicit SessionStart model disclosure

- **WHEN** 授权运行但声明使用 feedback=none，命令返回非空 additionalContext
- **THEN** 输出分类为未授权披露，Session、错误、界面和 Provider 请求均无该正文

### Requirement: Reload publishes a complete operation snapshot

首次加载 SHALL 隔离无效插件。用户或项目配置损坏时保留诊断，禁止通过部分配置执行脚本，允许空闲修复后重载。空闲显式重载复用实际打开描述符的安全检查，在锁外构建所有来源候选。提交时 MUST 验证原激活实例和快照身份并一次发布给当前与后续聊天内切换的会话。失败或提交前取消保留先前完整快照与授权。新增、移除或变化的来源不能沿用旧授权，未变化的声明仅在同一实例及全部执行身份相同时保留。每个真实操作使用单一冻结视图，禁止在同一调用或压缩中途切换声明。受托资格另须验证用户声明来源的实际文件归属与唯一绑定。文件内容相同或路径名称相同不能证明受托身份未变，资格无法证明时撤销委托，普通信任仍按原有来源身份规则判断。

#### Scenario: Fail an atomic reload
- **WHEN** 用户文件发生有效变化，但项目文件在安全打开时被替换为 symlink
- **THEN** 两个来源均不更新，旧授权仍精确绑定旧快照，浏览显示重载失败，不自动重试

#### Scenario: Switch sessions after a successful reload
- **WHEN** 当前实例接受有效重载并随后切换到另一会话
- **THEN** 新实例使用已发布声明，重新建立独立信任，不继承旧实例的待投正文或执行状态

### Requirement: Child observer trust is scoped to each real event and role

SubagentStart 和 SubagentStop SHALL 各自接受一个区分大小写的 Explore、Review 或 `*` matcher，星号仅覆盖两种内置角色。仅允许 none 反馈、当前实例中逐条预审的信任和已支持的受限平台。事件、来源、角色范围、同步或异步及命令指纹共同限定资格。两种事件共用现有来源上限与唯一 ID 规则。不得把工具通配或普通 Session 声明的批准当作子事件信任。

#### Scenario: Reject invalid observation declarations
- **WHEN** 使用角色列表、正则、角色别名、空 matcher、model 反馈或跨事件重复 id
- **THEN** 整个来源无效，不安装部分声明。工具 matcher 的星号仍只指三项 mutation

#### Scenario: Keep approvals separate
- **WHEN** 只预审了 Explore 的启动声明，随后出现 Review、停止事件、来源重载或执行方式改变
- **THEN** 没有匹配当前指纹的单独预审就不运行对应命令。无现场弹窗，不影响合法委派

#### Scenario: Keep two calls with the same role distinct
- **WHEN** 同一父回合先后启动两个同角色子任务
- **THEN** 两次各按实际子身份、事件和角色独立关联。角色匹配可复用合规的声明信任，但不同调用不能共用一次运行身份或停止结果
