## MODIFIED Requirements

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
