## MODIFIED Requirements

### Requirement: Replay validation enforces record state transitions

Loader 完成字节、envelope 和 batch 校验后，ReplayPlanner SHALL 在创建 Provider Conversation 前对全部当前 typed records 执行语义回放。首个 batch MUST 恰好是 `session_meta` 与 root `thread_meta` 组成的初始批次，或一个独立的 `thread_summary_forked` 初始批次。二者互斥且不可再现。前者由根起步，后者直接建立非根线程；同一已验证线程段最多有一个活动 turn。其后仅原生继承标记 `thread_forked` 可以换段，且仅可置于已有提交用户输入、所有 turn、工具调用与原生 outputs、Stop、Compaction、分支摘要生成、PostCompact、SessionStart 与独立 Hook 运行生命周期均已闭合的边界，且标记 MUST NOT 关闭、补偿或重新开始此前操作。只有最终线程段的合法活动尾部可生成恢复计划。

文本 turn SHALL 在 turn_started 后完成适用的压缩和 SessionStart 检查及 initial 输入 batch，之后才允许普通 sample；仅拟完成且未接纳异步续轮的无 calls sample 进入原完成路径，无同步 Stop 且来源合法时才可通过 [provider_native_commit(sample), sample_usage, turn_completed] 完成，有同步 Stop 或来源不可判定时必须先按独立完成检查 grammar 保存 sample/usage/plan 再收口。已接纳的异步额外采样独立使用本规格的续轮批次。单个 turn_failed 可在输入提交前或后收口，保留此前全部已提交事实。Tool Loop 中，一个含 calls 的 sample batch MUST 严格为 `[provider_native_commit, sample_usage, tool_call_ready...]`，ready records 的 sample/call index 连续且 identity 唯一。ReplayPlanner SHALL 按 capability 验证每个 call slot：自动允许的读取正常为 `ready -> execution_started -> result`；Patch 可为 `ready -> approval_decided(allow*) -> execution_started -> result`、`ready -> [approval_decided(deny), result(denied)]`，或在候选准备失败/取消时从 ready 直接进入匹配的 error/cancelled result。`abort` SHALL 使当前及尚未完成 slots 按取消契约收口。approval identity、candidate fingerprint、outcome 和 decision source MUST 与同一 invocation 一致，且每个 Patch 至多一个 approval fact。

调度 records SHALL 符合连续 `parallel_read` batch 与 `exclusive` 屏障：一个 read batch 的 starts 按 call index先于该 batch 的 results，Patch 的 started/result 位于前后 batch 之间；全部 result records仍按原 call index单调提交。全部 results 存在后，恰好一个按 call index与原 wire kind 配对的 tool-output `provider_native_commit` 关闭该 call group，之后才可出现本采样点的可选异步上下文及适用 steering 输入、下一 sample 或 turn failure。

ReplayPlanner MUST 拒绝孤立/重复 approval、result 或 started、allow 后缺失 candidate fingerprint、deny 后出现 started、started 早于必需 allow、started/result index 非法、越过 exclusive 屏障、ready 后直接开始下一 sample、outputs 数量/wire kind/call identity 不匹配、sample usage 缺失/重复、tool-output commit 携带 usage、terminal 后继续该 turn 的业务记录 或新 turn 覆盖活动 turn。只有 journal 末尾已承诺的活动状态可作为显式 reconciliation 计划返回；它不是可由 Loader 截断的文件损坏。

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

普通 turn grammar 保持以上规则；手动压缩是与 turn 互斥的独立生命周期。compaction_started 必须为单记录 batch，绑定当前来源 revisions/前驱/digest 和 scope。manual 仅在 idle 开始；auto 仅在关联 turn 的首次输入提交前、完整工具 outputs 已提交，或 Stop continued 冻结决定已保存、native 交付缺失且 prepared 候选已 discard、下一 sample 尚未开始时允许，target sample_index 必须精确匹配。同一 sample 最多一次 auto started，未闭合调用、已保存当前 sample 输入、已交付目标 sample 异步上下文或重复自动摘要必须拒绝。started 之后恰好一个同身份、同 scope 的 completed 或 failed 才允许普通事实继续，期间不能插入 turn/input/sample/tool 记录。completed 必须含有界 checkpoint envelope、normalized usage、前后估算并原子提交；failed 必须含 typed 原因和 observed/unavailable 计量状态。compaction record 的 envelope TurnID 始终为空，普通 turn 关联只在 scope 中表达，不冒充普通 native sample/usage。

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

### Requirement: Compaction facts preserve durable window installation

切窗压缩的 compaction_started SHALL 在摘要网络请求前成功 Sync；completion SHALL 以单记录原子 batch 保存安装所需来源、Provider checkpoint、normalized usage 与估算，成功 Sync 前不得切换内存窗口。failed SHALL 保留安全原因和适用计量 provenance，不安装窗口；原始历史 append-only，不将全文复制进 checkpoint。writer admission、lease、poison、编码大小和尾部修复继续适用。完整 checksum 合法但语义非法的 checkpoint MUST NOT 当成可删除尾部。

#### Scenario: Recover a partial completion batch
- **WHEN** 文件以不完整 completion batch 结束
- **THEN** 仅按现有尾部规则修复，started 保留为未完成操作，不安装半个 checkpoint

#### Scenario: Preserve a source journal prefix
- **WHEN** 压缩成功或普通失败后继续会话
- **THEN** 原 journal prefix 逐字节不变，新增 seq 单调，成功窗口事实只来自已完成 batch

#### Scenario: Retain lease during cleanup
- **WHEN** 压缩清理阻塞且另一个进程尝试 resume/repair
- **THEN** 竞争进程 session_busy 且 journal bytes 不变，lease 直到最终 Sync/Close 才释放

每个 Provider checkpoint payload SHALL 必需包含 task_progress 当前封闭联合。其期望状态仅由该 compaction_started 之前 committed journal 前缀中最新成功 task.progress result 推导；none 无 source/update，clear/snapshot 必需完整规范更新及实际 source result_sequence/turn_id/invocation_id。started/completed 之间不能插入新任务事实，失败和未完成更新不得成为来源。所有历史 checkpoint 分别对照各自 source，不能用全局最终列表替代旧来源。

Session/replay SHALL 从完整 ledger 计算窄 typed 期望证据，Provider codec 校验 checkpoint 任务结构、真实 generation、规范内容与确定性原生包装；Provider 不读取 Session records，共享语义投影不反向构造 Provider wire。原生摘要包装包含完整有界任务资料和存在时的说明，但不包含来源 seq/turn/invocation 或 CompactionID。generation 单独真实保存；当前内存列表和 UI 不成为持久化依据。

checkpoint 来源或内容错配、缺失必需 task_progress、虚构 none/clear、非法大小或与原生包装不一致 MUST 在任何 repair、补偿或网络之前拒绝，原 bytes 不变；不得退回旧 checkpoint、丢列表继续或引入旧 reader。只有成功 completion Sync 才安装窗口；该操作不制造新的 Task result 或改变任务来源。

#### Scenario: Match a task checkpoint to its exact source prefix
- **WHEN** source 前缀先成功保存清单甲，之后一次任务更新失败，然后启动压缩
- **THEN** checkpoint snapshot 只能匹配甲及其真实成功 result source，失败更新不能覆盖来源

#### Scenario: Reject forged task evidence before repairing a suffix
- **WHEN** checkpoint checksum 合法但来源 seq/turn/invocation、完整更新或原生包装错配，末尾另有半行
- **THEN** 整体恢复拒绝，半行及原始前缀全部 bytes 保持不变，不执行 repair/补偿/Provider 请求

#### Scenario: Keep later progress outside an earlier checkpoint
- **WHEN** checkpoint A 保存源清单甲，其后成功更新乙并创建 checkpoint B
- **THEN** A 与 B 分别匹配各自前缀，恢复有效窗口和最新列表而不把乙追写到 A 或重复生成 Task facts

来源期望证据及原生包装核验 SHALL 同时用于在线恢复与 Session picker 的离线 StoredHistoryReader，复用同一有序 restore evidence 装配。离线预览即使不展示任务也不得省略 Task ready/result 或 checkpoint 期望状态，不得因为没有网络配置而只校验自洽 payload。规范 domain 更新与状态不携带 facade profile；原调用的 profile 验证仍由工具输入证据承担。

#### Scenario: Validate task provenance during offline picker preview
- **WHEN** Session picker 离线预览合法任务 checkpoint，或预览把来源换成非 result/其他结果/未来结果并重算 checksum 的 journal
- **THEN** 合法历史可预览，伪造历史整体拒绝；两种路径均零网络且不 repair/追加，原 journal bytes 不变

### Requirement: PreCompact facts preserve compaction admission and replay order

单记录 batch 的 `compaction_started` 和 `fork_summary_started` SHALL 具有必需的 `pre_compact` 封闭联合。`none` 表示合法冻结配置没有同步匹配项，包括只匹配异步 PreCompact 的情况，仅含分支标识。`invalid` 另含配置或匹配无效的封闭安全原因。`planned` 另含按执行顺序冻结的 1–8 个同步声明引用、原始规范化摘要重点的 UTF-8 字节数和摘要、以及绑定 CompactionID、scope、来源、原始重点证据和完整有序引用的 plan digest。PreCompact 引用 SHALL 包含来源种类、revision、声明身份、命令 fingerprint、timeout、披露策略及规范 matcher。回放 MUST 校验 matcher 适用于该 scope、来源顺序、来源内 ID 唯一和相同来源的 revision 一致。运行前引用须和对应冻结声明一致。缺失 `pre_compact`、不支持的分支及分支外字段 MUST 在 repair、补偿、追加或外部调用之前拒绝。当前 fixture SHALL 使用固定当前字节，不引入格式版本、旧 reader 或迁移。

`pre_compact_hook_started`、`pre_compact_hook_finished`、`pre_compact_hook_decided` SHALL 是独立、单记录 batch 的专属事实，分别具备 typed constructor、strict decoder 和 validator。两种操作的开始与三种检查事实的完整行 MUST 在判定尾部修复之前校验 `batch_id=seq`、`batch_index=0`、`batch_size=1` 以及外层空 TurnID、ParentThreadID。payload SHALL 与同一 CompactionID、scope 和 plan digest 关联，自动压缩只在 scope 中使用实际 turn_id 和目标 `sample_index`。started/finished MUST 匹配同一引用、连续 ordinal 和运行身份。判别分支、引用、运行身份、计量和决定证据 MUST 交叉核对。每条合法的自动压缩记录 SHALL 算作所属活动 turn 的历史前缀，以便恢复停在任意检查记录后的活动尾部。

`planned` 状态 MUST 先 Sync 再审查信任与执行。各项 started 仅允许在前序全部 finished(continue) 后保存，且 MUST 在交付 runner 前 Sync。started 表示执行准入意图。runner 可确定返回取消而未启动进程。finished SHALL 在 runner 返回清理结论后 Sync，保存封闭 status/code、适用退出事实、取消/超时、清理结果及有界字节数和内容摘要。每项最多一次 started 和 finished。finished 必须来自实际执行链路，禁止恢复来源。显式阻断须有已知 exit 0、无取消或超时且已确认清理的结果，exit 2 在退出判定中只可归为退出失败。信任、配置、执行前输入或平台拒绝均不得伪造运行。

唯一 decided SHALL 匹配已观察有序前缀，并在摘要网络请求前 Sync。通过决定要求全部计划项合法 continue 且实际请求预检通过。披露证据只允许出现在 `feedback:model`、已确认清理且正常 exit 0 的 continue 结果中，每项非空重点记录 1–4096 个规范化 UTF-8 字节及 digest。回放 MUST 重算原始重点和各项非空重点长度，加上每两个相邻非空段间的 2 字节分隔符，并拒绝合计超过 16 KiB 的通过决定。无法接纳合并结果或最终预算预检失败时 SHALL 保存对应的预算失败决定。配置以外的计划级前检、信任拒绝无需运行证据，未启动后缀的期限耗尽或取消使用当时真实完成的前缀。命令阻断或执行错误则须匹配该命令已保存的结果。任何 live 决定前均须收口已准入的真实 runner 结果。

只有 `none` 或 `planned` 后的合法通过决定允许按开始种类提交 `compaction_completed` 或 `fork_summary_finished(generated)`，或保存已实际取得的摘要用量证据。除从合法中断前缀恢复外，`invalid` 只能以 `hook_config_invalid` 收口。在非中断路径上，`planned` 的明确拒绝、阻断或失败决定只能以其对应代码收口。从合法中断前缀恢复时保留原决定证据，不伪造实时终态。信任缺失、信任拒绝、显式阻断、已确认清理的检查执行失败分别使用 `hook_trust_required`、`hook_trust_denied`、`hook_denied`、`hook_failed`，预算拒绝使用既有预算失败码。通过决定与之后的 `compaction_cancelled` 相容，网络接纳前取消的用量为 unavailable。`none` 和通过决定后的终态不得使用 Hook 失败码。若 runner 报告不确定清理，健康 writer SHALL 保存不确定 finished、失败决定和 `session_failed` 终态，随后关闭接纳。写入结果不确定时 MUST poison，不宣称 durable 终态。没有摘要计量证据时，`usage_state` SHALL 为 `unavailable`。

`none` 和 `invalid` SHALL 不含同步 PreCompact 的专属执行或决定事实。压缩期间不得插入普通 turn/input/sample/tool/Hook 事实、其他操作的记录或第二个终态。唯一独立运行例外为本次异步 PreCompact 的 `hook_run_started`。仅在匹配的 `compaction_started` 或 `fork_summary_started` 已 Sync，真实摘要尚未发出，且前置状态为 `none` 或已 Sync 通过决定的 `planned` 时，方可占用空闲后台执行槽、提交启动记录并在成功 Sync 后派发。无执行槽时立即跳过，不排队、不等待、不写启动记录，窗口结束后不得补派。结果延至独立生成终态、切窗压缩失败终态或成功 checkpoint 与适用的同步 PostCompact、SessionStart(compact) 紧邻链全部结束后才可结算。请求观察不产生记录。对未闭合但合法的 committed 压缩前缀，回放 SHALL 返回真实已存状态，允许在末尾按 session/resume 为切窗压缩补唯一 `compaction_failed`，code 为 `compaction_interrupted`，为分支摘要补唯一 `fork_summary_finished(interrupted)`，无需补造同步 PreCompact 的 finished 或 decided。悬空的独立运行只在压缩收口后按恢复规则结算未知。非中断路径必须遵循已验证的检查顺序与终态约束。

PreCompact 事实 MUST NOT 持久化指令原文、命令正文、stdout/stderr、原始 stdin、自由文本原因、配置或文件路径、环境值、进程身份、授权响应或 grant。摘要重点只记录用于关联的长度和内容摘要。检查事实不占用普通 sample、原生 ordinal 或工具调用身份。切窗压缩的原生 checkpoint 与真实摘要 generation 仍按现有 Provider 契约持久化。独立生成不保存 generation。

#### Scenario: Persist a checked operation in order
- **WHEN** 压缩匹配两条并获交互信任，两条依次继续，摘要随后成功
- **THEN** journal 单调保存 started(planned)、两组各自 started/finished、通过决定和完成记录，各必需同步先于对应 shell、网络和候选安装
- **THEN** 仅保留安全检查及摘要重点关联证据，没有脚本输出和重点原文

#### Scenario: Persist no-match and invalid starts without forged attempts
- **WHEN** 冻结配置合法且无同步匹配，或配置/匹配无效
- **THEN** started 按当前 schema 使用对应的 none 或 invalid，后者确定失败，二者均不保存调用或其结果

#### Scenario: Reject malformed or out-of-scope check facts
- **WHEN** 完整记录缺少必需计划字段、matcher 与 trigger 不匹配、声明超限、目标 scope、来源或 ordinal 错配，插入其他操作事实，或未通过检查便保存完成记录
- **THEN** 即使 checksum 合法且另有半行，本次加载与回放整体拒绝，原文件字节保持不变

#### Scenario: Admit an asynchronous pre check without a synchronous plan
- **WHEN** 合法来源仅匹配异步 PreCompact，当前摘要可请求
- **THEN** `compaction_started` 或 `fork_summary_started` 保存 `none`，不伪造同步决定。该压缩的后台命令只在其独立启动事实 Sync 后才可运行
- **THEN** 如果匹配同步项且未保存明确通过决定，则本次后台执行和摘要请求均不得准入

#### Scenario: Reject a forged check batch before truncation
- **WHEN** 一条 checksum 合法的完整检查行声明属于多记录 batch，其后的文件结尾是未完成行
- **THEN** 解码拒绝完整非法行，不能生成可删除该记录的修复凭据

#### Scenario: Skip a missed PreCompact window
- **WHEN** 同步门禁允许摘要，四个后台执行槽均不可用，即使等待队列还有空间
- **THEN** 立即跳过该异步检查。不写 `hook_run_started`，不为它阻塞摘要，也不在槽位释放后补跑

#### Scenario: Reject forged blocked or over-budget evidence
- **WHEN** 计划声称已显式阻断但 finished 记录已知 exit 2，或计划声称通过但已授权重点合计超过边界
- **THEN** 即使 checksum 和 plan digest 可验证，也拒绝完整记录及操作终态

#### Scenario: Accept an interrupted attempt without fabricating cleanup
- **WHEN** 具有合法启动检查的压缩在 durable hook started 或通过决定后中断，尚无 compaction terminal
- **THEN** 回放保留已保存事实并仅接受中断补偿关闭本次压缩，不要求添加不存在的 runner 结果

### Requirement: A branch journal preserves an exact committed prefix and a single owner chain

通过 `thread_forked` 继承原生历史的分支 journal SHALL 逐字节保留源线程从首行至分支切点的全部 committed JSONL bytes，包括每行末尾的 LF。每次创建 SHALL 在该前缀之后追加恰好一条新的 `thread_forked` 事实。继承前缀中的原始标识、序号、时间、batch、checksum 与 payload MUST 保持原样，包括此前的分支事实。分支标记不推进原生历史 ordinal、sample、usage、checkpoint 或任务序号。分支自己的后续事实使用当前线程标识并从标记的下一 seq 单调追加。

`thread_forked` SHALL 使用现有无版本 envelope，具备专属 typed constructor、strict decoder 和 validator。外层 `session_id` MUST 等于根 Session 标识，`thread_id` 为本链从未出现的有效子线程标识，`parent_thread_id` 为前一段的已提交线程标识，`timestamp` 为子线程创建的 UTC 时间，`turn_id` MUST 缺席。其完整行 MUST 声明独立单记录 batch，`batch_id=seq`、`batch_index=0`、`batch_size=1`，并遵守当前 16 MiB 行及 64 MiB batch 上限。

标记 payload SHALL 仅含五个必需字段 `source_seq`、`source_sha256`、`title`、`service_id` 和 `service_transition`。`source_seq` 为正整数，MUST 等于前一完整 batch 的最后 seq 且等于标记 seq 减一。`source_sha256` MUST 是紧邻标记之前全部原始 bytes 的 SHA-256，表示为 64 个小写十六进制字符。`title` MUST 满足 session/titles 的非空规范标题约束，未显式命名时的默认标题仍以同一字段写入。缺失必需字段、重复或未知字段、null、尾随 JSON 及错配证据 MUST 拒绝。标记 MUST NOT 保存原始配置、路径、会话内容副本、可复用的批准或权限、格式标记。

`service_id` SHALL 按根记录的相同规则标识子线程目标。完整回放和元数据回放 MUST 从本文件根服务或独立摘要起点的目标服务开始，逐段核对 `service_transition` 与前一段的有效服务。`same_service` 要求两个服务标识相同，`authorized_transfer` 表示创建分支时已明确授权换服务，要求两个标识不同。其他值或矛盾组合 MUST 拒绝。仅在整条标记验证成功后，子线程服务才成为该段的有效服务。后续改名、回合、压缩和恢复均不能改变它。标记不证明已有网络请求，也不授予再次转移历史的权限。

同一文件 SHALL 只有一条继承链。文件首 batch 为源日志实际起点（根元数据批次或 `thread_summary_forked`），工作目录、Provider family、wire 和 model 沿用该起点的绑定，分支的创建时间和初始标题来自其自身标记。每个 `thread_forked` 只可从当时的已提交线程标识过渡到未见过的子线程标识。其他 records MUST 属于当前段的线程，并沿用其现有外层标识规则。验证 SHALL 按文件顺序检查整个链，只依赖当前 journal 中的事实，不读祖先 journal 或使用 Catalog 代替证明。验证整个链时对已读前缀的字节完整性检查 SHALL 随文件大小线性增长，不能随标记数反复扫描继承前缀。

#### Scenario: Retain the exact prefix through a recursive branch
- **WHEN** 根线程的分支追加完成的回合，此后从该分支继续派生
- **THEN** 新 journal 逐字节保留源分支的完整提交前缀及既有标记，仅追加一个新的合法标记，后续本地事实从其下一 seq 起写入
- **THEN** 即使祖先 journal 不可访问，当前 journal 仍可完整验证与恢复

#### Scenario: Reject a forged or misplaced fork marker
- **WHEN** 标记 checksum 正确，但父线程、Session、子线程唯一性、前缀 seq、batch 或 payload 不符，或普通行冒用其他线程身份
- **THEN** 在 repair、writer 接管和恢复副作用前拒绝，原 journal bytes 保持不变

#### Scenario: Verify the digest against exact bytes
- **WHEN** 继承记录的字节改动仍能通过单行 canonical checksum，但其原始行或 LF 与已保存的前缀摘要不符
- **THEN** 拒绝整个 journal，即使在末尾另外存在可识别的半行

#### Scenario: 逐段校验递归分支的有效服务

- **WHEN** 根线程使用服务 A，授权分支切换到 B，随后在 B 上普通派生，再独立授权返回 A
- **THEN** 完整回放和元数据回放依次得到 A、B、B、A。根记录和继承前缀保持原样，缺少祖先文件仍可验证整条链

#### Scenario: 拒绝伪造或缺失的服务转换信息

- **WHEN** 任一完整标记缺少服务字段、使用旧结构或未知转换值，或以同服务声明改变地址标识、以授权转移声明保留同一服务标识
- **THEN** 即使各行 checksum 和前缀摘要有效、后续有合法标记或待修半行，仍拒绝回放和索引该线程，禁止修复、接管或发起请求

### Requirement: SessionStart facts bind execution and delivered context to their real owners

系统 SHALL 使用唯一当前的 `session_start_hook_planned`、`session_start_hook_started`、`session_start_hook_finished` 和 `session_start_hook_closed` 四种记录，每种具有专属 typed constructor、strict decoder 与 validator。startup/resume 记录 SHALL 绑定当前 Session、实际线程及该次激活首个符合条件的真实 TurnID。原生前缀分支继承已关闭的 SessionStart 事实并保留原归属。独立摘要起点不继承该事实，即使尚无用户输入，同步和异步均只可按实际首轮 `resume` 激活。导入及独立生成都不能触发 `compact`。compact 记录的 envelope MUST 省略 `turn_id`，typed target SHALL 绑定 CompactionID、scope、确切的成功 checkpoint 记录序号与来源摘要。自动压缩的真实 turn 和 sample index 保留在 scope 中。每个初始回合或成功压缩最多一个匹配计划。startup 只属于根线程，在一份 journal 中最多出现一次，只能在尚无已提交 initial 输入且无在先 resume 计划时出现。未接纳计划或输入的较早取消回合不消耗启动机会。恢复事件的实际激活由宿主保证，回放验证可由 journal 证明的顺序和绑定。

计划 SHALL 绑定目标、触发来源、有序冻结声明引用及计划摘要。计划和每项 started 必须在独立有序批次 Sync，started 按声明顺序唯一接纳，finished 必须与该序位的真实准入匹配。finished 保存安全运行统计，只有成功、清理确定且已授权的 model 输出可附带单项精确模型包装的字节数和摘要。计划、started、finished 和不含交付的关闭 MUST NOT 保存命令、信任响应、stdout/stderr、候选正文、绝对工作目录或秘密。无法确认执行或持久化时 SHALL 停止后续接纳，并用可验证的已有前缀留待收口。

关闭 SHALL 是封闭联合。applied MUST 保存有序接受的声明关联、最终包装的字节数与摘要，以及唯一一个 Provider-native `session_start_context` envelope。实际正文只存于该原生 envelope。startup/resume 的 applied 关闭只能作为 `[session_start_hook_closed(applied), turn_inputs_committed(initial), provider_native_commit(user_inputs)]` 连续三项中的首项。仅当同批先交付 async_hook_context 时，其批次位置改为 index 1。两种初始批次的全部记录必须同一活动 turn。compact 的 applied 关闭 SHALL 单独成批，且不写入输入关联或 sample usage。两条路径均以真实关闭序号为原生位置，回放 MUST 核对声明次序、finished 候选摘要、提交角色、相关身份和确切原生包装。无交付的终态 SHALL 单独成批，只含安全计数、关联与状态码。已应用的有序关联 SHALL 精确等于 eligible finished 候选中符合合计限额的最长前缀。回放 MUST 对账执行预算导致的未运行后缀及跳过处置，拒绝非最长前缀、补选后缀或在取消和不确定状态下使用候选。无同步匹配和非交互跳过不产生 SessionStart 专属事实。

startup/resume 计划只可在首次真实输入提交之前、该边界的自动压缩及其后置检查已收口之后保存。compact 计划只可紧邻无需同步 PostCompact 实际运行的成功 checkpoint，或该 checkpoint 允许继续的 PostCompact 关闭。已有 PostCompact 计划时不得绕过关闭。取消、结果不确定或仅为恢复收口的后置关闭都不能成为新 compact 计划的前驱。尚未关闭的 SessionStart 前缀 MUST 不允许新的压缩、普通输入、工具或 sample 事实越过；完整匹配的 applied 批次是同时关闭与提交的唯一例外。合法中断的活动前缀只能处于 journal 尾部。compact 阶段的消费必须早于后续 Stop 或工具待交付分支。applied SHALL 更新当前原生修订和实际最后序号，包括只生成目录元数据的回放。回放为恢复提供封闭的本地结算证据，并拒绝伪造、重复、错配或越序的完整记录。

在将 EOF 处的未完成批次当作可修复尾部前，完整行 SHALL 校验新事实的固定批次形状与已读取前缀。计划、started、finished、非 applied 关闭及 compact applied 均为 index 0 的 singleton。激活 applied 为三记录批次的 index 0 或以 async_hook_context 开头的四记录批次的 index 1，已出现的后续完整行须使用正确事件、索引和真实 turn。根记录的 `parent_thread_id` 和 compact 的外层 `turn_id` 不允许以显式空值出现。编码尺寸预检 SHALL 按实际批次 arity 与各记录位置计算完整信封和整批额度。

#### Scenario: Distinguish a torn activation batch from a forged singleton
- **WHEN** EOF 截断合法激活的三记录批次，或完整 compact applied 以合法 checksum 冒充未完成的多记录批次
- **THEN** 前者只允许回滚整个尾批，其先前确定事实仍可恢复。后者报告损坏并保留所有原字节

#### Scenario: Reject late or repeated startup
- **WHEN** 首个真实输入已经提交、已有 resume 计划或出现重复 startup 计划
- **THEN** 拒绝新 startup 事实。仅有早先取消的空回合且符合其余条件时，可接纳首个 startup 计划

#### Scenario: Persist context with genuine initial inputs
- **WHEN** startup/resume 检查取得合格上下文并通过与初始输入的完整候选预检
- **THEN** applied 关闭与真实初始输入 pair 同批 Sync，回放看见独立上下文及保持原 InputIDs 的用户输入，sample index 仍为零

#### Scenario: Commit one compact supplement after observation
- **WHEN** 手动或自动 checkpoint 已安装，适用的 PostCompact 已关闭，compact 检查取得合格上下文
- **THEN** 在下游输入或 native 交付之前保存同锚点的单记录 applied 关闭，使用其序号定位新的原生内容，checkpoint 仍保留原序号

#### Scenario: Reject an inadmissible post-compaction predecessor
- **WHEN** compact 计划绕过该 checkpoint 的 PostCompact 计划，或紧随其已保存的取消、结果不确定或 recovery 关闭
- **THEN** 回放拒绝整个 journal，零 repair、命令运行或追加

#### Scenario: Reject forged delivery with a valid checksum
- **WHEN** 合法编码的记录谎报候选摘要、包装或角色，使用其他 checkpoint 的身份，或在活动计划尚未关闭时越序进入普通事实
- **THEN** 恢复在 repair、append 或网络之前拒绝，并保持原 journal bytes

### Requirement: Independent hook runs have a recoverable execution boundary

当前 journal SHALL 仅为同步或异步 PermissionRequest 及 PreToolUse、PostToolUse、PostToolUseFailure、UserPromptSubmit、SessionStart、PreCompact、PostCompact、Stop 的异步运行使用独立的 `hook_run_started` 和 `hook_run_finished`。每项都有专属强类型构造、严格解码与校验，采用单记录 batch。身份绑定当前 Session、thread、`activation_id`、唯一 run ID、事件、同步或异步模式、真实目标、声明顺序、来源快照及声明摘要。目标只含对应事件的有界关联，不伪造 turn、调用或采样。started 必须 Sync 后才可执行，每次准入至多一个同身份 finished。finished 保存来源、封闭结论、适用的安全统计及合格反馈的规范字节数和摘要。未准入不伪造运行，未送模不保存正文。恢复只准据悬空 started 结算未知，不能构造退出、已清理或授权证据。

`hook_run_started` 的 `identity` 记录事件、目标、计划摘要、模式、序位及 run ID，`reference` 保存命令声明的安全身份，审批额外绑定 `approval` 中的请求、候选指纹与本次委托标志。`hook_run_finished` 按 `activation_id` 与 `result.identity` 引用原准入，`result.origin` 区分执行和恢复。仅合格的非空正文写入非零 `feedback_bytes` 和对应 `feedback_digest`。交付凭据的 `sequence` 指向 started 所在的真实日志序号，按准入顺序比较，与完成顺序无关。

运行引用真实回合或自动压缩时，准入身份 SHALL 与对应 `turn_started.activation_id` 一致。手动压缩和独立分支摘要均没有回合，运行必须绑定实际 CompactionID、手动作用域和准入实例的 `activation_id`。同一次压缩的独立运行归属同一实例。结束和恢复结算均保留准入身份，不能改绑到写入时的活动回合或新实例。

同一实例的 startup 或 resume 只可绑定首个符合条件的真实对话。同步计划已接纳或首批输入已提交后，不得在该实例的其他回合重新激活。异步激活必须已有该回合的初始输入，来源与已确认的同步计划及同组声明一致。对同一事件和目标，已准入的后台声明序位严格递增，未受信或未取得名额的项可以形成空位。同一来源的同一声明不得以更换序位的方式重复准入。

#### Scenario: Preserve the activation boundary after manual compaction

- **WHEN** 恢复的会话在首条输入前完成手动压缩，异步 SessionStart(compact) 返回获准的正文，随后同一实例提交 resume 与初始输入
- **THEN** 可在同一批中先交付后台增量，再交付激活上下文和输入。若接收回合已改属另一实例，完整批与可见残批均在修复前拒绝

同一 writer MUST 仅在完整业务批次之间的安全点写入。同步 PermissionRequest 使用审批前的专属位置。除上述异步 PreCompact 启动外，未关闭的同步检查前缀、独立分支摘要生成、压缩及 checkpoint 到适用的 PostCompact 和 SessionStart(compact) 的紧邻链不得穿插独立记录。独立分支摘要的 `fork_summary_finished` 后如仍有该次 `hook_run_started` 未结清，只允许对应运行按原准入身份依次结束，或文件到达可恢复的合法尾部。不得插入新回合、改名、分支或无关操作。其他运行的结果可跨普通采样或回合迟到，保护区间结束后按原身份结算。空闲时由同一 writer 及时结算，无须下一条输入。分支不得切开独立运行。

完整的独立记录 SHALL 更新物理尾部的序号和 checksum。在线、恢复、目录及离线回放须分别跟踪实际已提交尾部与最后业务状态，不能因异步尾行误判当前活动回合损坏或已结束。独立记录不推进原生修订、sample、usage、工具状态或权利，也不改变既有业务前驱。

Notification、SessionEnd、Interrupt、StopFailure、PreModelRequest 和 PostModelRequest 在所有支持的模式下 MUST 只使用当前激活实例的内存准入和安全诊断。不得为这些观察写入运行记录、原生增量、占位或补偿记录，也不得改变目录活动时间或排序。恢复不重建这些观察。

#### Scenario: Preserve an active turn across a late result
- **WHEN** 回合 A 的异步检查在同实例回合 B 已开始后结算，结束记录为崩溃前最后一行
- **THEN** 各回放路径均接受实际尾部序号，保留 B 的中断状态和原生前驱。A 没有第二次终态，B 不继承 A 的运行

#### Scenario: Keep an idle observation out of the journal
- **WHEN** 已关闭普通回合的实例仅触发空闲 Notification 或退役 SessionEnd
- **THEN** journal 字节、最后提交序号及重建后的目录排序均不变。伪造其独立运行记录的完整行在修复前拒绝

#### Scenario: Reject a misplaced or duplicate result
- **WHEN** 完整的结束行缺少同目标启动、重复使用 run ID、错配激活实例或插入受保护前缀，即使校验和有效且另有半行
- **THEN** 在修复、补偿或执行前拒绝完整历史，原文件保持原样

#### Scenario: Settle late results without advancing a sample
- **WHEN** 已准入后台任务在普通回合结束后完成
- **THEN** 以原目标在同一激活实例安全点记录结果，不重开旧回合、不新增 usage 或原生正文

## ADDED Requirements

### Requirement: Fork summary generation has exactly one non-installing source terminal

`fork_summary_started` 与 `fork_summary_finished` MUST 各为独立的单记录 batch，归属源 Session 和当前线程，无外层 turn 或 parent。仅在已有已提交输入、无活动回合、无待收口运行且无其他独立操作的完整边界允许开始。元数据与正式回放均须按 `context/fork-summary` 排除已覆盖全部对话的 checkpoint。按本文件含继承段的真实原生提交位置和增量种类判断，不能只比较修订号。开始 payload 仅含 `compaction_id`、`scope`、`source`、`pre_compact`。使用新的 CompactionID，与同日志所有生成及切窗操作共同去重。作用域严格为 manual，原始重点为空。独立生成与切窗的来源均按 `provider/native-history-persistence` 的同一当前编码验证 family、wire、model、修订、前驱与有效内容 digest。普通提交为 N、已安装 checkpoint 为 C、初始摘要计数为 I 时，来源修订分别为 N 和 N+C+I。首次本地 checkpoint 前的摘要起点须匹配 `previous.imported_sha256`，之后只认最近本地安装的 checkpoint。开始必须先 Sync，才允许执行检查和发出源请求。

开始之后直到终态只允许该次合法有序的 PreCompact 事实和已准入的异步 PreCompact 启动。终态 SHALL 只含匹配的 `compaction_id`、`scope`、封闭的 `outcome`、`usage_state` 和对应分支的必需字段。

- `generated` 要求合法放行、`summary_sha256` 和 `observed`，禁止错误码。哈希为未包装正文原始 UTF-8 字节的 SHA-256，64 位小写十六进制。
- `failed` 要求匹配前置决定、预算、网络、超时、响应或会话失败的现有封闭 `code`，不接受未缩减、取消或中断码。前置阻断不得有模型用量。
- `cancelled` 要求 `code=compaction_cancelled`，不覆盖已经记录的阻断或失败决定。`interrupted` 只供恢复合法的未完成前缀，要求 `code=compaction_interrupted` 和 `unavailable`。除生成成功外均禁止正文哈希。
- `observed` 必须同时含 `usage` 和 `provenance`，按源协议复算并逐项相等，`provenance` 严格限 `provider`、`wire`、`payload` 三个必需字段，原生计量 payload 至多 64 KiB，不接受普通提交的 `async_delivery`。`unavailable` 禁止二者出现。失败、取消按是否取得可信计量区分，未获得完整可信响应不得推测。禁止保存正文、完整生成响应、目标配置、凭据、授权或推理。

写入及回放 MUST 共同执行下表，按前缀可验证的决定、错误码和计量状态交叉约束。没有持久化的网络过程不能靠猜测补齐。除恢复中断外不允许绕过未闭合的同步门禁。基础预算不通过不得开始，目标容量失败不回写或改写本终态。

| 真实前缀或结果 | 允许的终态及 code | usage_state |
| --- | --- | --- |
| 配置 invalid | failed，hook_config_invalid | unavailable |
| planned 已决定不放行 | 与已验证决定同码。compaction_cancelled 对应 cancelled，其他对应 failed。compaction_budget_exceeded 和 compaction_budget_unknown 仅允许有追加重点的合法预算决定 | unavailable |
| none 或完整允许，未取得可信响应的请求失败或超时 | failed，compaction_request_failed 或 compaction_timeout | unavailable |
| none 或完整允许，响应无效 | failed，compaction_invalid_response | 未获可信终态时 unavailable，完成后才发现正文不可用时 observed |
| none 或完整允许，确定会话故障且 writer 仍可写 | failed，session_failed | 依实际可信计量分别为 unavailable 或 observed |
| none 或完整允许，用户取消或成功 | cancelled 或 generated，按上述各自字段 | 取消按实际可信证据，成功必须 observed |
| 恢复合法未闭合前缀 | interrupted，compaction_interrupted | unavailable |

放行后禁止任何 Hook 错误或预算码。始终禁止 compaction_no_reduction。Sync 不确定不得再写一个失败终态。

终态必须与开始种类一一配对，不能用切窗压缩的终态代替或反向代替。不推进普通原生 ordinal、窗口修订、有效 checkpoint、任务或采样计数。已有终态禁止重复结算。Sync 结果未知时停止写入和新副作用。合法未完成前缀按 `session/resume` 只在源端收口。

#### Scenario: Generation and installation cannot be interchanged

- **WHEN** 同一来源的两个操作类型混用成功或失败终态、共用 ID、在生成期间夹入普通事实，或用未授权生成的用量伪造完成
- **THEN** 在修复、补偿和联网前拒绝，不切窗、不发布分支

#### Scenario: Cancellation does not erase already observed usage

- **WHEN** 已取得完整可信生成，取消先于成功提交接纳或晚于该接纳到达
- **THEN** 前者按取消保存可信计量。后者等待实际写入结论，已 Sync 的生成仍只计一次，不追加取消记录，两者均可放弃未授权正文

#### Scenario: Reject impossible generation failures before tail repair

- **WHEN** 外层校验正确且尾部另有半行，但已放行后记录预算失败、检查拒绝却有 observed、计量来源含 async_delivery 或同一决定使用不同失败码
- **THEN** 完整回放在修尾、补记或网络前拒绝，原始文件字节不变。不得沿用切窗失败的宽松组合

### Requirement: A summary branch has a self-contained non-root origin

`thread_summary_forked` SHALL 只允许作为完整独立首批的唯一记录，`seq=batch_id=batch_size=1`、`batch_index=0`。沿用源 SessionID，新 ThreadID 与有效直接父 ID 及真实根 ID 均不同，外层 parent 必需且为源 ThreadID，父可以是根，turn 缺席。时间为本分支创建 UTC 时间。后续按当前 thread 从 2 递增，不把父日志的位置当成本文件的序号或原生 ordinal。以此起点继续原生派生时不得重用本文件已经出现的身份或已知根、直接来源 ID。

payload MUST 恰含下列字段，全为必需。

- `root_thread_id`、规范绝对 `creation_cwd`、`provider`、`provider_wire`、`model`、`service_id`、`title`。按目标绑定及根元数据同等规则校验，标题为 `Summary branch`。
- `source_provider` 为受支持的另一 family。`source_seq`、`source_bytes` 取最终已验证的正整数提交位置和字节长度，`source_sha256` 为该范围的完整原始字节（含换行）摘要。三者是本地来源见证，不能替代发布当时对源的复核，事后不依赖父文件。
- `origin` 仅允许 `checkpoint` 或 `generated`，`compaction_id` 为对应源操作的合法身份。创建时前者绑定当前有效 checkpoint，后者绑定源侧已 Sync 的生成成功事实，不能据此在目标合成一次压缩或新授权。
- `summary_sha256` 为审阅原文的 SHA-256，两个哈希均为 64 位小写十六进制。`native_summary` 为单个目标原生 JSON 对象。Messages 使用一条 `role=user` 且 `content` 仅含一个 `text` block 的消息。Responses 使用一个 `type=message`、`role=user` 且 `content` 仅含一个 `input_text` part 的 item。两者的 text 都是同一可逆历史参考包装，正文只存一次。按 `provider/native-history-persistence` 校验类型、边界、内容与哈希，不接受夹带原生推理、任务段、指令、扩展字段或源消息。初始窗口修订为 1、普通原生提交为 0。元数据回放校验结构及基础关联，不能作为跳过正式原生验证的依据。

三种新增记录均 SHALL 遵循唯一当前强类型构造、严格解码、校验、大小与 checksum 规则。包括完整行中非法批次、缺失、多余、重复、null、错配身份或版本字段均拒绝。摘要首行缺失、不完整或失效不得修复成根或从父、索引或其他存储推断。已合法起始的后续尾部仍按完整验证与修复顺序处理。

#### Scenario: The first record names a child without copying the parent

- **WHEN** 从连续派生过的源在第 5000 条处授权，目标只有首条记录且找不到父日志
- **THEN** 以原根和当前源为真实根及直接父，按目标服务独立恢复，下一条序号为 2，没有继承输入、使用量或工具执行资格

#### Scenario: Reject an ambiguous or tampered origin

- **WHEN** 摘要首记录和根批次同时出现、首行残缺、家族相同、目标与父相同、正文与哈希不符，或合法外层混入额外 native item
- **THEN** 禁止作为有效目标发布或恢复，不以空根、普通历史或从父重新生成的结果替代

#### Scenario: An imported origin cannot acquire a root startup

- **WHEN** 摘要分支尚无本地输入，首轮以同步计划或仅异步准入声称 startup，或从原生派生标记之后为子线程声称 startup
- **THEN** 即使批次位置和校验正确也拒绝。摘要分支首轮只按 resume 激活，普通分支中真实继承的原根事实不受影响
