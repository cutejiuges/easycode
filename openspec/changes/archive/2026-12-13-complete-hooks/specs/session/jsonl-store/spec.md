## MODIFIED Requirements

### Requirement: Session records use one strict unversioned envelope

每条 JSONL record SHALL 使用唯一当前、强类型的 envelope，至少包含单调 seq、UTC timestamp、session/thread/turn identity、event kind、batch 边界、checksum 和受控 typed payload。所有当前 records 均为恢复必需事实；envelope MUST NOT 携带 `required`/`optional` 选择字段，也不得透传未知 kind 或未知 payload 为 opaque Session record。

每个 `turn_started` 的强类型 payload MUST 包含非空 `activation_id`，由实际取得该会话提交权的实例提供。同一实例的各 turn 沿用该身份，恢复、重入同一线程或切换到分支均建立新身份。缺失、空值及旧空对象在 repair 前拒绝。直接替换当前固定 fixture，不添加独立激活记录。激活身份仅供归属校验，不传入模型或稳定缓存前缀。

当前记录词汇中的 `tool_call_ready`、`tool_approval_decided`、`tool_execution_started` 和 `tool_call_result` SHALL 具有专属 typed constructor、strict decoder 与 validator。`tool_call_ready` SHALL 保存 invocation ID、Provider call ID、Provider wire kind、sample/call index、capability，以及与 `Read`、`Glob`、`Grep`、`Patch`、`Write`、`Exec` 、`ReadArtifact`、`Skill`、`Question` 或 `Task` 匹配的完整 typed input；`tool_approval_decided` SHALL 保存 request/invocation identity、candidate fingerprint、typed outcome、decision_source 及仅适用于 hook 来源的封闭关联凭据、仅适用于 deny 的有界反馈与不含绝对路径、正文、环境值或命令输出的安全 metadata；`tool_execution_started` SHALL 引用同一 invocation 并表示 executor 接收线性化点；`tool_call_result` SHALL 保存终态 status、稳定 code、完整有界模型 preview 与 capability 对应的非敏感 typed metadata。Exec metadata SHALL包含相对workdir、exit/timeout/cancelled/truncated状态、duration、stdout/stderr计数及各流 typed 保存状态与 descriptor 和必需预算元数据，不得包含PID、绝对路径或环境。工具 records MUST NOT 保存 input revision、result codec revision、执行器额外采集的完整 base/final 文件快照、完整 diff、临时文件路径或可执行 Provider wire item。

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

Loader 完成字节、envelope 和 batch 校验后，ReplayPlanner SHALL 在创建 Provider Conversation 前对全部当前 typed records 执行语义回放。首个 batch MUST 恰好建立唯一 `session_meta` 与 root `thread_meta`；同一已验证线程段最多有一个活动 turn。分支标记仅可置于已有提交用户输入、所有 turn、工具调用与原生 outputs、Stop、Compaction、PostCompact、SessionStart 与独立 Hook 运行生命周期均已闭合的边界，且标记 MUST NOT 关闭、补偿或重新开始此前操作。只有最终线程段的合法活动尾部可生成恢复计划。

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

分支回放 SHALL 保留各继承事实的原始来源和顺序，保留 Provider 原生输入、样本与工具配对，并按原位置校验 checkpoint 前驱、来源 revisions 及任务 result 的原始 seq、turn 和 invocation 关联。任务当前状态和有效压缩窗口沿用已经验证的前缀并随本线程后续提交推进。工具结果及历史 ReadArtifact 页按其原线程归属验证，继承条目仍可提供已冻结的历史投影。切换记录归属只改变接受当前引用的线程，必须保留继承段已发现的首个引用错误，即使其后的标记和后续记录均有效。运行中的 artifact 授权及清理引用 MUST 仅来自最终线程段内与其线程归属一致的已提交结果。继承记录中的历史批准、运行和结果事实只用于验证已经结束的调用，不能接纳本线程的新副作用或补偿祖先操作。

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

### Requirement: Sample usage is committed atomically with its sample

每个成功 Provider sample SHALL 在一个 durable batch 中依次写入 `provider_native_commit`、`sample_usage` 以及该 sample 的后续边界。无 tool call 的 sample 接纳异步额外采样时，第三条必须为同一目标的 provider_native_commit(async_hook_context)。其余最终候选在无同步 Stop 且来源合法时后续边界为 turn_completed，有同步 Stop 或来源不可判定时为 turn_stop_hook_planned；含 tool calls 的 sample 后续边界为一个或多个按 call index 排列的 `tool_call_ready`，输入联合覆盖 Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question 与 Task。同一 batch MUST 使用相同 session/thread/turn 和 batch identity并获得连续seq；只有整个batch成功Sync后才能确认任一事实或读取Patch目标。

tool-output native commit MUST 在全部对应 result facts 已按 call index durable 后单独提交且不得带 `sample_usage`。`sample_usage` payload继续完整包含五个normalized metrics，不得包含Provider raw usage、价格、请求正文、tool result、approval或diff。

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

任务调用 SHALL 与该 sample 的全部原生 items、usage 和有序 ready facts 原子提交，不因其执行纯内存而提前改变状态。多个各自合法的任务输入聚合后超过现有 native/record/batch 限额时，整个 sample MUST 在任务执行和清单更新之前拒绝，不扩大通用 Session 限额。任务确认 output 不产生 sample_usage，完整更新只在对应成功 result 中建立应用事实。

#### Scenario: Commit a sample containing task updates atomically
- **WHEN** completed sample 按 Read、Task、Write 排列
- **THEN** native commit、sample_usage 及三个 ready facts 同批获得连续 seq，整个 batch Sync/finalize 前任务清单不变

#### Scenario: Reject aggregate task encoding before execution
- **WHEN** 多个合法 Task 调用聚合后超出现有 native commit 或 batch 上限
- **THEN** 不提交部分 sample，不调用任何执行器，不更新任务列表或创建补偿式成功来源

### Requirement: Post hook facts preserve results and explicitly freeze disclosed feedback

唯一当前 Session vocabulary SHALL 使用 tool_post_hook_planned、tool_post_hook_completed，并使 hook_execution_started/finished 的当前身份显式包含事件/plan/ordinal。所有 kind MUST 有专属 typed draft/strict decoder/validator；Pre 的运行统计及未授权字段不能承载正文。本条 plan、前缀、反馈段与终态仅定义同步 Post，不为异步声明保留同步位置。不得新增内部格式版本、历史 reader、optional record 或迁移。

Post plan SHALL 单记录 Sync；有匹配的同步 Pre 时必须在其 continue 后，无同步 Pre 匹配时不要求或伪造 Pre plan/continue，始终位于候选/普通批准前。它保存有序声明引用、披露策略及调用预算 ticket，不保存命令。真实 tool result SHALL 只写一次并先确定 Sync，Post started 单独 Sync 且仅在输入/剩余期限前检通过后接收；started 表示执行尝试准入，不保证 OS 启动成功。每项 finished 与 content/code/empty 反馈选择及预算增量原子保存，中间 finished 独立 batch，最后正常项 finished 与 completed terminal 同批。

terminal SHALL 保存 invocation/route/plan digest、origin=execution/recovery、disposition、code、processed、unstarted_from、suffix_feedback、最终预算事实、绑定最终规范反馈段的 feedback_digest 与绑定完整终态的 digest，不重复前缀正文。有对应选择分支时，N 为该分支长度，processed 等于已 finished 前缀数量，unstarted_from=processed，未启动后缀为 [processed,N)；无后缀时二者=N。completed 要求前缀完整且无 pending started，允许普通错误项，code 为 ok 或最早错误项 code；有选择分支的 skipped 必须存在未启动后缀，适用原因为 hook_input_limit 或 hook_execution_budget_exhausted。route=none 的 skipped 可使用 tool_not_successful、hook_trust_denied、hook_trust_required；success/failure 缺少对应分支的 skipped 使用 hook_event_unmatched。这两类无可运行分支的终态均要求 processed/unstarted_from=0、全部同步 Post started/finished/反馈为空，不要求存在未运行后缀。未启动后缀只写 terminal，不伪造 started/finished/exit/timed_out/cleanup 统计；terminal 可独立 batch 或与尚未保存的原拒绝/取消 result 同批。

当前取消发生在信任阶段、首项前或项间时以 cancelled terminal 收口，原因为 cancelled 或 session_interrupted_before_post_hook；已 started 的取消项必须先有其 cancelled finished，并与 terminal 同批。选择为 none 的信任取消允许 cancelled/cancelled，但没有运行或反馈；success/failure 有对应分支时保留选择并取消检查，缺少对应分支时固定 skipped/hook_event_unmatched，turn 取消仍由外层处理。uncertain 要求存在最后 uncertain finished，并与 terminal 同批，后缀未启动；不得将纯粹尚未 started 的下一项标记 uncertain。原结果始终只写一次。origin=execution、选择分支存在且与原 durable 事实一致、Post 全部信任、对应声明为 model 且提示预算可用时，suffix_feedback 只允许为该分支未启动后缀冻结有序来源/code，不允许正文或运行统计，processed 不因此增加；在 terminal Sync 时计入反馈实际 bytes。origin=recovery、route=none、unmatched、未完成信任、feedback=none 或 budget_unavailable 的 suffix_feedback 必须为空，不能借恢复补发内容。

预算终值 SHALL 验证原 A/R、base allowance=A-R、真实结果 bytes、独立冻结的 Pre 与 Post 反馈段 bytes、released=R-Pre bytes-Post bytes；原 A SHALL 从同 sample/turn 已有事实重建，不能仅信任记录自述；反馈增量绑定单调 durable sequence，拒绝重复计费。分段只在确定 Sync 后计费，有同步 Post 时整个 call 在 terminal durable 后 close 一次。无同步 Post 时只在真实 result durable 后结清，包括适用的 Pre 段，不制造 Post 记录。已保存前缀反馈不能为后续错误提示让位；所有提示槽须提前预留，delivery=budget_unavailable 时不得存在正文或模型提示。

唯一当前后置计划 SHALL 只在外层保存一次 invocation_id/capability，并保存 branches、allowance、reservation、digest。一至两个非空分支恰好包含 event、hooks、delivery，顺序为 PostToolUse、PostToolUseFailure，不嵌套完整单事件计划或重复保存分支级 invocation/capability/plan digest。缺失事件不保存空分支；分支事件唯一，引用事件必须与分支一致，同一来源在不同分支的 revision 必须一致。整个计划共享 A/R 和 digest，每分支 delivery 按 tool/result-budget 使用同一预留及该分支声明计算，不能重复使用 Pre 已占用的额度。结果未知的计划只列候选分支，不得保存选择或预设所选事件。旧单分支 plan/delivery、重复归属字段、未知/缺失字段 MUST 在 repair/append 前拒绝，不保留 reader、版本标记或迁移。

terminal 的 route SHALL 为 success/failure/none，并替代旧的单事件字段。route 必须从同一调用已验证的执行尝试准入/原结果交叉验证：准入后 ResultSuccess 为 success，准入后确定 error/conflict 为 failure，无准入或原结果 denied/cancelled/outcome_uncertain 为 none；Exec 不允许 conflict。tool_execution_started 不证明进程启动或文件改变；准入后的确定启动失败仍可选择 failure。none 不表示原工具没执行。尚无确定 durable 原结果时不得选择或构造后置运行事实；当前 context、配置、预算、恢复模式均不得改变选择。

原 error 已 Sync 后当前 turn 才取消时，terminal 必须保留 failure；对应分支存在时按 cancelled 收口，不能写 none。原 result 自身 cancelled 才是 none。只有实际合法接收的 Hook started 才能有对应 finished；原结果 cancelled/denied/outcome_uncertain 时不能存在已运行后置项。success/failure 无匹配分支时仅接受 skipped/hook_event_unmatched 且所有后置运行/反馈为空；另一分支不得生成运行事实或模型提示。

所有 run/finished/反馈 SHALL 绑定实际 event、全计划 digest 和所选分支 ordinal。即使两个分支第 0 项具有相同命令，也不得互换 started/finished；同调用只允许一个 terminal 和一次 budget close。上述固定当前结构覆盖纯成功、纯失败、双分支及 unmatched，不以 optional record 绕过完整校验。

#### Scenario: Persist output separately from its check
- **WHEN** 工具 success 已 Sync 随后后置 finished 的 Sync 失败
- **THEN** 原 result 保留，反馈不被宣称 durable，Runtime poison 且不发起下一 sample

#### Scenario: Validate the current fixed fixture bytes
- **WHEN** 加载三事件正常、跳过、反馈关闭、每崩溃点、伪造内容与越限 current fixtures
- **THEN** 使用仓库固定 bytes 和生产 decoder/replay 验证；不在测试运行时由 encoder 生成输入

#### Scenario: Reject a cross-event run identity
- **WHEN** 同 invocation/ordinal 的 Post finished 指向 Pre plan 或错误 digest
- **THEN** committed 前缀作为 corruption 拒绝，即使另有半行也不先 repair

#### Scenario: Record an unstarted suffix without fake execution
- **WHEN** Post 第 0 项已 finished，而剩余预算不足以准入第 1 项
- **THEN** 只追加 skipped terminal，processed/unstarted_from 均为 1，原因 hook_execution_budget_exhausted，后缀无 started/finished/实际超时统计

#### Scenario: Start no post runs for an oversized input
- **WHEN** 成功工具之后的共享 stdin 超限且 Post 共有两项
- **THEN** 保存 processed=0/unstarted_from=0 的 skipped terminal/hook_input_limit，原成功不变

#### Scenario: Continue after an ordinary post failure
- **WHEN** 后置第 0 项为普通解析错误且 cleanup confirmed，随后第 1 项成功
- **THEN** 回放接受两个已运行项的有序前缀及 completed terminal，不要求第 0 项 continue，不改写工具成功

#### Scenario: Reject inconsistent call budget facts
- **WHEN** terminal 的 A/R/base allowance、分段 bytes、释放余额或 delivery 与前序事实不符
- **THEN** 严格回放拒绝，不用当前配置重分配或削减已保存反馈

#### Scenario: Reject a failure run without execution evidence
- **WHEN** 失败分支 started 出现在原 result 之前，或原工具没有 started、结果被拒绝/取消/不确定
- **THEN** 当前回放拒绝，journal 不修复或追加，不通过错误字符串猜测资格

#### Scenario: Reject another branch with valid checksums
- **WHEN** 原工具 error 而 finished 指向成功事件，或 terminal 的 route/digest/预算与前序事实不符
- **THEN** 即使 checksum 正确且文件另有半行，也在 repair 前拒绝且 bytes 不变

#### Scenario: Load the replacement current branch fixtures
- **WHEN** 加载仓库固定的成功、失败、双分支、unmatched 及各崩溃切点 fixture
- **THEN** 生产 decoder/replay 严格验证单路由、原结果只一次、预算只关闭一次；测试运行时不生成这些输入 bytes

#### Scenario: Reject duplicated call ownership inside a branch
- **WHEN** 当前计划分支带 invocation_id/capability/plan digest，或引用事件/来源 revision 与外层分支关系冲突
- **THEN** strict decoder/validator 拒绝，不将重复归属解释为第二条合法选择来源

#### Scenario: Keep failure selection in a cancellation terminal
- **WHEN** 已准入 error result 保存后 turn 取消，匹配失败分支没有 started
- **THEN** 接受 failure/cancelled 的零运行终态，拒绝将同一原结果伪写为 none；原错误 bytes 不变

#### Scenario: Keep an unmatched terminal free of fake suffixes
- **WHEN** 只配置失败分支而原工具已准入成功，或只配置成功分支而原工具已准入确定失败
- **THEN** 保留 success/failure 选择并接受 skipped/hook_event_unmatched、零计数和空后置反馈，不要求未配置分支有后缀

### Requirement: Pre hook input effects are strict required execution evidence

唯一当前 PreToolUse `hook_execution_finished` SHALL 在运行统计、同步决策与可选披露凭据之外保存必需封闭 input_effect。unchanged 分支仅含 kind/before_digest/after_digest 且二者相同；replaced 分支还必须含同能力完整 typed input，其规范摘要等于 after 且不同于 before。摘要 SHALL 绑定能力与规范参数；before MUST 等于原 ready 或已保存连续变化前缀推导的检查候选 C 摘要。

replaced SHALL 仅属于正常 execution-origin、exit 0、continue/ok、cleanup confirmed、非取消/超时的真实 Pre 运行。失败和 recovery finished 只能 unchanged；PostToolUse/PostToolUseFailure/Stop MUST 拒绝 Pre effect 字段并保留各自反馈结构。所有构造、decoder、validator、clone 和 replay MUST 严格校验事件、target、plan、ordinal、输入、大小及摘要关联。

保存和恢复 SHALL 都核验替换 canonical 对象最多 16 KiB、完整 finished 沿用当前 64 KiB，以及从 O 派生的 facade profile。不得因为输入在磁盘中使用未转义字符、对象排列不同或 hash 正确，就接受规范展开超限或匹配模式变化的参数。

原 ready SHALL 继续保存与 native sample 一致的 O；检查候选 C 只由该调用已保存 effect 前缀纯内存推导，只有完整 continue 决定才选择 E。没有 E 的 gate 非执行结果按 O 关联，选中后即使准备失败也按 E 关联。不得新增重复最终输入 record、原始 stdout/stdin、reason、可执行命令配置、信任/grant 或格式版本。替换参数作为必要执行事实保存，不得作为未知输出透传通道。此处必要的 typed 参数、按真实准入冻结的有效输入说明以及有独立授权的 Pre 结果段，是既有“Write 结果不回显正文”和“工具 gate 统计不承载正文”的明确有界例外；其内容、大小与来源严格遵循 extension/pre-tool-use-input-rewrite，不包括额外采集的磁盘快照、diff 或原始脚本输出。受影响 current fixtures SHALL 固定为唯一当前 bytes，缺失 effect 的旧 Pre finished 在 repair 前拒绝，不建立兼容 reader 或迁移。

#### Scenario: Record one accepted change with its result
- **WHEN** 正常 Pre 提出合法且不同的完整输入
- **THEN** 同一个 finished 原子保存真实统计、适用的披露凭据而无反馈正文及匹配摘要的 replaced effect；无需新 record kind

#### Scenario: Reject a forged effect chain
- **WHEN** checksum 正确但 before/after、能力、plan/ordinal 或完整输入与已保存前缀不符
- **THEN** 整体拒绝，零 repair/append/工具/网络；即使另有半行也保持 journal bytes 不变

#### Scenario: Reject replacement attached to failure or another event
- **WHEN** recovery/非零/取消的 Pre 含 replaced，或 Post/Stop 携带 input_effect
- **THEN** 当前 decoder/replay 拒绝，不恢复部分有效输入

#### Scenario: Replace current fixtures without another reader
- **WHEN** 加载固定的当前正常/无变化/替换/拒绝/损坏 fixture 和缺失必需 effect 的旧 shape
- **THEN** 当前合法 bytes 通过，旧 shape 在 repair 前失败，测试运行时不由当前 encoder 生成输入 fixture

#### Scenario: Reject a bounded-on-disk but expanded parameter
- **WHEN** checksum 和前后摘要正确，磁盘字段用较短表示保存了 canonical 展开超过 16 KiB 的输入
- **THEN** 恢复在 repair 前拒绝，不绕过规范大小或扩大 finished decoder 上限

#### Scenario: Keep rejected candidate metadata separate
- **WHEN** C 的 workdir/目标改变后，下一 Pre 项拒绝且 gate 未 continue
- **THEN** 候选仅作审计，门禁结果按 O 的非执行 metadata 验证；冒用 C 或伪造普通批准/started 的记录拒绝

### Requirement: PreCompact facts preserve compaction admission and replay order

单记录 batch 的 `compaction_started` SHALL 具有必需的 `pre_compact` 封闭联合。`none` 表示合法冻结配置没有同步匹配项，包括只匹配异步 PreCompact 的情况，仅含分支标识。`invalid` 另含配置或匹配无效的封闭安全原因。`planned` 另含按执行顺序冻结的 1–8 个同步声明引用、原始规范化摘要重点的 UTF-8 字节数和摘要、以及绑定 CompactionID、scope、来源、原始重点证据和完整有序引用的 plan digest。PreCompact 引用 SHALL 包含来源种类、revision、声明身份、命令 fingerprint、timeout、披露策略及规范 matcher。回放 MUST 校验 matcher 适用于该 scope、来源顺序、来源内 ID 唯一和相同来源的 revision 一致。运行前引用须和对应冻结声明一致。缺失 `pre_compact`、不支持的分支及分支外字段 MUST 在 repair、补偿、追加或外部调用之前拒绝。当前 fixture SHALL 使用固定当前字节，不引入格式版本、旧 reader 或迁移。

`pre_compact_hook_started`、`pre_compact_hook_finished`、`pre_compact_hook_decided` SHALL 是独立、单记录 batch 的专属事实，分别具备 typed constructor、strict decoder 和 validator。`compaction_started` 与三种检查事实的完整行 MUST 在判定尾部修复之前校验 `batch_id=seq`、`batch_index=0`、`batch_size=1` 以及外层空 TurnID、ParentThreadID。payload SHALL 与同一 CompactionID、scope 和 plan digest 关联，自动压缩只在 scope 中使用实际 turn_id 和目标 `sample_index`。started/finished MUST 匹配同一引用、连续 ordinal 和运行身份。判别分支、引用、运行身份、计量和决定证据 MUST 交叉核对。每条合法的自动压缩记录 SHALL 算作所属活动 turn 的历史前缀，以便恢复停在任意检查记录后的活动尾部。

`planned` 状态 MUST 先 Sync 再审查信任与执行。各项 started 仅允许在前序全部 finished(continue) 后保存，且 MUST 在交付 runner 前 Sync。started 表示执行准入意图。runner 可确定返回取消而未启动进程。finished SHALL 在 runner 返回清理结论后 Sync，保存封闭 status/code、适用退出事实、取消/超时、清理结果及有界字节数和内容摘要。每项最多一次 started 和 finished。finished 必须来自实际执行链路，禁止恢复来源。显式阻断须有已知 exit 0、无取消或超时且已确认清理的结果，exit 2 在退出判定中只可归为退出失败。信任、配置、执行前输入或平台拒绝均不得伪造运行。

唯一 decided SHALL 匹配已观察有序前缀，并在摘要网络请求前 Sync。通过决定要求全部计划项合法 continue 且实际请求预检通过。披露证据只允许出现在 `feedback:model`、已确认清理且正常 exit 0 的 continue 结果中，每项非空重点记录 1–4096 个规范化 UTF-8 字节及 digest。回放 MUST 重算原始重点和各项非空重点长度，加上每两个相邻非空段间的 2 字节分隔符，并拒绝合计超过 16 KiB 的通过决定。无法接纳合并结果或最终预算预检失败时 SHALL 保存对应的预算失败决定。配置以外的计划级前检、信任拒绝无需运行证据，未启动后缀的期限耗尽或取消使用当时真实完成的前缀。命令阻断或执行错误则须匹配该命令已保存的结果。任何 live 决定前均须收口已准入的真实 runner 结果。

只有 `none` 或 `planned` 后的合法通过决定允许提交 `compaction_completed`，或保存已实际取得的摘要用量证据。`invalid` 只能以 `hook_config_invalid` 收口。`planned` 的明确拒绝、阻断或失败决定只能以其对应代码收口。信任缺失、信任拒绝、显式阻断、已确认清理的检查执行失败分别使用 `hook_trust_required`、`hook_trust_denied`、`hook_denied`、`hook_failed`，预算拒绝使用既有预算失败码。通过决定与之后的 `compaction_cancelled` 相容，网络接纳前取消的用量为 unavailable。`none` 和通过决定后的终态不得使用 Hook 失败码。若 runner 报告不确定清理，健康 writer SHALL 保存不确定 finished、失败决定和 `session_failed` 终态，随后关闭接纳。写入结果不确定时 MUST poison，不宣称 durable 终态。没有摘要计量证据时，`usage_state` SHALL 为 `unavailable`。

`none` 和 `invalid` SHALL 不含同步 PreCompact 的专属执行或决定事实。压缩期间不得插入普通 turn/input/sample/tool/Hook 事实、其他操作的记录或第二个终态。唯一独立运行例外为本次异步 PreCompact 的 `hook_run_started`。仅在 `compaction_started` 已 Sync，真实摘要尚未发出，且前置状态为 `none` 或已 Sync 通过决定的 `planned` 时，方可占用空闲后台执行槽、提交启动记录并在成功 Sync 后派发。无执行槽时立即跳过，不排队、不等待、不写启动记录，窗口结束后不得补派。结果延至压缩失败终态或成功 checkpoint 与适用的同步 PostCompact、SessionStart(compact) 紧邻链全部结束后才可结算。请求观察不产生记录。对未闭合但合法的 committed 压缩前缀，回放 SHALL 返回真实已存状态，允许在末尾按 session/resume 补唯一 `compaction_failed`，code 为 `compaction_interrupted`，无需补造同步 PreCompact 的 finished 或 decided。悬空的独立运行只在压缩收口后按恢复规则结算未知。非中断路径必须遵循已验证的检查顺序与终态约束。

PreCompact 事实 MUST NOT 持久化指令原文、命令正文、stdout/stderr、原始 stdin、自由文本原因、配置或文件路径、环境值、进程身份、授权响应或 grant。摘要重点只记录用于关联的长度和内容摘要。检查事实不占用普通 sample、原生 ordinal 或工具调用身份。原生 checkpoint 与真实摘要 generation 仍按现有 Provider 契约持久化。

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
- **THEN** compaction_started 保存 none，不伪造同步决定。该压缩的后台命令只在其独立启动事实 Sync 后才可运行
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

### Requirement: PostCompact facts bind to the committed checkpoint and a closed run prefix

当前单记录 `compaction_completed` MUST 含必需 `post_compact` 封闭联合。`none` 表示合法无同步匹配，包括仅有异步 PostCompact 匹配，仅含分支名。`skipped` 含匹配超限、headless 信任缺失或完整计划超成功记录编码限额的封闭原因。`planned` 包含 1–8 条按稳定来源顺序冻结的同步引用和 matcher，以及绑定真实 CompactionID、scope、包含原生 payload 的实际 checkpoint 摘要及有序引用的规范 plan digest。引用的事件、none 披露策略、timeout、fingerprint、来源、revision、ID 和 matcher MUST 验证。缺字段、旧形状、错配或非法联合在任何 repair 或写入之前拒绝。

`post_compact_hook_started`、`post_compact_hook_finished` 和 `post_compact_hook_closed` SHALL 各具 typed constructor、strict decoder、validator。三种事实与 `compaction_completed` 的完整行 MUST 在判断尾部修复前验证单记录 batch（`batch_id=seq, batch_index=0, batch_size=1`）和空外层 TurnID/ParentThreadID。只有成功 checkpoint 的 planned 分支可接纳专属尾部。每个 started MUST 在 runner 准入前成功 Sync，并采用实际 PostCompact target、plan 和连续 ordinal。finished MUST 匹配该 started，记录 runner 返回的事件专属真实安全结论。单项成功仅允许已知 exit 0、确认清理、无取消或超时且限额内的输出统计；控制、反馈和恢复生成的 finished MUST 拒绝。none/skipped 无同步 PostCompact 专属运行事实。后置未关闭时禁止普通 turn/input/sample/tool 记录、另一操作或第二个压缩终态；已校验的自动后置事实属于同一活动 turn 的尾部。

唯一 closed MUST 匹配已保存前缀、状态/原因、真实 finished 数及 live/recovery 来源。所有已准入项须有真实 finished 才能 live 关闭。恢复见孤立 started、或前缀已有实际不确定 finished 时使用 `outcome_uncertain`；后者优先于取消。真实取消 finished 使用 `cancelled` 并禁止后续执行。确定前缀已完成全计划时，全部通过记 `succeeded`，否则记 `failed` 及首个确定错误。全量确定 finished 后的取消不改变检查分类。未全部完成且无悬空 started 时，live 取消、零执行跳过及执行预算耗尽使用相应的稳定原因，recovery 则用 `interrupted`。预算耗尽只允许已完成真实前缀且仍有未开始项，禁止伪造 timeout。关闭 writer 接纳后等待确定提交结果。

后置关闭不推进 checkpoint/native revision，成功 checkpoint 的序号继续代表窗口安装、摘要计量及阅读锚点。有成功 checkpoint 的后置未闭合尾部与无成功 checkpoint 的悬空压缩 SHALL 分开，元数据与离线回放 MUST 校验同样的状态顺序和证据。事实不得复制摘要正文、stdin、命令、原始输出、路径、自由文本理由、授权响应或环境值；只有稳定状态、必要关联和有界执行计数可以持久化。恢复或清理未确认不得制造退出结果。

#### Scenario: Bind execution to an installed success

- **WHEN** 所有审查通过并完成两条命令
- **THEN** 先持久化唯一成功 checkpoint 与计划，再按顺序保存两组实际 started/finished 和唯一独立关闭，checkpoint 的顺序和计量保持原样

#### Scenario: Reject a checksum-valid misplaced run

- **WHEN** 一条校验和合法的成功记录或后置记录声称属于多记录 batch 且其后为半行，或完整事实的事件、计划、作用域、序位或关闭分类错配
- **THEN** 在 repair 或补偿前拒绝整份恢复，原文件全部字节保持

#### Scenario: Save the confirmed verdict when cancellation arrives late

- **WHEN** 所有声明的确定 finished 均已 Sync，随后取消与 closed 的写入交错
- **THEN** 从真实前缀保存通过或首个确定错误；取消仍停止后续采样，不增加 cancelled finished 或改变检查结果

### Requirement: SessionStart facts bind execution and delivered context to their real owners

系统 SHALL 使用唯一当前的 `session_start_hook_planned`、`session_start_hook_started`、`session_start_hook_finished` 和 `session_start_hook_closed` 四种记录，每种具有专属 typed constructor、strict decoder 与 validator。startup/resume 记录 SHALL 绑定当前 Session、实际线程及该次激活首个符合条件的真实 TurnID。分支继承已关闭的 SessionStart 事实并保留原归属。compact 记录的 envelope MUST 省略 `turn_id`，typed target SHALL 绑定 CompactionID、scope、确切的成功 checkpoint 记录序号与来源摘要。自动压缩的真实 turn 和 sample index 保留在 scope 中。每个初始回合或成功压缩最多一个匹配计划。startup 只属于根线程，在一份 journal 中最多出现一次，只能在尚无已提交 initial 输入且无在先 resume 计划时出现。未接纳计划或输入的较早取消回合不消耗启动机会。恢复事件的实际激活由宿主保证，回放验证可由 journal 证明的顺序和绑定。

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

### Requirement: Prompt check facts constrain the next real input association

当前 journal SHALL 支持封闭的同步 `UserPromptSubmit` 计划、运行启动和结束、逐输入决策及检查收口。每项事实使用单记录 batch。首轮计划位于 `turn_started` 后，也可位于完整工具 outputs 后，或位于 Stop continued 已保存且反馈尚未交付的目标采样点。计划必须早于该安全点的压缩、激活及原生输入。所有事实关联同一 turn、采样边界、计划与 input，且使用同一现有 envelope。开放计划仅接受自己的有序检查前缀。

通过决定 MUST 有全部同步声明的有序成功完成证据。拒绝或失败须对应本条输入的首个终止运行结果、对应的未启动声明，或可由当前记录形状表达的事件级前检原因。计划正常收口须覆盖完整 claim。取消、未知或恢复收口可封闭尚未决定的有序后缀，保持已保存的决定，收口时不得产生新通过授权。取消、未知或恢复关闭均无原生用户输入交付资格。启动和结束的外层 TurnID 必须等于 typed target，结束使用同一运行身份，仅允许对明确授权的合格同步反馈保存声明、序位、长度和摘要，正文只在实际提交的 user_inputs 中保存。

同一 InputID SHALL 只出现在一项检查计划中。已提交的 InputID 不可重新进入检查。正常收口后，目标位置出现的输入批次只能是完整且有序的通过子序列，按普通、SessionStart 初始、允许的前置异步上下文或 Stop 纠正的原子形状写入。同步反馈附件与该次真实输入逐一核对，不得借未提交或被拒输入的披露证据。收口不保证输入已提交。曾在检查中出现的身份不得从后续位置或无计划路径写入。回放 SHALL 拒绝错位和重复计划、非法运行前缀、未获准输入及原生交付不匹配。

如果同一安全点走到下一 sample、Stop `FeedbackOnly` 或 turn 终态而没有用户输入交付，未使用的检查资格即失效，身份仍保留。该约束适用于完整回放、分支前缀 metadata 验证和继承历史。

#### Scenario: Reject reuse of a denied ID at another safe point

- **WHEN** 较晚输入关联尝试用曾被拦截且未进入原生历史的 InputID 提交另一位置的输入
- **THEN** Session 在 repair 与恢复副作用前报告错误，历史保持原状

#### Scenario: Reject a forged prompt check batch before tail repair

- **WHEN** 末尾已有完整且 checksum 合法的检查记录，却将该单记录事实声明为一个未写完的多记录 batch
- **THEN** loader 在 repair 前拒绝非法批次，原文件保留。真正的末尾半行继续按现有规则修复

## ADDED Requirements

### Requirement: Independent hook runs have a recoverable execution boundary

当前 journal SHALL 仅为同步或异步 PermissionRequest 及 PreToolUse、PostToolUse、PostToolUseFailure、UserPromptSubmit、SessionStart、PreCompact、PostCompact、Stop 的异步运行使用独立的 `hook_run_started` 和 `hook_run_finished`。每项都有专属强类型构造、严格解码与校验，采用单记录 batch。身份绑定当前 Session、thread、`activation_id`、唯一 run ID、事件、同步或异步模式、真实目标、声明顺序、来源快照及声明摘要。目标只含对应事件的有界关联，不伪造 turn、调用或采样。started 必须 Sync 后才可执行，每次准入至多一个同身份 finished。finished 保存来源、封闭结论、适用的安全统计及合格反馈的规范字节数和摘要。未准入不伪造运行，未送模不保存正文。恢复只准据悬空 started 结算未知，不能构造退出、已清理或授权证据。

`hook_run_started` 的 `identity` 记录事件、目标、计划摘要、模式、序位及 run ID，`reference` 保存命令声明的安全身份，审批额外绑定 `approval` 中的请求、候选指纹与本次委托标志。`hook_run_finished` 按 `activation_id` 与 `result.identity` 引用原准入，`result.origin` 区分执行和恢复。仅合格的非空正文写入非零 `feedback_bytes` 和对应 `feedback_digest`。交付凭据的 `sequence` 指向 started 所在的真实日志序号，按准入顺序比较，与完成顺序无关。

运行引用真实回合或自动压缩时，准入身份 SHALL 与对应 `turn_started.activation_id` 一致。手动压缩没有回合，运行必须绑定实际 CompactionID、手动作用域和准入实例的 `activation_id`。同一次压缩的独立运行归属同一实例。结束和恢复结算均保留准入身份，不能改绑到写入时的活动回合或新实例。

同一实例的 startup 或 resume 只可绑定首个符合条件的真实对话。同步计划已接纳或首批输入已提交后，不得在该实例的其他回合重新激活。异步激活必须已有该回合的初始输入，来源与已确认的同步计划及同组声明一致。对同一事件和目标，已准入的后台声明序位严格递增，未受信或未取得名额的项可以形成空位。同一来源的同一声明不得以更换序位的方式重复准入。

#### Scenario: Preserve the activation boundary after manual compaction

- **WHEN** 恢复的会话在首条输入前完成手动压缩，异步 SessionStart(compact) 返回获准的正文，随后同一实例提交 resume 与初始输入
- **THEN** 可在同一批中先交付后台增量，再交付激活上下文和输入。若接收回合已改属另一实例，完整批与可见残批均在修复前拒绝

同一 writer MUST 仅在完整业务批次之间的安全点写入。同步 PermissionRequest 使用审批前的专属位置。除上述异步 PreCompact 启动外，未关闭的同步检查前缀、压缩及 checkpoint 到适用的 PostCompact 和 SessionStart(compact) 的紧邻链不得穿插独立记录。结果可跨普通采样或回合迟到，保护区间结束后按原身份结算。空闲时由同一 writer 及时结算，无须下一条输入。分支不得切开独立运行。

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

### Requirement: Delegated approval is bound to one verified candidate

只有已进入真实 ask 的同步 PermissionRequest 才可产生 decision_source=hook 的 tool_approval_decided。实际同步执行 SHALL 在普通审批之前依序持久化并收口。审批内嵌证据须核对 request、invocation、最终候选 fingerprint、同一快照与全部适用声明、运行结果和裁决来源。运行前拒绝使用安全原因，不伪造 started 或 finished。不得使用裸 allow、异步运行、被替换的候选、另一审批或旧实例的委托。

allow_once MUST 限于未强制人审的 Patch 或 Write，有受信且独立获委托的同步用户声明在规定沙箱给出允许，全部同步检查无拒绝或失败。其审批单独 Sync，随后仍需独立执行准入。Exec 不接受代批。deny 与拒绝 result 同批。Hook 裁决不携带可复用授权或用户反馈。其他来源不得携带 Hook 裁决凭据。已结束的运行事实不能代替缺失的审批。

#### Scenario: Reject an approval for another candidate
- **WHEN** 一个有效 allow_once 引用其他候选的声明运行，或尝试批准 Exec、强制人审或已有同步拒绝的调用
- **THEN** 回放拒绝，即便该行及后续执行记录的校验和正确

### Requirement: Synchronous pre feedback is part of the original result

PreToolUse 的同步 finished SHALL 只对获准的合格正文记录关联、字节数与摘要。仅当完整门禁通过、实际执行准入已 Sync 且真实结果为 success、error 或 conflict，tool_call_result 才可按 tool/result-budget 冻结独立完整的 Pre 段及同票据用量。无 Post 也必须验证来源与额度。未准入、取消、不确定、预算拒绝或恢复生成的补偿结果不新建正文。已冻结的合格段按原序进入配对原生输出，交付与恢复不再扣账。

#### Scenario: Reject a pre section without admission
- **WHEN** 准备阶段发生 conflict，结果却带有早先 Pre 获准的反馈
- **THEN** 即使摘要正确也拒绝该段。只有真实执行已准入的确定 conflict 可携带合格段

### Requirement: Async model context commits with its consumption evidence

async_hook_context SHALL 使用 provider_native_commit 的独立封闭角色和同一条记录内的强类型交付凭据，正文仅由原生 payload 承载。凭据绑定目标 turn、sample index、交付位置、激活实例及按准入序号排列的来源 run、声明关联、字节数和摘要。每项的准入、结束和交付凭据的 `activation_id` 必须与目标 `turn_started.activation_id` 相同，包括来自手动压缩的 SessionStart(compact)。只接受同一实例已成功结算并获准 model 的 PreToolUse、PostToolUse、PostToolUseFailure、UserPromptSubmit、SessionStart。每项最多交付一次，禁止使用其他线程、实例、未完成、未授权或重复的证据。对账实际规范包装与额度。未送模的内存内容没有恢复交付义务。

以下 A 表示一条 provider_native_commit(async_hook_context)，I 表示真实输入 pair，S 表示已应用的 SessionStart 关闭。含 A 的完整批次 MUST 恰为下列一种，且所有记录同属真实目标 turn。无 A 时维持原批次。

- 初始输入只允许 [A, I] 或 [A, S, I]，目标为 0，真实输入必须通过本次适用检查。
- 工具输出已独立提交并完整配对后，只允许后续 [A] 或 [A, I]，I 为目标采样点的真实 steering。不能拆成两次交付或覆盖原工具输出。
- 无 calls 候选在 Stop 规划和最终提交之前，只允许 [provider_native_commit(sample), sample_usage, A]，A 面向下一连续 sample。同 turn 至多一次，普通采样与工具额度不重置；无 Stop 计划、额外输入、压缩或终态同批，不计入 Stop 次数。

同一消费点只允许一份非空异步增量。不得插入 Stop 反馈交付或于交付后、目标采样前另行压缩。额外续轮只在已有额度时成立。提交成功前不得确认消费，不为 A 创建 InputID、工具调用或 usage。回放按真实角色与前驱校验，不能以记录数量推断语义。完整但位置、来源、预算或序位非法的行在尾部修复前拒绝，合法残批只允许整批回退。线上恢复、离线投影、分支前缀与目录回放共享可验证的顺序和归属。

#### Scenario: Preserve an atomic initial delivery
- **WHEN** 异步增量与已应用的 SessionStart 和真实初始输入同时交付，写入在最后一行中断
- **THEN** 整批未提交，不保留部分异步正文或制造已消费的输入。完整行若违反批次位置则拒绝修复

#### Scenario: Reject an old activation even with a valid run digest
- **WHEN** 手动压缩触发的异步 SessionStart 已获准送模且成功结算，随后进程重启，新回合的交付凭据仍引用旧实例的运行
- **THEN** 即使运行和内容摘要均有效，也因与目标 `turn_started.activation_id` 不符，在 repair 前拒绝。没有真实源回合时不得借用相邻回合身份

#### Scenario: Reject repeated continuation or stale delivery
- **WHEN** 一次无 calls 异步续轮已提交，随后同 turn 再次尝试用另一异步结果续轮，或跨 turn 重用前一 run
- **THEN** 严格回放拒绝。合法的下一普通回合只能消费同一激活实例中实际尚未交付的结果
