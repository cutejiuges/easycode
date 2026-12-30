## MODIFIED Requirements

### Requirement: Session records use one strict unversioned envelope

每条 JSONL record SHALL 使用唯一当前、强类型的 envelope，至少包含单调 seq、UTC timestamp、session/thread/turn identity、event kind、batch 边界、checksum 和受控 typed payload。所有当前 records 均为恢复必需事实；envelope MUST NOT 携带 `required`/`optional` 选择字段，也不得透传未知 kind 或未知 payload 为 opaque Session record。

每个 `turn_started` 的强类型 payload MUST 包含非空 `activation_id`，由实际取得该会话提交权的实例提供。同一实例的各 turn 沿用该身份，恢复、重入同一线程或切换到分支均建立新身份。缺失、空值及旧空对象在 repair 前拒绝。直接替换当前固定 fixture，不添加独立激活记录。激活身份仅供归属校验，不传入模型或稳定缓存前缀。

当前记录词汇中的 `tool_call_ready`、`tool_approval_decided`、`tool_execution_started` 和 `tool_call_result` SHALL 具有专属 typed constructor、strict decoder 与 validator。`tool_call_ready` SHALL 保存 invocation ID、Provider call ID、Provider wire kind、sample/call index、capability，以及与 `Read`、`Glob`、`Grep`、`Patch`、`Write`、`Exec` 、`ReadArtifact`、`Skill`、`Question`、`Task`、`Agent` 或 `MCP` 匹配的完整 typed input；`tool_approval_decided` SHALL 保存 request/invocation identity、candidate fingerprint、typed outcome、decision_source 及仅适用于 hook 来源的封闭关联凭据、仅适用于 deny 的有界反馈与不含绝对路径、正文、环境值或命令输出的安全 metadata；`tool_execution_started` SHALL 引用同一 invocation 并表示 executor 接收线性化点；`tool_call_result` SHALL 保存终态 status、稳定 code、完整有界模型 preview 与 capability 对应的非敏感 typed metadata。Exec metadata SHALL包含相对workdir、exit/timeout/cancelled/truncated状态、duration、stdout/stderr计数及各流 typed 保存状态与 descriptor 和必需预算元数据，不得包含PID、绝对路径或环境。工具 records MUST NOT 保存 input revision、result codec revision、执行器额外采集的完整 base/final 文件快照、完整 diff、临时文件路径或可执行 Provider wire item。

Session envelope MUST NOT 包含 schema_version、payload_version、canary、format revision 或同义版本标记，不得按版本选择 decoder。completed sample 的 Provider entry 仍作为 native commit 并紧邻配对 `sample_usage`；tool results 编码为 tool-output native commit 时不生成 sample usage。高频参数 delta、approval request/焦点/按键、命令输出progress、elapsed tick、UI 状态和文件系统瞬时信息 MUST NOT 进入 JSONL。

Write 的必要 typed input SHALL 保存 file_path/content，并与原生调用参数一致；该 content 是调用事实，不是额外采集的磁盘文件快照。Write result SHALL 只保存冻结的有界摘要与 typed metadata，不回显正文。Read observation、目录/file identity、暂存路径与 grant MUST NOT 保存。

当前词汇 SHALL 增加 tool_hook_gate_planned、hook_execution_started、hook_execution_finished、tool_hook_gate_decided；四类事实均使用当前 envelope、真实 turn 与封闭 Hook target 身份（工具目标仍必须含真实 invocation/capability）及各自 typed constructor/strict decoder/validator，不能以 opaque payload、optional record 或版本字段代替。同步计划只保存有序 1..8 个声明的来源种类与身份、revision、Hook id、命令 fingerprint、timeout、匹配能力、披露策略及 plan digest；started/finished 保存匹配 ordinal 与 HookRunID。finished SHALL 保存封闭 status/code、exit known/value、timeout/cancelled、输出字节数、cleanup confirmed 及 execution/recovery origin；决定保存聚合状态、完成数量和适用时的阻断 ordinal。同步运行保留可验证的权限建议、强制人审或拒绝结果和适用的上下文长度及摘要，不保存可复用授权。

新增事实 MUST NOT 保存完整 command、配置路径、stdin、stdout/stderr、未授权自由文本 reason、绝对 cwd、环境实际值、PID、信任响应或 grant。Stop continued 决定可按 extension/stop-hooks 保存已授权、有界且有来源的规范模型反馈，并与后续唯一 native 交付的角色、来源和最终字节交叉验证。SessionStart 的实际交付正文只出现在 applied 关闭记录嵌入的 Provider-native envelope 内。同步 PreToolUse 的获准正文仅在符合条件的原工具结果段和原生输出保存。同步 UserPromptSubmit 附件及 async_hook_context 正文仅在实际交付的各自原生 payload 中保存。其他计划、准入、执行统计及未交付关闭记录不得承载正文。source revision、fingerprint、plan digest 是内容关联，不是格式版本。无匹配时没有 Hook facts 是合法当前路径。下文八类既有事件的专属计划、序位、匹配与终态只针对同步项。仅匹配异步声明不构造同步计划、决定或占位执行，这八类事件的异步运行另按独立事实校验；实际存在的新 facts 全部是必须理解的恢复事实。

#### Scenario: Encode the current record vocabulary
- **WHEN** 一个 root thread 完成包含 Read、Glob、Grep、获批 Patch 与获批 Exec 的 Tool Loop
- **THEN** JSONL 复用同一当前 envelope 记录 metadata、turn 边界、sample commits/usages、四类 ledger records 和 tool-output commit
- **THEN** 每个已知 kind 均由唯一当前 typed codec 校验

#### Scenario: Encode the initial record vocabulary
- **WHEN** 一个root thread完成包含搜索、Patch与Exec的当前Tool Loop
- **THEN** 当前envelope记录全部恢复必需facts，且不存在optional或版本分派字段

#### Scenario: Encode a denied patch
- **WHEN** 用户拒绝一个需要 approval 的 Patch
- **THEN** journal 在该 call slot 保存 matching approval decision 与 denied result，且不存在 execution-started record
- **THEN** approval overlay、完整 diff 和按键不会写入 journal

#### Scenario: Encode a denied command
- **WHEN** 用户拒绝一个需要approval的Exec
- **THEN** journal在该call slot保存matching approval decision与denied result，且不存在execution-started record或进程信息

#### Scenario: Reject an unknown record
- **WHEN** 程序读取 checksum 合法但 event kind 未知或 payload 不满足当前字段结构的 record
- **THEN** loader 在 repair、append、executor 和 Provider 副作用前失败
- **THEN** payload 不进入日志、错误或 optional 透传列表

#### Scenario: Preserve an unknown optional record
- **WHEN** journal包含旧开发期`optional` record或当前程序未知的record
- **THEN** loader不再保留或忽略它，而是在任何副作用前拒绝整个journal

#### Scenario: Represent multiple samples in one turn
- **WHEN** Tool Loop 在同一 turn 记录多次 Provider samples
- **THEN** 每个 sample 按 seq 追加配对 native commit 和 sample usage，无需改变当前 envelope

#### Scenario: Represent multiple samples in one future turn
- **WHEN** Tool Loop在同一turn记录多次Provider samples
- **THEN** 每个sample复用唯一当前envelope和codec，并保持seq与usage配对

#### Scenario: Commit a tool result before the next sample
- **WHEN** 当前 tool results 已 durable 且下一 sample 尚未发起
- **THEN** tool-output native commit 单独持久化且不伪造 sample usage
- **THEN** 恢复无需重复文件或进程I/O即可补齐或验证输出

#### Scenario: Commit a future tool result before the next sample
- **WHEN** 当前tool results已durable且下一sample尚未发起
- **THEN** tool-output native commit单独持久化且不伪造sample usage
- **THEN** 恢复无需重复工具I/O即可补齐或验证output

#### Scenario: Keep native tool pairs separate from execution state
- **WHEN** sample native commit 包含原生 function、custom 或 tool-use calls
- **THEN** Provider codec 保留原生内容与 wire kind，而 ready/approval/started/result 状态只由独立 typed ledger records 表达

#### Scenario: Keep native tool pairs separate from approval and execution state
- **WHEN** sample native commit 包含原生 function、custom 或 tool-use calls
- **THEN** Provider codec 保留原生内容与 wire kind，而 ready/approval/started/result 状态只由独立 typed ledger records 表达

#### Scenario: Preserve a future native tool pair without conflating execution state
- **WHEN** sample native commit包含原生tool calls
- **THEN** Provider codec保留原生内容，而当前typed ledger独立表达approval与执行状态

#### Scenario: Persist the requested Write content only
- **WHEN** Write ready 与 result 写入当前 journal
- **THEN** ready 包含完整必要参数，result 只含有界摘要与结果 metadata
- **THEN** 不另写磁盘旧文件、Read observation、approval preview 或暂存资源名

ReadArtifact result SHALL 保存冻结页 preview、artifact ID、实际 offset/next_offset、stored EOF 和 source_complete；不得保存宿主路径。Exec 保存状态 MUST 是必需当前字段，complete/partial 必须匹配合法 descriptor，not_needed/unavailable 不得伪造引用。

#### Scenario: Reject inconsistent artifact metadata
- **WHEN** checksum 合法但 descriptor 的 thread/invocation/stream、digest、长度或状态与结果不一致
- **THEN** 当前 decoder/replay 拒绝记录，不访问 artifact 或修改 journal

Session envelope SHALL 不携带格式版本字段；Provider native/checkpoint 同样不带格式版本字段，按自身封闭结构与原生语义校验。当前字段结构不合法时在 repair/append 前失败关闭，不保留兼容 reader。新增 turn_inputs_committed 必须使用强类型 payload，仅含 initial/steering placement、target_sample_index 与有序非重复 InputIDs；不含正文、RequestID 或 UI 状态。真实用户正文及其获准附件仅由同 batch native user_inputs 保存，输入 batch 不产生 sample_usage。

#### Scenario: Persist input identity without duplicating text
- **WHEN** 一组初始或中途用户输入提交
- **THEN** journal 原子记录输入关联及 native 正文，纯接收/排队/claimed 状态不进入 Session

每个 tool_call_result SHALL 保存必需 typed 预算元数据：分配上限、最终 preview UTF-8 bytes 与封闭处理原因；validator 核对实际 bytes、能力上限与保存归属。搜索 metadata SHALL 只保存有界模型所见 matches、统计/覆盖原因与 search_result 保存状态/引用，被预览省略的正文不得另藏于 metadata。缺失预算字段或旧 reservation shape MUST 失败关闭，不提供双 reader 或 resume 原地迁移。展示条目/分组/正文副本 MUST NOT 成为新 Session records；headless 外部 JSONL v1 保持独立且不变。

#### Scenario: Reject inconsistent result budget
- **WHEN** checksum 合法但记录实际 preview bytes 超过声明 allowance 或缺失预算字段
- **THEN** strict decoder/replay 在恢复副作用前拒绝，不按新策略补齐字段或裁剪正文

当前词汇 SHALL 增加 compaction_started、compaction_completed、compaction_failed；它们使用同一 envelope 的 session/thread 身份、空 TurnID 与 payload 内独立 CompactionID 和必需强类型 scope。manual scope 不含普通 turn 关联；auto scope 包含真实 turn_id 和 target sample_index，completed checkpoint 保存同一 scope；scope 缺失、未知 trigger 或关联错配必须拒绝。每个新 kind MUST 有专属构造/strict decoder/validator，不添加 optional record、任意 payload 或展示状态。普通 turn 身份规则不放宽。系统只保留唯一当前无版本字段结构；缺少 scope 等必需字段或含非法附加版本字段时在 repair/append 前拒绝，不提供版本门禁、迁移或兼容 reader。

#### Scenario: Encode a scoped compaction fact
- **WHEN** 压缩事实写入 journal
- **THEN** payload 含合法 CompactionID，TurnID 为空，不复制 RequestID、排队输入、spinner 或摘要 delta

#### Scenario: Reject superseded current fixtures
- **WHEN** journal 使用 非法附加版本字段、缺失必需 scope 字段的记录，或 native/checkpoint 包含非法 payload_version 字段
- **THEN** 在 repair/append/网络前失败关闭，不保留旧 reader，不迁移既有 bytes

提问 SHALL 复用 tool_call_ready、tool_execution_started 与 tool_call_result，不新增问卷 UI/回答 admission record 或 approval_decided。ready 保存完整题目/选项和对应 Provider call；result 保存完整冻结回答 preview 与必要的强类型关联/计数 metadata。模型预填答案、未知字段、非当前 shape、题目/回答错配及超限内容必须拒绝。答案正文不额外复制到 Catalog 快照、diagnostic 或 telemetry；焦点、按键、未提交文字和临时 request identity 不成为恢复事实。

#### Scenario: Persist a question without approval
- **WHEN** 用户提交一个合法问卷
- **THEN** 当前唯一记录结构保存 ready/started/result 和匹配 native outputs，不出现该调用的 approval record 或 UI 草稿

#### Scenario: Encode a complete hook gate
- **WHEN** 合法检查在一个真实 mutation 调用前完成
- **THEN** 四类 facts 使用同一当前 envelope 与独立 typed payload，保留调用身份和检查顺序，不保存脚本输入输出正文

#### Scenario: Reject an unrecognized hook shape
- **WHEN** Hook record 缺失当前必需字段、包含版本标记、未知 kind 或 raw output
- **THEN** strict 校验在 repair/append/副作用前失败，不跳过记录或使用历史 reader

当前词汇 SHALL 增加 turn_stop_hook_planned、turn_stop_hook_decided，复用带 tool_call/turn_stop 目标联合的 Hook started/finished；每个当前 kind 都具有 typed constructor/strict decoder/validator。Stop 计划为 checks/unavailable 封闭联合，包含真实 turn/sample、续轮次数、digest，以及有序声明引用（含 Stop 事件及 none/model 披露策略）或明确来源/匹配错误，不保存命令或伪 invocation。决定包含同 target/plan、processed、disposition/code、origin 与续轮计量；仅 continued 含冻结模型文本及来源/bytes/digest。旧 invocation-only 运行身份直接失败，不增加格式版本、optional record 或兼容 reader。

#### Scenario: Encode a current stop target
- **WHEN** 成功无 calls sample 进入 Stop 检查
- **THEN** 当前 typed facts 使用真实 turn/sample target，无 tool capability、Provider call ID 或假 invocation

#### Scenario: Reject unapproved text in a stop fact
- **WHEN** plan/运行统计或非 continued 决定含脚本原文，或反馈缺少 model 来源/预算
- **THEN** 当前 decoder/replay 在 repair/append 前拒绝，不透传正文

任务进度 SHALL 复用 tool_call_ready、tool_execution_started、tool_call_result 与匹配原生调用/outputs，不新增任务 UI、折叠、按键、进度 tick、独立任务文件或 approval records。ready 必须保存 tool.TaskInput 的语义 facade profile 及完整规范 domain.TaskUpdate；success result 必须含完整同一 domain 更新的 typed metadata 和至多 1 KiB 固定格式英文计数确认 preview，失败结果不得携带 applied state。原始 Task 参数与 ready 的 Provider/profile/内容必须交叉验证；更新内容作为恢复必要业务事实保存，不复制到 Catalog 快照、diagnostic 或 telemetry，不采集文件正文或环境数据。

任务输入 SHALL 是有界封闭结构，采用两家严格字段契约及同一规范快照。输入 raw bytes 与规范快照各最多 64 KiB；全部文字合计最多 16 KiB，最多二十项，其余字段/状态/文本约束遵循 tool/task-progress。metadata 不因 preview 只报告计数而丢失列表，也不能借 metadata 接收超限或部分成功更新。source result_sequence 由实际成功 result 的 record sequence 推导，不能由模型或构造调用者预领、覆写。

#### Scenario: Persist task progress through the existing ledger
- **WHEN** 合法 TodoWrite/update_plan 完成完整清单替换
- **THEN** 当前唯一结构保存 ready、started、success result 和 matching native outputs，metadata 完整保留规范更新，不出现 approval 或 UI records

#### Scenario: Reject a task result that hides or invents applied state
- **WHEN** checksum 合法但 success 缺少完整规范更新、内容与 ready 不同，或 error/cancelled/outcome_uncertain 携带 applied state
- **THEN** 当前严格校验拒绝，不把简短确认 preview 当成可替代的清单来源

### Requirement: Replay validation enforces record state transitions

Loader 完成字节、envelope 和 batch 校验后，ReplayPlanner SHALL 在创建 Provider Conversation 前对全部当前 typed records 执行语义回放。首个 batch MUST 恰好属于以下三种起点之一。根日志以 `session_meta` 和 root `thread_meta` 同批起步，摘要分支用独立 `thread_summary_forked` 起步，私有子日志用独立 `subagent_created` 起步。三者互斥且不可再现。第一种由根起步，后两种直接建立各自受限的非根线程。私有子日志禁止换段，必须符合本规格的子线程状态约束。同一已验证线程段最多有一个活动 turn。其后仅原生继承标记 `thread_forked` 可以换段，且仅可置于已有提交用户输入、所有 turn、工具调用与原生 outputs、Stop、Compaction、分支摘要生成、PostCompact、SessionStart 与独立 Hook 运行生命周期均已闭合的边界，且标记 MUST NOT 关闭、补偿或重新开始此前操作。只有最终线程段的合法活动尾部可生成恢复计划。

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

### Requirement: Current record schema exposes typed construction and decoding

每个当前已知 Session `event_kind` SHALL 具有专属强类型 draft constructor、strict decoder 和 validator。公共 record draft、writer、replay 和 lifecycle 接口 MUST NOT 接受或返回无约束动态值；构造和解码都 SHALL 拒绝字段缺失、未知字段、尾随 JSON、非法附加版本字段和不满足当前语义的 payload。业务类型和构造器不得用版本后缀复制当前 schema，decoder registry 不得以 payload version 选择实现。

所有当前 record codecs SHALL 深拷贝 preview/input/feedback 等可变 bytes，并验证 identity、wire kind、index、candidate fingerprint、decision、status 与大小边界。本变更 SHALL 一次性重写仓库开发期 fixture，以一套固定当前 fixture 覆盖 text turn、异构并行读取、获批/拒绝 Patch、获批/拒绝/中断Exec、exclusive 屏障、各崩溃补偿与损坏拒绝；实现不得保留旧 Provider payload reader、旧 Tool revision reader、optional record 分支、旧 fixture 兼容或混合 revision 恢复路径。

当前固定 fixture SHALL 覆盖 Write 创建/覆盖成功、准备失败、拒绝、ready/allow/started/result 中断与混合 exclusive 顺序。新增 Write 使用唯一当前 input/result 联合并严格验证当前字段结构；不得给旧 shape 增加 optional 分支。

#### Scenario: Construct every tool record through a typed API
- **WHEN** 调用方创建 Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question、Task、Agent 的 ready、approval、execution-started 或 result draft
- **THEN** constructor只接收与kind和capability匹配的当前强类型值并立即验证
- **THEN** draft不能被改造成capability、wire kind与payload不匹配的record

#### Scenario: Construct every current record through a typed API
- **WHEN** 调用方创建任一当前record
- **THEN** 对应constructor只接收该kind的强类型字段并立即验证当前字段结构与语义

#### Scenario: Strictly decode an approval decision
- **WHEN** checksum合法的approval payload包含未知字段、非法outcome、超限反馈或与allow决定并存的反馈
- **THEN** 唯一当前decoder在replay前拒绝记录且错误不回显反馈正文

#### Scenario: Strictly decode a tool result
- **WHEN** checksum合法的result payload包含未知字段、非法status、超限preview或尾随JSON
- **THEN** 唯一当前decoder在replay前拒绝记录且错误不回显preview正文

#### Scenario: Strictly decode a known payload shape
- **WHEN** 任一checksum合法的当前payload包含未知字段、尾随JSON或非法语义
- **THEN** 唯一当前decoder在replay前拒绝且错误不包含payload正文

#### Scenario: Strictly decode an Exec result
- **WHEN** checksum合法的Exec result包含PID、绝对workdir、环境值、超限preview、未知字段或非法状态组合
- **THEN** 唯一当前decoder在replay前拒绝记录且错误不回显payload正文

#### Scenario: Replay the current immutable tool fixture
- **WHEN** 当前实现加载仓库内固定的含Exec异构Tool Loop fixture
- **THEN** 生产Loader、codec和ReplayPlanner产生预期approval、ledger、顺序、wire kind与native commit摘要
- **THEN** fixture不是测试运行时由当前encoder生成

#### Scenario: Replay the current immutable patch fixture
- **WHEN** 当前实现加载仓库内固定的获批Patch与中断补偿fixture
- **THEN** 生产Loader、codec和ReplayPlanner产生预期ledger、顺序、wire kind与native commit摘要
- **THEN** fixture不是测试运行时由当前encoder生成

#### Scenario: Reject a superseded development fixture
- **WHEN** Loader读取已被本变更替换的envelope、Provider payload或Tool ledger shape
- **THEN** 恢复在repair、append、executor或Provider网络调用前失败，不进入兼容分支

#### Scenario: Reject a mismatched Write result
- **WHEN** checksum 合法但 Write result 带 Read/Patch metadata、错误 wire kind 或缺失当前必需字段
- **THEN** strict decoder/replay 拒绝，不进入兼容路径

#### Scenario: Load fixed Write bytes
- **WHEN** 测试读取仓库保存的 Write current fixtures
- **THEN** 使用生产 loader/replay 验证预期调用、审批与结果；测试运行时不调用当前 encoder 生成 fixture

本变更 SHALL 直接更新唯一当前无版本结构并逐字节固定 Exec 保存状态与 ReadArtifact 的 current fixtures；缺少保存字段的旧开发 shape MUST 在 repair/append 前失败，不保留兼容 reader。

#### Scenario: Load fixed artifact fixtures
- **WHEN** 加载仓库内基础七工具、partial/unavailable 和恢复中断的固定 bytes
- **THEN** 生产 decoder/replay 校验通过；测试运行时不使用当前 encoder 生成输入 fixture

任务 ready/result、更新值、TaskProgressState 及 checkpoint 的 task_progress SHALL 具有唯一当前 typed constructor、strict decoder、validator 和深拷贝。none 只含其判别字段；clear/snapshot 必须含 source(result_sequence、turn_id、invocation_id) 及完整规范更新，分支内容与空/非空列表一致，不接受默认填充、未知字段、重复 member 或版本字段。语义 facade profile SHALL 只存在于工具 TaskInput 输入事实中，用于校验 Anthropic 每项 activeForm 必需、OpenAI activeForm 归一化为空与 explanation 的来源限制；domain.TaskUpdate、TaskProgressState、result 的规范更新、checkpoint 与查询不携带 profile。必须以原始 TaskInput/native evidence 维持两家输入语义验证，不能通过向共享状态复制 profile 或借恢复宽松解码替代。

固定 current fixtures SHALL 覆盖两家任务更新、显式清空、状态回退、两个更新的 exclusive 顺序、ready/started/result 与 native-output 缺口、失败/取消/预算拒绝、合法 none/clear/snapshot checkpoint、来源及内容伪造。checkpoint 的 task_progress 为必需当前字段，替换受影响旧 fixture bytes；不新增版本、兼容 reader、迁移或测试时动态生成历史输入。

#### Scenario: Load fixed task and checkpoint bytes
- **WHEN** 生产 loader/decoder/replay 读取仓库固定的任务正常、中断、清空及 checkpoint fixtures
- **THEN** 当前合法 bytes 验证通过，完整文本/顺序/状态/来源与预期一致；测试运行时不由当前 encoder 生成输入 fixture

#### Scenario: Reject the missing current checkpoint task field
- **WHEN** checkpoint 使用缺失 task_progress 的旧开发 shape，或 clear/snapshot 缺少来源及完整更新
- **THEN** repair/append/网络前失败关闭，不按 none 默认补全、不选择历史 reader

### Requirement: Sample usage is committed atomically with its sample

每个成功 Provider sample SHALL 在一个 durable batch 中依次写入 `provider_native_commit`、`sample_usage` 以及该 sample 的后续边界。无 tool call 的 sample 接纳异步额外采样时，第三条必须为同一目标的 provider_native_commit(async_hook_context)。其余最终候选在无同步 Stop 且来源合法时后续边界为 turn_completed，有同步 Stop 或来源不可判定时为 turn_stop_hook_planned；含可执行 tool calls 的 sample 后续边界为一个或多个按 call index 排列的 `tool_call_ready`，输入联合覆盖 Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question、Task、Agent 与 MCP。整批未执行时后续边界只允许 `tool_batch_rejected` 紧跟同组的 `provider_native_commit(tool_outputs)`。同一 batch MUST 使用相同 session/thread/turn 和 batch identity并获得连续seq；只有整个batch成功Sync后才能确认任一事实或读取Patch目标。

普通工具执行组的 tool-output native commit MUST 在全部对应 result facts 已按 call index durable 后单独提交且不得带 `sample_usage`。`sample_usage` payload继续完整包含五个normalized metrics，不得包含Provider raw usage、价格、请求正文、tool result、approval或diff。

Write 的完整参数 SHALL 在该原子 batch 内验证并保存。多个 Write 的聚合原生记录或 ready record 超过既有上限时，系统 MUST 在任何 workspace I/O 前失败，不扩大通用 Session 限额。

#### Scenario: Commit a heterogeneous call sample
- **WHEN** completed sample按顺序包含Glob、Patch与Read
- **THEN** journal原子追加native commit、sample usage和三个ready records
- **THEN** candidate preparation与executor只在整个batch Sync后才可发生

#### Scenario: Commit a new sample usage batch
- **WHEN** completed sample 不含 tool calls 且无同步 Stop，也未接纳异步续轮
- **THEN** journal原子追加native commit、sample usage和turn completion

#### Scenario: Fail an incomplete usage batch
- **WHEN** 当前尾部sample batch缺少usage、ready或completion中的任一必需record
- **THEN** Loader按既有batch repair规则移除整个未完成batch，不恢复部分history、usage或call

#### Scenario: Fail closed on the superseded development baseline
- **WHEN** Loader读取缺少sample usage或使用旧Provider/Tool payload shape的开发期fixture
- **THEN** resume在repair、append、executor或Provider调用前失败，不保留兼容reader

#### Scenario: Fail an incomplete new usage batch
- **WHEN** 当前尾部sample batch缺少usage、ready或completion中的任一必需record
- **THEN** Loader按batch repair规则移除整个未完成batch，不恢复部分事实

#### Scenario: Commit an heterogeneous call sample
- **WHEN** completed sample按顺序包含Glob、Grep、Read与Patch
- **THEN** journal原子追加native commit、sample usage和四个ready records
- **THEN** 任一candidate preparation或executor只在整个batch Sync后发生

#### Scenario: Commit a call sample
- **WHEN** completed sample按顺序包含两个Read calls
- **THEN** journal原子追加native commit、sample usage和两个ready records
- **THEN** executor只在整个batch Sync后才可接收调用

#### Scenario: Reject usage on a tool-output commit
- **WHEN** journal把tool-output commit与sample usage配对
- **THEN** ReplayPlanner拒绝该状态而不是把output误计为Provider sample

#### Scenario: Reject an oversized Write sample before I/O
- **WHEN** 多个各自合法 Write 的聚合 native commit 超过当前 record 预算
- **THEN** sample 无成功提交，零候选读取与零文件/目录写入

Stop 反馈 native commit SHALL 在 continued 冻结决定后的独立一/三记录交付中保存，不带 sample_usage；检查进程和反馈输入不伪造 Provider 计量。sample 与 plan 成功 Sync/finalize 后即可报告 sample 已保存，但成功 turn usage 只能在 passed/turn_completed terminal batch 确定提交后发布。未接纳异步续轮的无同步 Stop 路径保留已有三记录 batch。

#### Scenario: Commit a candidate without completing its turn
- **WHEN** 成功 sample 无 calls 且已进入 Stop 计划
- **THEN** sample/usage/plan 同批保存，无 turn_completed；后续失败仍保留该 sample usage

可执行组中的任务调用 SHALL 与该 sample 的全部原生 items、usage 和有序 ready facts 原子提交，不因其执行纯内存而提前改变状态。多个各自合法的任务输入聚合后超过现有 native/record/batch 限额时，整个 sample MUST 在任务执行和清单更新之前拒绝，不扩大通用 Session 限额。任务确认 output 不产生 sample_usage，完整更新只在对应成功 result 中建立应用事实。

#### Scenario: Commit a sample containing task updates atomically
- **WHEN** completed sample 按 Read、Task、Write 排列
- **THEN** native commit、sample_usage 及三个 ready facts 同批获得连续 seq，整个 batch Sync/finalize 前任务清单不变

#### Scenario: Reject aggregate task encoding before execution
- **WHEN** 多个合法 Task 调用聚合后超出现有 native commit 或 batch 上限
- **THEN** 不提交部分 sample，不调用任何执行器，不更新任务列表或创建补偿式成功来源

#### Scenario: Confirm a mixed group at one durable boundary
- **WHEN** 一次 sample 先后产生内置调用和多个 MCP 调用
- **THEN** sample、唯一用量与所有 ready 按原顺序同批确认，缺一项或任一实际编码超限均不得准入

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

Notification、SessionEnd、Interrupt、StopFailure、PreModelRequest、PostModelRequest、SubagentStart 和 SubagentStop 在所有支持的模式下 MUST 只使用当前激活实例的内存准入和安全诊断。不得为这些观察写入运行记录、原生增量、占位或补偿记录，也不得改变目录活动时间或排序。恢复不重建这些观察。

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

### Requirement: A private child origin binds to an admitted parent invocation

父 Agent 的 `tool_execution_started` SHALL 同条绑定被准入的 Session、真实根、直接父线程及回合、采样与组内位置、调用和 Provider 身份、原始输入来源摘要、角色、有效配置摘要、子线程 ID 与原结果额度。只允许此能力携带这些附加事实。父准入确认后才可独占发布私有子日志。`subagent_created` 是唯一单条首批，seq、batch_id、batch_size 均为 1，batch_index 为 0，沿用逻辑 Session 与根，使用新子身份，引用父准入的真实序号和规范摘要。起点须与准入绑定的角色、服务 ID、family、wire、模型、有效推理和输出限制、项目 revision 或明确缺省、角色及工具定义摘要相符。禁止把密钥、连接参数、父对话或项目文件正文作为关联字段。父子各自独占写入并持有对应 lease 至最终 Sync 和关闭。全部新增事实须使用严格当前结构与关联校验。

#### Scenario: Retain the immediate invoking branch
- **WHEN** 从已经存在的普通用户分支发起委派
- **THEN** 父关联指向实际调用线程和当时的调用位置，保留真实根。不复制祖先历史、不让渡该父线程的写入权，不覆盖已有子目标

#### Scenario: Reject conflicting identities
- **WHEN** 出现重复子身份、角色错配、缺调用关联、伪造额度、私有起点放入普通路径或普通线程混入私有路径
- **THEN** 在安装、修复及补写前拒绝。无版本字段、空占位或第二条解析路径

#### Scenario: Keep the same lease while publishing
- **WHEN** 发布后取消或另一个进程竞争同一线程
- **THEN** 按真实发布状态确认或阻断。竞争者不能在原写者关闭前加载、修复或追加，未确认耐久时不得启动下一步

### Requirement: A child journal freezes at most one verifiable completion

私有起点后 SHALL 至多运行一个回合。只接受独立的 `turn_started`，其后最多一次 `turn_inputs_committed` 与 `provider_native_commit(user_inputs)` 同批的初始输入对。输入必须是新身份、采样位置 0 且逐字匹配父 prompt 的单条文本，不带附件、异步交付或 Hook 内容。启动后只允许匹配角色的原生历史和已提交采样、用量、受限读取调用及配对、唯一回合终态和其后至多一次独立单条 `subagent_finished`。完成凭据绑定起点、原准入、子回合与终态序号、适用的末次采样引用、状态和错误码、分项计数、归一化用量、耗时、最终预览与预算。只有成功交付正文才有原始字节数。分项计数按四项读取的真实执行准入重算，归一化用量按已提交采样核验，耗时为名额保留到子终态确认的非负毫秒数。该凭据只作子完成证明，唯一父交付为原位置的 `tool_call_result`。已启动且完整结算的父结果必须携带对应子凭据序号和摘要及必要冻结证据。父已有结果后可独立校验并恢复。

#### Scenario: Verify a successful answer
- **WHEN** 子回合已正常完成并准备冻结成功凭据
- **THEN** 核对子原生内容、末次采样身份、终答投影、完整字节数及按原额度裁剪后的预览。已完成但无可交付正文时只能记录投影失败

#### Scenario: Restrict the child grammar
- **WHEN** 私有路径出现分支标记、第二次输入、压缩、普通 Hook、写入、命令、未终结先交付、重复凭据或凭据后追加
- **THEN** 拒绝该日志，不将未确认事实当作可交付结果

#### Scenario: Distinguish startup from a run
- **WHEN** 创建后未提交子首输入即结束，或首输入后发生子取消
- **THEN** 前者不能产生真实执行的完成凭据，父仅能记录已确认的启动失败或取消。后者须先确认原回合终态再冻结唯一结论

### Requirement: Publication and child ownership are unambiguous

父准入确认后才可创建子存储。私有目标 SHALL 独占发布，必须同时防止现有普通、私有线程及同 ID 产物被误接管。取消须等在途发布确定，已发布目标不得按路径回删。状态不明、身份冲突或未能确认移交时必须阻断后续普通执行，保留已持久前缀。

#### Scenario: Cancel a pending publication
- **WHEN** 发布已接收，父中断与目录同步或句柄交接并发
- **THEN** 只清理能证明属于本次的未发布暂存。已确认发布时沿同一 lease 收尾。无法确认时不伪造失败结果、不重试创建

#### Scenario: Protect a reused thread ID
- **WHEN** 新目标与既有线程或产物冲突，或两个命名空间并发创建同一个 ID
- **THEN** 不覆盖、打开执行或清理他人的数据，同一产物目录不得被两个创建者接管

### Requirement: Only valid child outcomes can be frozen

首输入确认前的确定终止 SHALL 仅允许启动失败或取消，禁止 `subagent_finished`。首输入确认后的子失败仅允许 `subagent_run_failed`、`subagent_budget_exceeded`、`subagent_timeout` 或 `subagent_cancelled`，仅最后一项设置 cancelled。子成功回合只可生成可验证的成功正文或 `subagent_no_final_answer`。未准入或无有效子完成的父结果不得伪造完成证明。

#### Scenario: Handle a turn without a committed task
- **WHEN** 私有日志只有起点、另有 turn_started，或首输入确认前出现启动失败终态
- **THEN** 接受合法前缀，不触发子观察，不从缺失输入猜测任务已执行。首输入确认前的本地期限失败按启动失败处理

#### Scenario: Validate receipt contents
- **WHEN** 子失败被描述为成功、超时被改成用户取消、工具计数重复、用量与原生事实不符或父额度与当时顺序不符
- **THEN** 在修复、补写或安装前拒绝，不能以凭据摘要形式合法为由放行
