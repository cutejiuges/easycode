## MODIFIED Requirements

### Requirement: Tool turns use a bounded ordered multi-sample loop

一个用户turn SHALL支持最多16个Provider samples和累计最多64个tool calls。completed sample 不含 tool calls 时 SHALL 在 Stop 或最终提交前按 extension/async-hooks 判断本轮唯一一次异步上下文续轮机会。仅在已有合格上下文且预算和预检均允许时同批提交 sample、usage 与异步上下文并继续，不领取 steering、不占用 Stop 续轮额度。其余情况按原完成边界处理，无同步 Stop 时沿原路径结束，有同步 Stop 时先保存 sample/usage/plan，检查通过才完成，正常授权阻断则按 Stop 契约继续同 turn。含 calls 时，Scheduler SHALL按call index把连续`parallel_read`调用组成最大8并发的批次，并把每个`exclusive` Patch、Write、Exec、Question 或 Task 作为前后屏障。Runtime SHALL在到达每个调用或批次时完成其policy；Patch候选准备和所需approval只能在其前序批次结果durable后发生，matching decision收口后才可越过该屏障。结果收集到固定call slot并按call index durable提交全部results和匹配Provider-native outputs，outputs durable后才可开始下一sample。

当前Read、Glob、Grep、ReadArtifact、Skill属于`parallel_read`，Patch、Write、Exec、Question 与 Task 属于 `exclusive`。单个调用的普通执行错误、拒绝、冲突或无匹配结果不得取消independent sibling；`abort`、turn取消或poisoned状态按取消契约收口。同组工具完成顺序、approval 响应时间和实际执行时间不得改变工具事实的相对顺序、Provider output 顺序、preview bytes 或同一已提交历史对应的后续请求。超过sample/call上限 SHALL以稳定英文`tool_loop_limit_exceeded`失败，并且已经durable的sample、approval、ledger和outputs不得被删除或改写。

本条的 exclusive 屏障和串行审批语义 SHALL 同样适用于 Write；不能将非 Patch 调用默认视作 parallel_read。

Patch、Write、Exec SHALL 在前序批次结果已提交且预算已结清后，按同一操作快照匹配工具 Hook。单个事件的同步与异步匹配合计最多 8 项，超出时不得截取前八项执行。包含同步控制项的超限组以 hook_match_limit 阻断本次调用。全部异步的超限组跳过并报告安全诊断，交互式调用仍按原权限流程处理。headless 继续按 tool/approval 在候选前拒绝匹配的 mutation，不因跳过后台派发而放行。单次同步门禁拒绝、普通检查错误或超限只影响原 call slot，后序独立调用仍按原序处理。取消、abort、无法确认清理或持久化、已 poisoned 等致命状态按现有规则停止后续准入。只读调用、Question 和 Task 不触发工具 Hook。无匹配时保留该回合模式的目录、调度与 facade 契约。

同一 exclusive 屏障内 SHALL 先冻结匹配的同步 PreToolUse 计划并依序完成门禁，随后冻结同步后置计划及审查信任，再按最终有效输入准备候选和判定权限。只有真实 ask 才运行 PermissionRequest，同步裁决完成后仅在仍需人审时发布普通审批。所有同步检查的计划、信任、执行和结果都不得越过前序结果或与后序工具重叠。同步 Pre、PermissionRequest 与实际选中的同步后置分支共用原调用 30 秒检查执行额度。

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

自动追加安全点 SHALL 在整组 results 与匹配 native outputs 均 durable/finalize 后，或无 calls sample 的 Stop continued 冻结决定已闭合且下一 sample 仍有余量后开放。只有前者要求工具 outputs，不为后者伪造调用或结果。两种安全点均由原唯一输入 owner 尝试领取一次队首连续 auto，允许空前缀，保持 strict-next 屏障；取消、poison、无采样余量或已选择结束 turn 的最终决定后不得领取。输入提交不占用 sample、不重置 16/64 上限及工具结果预算，不改变工具执行权限与 pairing。Stop 通过或终止拒绝后未续轮的队列仍等待后续 turn；无 calls sample/plan 已保存本身不表示已选择成功终态。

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

### Requirement: Execution ledger provides at-most-once automatic execution

自动允许调用的正常路径 SHALL 遵循`ready_durable -> execution_started_durable -> result_durable`；需要审批的调用 SHALL 遵循`ready_durable -> approval_decided_durable -> execution_started_durable -> result_durable`。进入审批的拒绝路径 SHALL 为`ready_durable -> [approval_decided(deny), result(denied)]_durable`且不得出现目标工具 started。同步 Pre 门禁拒绝或候选前匹配超限按原调用写入未执行结果，不伪造普通审批。Runtime SHALL在启动任何工具 worker 前按调度顺序为每个仍可执行调用单独append/Sync`tool_execution_started`；该append被接受的成功点是该调用的执行接收线性化点。在它之前观察到取消的调用 SHALL被分类为cancelled且不得进入executor；在它之后Runtime MUST恰好调用一次匹配executor，即使turn context已取消。

每个exclusive Patch的started只能在其前序结果durable且matching allow fact写入后出现。Runtime SHALL按调度批次执行已started调用并在固定slot收集结果；到达denied/cancelled调用时，该终态也占据原call slot，最终result facts按call index写入。若某次approval、result或started append确定失败，该调用及后续调用不得执行；更早已accepted的调用仍 MUST恰好执行一次。无法确认approval、result或started是否durable的失败 MUST poison Session；恢复阶段不得猜测、重新询问或自动执行。

同一invocation ID MUST NOT自动执行两次。恢复阶段 MUST NOT执行任何invocation：patch ready且没有approval的调用关闭为`cancelled/session_interrupted_before_approval`；已有allow但没有started的调用关闭为`cancelled/session_interrupted_before_execution`；started但没有result的调用关闭为`outcome_uncertain`。Read、Glob、Grep与Patch均不声明可恢复重试例外。

Write SHALL 与 Patch 使用相同的审批 ledger、accepted started、至多一次执行与三种崩溃补偿边界。恢复不得扫描目录、查询文件存在性、清理暂存项或自动重试 Write。

本条中的 execution started SHALL 专指目标工具。同步 PreToolUse 使用独立 plan/started/finished/gate 事实，完整 gate continue 后才允许准备候选、普通 approval 或工具 started。同步后置检查使用独立计划、运行与终态。同步 PermissionRequest 的实际运行使用 hook_run_started/finished，在普通审批前收口。受托一次批准仍须同一最终候选的独立 approval fact，Exec 只接受用户逐次批准。各项 started 均有独立的 writer 接收及 Sync 边界，接收前取消零对应 runner 调用，接收后等待确定提交，只有成功 Sync 才恰好调用一次对应 runner 并传入当前 context。

恢复 SHALL 先按 session/resume 的冻结证据关闭未完成的 Hook 子状态，禁止重新匹配或执行检查。同步 Pre started 缺少 finished 时记录检查不确定，尚未执行的工具获得 cancelled/hook_outcome_uncertain。未闭合的同步后置检查保留原真实结果。PermissionRequest 或异步观察的运行事实不得冒充普通审批、工具 started 或 result。未完成的独立运行仅补记未知，目标工具仍按其真实事实恢复。正常运行中无法确认 Hook cleanup 或 runner 返回错配结果时 MUST poison Runtime，停止后续副作用并保留唯一清理 owner。

已有 durable tool result 的重复消费 MUST 直接复用冻结结果，不得再次请求信任、派发同步或异步 Hook、重分配预算或执行工具。门禁失败的安全摘要进入原有结果预算且最多 1 KiB。预算已不足时不得先运行门禁再丢弃结果。同步授权上下文另按 tool/result-budget 的固定预留交付，异步交付不得改变调用账本。

#### Scenario: Replay a completed invocation
- **WHEN** Runtime再次遇到已有durable result的invocation ID
- **THEN** 系统复用已保存结果且executor调用次数不增加

#### Scenario: Cancel before execution admission
- **WHEN** ready或allow fact durable后turn context在某调用started admission前取消
- **THEN** 该调用获得原call slot的cancelled result且executor调用次数为零

#### Scenario: Recover before approval
- **WHEN** 进程在patch ready fact durable后、approval decision前退出
- **THEN** resume使用相同invocation ID追加`session_interrupted_before_approval`结果且不请求用户或调用executor

#### Scenario: Recover before execution starts
- **WHEN** 进程在allow fact durable后、execution started前退出
- **THEN** resume追加`session_interrupted_before_execution`结果且executor调用次数为零

#### Scenario: Cancellation races with executor admission
- **WHEN** ready已durable且turn context与started admission竞态
- **THEN** admission未接受则记录cancelled且不调用executor；admission已接受则恰好调用一次executor

#### Scenario: Cancellation follows accepted admission
- **WHEN** 某调用的started append已被接受后turn context取消
- **THEN** Runtime恰好调用一次匹配executor并传入已取消context
- **THEN** sibling的result最终仍按原call index durable

#### Scenario: Fail during ordered admission
- **WHEN** call 0的started已确定durable，而call 1的started append确定失败
- **THEN** call 0仍恰好执行一次，call 1及其后calls不执行
- **THEN** Session以失败或poisoned状态阻止新的Provider副作用

#### Scenario: Recover an uncertain invocation
- **WHEN** journal包含execution started但没有对应result
- **THEN** resume不调用任一executor，并把invocation收口为`outcome_uncertain`

#### Scenario: Do not replay a published Write after a crash
- **WHEN** Write 已 started 且可能已发布文件，但 result 缺失
- **THEN** 恢复补偿 outcome_uncertain，文件和目录 executor 调用次数均为零

#### Scenario: Cancel before hook admission
- **WHEN** 同步 PreToolUse plan 已 durable，但 Hook started 尚未被 writer 接收时取消
- **THEN** 对应 Hook runner 与目标工具 executor 调用次数为零，门禁与原 call slot 被取消收口

#### Scenario: Cancel after accepted hook admission
- **WHEN** 同步 PreToolUse started append 已接收后 context 取消，且最终 Sync 成功
- **THEN** Hook runner 恰好接收一次已取消 context，返回确定取消或清理结果；不要求强行创建 OS 进程
- **THEN** 目标工具不 started，清理完成前 owner 和 lease 不释放

#### Scenario: Reuse a hook-denied invocation
- **WHEN** 同一 invocation 已有 durable Hook 阻断 result，被重复消费
- **THEN** result bytes 与 code 不变，信任请求、Hook 和工具调用次数均不增加

#### Scenario: Recover an uncertain hook without inventing a tool start
- **WHEN** 只有同步 PreToolUse started，没有 Hook finished、tool approval 或 tool started
- **THEN** 本地补偿 Hook 不确定与工具 cancelled/hook_outcome_uncertain，零重跑，旧 turn 失败关闭

#### Scenario: Reconcile a pending approval check without executing the tool
- **WHEN** PermissionRequest 的 hook_run_started 已保存，但没有 finished、普通审批或工具 started
- **THEN** 仅补偿检查结果未知，按未审批收口目标调用，零脚本或工具重跑，不恢复委托

#### Scenario: Stop admitting effects after uncertain cleanup
- **WHEN** 后台进程清理不能确认且后序工具尚未接纳
- **THEN** Runtime 进入 poisoned 状态，保留已接纳资源的唯一清理责任，不再准入后序工具或新 Provider 请求

任务进度正常路径 SHALL 为 ready_durable -> execution_started_durable -> result_durable，不要求或允许普通 approval。started 的执行接纳只允许计算候选结果，不代表清单已生效。成功 result 请求在 writer 接收前取消时 MUST 不安装新清单，并按原 slot 保存有界取消结果；writer 接收后必须等待确定提交结果，成功 Sync 才应用完整更新，不能因随后取消把已提交结果改为失败或应用两次。未知 durability MUST poison，不能发布可用新状态。错误、取消、预算拒绝与 outcome_uncertain 都不含 applied state。

恢复 Task ready 无 started 时 SHALL 补 cancelled/session_interrupted_before_execution；started 无 result 时 SHALL 保守补 outcome_uncertain；二者都不得推测候选已经生效。唯一成功 result 已 durable 时 SHALL 仅投影它的完整规范更新，不再调用执行器，不因缺少 native outputs 回退列表，也不重复更新来源。

#### Scenario: Cancel a task result before writer acceptance
- **WHEN** Task 候选计算完成但成功 result 尚未被 writer 接收便取消
- **THEN** 新清单不生效，原 call 获得配对取消结果，旧列表及来源不变

#### Scenario: Confirm an accepted task result despite late cancellation
- **WHEN** 成功 Task result 已接收，随后取消到达且 Sync 成功
- **THEN** 完整列表恰好一次生效，返回确定成功事实，不伪造回滚或第二个 result

#### Scenario: Recover an admitted task without its result
- **WHEN** Task started 已保存但没有 result，候选是否曾在旧进程计算未知
- **THEN** 本地补 outcome_uncertain、保留此前成功清单，执行器与外部调用次数为零

### Requirement: Every durable call receives a durable Provider output

每个durable tool call最终 MUST具有一个确定result状态和一个匹配原Provider call ID及call kind的Provider-native output。成功、拒绝、验证/执行错误、冲突、取消和`outcome_uncertain` SHALL使用typed result status与稳定安全的英文code；Provider-specific codec SHALL将按call index冻结的模型preview编码为合法原生function、custom或Anthropic output。

result fact MUST 在 next sample 前 durable，保存原结果完整有界 preview bytes、适用的同步 Pre 独立段及 capability 对应的非敏感 typed metadata，不得保存或分派 result codec revision。原生 output 按原结果、合格 Pre 段和已选同步后置反馈的顺序组成，迟到的异步反馈不能写回该 output。resume MUST 从这些冻结事实重建 output，不得重新执行工具、读取/搜索文件、应用patch、生成diff或按新预算重算。若results已durable而output commit尚未durable，恢复 SHALL从已保存的完整call group按call index生成output commit；若output commit已durable，则不得重复追加。补偿完成后resume MUST以一个`turn_failed`结束旧turn，且不得自动继续Provider sample。

Write SHALL 复用以上 result/output 冻结语义。完整 Write 参数由 ready/native 调用保存，原结果保留紧凑摘要，适用的改写说明与 Pre 段遵循各自来源及预算。Read observation 不进入 result、原生 output 或恢复逻辑。

#### Scenario: Resume between results and output commit
- **WHEN** 一个异构调用组的全部results已durable但进程在Provider-native output commit前退出
- **THEN** resume使用逐字节相同的有序preview完成一个output commit，且不再次访问workspace

#### Scenario: Resume between result and output commit
- **WHEN** 单个Read或Patch result已durable但进程在Provider-native output commit前退出
- **THEN** resume使用完全相同的preview bytes和wire kind完成output commit，且不再次访问workspace

#### Scenario: Restore ordered synchronous context once
- **WHEN** 原结果、同步 Pre 段和所选 Post 反馈已保存，原生 outputs 尚未提交，另有已结束但未交付的异步检查
- **THEN** 仅用冻结工具内容按序补齐原 call 的一个 output，异步正文不拼回旧结果，恢复不重跑、不重复计费

#### Scenario: Pair a patch conflict
- **WHEN** Patch executor返回`patch_conflict`
- **THEN** Provider history得到与原call ID和custom/function kind匹配的错误output，并允许下一sample决定如何响应

#### Scenario: Pair an execution error
- **WHEN** Grep executor返回安全的typed error result
- **THEN** Provider history得到与原call ID匹配的错误output，并允许下一sample决定如何响应

#### Scenario: Cancel a committed call group
- **WHEN** turn在ready calls durable后被取消
- **THEN** 每个尚无结果的call按原index获得拒绝、取消或不确定补偿output，随后turn只产生一个失败终态

#### Scenario: Cancel a committed call
- **WHEN** turn在单个ready call durable后被取消
- **THEN** 该call获得取消或不确定补偿output，随后turn只产生一个失败终态

#### Scenario: Recover Write outputs byte for byte
- **WHEN** 有序 Write results 已 durable 而 native output 未提交
- **THEN** 恢复仅从冻结结果补齐 function/tool_result outputs，preview bytes 和原生调用顺序与不中断路径完全一致

Exec artifact 状态/引用与 ReadArtifact 页结果 SHALL 随 preview 一次冻结。恢复补偿 MUST NOT 打开 artifact、重新校验文件或按新范围重读；文件丢失不改变已提交输出。

#### Scenario: Recover artifact outputs byte for byte
- **WHEN** Exec 与 ReadArtifact results 已 durable，native output 未提交且文件已删除
- **THEN** 恢复得到与不中断路径相同的 preview、native item 顺序、canonical request 与 fingerprint，不执行 artifact I/O

预算不足、保存失败及恢复补偿 SHALL 同样获得有界 typed result 与匹配 output；预算元数据与最终 preview/保存决定在 result Sync 前冻结。已有 results 恢复时不重新分配预算或访问保存对象，补偿只为缺失 result 使用当前安全有界策略。已实现工具与 search_result 均遵守上述规则。

#### Scenario: Recover a reduced search result
- **WHEN** 搜索缩短结果与保存引用已 durable 而 native output 未提交，保存文件随后丢失
- **THEN** 恢复只使用冻结 bytes，canonical request、native item 顺序与 fingerprint 与不中断路径等价

Task success SHALL 使用最多 1 KiB 的固定格式英文计数确认 preview，并在 typed metadata 中完整保存规范更新与必要来源关联；模型调用本身已保存完整参数，preview 无需重复回显整份清单。完整更新不得被 preview 裁剪替代，失败结果不得伪含 applied state。只有 status=success/code=ok 且完整 metadata 与调用一致的 durable result 能成为当前清单来源；完成数只是模型报告，不证明工作已验证或获得授权。

#### Scenario: Rebuild a task output without re-rendering its list
- **WHEN** 任务成功 result 已 durable 而对应 native outputs 缺失
- **THEN** 恢复保留已保存规范列表并仅使用原冻结英文确认 preview 编码配对 output，canonical request 和 fingerprint 与同一事实不中断路径相等
- **THEN** 不重新执行更新、不按当前 UI 或预算重渲染确认文本

#### Scenario: Preserve task metadata independently of the compact confirmation
- **WHEN** 完整合法任务更新包含多项长文本，而成功 preview 只报告计数
- **THEN** Session 恢复仍逐字保留完整清单、顺序、activeForm 与说明，不能把计数 preview 当成唯一任务数据


原生恢复、恢复补齐输出和离线历史正文读取 SHALL 复用相同已验证 TaskInput/任务结果 evidence，确认完整规范更新与原 native 调用相等。只读读者不得从固定计数 preview、调用名或自然语言摘要独立猜测已应用清单，也不能重新规范化文字或放宽来源 profile 约束；只有成功完整结果才能显示为已应用更新。

#### Scenario: Share task evidence with the offline history reader
- **WHEN** 同一固定 Session 分别用于正常恢复、补齐缺失 native output 与离线读取任务详情
- **THEN** 三者使用相同原调用/profile/result 关联并保留完整规范内容；篡改 ready/result 或原生参数时三者均拒绝，不能一个读者显示伪造成功而另一个拒绝

### Requirement: Command execution is an exclusive durable invocation

`process.exec` SHALL作为`exclusive`屏障参与既有有序多sample循环。Runtime MUST等待前序parallel-read批次及其results durable后才准备命令候选和请求approval；用户对最终候选的单次 allow fact 与 execution started 依次 durable 后才可启动目标进程。命令 result、适用的同步后置终态与预算结清后才可准入后续调用或提交 Provider-native output。命令执行不得与 Patch/Write、另一 Exec 或任意后序工具调用重叠。独立异步观察不持有 Exec 屏障，也不得成为启动依据。

恢复 SHALL NOT重新批准或执行命令：ready且没有approval的Exec关闭为`cancelled/session_interrupted_before_approval`；allow fact后没有started的Exec关闭为`cancelled/session_interrupted_before_execution`；started而没有result的Exec关闭为`outcome_uncertain`。每种补偿 MUST占据原call slot并产生匹配Provider output。

#### Scenario: Enforce an Exec barrier
- **WHEN** 一个Exec位于两个只读批次之间
- **THEN** Runtime等待前序结果durable，取得人审批准并独占执行 Exec，再等待其 result durable 和同步义务结清后准入后序批次

#### Scenario: Recover an accepted command without a result
- **WHEN** journal包含Exec execution started但没有result
- **THEN** resume不创建进程、不请求批准并以`outcome_uncertain`补偿原call slot
