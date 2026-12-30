## MODIFIED Requirements

### Requirement: Replay validation enforces record state transitions

Loader 完成字节、envelope 和 batch 校验后，ReplayPlanner SHALL 在创建 Provider Conversation 前对全部当前 typed records 执行语义回放。首个 batch MUST 恰好属于以下三种起点之一。根日志以 `session_meta` 和 root `thread_meta` 同批起步，摘要分支用独立 `thread_summary_forked` 起步，私有子日志用独立 `subagent_created` 起步。三者互斥且不可再现。第一种由根起步，后两种直接建立各自受限的非根线程。私有子日志禁止换段，必须符合本规格的子线程状态约束。同一已验证线程段最多有一个活动 turn。其后仅原生继承标记 `thread_forked` 可以换段，且仅可置于已有提交用户输入、所有 turn、工具调用与原生 outputs、Stop、Compaction、分支摘要生成、PostCompact、SessionStart、独立 Hook、后台命令及后台委派结算生命周期均已闭合的边界，且标记 MUST NOT 关闭、补偿或重新开始此前操作。只有最终线程段的合法活动尾部可生成恢复计划。

文本 turn SHALL 在 turn_started 后完成适用的压缩和 SessionStart 检查及 initial 输入 batch，之后才允许普通 sample；仅拟完成且未接纳异步续轮的无 calls sample 进入原完成路径，无同步 Stop 且来源合法时才可通过 [provider_native_commit(sample), sample_usage, turn_completed] 完成，有同步 Stop 或来源不可判定时必须先按独立完成检查 grammar 保存 sample/usage/plan 再收口。已接纳的异步额外采样独立使用本规格的续轮批次。单个 turn_failed 可在输入提交前或后收口，保留此前全部已提交事实。Tool Loop 中，一个含 calls 的 sample batch MUST 严格为 `[provider_native_commit, sample_usage, tool_call_ready...]`，ready records 的 sample/call index 连续且 identity 唯一。ReplayPlanner SHALL 按 capability 验证每个 call slot：自动允许的读取正常为 `ready -> execution_started -> result`；Patch 可为 `ready -> approval_decided(allow*) -> execution_started -> result`、`ready -> [approval_decided(deny), result(denied)]`，或在候选准备失败/取消时从 ready 直接进入匹配的 error/cancelled result。`abort` SHALL 使当前及尚未完成 slots 按取消契约收口。approval identity、candidate fingerprint、outcome 和 decision source MUST 与同一 invocation 一致，且每个 Patch 至多一个 approval fact。

调度 records SHALL 符合连续 `parallel_read` batch 与 `exclusive` 屏障：一个 read batch 的 starts 按 call index先于该 batch 的 results，Patch 的 started/result 位于前后 batch 之间；全部 result records仍按原 call index单调提交。全部 results 存在后，恰好一个按 call index与原 wire kind 配对的 tool-output `provider_native_commit` 关闭该 call group，之后才可出现本采样点的可选异步上下文及适用 steering 输入、符合条件的独立 subagent_result_context、下一 sample 或 turn failure。

ReplayPlanner MUST 拒绝孤立/重复 approval、result 或 started、allow 后缺失 candidate fingerprint、deny 后出现 started、started 早于必需 allow、started/result index 非法、越过 exclusive 屏障、ready 后直接开始下一 sample、outputs 数量/wire kind/call identity 不匹配、sample usage 缺失/重复、tool-output commit 携带 usage、terminal 后继续该 turn 的业务记录或新 turn 覆盖活动 turn。已配对交接的独立结算按原来源定位，不重新开启该 turn。只有 journal 末尾已承诺的活动状态可作为显式 reconciliation 计划返回；它不是可由 Loader 截断的文件损坏。

本条中 Patch 的 approval/started/result、exclusive 屏障和恢复规则 SHALL 同样适用于 Write。Write 准备失败可从 ready 进入 error/conflict/cancelled，但 success 或 outcome_uncertain 必须具有合法 started；write_no_changes 为 error。Write input/result 联合与 operation 的已知/未知状态必须严格验证，恢复不通过文件系统补齐。

对于有 PreToolUse Hook plan 的 call slot，ReplayPlanner SHALL 先验证独立 Hook 前缀：每调用至多一个 plan/decision，ordinal 连续且匹配计划，每项至多一个 started/finished，前项 continue 才可启动下一项。全计划成功完成才允许 gate continue；trust 拒绝可在未 started 的下一项处短路。任一 Hook 阻断、error 或 cancelled 只结束该 call slot；cleanup 不确定另行记录，目标工具不得出现 started。普通 approval/候选执行事实不得先于 gate continue，后序 call 不得越过当前 exclusive result。

计划和每项 started SHALL 单独 batch；中间成功 finished 单独 batch；最后成功 finished 与 gate continue MUST 同批；executed 阻断/错误/取消的 finished、gate decision 和冻结 tool result MUST 同批，trust 拒绝则 gate decision/result 同批，不伪造执行记录。正常 gate 终止状态与 result code/status MUST 一致。恢复补偿 Hook 不确定时，finished(origin=recovery, cleanup_confirmed=false, exit unknown)、gate outcome_uncertain 与工具 cancelled/hook_outcome_uncertain MUST 同批。完整 committed 记录违反上述组合为 corruption，不得当成合法活动尾部。

正常路径 started 后 cleanup 不确定或 runner 结果错配 MUST 记录 gate outcome_uncertain、工具 cancelled/hook_outcome_uncertain，并停止后续工具；健康 journal 按 call index 完成剩余取消配对，owner 未真正清理完成前不能释放 lease。缺失 finished 的合法末尾 SHALL 投影为独立 Hook recovery 状态，不得退化为普通 ready-before-approval 或目标工具 started。


存在 tool_post_hook_planned 时，call slot 的真实 result 与 Post 状态 SHALL 分别验证。前述每调用一个 gate/decision 及其执行前批次限制仅指 Pre；后置 plan/terminal 独立且至多一次。同步 Post 仅在同调用 tool_execution_started 与所选事件对应的真实 result 均已 Sync 后才可 started，success 选择 PostToolUse，确定 error/conflict 选择 PostToolUseFailure；后序 call admission 和 outputs MUST 等待 Post terminal，不以 result 存在推断检查完成。后置 finished 只能携带已授权且符合预算的冻结反馈；普通后置 error 允许下一 ordinal 开始，不适用 Pre 的 continue-only 前缀规则；无对应准入及确定结果、事件/ordinal 错配、缺少必要证据或后置 terminal 后再执行均作为 corruption。

#### Scenario: Build a valid approved patch replay plan
- **WHEN** journal 包含 Patch ready、matching allow、started、result、custom或tool-result output与最终 sample completion
- **THEN** ReplayPlanner 保留每个状态、candidate fingerprint、原生 wire kind和严格顺序

#### Scenario: Build a valid parallel tool replay plan
- **WHEN** journal包含异构只读batch、exclusive Patch、按index的results、tool outputs和最终sample completion
- **THEN** ReplayPlanner按seq返回native commits、sample usages、每个ledger状态和completed turn

#### Scenario: Build a valid text replay plan
- **WHEN** journal包含metadata、一个失败文本turn和一个完整文本turn
- **THEN** ReplayPlanner产生当前schema定义的native commits、usage与terminal投影

#### Scenario: Build a valid tool replay plan
- **WHEN** journal包含合法call sample、有序approval/ledger、tool outputs和最终sample completion
- **THEN** ReplayPlanner按seq返回当前native commits、sample usages、ledger状态和completed turn

#### Scenario: Build a valid denied patch replay plan
- **WHEN** journal 包含 Patch ready以及同 batch 的deny decision与denied result，且没有started
- **THEN** ReplayPlanner接受该终态并要求最终output匹配原Provider call kind和ID

#### Scenario: Reject execution without approval
- **WHEN** Patch ready后直接出现execution-started或allow fact的candidate fingerprint不匹配
- **THEN** resume以稳定Session corruption错误失败且不创建Conversation或调用executor

#### Scenario: Reject a checksum-valid illegal transition
- **WHEN** JSON、seq、batch和checksum合法但approval、usage、ledger顺序、call index或terminal placement非法
- **THEN** resume以稳定Session corruption错误失败且不创建Conversation或调用executor

#### Scenario: Enforce an exclusive scheduling barrier
- **WHEN** call group按Read、Patch、Read排列但后一个Read在Patch result前started
- **THEN** ReplayPlanner拒绝该journal而不调用任何工具

#### Scenario: Report an approval-interrupted tail
- **WHEN** journal在Patch ready后结束且没有approval fact
- **THEN** ReplayPlanner返回`session_interrupted_before_approval` reconciliation状态而不重新询问

#### Scenario: Report a committed interrupted tail
- **WHEN** 文本journal以完整committed`turn_started`结束且没有后续事实
- **THEN** ReplayPlanner保留该record并返回interrupted-tail状态而不截断

#### Scenario: Report a reconcilable ready tail
- **WHEN** journal在合法ready batch后结束且调用没有started或Patch没有approval
- **THEN** ReplayPlanner保留committed records并按capability与call index返回对应本地取消补偿状态

#### Scenario: Report an approved but unstarted tail
- **WHEN** journal包含Patch allow fact但没有execution-started
- **THEN** ReplayPlanner返回`session_interrupted_before_execution` reconciliation状态而不执行Patch

#### Scenario: Report an uncertain execution tail
- **WHEN** journal包含合法execution-started但缺少对应result
- **THEN** ReplayPlanner返回必须补偿的outcome-uncertain状态且不得自动重试

#### Scenario: Accept cancellation before executor start
- **WHEN** journal包含ready后直接追加的matching cancelled result
- **THEN** ReplayPlanner接受该终态，并拒绝同一invocation后续出现started、approval或第二个result

#### Scenario: Reject non-cancelled result before executor start
- **WHEN** journal包含ready后直接追加的success或outcome-uncertain result，且不是合法候选准备error、Write准备conflict或approval deny路径
- **THEN** ReplayPlanner以稳定Session corruption错误失败

#### Scenario: Reject completion-order persistence
- **WHEN** worker实际以call 2、call 0、call 1完成且journal也按该完成顺序写入results
- **THEN** ReplayPlanner以稳定Session corruption错误拒绝该journal

#### Scenario: Reject Write execution without approval
- **WHEN** Write ready 后直接出现 started 或 success，缺少 matching allow
- **THEN** replay 失败关闭且不修改 journal/workspace

#### Scenario: Accept a pre-approval Write conflict
- **WHEN** Write 在准备时发现完整读取证据与当前文件不匹配
- **THEN** ready 后的 conflict result 合法且不存在 started，后续配对 output 仍必须出现

普通 initial/工具 steering 的输入 pair SHALL 严格为 [turn_inputs_committed, provider_native_commit(user_inputs)]。应用 startup/resume 上下文时，该 initial pair MUST 紧跟同批的 session_start_hook_closed(applied)。没有异步交付时仍使用原 pair 或带 applied 的三记录批次。有异步交付时只允许本规格列明的同批前置增量。Stop 的真实追加输入仅可作为其三记录交付 batch 内紧邻的同一 steering pair。initial/target=0 只能在 start 后首 sample 前出现一次；steering/target=n 只能在 sample n-1 完整工具 outputs 闭合后，或匹配 Stop continued 冻结决定的受控交付中、sample n 前出现至多一次。sample 索引从 0 连续递增，输入提交不增加 sample 计数。同一 InputID 不得重复提交；回放必须给 native restore 提供真实 turn、期望角色和关联，不得按 batch 长度猜测 opaque kind。

#### Scenario: Reject illegal input placement
- **WHEN** checksum 正确但输入在未闭合工具组内、terminal 后、重复 target 或 initial 缺失时出现
- **THEN** 回放在 Provider 恢复和副作用前失败，不截断合法 committed bytes

#### Scenario: Preserve an input-only interrupted tail
- **WHEN** journal 在完整 initial 或 steering 输入 batch 后中断
- **THEN** 回放保留输入及关联，并返回本地 lifecycle reconciliation，不请求模型或执行工具

普通 turn grammar 保持以上规则；手动压缩是与 turn 互斥的独立生命周期。compaction_started 必须为单记录 batch，绑定当前来源 revisions/前驱/digest 和 scope。manual 仅在 idle 开始；auto 仅在关联 turn 的首次输入提交前、完整工具 outputs 已提交，或 Stop continued 冻结决定已保存、native 交付缺失且 prepared 候选已 discard、下一 sample 尚未开始时允许，target sample_index 必须精确匹配。同一 sample 最多一次 auto started，未闭合调用、已保存当前 sample 输入、已交付目标 sample 异步上下文或委派结论、重复自动摘要必须拒绝。started 之后恰好一个同身份、同 scope 的 completed 或 failed 才允许普通事实继续，期间不能插入 turn/input/sample/tool 记录。completed 必须含有界 checkpoint envelope、normalized usage、前后估算并原子提交；failed 必须含 typed 原因和 observed/unavailable 计量状态。compaction record 的 envelope TurnID 始终为空，普通 turn 关联只在 scope 中表达，不冒充普通 native sample/usage。

#### Scenario: Replay a compacted thread
- **WHEN** 完整 turn 之后记录 started/completed，再记录新 turn
- **THEN** replay 返回有序普通 commits、checkpoint 和独立操作事实，原 native ordinal 不变

#### Scenario: Reject overlapping operations
- **WHEN** 活动 turn 的非法位置出现 auto compaction_started、活动 turn 出现 manual compaction_started，或活动压缩中出现新 turn/第二个 started
- **THEN** 语义回放失败，journal 不进入可继续状态

#### Scenario: Reject invalid compaction terminals
- **WHEN** completion 无 started、身份错配、重复 terminal、缺失 checkpoint/usage 或 failed 含可安装窗口
- **THEN** strict decoder/replay 拒绝，不通过默认值修复

独占调度 SHALL 与需要审批分开验证。Question 的正常语法为 ready -> started -> result，started 必须晚于前序结果且不需要 allow；Question 携带任何 approval fact 必须拒绝。ready 可直接关闭为取消或无交互/预算错误，但 success 和 outcome_uncertain 必须有 started。仅 ready 的提问恢复为 session_interrupted_before_execution；started 无结果恢复为 outcome_uncertain；已有 result 不重新生成回答。后序调用越过等待问卷或其 result、答案与题目不匹配、重复 resolution 或伪造权限都必须失败关闭。

#### Scenario: Validate a nonapproval exclusive call
- **WHEN** journal 为 Read result、Question started/result、Write allow/started/result 的合法有序事实
- **THEN** replay 接受提问无需 approval，但仍验证 Write 的完整批准前置条件

#### Scenario: Reject question approval facts
- **WHEN** journal 为 user.question 记录了 tool_approval_decided
- **THEN** 恢复整体拒绝且不 repair，不把提问选择视为副作用授权

#### Scenario: Reject a gate that skips a planned hook
- **WHEN** checksum 合法且 plan 有两项，但只有第一项 finished 后便记录 gate continue 或 tool approval
- **THEN** 整体恢复失败，journal bytes 不变，不读取配置或启动进程

#### Scenario: Require an atomic denial result
- **WHEN** 完整 committed batch 保存 gate deny 却没有同批 tool result，或拒绝后出现 tool started
- **THEN** 语义损坏被拒绝，不能由 repair 删除已提交记录

#### Scenario: Keep a hook-started tail distinct
- **WHEN** 合法 journal 恰好以 hook_execution_started 结束
- **THEN** 返回包含原计划和未完成 ordinal 的 recovery 子状态，不伪造 tool_execution_started

#### Scenario: Reject corruption even with a torn suffix
- **WHEN** 计划/ordinal/身份非法的完整前缀后另有半行
- **THEN** 恢复失败且全部 journal bytes 不变，禁止先截断再校验

Stop 候选 SHALL 消耗真实 sample index；continued 后的下一 sample 必须使用连续 index，不能用空工具组假装闭合。Stop plan 开放时不得插入新 sample、输入、工具或压缩。完整 Stop 计划/运行/决定按新增 grammar 验证，不复用 tool slot 的 approval/output 配对，也不允许凭 batch 长度推断 native role。

#### Scenario: Reject a premature checked completion
- **WHEN** checks plan 存在未完成项却出现 turn_completed、新 sample 或 auto compaction
- **THEN** 作为语义 corruption 拒绝，不能以半行修复或默认通过放行

Task 的正常语法 SHALL 为 ready -> started -> result，并与其他 exclusive slot 按模型 call index 串行；它无需且禁止普通 approval，也不允许 PreToolUse/PostToolUse/PostToolUseFailure facts。started 必须晚于前序 result 和调用预算关闭；后序调用不得早于 Task result 的确定 durable。ready 可直接收口为取消或预算/验证错误；success/outcome_uncertain 必须具有合法 started，失败不含应用状态。只有完整合法 success result 推进任务投影，状态回退或空列表是显式完整更新，不是 corruption。

任务当前状态 SHALL 从全部完整有序 facts 中最新成功 Task result 推导，保存实际 result_sequence、turn_id、invocation_id 与完整规范更新。无成功更新为 none，最新成功空数组为 clear，最新成功非空为 snapshot；三态及字段为闭合联合。Task ready/started、失败、取消、预算错误、未提交 batch、UI 事件或模型摘要自述都不是应用事实。完整 checksum 下的原生 facade/profile 与 TaskInput 不符、规范 result 与输入 update 不符、重复 source、结果顺序非法、越过屏障或审批/Hook 旁路 MUST 整体拒绝。

#### Scenario: Replay successive task replacements in call order
- **WHEN** 合法 journal 在同一 sample 按 Task A、Task B 保存两个成功结果，B 含状态回退或空数组
- **THEN** replay 接受显式完整替换，当前状态来自 B 的真实 result sequence，A 仍可在历史详情读取

#### Scenario: Reject approval or hook facts for task progress
- **WHEN** journal 为 task.progress 保存普通 approval、mutation Hook plan，或后序调用早于任务 result 完成
- **THEN** 语义校验整体拒绝，不以“没有文件写入”为由放入并行只读批次或跳过屏障

#### Scenario: Retain the previous task state after an uncertain update
- **WHEN** 新 Task started 而 result 缺失，或保存 error/cancelled/outcome_uncertain，之前已有成功列表
- **THEN** replay 当前状态仍是此前列表，新调用只形成原 slot 的恢复计划或失败事实，不安装候选

任务 source SHALL 只使用实际成功 tool_call_result 的 record sequence。live result observer 必须接收成功 Append 返回的真实 result sequence，回放投影必须保留同一 ResultSequence；既有 ready Sequence、detail sequence、native sequence、模型自述或预分配位置均不能替代。记录顺序、同 turn/invocation 和结果成功状态必须同时匹配，列表内容相同不免除来源核验。

#### Scenario: Preserve the actual result sequence across live and replay observers
- **WHEN** 同一任务的 ready、started、result、native output 具有不同 seq，live observer 接收成功 Append 的返回记录，随后恢复同一 journal
- **THEN** 两条路径都以真实 result record seq 形成 source，绝不使用 ready/detail/native seq，内容及来源完全一致

原生前缀分支回放 SHALL 保留各继承事实的原始来源和顺序，保留 Provider 原生输入、样本与工具配对，并按原位置校验 checkpoint 前驱、来源 revisions 及任务 result 的原始 seq、turn 和 invocation 关联。任务当前状态和有效压缩窗口沿用已经验证的前缀并随本线程后续提交推进。工具结果及历史 ReadArtifact 页按其原线程归属验证，继承条目仍可提供已冻结的历史投影。切换记录归属只改变接受当前引用的线程，必须保留继承段已发现的首个引用错误，即使其后的标记和后续记录均有效。运行中的 artifact 授权及清理引用 MUST 仅来自最终线程段内与其线程归属一致的已提交结果。继承记录中的历史批准、运行和结果事实只用于验证已经结束的调用，不能接纳本线程的新副作用或补偿祖先操作。

#### Scenario: Reject a branch boundary with an open operation
- **WHEN** 有效 checksum 与前缀摘要的标记出现在未完成 turn、尚未交付的工具或 Stop 结果、悬空压缩或未关闭 PostCompact 检查之后
- **THEN** 语义回放拒绝，原文件 bytes 保持不变，不对祖先执行恢复补偿或修复

#### Scenario: Restore inherited context without inheriting artifact authority
- **WHEN** 源线程成功提交工具结果、artifact 引用、读取页、任务更新及匹配 checkpoint 后创建分支，随后分支另有自己的工具结果或压缩
- **THEN** 回放使用原线程身份分别验证已冻结历史、任务来源和连续 checkpoint 链，保持原生顺序与有效上下文
- **THEN** 运行中的 artifact 引用和清理范围只来自分支自己已提交的拥有者事实，继承条目不产生执行或读取授权

#### Scenario: Keep an ancestor artifact error across a valid marker
- **WHEN** 继承段的 ReadArtifact 结果无该段的 matching durable 引用，后接 checksum 和前缀摘要均合法的分支标记及合法子线程结果
- **THEN** 完整及元数据回放都拒绝继承段的错误，分支不能通过发现、恢复或尾部修复检查

#### Scenario: Reject a branch created from metadata alone
- **WHEN** 分支文件的继承前缀含初始元数据或本地标题，标记的父子、seq、digest 与 batch 结构有效，但切点前没有已提交用户输入
- **THEN** 语义回放拒绝该分支，保留原 bytes，不签发可用于修复或接管的已验证结果

### Requirement: A child journal freezes at most one verifiable completion

私有起点后 SHALL 至多运行一个回合。只接受独立的 `turn_started`，其后最多一次 `turn_inputs_committed` 与 `provider_native_commit(user_inputs)` 同批的初始输入对。输入必须是新身份、采样位置 0 且逐字匹配父 prompt 的单条文本，不带附件、异步交付或 Hook 内容。启动后只允许匹配角色的原生历史和已提交采样、用量、受限读取调用及配对、唯一回合终态和其后至多一次独立单条 `subagent_finished`。完成凭据绑定起点、原准入、子回合与终态序号、适用的末次采样引用、状态和错误码、分项计数、归一化用量、耗时、最终预览与预算。只有成功交付正文才有原始字节数。分项计数按四项读取的真实执行准入重算，归一化用量按已提交采样核验，耗时为名额保留到子终态确认的非负毫秒数。该凭据只作子完成证明。前台结论交付于原位置的 `tool_call_result`。已交接的原位置只记录交接回执，实际结论在 `background_subagent_finished` 结算。已启动且完整结算的父侧实际结论必须携带对应子凭据序号和摘要及必要冻结证据。父已有实际结论后可独立校验并恢复。

#### Scenario: Verify a successful answer
- **WHEN** 子回合已正常完成并准备冻结成功凭据
- **THEN** 核对子原生内容、末次采样身份、终答投影、完整字节数及按原额度裁剪后的预览。已完成但无可交付正文时只能记录投影失败

#### Scenario: Restrict the child grammar
- **WHEN** 私有路径出现分支标记、第二次输入、压缩、普通 Hook、写入、命令、未终结先交付、重复凭据或凭据后追加
- **THEN** 拒绝该日志，不将未确认事实当作可交付结果

#### Scenario: Distinguish startup from a run
- **WHEN** 创建后未提交子首输入即结束，或首输入后发生子取消
- **THEN** 前者不能产生真实执行的完成凭据，父仅能记录已确认的启动失败或取消。后者须先确认原回合终态再冻结唯一结论

## ADDED Requirements

### Requirement: A sole Agent receipt has one independent settlement

只有同组唯一的 structured Agent 在真实父 started 后 SHALL 允许执行来源的 `tool_call_result` 使用 `backgrounded/subagent_backgrounded`。单行严格验证角色、输入摘要、能力、码、固定回执形状、实际 UTF-8 字节、preserved 及无子完成凭据。回放再核对启动序号对应的关联号、调用、动态额度、工作区屏障及未占用的交接位置。禁止附带 Shell 字段、审批、改写和保存引用。回执不授权读取，不改变原样本配对义务。

父侧 `background_subagent_finished` MUST 是原 session、thread、turn 下的独立单条批次。必需的 `receipt_sequence` 指向已配对的原调用回执，另含 `invocation_id`、`child_thread_id`、`source`、`status`、`code`、`preview`、`budget` 与 `agent_metadata`。角色与输入摘要沿用原调用证据，子身份与原准入一致。严格核对原生输出使用同一调用和回执字节。以下两种来源互斥，不得改写原结果、再配一次输出、计入父用量或重开来源回合。

| 来源 | 允许的状态与码 | 证据与正文 |
| --- | --- | --- |
| `execution` | `success/ok`、`cancelled/subagent_cancelled`、`error` 配 `subagent_timeout`、`subagent_budget_exceeded`、`subagent_run_failed` 或 `subagent_no_final_answer` | 必须含同一子完成凭据的序号、摘要、用量和分项统计。沿用原额度和冻结预览。仅成功可记录正的原始字节数和截断。其余为固定英文错误 |
| `recovery` | 仅 `outcome_uncertain/background_subagent_interrupted` | 仅限离线确认缺证。固定文本 `The background agent ended without a verified result.`，预算为 recovery 的 1 KiB 安全额度及实际字节，禁止携带完成凭据、统计、部分正文或授权 |

已有交接证明子首输入曾经确认。独立结算 MUST 拒绝未启动、启动失败、未准入拒绝、Shell 退出、再次交接及把不确定结算冒充子完成的组合。历史已具备独立结算时只依据父日志校验冻结证据，不要求可访问子文件。

结算 SHALL 只在原生配对完成后的安全位置接纳。空闲时允许单独结算。活动回合允许在普通可采样边界或尚未准备下一工具位置且此前各项已完整收口时结算。不得插入输入与检查、审批、正在执行的工具批、最后一项结果至工具配对之间、Stop 反馈、压缩、SessionStart 或只能收尾的前缀。离线补结算先结清相冲突的其他独立义务及未完成回合。确认缺证的恢复来源只允许无活动回合且相关检查已关闭的位置。

交接未结算时 MUST 阻止后续 Patch、Write、Exec、MCP 或 Agent 的候选检查、审批或启动，包括异步检查的真实执行准入。已经记录的调用仍允许按原序取消或离线补偿。未结算期间允许原激活继续普通回合，禁止新激活跨过该位置开始回合或独立工作。不得在分支标记或分支摘要生成起点留下未结算项。完整回放与元数据回放按相同外层结构和次序校验，合法尾部必须与可补偿的业务状态区分。

#### Scenario: Close a completed source while another turn is active
- **WHEN** A 回合已提交回执并配对完成，B 回合正处于已确认首输入后的普通可写位置
- **THEN** 可以为 A 追加一次独立结算。B 的身份、采样序号、输入、工具位置、用量及 A 的终态均保持不变

#### Scenario: Reject an illegal receipt or outcome before repair
- **WHEN** 交接出现在双项组、带提前终答、引用伪造的启动序号，或结算早于配对、重复、越过等待屏障、绑定其他子任务或混入未知字段，末尾另有可修复半行
- **THEN** 对错误完整记录拒绝加载，不修复、不安装前缀、不执行工作。不得因为末尾已有合法结算而接受更早的非法启动

#### Scenario: Reject a second activation or an impossible outcome
- **WHEN** 保留未结算的交接回执，在新激活开始另一回合或独立检查，或者后来出现带子统计的恢复不确定、无凭据的成功或启动失败
- **THEN** 即使外层 checksum 正确也拒绝该前缀，尾部半行不允许先行修复。若已经合法结算，仅剩待交付，则同一线程可以换激活

#### Scenario: Keep the cancellation of a blocked group replayable
- **WHEN** A 交接后 B 记录 Read、Write、Grep，Read 已完成，Write 尚在等待，B 被中断
- **THEN** 未准入的 Write、Grep 可以按原序取消并完成 B 的配对与失败收尾。若 B 先放行修改检查或启动 Grep 则拒绝。两种情形都不得把 B 的结果当作 A 的结论

### Requirement: Native delivery consumes the local settled identity once

父日志 SHALL 只允许一个未结算或未交付的本线程交接位置。唯一消费事实为消费回合的单条独立 `provider_native_commit`。其中 `subagent_delivery` 必须且只含 `source_thread_id`、`receipt_sequence`、`finished_sequence`、`invocation_id`、`child_thread_id`、`turn_id`、`sample_index` 和 `text_digest`。来源线程为当前所属段，来源调用与子身份对应同一回执，交接、配对、结算与投递的真实序号严格递增。目标回合与当前 envelope 一致，样本下标为下一合法值。依据已验证调用、准入和结算核对完整模型文本的小写十六进制 SHA-256。不得使用显示编号作为证据。

该分支 MUST 与 `async_delivery` 互斥，且不得在任何其他原生位置出现，包括用户输入、工具输出、采样、纠错、Stop、SessionStart、私有子线程及分支摘要。禁止单独的消费标志。元数据回放核对外层顺序、身份及可重算的摘要，完整原生恢复另须按本地已验证事实逐字验证真实载荷。

只有本回合已提交真实首输入的样本 0，或正常工具组已配对且适用输入已闭合的下一合法样本，才可接纳此提交。已有首输入、工具后单独的异步反馈或同批异步反馈与真实追加输入均不占用委派结论位置。未决检查、未配对调用、压缩中、被拒批次的纠错、Stop 及纯异步专用续轮、样本或工具循环额度不足、只能收尾时 MUST 拒绝投递。禁止在同一采样位置再准入输入、异步上下文、压缩或第二个委派上下文。允许后续真实采样或失败收口。本次不增加 sample 计数、不携带 usage、没有输入身份。回放依据已保存的时序与关联事实，不从当前设置推断历史模式、时钟或按键。

#### Scenario: Separate single-record commits at the same sampling point
- **WHEN** 正常配对之后保存一次工具后的独立异步反馈，再保存指向该采样点的一份合法委派交付
- **THEN** 三种增量依次成为 outputs、异步上下文、委派上下文，各推进一次真实原生位置。目标样本序号保持不变。若投递后插入追加输入或再次投递则拒绝

#### Scenario: Reject an illegal complete line in an unfinished batch
- **WHEN** 结算或投递行可完整解码，但声称属于更长批次，其后只有半行或未写入下一行
- **THEN** 在修复之前按非法批次拒绝，不得截去完整坏行。没有完整投递行的真实半行不消费已结算身份

#### Scenario: Reopen after a torn delivery
- **WHEN** 结算是一条完整合法记录，投递记录只写出半行
- **THEN** 完成全部验证后只修复未提交尾部，原身份保留一次待交付资格。反之，已确认的投递不能因其后的 sample 缺失而被撤销

#### Scenario: Reject false provenance across history boundaries
- **WHEN** 无结算就提交、在分支中消费祖先待交付身份、在 checkpoint 之后重复消费，或关联正文、序号、目标与原生增量不符
- **THEN** 拒绝该前缀。不得通过重新读取子日志、当前工具目录、当前配置或摘要来填补不一致
