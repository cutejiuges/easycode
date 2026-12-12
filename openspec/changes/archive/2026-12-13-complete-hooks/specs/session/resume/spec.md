## MODIFIED Requirements

### Requirement: Interrupted and failed turns cannot become fabricated history

resume SHALL 只把 durable 且经语义校验的原生事实恢复为 Provider 历史，包括 `provider_native_commit` 的 async_hook_context 及已应用 SessionStart 关闭中的原生增量。仅含 `turn_started`、`turn_failed`、未完成 batch 或部分流式文本的 turn MUST NOT 被补全为成功提交；当前文本切片不要求重放失败 turn 的完整 transcript。尾部修复结果 SHALL 可诊断地报告，但不得把修复内容或原生 payload 输出到 TUI 错误中。

若当前回合的最后业务状态为已提交的 `turn_started`、含真实 initial 输入的批次、已闭合工具组后的异步上下文或 steering 批次、或无 calls sample 与异步上下文的完整续轮批次，且没有 terminal，即使其后已有独立运行记录，应用 SHALL 在完成全量 load/repair、配置兼容检查和事务式 Provider 恢复之后、向 TUI 暴露可用 Session 或接受新 turn 之前，使用原 turn identity durable 追加唯一的 required `turn_failed`，其机器可读 code 为 `session_interrupted`。该补偿记录只收口 lifecycle，不得加入 native history、重放旧输入或调用 Provider；append/Sync 失败 MUST 使 resume 失败并阻止后续副作用。配置不匹配或其他恢复校验失败时不得写入该补偿记录。

#### Scenario: Resume after a cancelled turn

- **WHEN** 最后一个 turn 在任何用户输入或 sample native commit 前被取消或失败
- **THEN** 恢复后的 native history 与该 turn 开始前相同
- **THEN** 下一次请求不包含失败 turn 的用户输入或部分 assistant 文本

#### Scenario: Resume after repairing a tail

- **WHEN** loader 修复了最后一个未完成 batch
- **THEN** 应用只恢复此前 committed records，并以安全摘要报告 Session 已修复

#### Scenario: Close a committed interrupted turn before reuse

- **WHEN** 合法 journal 的最后状态是只有 `turn_started` 的 interrupted tail
- **THEN** 应用恢复此前 committed native history并在网络请求前 durable 追加 `turn_failed(code=session_interrupted)`
- **THEN** 新 turn 只能在该失败边界 Sync 成功后开始，旧用户输入不会被自动重发

#### Scenario: Fail while closing an interrupted turn

- **WHEN** interrupted-tail 补偿记录无法 append 或 Sync
- **THEN** resume 返回安全英文 session 错误且不进入可交互状态、不调用 Provider

恢复 SHALL 保留失败 turn 中已 durable 的用户输入和成功 sample，并以真实 turn 归属投影。内存 queued/claimed、草稿和返还托盘不属于恢复事实，不自动重放；input-only tail 在新输入前按原 turn identity 追加唯一 session_interrupted 失败终态。

#### Scenario: Resume committed steering without issuing a request
- **WHEN** steering 输入 Sync 后进程退出且没有下一 sample
- **THEN** 恢复保留用户文本，本地收口旧 turn，零 Provider/工具调用；用户之后提交的新任务携带完整原生历史

### Requirement: Resume locally reconciles an unfinished Tool Loop from durable ledger facts

在取得并持续持有目标 thread exclusive lease、完成当前 Loader/ReplayPlanner、Provider 配置兼容检查和事务式 native history 恢复后，resume SHALL 检查活动 tool turn 的完整有序 call group，并在向宿主暴露可用 Session 或接受新输入前完成确定性本地 reconciliation。

- Patch ready但没有approval fact的invocation SHALL按call index使用原identity追加`cancelled/session_interrupted_before_approval` result。PermissionRequest 的运行结论即使已保存也不得充当缺失的审批决定。
- approval allow已durable但execution未started的Patch SHALL追加`cancelled/session_interrupted_before_execution` result；不得恢复grant或复用批准。该规则同样适用于 decision_source=hook，恢复时不得重建审批委托。
- ready但未started的自动允许Read/Glob/Grep/ReadArtifact SHALL追加`cancelled/session_interrupted_before_execution` result。
- result已durable但对应tool-output native entry尚未durable时，系统 SHALL从保存的preview bytes和wire kind重建完整有序output commit，不得重读、重新搜索或修改文件。
- execution started但result缺失时，系统 MUST按call index追加`outcome_uncertain` result，禁止自动重试；Patch不得根据当前文件内容猜测执行结果。
- tool-output entry已durable时，系统 MUST NOT重复追加output。
- 所有缺失output补齐后，系统 MUST以且仅以一个`turn_failed`关闭旧turn。
- 最终sample已durable完成时，resume不得重新执行、重新询问、追加output或重发sample。

reconciliation MUST保持原call index、capability、Provider call identity、wire kind和已durable candidate fingerprint，只允许纯内存Provider output编码和Session append/Sync；MUST NOT调用任一tool executor、候选准备器或approval presenter，MUST NOT访问Patch目标、恢复进程内session grant、发起Provider请求或自动继续下一sample。每次append/Sync失败 MUST使resume失败并阻止新turn副作用。旧开发schema、未知record/canary或混合revision journal MUST在reconciliation、repair和Provider恢复前fail closed，不得选择兼容reader。

上述常规 ready/approval/started 矩阵 SHALL 在没有未收口 Hook 子状态时适用。有未闭合的同步 PreToolUse plan 时 MUST 先消费已验证的冻结计划，且不读取当前 hooks.json、不重新选择 matcher、不请求信任、不调用 Hook runner：plan 尚未开始或仅完成成功前缀时，追加 gate cancelled 与原工具 cancelled/session_interrupted_before_hook；Hook started 无 finished 时，以同 batch 追加 recovery finished(outcome_uncertain, exit unknown, cleanup_confirmed=false)、gate outcome_uncertain 与原工具 cancelled/hook_outcome_uncertain。系统 MUST NOT 将 Hook 不确定冒充目标工具已执行或宣称旧进程已清理。

gate continue 后的未审批/allow 未 tool-started 状态 SHALL 沿用本条常规取消；gate 阻断和 result 已 durable 时直接复用 result；tool started 无 result 则仍按目标工具 outcome_uncertain 补偿。所有缺失 outputs 只由 frozen results、满足执行准入与确定结果约束的已保存 Pre 段和已收口同步 Post 的冻结反馈编码，结束旧 turn 后不自动采样。reconciliation 再次中断不得重复已 durable 的 Hook completion、gate、result、outputs 或 terminal。

旧 turn reconciliation SHALL 在为该实例安装当前 Hook 来源之前完成，并始终持有原连续 lease；当前配置只服务未来调用。已删除或损坏配置不得改变历史补偿或恢复 bytes；旧事实不建立当前 trust。完成补偿后新 turn 重新接受当前配置和信任检查。与同一 reconciled history 的不中断路径比较时，双 Provider canonical request、native item 顺序、opaque bytes、context footprint 与 cache fingerprints MUST 相同；旧门禁恢复的配置 loader、信任、进程、工具与 Provider 网络调用次数均为零。


已规划同步 Post 的恢复 SHALL 区分真实结果与检查状态：原工具未 started/result 时按既有状态补偿并收口 skipped；tool started 无 result 时仍为原工具 outcome_uncertain，零 Post；成功 result 且有对应分支、无 Post started 时保留成功并收口 Post interrupted；Post started 无 finished 时追加 recovery-origin uncertain finished 和对应 Post terminal，不声称旧进程 cleanup 已确认。已 durable 的前缀反馈保持不变，未开始项不执行。部分 finished 后下一项尚未 started 时只追加 cancelled/session_interrupted_before_post_hook terminal，processed/unstarted_from 等于已有 finished 数量，不能生成 uncertain finished；下一项确实 started 未 finished 时，才为该项追加 recovery-origin uncertain finished 并与 uncertain terminal 同批，剩余后缀不伪造执行。已收口 skipped 后缀完全复用其原因和已冻结 suffix_feedback，不重新判断输入或预算。恢复新建的 terminal 明确 origin=recovery、suffix_feedback 为空；只组合已经 durable 的前缀/后缀模型 bytes，不为未开始项补发提示。完整 Post terminal 而 native outputs 缺失时只用真实结果、适用的 Pre 段与冻结 Post 反馈编码；outputs 已存在时只关闭旧 turn。所有状态均不读当前配置/脚本/artifact，不重建信任，不查询旧 PID，不重跑工具/Hook、不自动采样。第二次恢复不得重复任何已保存事实。

上述 Post 本地恢复 SHALL 同样适用于执行尝试准入后原 error/conflict 已 durable、选择 PostToolUseFailure 的调用，保留原错误与 failure 选择且不执行任何脚本。恢复必须先按同调用的准入/原结果验证 success/failure/none；当前 context、配置、预算和恢复模式不得改变选择。tool_execution_started 只代表执行尝试准入，准入后确定的启动失败仍选 failure；准入前准备错误、原结果 denied/cancelled/outcome_uncertain 为 none。none 不表示原工具没执行。确定失败且存在失败分支、无 Hook started 时只补 recovery cancelled/session_interrupted_before_post_hook terminal；已有 finished 前缀保持原 bytes；只有 Hook started 无 finished 的项补 recovery uncertain，和 terminal 同批。未选中分支没有运行补偿或反馈。

恢复生成 terminal 的 suffix_feedback MUST 为空；既有 terminal 的冻结前缀/后缀完全复用。所有 current 结构验证、双 Provider 事务式恢复和本地 reconciliation 始终持有连续 lease，早于当前来源 Load 与新输入。再次恢复不得重复 result、finished、terminal、outputs 或计费；canonical request/native order/opaque bytes/footprint/cache fingerprint 须等价于同一已补偿历史的不中断路径。

恢复时 route=none SHALL 保持零 Hook started/finished/反馈，并按已验证原事实补适用终态；工具尝试准入但 result 缺失时先沿既有规则补原 outcome_uncertain，再按 none 收口。success/failure 的对应事件未配置时 SHALL 保留该选择并补 recovery skipped/hook_event_unmatched，processed/unstarted_from=0、反馈为空，不要求不存在的分支有后缀。已经 durable 的实时取消 terminal 只复用，不用恢复原因替换：原 error 后当前取消形成的 failure/cancelled 不得重分类成 none。

#### Scenario: Close a patch before approval
- **WHEN** journal在Patch ready durable后、approval fact前结束
- **THEN** resume持久化`session_interrupted_before_approval`结果与matching output并关闭旧turn
- **THEN** approval presenter、候选准备器、Patch executor和Provider stream调用次数均为零

#### Scenario: Locally cancel an ordered ready group
- **WHEN** journal在含Glob、Grep、Read与Patch的ready batch后结束且没有任何started或approval
- **THEN** resume按原call index持久化只读调用的`session_interrupted_before_execution`与Patch的`session_interrupted_before_approval`结果及matching outputs
- **THEN** 所有executor、approval presenter与Provider stream调用次数均为零

#### Scenario: Locally cancel a ready Read
- **WHEN** journal在单个Read ready后结束且没有execution-start
- **THEN** resume使用原identity持久化`session_interrupted_before_execution` result与matching output，且Read executor调用次数为零

#### Scenario: Close an approved patch before execution
- **WHEN** journal包含matching allow fact但没有execution-started
- **THEN** resume持久化`session_interrupted_before_execution`结果且不恢复session grant或修改目标文件

#### Scenario: Fail closed on an uncertain patch
- **WHEN** Patch execution-started已durable但result缺失
- **THEN** resume追加`outcome_uncertain`结果与matching output，不读取目标或自动重试
- **THEN** 旧turn以一个失败终态关闭

#### Scenario: Resume a durable denied result
- **WHEN** deny decision与denied result均已durable但tool-output commit缺失
- **THEN** resume复用冻结preview和原wire kind生成逐字节相同的output
- **THEN** 不重新显示approval也不访问workspace

#### Scenario: Resume durable ordered results
- **WHEN** 异构调用组的全部result facts已按call index durable但tool-output native commit缺失
- **THEN** resume复用逐字节相同的有序模型previews提交output且所有executor调用次数不增加
- **THEN** resume追加一个`turn_failed`且不发起Provider请求

#### Scenario: Resume durable parallel results
- **WHEN** 一个并行只读组的全部result facts已按call index durable但tool-output native commit缺失
- **THEN** resume复用逐字节相同的有序模型previews提交output且所有executor调用次数不增加
- **THEN** resume追加一个`turn_failed`且不发起Provider请求

#### Scenario: Resume a durable Read result
- **WHEN** Read result已durable但tool-output native commit缺失
- **THEN** resume复用逐字节相同的preview提交output，且Read executor调用次数不增加

#### Scenario: Fail closed on uncertain searches
- **WHEN** Glob与Grep的execution-start已durable但results缺失
- **THEN** resume不调用搜索，按call index durable记录`outcome_uncertain`补偿并停止自动推进该turn

#### Scenario: Fail closed on an uncertain Read
- **WHEN** Read execution-start已durable但result缺失
- **THEN** resume不调用Read，durable记录`outcome_uncertain`并停止自动推进该turn

#### Scenario: Do not duplicate a durable output commit
- **WHEN** calls、approval、results和tool-output entry均完整durable但尚无terminal
- **THEN** resume只追加一个`turn_failed`，不重复output且不启动下一sample

#### Scenario: Reject a superseded development journal
- **WHEN** resume目标使用本变更前的Tool/approval/native payload shape或optional record envelope
- **THEN** 系统在 repair、append、executor、Provider 网络请求或 Catalog 发布前失败
- **THEN** journal bytes保持不变且不加载旧decoder

#### Scenario: Continue on the next user input
- **GIVEN** unfinished tool turn已完成本地补偿
- **WHEN** 用户提交下一次输入
- **THEN** Provider请求保持function/custom/tool-use call/output pairing和原生item顺序
- **THEN** canonical bytes与fingerprint等于从同一reconciled history不经重启构造的请求

#### Scenario: Preserve ownership during reconciliation
- **WHEN** 另一个进程竞争同一unfinished tool thread
- **THEN** 只有持有连续exclusive lease的进程可以reconcile，竞争者在读取后repair、Session append或任何外部副作用前以`session_busy`失败

#### Scenario: Do not repeat interrupted artifact reading
- **WHEN** ReadArtifact ready 或 started 后缺少 result
- **THEN** 恢复沿既有取消/不确定规则补偿，不访问文件或自动重新执行

#### Scenario: Reconcile a partly completed plan offline
- **WHEN** 计划有两项，第一项已 continue，第二项未 started
- **THEN** 不续跑第二项，追加 gate/tool cancelled 和原生配对，关闭旧 turn；所有外部执行调用次数为零

#### Scenario: Record uncertain hook recovery
- **WHEN** Hook started 已 durable 但 finished 缺失，且没有目标 tool started
- **THEN** 同批补偿 Hook 不确定、gate 不确定和目标工具 cancelled/hook_outcome_uncertain；不查询 PID、不读取 workspace 或配置

#### Scenario: Recover after configuration disappears
- **WHEN** Hook result 已 durable 而 native output 缺失，配置随后删除或损坏
- **THEN** 仅用冻结结果补齐原 call slot 的输出，canonical bytes/原生顺序/fingerprint 等于同一已补偿历史的不中断路径

#### Scenario: Repeat recovery after a second crash
- **WHEN** 第一次恢复已提交 Hook 补偿 batch 后再次退出
- **THEN** 第二次恢复复用已提交事实，不重复 finished/gate/result/output，旧 turn 最多一个失败 terminal

#### Scenario: Retain lease while a competing process attempts repair
- **WHEN** 持有者正在补偿 Hook，真实竞争进程请求同一 journal
- **THEN** 竞争者 session_busy，不能读取后 repair 或追加；持有者续写 seq 单调，失败路径 bytes 不变

#### Scenario: Recover after success but before the post check
- **WHEN** result=success 已 durable，Post plan 存在且包含成功分支，而无 Post started
- **THEN** 保留唯一 success，Post 记 interrupted 并补齐输出；原工具及 Hook 执行次数为零

#### Scenario: Recover an uncertain post run
- **WHEN** 成功 result 之后只有 Post started 而无 finished
- **THEN** 只补偿 Post uncertain，保留工具 success 及已完成反馈前缀，关闭旧 turn

#### Scenario: Recover frozen feedback without its source
- **WHEN** 结果、Post finished/completed 和反馈已 durable 而 output 缺失，配置/脚本随后消失
- **THEN** 离线生成相同配对 output、canonical bytes/原生顺序/fingerprint，不重算预算

#### Scenario: Preserve lease and idempotency during repeated recovery
- **WHEN** 真实竞争进程在 Post 补偿期间尝试打开/repair，且持有者补偿后再次崩溃
- **THEN** 竞争者 session_busy、失败 bytes 不变；二次恢复不重复 result/finished/completed/output/terminal，seq 单调

#### Scenario: Recover between post items without uncertainty
- **WHEN** 第 0 项 finished 已保存，第 1 项从未 started 而进程退出
- **THEN** 保留第 0 项及反馈，仅追加 cancelled/session_interrupted_before_post_hook terminal；第 1 项没有补偿 finished 或 cleanup 声明

#### Scenario: Recover a started next item separately from its suffix
- **WHEN** 第 0 项已 finished，第 1 项 started 未 finished，第 2 项尚未 started
- **THEN** 只为第 1 项补 recovery-origin uncertain finished，和 uncertain terminal 同批；第 2 项仍是未启动后缀

#### Scenario: Reuse a durable skipped suffix and closed budget
- **WHEN** skipped terminal 及最终预算已保存而 native outputs 缺失
- **THEN** 原因/前缀/反馈/释放余额不变，离线补输出不重复关闭调用或扣账

#### Scenario: Recover a definite failure before its diagnostic starts
- **WHEN** 原 error/conflict result 与双分支计划均已 durable，失败项未 started
- **THEN** 保留原错误，仅补失败分支 interrupted terminal 和配对 output；工具、Hook、信任和 Provider 网络调用次数为零

#### Scenario: Recover a started failure diagnostic
- **WHEN** 失败分支第 0 项 finished、第 1 项 started 未 finished、第 2 项未开始
- **THEN** 保留第 0 项反馈，只为第 1 项补 uncertain finished 并与 terminal 同批，第 2 项与成功分支无伪运行或新提示

#### Scenario: Recover without failure configuration or artifacts
- **WHEN** 失败反馈已 durable、native output 缺失，原配置/脚本/artifact 已删除
- **THEN** 只用冻结 bytes 补 output，恢复后 canonical request、原生顺序和 fingerprint 等价，不访问消失来源

#### Scenario: Keep a competing process outside failure reconciliation
- **WHEN** 恢复正在追加失败检查补偿，真实子进程竞争同一 journal 并尝试 repair
- **THEN** 竞争者 session_busy、失败路径 bytes 不变；持有者 seq 单调，崩溃释放后再次恢复不重复事实

#### Scenario: Preserve a live cancellation after a durable error
- **WHEN** 原工具准入与 error 已保存，当前取消又保存了 failure/cancelled terminal，之后恢复
- **THEN** 保留原错误、failure 选择和原 terminal/code，只补缺失 outputs；二次恢复不重复 terminal、output 或计费

#### Scenario: Recover an unmatched selected event
- **WHEN** 已准入 success 只有失败分支，或已准入 error/conflict 只有成功分支，而 terminal 缺失
- **THEN** 保留 success/failure 并补 recovery skipped/hook_event_unmatched，零计数/反馈且不要求伪后缀，不借用另一分支

#### Scenario: Do not infer a failed process from attempt admission
- **WHEN** tool_execution_started 已保存但原 result 缺失，进程是否启动或文件是否修改未知
- **THEN** 补原 outcome_uncertain，选择 none 并零诊断脚本，不推测原操作失败或未发生

#### Scenario: Select failure for a saved launch error offline
- **WHEN** 准入后进程尚未启动便形成确定 process_start_failed，原 error result 已保存且存在失败分支
- **THEN** 恢复仍选 failure，仅补检查中断终态和配对输出，不尝试启动原命令或诊断脚本

Task 的恢复 SHALL 作为无需审批的 exclusive 调用按原 call slot 补偿：ready 无 started 追加 cancelled/session_interrupted_before_execution；started 无 result 追加 outcome_uncertain；二者不应用候选，保留此前成功清单。已有成功 result 时从保存的完整规范更新恢复状态，即使该组 native outputs 尚未 durable 也不回退列表；缺失 outputs 仅用原冻结计数确认 preview 和原 call identity/wire 编码。失败结果不得携带 applied state，也不得借补偿把旧 candidate 标为成功。

恢复 MUST NOT 调用任务执行器、请求审批、运行工具 Hook、重渲染列表为新结果、按当前预算重算或自动继续模型。部分 Task results 按序保存后崩溃时，仅已成功部分推进状态，后续缺失 result 按普通取消/不确定路径补齐；再次崩溃不得重复 result、更新来源、outputs 或 terminal。完整错误和 checkpoint 来源校验仍早于 repair/补偿。

#### Scenario: Reconcile task readiness without applying it
- **WHEN** Task ready 已 durable 但没有 started，之前已有成功任务列表
- **THEN** 按原 invocation 补 before_execution 取消及 matching output，旧列表保持，任务执行器调用为零

#### Scenario: Reconcile an uncertain task conservatively
- **WHEN** Task started 已 durable 而 result 缺失
- **THEN** 补 outcome_uncertain 与 matching output，不推断候选已应用、不清空旧列表、不重新执行

#### Scenario: Recover success before native task outputs
- **WHEN** Task success result 已 Sync，而原生 outputs 或内存投影通知前退出
- **THEN** 完整列表及来源恢复恰好一次，原冻结确认 bytes 生成 matching output；下一请求 canonical bytes、原生顺序和 fingerprint 等于同一已补偿历史不中断路径

#### Scenario: Resume after only the first task replacement was saved
- **WHEN** 同一 sample 两个 Task ready 中仅第一个成功 result durable，第二个未开始或 started 无结果
- **THEN** 只安装第一个成功更新，第二个按真实状态补偿；二次恢复不重复应用第一项或执行第二项

### Requirement: Accepted in-chat resume commits ownership transfer once

系统 SHALL 为每次目标恢复提供唯一交接接收点，并拒绝重复接收。只有目标初始可见 transcript 的首个有界页面已取得并验证、目标控制实例就绪且候选会话生命周期仍有效时，才允许接受交接。空历史使用已验证的空页面。接管前已完成且尚未送模的反馈留在源实例内。交接撤销时若源仍健康，保留仍有效的待投内容，不重启已取消任务。交接确认后丢弃源待投内容。接管前不得把候选控制进度转发到源聊天，也不得向候选路由用户输入。初始投影或控制装配失败、控制实例提前结束或候选已取消时，应用 SHALL 按交接前失败清理目标，保留仍可用的源。

接收成功后，系统 MUST 在保持目标连续 lease 的同时，按 extension/lifecycle-hooks 退役源激活实例并完成其控制循环与资源关闭。SessionEnd 仅在原实例内准入并报告安全诊断，不写入源或目标 journal，不改变目录活动时间或排序。系统 MUST 确认源 writer 最终 Sync、描述符关闭和 lease 释放完成，之后才挂载仍健康的目标、展示其初始历史并启用输入。接收后 Esc 无取消、回退或退出行为，Ctrl+C 与外部退出信号进入宿主退出及清理流程。源关闭失败或超时，或目标在挂载前意外关闭，均 SHALL 以错误结束当前交互，并由各原 owner 收尾，获得最终完成信号后才报告退出。等待期间不得回到源或开放目标输入。启动入口的取消和退出规则保持原有语义。

#### Scenario: Retain the source if the candidate never becomes ready
- **WHEN** 目标已完成 journal 恢复，但首次 transcript 投影失败、目标控制提前结束或候选 context 已取消
- **THEN** 系统拒绝接管，完成候选清理后保留源聊天，候选控制进度及输入没有进入任一聊天

#### Scenario: Keep input disabled while the previous writer closes
- **WHEN** 交接已被接受，源 writer 的关闭暂未完成
- **THEN** 目标 lease 继续由宿主持有，源及目标均不接纳新输入
- **THEN** 源关闭与 lease 释放完成后，以目标原身份挂载一次，展示已验证的初始 transcript 并启用目标输入

#### Scenario: Keep cleanup ownership after the old writer exceeds its deadline
- **WHEN** 交接已被接受，确定性屏障将源 writer 的最终 Sync 阻塞至关闭时限之后
- **THEN** 原 owner 仍等待源 writer 的最终完成和 lease 释放。系统不启用目标输入，也不提前报告退出
- **THEN** 屏障解除后，宿主等待源与目标资源清理结束，再报告关闭超时

#### Scenario: Exit only through the host after handoff acceptance
- **WHEN** 交接被接受且正在关闭源，用户按 Esc，随后按 Ctrl+C 或发送外部退出信号
- **THEN** Esc 保持正在进行的交接，宿主退出信号启动有 owner 的退出流程。系统等待两侧清理完成，未回到源，也未启用目标输入

### Requirement: In-chat resume reconstructs target state from target facts

系统 SHALL 从目标的已验证 native history、checkpoint 和当前 journal 重建独立控制实例、可见 transcript、工具和 Hook 历史、任务清单以及 artifact 访问范围。连接设置、启动推理配置、项目指令和 Skill、Plugin 来源 SHALL 使用同一交互进程的冻结启动快照。Hook 声明使用交接时本进程最近一次成功加载的完整快照，沿用来源访问时的身份与内容校验。临时工具授权、Hook 信任或拒绝、审批委托、未交付的异步结果、Read 观察、运行中 effort 覆盖及瞬态缓存 continuation SHALL 按新实例初始化。接管前后的控制观察和 UI 结果 SHALL 绑定各自的实例身份。即使返回同一线程，新实例也须使用新的 `activation_id` 写入后续 `turn_started`，不得复用历史运行的消费资格。

在目标持久化事实、冻结设置、下次输入与该次 SessionStart 的确认结果及最终上下文字节相同的条件下，聊天内恢复和独立启动恢复 SHALL 生成等价的 canonical 请求、原生 item 顺序和缓存指纹。交接本身只使用已有 Session record/checkpoint 契约，无额外记录、版本或数据迁移。

#### Scenario: Continue the target's native history on either Provider
- **WHEN** 切换到已保存原生推理、工具调用配对与 checkpoint 的目标，随后提交首条新输入
- **THEN** 请求由目标的已验证原生历史与已提交的新输入及可选 SessionStart 上下文续写，canonical bytes、原生顺序和缓存指纹与相同条件下的独立恢复一致，新 records 追加到目标的下一 seq

#### Scenario: Switch back within the same process
- **WHEN** 用户为源会话临时授权工具和 Hook 并覆盖 effort，切换期间磁盘上的配置或声明发生变化，之后切回源
- **THEN** 新实例使用冻结的启动设置和最近一次成功加载的 Hook 声明，不因磁盘改变自动重载，恢复此前 durable 历史与任务状态，工具权限、Hook 信任及 effort 从各自的初始状态开始

## ADDED Requirements

### Requirement: Recovery closes independent hook runs without replaying feedback

恢复 SHALL 在连续 lease 下完整验证独立运行身份、目标、审批来源和实际送模的原生关联，按 session/jsonl-store 核对准入、结束、交付凭据和目标 `turn_started` 的 `activation_id`，保留手动压缩的真实准入实例。完成适用的尾部修复后，先按既有顺序收口禁止插入其他记录的开放计划和压缩紧邻链。到达合法位置后，只为缺少结束记录的 `hook_run_started` 追加一次对应的恢复来源 `hook_run_finished`，保留原准入身份，记录结果未知，不制造已确认清理、退出、审批或反馈。六种纯观察事件不参与恢复。未准入项不补运行事实。缺失普通审批或工具结果时仍按工具恢复规则结算。以最后实际提交序号续写，按业务前驱判断中断。原 turn 已结束时，独立尾行不产生第二个终态，也不影响其他 turn 应有的补偿。离线预览只验证，不追加记录。

只有已提交的异步原生增量、同步提示附件与工具结果中的合格反馈可以进入恢复历史。单独的运行摘要、长度或摘要值不构成交付义务。未交付的内存候选 SHALL 丢弃。完整异步交付只恢复一次，不重开续轮、不增加 usage、不重算已冻结预算。不得读取旧配置或命令、重建授权、唤醒模型、重跑 Hook 或工具。原有 Stop continued 的本地交付义务独立履行。损坏或 Sync 不确定沿用既有失败关闭规则。

#### Scenario: Reconcile a suspended run after a protected chain
- **WHEN** 异步 PreCompact 已准入，成功 checkpoint 已安装，进程在同步 PostCompact 或 SessionStart(compact) 的开放前缀内退出
- **THEN** 按各自证据先关闭开放前缀，不新建检查计划。再以原运行身份结算未知，保持 checkpoint 的序号及用量。再次恢复不重复补偿

#### Scenario: Recover a completed worker without a delivery
- **WHEN** 已结算的异步检查仅有长度和摘要，进程在交付批次完整保存前退出
- **THEN** 不推测或补发原文，已保存样本和配对输出按原事实恢复。重启不执行检查或自动采样

#### Scenario: Restore a committed extra sample boundary
- **WHEN** 无 calls sample、usage 与 async_hook_context 已同批 Sync，下一次普通采样前中断
- **THEN** 恢复两个原生增量和一份真实 usage，本地补唯一中断终态，再次恢复不重复提交或请求 Provider

#### Scenario: Separate a delegated verdict from an admitted tool
- **WHEN** 审批检查已结束但未保存审批决定，或 decision_source=hook 的 allow 已保存但缺少执行准入
- **THEN** 分别按审批前或执行前中断收口，零授予、零执行，不以历史结果批准新调用

#### Scenario: Retire only an activated source
- **WHEN** 聊天内恢复在交接接收前被取消，随后一次交接成功接受
- **THEN** 第一次不为切换派发 SessionEnd，未激活候选也不执行。第二次只由源实例在其资源关闭前按本次退役原因处理，目标不接收源实例的后台结果。退役观察结束后源 journal 字节和目录活动时间不变
