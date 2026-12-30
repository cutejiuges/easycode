# session/jsonl-store Specification

## Purpose

定义 append-only JSONL Session 事实源，使已交付的文本对话、Tool、Hook、Compaction、分支来源与未来 MCP、Subagent 记录共享稳定日志机制。Catalog 快照与 UI 事件均由事实源派生。

## Requirements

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

### Requirement: A single writer assigns order and durably appends batches

每个活动 thread SHALL 在跨 goroutine、跨 Repository 实例和跨进程范围内只有一个 Session writer。进程在创建首个 metadata batch，或对既有 journal 执行可能 repair、续写的 load 前，MUST 先取得绑定到该 journal handle 的 exclusive lease；同一 lease MUST 连续保持到 writer 完成最终 Sync、关闭文件并停止接受 append。系统不得在 load 后释放所有权再重新打开文件续写。

当其他进程已经持有 lease 时，竞争者 MUST 在读取、截断、Provider 恢复或其他可见副作用前以稳定英文 `session_busy` 错误快速失败，且 journal bytes MUST 保持不变。lease MUST 随持有 handle 关闭或进程终止自动释放；系统不得依赖 PID 文件、超时删除或进程级全局 mutex 猜测所有权。

writer MUST 分配连续递增的 `seq` 与记录时间，调用方不得自行选择或回退序号。一个逻辑 batch 中的记录 MUST 按调用顺序编码，并 SHALL 以全有或全无的恢复语义追加；系统只有在该 batch 已写入并对文件执行成功 Sync 后才能向上层确认 durable success。

append admission MUST 有明确线性化点：在请求被接受前发生的 context 取消或有界队列背压 MUST 在分配 seq、写盘或产生其他副作用前拒绝请求；请求一旦被接受，writer MUST 返回确定的 durable success 或失败结果，不得因调用方随后取消而留下无人确认的后台提交。Close MUST 拒绝新的 admission、完成所有已接受请求，然后执行最终 Sync、关闭 handle 并释放 lease。状态检查与 admission 不得在锁内执行阻塞 channel 操作、磁盘 I/O 或等待其他 goroutine。

写入或 Sync 结果不确定时，writer MUST 进入不可继续写入的失败状态；同一进程不得在该 writer 上继续分配序号或启动新的 Provider 副作用。

接收后但进入文件写入前的编码或大小拒绝 SHALL 返回确定未写入失败，保留既有 journal bytes、下一个 seq 和 writer 的可写状态。进入写入后无法确认 durable 效果的 Write、短写或 Sync 失败仍 MUST 使 writer poison。Runtime 对此调用之前已接纳的副作用或不完整语义另按已知事实收口。

#### Scenario: Acquire one writer across processes

- **WHEN** 两个进程同时尝试恢复并续写同一个 thread journal
- **THEN** 恰好一个进程取得 exclusive lease 并成为活动 writer
- **THEN** 另一个进程以 `session_busy` 失败，且不得读取后 repair、截断或追加该 journal

#### Scenario: Release ownership after process termination

- **WHEN** 持有 thread lease 的进程在未执行应用级 Close 的情况下终止
- **THEN** 操作系统释放该 lease，后续进程可以重新取得所有权并从完整校验后的下一 seq 继续
- **THEN** 系统不通过删除 stale PID 文件或等待租约 TTL 恢复所有权

#### Scenario: Append a successful batch

- **WHEN** writer 追加包含 Provider 原生提交和 turn 完成边界的 batch
- **THEN** 记录获得连续 seq、保持给定顺序并在 durable success 返回前完成文件 Sync

#### Scenario: Serialize concurrent append attempts

- **WHEN** 同一 writer 同时收到多个 append 请求
- **THEN** writer 串行处理已接受请求且最终文件中的 seq 严格递增，不出现重复、倒序或交错 payload

#### Scenario: Reject before append admission

- **WHEN** append context 在 admission 前已经取消，或有界 admission 队列没有容量
- **THEN** writer 在分配 seq 或写入 bytes 前拒绝请求
- **THEN** 既有 journal、后续 seq 和 writer 的可继续状态不受该拒绝影响

#### Scenario: Close races with append admission

- **WHEN** Close 与多个 append 请求并发发生
- **THEN** 每个请求都被明确归类为 Close 前已接受并获得确定结果，或 Close 后未接受且零副作用
- **THEN** Close 只在已接受请求处理完成、最终 Sync 和 handle 关闭后返回

#### Scenario: Stop after an ambiguous write failure

- **WHEN** append 或 Sync 返回无法确认 durable 状态的错误
- **THEN** writer 返回安全英文 session 错误并拒绝后续写入
- **THEN** 上层不会继续当前 conversation 的模型调用或其他副作用

#### Scenario: Keep the writer usable after a definite prewrite failure
- **WHEN** 已接纳 batch 在首个文件写入前因编码或大小限制确定失败，此后提交另一个合法 batch
- **THEN** 失败前后的 journal bytes 与下一 seq 相同，writer 未 poison，后续合法 batch 从该 seq 成功 Sync

### Requirement: Loading validates the complete journal before replay

Session loader SHALL 按行和 batch 顺序校验记录大小、JSON、完整性校验值、seq 连续性、标识一致性和 batch 闭合性。标识一致性涵盖同一 Session 内经验证的分支标记转换，文件其余位置不允许线程标识漂移。当前 envelope MUST 拒绝重复顶层 member、未知顶层 member、尾随 JSON value、非法 UTF-8、非 canonical ID/时间字段和任一未知 event kind。checksum SHALL 覆盖移除 checksum 字段后的强类型 canonical envelope bytes；Provider payload 内部语义仍由对应 Provider 当前 codec 校验。

任何含非法版本字段的 envelope、未知 kind、文件中间损坏、seq 跳变、标识漂移或重复 metadata MUST 产生明确安全错误。loader MUST NOT 返回部分可恢复历史、fallback 到旧 decoder、保留 optional opaque record、执行 migration 或用默认值补全。

#### Scenario: Load a valid current journal
- **WHEN** thread 文件包含当前字段结构、受支持 kind 且 seq 连续的完整 batches
- **THEN** loader 按 seq 返回所有强类型 records，且不会重排或改写 payload

#### Scenario: Load a valid journal
- **WHEN** thread 文件包含当前 schema 的连续完整 batches
- **THEN** loader 返回全部强类型 records 和下一 seq，不修改 journal bytes

#### Scenario: Reject corruption in the middle
- **WHEN** 一个非尾部 record JSON 损坏、超出大小上限、seq 不连续或标识与文件元数据不一致
- **THEN** loader 返回稳定英文 session corruption 错误并且不返回部分可恢复历史

#### Scenario: Reject any unsupported record shape
- **WHEN** journal 包含未知 kind、非法附加版本字段或不符合当前字段结构的 payload
- **THEN** resume 在 repair、append、executor 或 Provider 副作用前失败
- **THEN** 原始 journal bytes 保持不变且未知 payload 不进入日志或错误文本

#### Scenario: Reject an unsupported required record
- **WHEN** journal 包含当前程序不支持的 event kind 或 payload 字段结构
- **THEN** resume 在任何 repair、append 或外部副作用前失败，原始 bytes 保持不变

#### Scenario: Reject ambiguous JSON envelope fields
- **WHEN** 一行包含重复 `seq`、未知当前顶层字段或一个合法对象后的尾随 JSON value
- **THEN** loader 将该行视为损坏并且不得依赖 JSON decoder 的覆盖或宽松默认行为

Load SHALL 只读扫描并返回完整 committed 前缀和私有待修复凭据，不执行 Truncate/Sync。恢复协调者 MUST 在全部 replay、Provider 兼容和原生/checkpoint 校验通过后才执行显式 Repair。Catalog SHALL 只读扫描，不隐式修复。对于非空 committed 前缀，loader MUST 先证明最后完整 committed batch 确认的线程标识与 journal 文件名的期望标识相同，才可签发尾部修复凭据。完整的非法标记不能作为未完成 batch 丢弃。

#### Scenario: Reject semantic corruption with a torn tail
- **WHEN** committed 前缀语义非法或 Provider/checkpoint 校验失败，且末尾另有半行或未完成 batch
- **THEN** 恢复拒绝，原 journal 全部 bytes 不变，不启动 writer 或补偿

#### Scenario: Bind the filename to the final committed owner
- **WHEN** 分支文件的最后完整 committed batch 对应的线程标识与文件名指定的线程标识不同，包括目标标记尚未完整写入或只复制了源前缀
- **THEN** loader 在发出任何待修复凭据前拒绝，原文件 bytes 保持不变，且不会以祖先身份返回该文件或为其启动 writer

#### Scenario: Repair only the final branch suffix
- **WHEN** 分支的最后合法标记及其已有合法 committed batches 共同确定了与文件名相符的线程标识，但其后存在半行或未完成的本地 batch
- **THEN** loader 验证全部 committed 事实和继承证据后，仅允许按当前规则显式修复未完成本地尾部，并完整保留标记及其继承前缀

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

### Requirement: Tail repair never rewrites committed history

显式 Repair SHALL 在完整语义及 Provider 校验后只修复文件末尾的半行或未完成 batch：截断到最后一个完整 committed batch 边界，保留此前所有合法 bytes，并以结构化结果报告发生了修复。已经完整提交的 batch、文件中间的损坏和语义非法记录 MUST NOT 被自动删除、重排或重写。

修复后 writer SHALL 从最后一个保留记录的下一 seq 继续；反复加载同一已修复文件 MUST 是幂等的。

#### Scenario: Repair a truncated final line

- **WHEN** 进程中断导致 JSONL 最后一行只写入部分 bytes
- **THEN** 只读 Load 返回待修复凭据，验证通过后 Repair 截断该半行并保留之前的全部 committed batches
- **THEN** 修复结果明确报告被截断的尾部而不回显其 payload

#### Scenario: Repair a trailing incomplete batch

- **WHEN** 尾部含有一个或多个完整 JSON 行但逻辑 batch 缺少 commit 边界
- **THEN** 只读 Load 排除未完成 batch，验证通过后 Repair 将整个未完成 batch 从可恢复事实中移除并从其起始 offset 截断
- **THEN** 先前 committed batch 的原始 bytes 保持不变

#### Scenario: Reopen after repair

- **WHEN** 已修复的 thread 再次打开并追加记录
- **THEN** 新记录从保留历史的下一 seq 开始，第二次加载不再报告同一尾部修复

#### Scenario: Do not truncate a committed interrupted turn

- **WHEN** 最后一条 `turn_started` 所在 batch 已完整写入并通过 checksum，但进程在 terminal 前退出
- **THEN** loader 保留该 batch，由 replay validator 报告 interrupted-tail 状态

修复凭据 MUST 绑定原始 lease、handle、文件大小和内容 digest，拒绝伪造、跨 lease、扫描后内容变化及重复消费。修复接收前取消 MUST 保持 bytes 不变；接收 Truncate 后 MUST 等待 Sync 确定结果，不因取消提前返回。Truncate/Sync 失败 MUST poison lease 并禁止 writer transfer，唯一 owner 保持到关闭。并发 Close 必须等待修复完成，不在锁内执行 I/O 或等待。无损 journal 不需要截断，但不得用零值凭据伪造已修复报告。

#### Scenario: Reject stale repair authority
- **WHEN** 修复凭据来自其他 lease、已消费或扫描后文件内容改变
- **THEN** Repair 拒绝且不截断、不启动 writer

#### Scenario: Cancel a repair before admission
- **WHEN** 截断接收前 context 已取消
- **THEN** 返回取消且原始 bytes 不变

#### Scenario: Finish an admitted repair
- **WHEN** Truncate 已接收后取消与 Sync 竞争
- **THEN** 等待 Sync 确定结果；失败 poison，Close 等待最终 I/O 完成且 writer 不得接管

### Requirement: Session storage is private and path-safe

Session 根目录和日期目录在支持权限位的平台上 MUST 使用仅当前用户可访问的权限，thread JSONL 文件 MUST 使用用户私有权限创建且不得因已存在的宽松权限而静默继续。thread ID 与派生路径 MUST 经过严格格式校验和 containment 检查；路径穿越、symlink 逃逸和非普通文件 MUST 在读写前拒绝。

Session records、错误、诊断和 fixture MUST NOT 包含 API key、Authorization、Cookie、敏感 Header、base URL 或配置文件路径。用户输入和 Provider 原生历史只允许存在于权限受控的 Session 事实源，不得复制到诊断日志。

#### Scenario: Create a private thread journal

- **WHEN** 系统在默认 Session 根创建新的日期目录和 thread 文件
- **THEN** Unix 类平台上的目录权限为 `0700` 且文件权限为 `0600`

#### Scenario: Reject an unsafe thread path

- **WHEN** resume 标识可解析为目录穿越、symlink 逃逸或非普通文件目标
- **THEN** 系统在打开文件前返回安全英文 session 错误

#### Scenario: Keep credentials out of the journal

- **WHEN** 使用包含 API key、base URL 和敏感 Header 的配置创建并运行 Session
- **THEN** JSONL、错误、fixture 和诊断中均不包含这些值

### Requirement: Record vocabulary evolves without logging UI deltas

JSONL 事实源 SHALL 只持久化恢复、幂等和审计所需的业务边界，不得默认记录 assistant text delta、spinner、窗口尺寸、工具 progress 或其他 UI 瞬态。发布前新增 Tool、MCP、permission、usage、hook、compact 或 subagent 记录时，变更 SHALL 更新唯一当前强类型 event kind 集合并直接替换当前 fixture；不得预留未知 optional record、历史 payload decoder 或 migration fixture。

大工具结果超过行大小边界时，命令输出 SHALL 使用权限受控且具备完整性信息的 artifact，并在 JSONL 中保存有界 typed 引用，而不是放宽所有记录的上限。搜索结果仍只保存 64 KiB 内的冻结模型 preview 和有界 typed metadata，不引入通用 artifact。

#### Scenario: Stream many text deltas
- **WHEN** Provider 在一个 sample 中产生大量 assistant 文本增量后成功完成
- **THEN** Session 保存最终 Provider 原生提交和生命周期边界，而不是为每个文本 delta 追加一条事实记录

#### Scenario: Extend the pre-release vocabulary
- **WHEN** 后续已确认变更引入新的 required fact
- **THEN** 新 kind 复用 envelope、seq、batch、Sync、修复和权限契约，并成为唯一当前 typed vocabulary 的一部分
- **THEN** 仓库不同时保留变更前后的 decoder 或 fixture 树

#### Scenario: Add a future tool result record
- **WHEN** 发布前后续 change 引入新的工具事实
- **THEN** 该事实进入唯一当前 typed vocabulary，并复用 envelope、seq、batch、Sync 与修复契约
- **THEN** 被替换的开发期 reader 和 fixture 不再保留

#### Scenario: Ignore transient tool progress
- **WHEN** 搜索工具在一次执行中访问大量条目
- **THEN** Session 不逐条持久化扫描 progress，只保存最终有界 result fact

#### Scenario: Ignore transient MCP progress
- **WHEN** MCP 工具在一次执行中产生大量仅用于界面的 progress
- **THEN** Session 不逐条持久化这些瞬态更新，只记录未来已批准的最终 typed fact

#### Scenario: Keep output bodies outside records
- **WHEN** Exec 产生大输出并发布 artifact
- **THEN** journal 仅保存有界 preview/descriptor 与原有业务事实，不记录管道 chunk、页读取 UI 状态或整个文件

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

### Requirement: Repository lifecycle and path safety are explicit

Session Repository 的纯内存配置与外部资源获取 SHALL 分离。任何创建数据根、打开目录句柄、创建 journal、取得 lease 或启动 writer 的操作 MUST 使用 `Open`、`OpenOrCreate`、`Create` 或 `Start` 等显式生命周期入口；纯构造器不得访问文件系统或启动 goroutine。

在支持安全目录句柄的平台上，数据根、每一级日期目录和 journal SHALL 相对于已校验的父目录句柄逐级打开或创建，且不得跟随 symlink。目录类型与权限、journal 普通文件类型与权限 MUST 由实际打开的句柄校验；无法提供等价保证的平台 MUST fail closed 或使用经过测试的平台专属安全实现。

#### Scenario: Pure construction has no filesystem effect

- **WHEN** 调用方仅创建 Repository 配置或其他纯内存 Session 值
- **THEN** 数据根、日期目录、journal、lease 和后台 goroutine 均不会被创建或打开

#### Scenario: Reject a swapped path component

- **WHEN** 测试在目录遍历过程中确定性地把任一级日期目录或 journal 替换为 symlink、非目录或非普通文件
- **THEN** 创建或恢复在读取、repair、truncate 或 append 前失败
- **THEN** Session 数据根之外的目标 bytes 保持不变

#### Scenario: Validate every opened directory handle

- **WHEN** 数据根或某一级已有日期目录在支持权限位的平台上不是用户私有目录
- **THEN** Repository 根据已打开目录句柄的实际 metadata 拒绝继续
- **THEN** 不会依赖早先的路径 `Lstat` 结果继续打开子项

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

### Requirement: Replay never treats command progress as durable state

ReplayPlanner SHALL只从Exec ready、approval、started、result、Provider-native output 和 `background_exec_finished` 判断命令状态。命令progress、PID、spinner、实时输出chunk与后台handle不属于当前record vocabulary；即使宿主曾观察这些瞬态数据，resume也不得据此推断命令仍运行或尝试连接进程。

后台命令的实际完成 SHALL 仅由按原回执绑定的一份独立结算记录证明。

#### Scenario: Resume after a process crash
- **WHEN** journal包含Exec started但没有result且进程已经退出或状态未知
- **THEN** replay生成`outcome_uncertain`补偿而不查找PID、不连接进程、不重新执行命令

以上约束 SHALL 扩展到已实现工具统一活动投影；ready、approval、started、result、native commits 与已验证的独立命令结算是恢复依据，临时 sample 文本、工具进度、折叠组与浏览页不属于事实源。

#### Scenario: Restore without presentation state
- **WHEN** 进程曾显示搜索 running 或未提交文本后中断
- **THEN** 恢复仅从已验证事实生成活动，不保留伪完成状态或未提交文本

#### Scenario: Reject unbound process outcomes
- **WHEN** 完整的结算行位于原生配对之前，引用了不同回执或属于其他线程
- **THEN** 全量回放在任何修复前拒绝记录，不将其解释为进度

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

### Requirement: Stop facts atomically separate sample commitment feedback and turn completion

Stop 候选 batch SHALL 严格为 native(sample)、sample_usage、turn_stop_hook_planned，身份和连续 sample index 一致。checks plan 有序 1..8 refs；unavailable plan 仅表达 hook_config_invalid/hook_match_limit，不伪造空 checks 或运行。每项 started 单独 Sync，中间成功 finished 单独保存；只有连续成功前缀可启动下一 ordinal。每个计划恰好一次 decided，target/event/plan/run/ordinal 全部匹配。

全部通过 SHALL 将最后 finished、decided(passed) 和 turn_completed 同批；执行后阻断/错误/取消/不确定将 finished、decided 和 turn_failed 同批；预检/信任/预算拒绝仅 decided+turn_failed。正常授权 block 则将 finished 与 decided(continued, frozen feedback) 同批，冻结最终模型字节及本地交付义务，不同时保存 native feedback。续轮及文本额度在决定 Sync 时计入一次，交付或恢复不重复计费。第三次 continued 或 next sample index 超过普通上限必须拒绝；无 sample 余量不阻止当前检查通过或其他真实错误；只有正常 model 阻断尝试续轮时才以 tool_loop_limit_exceeded 关闭，none/exit2 保持 hook_denied。

决定 disposition SHALL 仅为 passed/continued/blocked/error/cancelled/outcome_uncertain；运行统计仍使用 continue/denied/error/cancelled/outcome_uncertain。passed 仅 code=ok 且全部项通过；continued 仅 execution-origin、code=hook_denied、有 sample/续轮额度及合法 model 冻结反馈；blocked 仅 hook_denied/hook_trust_denied/hook_trust_required/stop_hook_limit_exceeded/tool_loop_limit_exceeded；cancelled 仅 cancelled/session_interrupted_before_stop_hook；outcome_uncertain 仅 hook_outcome_uncertain 且有真实未决项。error 仅接受设计表中封闭的配置/匹配/输入/平台/运行/反馈/额度错误 code。processed 等于真实 finished 前缀数量，含终结项；未启动项不计数。真实运行结束后的取消或编码失败可改变最终决定，但不能改写已确认 finished。

决定 SHALL 保存封闭的 plan/hook 来源范围；hook 分支必须给出计划内真实 ordinal，plan 分支不得混入 ordinal。continued 的来源必须恰好是 processed-1 的最后实际阻断项，该 finished 必须 denied/hook_denied、exit_known=true/exit_code=0、cleanup_confirmed=true、非取消/超时，且该项声明为 model；不能借用同计划另一 model 声明或 exit 2 的拒绝伪造授权反馈。trust_denied 可以指向审查被拒项，但 processed=0 且无运行事实；恢复取消为 plan 范围，真实未决恢复为对应 hook 范围。全部通过、来源/共同输入/平台/headless/运行前总预算错误和项目间取消使用 plan 范围；实际运行或反馈错误、终结阻断及实际结果后的取消使用最后 finished 的 hook 范围。其他 source/code/ordinal 组合必须拒绝。

#### Scenario: Save one continued decision atomically
- **WHEN** 已信任 model 检查正常 exit 0 block 且全部额度有效
- **THEN** finished/continued 冻结意图同批；尚无 native 反馈，下一 sample 必须等待后续交付

#### Scenario: Reject a split passing terminal
- **WHEN** 完整 committed 记录有最后通过的 finished，但决定或 turn_completed 被拆到另一 batch
- **THEN** 拒绝语义损坏，不当作可补偿的成功检查

#### Scenario: Reject an over-limit feedback decision
- **WHEN** checksum 正确但第三次 continued、普通 sample 余量耗尽、反馈 bytes/digest 错误或实际来源项不是 model
- **THEN** 整体回放拒绝且 journal bytes 不变

#### Scenario: Recover only the genuinely started item
- **WHEN** 第 0 项通过、第 1 项 started 未 finished、第 2 项未 started
- **THEN** 只把第 1 项标为未决，不为第 2 项生成运行统计

#### Scenario: Cancel after a definite block
- **WHEN** Hook 已确定 denied，但 continued 决定接收前用户取消
- **THEN** finished 保持真实 denied，决定为 cancelled 且无交付义务，不伪造 cancelled 运行或第二个决定

#### Scenario: Reject feedback borrowed from another declaration
- **WHEN** 真实阻断项 feedback=none，但决定引用同计划另一个 model 项
- **THEN** 即使正文/校验和合法也拒绝，不能把另一声明的披露授权转移过来

#### Scenario: Reject an exit-two continuation
- **WHEN** exit 2 已确定 denied，却伪造为 continued 并携带 model 文本
- **THEN** 严格拒绝；exit 2 仍只能是无原文的终止拒绝

### Requirement: Pending stop feedback has one explicit native delivery

continued 决定后 SHALL 进入 feedback_pending，允许对已丢弃 prepared 候选的旧 committed 窗口执行至多一次自动摘要；plan 未闭合、候选未 discard 或交付后至目标 sample 首次请求前不得摘要。该状态只接受 [native(hook_feedback)] 或 [native(hook_feedback), turn_inputs_committed(steering), native(user_inputs)] 两种交付 batch，不携带 sample_usage。后者反馈在前、真实纠正在后，用户 pair 不能拆批或单独先保存。无实际 claim/合法输入关联不得生成 user_inputs。

交付 SHALL 绑定唯一 prior continued 决定及其最终冻结字节/来源/digest，所有 native roles 和真实 InputIDs/附件通过 Provider codec 交叉校验；Session 依赖已验证 pending 状态路由，不用 batch 长度猜 opaque role。交付 Sync/finalize 后清除待交付义务、推进实际 native entries 的 revisions，但不重复决定/反馈计费。重复交付、漏反馈而开始下一 sample/terminal、错误 target/role/顺序、正文重新渲染或跨目标摘要均为 corruption；合法 pending 尾部可本地补偿。

continued 接收后即使取消或请求预检失败，健康 journal 仍须以冻结字节完成反馈单独本地交付再关闭旧 turn；不能因该义务强制保存未接收的用户输入。复合交付 admission 前取消返还 claim；admission 后 Sync 成功则真实输入 committed 不返还；durability 不确定 poison，不再写替代 batch 或发请求。用户输入本地拒绝可重建反馈单独候选，不重做摘要。内存 finalize/宿主投影失败不能伪造历史回滚或再次交付。

#### Scenario: Deliver a correction with feedback
- **WHEN** continued 后实际领取合法 auto 输入
- **THEN** 三记录交付同批保存两种来源，反馈不伪造 InputID、真实输入保留原 ID/附件，Sync 后再采样

#### Scenario: Reconcile a pending feedback obligation
- **WHEN** 冻结决定完整保存但 native 交付不存在
- **THEN** 这是合法待交付尾部，恢复可纯内存生成一条反馈再关闭，不重跑或丢弃已接收义务

#### Scenario: Reject a torn compound meaning
- **WHEN** 完整 committed 记录含单独真实 steering 而遗漏本应同批的反馈，或重复反馈/错角色/错顺序
- **THEN** 回放失败，即使另有半行也不先修复；不能以输入已保存推断交付完整

#### Scenario: Avoid re-compacting fresh delivery
- **WHEN** 一/三记录交付已保存而目标 sample 尚未开始，随后又有 auto compaction_started
- **THEN** 拒绝该状态，最新反馈/纠正不能在模型首次消费前被摘要替换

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

### Requirement: Effective input recovery never reruns hooks or tool effects

Pre 的计划、started、finished、gate 及拒绝 result SHALL 保持现有 batch grammar：中间通过项 finished 单批，最后通过项与 gate continue 同批，实际阻断/错误/取消项 finished、gate/result 同批。系统只能在 finished 成功 Sync 后更新 C，在 gate continue 后建立 E 并进入普通候选/审批。无法确认提交时 MUST poison 并停止后续接收。

恢复 SHALL 从 O 加完整已验证 effect 前缀推导 C，结合实际 gate 决定是否存在 E，按相应分支校验审批 metadata、result、说明模式与后置事实；O 仍对照 native sample。未 started 的下一项只关闭旧 gate/call，started 无 finished 仅对该项补 recovery uncertain/unchanged；没有 continue 就没有 E，均不安装未保存输出、不读取配置/脚本或准备工具。gate continue 后无批准、批准后无 started、started 无 result 继续使用既有取消或不确定补偿；短说明不能伪装正常已准入结果。已有 durable result 原字节复用，output 缺口按原 call index 补齐。

已经确定完成的 Hook 结果 SHALL 在其原操作的必要完成批次收口，不被晚到取消改写；最终正常项仍与唯一 continue 同批。全通过后再出现 gate cancelled、同一次真实结果被保存为 recovery uncertain、已选中但冒用 gate_rejected 的 metadata 均是 corruption。取消只阻止尚未接收的后续检查/普通执行。

lease SHALL 连续覆盖验证、repair、补偿、writer Sync/Close；取消线性化、失败 poison、关闭超时持有 owner 规则保持。重复崩溃不能重跑脚本/工具、丢失已保存变化或重复结果/预算。完整语义错误必须在任何尾部 repair 前拒绝。

#### Scenario: Recover after an intermediate replacement
- **WHEN** 第 0 项 replaced finished 已保存，进程在下一项 started 前退出
- **THEN** 保留变化前缀并本地关闭旧调用，零配置/脚本读取、零候选/进程/文件副作用

#### Scenario: Recover an unfinished rewrite attempt
- **WHEN** 第 1 项 started 已保存但没有 finished，之前已有有效替换
- **THEN** 仅第 1 项补 recovery uncertain/unchanged，工具取消，未保存替换不会安装或重跑

#### Scenario: Recover after approval without execution
- **WHEN** 有效候选 allow 已保存而 tool started 缺失
- **THEN** 使用有效调用补 session_interrupted_before_execution，不复用批准、grant 或重新询问

#### Scenario: Recover a finished tool before native outputs
- **WHEN** 改写后的真实 result 已保存，Post 或 native outputs 尚未闭合
- **THEN** 复用冻结 preview/metadata 与既有后置补偿，按原调用顺序补 outputs，零工具重跑

#### Scenario: Retain writer ownership during recovery
- **WHEN** 恢复清理或 Sync 被确定性阻塞，另一真实进程竞争同一 thread
- **THEN** 竞争者 session_busy 且不 repair；原 owner 完成 Sync/Close 后才释放，续写 seq 单调且失败 bytes 不变

#### Scenario: Reject cancellation that rewrites a completed gate
- **WHEN** 最后正常 finished/continue 已完整保存，随后又记录 gate cancelled 或将其当作未完成恢复
- **THEN** 语义回放拒绝；合法晚到取消只能在原已选输入的普通执行路径中收口

#### Scenario: Preserve the selected input before ordinary approval
- **WHEN** E 的 workdir/目标与 O 不同，gate continue 已保存而普通批准缺失
- **THEN** 按 E 补非执行取消和短说明，不能因没有工具 started 而回退 O 或恢复 C 执行

#### Scenario: Reject a recovery note that hides a normal result
- **WHEN** 有合法准入及正常实际 result，却用恢复短说明替换完整 E 或伪造恢复预算
- **THEN** 在 repair 前拒绝；合法缺口补偿与原冻结结果必须按真实来源区分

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

### Requirement: Caller cancellation bounds semantic replay

完整回放及元数据回放 MUST 显式接收调用方的取消和截止时间，并在进入回放、物理切批前、语义回放的每批开始前（含初始元数据）、进入尾部验证前和返回成功结果前检查。完整回放在跨工具样本生成可见历史时也 SHALL 在样本之间响应取消。观察到取消或超时后不得开始后续批次、下一工具样本投影或成功交付部分计划。允许当前同步工作单元完成。在同一批次内部不得向调用方交付已消费一部分记录的状态。

取消和截止时间错误 MUST 能被调用方分别识别，不得映射成 Session 损坏。批次处理已经返回的真实错误须按原错误传播，不能在错误出口被迟到的取消覆盖。较早检查点已经观察到的取消不能被后续记录掩盖。只读回放没有可用结果时，调用方不得借空值推断日志空闲、允许修复、原生证据有效或分支源已损坏。此契约只约束只读回放，不能撤销已接纳的持久化动作。

#### Scenario: Cancel before replay or between batches

- **WHEN** 回放入口已取消，或已完成一个批次后、进入下一个批次前取消
- **THEN** 两种回放都返回可识别的取消错误，无可用计划或元数据。后一批次即便包含语义错误也不会被处理

#### Scenario: Deadline expires while producing history

- **WHEN** 已完成语义验证，在生成后续工具样本历史前已观察到调用方截止时间到期
- **THEN** 返回可识别的超时错误，不交付部分历史、用量或可执行补偿计划。元数据路径无需为支持取消而生成历史

#### Scenario: Cancel before handing off an otherwise valid result

- **WHEN** 最后一个批次或最后一个工具样本已处理，成功交付前的检查观察到取消，包括只有初始元数据的合法日志
- **THEN** 两种模式都返回取消和空结果，不使用局部投影，不发起依赖这次成功验证的修复、所有权移交或分支发布

#### Scenario: Keep ordinary corruption handling

- **WHEN** 当前批次先检出已提交的非法关联，返回该错误前没有更早观察到取消
- **THEN** 保持既有损坏拒绝和禁止修复规则，不能将其解释为取消或正常结束

### Requirement: Complete tool result records are independently verifiable

Session SHALL 在读取完整 `tool_call_result` 行时，仅凭该行的 envelope 和结果字段验证当前形状、唯一匹配的结果分支、内部语义、冻结预览与计费事实的一致性及行内可判定的 artifact 归属。检查 MUST NOT 依赖伪造的调用身份或工具参数。即使记录属于未完成批次，非法完整行也 MUST 在任何尾部修复、结果投影或恢复写入前被拒绝。

仅 structured Exec 的交接分支 SHALL 允许 `backgrounded/user_backgrounded`。单行只允许相对 workdir、未知退出、零耗时和计数、全 false 标志、两流 `not_needed`、无 descriptor、符合额度的固定正文和适用改写说明。回放再用实际调用逐字核对改写、有效目录、实际额度、逐次批准、准入、组内末项和已记录的检查事实。回执必须使用真实执行的输入选择证据。存在后置计划或同步前置模型反馈义务时禁止交接，不能因反馈正文为空而放行。禁止用当前 Hook 声明推断历史准入。

#### Scenario: A corrupt complete result precedes a torn tail
- **WHEN** checksum 正确的完整结果行混入其他工具的 metadata，或 Task 成功确认与该行携带的更新不一致，后面还有残缺尾行
- **THEN** 读取失败，原 journal 字节不变，不丢弃该完整行、不修尾、不发布新状态

#### Scenario: A self-contained result has no ready record in the decoder
- **WHEN** 结果的所有行内约束成立，但解码单行时还没有 ready、审批或执行证据
- **THEN** 可解码为已验证行内约束的载荷，不据此认定该调用已获准执行、可恢复配对、可授权 artifact 或已应用任务更新

#### Scenario: An incomplete batch does not establish an execution
- **WHEN** 尾批未写完，批内已经写完的每行都通过独立校验，但尚无完整批次可用于真实关联
- **THEN** 只对已提交前缀执行关联校验，保留原有残批修复边界，不把该尾批的单行计入执行、预算、Task 或引用状态

#### Scenario: A contradictory search field cannot disappear during conversion
- **WHEN** Grep 结果的模式为 `content`，某个匹配项同时携带非零 `count`，其余字段均合法
- **THEN** 在完整行解码时拒绝，不得丢弃 `count` 后把该项当作合法内容匹配，也无需等待真实请求才能判定错误

#### Scenario: Reject a fabricated receipt
- **WHEN** 一条完整的交接回执含有退出码、保存引用、真实输出，或其错误码不匹配、所属能力有误
- **THEN** 拒绝单行。完整且形状合法但缺少准入、输入证据不符或不允许交接的回执在回放时拒绝

### Requirement: Result binding uses the selected real invocation before projection

系统 SHALL 在提交在线结果及回放已提交结果时，依据同一调用的真实 ready、门禁决定和适用的执行接纳证据验证身份、工具类型、wire 变体与可由实际输入证明的结果字段。通过改参后按有效输入检查，门禁拒绝按原始输入和未执行语义检查。缺失可信来源或关联冲突时 MUST 拒绝该结果，禁止据此扣费、投影、配对或修尾。只有在线且可信调用证据完整时才能按既有执行器失败规则另行冻结该调用的失败结果。已存的损坏事实 MUST NOT 通过在线失败替代或恢复补偿被修正。

#### Scenario: A valid Grep result describes another output mode
- **WHEN** 成功 Grep 结果的模式和可见匹配项彼此合法，但模式与真实请求指定的模式不同
- **THEN** 行内验证可以成功，关联验证必须失败，完整回放和元数据回放均拒绝该前缀，不能改写日志或重建原生输出

#### Scenario: Online rejection preserves the actual execution boundary
- **WHEN** 已接纳的调用收到与真实输入不符的执行器返回值，原始调用和准入仍可信
- **THEN** 原值不写入、不授权 artifact、不提供覆盖证据。只读调用沿用有界错误，已经进入独占执行器且无法确认效果的调用保留不确定结果语义。不得重试执行或把不确定效果描述为未执行

#### Scenario: Matching identities do not prove the input
- **WHEN** invocation 身份、能力和 wire 一致，但 Read 请求区间、Skill 的名称或参数、ReadArtifact 的 ID 或区间与真实调用不符
- **THEN** 在线与回放均不接受该值为调用的真实结果，即使其内部元数据、附件或页面自洽

#### Scenario: A rewrite or rejection determines the only valid input
- **WHEN** 原始 Write 的路径或内容被已确认的改参替换，或门禁在允许执行前拒绝
- **THEN** 已执行结果必须与有效路径和适用的成功计数一致，门禁拒绝仅接受原调用的未执行结果，二者不可交换证明

#### Scenario: Structured decisions must match their actual prompts
- **WHEN** Question 的回答自身合法但不属于本次提问，或成功 Task 的完整更新与本次提交的任务输入不符
- **THEN** 拒绝该结果，不把回答或更新呈现为已确认，不尝试重问或重做任务

#### Scenario: Valid frozen results round trip without reconstruction
- **WHEN** 合法的当前格式记录经完整回放、元数据回放和恢复读取
- **THEN** 两种回放对合法性结论一致。完整恢复保留原始身份、冻结预览、改参说明、反馈与引用，元数据回放无需构造或发布 Provider 历史

### Requirement: Replay preserves the local invocation scope of the committed prefix

完整与元数据回放 SHALL 对相同已提交前缀执行相同的本地身份唯一性校验。恢复后继续调用 MUST 继承所有已验证的就绪身份，包括缺少结果、随后被本地补偿以及处于非活动历史窗口的调用。身份只由就绪事实建立，后续结果和补偿不得再次登记为新调用。

#### Scenario: Continue after restoring an unfinished call

- **WHEN** 已有 `tool_call_ready` 而结果或输出尚不完整，恢复完成必要补偿后新采样生成相同本地 ID
- **THEN** 该调用仍受历史约束。重复打开线程不追加重复结果，不因补偿改变调用身份或授权

#### Scenario: Preserve inherited identities through branching

- **WHEN** 历史分支包含父线程的一段已提交历史
- **THEN** 只继承该段及其祖先实际包含的调用，不能重用继承段中的 ID。未复制的父线程后缀和其他独立线程不参与判重

#### Scenario: Bind activation to the target before the first online sample

- **WHEN** 已验证的分支第一次激活，尚未关闭重开，其继承部分包含已压缩或先前被拒绝的工具调用
- **THEN** 首次在线采样和随后重开使用相同身份范围。目标不能将继承的同名调用当作新调用，也不能凭继承的身份取得来源线程的输出访问权
- **WHEN** 分支准备在接管前取消，来源继续使用，或用户新建独立根
- **THEN** 来源保有原有全部占用，已准备的目标不能改变来源。新根没有来自来源的身份占用

#### Scenario: Reject a duplicate committed prefix consistently

- **WHEN** 日志的两个完整就绪批次复用同一本地 ID，或同一完整批次内复用
- **THEN** 两类回放都拒绝为损坏，不进入修复、写入或工具执行。只有未提交的可修复尾部不构成身份占用。被取消的回放不能交付部分身份集合

### Requirement: Root metadata binds the effective service

每份根日志的 `session_meta` SHALL 包含必填的 `service_id`。服务标识是有效 API 前缀的 UTF-8 字节的 SHA-256 摘要，表示为 64 个小写十六进制字符。前缀取自校验后的目标 URL，使用拼接协议端点前的转义形式，仅移除末尾的字面 `/`，保留编码斜杠和其余差异。协议端点、传输模式、配置名、凭据及其引用不参与计算。标识只供服务匹配，不证明服务器或用户身份。日志 MUST NOT 保存服务地址或配置名。

构造与读取 MUST 拒绝缺失、重复、空值、非字符串或格式非法的标识。既有开发日志缺失该字段时不得补写、推断服务或迁移。完整与元数据回放均须验证根绑定，不能由后续分支覆盖根错误。

#### Scenario: 区分字面斜杠和转义路径

- **WHEN** 两个目标仅末尾字面斜杠数、配置名或密钥不同，另一个目标将末尾斜杠编码为 `%2F`
- **THEN** 前两者的根服务标识相同，第三者不同。将 HTTP 改为 HTTPS，或改用其他主机、端口或 API 路径也产生不同标识

#### Scenario: 拒绝缺少有效绑定的根

- **WHEN** 日志含缺少 `service_id` 或使用非规范标识的根记录，后面另有完整分支标记
- **THEN** 校验失败，不从分支或当前配置补齐，不修改原文件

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

### Requirement: An independent command outcome binds to one paired invocation

`background_exec_finished` SHALL 为单条独立批次的唯一当前记录，具备专用强类型构造、严格解码及校验。envelope 使用原 session、thread、turn。负载包含 invocation、原 `tool_call_result` 实际序号、来源、状态、稳定码、冻结本地预览和 Exec 终态元数据。禁止加入 PID、系统句柄、未经授权的正文或宿主存储路径。`execution` 只接受真实进程终态，按原候选正文额度验证预览与元数据、流归属及引用。`recovery` 只允许 `outcome_uncertain/background_interrupted`、固定未知说明、原目录、未知退出和无输出证据，不得带引用。完整非法行即使位于未完成批次也 MUST 在修复前被拒绝。

#### Scenario: Install a late result for the original turn
- **WHEN** 一条已交接且已原生配对的命令在后续回合中结算
- **THEN** 只在配对完成后的空闲边界、后续组已确认且尚未准备下一调用、或完整工具段之间接受。不得拆开输入选择、审批至准入、结果与检查、原生提交、Stop 反馈、压缩与 SessionStart 等连续前缀。原调用不变，来源回合不重开，不改变当前回合、原生历史、预算、使用量或调用顺序

#### Scenario: Reject impossible transitions
- **WHEN** 已结算的回执收到第二条结论，未结算时又开始修改或接管另一命令，或把结论插入受保护的连续前缀
- **THEN** 拒绝回放，不允许以尾修、替换旧记录或创建第二个调用处理

#### Scenario: Validate a complete line before repair
- **WHEN** 有一条完整结算行含未知字段、非法来源、恢复携带文件、伪造状态或超限预览，尾部还有半行
- **THEN** 拒绝加载且保留原文件字节，不投影或补写结论

### Requirement: Dynamic evidence is closed and independently verifiable

当前工具事实 SHALL 使用唯一的 MCP 分支，不新增连接记录或内部版本。ready 除原身份和顺序以外还须有来源枚举、服务和原名、模型名、有效输入与可选输出约束、定义元数据摘要、定义和执行绑定摘要及规范参数。按本次有效约束、元数据摘要及原生输入重算模型名映射、严格模式、参数和定义身份。执行绑定摘要须包含该服务发现与选择代次，离线只核对跨记录关联，不能从摘要推导执行资格。审批元数据须匹配该目标、绑定、候选、执行限时和真实预览额度。禁止混用文件目标或命令形态。执行只允许来自 `interactive` 的本次 `allow_once`。用户拒绝与中止分别按原决定关闭。`interruption` 只能中止。`mcp_invalidation` 只能拒绝该 MCP 候选，且必须与无用户反馈的 `denied / mcp_definition_changed` 结果同批。禁止授权、委托、Hook 或策略绕过。

结果 MUST 验证与原输入、审批、准入、表示、字节预算、保存来源及原生输出的一致性。编码后单条记录与原生提交各不超过 16 MiB，整批不超过 64 MiB。无命令行、启动授权、服务目录全集、其他工具的选择、共享草稿、RPC ID、进度、可恢复的执行句柄、stderr、原始报文、凭据或未经披露检查的正文。封闭字段缺失、重复、未知或交叉错配时拒绝。

#### Scenario: Detect a reassigned tool despite valid record checksums
- **WHEN** 替换了服务、原始工具名、有效输入、候选绑定或冻结结果并重新计算普通记录校验和
- **THEN** 与同批原生证据或后续关联不符时拒绝加载，不查在线配置修补

#### Scenario: Refuse fabricated approval
- **WHEN** 以会话授权允许 MCP、以失效来源批准调用、给内置工具构造失效来源或在失效拒绝后接纳 started
- **THEN** 拒绝该状态转移，不能凭已有工具名或批准字段放行

#### Scenario: Keep progress and unrelated capabilities out of the journal
- **WHEN** 试图在某次 MCP 的 ready、审批或结果中混入进度令牌、未调用的共享清单，或将同名新选择的绑定摘要套到旧决定
- **THEN** 拒绝额外字段与关联失配，不允许用进度代替执行准入或结果

### Requirement: A rejected peer carries verification evidence only

整批纠错中的 MCP 同伴 SHALL 只在既有 `provider_native_commit(sample)`、`sample_usage`、`tool_batch_rejected`、`provider_native_commit(tool_outputs)` 同批序列出现。除原同伴字段外仅保存证明原声明、约束和参数一致的有限证据与规范参数摘要。必须从同次原生调用重算，原因仅允许 `batch_not_executed`。不得包含参数副本、执行绑定、invocation、审批或可读引用。

#### Scenario: Reject mismatched peer evidence
- **WHEN** MCP 同伴的参数摘要、位置或输出与原生批次不一致，或组内没有可纠正文件问题
- **THEN** 整批无效，不创建待执行项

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

### Requirement: Distinct child journals can initialize shared directories concurrently

两个子日志共享的日期目录 SHALL 支持并发首次建目录。每级从已核验的父句柄打开。若目录缺失且创建时同伴已建成，须与自己建成或原有目录一样，以不跟随链接的目录句柄重新核验实际类型、所有者、私有权限和目录项身份。发布者须确认所依赖父目录项耐久。仅对共享目录组件处理这种竞争。保留暂存独占、正式目标禁止覆盖、文件和目录同步、原句柄租约及路径复核。检查和恢复不得建目录。

#### Scenario: Race on the first shared path
- **WHEN** 两项使用不同子身份，在同一缺失的日期目录创建时相遇，其中一方已经建好但尚未同步父目录
- **THEN** 另一方遇到 EEXIST 后复开并验证，独立确认父目录项耐久。条件满足时两份日志各发布一次，分别持有自己的租约

#### Scenario: Never trust a colliding entry
- **WHEN** 竞争后目标为链接、普通文件、权限不符或已被替换，父目录 Sync 失败，或正式日志目标已存在
- **THEN** 禁止继续发布或覆盖。能确认尚未发布且回滚成功的普通目录错误仅导致本项启动失败。正式目标冲突、发布不明或回收失败须先通知封锁再等待剩余清理，禁止宣称成功

### Requirement: Adjacent foreground admissions have a bounded replay order

父日志的调度校验 SHALL 只允许同一父采样相邻两个 Agent 在同一独占屏障内重叠准入。前序屏障及需要等待的后台命令已经结清，两项分别以原调用顺序写入独立的 `tool_execution_started`。第二项启动早于前项结果时，两项的绑定额度均必须为完整 32 KiB，且当时符合两项完整预览的累计预算。单项仍使用本位置原有动态额度。不得重用子身份、重复准入、跨其他调用或在上一对尚未结清时开始下一对。全部 `tool_call_result` 仍按原索引逐项提交，最后只允许一组匹配的原生 outputs。完整回放、元数据检查与活动尾部须共享按原位置和序号识别重叠的约束。主回放与元数据在第二项 started 当时验证跨采样预算和命令状态，尾部计划复核组内结构与绑定，不得以末尾余额或后来已出现的结果追认启动。禁止使用计时、进度或新格式字段决定顺序。

#### Scenario: Recognize a pair from its admitted positions
- **WHEN** 两个相邻 Agent 都有合法 started，随后日志结束，或只有前项有结果
- **THEN** 保持所有已提交的原始身份、额度和次序，分别返回两个或一个待核验位置。两项均有结果但整组原生配对缺失时只需按原序补配对并结束旧回合

#### Scenario: Refuse a sliding window
- **WHEN** 三项委派包含三个连续 started，或前两项 started 后只有第一项结果就出现第三项 started
- **THEN** 一律拒绝该日志，第二项不可同时属于两个批次。即便首项的结果已确认，第二项在首项结果前已准入的事实仍可通过原序号核对

#### Scenario: Reject crossed barriers and forged headroom
- **WHEN** 相邻启动跨未结清的普通读取、独占操作、同步检查或后台命令，后项先交父结果，或者两项绑定额度无法同时容纳
- **THEN** 在任何补偿和修复前拒绝，禁止以只读、预览最终较短或缺失文件解释非法次序

#### Scenario: Start a new batch only after a normal boundary
- **WHEN** 以 S 表示 started、R 表示结果，除次序外所有约束满足，且均为普通执行
- **THEN** S0 R0 S1 S2 和 S0 S1 R0 R1 S2 均合法。S0 S1 R0 S2 即使后来出现 R1、R2 仍非法

### Requirement: Explicit reconciliation facts cannot authorize another execution

含委派的工具组 SHALL 从首个可见的恢复结果（预算原因为 `BudgetRecovery`）起只按序收尾。不确定结论也禁止后续新执行。禁止新的准备、审批或 started，只允许已有事实要求的后续结果、检查收口及一次整组输出。已在补偿前准入的同伴可交付匹配的真实凭据或按缺证补偿，未准入后缀只能按恢复规则取消。其他工具在线不确定时的既有取消路径保持有效。以上限制须跨原生配对继续有效，禁止同轮插入输入、异步续轮、自动压缩、新采样或成功关闭。存在本组结果或同步检查不确定时只接受 `turn_failed(outcome_uncertain)`。只有明确恢复补偿且无不确定时只接受 `turn_failed(session_interrupted)`。已存在的后台命令和其他独立运行事件仍按原契约收口。

#### Scenario: Finish an already started peer after uncertainty
- **WHEN** A 和 B 已准入，A 因缺少完整凭据补不确定，B 有完整凭据，C 只存在 ready
- **THEN** 允许 B 的原执行结果和 C 的恢复取消，拒绝 B 无凭据的普通启动失败、C 的新 started 或伪造的普通执行。输出后仅允许按不确定原因失败关闭旧回合

#### Scenario: Refuse execution after compensation on either side of outputs
- **WHEN** 已补未准入 Agent 的恢复取消，或曾为已准入项补不确定，随后出现新准备、批准、启动、配对后同轮追加、自动压缩、再次采样、成功终态或错误的失败原因
- **THEN** 主回放和元数据检查拒绝非法前缀，活动尾部也不能把已补偿项当成普通执行屏障的解除。整组输出后再中断仍能判定正确的唯一失败原因

#### Scenario: Do not infer recovery from valid execution results
- **WHEN** 两份结果均为有据可验的正常执行结果，日志没有显式补偿或不确定事实
- **THEN** 按普通配对规则允许合法续写，不能以相邻启动、完成时间或子文件现状推测发生过恢复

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
