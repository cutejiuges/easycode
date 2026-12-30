## MODIFIED Requirements

### Requirement: Tool turns use a bounded ordered multi-sample loop

一个用户turn SHALL支持最多16个Provider samples和累计最多64个tool calls。completed sample 不含 tool calls 时 SHALL 在 Stop 或最终提交前按 extension/async-hooks 判断本轮唯一一次异步上下文续轮机会。仅在已有合格上下文且预算和预检均允许时同批提交 sample、usage 与异步上下文并继续，不领取 steering、不占用 Stop 续轮额度。其余情况按原完成边界处理，无同步 Stop 时沿原路径结束，有同步 Stop 时先保存 sample/usage/plan，检查通过才完成，正常授权阻断则按 Stop 契约继续同 turn。含可执行 calls 时，Scheduler SHALL按call index把连续`parallel_read`调用组成最大8并发的批次，每个 `exclusive` Patch、Write、Exec、Question、Task 或 MCP 调用单独作为前后屏障。对于 Agent，仅允许本规格定义的相邻委派共享同一个前后屏障。Runtime SHALL在到达每个调用或批次时完成其policy；Patch候选准备和所需approval只能在其前序批次结果durable后发生，matching decision收口后才可越过该屏障。结果收集到固定call slot并按call index durable提交全部results和匹配Provider-native outputs，outputs durable后才可开始下一sample。

当前Read、Glob、Grep、ReadArtifact、Skill属于`parallel_read`，Patch、Write、Exec、Question、Task、Agent 与 MCP 属于 `exclusive`。同一屏障内的一对 Agent 仍各占一个调用位置，不占用普通 `parallel_read` 的执行位置。单个调用的普通执行错误、拒绝、冲突或无匹配结果不得取消independent sibling；`abort`、turn取消或poisoned状态按取消契约收口。同组工具完成顺序、approval 响应时间和实际执行时间不得改变工具事实的相对顺序和 Provider output 顺序。对相同准入及冻结结果，通知到达先后不得改变 preview bytes。同一已提交历史与相同请求配置对应的后续请求保持一致。并行委派的真实用量补差可改变尚未准入的采样，不要求不同执行结论产生相同预览。超过sample/call上限 SHALL以稳定英文`tool_loop_limit_exceeded`失败，并且已经durable的sample、approval、ledger和outputs不得被删除或改写。

本条的 exclusive 屏障和串行审批语义 SHALL 同样适用于 Write；不能将非 Patch 调用默认视作 parallel_read。

Patch、Write、Exec SHALL 在前序批次结果已提交且预算已结清后，按同一操作快照匹配工具 Hook。单个事件的同步与异步匹配合计最多 8 项，超出时不得截取前八项执行。包含同步控制项的超限组以 hook_match_limit 阻断本次调用。全部异步的超限组跳过并报告安全诊断，交互式调用仍按原权限流程处理。headless 继续按 tool/approval 在候选前拒绝匹配的 mutation，不因跳过后台派发而放行。单次同步门禁拒绝、普通检查错误或超限只影响原 call slot，后序独立调用仍按原序处理。取消、abort、无法确认清理或持久化、已 poisoned 等致命状态按现有规则停止后续准入。只读调用、Question、Task、Agent 和 MCP 不触发工具 Hook。无匹配时保留该回合模式的目录、调度与 facade 契约。

适用工具 Hook 的 exclusive 屏障内 SHALL 先冻结匹配的同步 PreToolUse 计划并依序完成门禁，随后冻结同步后置计划及审查信任，再按最终有效输入准备候选和判定权限。只有真实 ask 才运行 PermissionRequest，同步裁决完成后仅在仍需人审时发布普通审批。所有同步检查的计划、信任、执行和结果都不得越过前序结果或与后序工具重叠。同步 Pre、PermissionRequest 与实际选中的同步后置分支共用原调用 30 秒检查执行额度。

真实工具结果 MUST 先冻结并成功 Sync。依实际执行准入及结果，成功时选择 PostToolUse，确定 error 或 conflict 时选择 PostToolUseFailure，其他结果不选择后置执行。存在同步后置计划时，包括分支未匹配在内均须按所选路由收口。同步后置终态或调用预算票据尚未关闭时，后序工具、整组 native outputs、steering 与下一 sample MUST 继续等待。普通后置检查失败不改写原结果、不取消独立调用，可继续下一项。未开始的后缀用明确 skipped/cancelled 状态收口，不伪造超时运行。

异步观察 SHALL 只在对应事件的真实触发点派发，遵循 extension/async-hooks 的独立准入与清理。已接纳的后台任务可与后续工具或采样重叠，不延长同步屏障、不争用已冻结的调用预算。后台结果不得改写参数、权限、后置选择、已提交结果或配对 output，不得把后台进程视作新的模型工具调用。

#### Scenario: Complete a two-sample search turn
- **WHEN** 首个sample请求Glob与Grep，结果提交后第二个sample返回最终文本且不再调用工具
- **THEN** turn只产生一个开始和一个成功终态，并在两次sample之间保持合法native call/output顺序

#### Scenario: Complete a two-sample Read turn
- **WHEN** 首个sample请求Read，结果提交后第二个sample返回最终文本且不再调用工具
- **THEN** turn只产生一个开始和一个成功终态，并保持合法native call/output顺序

#### Scenario: Complete an approved patch turn
- **WHEN** 首个sample请求Patch，用户批准且结果提交后第二个sample返回最终文本
- **THEN** turn只产生一个开始和一个成功终态，并保持合法native patch call/output顺序

#### Scenario: Execute multiple calls with an exclusive barrier
- **WHEN** 同一sample依次产生Read、Grep、Patch与Read calls
- **THEN** 前两个只读调用可并行，Patch独占，最后一个Read等待Patch完成
- **THEN** results与outputs始终按原index提交

#### Scenario: Execute multiple calls sequentially
- **WHEN** 同一sample产生两个Read calls
- **THEN** 两个调用在同一parallel-read批次按call index完成durable admission，执行可以重叠但results与outputs始终按原index提交

#### Scenario: Preserve call order across parallel completion
- **WHEN** 同一只读批次的call 0执行较慢而call 1先完成
- **THEN** result facts与Provider outputs仍按call 0、call 1顺序提交
- **THEN** 并行完成时间不进入durable metadata或模型preview

#### Scenario: Bound worker concurrency
- **WHEN** 同一连续批次包含超过八个合法`parallel_read` calls
- **THEN** 任意时刻至多八个executor正在运行，全部结果仍占据其原始call slot

#### Scenario: Stop an infinite tool loop
- **WHEN** 模型持续请求工具并达到sample或call上限
- **THEN** Runtime不发起超限sample或invocation，并以`tool_loop_limit_exceeded`durable收口turn

#### Scenario: Order Write between read and Patch calls
- **WHEN** 同一 sample 依次产生 Read、Write、Patch、Grep
- **THEN** Write 与 Patch 各自独占且按 index 串行处理，所有 results/outputs 保持原顺序
- **THEN** Write 若缺少先前已提交输出的完整 Read 证据，则在自己 slot 返回错误，不冒用本 sample 的 Read

#### Scenario: Order mixed artifact reads
- **WHEN** ReadArtifact、Exec、ReadArtifact 按此顺序 ready
- **THEN** 后一个读取等待 exclusive Exec 结果，所有 result/native output 按原 call index 提交

自动追加安全点 SHALL 在整组 results 与匹配 native outputs 均 durable/finalize 后、首个整批未执行的输出同样闭合且允许纠错后，或无 calls sample 的 Stop continued 冻结决定已闭合且下一 sample 仍有余量后开放。前两者要求工具 outputs，不为后者伪造调用或结果。上述安全点均由原唯一输入 owner 尝试领取一次队首连续 auto，允许空前缀，保持 strict-next 屏障；取消、poison、无采样余量或已选择结束 turn 的最终决定后不得领取。输入提交不占用 sample、不重置 16/64 上限及工具结果预算，不改变工具执行权限与 pairing。Stop 通过或终止拒绝后未续轮的队列仍等待后续 turn；无 calls sample/plan 已保存本身不表示已选择成功终态。

#### Scenario: Consume steering after complete outputs
- **WHEN** 并行调用乱序完成且存在排队自动输入
- **THEN** 全部结果仍按原 call index 提交，outputs 成功后才可提交追加输入并开始下一 sample

#### Scenario: Leave late input for the next turn
- **WHEN** 无 calls sample 已选择提交结束 turn 的最终 terminal（含 Stop 通过或终止拒绝）后输入到达
- **THEN** 当前 turn 正常完成，输入保留 FIFO 等待新 turn

Runtime SHALL 在同一 turn owner 持有 tool/result-budget 的纯内存账本，sample 512 KiB、turn 2 MiB，按调用 index 最终分配而非 worker 完成时间。每个当前及后续允许调用保留 1 KiB 安全结果空间，已冻结实际 preview bytes 扣账。steering 不重置额度；只读 worker 返回有界执行材料，由 owner 按序 finalization、result Sync 和 native outputs 提交；exclusive 屏障前不得延迟前序 result durable。

#### Scenario: Do not replenish budget with steering
- **WHEN** 同轮用户追加输入在 outputs 安全点提交
- **THEN** 后续 sample 继续使用同一 turn 剩余额度，16/64 上限和权限不改变

#### Scenario: Stop admission when turn body budget is exhausted
- **WHEN** turn 除安全结果预留外已无正文额度
- **THEN** 不再创建新审批或准入 executor；accepted 调用仍执行并清理一次，未 accepted ready 获得 result_budget_exceeded 配对；当前 outputs 完成后以 tool_result_budget_exceeded 失败收口且不领取 steer

提问 exclusive 屏障 SHALL 仅约束调度；是否需要副作用审批必须独立判定。前序结果 durable 后才可准入提问，完整回答或跳过结果 durable 后才能准入后序调用；只有整组 matching outputs durable/finalize 后才开放 steering 和下一 sample。提问计入原有 16 samples/64 calls 上限；不新增执行循环或重置预算。

#### Scenario: Preserve a question barrier
- **WHEN** sample 按 Read、Question、Write、Question 排列
- **THEN** 两个问题逐个处理且不重叠，Write 仍需单独批准，所有结果和 outputs 保持原 index

#### Scenario: Keep a hook inside the exclusive barrier
- **WHEN** 调用组为 Read、Write、Read，Write 命中同步检查
- **THEN** 前序 Read result durable 后才可写 Hook plan；Write result durable 前后序 Read 不开始
- **THEN** Hook 阻断不会创建额外模型 tool call，普通 denied/error 不取消后序独立调用

#### Scenario: Never hook a parallel read
- **WHEN** 同一 sample 包含 Read、Glob、Grep、Skill 或 ReadArtifact
- **THEN** 它们保持原并发与来源规则，工具 Hook 计划和进程启动次数为零

#### Scenario: Hold the barrier after a successful result
- **WHEN** Read、Write、Read 依次 ready，Write 已保存 success 且同步 Post 仍运行
- **THEN** 后序 Read、native outputs 和 steering 均不开始，检查收口后仍按原 index 继续

#### Scenario: Preserve success after a failed check
- **WHEN** Write 成功后 Post 普通非零退出或输出无效
- **THEN** 只记录检查失败，原 result/status/code 不变且后序独立调用可继续

#### Scenario: Skip post processing for a declined operation
- **WHEN** 只规划同步 PostToolUse 成功分支的调用被普通审批拒绝或 executor 返回 conflict
- **THEN** 成功分支零进程，计划按 none 或未匹配的 failure 明确 skipped，再允许后序工具继续

#### Scenario: Finish a post phase without running its suffix
- **WHEN** 成功调用的同步前置检查已经消耗全部共用检查预算，已规划同步后置且没有其他必须运行的审批脚本
- **THEN** 后置零 started/finished，以 hook_execution_budget_exhausted 记录未启动后缀并关闭预算 ticket，原成功保留

#### Scenario: Publish only durable post details
- **WHEN** 同步 Post plan/started/finished/terminal 批次成功 Sync 并安装查询快照
- **THEN** 发布匹配 invocation/event/plan 和递增 detail_sequence 的进程内更新；失败 Sync 不发布，headless 校验后忽略且外部协议不扩张

#### Scenario: Count mixed matches before starting a tool
- **WHEN** 同组首个 Write 在 PreToolUse 下命中五条同步与四条异步声明，后项为独立 Read
- **THEN** Write 得到唯一 hook_match_limit 结果，该事件零派发，Write 零执行。Read 可继续，两个原生输出按原序提交

#### Scenario: Skip a group of excess observers without granting permission
- **WHEN** 同一 Exec 仅匹配九条异步 PreToolUse 声明
- **THEN** 不执行该组任何脚本。交互式宿主仍须逐次人审，headless 仍拒绝且不准备候选

#### Scenario: Allow background work past a completed barrier
- **WHEN** Write 的同步义务已全部结清，异步 Post 仍在运行，后序 Read 已就绪
- **THEN** Read 无须等待后台进程，整组完成后可提交原生输出。迟到反馈不得重开 Write 票据

#### Scenario: Preserve a sibling after a permission denial
- **WHEN** 已有合法 Patch 候选，真实 ask 上的同步 PermissionRequest 拒绝，后序仍有独立调用
- **THEN** Patch 在原 slot 同批保存拒绝与结果，零工具准入。结清适用的后置计划和预算后继续后序调用

同步 Stop 自动续轮 SHALL 先按真实阻断项检查独立续轮与下一普通 sample 余量，continued 决定只冻结最终反馈及交付义务；可选自动摘要只处理旧 committed 窗口。反馈单独或与真实用户纠正同批交付 Sync/finalize 后才可继续，首次请求前不再摘要新反馈。第 16 个 sample 的检查仍可通过；正常 model 阻断且没有下一 sample 时以 tool_loop_limit_exceeded 结束，无虚假 continued/claim/摘要。已累计 64 calls 本身不禁止剩余额度内的纯文本 sample；任何新 ready call 仍按原上限拒绝。

#### Scenario: Continue a checked answer without a fake tool
- **WHEN** 无 calls 答复命中正常 model 阻断且队列为 auto A、strict-next B、auto C
- **THEN** 原 turn 只领取 A，原子交付反馈与真实 A 后再采样；不制造工具 output，B/C 保持 FIFO，原调用/结果额度不重置

#### Scenario: Check the final allowed sample
- **WHEN** 第 16 个 sample 无 calls 且 Stop 检查通过或正常 model 阻断
- **THEN** 通过可完成；需要续轮则以 tool_loop_limit_exceeded 关闭，不保存 continued、不领取或摘要

#### Scenario: Preserve a text continuation after the call limit
- **WHEN** 64 个已配对 calls 后仍有 sample 余量和其他正常预算，Stop 请求续轮且后续 sample 只有文本
- **THEN** 文本采样可继续同 turn，但若出现新 ready call 则在调用准入前拒绝，不能重置 calls 上限

任务进度 SHALL 占据一个无需普通副作用批准的 exclusive slot。前序 results 成功 Sync 后才可准入 Task，Task 的唯一 result 确定 Sync 并关闭预算后才可准入后序工具；同一 sample 的多个 Task 按 call index 逐个完整替换，不能并行覆盖或合并。任务调用计入原有 16 samples/64 calls 及结果预算，不新增调度器、后台工作或额外循环；不运行工具 Hook、不产生 approval、候选文件或 sandbox 资源。只报告模型维护的清单状态不自动完成 turn，也不阻止模型在仍有 pending/in_progress 时返回普通最终答复。

#### Scenario: Order task updates as nonapproval exclusive barriers
- **WHEN** 同一 sample 按 Read、Task A、Write、Task B、Grep 排列
- **THEN** 每个 Task 等待前序 result durable 后逐个处理，B 成功保存后成为当前清单，Write 仍单独批准
- **THEN** Task 的批准、文件/进程/网络与工具 Hook 次数为零，所有结果/native outputs 保持原顺序

#### Scenario: Keep tasks within the existing turn limits
- **WHEN** 同轮多次更新任务并接受 steering
- **THEN** 任务调用仍累计到既有 16/64 及输出额度，不因清空列表或折叠界面重置预算或结束回合

Plan Mode 已准入的五项读取 SHALL 继续遵循既有只读批次、结果预算及输出配对规则。Question 和 Task SHALL 继续作为各自的 exclusive 屏障并保留既有交互、提交、取消与恢复边界。Stop 与 PreCompact SHALL 按各自的用户配置、信任、只读工作区和禁网沙箱执行。它们独立于模型工具目录，使用原有续轮或压缩边界，不改变回合捕获的模式。

#### Scenario: Order reads around planning questions and task updates
- **WHEN** Plan Mode 的合法采样按 Read、Question、Task、Grep 排列
- **THEN** Question 与 Task 分别作为 exclusive 屏障，调用结果及配对原生输出保持原顺序，既有任务与提问行为不改变当前模式

#### Scenario: Preserve the exclusive barrier around a service
- **WHEN** 一个 sample 依次含 Read、MCP、Glob，服务提示只读且用户拒绝 MCP
- **THEN** 先结清 Read 再询问，拒绝和结果同批提交，随后可以执行 Glob。无工具 Hook 或 RPC，三个配对输出保持原序

### Requirement: Foreground delegation occupies an exclusive tool position

`agent.run` SHALL 按 tool/foreground-subagent 暴露为可执行能力。普通父采样允许，无需普通副作用批准，不触发 mutation 工具检查。仅接受当前实际声明的调用。一项或连续两项委派对其他工具形成独占屏障。前序调用、结果预算、同步检查和需要等待的后台命令必须先结清。由当前尚未处理的位置起，只允许同一父采样的两个紧邻 Agent 在名额、推理和两种额度均允许时并行。符合条件时两项必须独立推进，其他情形先处理当前单项再判断下一位置。每一批按调用顺序确认 started，完成准入阶段后才能派发。若父取消且无致命故障，当前批次按序结算所选区间内的真实结论及未接收取消，外层只补该区间之后的未执行位置。致命封锁时不补写后缀。批内结果按调用顺序逐项提交已就绪的连续前缀，两项结果及清理和预算全部结清后才可准入后续调用。等待命令与申请普通审批分别判断，离线核验须拒绝仍存在未结算后台命令时的 Agent started。后续独立工具不因普通委派失败而取消。

#### Scenario: Enforce declaration at the batch boundary
- **WHEN** Plan 或子采样发出 Agent、run_agent 或其他未声明能力，且与合法 Read 混合
- **THEN** 整批按未声明工具处理，无准备、批准、执行、子创建或观察副作用。禁止回退到完整父目录

#### Scenario: Respect foreground order
- **WHEN** 同组依次为 Read、Agent、Grep，且先前的后台命令尚未结算
- **THEN** 允许前序 Read 按既有规则执行。Agent 在前序结果提交且命令收口后才保留资源，Grep 等到本位置确定提交和预算结清后才执行

#### Scenario: Keep distinct child reads
- **WHEN** 子模型请求四项允许的读取工具
- **THEN** 使用各自原始定义与相对顺序及同一严格解码规则。内部读批可并发，输出仍按原调用顺序配对。没有动态后缀、Skill、提问、任务或写执行入口

#### Scenario: Interrupt a pending command barrier
- **WHEN** Agent 仍在等待原后台命令结算时用户取消父回合
- **THEN** 不占用子名额，不写 Agent started，不创建子任务。保留已确认的命令回执及其独立收尾，按原序配对取消结果

#### Scenario: Protect a confirmed admission when notification fails
- **WHEN** 父 Agent started 已确认，随后宿主启动投影失败
- **THEN** 已接收的位置仅进行一次取消派发与清理，禁止实际打开子资源、执行后项或补写未确认后缀。重开只从持久前缀处理

#### Scenario: Execute a pair behind the same barrier
- **WHEN** 前一条后台命令尚未结算，本次采样产生 Read、Explore、Review、Write，满足双项预算
- **THEN** Read 可照常执行。两项委派均等待命令和 Read 结清。第一项的模型请求被阻塞时第二项仍能到达服务。第二项先结束也不得提前提交其父结果或开始 Write 的检查与审批

#### Scenario: Finish a pair before taking more work
- **WHEN** 连续四项委派均符合并行条件，第一项已完成而第二项仍在运行
- **THEN** 可见已确认的第一项，第三项和第四项仍等待。第二项结清后才处理下一对。不在采样间、相隔其他工具的委派间或不同批次间重排调用

#### Scenario: Preserve native output pairing
- **WHEN** Messages 或 Responses 中后一项先完成，前一项最终为普通失败
- **THEN** 两个结果都按父调用索引提交一次，各自匹配原 tool_use_id 或 call_id。整组只提交一批原生 outputs。先前的推理、签名、加密内容和消息阶段保持原序，正常执行时待配对完成才允许同轮追加或父续写

#### Scenario: Settle only the unowned suffix after interruption
- **WHEN** 同组为 A、B、C、Write，前两项已同时准入，B 成功并完成清理，A 未结束时父中断
- **THEN** 本批等待 A 并按 A、B 原序交付，保留 B 的成功，外层只为 C 和 Write 补取消。不得重算 B、开启第三项、准备写入、申请审批或再次请求模型

#### Scenario: Reconsider the next position after an unaccepted start
- **WHEN** 两项已保留，首项在 started 接收前到期但父仍可执行，或仅第二项在接收前到期
- **THEN** 前者归还两份未接收保留，当前批次只结算首项，再从下一位置重新判断。后者仅派发首项，按原序结算第二项的未准入取消。不接收的名额都不计入累计次数
