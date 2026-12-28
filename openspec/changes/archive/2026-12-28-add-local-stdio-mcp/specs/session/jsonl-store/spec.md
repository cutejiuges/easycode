## MODIFIED Requirements

### Requirement: Session records use one strict unversioned envelope

每条 JSONL record SHALL 使用唯一当前、强类型的 envelope，至少包含单调 seq、UTC timestamp、session/thread/turn identity、event kind、batch 边界、checksum 和受控 typed payload。所有当前 records 均为恢复必需事实；envelope MUST NOT 携带 `required`/`optional` 选择字段，也不得透传未知 kind 或未知 payload 为 opaque Session record。

每个 `turn_started` 的强类型 payload MUST 包含非空 `activation_id`，由实际取得该会话提交权的实例提供。同一实例的各 turn 沿用该身份，恢复、重入同一线程或切换到分支均建立新身份。缺失、空值及旧空对象在 repair 前拒绝。直接替换当前固定 fixture，不添加独立激活记录。激活身份仅供归属校验，不传入模型或稳定缓存前缀。

当前记录词汇中的 `tool_call_ready`、`tool_approval_decided`、`tool_execution_started` 和 `tool_call_result` SHALL 具有专属 typed constructor、strict decoder 与 validator。`tool_call_ready` SHALL 保存 invocation ID、Provider call ID、Provider wire kind、sample/call index、capability，以及与 `Read`、`Glob`、`Grep`、`Patch`、`Write`、`Exec` 、`ReadArtifact`、`Skill`、`Question`、`Task` 或 `MCP` 匹配的完整 typed input；`tool_approval_decided` SHALL 保存 request/invocation identity、candidate fingerprint、typed outcome、decision_source 及仅适用于 hook 来源的封闭关联凭据、仅适用于 deny 的有界反馈与不含绝对路径、正文、环境值或命令输出的安全 metadata；`tool_execution_started` SHALL 引用同一 invocation 并表示 executor 接收线性化点；`tool_call_result` SHALL 保存终态 status、稳定 code、完整有界模型 preview 与 capability 对应的非敏感 typed metadata。Exec metadata SHALL包含相对workdir、exit/timeout/cancelled/truncated状态、duration、stdout/stderr计数及各流 typed 保存状态与 descriptor 和必需预算元数据，不得包含PID、绝对路径或环境。工具 records MUST NOT 保存 input revision、result codec revision、执行器额外采集的完整 base/final 文件快照、完整 diff、临时文件路径或可执行 Provider wire item。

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

### Requirement: Sample usage is committed atomically with its sample

每个成功 Provider sample SHALL 在一个 durable batch 中依次写入 `provider_native_commit`、`sample_usage` 以及该 sample 的后续边界。无 tool call 的 sample 接纳异步额外采样时，第三条必须为同一目标的 provider_native_commit(async_hook_context)。其余最终候选在无同步 Stop 且来源合法时后续边界为 turn_completed，有同步 Stop 或来源不可判定时为 turn_stop_hook_planned；含可执行 tool calls 的 sample 后续边界为一个或多个按 call index 排列的 `tool_call_ready`，输入联合覆盖 Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question、Task 与 MCP。整批未执行时后续边界只允许 `tool_batch_rejected` 紧跟同组的 `provider_native_commit(tool_outputs)`。同一 batch MUST 使用相同 session/thread/turn 和 batch identity并获得连续seq；只有整个batch成功Sync后才能确认任一事实或读取Patch目标。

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

## ADDED Requirements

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
