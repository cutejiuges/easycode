# context/compaction Specification

## Purpose

定义手动压缩整个有效模型上下文的用户与恢复契约，使双 Provider 在保留原始历史、工具配对和权限事实的同时生成可继续工作的摘要，并能在取消、失败或进程退出后确定唯一有效窗口。

## Requirements

### Requirement: Manual compaction summarizes the complete active window

用户显式请求手动压缩时，系统 SHALL 总结整个当前有效窗口。尚未安装本地 checkpoint 的窗口按序包含存在时的目标初始摘要及全部本地已提交原生历史。后续窗口包含最近成功安装的摘要及其后的原生提交。系统 MUST 保留完整原始历史，MUST NOT 自动裁掉旧内容、保留任意局部片段、分块重试、切换模型或调用服务端专用 compaction API。摘要 MUST 有明确的压缩来源，不得伪造用户输入、普通 assistant 回答或用户授权。没有真实对话历史、只有目标初始摘要或最近成功压缩后没有新增真实对话提交时 SHALL 以 `nothing_to_compact` 在网络和 Session 写入前拒绝。

#### Scenario: Compact once and continue
- **WHEN** 用户对包含已闭合工具调用的历史执行手动压缩并成功提交新摘要
- **THEN** 下一普通请求包含摘要及之后新增内容，不重发被覆盖的原文；原始工具配对与 transcript 仍可查询
- **THEN** 压缩本身不创建普通 turn 或发起普通续写

#### Scenario: Compact a second window
- **WHEN** 第一次成功压缩后新增原生提交，再执行手动压缩
- **THEN** 摘要请求包含前一摘要和新增提交，不重新加载全部归档前文
- **THEN** 原 journal 前缀保持不变，两个压缩边界均可回放

#### Scenario: Avoid repeated empty work
- **WHEN** 空会话或成功压缩后未新增原生提交时再次请求压缩
- **THEN** 返回 nothing_to_compact，零网络、零 started record，窗口不变

压缩 SHALL 另外冻结该 compaction_started 之前完整 committed 前缀的任务进度状态，并把精确、有界快照作为宿主生成的来源明确任务段放进新 checkpoint 的 Provider 原生摘要包装。当前状态只取该前缀最新成功 task.progress result：从无成功更新为 none，最新成功空列表为 clear，最新成功非空列表为 snapshot。失败、取消、预算拒绝及未完成调用不推进状态。不得让模型生成的摘要复述、推断或覆盖该快照，也不得每次普通 sample 额外注入同一清单。

Task 包装 SHALL 保留完整任务文本、顺序、状态、activeForm 及存在时的说明，只表达模型报告的清单；它不是新用户输入、权限、验证证明或执行计划批准。source seq/turn/invocation 仅用于持久化校验，不进入模型包装；工具 facade profile 只保留在原始 TaskInput 事实，domain 更新、状态与 checkpoint 不携带它。none 不添加任务正文，clear 必须明确当前清单已清空，不能从自然语言摘要复活旧列表。

#### Scenario: Preserve a complete task snapshot during compaction
- **WHEN** source 前缀最新成功更新含多个任务，模型 generation 遗漏任务或声称不同进度
- **THEN** 新原生窗口确定性保留源快照完整内容，UI 当前状态仍只来自已验证 ledger；模型 generation 单独真实保存且不被伪改成完整任务列表

#### Scenario: Preserve an explicit clearing across repeated compaction
- **WHEN** 旧窗口曾有任务，最近成功更新是空数组，随后压缩两次
- **THEN** 两次 checkpoint 的状态均为有真实来源的 clear，原生包装明确没有当前列表，旧摘要任务不能复活

#### Scenario: 初始摘要不能单独再次压缩
- **WHEN** 刚创建或恢复的摘要分支只有初始摘要，用户执行手动压缩，或首轮输入候选触发自动阈值
- **THEN** 手动操作返回 `nothing_to_compact`，自动路径按无可压缩历史回到原输入预检。均不发摘要请求、不接纳压缩检查或保存开始记录。未提交输入不进入摘要

#### Scenario: 从目标窗口继续压缩
- **WHEN** 目标分支已提交真实对话，第一次本地压缩时原始源线程不可用
- **THEN** 只向目标发送含一次初始摘要、实际目标增量及本次压缩所需上下文的原生摘要请求。任务快照仅依据目标日志。成功安装后下一请求使用新窗口，源日志和已覆盖的初始摘要不会再次注入

### Requirement: Summary generation is bounded and cannot execute tools

摘要输入 SHALL 只由对应 Provider 的原生有效窗口编译，保留当前模型、稳定工具目录和项目指令；共享语义投影 MUST NOT 反向生成请求。可选保留重点 SHALL 是合法 UTF-8、去除外围空白后不超过 16 KiB 的文本，可为空。启用 PreCompact 时，最终重点 SHALL 先保留用户规范化的手动重点，随后按冻结的检查顺序追加获准的摘要重点。整个组合 SHALL 计入同一上限。这些内容只供本次摘要请求使用，不作为普通用户任务提交。摘要请求 MUST 在 wire 上禁止工具选择并在响应消费端拒绝工具调用，且不得启动工具执行器、审批或子代理。网络操作 SHALL 有 120 秒期限并支持更早的用户取消和有 owner 的清理。手动压缩、自动压缩和独立分支摘要生成均只能在基础预检通过、对应的 `compaction_started` 或 `fork_summary_started` 成功 Sync、PreCompact 已确定允许且最终请求预检通过后发出。独立分支摘要使用手动作用域，无用户保留重点，只向当前源服务请求。压缩前检查使用独立有界额度，Provider 响应归并期间禁止因响应内容启动 Hook。已接纳的异步检查可按 `extension/pre-compact-hooks` 继续运行和结算。

摘要 MUST 为完整成功响应中的非空 UTF-8 文本，正文最多 256 KiB；refusal、截断/incomplete、协议失败、tool call、空白或超限文本 MUST 失败，不能用部分文本或错误正文形成成功 checkpoint。系统 MUST 按 typed 终态处理错误，不得按文本包含某个词判断成功。摘要生成 SHALL 关注最新任务、用户纠正、约束、已完成及验证、关键决策/文件、未解决问题和下一步，不要求披露推理过程。

#### Scenario: A server returns a tool call despite disabled tools
- **WHEN** 任一 Provider 的摘要响应包含工具调用
- **THEN** 压缩失败，模型工具执行、普通工具审批和 Provider 响应引发的副作用次数为零，旧窗口不变

#### Scenario: Reject incomplete output
- **WHEN** 摘要响应先产生文本再断流、取消或以输出长度限制结束
- **THEN** 部分文本不作为摘要提交，不发布 completed

#### Scenario: Preserve protocol meaning
- **WHEN** 成功摘要正文包含正在总结的错误日志词语
- **THEN** 系统不因正文含 Error 等词语拒绝它，而按合法终态和候选验证判断

#### Scenario: Reject incompatible endpoints without fallback
- **WHEN** 用户配置的 base_url 拒绝禁用工具或摘要输出限制字段
- **THEN** 报告安全压缩失败，不自动删除保护字段、换 API 或重试

摘要端拒绝已发送请求、响应过长或流失败时 SHALL 结束当前压缩或分支摘要操作。它不能重复执行检查、裁剪原窗口或重发另一摘要。OpenAI 已有的生成请求发送前 WS 握手回退 SHALL 使用同一通过决定及同一冻结的完整摘要输入，保留原传输分类。

任务保真 SHALL 由已验证 typed 状态和确定性宿主包装实现，不能要求模型摘要回显全部列表后再把其文字当成事实。摘要请求仍只由对应 Provider 原生有效窗口编译，冻结的任务状态仅供候选 checkpoint 构造和核验，不从共享语义投影反向生成原生调用。切窗压缩的真实 generation、其推理/usage 和宿主任务段 MUST 保持可区分；ProjectCheckpoint 的单向摘要继续返回真实模型摘要，不把宿主 task JSON 伪成模型生成文本。

#### Scenario: Separate generated summary from the exact task wrapper
- **WHEN** Provider 成功生成合法摘要，宿主随后将冻结任务快照包装进候选原生摘要
- **THEN** generation 的原始文本与 provenance 保持不变，任务段可独立从 typed 来源验证；任务段不是 assistant sample、user InputID 或新的 tool output

#### Scenario: Keep task handling inert while summarizing
- **WHEN** 摘要 generation 或已提交任务文本包含待办、工具名或操作指示
- **THEN** Provider 摘要生成阶段零任务更新执行器、审批、工具、Hook 或子代理调用，原清单来源不变化

#### Scenario: Bound summary focus to a single request
- **WHEN** 用户提供手动保留重点，已受信任的 PreCompact 声明显式授权发送合法摘要重点
- **THEN** 两家 Provider 的摘要请求都保留用户规范化重点在前，随后附加已授权的 Hook 重点，普通请求、普通用户输入、稳定前缀、清单及权限状态不因附加文本直接变化

#### Scenario: 分支摘要遵循相同的生成限制
- **WHEN** 源端分支摘要通过同步门禁，但任一 Provider 返回工具调用、截断或仅有推理的响应
- **THEN** 生成不能交付审阅，不执行工具，不创建目标，不重发，不以旧摘要替代。源窗口与任务保持原状

### Requirement: Compaction validates input and replacement budgets

摘要请求 SHALL 执行独立输入估算和编码上限预检，并将实际摘要输出上限纳入预算。窗口已配置时，摘要输入估算加摘要输出预留及安全余量 MUST 不大于窗口；估算 unknown 时 MUST 返回 `compaction_budget_unknown`，明确超限返回 `compaction_budget_exceeded`。普通采样的 unknown 非阻断行为不变。基础预检 SHALL 对原始重点及当前摘要预算执行既有全部无副作用检查，即使存在匹配的 PreCompact 声明。存在追加重点时，PreCompact 完成后 SHALL 重新验证实际完整请求的估算与编码。原始重点保持原样时，基础预检已经覆盖最终请求。最终预检 MUST 使用同一来源、冻结的推理设置和任务状态，不得截断、静默丢弃已获准的重点或回退为未追加的请求。

用于在当前线程安装 checkpoint 的候选摘要 SHALL 按同一当前规划算法重新估算；只有估算完整、总量严格小于原有效窗口，且配置窗口时满足普通有效输入上限，才能安装。无缩减 SHALL 返回 `compaction_no_reduction`。无窗口配置时不得推断容量，仍要求可编码、估算可比较且确有缩减。所有算术 MUST 检查溢出或饱和，现有 native/record/batch bytes 上限不得放宽。

#### Scenario: Reject a request before any durable start
- **WHEN** 已配置窗口且基础摘要请求加预留明确超限
- **THEN** 拒绝本次压缩，零压缩及检查记录、零 Hook 命令、零摘要网络调用，旧窗口不变。自动路径已有的 turn/tool/Stop 事实继续有效

#### Scenario: Reject focus that exceeds the final compaction budget
- **WHEN** 基础预检通过，但已授权的 Hook 重点使最终组合超过总文本、编码或窗口预算
- **THEN** 以持久化 `compaction_budget_exceeded` 终止，摘要计量为 unavailable，Provider 摘要请求次数为零，旧窗口和任务状态保持原值

#### Scenario: Keep the old window after an ineffective summary
- **WHEN** 生成摘要合法但新窗口估算大于等于原窗口
- **THEN** 持久化失败终态并保留可信 usage，旧窗口不变，不自动再次压缩

#### Scenario: Compact without a configured model window
- **WHEN** 无窗口配置且摘要请求可编码、候选估算完整并有缩减
- **THEN** 允许成功压缩，但查询不显示容量百分比或保证未超出服务端窗口

切窗候选检查 MUST 包含完整原生摘要包装及 Task 段的真实编码和 footprint，不能只检查模型 generation 或计数确认。任务最多二十项及既有文字/规范快照上限仍适用；完整 wrapper、checkpoint、record/batch 的现有边界不得放宽。合成候选过大、unknown、没有缩减或超窗口时，压缩失败并保留旧窗口；不裁剪任务、不丢 activeForm/说明、不把部分清单声明为成功，也不自动重试另一摘要。

#### Scenario: Reject an oversized combined summary and task snapshot
- **WHEN** generation 与任务快照各自合法，但完整包装使候选 checkpoint/record 编码超限或无法缩减原窗口
- **THEN** 沿对应预算/候选失败路径保留旧窗口，不安装部分列表、不放宽大小限制，真实摘要计量仍按原来源保存

#### Scenario: Use native footprint to cover the complete wrapper
- **WHEN** 语义摘要仍只含模型生成文本，而原生包装另含完整任务快照
- **THEN** 候选普通预算及缩减比较使用覆盖完整原生 footprint 的计划，任务段计量一次且不能漏算

切窗候选规划 SHALL 在同一 committed_history 元数据中使用该候选冻结任务状态的内容 stamp；依照 context/planning，none 省略 task_content_digest，clear/snapshot 使用 SHA-256(CanonicalJSON({state, update})) 的 64 位小写十六进制摘要，排除所有来源身份与 facade profile。它不改变 generation、不增加 source/网络正文或 token；成功压缩前后的估算仍由语义/完整原生 footprint 的覆盖值决定。相同 revision/token/summary 下不同任务不能因估算相同而共享历史内容 fingerprint。

#### Scenario: Plan equal-footprint candidates with different tasks
- **WHEN** 两个压缩候选的真实模型摘要、context revision 和完整原生估算相同，规范任务内容不同
- **THEN** 候选历史 fingerprint 不同，估算各只覆盖实际完整原生包装一次，任务来源身份不进入 stamp

独立分支摘要生成 SHALL 沿用源端完整摘要请求的输入、输出、编码和 PreCompact 重点预算。因源窗口不会被替换，不能使用源端切窗的严格缩减判据或合成源任务包装来拒绝生成。目标按 `context/fork-summary` 独立核对完整初始窗口，不能通过删减已审阅文本、自动请求另一份摘要或调整推理设置满足预算。

#### Scenario: 短对话也能独立生成
- **WHEN** 源对话很短，生成的交接文本不比该对话短，但源请求与目标初始窗口各自符合预算
- **THEN** 可进入独立审阅，不报告切窗无缩减。对同一源会话执行真正的手动或自动压缩时仍须严格缩减才能安装

### Requirement: Window installation follows durable success

每次切窗压缩 SHALL 具有独立 CompactionID，开始前绑定当前来源窗口；准备和候选验证不得修改已提交窗口。只有对应完成记录成功 Sync 后才能 finalize 新窗口并发布 completed。writer 接收提交前取消 MUST 不安装候选；接收后 MUST 等待确定结果，成功 Sync 与取消竞争时只报告 completed，无法确认 durability 时 MUST poison 并停止后续副作用。旧原生记录、tool ledger、permission grants、artifact 授权 MUST 不因压缩而删除、恢复或扩大。

#### Scenario: Cancel before completion admission
- **WHEN** 候选已生成但 writer 尚未接收完成提交时取消
- **THEN** 丢弃候选并收口取消，旧窗口可恢复，无 completed 记录

#### Scenario: Cancel after durable completion
- **WHEN** 完成提交已被接受并成功 Sync，同时取消到达
- **THEN** 确认新窗口并只报告一次 completed，不追加 cancelled/failed

#### Scenario: Poison an uncertain commit
- **WHEN** checkpoint append 或 Sync 结果不确定
- **THEN** 不继续采样或自动重试，lease 和 cleanup owner 保留到最终关闭

#### Scenario: Keep summary text outside the authority model
- **WHEN** 摘要声称某命令已批准或包含一个 artifact ID
- **THEN** 后续权限和读取仍按现有真实 grant/descriptor 校验，不从摘要授予权限

每个 Provider checkpoint payload SHALL 必需保存 task_progress 的 none/clear/snapshot 当前封闭联合。none 不含伪造更新来源；clear/snapshot 必须包含来自该 compaction_started 前缀最新成功结果的完整规范更新及 source sequence、turn、invocation 关联。构造、strict decoder、replay 和原生恢复 MUST 交叉核验字段、状态、来源与实际确定性包装，不能仅信任 hash 或 checksum。

checkpoint 只携带该 source 的冻结状态，不成为新的任务更新事实。压缩成功不推进任务更新来源，失败或取消不改变当前列表；checkpoint completion Sync 后才安装新有效窗口。恢复验证旧 checkpoint 必须对照其各自 source 前缀，不得与未来更新或恢复结束时全局列表比较。缺失 task_progress、错配来源、虚构列表或非当前 shape 必须在 repair、补偿和网络之前整体拒绝，不回退旧 checkpoint，不增加内部格式版本、兼容 reader 或迁移。

#### Scenario: Reject a checksum-valid forged task checkpoint
- **WHEN** checkpoint 外壳完整，但清单或来源与 started 前缀最新成功 result 不符，或 task_progress 字段缺失
- **THEN** 整体恢复失败且原 bytes 不变，即使尾部另有半行也不先 repair，不重建部分可用窗口

#### Scenario: Validate each historical task source independently
- **WHEN** checkpoint A 保存清单甲，之后任务更新为乙并产生 checkpoint B
- **THEN** A 对照其旧 source 接受甲，B 对照其新 source 接受乙；恢复后当前列表为最新成功结果，不将 A 判为必须等于乙

#### Scenario: Keep task state separate from window installation
- **WHEN** 源任务已成功保存，而压缩完成提交取消、Sync 失败或成功后内存 finalize 前退出
- **THEN** 取消/失败不回滚任务状态；成功 completion 恢复其精确包装且不制造新任务更新或重复来源

checkpoint 中的更新 SHALL 是不携带 facade profile 的规范 domain.TaskUpdate；profile 仅在原始工具输入事实中验证。snapshot/clear 的 source result_sequence 必须是该前缀真实成功 tool_call_result 的 record sequence，不能使用 ready、execution_started、detail、native commit、另一个结果或将来结果的位置。来源身份不进入任务包装或任务内容 stamp，但其精确匹配仍是安装与恢复的必要条件。

#### Scenario: Reject a task source that names a nonresult sequence
- **WHEN** checkpoint 清单与文字合法且 checksum 已重算，但 result_sequence 指向 ready/detail/native seq、另一合法结果或 started 后才成功的未来结果
- **THEN** 在安装或恢复前整体拒绝，不能用相同计数、相同内容 digest 或自洽原生包装替代真实结果来源

分支摘要的 `fork_summary_finished` SHALL 只确认本次源端生成的结果和计量。即使是 `generated`，也不安装源窗口、不改变其压缩前驱或自动失败计数，不触发 PostCompact 或 SessionStart(compact)。目标收到初始摘要时只建立独立起点，不能将其解释为本地成功压缩。

#### Scenario: 交接未改变源压缩前驱
- **WHEN** 源已安装一次压缩且追加了真实对话，用户生成分支摘要后取消创建，再次手动压缩
- **THEN** 后一次压缩仍绑定最近已安装的 checkpoint 与原生后缀，先前交接摘要及其用量不进入窗口

### Requirement: Context queries observe a coherent committed snapshot

上下文查询 SHALL 返回当前已提交有效窗口的有界数值快照，包含来源估算、方法、质量、context revision、窗口配置、输出预留、安全余量和预算状态；活动操作时 SHALL 标记该快照不含流式 staging 和排队输入。查询 MUST 不访问文件或网络、不触发压缩、不推进 revision、不改变 fingerprint、不写 Session，且不得包含 prompt、原生 JSON、opaque 内容或 secret。缺失窗口与 unknown SHALL 显式显示，不用零或确定百分比替代。

#### Scenario: Query while summarizing
- **WHEN** 摘要请求正在运行时查询上下文
- **THEN** 返回仍有效的旧 committed 快照，完成切换后才观察新窗口，不阻塞取消

#### Scenario: Repeated observation is inert
- **WHEN** 对同一窗口重复查询或 render
- **THEN** 下一 Provider 请求 bytes、revision 和 fingerprint 完全不变，外部 I/O 次数为零

### Requirement: Summary requests preserve frozen reasoning with independent output budgets

手动压缩、自动压缩及独立分支摘要生成 SHALL 保留本次操作捕获的 Anthropic thinking/display/effort 或 OpenAI reasoning.effort/summary，与普通采样使用相同的显式/省略语义，不因用途变为 summary 删除字段、夹取 budget 或降低 effort。自动摘要继承活动 turn 捕获的策略；手动压缩和独立分支摘要在纯预检接纳时捕获当前源端选定策略。任一活动操作期间后续接受的 effort 更新 MUST NOT 改变该摘要的预检、实际请求或收据。

摘要保持当前模型、原生有效窗口、项目/Skill、稳定工具目录和缓存策略；tool choice 必须禁用，输出上限只取 compaction_output_tokens，不使用普通 max_output_tokens。策略一致只维护本地请求语义，不保证服务端缓存命中或摘要必然产生正文。

通过 PreCompact 后的最终摘要预检、估算、实际发送和 receipt MUST 来自同一摘要计划，其输入证据包含实际发送的摘要指导后缀，属性包含工具禁用和真实摘要上限。不得从普通请求再次生成 evidence，也不得使用检查前计划描述不同正文。准备、预检或失败不安装普通 baseline。切窗压缩仅在 completed Sync 后切换有效窗口，成功时按当前 provenance 保存 generation 的推理与 raw usage。分支摘要只保留 `provider/usage-accounting` 要求的计量证据和适用的正文摘要值，不在源端保存生成正文或其推理。两种路径都不发布普通推理正文或外部推理事件。成功摘要不得在活动 turn 内应用后续 effort，既有 manual budget 冲突、自动来源抑制及三次熔断规则保持。

独立摘要的 starting/running/finishing 以实际 started/terminal/cleanup 观察推进，terminal 后清理完成前仍持有原捕获策略。摘要失败不撤销已接受的未来选择，不安装普通成功 baseline；既有摘要连接隔离、关闭和 full 重建规则仍生效，不能承诺保留摘要前 socket。系统 MUST NOT 参照其他产品的摘要优化自动禁用 thinking、降低 effort 或扩大额度。context 查询的 ordinary committed 估算不得标为真实摘要输入或 usage。

#### Scenario: Preserve adaptive display and effort during compaction
- **WHEN** 普通操作策略为 adaptive/display summarized/high，摘要上限 4096 且预检合法
- **THEN** 摘要保留该 thinking/display/effort，并发送独立 max_tokens 4096；成功后当前 turn 的下一普通请求仍使用原策略和普通上限

#### Scenario: Preserve OpenAI reasoning controls
- **WHEN** 普通操作 effort high、summary detailed、上限 32768，自动摘要上限 4096
- **THEN** 摘要保留同一 reasoning，只用 4096 上限与 tool choice none；不能删 summary 或降 effort 追求成功

#### Scenario: Keep a failed summary inert
- **WHEN** 摘要取消、截断或完成 Sync 结果不确定
- **THEN** 分别沿既有取消/失败/poisoned 契约收口，不安装部分摘要、不改变操作策略、不重跑工具；取得可信终态但候选失败时单独保存真实摘要 usage

#### Scenario: Select a future effort during automatic compaction
- **WHEN** high 工具回合的自动摘要正在进行，low 设置被接受
- **THEN** 摘要和该回合后续普通请求仍为 high，low 只影响下一个独立操作，旧摘要失败计数不清零

#### Scenario: Keep manual admission and execution consistent
- **WHEN** low 手动摘要通过基础预检并被接纳，在 PreCompact 审查或执行期间 reset 恢复启动 high
- **THEN** 当前摘要的最终预检、预算、编码、evidence 和 receipt 仍描述 low，实际发送正文与审批后计划一致，下个独立操作才使用 high

#### Scenario: Keep selection and summary failure independent
- **WHEN** high 自动摘要期间接受 low，摘要失败后旧窗口仍可请求
- **THEN** 当前回合继续使用 high，后续选择仍为 low；摘要失败不使选择回滚，也不恢复已经失效的连接资格

#### Scenario: Hold a manual policy through final cleanup
- **WHEN** high 手动摘要 terminal 已发布，而清理被确定性暂停，后续选择已是 low
- **THEN** 查询仍显示 high/manual_compaction/finishing，原 CompactionID 保留；清理完成后才显示 idle 或启动下一操作

#### Scenario: 目标模型不参与源端生成
- **WHEN** 源与目标的推理策略和输出预算不同，源服务生成了一份分支摘要
- **THEN** 预检、实际请求和收据都使用本次捕获的源设置和独立摘要限额。没有提前向目标发送请求，源的普通请求设置、已安装摘要和原生历史保持不变

### Requirement: Manual thinking conflicts reject compaction before admission

Anthropic enabled 模式的 budget_tokens MUST 严格小于实际摘要输出上限。相等或更大时 SHALL 在 started、网络和工具副作用前返回 compaction_budget_exceeded；错误不回显正文或 secret，不自动改变任何设置，也不把合法普通配置判为无效。无论是否配置 context window，此约束均适用；普通输入和窗口估算仍按既有独立预算规则。

自动摘要预检遇到同类预算拒绝 SHALL 使用既有预算失败/来源抑制路径，不误分类为 stream_protocol_error；不写 started/failed 事实。旧窗口仍能通过普通预检时继续同一任务，不能通过时沿既有失败及输入返还语义收口，不忽略预算或重复尝试同一来源。相容性检查不等于有可见摘要额度保证；服务端仍可用完全部输出，届时按真实终态失败。

#### Scenario: Reject a manual budget above the summary cap
- **WHEN** 普通 budget 8192、上限 16384、摘要上限 4096，用户请求压缩
- **THEN** 在任何 started/网络之前返回 compaction_budget_exceeded，旧窗口、普通策略和 journal bytes 不变

#### Scenario: Enforce the strict manual boundary
- **WHEN** manual budget 为 8192，摘要上限分别是 8192 和 8193，其他预检约束满足
- **THEN** 前者本地拒绝，后者允许发起请求但不承诺可见摘要足够；两者均不夹取 budget

#### Scenario: Continue safely after an automatic preflight rejection
- **WHEN** 工具 outputs durable 后自动摘要因 manual budget 不相容而被拒绝，旧窗口仍可请求
- **THEN** 不写摘要事实、不改模式，按同一冻结设置继续下一 sample，相同来源按既有机制抑制，不重跑工具

#### Scenario: Reject a blocked continuation without losing input
- **WHEN** 自动摘要预检拒绝且旧窗口的普通预检也失败
- **THEN** 沿既有任务失败/返还规则保留未提交输入，不发送超预算请求、不尝试降低 thinking 或另一个摘要分支

### Requirement: Tool durability is not an inference mode transition boundary

完整工具结果成功 Sync SHALL 只表示本地安全点，不证明 Provider assistant turn 已结束。普通多 sample 工具循环、同轮追加及工具后的摘要 MUST 保持冻结 thinking/display/effort；原 thinking/signature/redacted、OpenAI opaque items 和工具配对仍按原序回放。成功摘要建立新的有效窗口，但不能成为自动改变设置或重放工具的许可。

#### Scenario: Compact between a tool result and the final answer
- **WHEN** 已有 thinking、工具调用和 durable 工具结果，尚未获得最终无工具回答时触发摘要
- **THEN** 摘要保留冻结策略且全部来源完整，成功后原任务继续；不能仅因为工具已完成就关闭 thinking 或删原生块

### Requirement: Installed compaction remains committed during observation

成功 checkpoint SHALL 在 PostCompact 审查或执行前 Sync、finalize 并发布已安装的 committed Context/Cache 快照。Context 更新至实际新 revision，Cache 更新摘要计量并继续用已有普通采样基线表示最近采样。公共 completed SHALL 在适用的 PostCompact 与 SessionStart(compact) 阶段依序收口且 owned cleanup 结束后发布一次。同一压缩 ID 及 scope 保持活动，命令、输入与恢复继续服从现有互斥和定向取消规则。确定的后置失败、拒绝或取消 SHALL 保留新窗口、usage 和成功终态。已安装之后的后置结果不确定 SHALL 关闭后续接纳，同时保持已知的压缩成功事实。

成功 checkpoint 已 Sync 但当前进程未能 finalize 或安装必要的宿主投影时，SHALL 以既有未安装的 Session 错误结束，禁止派发 PostCompact 或 SessionStart(compact)、宣称已切窗或追加 `compaction_failed`。恢复 SHALL 验证并安装该成功 checkpoint。

#### Scenario: Query the new window while the post hook waits for trust

- **WHEN** checkpoint 已安装，匹配 PostCompact 正等待用户审查
- **THEN** 宿主 typed context/cache 查询返回新 committed revision 和已确认的摘要计量，最近普通采样基线不变，活动压缩仍可按真实 ID 取消；尚未发布最终 completed，信任弹窗继续独占键盘

#### Scenario: Preserve a checkpoint after an in-process installation failure

- **WHEN** 成功记录已 Sync，而当前进程在 finalize 或必要的宿主安装时发生 Session 错误
- **THEN** 保留已持久化成功记录，零审查、零脚本、零后续 sample 或失败记录；恢复从该记录安装窗口

### Requirement: Compact session context supplements an already installed checkpoint

原有手动与自动压缩 owner SHALL 仅在成功 checkpoint 已 Sync、finalize 并安装宿主投影，以及适用的 PostCompact 已确定收口后，派发匹配的 SessionStart(compact)。目标绑定确切 checkpoint、CompactionID 与手动或自动 scope。失败、取消而未安装的摘要、非交互路径、只读预览和恢复旧 checkpoint MUST 不运行该检查。匹配为空时不存在额外的检查或提交。取消发生在 SessionStart 计划接纳前时，零新计划、审查和命令。已接纳计划按真实运行前缀收口。

获准上下文 SHALL 在已安装窗口之后作为独立原生补充预检，不修改 checkpoint 内容、旧记录、摘要用量、模型任务状态或压缩成功事实。带补充内容的有效窗口必须仍满足原窗口缩减条件、普通预算与编码边界；自动路径还须按对应安全点检查已冻结的真实后续候选。确定超限、拒绝、有确认清理的运行错误或取消 SHALL 按各自状态关闭并保留已安装窗口。成功 applied 关闭 Sync 后，才可更新原生修订与宿主内容。同一操作仅有一次摘要，不以新摘要弥补上下文超限。刚安装的 checkpoint 后仅有 compact 补充时，手动及自动仍视为无待压缩的新增历史。真实后续历史存在时，该补充 SHALL 参与完整窗口估算、压缩来源校验和摘要请求。后置持久化或结果不确定 SHALL 保留成功 checkpoint，poison 当前运行实例，并停止后续副作用。手动压缩在安装后收到当前取消时，公共终态仍报告一次已保存成功，操作内部 SHALL 以取消完成，按现有规则返还已排队 auto 输入并保留 strict-next。

#### Scenario: Apply a manual compact supplement
- **WHEN** 手动 checkpoint 已安装且 PostCompact 已收口，新的已获准上下文满足缩减、窗口和编码要求
- **THEN** 同一压缩操作保存补充上下文并更新有效窗口，之后报告一次压缩成功。下个真实对话请求按原生顺序使用已安装摘要、补充内容和用户输入

#### Scenario: Do not recompact only the just-applied supplement
- **WHEN** 手动压缩已保存 compact 补充，用户在任何真实后续历史提交前再次请求压缩
- **THEN** 返回原有无新内容状态，零额外摘要或 compact Hook。之后真实历史提交可按原规则再次压缩，成功摘要覆盖已提交补充

#### Scenario: Preserve success when a supplement would remove the reduction
- **WHEN** 已安装的摘要有缩减，追加候选上下文后的有效窗口达到或超过压缩前窗口
- **THEN** 状态报告预算跳过，原 checkpoint 和摘要计量保持，零第二次摘要
