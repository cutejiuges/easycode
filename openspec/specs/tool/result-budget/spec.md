# tool/result-budget Specification

## Purpose
定义十项当前工具的模型预览、显式后置反馈累计预算及工具特定处理规则，使多调用、多 sample 与同轮追加中的资源使用有界、结果可解释，并保持审批、文件观察、原生配对和恢复字节一致。

## Requirements

### Requirement: Tool preview budgets have explicit units and deterministic allocation

系统 SHALL 计量最终模型 preview 的 UTF-8 bytes，包含行号、结果说明、省略提示和 artifact 引用。Read/Exec/ReadArtifact 单次上限为 256 KiB、Glob/Grep/MCP 为 64 KiB、Skill 为 128 KiB、Agent 为 32 KiB，每 sample 总上限 512 KiB、每 turn 总上限 2 MiB。Patch/Write 返回紧凑摘要且服从累计额度。task.progress 的成功 preview SHALL 仅为固定英文计数确认，最多 1 KiB，不回显任务正文、activeForm 或 explanation，沿同一每 call 1 KiB 安全预留及累计额度分配，不建立额外正文预算。计数不是 token window 或完整网络请求大小；实际序列化膨胀 MUST 仍经过 Provider 编译及既有请求检查。

分配 SHALL 按 call index 与已冻结结果计费，为当前 sample 后续 calls 和本 turn 剩余 64-call 上限位置各保留每项 1 KiB 安全结果空间；两者分别约束 sample/turn 剩余额度，不重复扣费。当前 allowance 为单次上限、sample 扣除后续预留的余额、turn 扣除后续预留的余额中的最小值。加减 MUST 检测溢出/下溢；并行完成时间不能改变分配。预算只处理新结果，同轮追加不重置，已 durable 结果不能重新裁剪。

#### Scenario: Bound parallel aggregate output
- **WHEN** 多个只读调用完成顺序不同且各自原始结果都接近单次上限
- **THEN** 相同输入与保存可用性得到同一预算结果，最终 sample previews 合计不超过 512 KiB且按原 call index 提交

#### Scenario: Count the entire preview
- **WHEN** 正文恰好占满 allowance 而还需加入 artifact 引用与省略提示
- **THEN** 正文让出提示空间，最终 bytes 不超限，不能只计正文

#### Scenario: Keep steering in the same budget
- **WHEN** 同 turn 安全点提交两条追加输入后继续工具 sample
- **THEN** 原工具累计使用量保留，不因输入或 UI 操作重新获得 2 MiB

#### Scenario: Count a task confirmation in the existing ledger
- **WHEN** 任务更新与其他工具在同一 sample/turn 生成结果
- **THEN** 固定英文确认计入原 sample 512 KiB、turn 2 MiB 和原 call index 分配，任务状态或 UI 折叠不会重新获得额度



Task 的最多 1 KiB SHALL 仅为该能力最终模型 preview 的单次 cap，不是完整规范 metadata 的大小，也不表示 sample/turn 的全局正文额度已经耗尽。额度查询、初始结果预算、reserve/freeze/finalize、恢复验证 SHALL 使用同一能力 cap 和安全结果预留口径；完整规范 TaskUpdate 仍单独受 64 KiB 及实际 record/native 编码上限限制，不按 1 KiB 裁剪 metadata。全局正文耗尽只由累计池和后续安全预留判断，MUST NOT 因当前 Task 局部 allowance 恰好等于 1 KiB 而提前终止仍有正文额度的 turn 或拒绝后续 Read。

#### Scenario: Do not mistake a small task cap for global exhaustion
- **WHEN** 健康预算中 Task 的局部 allowance 因单次 cap 为 1 KiB，而 sample/turn 累计池仍有充足正文，随后同组包含 Read
- **THEN** 任务成功确认完整计费且只推进一次调用，BodyExhausted 为 false，后续 Read 仍取得按其自身 cap 与原累计池分配的正文额度，不提前结束 turn

#### Scenario: Validate a frozen task budget with the same cap everywhere
- **WHEN** 相同成功或失败任务结果分别经过初始预算、reserve、freeze/finalize、持久化和离线恢复
- **THEN** 所有阶段认定同一 1 KiB preview cap、原 allowance/actual bytes 及唯一扣账事实；错误恢复 allowance 或以完整 metadata bytes 冒充 preview 用量必须拒绝

### Requirement: Budget finalization respects tool semantics

Read SHALL 优先返回原请求范围的既有有界结果；若该结果超过当前 allowance，返回安全 `result_budget_exceeded` 并提示缩小范围，不自动转存或事后默默缩短，完整观察不可用。ReadArtifact SHALL 在实际消费时按额度生成有进度的页，不能先推进游标后裁正文。Glob/Grep SHALL 使用稳定首尾与真实省略统计，并按策略保存本次采集结果。前台 Exec SHALL 按冻结额度生成双流头尾，保存是否需要依据最终额度判断。Patch/Write SHALL 保留实际终态/计数，不因预算改变已发生副作用或缩短审批候选。

交接时 SHALL 按原候选实际额度冻结完整固定回执和适用的输入改写说明，若不能完整表示则不开放交接。预检本身不扣账，禁止以缩写错误或丢弃改参说明来容纳回执。后续进程预览按同一已冻结的正文额度单独生成，仅供本地读取。

#### Scenario: Preserve Write evidence safety
- **WHEN** executor 完整读过文件但最终 Read 因当前预算拒绝
- **THEN** 模型得到有界错误，完整观察与该路径已有观察失效，后续 Write 不借用该次读取授权

#### Scenario: Save output made large by aggregate pressure
- **WHEN** Exec 输出小于 256 KiB 但超过本次冻结 allowance
- **THEN** 输出按私有策略保存且模型预览缩短，不提前以原单次上限判定 not_needed

Skill SHALL 完整返回经过展开及来源包装的主文档或资源全文；超出当前 allowance 时只返回有界 result_budget_exceeded，不裁剪指令、不报告加载成功、不自动保存 artifact 代替缺失正文。

#### Scenario: Reject a partial skill result
- **WHEN** Skill 完整 preview 小于单次上限但超过有序累计分配的 allowance
- **THEN** 返回配对预算错误，没有任何部分成功指令进入 Provider 历史

Task.progress SHALL 保留完整 typed 任务 metadata；它不是可截断模型 preview。成功确认必须能完整放入当前 allowance；完整 raw input、canonical snapshot、结果 metadata、Session record 与 Provider output 的实际编码分别须通过当前上限检查。确认额度不足或完整结果的实际编码超限时，必须生成匹配原调用的安全预算错误，保留旧任务状态，不裁剪任务文字、不省略条目、不改为部分成功，不通过 artifact 绕过限制。只有确定成功 durable 的完整任务结果才生效；恢复不重新裁剪确认或任务快照。

#### Scenario: Refuse an entire task update under budget pressure
- **WHEN** 当前 allowance 不足固定确认，或合法原始任务文字在完整 JSON 编码后超过实际 record/output 上限
- **THEN** 返回配对预算错误且当前清单不变，不截断 metadata 后保存成功，也不把预算错误当作新任务快照

#### Scenario: Restore the frozen task result
- **WHEN** 完整任务结果已 durable 且进程重启时当前预算参数或 UI 状态变化
- **THEN** 使用原任务更新和原确认 bytes 重建状态及原生 output，不重新分配、扣账或渲染成新的模型结果

#### Scenario: Keep the original allowance when handing off
- **WHEN** 前置检查改写命令且用户批准的候选剩余额度有限
- **THEN** 回执和实际改写说明须完整容纳。即使合计大于 4 KiB 也仅受已分配的模型额度限制，不由界面摘要上限裁剪。最终预览仍按原正文额度判定是否保存，不借用后续回合的额度

### Requirement: Exhaustion preserves accepted execution and pairing

turn 在安全结果预留外已无正文额度时 SHALL 停止新的 executor/approval admission。已 accepted 的调用 MUST 恰好执行一次并等待 cleanup，未 accepted 的 ready calls MUST 得到有界预算错误。全部当前调用结果与匹配 outputs 提交后 SHALL 以 `tool_result_budget_exceeded` 结束 turn，不再采样或领取 steering；sample 局部不足但 turn 尚有正文额度时允许下一 sample 请求更小范围。普通取消、拒绝和不确定结果必须保留原终态，不能被预算错误覆盖。

#### Scenario: Exhaust between exclusive calls
- **WHEN** 前序结果使 turn 正文额度耗尽而后序 Exec 尚未准入
- **THEN** 后序 Exec 不请求审批或启动进程，但产生匹配原 call 的预算错误 output，随后 turn durable 失败

#### Scenario: Exhaust after read admission
- **WHEN** 只读批次已 accepted 后前序结果耗尽正文额度
- **THEN** 所有已 accepted 的调用仍完成唯一执行/清理，各自得到有界真实终态或预算结果，不能遗留 owner 或悬空 call

### Requirement: Final results freeze budget and saving decisions before persistence

每个结果 SHALL 在 durable 前冻结实际 preview、分配额度、实际 bytes 与封闭处理原因，搜索与前台命令保存状态与引用同时冻结。保存失败 MUST 返回有界预览和明确 unavailable，不回退大正文。恢复 SHALL 仅使用已保存结果补齐原生 outputs，不按当前预算重算、不访问 workspace/artifact、不重复执行；补偿结果遵守安全结果上限。预算与 UI 状态不得污染 stable catalog。

后台命令的原调用 SHALL 仅扣交接回执实际 bytes 一次。回执没有保存引用，最终本地预览和真实保存判定只随独立结算冻结，禁止再扣 sample 或 turn 额度、改变已提交回执或加入后续模型历史。

#### Scenario: Restore after a policy or artifact change
- **WHEN** result 已 durable 而 outputs 未提交，此后 artifact 删除或当前内存预算参数变化
- **THEN** 恢复得到原 preview bytes、同一原生顺序及等价 canonical request/fingerprint，不读取对象

#### Scenario: Keep state out of stable prefixes
- **WHEN** 仅改变使用余额、页面位置、活动 ID 或保存配额
- **THEN** 静态 catalog canonical bytes 与 stable prefix fingerprint 不变

#### Scenario: Do not charge for a later local result
- **WHEN** 模型已收到回执且进程在另一轮生成大输出
- **THEN** 原额度记录、下一轮可用模型预算和原生输出均不受这次本地结算影响

### Requirement: User decisions are complete before acceptance and persistence

提问最终 preview SHALL 最多 128 KiB，并计入现有每 sample 512 KiB/每 turn 2 MiB 和后续安全结果预留。到达提问 slot 时确定 allowance；不足以表示最小合法结果时在发布问卷前返回有界预算错误。回答接收前必须纯内存验证完整 preview、必要 metadata、Session record 与 Provider output 的实际编码大小，不能仅计原始文字字节。

超限回答 MUST 被拒绝并允许宿主保留草稿修改，不写回答、不关闭请求、不截断选择/说明、不保存部分成功决定、不自动转存 artifact。合法回答接收后，既定 allowance 不得被其他结果抢占；同轮 steering 不重置预算。已 durable 回答恢复只复用原 bytes，不重新裁剪或渲染成新模型结果。

#### Scenario: Reject escaping expansion
- **WHEN** 回答原始文字小于 16 KiB 但 JSON 转义后的完整 preview 超过当前 allowance
- **THEN** 拒绝 admission，问卷和草稿仍可编辑，journal 与预算账本不变

#### Scenario: Exhaust before asking
- **WHEN** 前序结果已耗尽提问可用正文额度
- **THEN** 不发布问卷或等待用户，按原 call slot 生成预算错误并沿用既有耗尽收口规则

#### Scenario: Keep an accepted answer complete
- **WHEN** 完整回答已通过编码和预算检查并被接收，随后 turn 取消
- **THEN** owner 先取得完整冻结结果的确定 durable resolution，不把已接收选择缩短成成功片段

### Requirement: Post hook feedback shares the original deterministic output budget

冻结原结果、同步 PreToolUse 反馈及同步 PostToolUse 或 PostToolUseFailure 反馈 SHALL 合计受原能力单次上限、sample 512 KiB、turn 2 MiB 和后续每 call 1 KiB 安全预留约束，不设额外正文额度。任何一个上述同步计划包含显式 feedback=model 时，按 call index 在当前调用额度 A 内只预留一次 R=min(16 KiB,max(0,A-1 KiB))，否则 R=0。原结果最多使用 A-R，包含参数改写说明及来源，说明不占反馈额度。完整说明加安全结果空间放不下时按 extension/pre-tool-use-input-rewrite 在准备候选前失败。预留不扣账。model 模式即使返回空对象，也可能因预留缩短原预览，只省略空反馈段，不得事后重新扩展已保存预览。

每项 additionalContext 原文 SHALL 最多 4 KiB，每调用全部同步反馈段含来源、标签、包装和宿主安全提示合计不得超过 R，最多 16 KiB。接收必须验证完整包装和实际 Provider 编码上限；余额不足时拒绝整块，保存 hook_feedback_budget_exceeded，不截断指令、不修改已 durable 结果或扩大限额。在接收正文前 SHALL 为每个尚未解决的 model 项预留 512 bytes 宿主安全 code 槽和固定包装；候选接收必须保留后续项的槽。最大合法 provenance/封闭 code 编码须验证能放入单槽。若 R 不足对应组合的最小提示集合及包装，该组合 delivery 为 budget_unavailable，不接收正文或模型提示，只保存 typed 分类，检查仍可按计划运行。已有空间时失败用本项预留槽，成功空对象释放本项槽；已 durable 内容不得因后项失败被删除、裁剪或重排。无同步 model 声明时不预留反馈、不因反馈改变原输出 bytes。恢复 MUST 复用冻结正文与预算事实，不能重新裁剪、重新扣账或按当前配置分配。

调用预算 SHALL 具有 reserve、真实结果提交、按序反馈提交、close 四阶段。reserve 固定原调用额度、反馈预留及原结果 allowance，不退休调用。原结果与合格 Pre 段随同一 tool_call_result 成功 Sync 后分段计费，后置增量按后续 durable sequence 提交，每段只计一次。有同步 Post 计划时须待其 terminal 成功 Sync 才能 close，无同步 Post 时在原结果提交后连同 Pre 段直接结清。只有 close 释放剩余额度并将调用计数推进一次，未关闭前不得准入后序调用或下一 sample。重复分段提交或关闭必须拒绝。最终预算事实 SHALL 交叉核验原 A、R、base allowance=A-R、原结果 bytes、Pre bytes、Post bytes 及释放余额 R-Pre bytes-Post bytes，恢复不重新计费。

Pre 段 SHALL 仅在同步门禁通过、最终选择已确认、真实工具执行准入已 Sync 且原结果为确定 success、error 或 conflict 时冻结。Pre finished 仅保留获准内容的关联、长度及摘要，正文按声明顺序在 tool_call_result 的独立带来源段保存，配对输出中位于后置反馈前。每项标明检查时与最终参数是否相同，按 extension/pre-tool-use-input-rewrite 核验。标签属于反馈包装，最终选择确定前按两种标签中较大的编码预留，冻结时按实际完整编码计入 R 一次，不挪用原结果的改写说明额度。未准入、取消、不确定、预算拒绝及恢复补偿不得新建该段。后置 stdin 不含 Pre 正文或改写说明，原工具状态、实际输出及 artifact 不混入反馈。

成功/失败两个互斥后置分支 SHALL 共用同调用唯一 reserve/base/feedback/close 生命周期。每个可能分支分别按 Pre 与本分支的 model 项、提示槽及固定包装判断 delivery，不将互斥分支相加。在原结果尚未确定时，Pre 正文不能挤占可交付后置分支中最大的必要槽位。仅实际选中且存在的后置分支可使用扣除 Pre 后的余额，未选择分支不生成正文、宿主提示或扣账。route=none 或 success/failure 对应分支缺失时，后置反馈为空、processed/unstarted_from=0，唯一 terminal 仍只 close 一次并释放余额，不要求不存在的分支拥有未运行后缀。没有对应后置分支时，符合条件的 Pre 段独立按自身槽位和包装校验，不能因缺少 Post 删除该段。

原 error 保存后当前取消 SHALL 保留 failure 选择，沿已选分支的既有取消反馈规则收口，不借用另一分支提示槽；恢复新建终态不得制造后缀提示。预算不足或释放额度只影响 delivery/终态，不得参与 success/failure/none 选择。重复编排及恢复不能重新 reserve、提交同一段或 close。

只有未选中分支配置 model 时，执行前预留仍可能缩小原结果；系统 MUST NOT 在结果保存后重新扩展预览。每段的 event/plan/ordinal 与所选事件一致，实际反馈和释放余额可由固定事实验证。恢复不重新分配或计费。异步上下文只遵循 extension/async-hooks 的交付额度，不参加 A/R 预留，不修改原调用或其配对输出，也不得重新打开票据、计费或增加工具调用数。

#### Scenario: Reserve before a successful command fills its output
- **WHEN** Exec 命中同步 model 反馈计划且执行预览接近当前额度
- **THEN** 原结果预览使用扣除 R 后额度，完整反馈只能使用 R；两者合计不超过原单次及累计上限

#### Scenario: Refuse an entire escaping-expanded block
- **WHEN** 反馈原文合法但完整来源/JSON 包装或实际编码超过可用预算
- **THEN** 不保存部分正文，原成功结果不变，失败分类不回显正文

#### Scenario: Reuse frozen feedback after restart
- **WHEN** 结果及反馈已 durable、native outputs 缺失且当前预算/配置发生变化
- **THEN** 使用原 bytes 补齐输出，预览及反馈均不重算

#### Scenario: Empty model feedback cannot restore a shortened preview
- **WHEN** A 为 256 KiB、R 为 16 KiB、原预览需 250 KiB，而 model Hook 返回空对象
- **THEN** 原预览按 240 KiB 额度冻结，空反馈不增加正文；不能恢复旧 250 KiB 预览或宣称完整输出字节未变

#### Scenario: Count a call once across result and feedback
- **WHEN** 同一调用先保存真实结果，再保存多个反馈块并关闭
- **THEN** bytes 按分段累计但 sample/turn 调用计数只推进一次；重复提交或未关闭便开始后序调用被拒绝

#### Scenario: Preserve an earlier diagnostic when a later check fails
- **WHEN** 前序正文已 durable 且最后一项检查失败
- **THEN** 失败提示仅使用预留槽，不驱逐前序正文，最终合计不超 R；最小槽空间不足时从开始便不接受任何正文

#### Scenario: Reserve once for two alternative model branches
- **WHEN** 同一调用的同步成功和失败分支均配置 model，没有 Pre 反馈，实际工具执行失败
- **THEN** 仅预留一次 R、只按失败分支完整反馈扣账，另一个分支零扣账，call count 只推进一次

#### Scenario: Release a reservation belonging to an unselected branch
- **WHEN** 只有同步失败分支配置 model 而原工具执行成功
- **THEN** 原预览仍按已冻结 A-R 保存，未用 R 在唯一 terminal 释放，不运行失败脚本或重扩展预览

#### Scenario: Reject cross-branch feedback and duplicate closure
- **WHEN** 失败调用提交成功事件反馈，或两个分支尝试分别 close
- **THEN** 拒绝且不改变已确认预算、冻结结果或正文

#### Scenario: Close an unmatched or none selection once
- **WHEN** 没有同步 Pre 反馈，route=none 或所选事件没有配置，且另一分支的 model 已使预览按 A-R 冻结
- **THEN** 所有反馈为空，在唯一 terminal 释放 R 并只推进一次 call count，不重扩展结果或伪造后缀提示

#### Scenario: Keep selection independent of budget and cancellation
- **WHEN** 同一已准入 error result 分别在额度不足、当前取消或离线恢复路径收口
- **THEN** 选择均为 failure，实际反馈只按相应门禁和冻结事实计费，不二次预留/关闭或改用成功分支

#### Scenario: Reserve for a pre section and two mutually exclusive branches
- **WHEN** 同一调用的同步 Pre 和两个同步 Post 分支均配置 model，预留能容纳 Pre 加任一单独分支的必要槽位，但放不下三者之和
- **THEN** 仅预留一次 R。Pre 按序保留必要槽位，实际 success 只提交 Pre 与成功分支的完整反馈，失败分支零扣账

#### Scenario: Keep the admitted pre section on a missing branch
- **WHEN** 同步 Pre 产生合格正文，实际准入的工具返回确定 conflict，后置仅配置成功分支
- **THEN** Pre 段与原冲突结果一同冻结，后置 unmatched 且无正文，释放 R 减去 Pre 实际用量的余额，调用计数只推进一次

#### Scenario: Account for the complete pre feedback label
- **WHEN** Pre 反馈正文可以放入余额，但加上来源、检查时与最终参数是否相同的标签及包装后会挤占后续必要提示槽
- **THEN** 按 hook_feedback_budget_exceeded 拒收整块，不截断标签或正文，不削减后续提示槽，不改动原结果及其改写说明

#### Scenario: Separate a rewrite from the feedback budget
- **WHEN** 命令已改写并附有同步 Pre 上下文，完整改写说明及安全结果空间超过 A-R
- **THEN** 不挪用反馈预留，执行前返回 hook_rewrite_budget_exceeded 和未执行短说明，不冻结反馈正文

#### Scenario: Keep a closed ticket closed
- **WHEN** 仅有异步 model 声明，工具结果已结算后后台返回合格反馈
- **THEN** 原 R 为零，预览、配对 output、已结算用量与调用次数不变，后续送模独立核验上下文预算

### Requirement: A capability has one preview ceiling across result boundaries

每项当前工具的模型预览静态上限 SHALL 对初始化、在线分配、最终冻结和已保存结果校验一致。按 UTF-8 bytes 计，Read、ReadArtifact、Patch、Write、Exec 上限为 256 KiB，Glob、Grep、MCP 为 64 KiB，Skill、Question 为 128 KiB，Agent 为 32 KiB，Task 为 1 KiB。更小的动态额度和工具语义约束仍然有效。未知能力、超静态上限的冻结额度或超出额度的实际字节 MUST 被拒绝，不得使用通用额度掩盖冲突。

#### Scenario: Identical byte counts serve different purposes
- **WHEN** ReadArtifact 受单页读取限制，或工具还有执行捕获、保存和显示限制
- **THEN** 这些限制仍按各自的单位和语义生效，不替代该能力的模型预览上限，也不扩大允许读取或展示的内容

#### Scenario: A locally capped result leaves room for the next call
- **WHEN** Task 或搜索结果先达到本工具的上限，样本和回合仍有正文空间
- **THEN** 只按已确认的实际字节计费，后续 Read 依照其自身上限和剩余额度分配，不因前一个工具达到局部上限而判定全局耗尽

#### Scenario: A frozen allowance exceeds the capability ceiling
- **WHEN** Skill 结果正文很短，但冻结的基础额度超过 128 KiB，或所声明能力未知
- **THEN** 拒绝该结果，不接受通用上限内的越界元数据，不静默裁剪或重写

#### Scenario: A larger capture limit does not expand the approved command result
- **WHEN** Exec 已预留同步反馈空间，选中输入还需要完整改参说明
- **THEN** 候选及其审批指纹绑定扣除预留和说明后的实际正文额度。完整说明与正文合计不超过基础额度，捕获上限、未使用的反馈额度均不能扩大已冻结预览

#### Scenario: Share the budget with a long service result
- **WHEN** MCP 前有已冻结的调用，后面还有未执行调用，本次剩余分配低于 64 KiB
- **THEN** 按后续每次 1 KiB 预留后使用较小额度，实际预览、说明和引用都计费，仍受 sample 512 KiB 和 turn 2 MiB 约束

### Requirement: Live allocations and recovery use distinct budget evidence

在线工具组 SHALL 由本回合账本按原调用顺序给出可用额度。已有预留的调用只使用自身票据的基础额度，禁止重复分配、跨调用借用或因缺失账本退回静态值。回放 SHALL 使用已提交的实际字节核对累计约束及适用的计划，不修改已存额度、正文与反馈。恢复只为真正缺失的事实生成有界补偿，不取得新的在线额度。

#### Scenario: A live call lacks a valid allocation
- **WHEN** 在线组缺失本回合预算，或活动票据属于另一个调用，即使二者能力相同
- **THEN** 阻止依赖该额度的新执行、交互或结果写入，不以静态上限继续，也不消费其他调用的预留。若已有确定 started，保留该次执行及清理义务，不借预算故障回滚接纳

#### Scenario: Feedback and cancellation reuse the original allocation
- **WHEN** 已为同一调用预留反馈空间，或 Task 成功结果在 writer 接收前因取消改为取消结果
- **THEN** 复用原调用的额度，正文和各已确认反馈增量各计一次，未提交的候选不计费，未用预留不转成实际消耗

#### Scenario: Reopening a group with a committed result prefix
- **WHEN** 同组前几项结果已完整提交，记录使用较小的合法冻结额度或恢复补偿额度，后续调用缺少结果
- **THEN** 校验已保存额度及实际字节，保留正文、反馈和保存决定，按已记录事实重放累计使用量，只对缺失位置应用适用的恢复约束

#### Scenario: A synchronous feedback plan binds replay to the original reservation
- **WHEN** 已提交同步 Post 计划或存在适用的同步 Pre 预留，正文大小合法但冻结的基础额度与原序推导出的总额度减预留不一致
- **THEN** 拒绝冲突事实，不能改用普通单段记账。只有 Pre 预留时随结果结清，存在 Post 预案时要等终态，未选中的分支不计费

#### Scenario: Compensating a missing result preserves its planned base
- **WHEN** 中断时已保存 Post 计划但原结果缺失
- **THEN** 补偿沿用计划基础额度，实际预览含必要说明仍不超过 1 KiB。不得重新选择反馈、扩大额度或以当前配置重建计划。再次打开不会重复追加或扣费

### Requirement: MCP previews preserve the confirmed result and its limits

MCP SHALL 在批准前使用当前分配检查是否可执行。全局正文额度耗尽时不询问、不发送，沿用原有有界预算错误。已知成功文本超过分配时以 UTF-8 边界截短，长结构化内容只能提供明确的摘要，不得交付貌似完整的残缺 JSON。保留保存状态、实际省略范围和可用引用，按最终预览计费后冻结。额度 SHALL 对同次调用的唯一表示及其最终说明统一结算，先为必要说明和引用留足空间。并列返回的回退文本、进度提示及未交付的原始正文不能另占模型额度。错误计入最终安全提示的字节，不产生原始结果引用。已确认的执行结局不得因保存错误而重发或改写。

#### Scenario: Fail to save a long object
- **WHEN** 已确认的 JSON 结果放不进模型预览，完整保存又未取得配额
- **THEN** 返回有界的明确摘要、范围与不可保存说明，无伪造引用，恢复保持同一实际字节和结局

#### Scenario: Distinguish framing, disclosure and preview limits
- **WHEN** 超过 1 MiB 的帧无法完整读取，另一次已确认的规范正文超过上限，第三次合格结构化内容仅超过当前预览额度
- **THEN** 依次为执行不确定、已响应但扣留、已确认成功并按预算摘要和尝试完整保存。各自只计一次实际预览，无重复派发

### Requirement: An agent result consumes its original parent allowance once

委派 SHALL 在父原位置冻结动态额度与原始字节数。超额的成功正文必须为 LF 和 `[truncated]` 留位后取最大完整 UTF-8 前缀。标记计入预览，状态为 shortened。未超额正文逐字保留。并行两项时，父侧 SHALL 在为所有后续位置保留安全空间后，同时验证本采样与本回合余额均能容纳两份 32 KiB 的最大预览。只有这样才可提前为两项分别绑定完整额度。否则先按真实动态额度处理单项，提交后再分配下一项。试算时不得有活动票据或已耗尽的正文额度。按第一项用满 32 KiB 再核算第二项，保留每个后续位置 1 KiB 安全空间。试算不改账，始终按原调用索引一次仅持一张票据，复核绑定上限并逐项结清实际预览字节。子工具使用独立账本，不借用父额度。完整子凭据的结果沿用原额度和预算原因，缺证据的安全补偿遵循 recovery 约束。

用户交接时原位置 SHALL 只以已绑定的动态额度、真实回执字节数和 preserved 结清一次。即使原额度超过 1 KiB 也不得把额度改写为回执长度或安全补偿额度。固定回执不超过 1 KiB。独立结算沿用子凭据按同一绑定上限冻结的预览和预算证据，不重开原票据或扣减任何回合的工具结果额度。交付时包含短描述、关联号、状态及转义结果的规范包装按有效历史实际字节参与上下文规划。

#### Scenario: Clip a multibyte answer fairly
- **WHEN** 动态额度小于 32 KiB 且截点落在汉字中间
- **THEN** 返回合法 UTF-8 及单个截断提示，不超过 allowance，不侵占后续安全空间，不回传可读子 artifact

#### Scenario: Reinstall a receipt
- **WHEN** 子成功预览已冻结，父结果尚未落盘
- **THEN** 原字节、原因、额度和分项统计全部保持，只对父最终预览记一次实际字节，禁止用恢复额度再次裁剪

#### Scenario: Refuse exhausted parent preview before launch
- **WHEN** 轮到委派位置时父预览正文额度已耗尽，只有安全终态空间
- **THEN** 原位置为 `result_budget_exceeded`，不创建子身份或产生额外采样。禁止把局部预览上限误判为全局耗尽

#### Scenario: Require full allowances even when answers turn out short
- **WHEN** 扣除两项以外的安全预留后，一种预算只有 65535 字节，另一种充足
- **THEN** 只准入第一项。即使两项实际结果都很短也不能提前假设。第一项结清后才核算第二项，后者可取得全部剩余额度与静态上限中的较小值

#### Scenario: Preserve both answers at the exact boundary
- **WHEN** 两个余额中的较小值恰为 65536 字节，其他并发条件满足，后一项先冻结
- **THEN** 两项都按 32768 字节的上限交付，未使用的预览空间只按实际耗费结算。后一项即使等待期间父回合中断，也不会再次截断或重复扣账

#### Scenario: Keep the second allowance after a recovery gap
- **WHEN** 两项均已按完整额度准入，前项离线补偿只使用安全预览，第二项有完整执行凭据
- **THEN** 离线补偿不重新申请在线票据。回放按原位置分别核算前项的实际补偿字节和后项凭据字节。第二项仍按已绑定的 32768 上限核验，禁止因前项短小而扩大、缩小或重新裁剪

#### Scenario: Account for a long report after handoff
- **WHEN** 用户交接的原调用有 8192 字节额度，子终答超过该额度，随后在另一轮投递
- **THEN** 原轮只扣回执实际字节。子凭据在 8192 内按 UTF-8 和标记规则冻结一次。后一轮不按工具结果计费，实际模型上下文包括转义后的完整冻结内容。恢复不改变两种口径

#### Scenario: Defer only the oversized candidate
- **WHEN** 冻结预览满足原额度，但包含引号与换行，完整报告的编码在同一输入和目录下超限，基础请求可发送
- **THEN** 丢弃本次未提交候选，不退还或重复扣减原回执的预算，不裁去字段或二次截断。下一次成功交付使用同一冻结字节
