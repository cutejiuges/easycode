# tui/hooks Specification

## Purpose

定义 Claude 风格的本地 Hooks 浏览、来源解释、命令信任审查及工具检查状态展示，使用户能清楚知道哪些检查会运行、授权范围是什么，并在取消、窄屏和异步响应条件下保持草稿、身份及权限隔离。

## Requirements

### Requirement: Hooks browser is local bounded and draft preserving

TUI SHALL 提供本地 `/hooks`。按事件、matcher、声明、详情与运行记录逐层浏览，首层显示事件用途、声明数和需要处理的状态。只有一条声明时首层直接显示来源、ID、状态和匹配范围，Enter 直达详情，Esc 回到原行。多条声明只按事件定义提供真实 matcher，无 matcher 的事件直接进入声明列表。声明按实际来源与配置顺序展示，区分用户、项目、具名原生插件以及 available/untrusted/trusted/denied/disabled/invalid/unsupported 等状态。详情须给出完整命令、事件与匹配范围、来源与声明 ID、触发时机、同步或异步、timeout、披露策略、沙箱限制和适用的审批权限。列表、导航、已接收运行记录和渲染只访问有界内存投影，浏览 MUST 无 Provider、磁盘、Session 写入或进程副作用。

↑/↓ 和翻页 SHALL 依据实际折行后的显示行导航、滚动并保持选中项可见，Enter 进入当前可见项，Esc 逐层返回并在退出时恢复入口草稿与光标。resize 或运行更新 SHALL 保持合法选择、当前尺寸和阅读位置，不能将已消失项的操作应用到占据原行的新项。窄屏与长命令须可滚动完整审查，不将截断行冒充完整声明。普通浏览、选择和空闲 reset 不运行命令、不建立授权、不重试旧调用。活动 turn 或独立手动压缩中 reset MUST 拒绝。

#### Scenario: Browse without side effects
- **WHEN** 用户打开 /hooks、浏览详情并返回
- **THEN** 进程/Provider/Session 写入与来源读取次数为零，原草稿保持不变

#### Scenario: Inspect a long declaration in a narrow terminal
- **WHEN** 终端宽度不足以单行显示命令
- **THEN** 可滚动查看完整命令和限制，没有隐藏的授权字段或按键误提交

Stop SHALL 明确显示回合完成检查、feedback 策略和现有信任状态，不显示伪造工具能力或 matcher。缺少配置时应能查看支持的事件和配置位置说明。无法形成合法声明的来源 SHALL 显示独立错误卡，仅含安全来源、稳定错误码和修复后如何重新加载的提示，不展示零值命令、伪造事件或原始错误文本。无效或不支持项不得提供可执行信任动作。

#### Scenario: Browse completion declarations
- **WHEN** 用户打开带 Stop 的 /hooks
- **THEN** 显示回合完成范围、完整命令与披露策略，无 matcher、进程或 Provider 操作，Esc 保留草稿

#### Scenario: Browse compaction declarations

- **WHEN** 用户打开带 PreCompact 的 /hooks 并进入详情
- **THEN** 显示 `manual`、`auto` 或 `*`、来源、披露策略及完整命令。浏览无脚本、Provider 或 Session 写入，Esc 返回时保留草稿

#### Scenario: Browse session start declarations

- **WHEN** 用户浏览带 SessionStart 声明的 /hooks 并打开详情
- **THEN** 显示 `startup`、`resume`、`compact` 或 `*` 的设置值、声明来源、完整命令和明确的运行时机。浏览与退出保留草稿，不启动脚本或 Provider 请求

#### Scenario: Navigate by real matching scope
- **WHEN** 用户依次查看同一事件下的多个 matcher、同一 matcher 下来自不同来源的同名声明、一个不带 matcher 的事件
- **THEN** 每条声明保持真实来源和执行顺序。无 matcher 的事件不增加虚构的通配层。Esc 逐层返回，保留原草稿和光标，不写入历史

#### Scenario: Keep a wrapped selection visible
- **WHEN** 终端缩为 28×10，列表同时含宽字符、长来源标记和多行错误，用户翻页后反向移动选择
- **THEN** 选中标记及对应项保持在当前视口内，详情可以完整滚动，返回时仍选中原声明。缩到 8×2 无法充分审查时仍可取消，隐藏的选项不能截获确认键

#### Scenario: Inspect an invalid source without a fake declaration
- **WHEN** 配置无法解析或本平台不支持运行，用户打开相应诊断并按下信任、停用或重置键
- **THEN** 仅显示安全诊断，错误卡不提供声明级操作，也不以空命令、伪造超时或已通过状态代替错误。合法来源仍可浏览

### Requirement: Hook trust review is distinct and correlated

支持真实触发审查的同步声明在其事件规定的时机首次匹配且无有效决定时 SHALL 显示独立 overlay，完整展示命令、实际来源、声明匹配范围与当前真实目标、相对执行范围、timeout、读取内容、反馈用途、只读/禁网限制与脚本可变性。真实触发审查默认拒绝，仅提供本会话信任和拒绝。当前激活实例已有精确绑定的信任或拒绝时按其决定处理，不重复弹窗。此处不得提供代批委托。全部异步声明以及 SessionEnd、Notification、StopFailure、Interrupt、PreModelRequest、PostModelRequest、SubagentStart、SubagentStop 的同步声明只能使用空闲预审取得的信任，不在实际事件发生时请求授权。普通工具批准与 Hook 信任 overlay MUST 互斥，任何按键不得同时消费到 composer 或其他请求。

确认 SHALL 只发送当前有效身份的 typed response，最终授权由 Runtime 确认；重复、旧请求或取消后的完成消息不得改变投影、草稿或后续 turn。真实触发审查中的 Esc SHALL 拒绝当前声明，Ctrl+C 定向取消活动 turn，独立手动压缩审查则定向取消本次压缩。浏览列表不能通过本地状态直接建立授权。

#### Scenario: Preserve the default denial
- **WHEN** 真实触发的信任 overlay 刚打开且用户直接按 Enter 或 Esc
- **THEN** 对应声明被拒绝。同步 Pre 或后置工具门禁拒绝时原工具不执行、不出现普通工具 approval。同步 Stop 拒绝时零检查及续轮并失败关闭。其他事件依各自拒绝规则收口

#### Scenario: Isolate stale confirmations
- **WHEN** 一个信任请求取消后，旧完成消息到达且新 turn 已开始
- **THEN** 新 turn 的授权、草稿和活动 overlay 不改变

同步 Stop 审查 SHALL 在候选答复已保存后展示，说明读取本次答复、只读/禁网及 model 文本发送并持久化；拒绝不回滚既有工具或正文。确认只绑定当前真实 turn/sample target、请求、plan 和声明；tool/stop、旧 sample 或过期响应不得互换。最大命令转义预算保持完整审查，paste 不授权。

#### Scenario: Review a completion check after a saved answer
- **WHEN** 未信任 Stop 在候选提交后请求审查
- **THEN** 展示回合级身份和披露用途，Enter/Esc 默认拒绝；候选保持已保存，不声称已通过或已回滚工具

手动或自动切窗压缩需要同步 PreCompact 现场审查时 SHALL 在本次压缩接纳后显示。它 MUST 说明触发范围和检查可阻止本次压缩。手动审查须说明两种反馈模式下脚本均通过 stdin 接收本次 `/compact` 的规范化用户重点。启用 `feedback:model` 时，还须说明合规脚本重点将发送给本次摘要 Provider，生成的摘要可能保留这些内容。确认只绑定当前真实 compaction ID、作用域、计划、请求和声明。自动范围的响应还须关联真实 TurnID 和采样下标。paste 不批准，初始选项为拒绝，用户直接按 Enter 或 Esc 均拒绝当前检查。窄屏可滚动审查完整命令和披露说明。无法呈现必要审查时 MUST 停用信任，保留拒绝与取消。按键不得传给 composer、工具审批、Stop 审查或其他请求。

`/hooks` 详情、空闲预审和真实触发审查 SHALL 对 `manual` 或 `*` 的 PreCompact 声明说明其手动范围同时覆盖 `/compact` 和跨 Provider 分支的源端生成。即使本次为自动压缩，也须说明通配授权的完整范围。`/compact` 检查可读取规范化用户重点，分支生成检查收到空用户重点且只使用源实例已有的精确决定。同步检查可以阻止生成，异步项只有观察权。同步 `feedback: model` 的合法重点会交给源摘要服务，模型可能在摘要中复述。摘要经另行审阅并授权后，目标服务后续也可能收到这些内容。信任命令不能代替分支授权。

持有分支交接许可的独立摘要生成 MUST NOT 弹出信任或代批审查。缺失同步信任时 SHALL 显示 `hook_trust_required`，提示返回原会话空闲时通过 `/hooks` 预审。已有拒绝则显示 `hook_trust_denied`，说明重新审查前须先重置该项。不得自动重置、自动重试或使用分支按键批准脚本。

#### Scenario: 通配声明的首次自动审查覆盖分支用途

- **WHEN** 同步 `feedback: model` 通配声明在自动压缩时首次请求信任
- **THEN** 即使窄屏也能核对当前触发、手动重点披露、分支生成的空重点与潜在转移范围，不能完整审查时不得授权

#### Scenario: 交接期间缺少信任

- **WHEN** 分支摘要生成遇到无决定的同步声明，随后收到更早的审查响应
- **THEN** 用户看到安全失败原因和 `/hooks` 指引，没有新的信任弹窗、默认拒绝记录或自动再次生成，旧响应不会改变决定

#### Scenario: Review manual and automatic compaction independently

- **WHEN** 用户在有草稿的会话中遇到手动 PreCompact 审查，之后另一回合触发自动 PreCompact 审查
- **THEN** 各审查明确显示自身触发范围和披露用途，旧确认无法作用到新目标。Ctrl+C 分别定向取消当前手动压缩或自动所属 turn，等待收口且草稿保持

同步 SessionStart 审查 SHALL 显示本次实际 `startup`、`resume` 或 `compact` 来源，即使声明 matcher 为 `*`。审查 SHALL 展示配置 matcher 和本次实际来源，并说明同一冻结声明的信任或拒绝对当前实例未来匹配的适用范围。审查 SHALL 明确命令在本地以只读、禁网限制运行，`feedback: model` 下通过校验及预算并接纳的 `additionalContext` 会保存到 Session，保留在有效历史时随后续请求提供给配置的 Provider，且可能被之后的摘要保留。reset 只影响未来匹配与审查。审查仍使用本会话信任或拒绝。窄屏 SHALL 可滚动审查完整命令和披露说明。无法呈现完整必要内容时 MUST 停用信任，保留拒绝和取消。paste、旧响应和 modal 按键不得泄漏到 composer、工具审批、问卷或其他请求。

`startup` 审查 SHALL 只在新根会话首个符合条件的真实对话回合内出现，`resume` 审查 SHALL 只在创建并进入分支或恢复根线程及分支后的首个符合条件的真实对话回合内出现。已有初始自动压缩先完成检查，SessionStart 审查位于真实输入提交之前。确认 SHALL 绑定当前会话和 thread、真实 TurnID、实际来源、计划、声明和请求身份。`compact` 审查 SHALL 在 checkpoint 成功保存并安装且本次 PostCompact 已收口或无需运行后展示。确认 SHALL 绑定同一 session/thread、CompactionID、完整作用域、checkpoint 序列和修订、实际来源、计划、声明和请求。自动作用域使用真实 TurnID 和采样下标。手动作用域不得伪造 TurnID。

#### Scenario: Keep the user's first turn after denying session context

- **WHEN** 已采用会话的首个真实回合正在审查 SessionStart，用户 Esc 或保留默认拒绝后按 Enter
- **THEN** 拒绝对应声明。原始输入按正常流程继续，拒绝项的脚本和上下文不进入该回合。草稿与其他授权保持独立

#### Scenario: Reject confirmations for a different active session start target

- **WHEN** 为旧聊天、不再活动的 turn、旧 checkpoint 或 PostCompact 事件发出的旧确认到达，当前活动目标是新的 SessionStart
- **THEN** 不确认当前请求、不覆盖审查或草稿。合法确认只作用于当前作用域及精确声明

#### Scenario: Keep an observer from taking focus
- **WHEN** 未预审的异步检查或仅允许预审的观察事件在审批、采样、取消或退出期间匹配
- **THEN** 不弹出信任或委托请求，不启动相应命令，不吞掉当前交互按键，不为未运行的声明伪造通过或已执行状态

### Requirement: Hook activity never masquerades as tool execution

TUI SHALL 将同步检查中、被检查阻断、检查失败、异步观察与真正工具 Running 区分。下述阻断、等待清理及工具与 Stop 的有序状态适用于同步检查。后台检查只独立更新自身的运行记录。只有 tool_execution_started durable 后才能显示目标工具执行尝试 Running；该事实不证明 OS 进程已启动或文件已改变；未披露输出的详情只展示检查身份、来源种类、稳定 code、timeout 与输出 byte count，并说明详细输出未收录。原始 stdout/stderr/reason MUST NOT 自动进入普通主线与 snapshot；宿主生成的 metadata 不含 PID、绝对路径或 ledger 身份。用户明确授权的反馈正文只在详情安全转义展示，不宣称能清除任意正文内的路径。


两个同步后置事件 SHALL 明确置于已保存的原工具确定终态之后，独立显示检查中/通过/失败/取消。PostToolUse 保留原 success，PostToolUseFailure 保留原 error/conflict；检查通过 MUST NOT 表示原错误已修复或改成 success。原 error 保存后的检查取消仍保留 failure 选择；原工具本身 cancelled 选择 none，不能借此声称工具没执行。工具终态与后置活动正交，MUST NOT 因 toolClosed 丢弃合法 Post checking；Pre 不能在工具结束后重开。仅已授权并 durable 的模型反馈通过独立有界详情展示，不把它当作原始 stdout/stderr。等待 Post cleanup 时保持 turn 活动与定向中断，不能提前返回 idle。

前后置历史 SHALL 按 invocation/event/plan digest/ordinal 关联并分别验证前缀，不能使用单一数组长度校验两个事件的 ordinal。未启动后缀和 lifecycle completed 中的普通错误必须由真实 terminal/逐项事实展示，不能根据不存在 finished 推断通过。受控 completed/skipped 聚合活动 SHALL 明确显示后置完成或跳过；取消和不确定保持独立，聚合活动不伪造单项运行统计。

#### Scenario: Present a blocked Write
- **WHEN** Write 在 Hook 阶段被阻断且从未 tool started
- **THEN** 主线显示检查阻断而非 Write 执行失败，详情显示安全检查摘要，文件 bytes 不变

#### Scenario: Cancel while checking
- **WHEN** 用户取消 Hook，清理尚未完成
- **THEN** 界面反映正在收口，不接受下一 turn；Runtime 确认清理完成后才恢复可用状态

#### Scenario: Reject a post activity for the other selected branch
- **WHEN** 同调用已保存原 success，但到达失败分支身份，或原 error/conflict 到达成功分支身份
- **THEN** 不覆盖原工具、检查快照或详情序列，不从迟到消息重新选择事件

同步 Stop SHALL 独立显示检查中、阻断后继续、通过、错误/取消/不确定，不能冒充工具 Running。sample 已 committed 时正文及推理保持已保存，Stop 未收口时不能显示最终完成或 idle。Ctrl+C 等待实际 cleanup/terminal，不接收并发回合。只有已授权且 durable 的规范反馈在详情中转义展示；未授权双流不展示。

#### Scenario: Continue after a completion block
- **WHEN** 合法 continued 决定已保存但 native 交付尚未完成
- **THEN** 显示反馈已冻结、准备续轮或候选摘要；只有 native 交付完成才显示反馈已交付，保留原答复，不发布成功或添加假用户消息

#### Scenario: Cancel while completion cleanup is pending
- **WHEN** Stop 已收到取消但进程或输出清理未结束
- **THEN** 界面保持收口状态和已保存正文，直到真实 terminal 才恢复可用

### Requirement: Hooks review exposes event timing and model disclosure

`/hooks` SHALL 展示 PreToolUse、PostToolUse、PostToolUseFailure、Stop、PreCompact、PostCompact、SessionStart、UserPromptSubmit、PermissionRequest、SessionEnd、Notification、StopFailure、Interrupt、PreModelRequest、PostModelRequest、SubagentStart 和 SubagentStop 共十七种事件。每一项按实际能力解释 matcher 或适用范围、执行时机、能否阻断、运行授权与反馈用途。须标明本地命令是否读取明文、哪些内容可能保存并发给配置的 Provider。仅显示当前事件和执行模式实际支持的选项。完整详情支持窄屏滚动且不执行 I/O。两个同步后置分支的信任 overlay MUST 出现在原工具候选/普通批准/执行之前，分别说明成功后检查或执行尝试确定失败后检查、只读/禁网及 model 模式内容会发送给 Provider 并保存到 Session；失败说明须明确准入后的启动失败可诊断、正常非零退出仍走成功事件，不宣传测试失败自动修复。默认拒绝、Esc 拒绝、Ctrl+C 取消。reset 不隐式开启披露、不重试旧工具，历史信任不建立当前授权。paste、过期响应和 modal 输入不得泄漏到 composer 或其他批准。

同步失败检查的审查 MUST 发生于原工具候选与普通批准前，不因可能不执行而隐式信任。实际运行期间主线与详情 SHALL 保留原 Error/Conflict，检查成功不能显示为工具修复成功。只有当前选择分支可发布 checking/finished；不同事件、plan、旧 turn 或过期 detail_sequence 不得覆盖当前状态。Ctrl+O 只展示安全统计及已授权 durable 反馈；未披露 stdout/stderr 不展示。原 error 保存后当前取消不得把已选失败事件改成 none 或把原工具显示为未执行；原 result 自身 cancelled 而选择 none 时也不得据此显示工具从未运行。取消后等待唯一 owner cleanup，保留草稿/锚点，完成前不能 idle。

后置持久化提交通知 SHALL 仅包含调用、计划摘要、持久化详情序列及阶段，不保存固定成功事件或可空事件字段。计划阶段原结果未知时，宿主只显示“后置计划已保存”，不能预选成功/失败或显示检查已开始。实际运行事件 SHALL 从同一调用、同一计划和最新已验证事实快照读取；通知不能替代结果或事实源。字段缺失/未知、错调用/计划与过期序列必须拒绝或按既有过期消息规则忽略，构造/getter/render 不执行 I/O。

完整命令审查 SHALL 支持 command 契约允许的最大原始字节，包括 JSON 转义后大于原始长度的命令。携带声明的信任请求 SHALL 采用与合法声明最坏编码相容的有界预算；MUST NOT 因合法转义扩张而截断审查、误报无效控制事件或取消回合。原始命令长度、严格字段校验、默认拒绝和精确信任归属 MUST 保持。

#### Scenario: Review a model-feedback hook in a narrow terminal
- **WHEN** Post 命令较长且 feedback=model
- **THEN** 用户可滚动审查完整命令、事件及披露用途，直接 Enter 仍默认拒绝且零修改

#### Scenario: Keep the successful result visible during post failure
- **WHEN** Write 已成功但后置检查失败或被取消
- **THEN** 显示成功 Write 与独立检查失败/取消，原草稿与阅读锚点保持，cleanup 完成前不允许下一 turn

#### Scenario: Accept post ordinal zero after pre ordinal zero
- **WHEN** 同 invocation 的 Pre 第 0 项已完成，工具成功后 Post 第 0 项开始并完成
- **THEN** 历史关联不冲突，Post checking/终态均可见，原工具成功保持

#### Scenario: Ignore an old phase update
- **WHEN** 工具之后收到 Pre 重开、错误 plan 或旧 detail_sequence 的消息
- **THEN** 不改变 Post 状态、信任或草稿，不让旧消息覆盖新快照

#### Scenario: Review failure timing before an action
- **WHEN** 同调用存在成功和失败声明，用户在窄屏打开信任审查
- **THEN** 可完整审查事件、命令和披露用途；默认 Enter/Esc 仍拒绝，不进入普通批准或修改文件

#### Scenario: Preserve the failed tool during a successful diagnostic
- **WHEN** 工具 error/conflict 已保存，而失败诊断脚本通过并提供已授权反馈
- **THEN** 主线保留原工具失败并独立展示检查完成，Ctrl+O 可读反馈，不显示工具修复或自动重试

#### Scenario: Ignore a stale alternative branch update
- **WHEN** 当前选择失败分支，而成功分支消息或旧序列/旧 turn 异步响应到达
- **THEN** 当前检查、信任、草稿和阅读锚点不改变；paste 不授权或提交其他 modal

#### Scenario: Present a plan before any result exists
- **WHEN** 双分支计划已保存而原工具尚无 result，宿主收到合法调用/计划/序列/阶段通知
- **THEN** 仅显示中性计划状态，不预填 PostToolUse 或 PostToolUseFailure，不显示原工具或脚本已执行

#### Scenario: Reject the superseded fixed-event notification
- **WHEN** 后置提交通知仍含 event 字段，或通知身份/序列与最新事实快照不一致
- **THEN** 当前 strict decoder 或投影校验拒绝旧 shape/错配，不用固定事件刷新详情或改变信任

#### Scenario: Show cancellation without erasing the durable failure
- **WHEN** 原 error 已保存且匹配失败分支尚未 started，用户取消
- **THEN** 保留原工具错误、failure 选择及独立检查取消，零脚本；草稿和阅读锚点保持，不显示工具未执行或已修复

#### Scenario: Review a maximum command after JSON expansion
- **WHEN** 任一支持审查的事件的合法最大命令包含 JSON 需要转义的字符，审查消息编码后超过 16 KiB
- **THEN** 构造、严格解码、AgentLoop 与本地审查保留完整命令和身份；未知字段或原始命令超限仍被拒绝，不默认授权或取消合法回合

同步 Stop 历史详情及提交通知 SHALL 精确绑定回合/sample target、plan digest、durable detail sequence 及 plan/decision/delivery 阶段；不借用 Post 的原工具 success/failure route。旧 target/plan、过期序列或跨事件更新不得覆盖当前状态。Ctrl+O 复用既有有界页缓存、异步查询与代次校验，render 不读取 journal。恢复后的候选/反馈/续答、检查结果及真实 cursor 与 live committed 一致，Hook 正文不进入用户 recall。

#### Scenario: Read completion details after restart
- **WHEN** 用户恢复含候选/Stop 反馈/续答的会话并打开 Ctrl+O
- **THEN** 展示同一顺序/来源/cursor 及安全统计，只有授权正文可读，无脚本重读或副作用

#### Scenario: Ignore a previous sample check response
- **WHEN** 当前正在检查较新 sample 而旧 sample/plan/detail sequence 消息迟到
- **THEN** 当前状态、信任、草稿和阅读锚点不变，不将旧通过应用到新候选

continued 决定的正文虽然已 durable，也只能在 Stop 详情显示待交付来源；native cursor 必须来自实际一/三记录交付，不能在决定阶段伪造。真实用户追加使用原 InputID/committed 通知与 recall，Hook 与真实用户条目分别显示。取消返还不能覆盖草稿；复合 Sync 成功后的真实输入不得错误放回托盘或自动重发。

#### Scenario: Distinguish pending and delivered feedback
- **WHEN** 决定已保存、摘要正在运行，而 native 反馈还不存在
- **THEN** 可读已授权冻结详情，但不生成假 native cursor 或声称模型已接收；交付后刷新同一目标的真实位置

#### Scenario: Keep a committed correction out of the returned tray
- **WHEN** 复合交付 Sync 成功后用户取消
- **THEN** 原反馈和真实输入保持已保存，取消只结束后续工作，不返还或重复提交该输入

#### Scenario: Explain all available events without suggesting unsupported handlers
- **WHEN** 用户在没有声明时浏览事件，或查看一个已有配置的事件
- **THEN** 可以辨认十七个支持事件的真实触发时机与当前配置数量。SessionEnd 只说明同步收尾，异步项只说明观察和实际允许的反馈。不得展示后台子代理、未支持的处理器或自动唤醒选项

### Requirement: Hook replacement review shows actual effective execution

同步 PreToolUse 信任审查和 /hooks 详情 SHALL 说明参数完整替换、必要执行事实保存及随结果向 Provider 披露用途，并保持默认拒绝、独立普通权限及现有精确关联。deny 阻止调用，ask 强制人审，allow 仅为建议。启用 feedback=model 时须说明接纳的上下文只在准入并取得确定结果后作为原工具输出的独立前置反馈段发送和保存。异步 PreToolUse 只看到原始规范输入 O，不能改参或作出审批决定。普通批准 SHALL 展示最终有效目标、命令、内容/diff，并以有界来源标记说明参数经 Hook 调整；不能让用户批准原参数而执行新参数，也不能在批准响应中编辑。

每条同步 PreToolUse 反馈 SHALL 标明该项收到的候选与最终选中参数 E 是否一致，不能用该项返回的替换参数冒充其已检查的输入。只展示核验后的关系，不在来源标签中披露中间参数或摘要值。异步项只标明检查了原始规范输入 O。未选择 E 时不得声称检查覆盖了最终目标。界面以该次调用的已验证事实为准，不能把旧候选的结论展示为最终操作已获认可。

工具主线 SHALL 区分原始 O、检查候选 C、gate 已选择 E 与真正执行准入。检查期间不能称 C 已被选中，gate 拒绝后只显示候选审计与未执行；gate continue 后等待/运行/终态摘要与 E 一致。Ctrl+O 从已验证内存事实分别展示原始请求、候选前缀、是否选中及来源。替换只有成功 Sync 后才可显示已保存，tool started 前不得显示 Running；已准入也不能直接宣称 OS 启动成功。原始 stdout/stderr/reason 不自动展示，typed 输入按现有安全文本规则转义。

详情查询 SHALL 复用既有 generation/detail sequence、异步 owner、分页和有界缓存。旧调用/plan/序列或取消后的响应不能覆盖当前输入、授权、草稿或阅读锚点。浏览/getter/render 不执行 I/O。窄屏、长文本和 NO_COLOR 必须支持完整必要审查，不能把截断内容当成完整批准；Esc/Ctrl+C/paste 继续遵循现有 modal 和 cleanup 规则。headless 外部 JSONL 不增加字段或事件。

#### Scenario: Approve the actual changed command
- **WHEN** Pre 把原命令替换为另一完整合法命令
- **THEN** 普通批准显示有效命令与 Hook 来源，默认拒绝不启动工具，原请求可在详情辨认

#### Scenario: Inspect original and effective inputs after restart
- **WHEN** 用户恢复包含已保存参数变化的会话并打开 Ctrl+O
- **THEN** 原始/有效输入及来源与 live committed 语义一致，不读取旧脚本或工作区重建

#### Scenario: Keep replacement separate from execution
- **WHEN** effect 已保存但后续检查、普通批准或工具尚未完成
- **THEN** 界面不显示工具已执行或原命令测试成功，取消时等待唯一 owner 清理

#### Scenario: Ignore a stale replacement detail
- **WHEN** 当前调用已有更新 sequence，而旧 plan/旧调用/取消后的查询返回
- **THEN** 不覆盖有效参数、授权、草稿或阅读锚点

#### Scenario: Review in narrow and uncolored terminals
- **WHEN** 终端为 28×10 或 8×2、开启 NO_COLOR，或长参数包含 Unicode/控制字符且发生 resize
- **THEN** 必要字段可安全完整审查或明确停用无法完整呈现的批准，不能隐式授权；返回保留草稿

#### Scenario: Keep a rejected candidate visibly unexecuted
- **WHEN** 已保存 C 的参数变化，而后续检查或信任被拒绝
- **THEN** 详情保留候选审计，主线明确未选中/未执行，不把 C 当作实际工具目标

#### Scenario: Keep policy advice separate from actual approval
- **WHEN** 同步 PreToolUse 建议允许、要求人审或留下已授权的上下文
- **THEN** 不把建议或模型上下文显示为工具获批。强制人审时即使另有受托声明也显示最终实际候选并等待人工决定。调用未准入时不能显示该反馈已交付

#### Scenario: Distinguish feedback about an earlier input
- **WHEN** 第一条同步 Pre 检查 A 并提出改为 B，第二条检查 B，最终选中 B。另有一条异步 Pre 观察原调用 A
- **THEN** 两条同步反馈分别标明与最终选中参数不同和相同。异步项只标明检查了原始请求，不声称检查了 B。历史详情只按已提交的反馈及其真实来源展示

### Requirement: Pre hook snapshots are installed before bounded activity notifications

Pre 进度和详情 SHALL 先安装包含原调用、计划、已保存前缀和实际 gate 状态的不可变快照，再发送活动通知。detail_sequence MUST 来自成功持久化返回的真实 record sequence，不能用 ordinal、时钟或 native revision 替代；最后批次以 gate 的真实 sequence 表示选择。Sync 前不发布成功，Sync 后快照安装失败时不继续候选/普通批准/工具执行，不回滚或重跑已保存检查。

既有 HookActivity 的 Pre 投影 SHALL 封闭区分 none/candidate/selected/rejected；后三者只含真实 sequence、摘要、至多 160 rune 的显示摘要与有界统计，完整 canonical 块最多 4 KiB，整体消息仍满足既有 16 KiB。完整参数只通过内存详情分页提供，不塞入活动通知；Post/Stop 不接收 Pre 分支。无真实运行的 gate 拒绝不得伪造执行统计。

同一调用/plan 的旧相位、旧序列、迟到 checking 或旧 query 页 SHALL 不能覆盖较新的 selected/rejected。通知推进既有查询代次并失效相应缓存页；普通批准使用自身完整合法展示，不能依赖旧详情页补足。快照派生、校验与深拷贝在锁外完成，锁内只做有界状态替换，render/getter 不执行外部 I/O。

#### Scenario: Refresh a detail opened during checks
- **WHEN** 用户在中间 C 已保存时打开详情，随后最终 gate 选择不同 E
- **THEN** 先安装最终快照，再以 gate sequence 失效旧页并刷新；旧响应不能覆盖 E，阅读锚点保留

#### Scenario: Preserve original parameter history on live updates
- **WHEN** 同一调用多次更改 C，最终选中或拒绝
- **THEN** 原 ready 展示来源保持 O，候选和 E 独立呈现，live 与恢复均不丢原请求或伪造执行

#### Scenario: Bound encoded activity with escaped text
- **WHEN** 候选摘要包含控制字符、HTML 字符或 Unicode，完整输入大于单页
- **THEN** 活动块按实际编码保持 4 KiB/整体 16 KiB，摘要明确截断；完整审查通过有界详情或批准展示完成，不缩短参数对象冒充完整

#### Scenario: Fail after durable state but before host installation
- **WHEN** finished/gate 已 Sync，但宿主不可变快照校验或安装失败
- **THEN** 停止后续普通副作用并进入既有失败收口，不回滚 journal、不重跑 Hook，也不发布已安装成功

### Requirement: Compaction hook activity distinguishes review execution and summarization

切换窗口的压缩匹配同步 PreCompact 时，TUI SHALL 区分准备压缩、等待审查、运行检查、阻止或失败、取消收口及实际摘要阶段。命令接纳及 durable `compaction.started` 只建立准备状态。只有通过最终预算与检查、确认摘要请求准入的宿主阶段通知才能显示正在摘要。检查运行中不能显示普通工具正在执行，检查通过不能显示摘要成功或窗口已切换。切窗压缩的最终成功仍指 durable checkpoint 已安装。拒绝、超时、预算拒绝、脚本失败、取消和不确定须按真实压缩终态显示安全结果并保留原提交窗口事实。

活动和终态通知 MUST 与当前 compaction ID、真实作用域及已确认的检查相位相关联。异步反馈不得覆盖较新的检查/摘要相位、其他目标、草稿和历史阅读锚点。在清理结束前，界面 SHALL 显示取消等待，不提前报告 idle。PreCompact 只展示有界、终端安全的检查状态、匹配声明标识及失败分类，原始 stdout/stderr、接纳指令文本、进程身份及私有路径不得从检查通知或详情渲染。已安装的摘要正文继续遵循既有摘要阅读规则。

匹配压缩终态或当前控制流关闭 SHALL 清除该操作的信任 modal 和待定响应，即使取消路径未发信任 resolved。后续到达的旧响应或错误不得恢复 modal、吞掉 composer 输入或污染新操作。

独立生成期间，模型选择界面 SHALL 只显示匹配本次交接、源实例和 CompactionID 的真实阶段，区分准备、源端检查、源端生成、取消与等待清理。`fork_summary_started` 和检查通过都不能表示请求已发出。只有实际请求准入才可显示正在生成。源端 `generated` 终态确认且关联工作结清后，仍有效的交接才可进入 `tui/model-selection` 全文审阅。不得提示已切换源窗口、已获转移授权或目标已接收。复用已验证摘要时直接标明本地复用，不显示正在检查或生成。独立生成的正文不得进入检查详情、活动提示或源聊天历史。

#### Scenario: Distinguish checking from summarization

- **WHEN** 已信任的检查正在运行，结果允许继续，最终预算通过并发起摘要
- **THEN** 界面先显示检查运行，再显示压缩中，只有窗口实际提交成功后显示摘要完成。命令输出和接纳重点不进入主线、检查详情或审查界面

#### Scenario: Keep cancellation pending until cleanup

- **WHEN** 手动压缩检查运行中收到定向取消，但 runner 或输出尚未完成清理
- **THEN** 界面显示取消收口、保留草稿，零摘要阶段，结束前不会恢复 idle，也不接纳过期信任操作

#### Scenario: Close a cancelled review without a trust response

- **WHEN** 手动压缩的信任等待被 Ctrl+C 取消，压缩发出匹配终态且无 trust resolved，随后旧确认或错误到达
- **THEN** 取消等待保留至终态，之后解除弹窗并保留草稿。旧响应被忽略，正常输入与新的压缩均可继续

#### Scenario: 生成和转移的状态相互独立

- **WHEN** 分支摘要检查已通过且源端生成终态已保存，异步检查仍在清理，随后用户取消
- **THEN** 清理完成前不开放正文审阅，取消后迟到消息不重开页面。保留已确认的源端计量，释放待审正文，不显示窗口已压缩或分支已创建

### Requirement: PostCompact review and status preserve the successful window

TUI SHALL 在真实的已安装 checkpoint 阶段显示已压缩及同步 PostCompact 的后置审查/运行信息。异步 PostCompact 仅显示独立观察进度，不延长同步后置阶段或改变成功状态。`/hooks` 与完整审查 MUST 显示事件、触发 matcher、来源、timeout、完整命令和向本地脚本披露当前压缩摘要。默认选择为拒绝，Enter 确认当前选择，Esc 拒绝，Ctrl+C 定向取消。长命令和窄屏可完整安全审查或明确禁止授权；草稿、历史锚点和清理所有权保持。状态 MUST 绑定真实 scope、checkpoint 序号、实际 PostCompact plan、事件与相位，忽略旧 PreCompact 或其他操作的活动和信任响应。交互路径的未计划执行跳过只展示匹配 checkpoint 和稳定原因，禁止伪造计划、审查或运行。合法无匹配沿用原显示。

当前操作的终态 SHALL 同时显示成功压缩和独立的后置结果。取消期间仍接纳真实范围匹配的安装与关闭通知、拒绝迟到审查或 checking，已安装后继续显示压缩已保存，清理未完成前维持活动。检查关闭未确认时只显示安全的不确定状态。检查展示限当前操作、有界分类及计数，历史摘要沿原 Ctrl+O 权限和阅读路径。若同一成功压缩另有 SessionStart，PostCompact 的结果 SHALL 独立保持。后续 SessionStart 运行、拒绝或失败不改变已保存的窗口或 PostCompact 结果。

#### Scenario: Cancel during post-install review

- **WHEN** checkpoint 已安装且当前 PostCompact 审查正等待，用户 Ctrl+C 并随后收到旧审查响应
- **THEN** 取消等待期间保持已压缩，接纳匹配的关闭并将结果并入唯一压缩成功终态；解除审查后草稿保留，旧响应不授权新命令

### Requirement: SessionStart status and details follow committed model context

TUI SHALL 用有界状态区分同步 SessionStart 等待审查、运行、继续且无上下文、已保存上下文、取消收口或结果不确定，并显示实际来源。检查不会生成新的用户或助手消息、普通工具 Running 行或用户输入 recall。浏览、候选预览、未采用的恢复结果及单纯加载历史均不得开启审查。已匹配目标取消后，只接受相应的真实关闭事实。旧信任、运行进度或查询回复不得改变当前状态、草稿或阅读锚点。

Ctrl+C SHALL 取消现有 owner 并等待清理。对于 `startup` 和 `resume`，使用所属的真实 turn 取消。对于手动 `compact`，只取消此次压缩剩余工作。对于自动 `compact`，取消所属 turn。已安装的 checkpoint SHALL 保持成功和可用。同步 SessionStart 收口前不得退回 idle。异步 SessionStart 独立展示，不在触发时弹窗或阻止当前操作结束。相应的 turn 或压缩操作关闭时，SHALL 清除其审查弹窗与待确认请求，即使取消路径没有单独的信任结算通知。

对于 `compact`，开始审查或运行之前 SHALL 先显示来自同一次已安装 checkpoint 的压缩成功状态。该状态在 PostCompact 无匹配声明时仍适用。压缩视图 SHALL 分别关联 checkpoint、PostCompact 终态及 SessionStart 计划和终态，不因阶段顺序相邻而共享状态或信任。对外压缩完成后同时显示已保存压缩及各实际运行阶段的有界结果。压缩完成的修订与估算仍指 checkpoint，成功保存的新上下文在此之后由更新的当前窗口快照展示。取消期间保留已安装 checkpoint，并等到相应检查的真实关闭；迟到的审查或运行通知不得恢复弹窗或阶段。control stream 在确认安装之后、活动阶段终态之前关闭时，保留已确定的 checkpoint 成功及已知后置结果，当前活动阶段显示安全的不确定状态，且不得冒充关闭已保存或接纳下一输入。

经信任、接纳、Sync 并发布的模型上下文 SHALL 作为独立只读条目在 Ctrl+O 详情中按真实 journal 游标和来源显示。详情列表只提供来源及有界安全状态，正文通过既有有界文本范围查询显示精确冻结模型正文，并按终端安全规则转义展示。未纳入模型上下文的文本、未成功提交的候选和原始 stdout/stderr 不得出现在详情或主线。成功 Sync 只可报告上下文已保存。详情和状态不得据此声称 Provider 已收到内容。实时与恢复后的展示 SHALL 使用同一已验证事实、游标、来源和正文。详情页沿用有界查询、缓存和代次校验。已打开的列表 SHALL 以最新真实关闭 seq 扩展已提交查询上界并提供新条目，保留已有合法阅读锚点，旧页响应不得覆盖新一代结果。View 不读取 journal 或原脚本。headless v1 不增加 SessionStart 活动、信任事件、来源、结果或本地上下文字段。

#### Scenario: Show saved session context separately from the original input

- **WHEN** 用户信任 SessionStart，结构化上下文与本次真实输入成功 Sync，随后打开 Ctrl+O
- **THEN** 真实输入保持原正文及身份。独立详情可分页读已保存的模型上下文，标记实际来源和真实游标。没有重复的主线消息，也没有仅因 Sync 就声称 Provider 已接收

#### Scenario: Keep the installed checkpoint during compact session context cancellation

- **WHEN** 该次 checkpoint 已保存并安装，PostCompact 已关闭或无需运行，且 SessionStart 等待审查或正在运行时用户 Ctrl+C
- **THEN** 保持压缩成功和已知的独立 PostCompact 结果，等待当前 owner 清理后显示 SessionStart 的真实终态。旧审核响应不能授权新命令。若 SessionStart 上下文未提交，Ctrl+O 不出现模型正文

#### Scenario: Retain known success if control closes before context completion

- **WHEN** TUI 已收到已安装 checkpoint 并进入 compact SessionStart，然后在未收到真实关闭时失去控制流
- **THEN** 保留已保存的压缩结果、已知 PostCompact 终态和上下文结果不确定状态，清除过期审查，不接受继续提交或制造模型正文

#### Scenario: Refresh saved compact session context without reopening old checks

- **WHEN** checkpoint 后的 SessionStart 合法上下文已保存，随即发生详情刷新或会话恢复
- **THEN** 当前窗口可显示保存后修订。Ctrl+O 保持 checkpoint、SessionStart 和真实对话条目的提交顺序，旧结果不替代新页，也不重跑读取历史所见的 Hook

### Requirement: Prompt check review and return preserve the submitted draft

TUI SHALL 在 `/hooks` 展示 `UserPromptSubmit` 声明。默认拒绝的审查说明完整命令、来源与身份、只读禁网限制、将读取实际明文的事实，以及当前声明一经信任也适用于本会话实例中后续匹配的提交。启用 feedback=model 时须说明已接纳的附加上下文会单独保存并随模型请求发送，不会改写用户正文。异步声明只观察已经通过检查并实际提交的输入，不得在输入时弹窗、阻止提交或返还输入。普通输入与用户批准的实施正文都适用。终端达到现有无法安全审查的最小尺寸限制时，继续提供拒绝及调整尺寸后的审查路径。取消开始即移除此检查的信任 overlay，迟到的响应不得恢复授权界面。运行、拦截、错误和取消使用独立于普通工具的固定摘要，可携带安全声明来源及 ID。

被拦截的真实输入 SHALL 留在既有本地 returned 列表，保留原有终端安全的预览和内存召回语义，无持久化 transcript 项。回执不得自动修改当前 composer。仅在用户按 `Ctrl+R` 时按既有行为取回最早可取回的文本，已有草稿时在其前插入。合并超限时保持草稿与 returned 项。`Ctrl+D` 丢弃本地项。检查通知必须匹配当前已领取的 InputID 和实际 TurnID，旧通知不得改写其他项或焦点。Plan 审阅确认后的实施检查使用本地保留的同一实施文本，原有提交后才进入实施召回的语义保持。

#### Scenario: Edit a blocked prompt while preserving another draft

- **WHEN** 检查期间用户开始输入新的正文，而先前输入被拦截
- **THEN** 当前正文和光标保留，并可选择取回此前被拦截的输入。Shell 输出及被拦截文本均未进入 transcript

#### Scenario: Ignore a review from a cancelled or resolved input

- **WHEN** 输入已被取消或返还，随后到达旧审查或执行通知
- **THEN** 该通知不重新开启 overlay、不改变信任，也不更新当前其他输入的状态

#### Scenario: Separate prompt context from user recall
- **WHEN** 同步审查通过且授权上下文与真实输入一起提交，或异步上下文在后续合法时机交付
- **THEN** 仅用户原文可进入输入召回。详情按已提交的顺序显示独立上下文及其来源，主线、草稿与返还列表不重复出现脚本正文

### Requirement: Idle review and session controls act on one exact declaration

`/hooks` SHALL 在空闲时为一条有效、受支持且未停用的声明提供显式预审，逐项展示与真实触发审查同等完整的命令、来源、作用范围、可读取数据、限制与披露用途，明确尚无本次调用或实际输入。空闲预审默认不更改已有状态。只有主动选择信任或拒绝并经宿主确认才可保存对应决定，已拒绝项须先 reset 才能重新信任。预审无脚本试运行、伪造目标、工具批准或 Provider 请求。不得在仅打开详情、粘贴、取消、收到旧响应或恢复历史时建立授权。信任和拒绝只关联当前激活实例及该快照中的精确声明。

空闲预审、委托或停用确认期间，在操作提交前按 Esc 或取消 SHALL 仅返回原声明详情，不缓存拒绝，不清除已有信任、拒绝、委托或待投反馈。直接确认默认选项也不改变状态。选择或取消按键不得继续传入下一级面板或 composer。真实触发审查保留原有默认拒绝规则。

详情 SHALL 区分拒绝、reset、会话停用与恢复。拒绝仍适用该事件的拒绝规则。reset 清除对应决定与委托，不使已停用项自动恢复。显式停用前须告知该检查在本实例的后续匹配中会被排除，包括原本会阻断操作的检查。停用须清除其决定与委托，恢复后回到未信任，依正常时机重新审查。撤销信任或停用使对应尚未交付的反馈作废，不能撤回已提交的历史、重试原调用、改变普通工具 grant 或写回配置。

预审、授予或撤销委托、reset、停用、恢复与重载 MUST 与彼此、输入准备及排队领取、活动回合、独立压缩、在途审批、未完成的后台工作或清理、会话切换及交接和关闭互斥。只有已准备的待投反馈时仍能撤销。界面和实际受理均校验空闲、当前实例、快照及目标，禁止以旧的列表下标操作同名新声明。忙时仍允许不干扰现有焦点的浏览。取消和错误不得修改草稿、夺走现有操作或显示未经确认的成功。

#### Scenario: Review without producing a synthetic event
- **WHEN** 用户在空闲的实例预审一条 Notification，随后匹配同名的另一个来源
- **THEN** 预审本身零进程、零实际检查、零 Provider 调用，另一来源仍未获准。普通浏览、直接 Enter 和粘贴不建立信任

#### Scenario: Cancel an idle review without recording a denial
- **WHEN** 用户在未信任的同步门禁预审中按 Esc，随后发生首次真实匹配
- **THEN** 预审退出后仍为未信任，真实触发仍须审查。此时接受默认拒绝才会保存拒绝，后续精确匹配沿用拒绝，不重复弹窗

#### Scenario: Preserve existing authority when backing out
- **WHEN** 用户取消已受信声明的委托确认，或在已有委托的声明上取消停用
- **THEN** 前者保留普通信任且没有新增委托，后者保留原信任及委托，二者均返回原详情且无运行或批准

#### Scenario: Suspend a gate and restore review
- **WHEN** 用户先拒绝一个同步门禁，再显式停用它，之后恢复该项
- **THEN** 拒绝时按事件规则处理，停用时仅该声明不参与后续匹配，恢复时无旧信任、拒绝或委托。后续可审查的真实触发重新询问，需预审的声明仍须预审

#### Scenario: Reset with unconsumed feedback
- **WHEN** 已批准的检查结束，仍有一条未交付的上下文，用户在下一次模型请求前重置该声明
- **THEN** 该反馈失效，其他声明与已经交付的历史保持，原检查不重跑。随后再次信任也不能恢复失效正文

#### Scenario: Reject a stale or busy administrative action
- **WHEN** 面板显示可管理状态后回合、手动压缩、后台工作或交接先获接纳，随后到达旧的预审、停用、reset 或重载操作
- **THEN** 操作被拒绝，原授权、快照、运行目标和草稿保持。交接后旧面板的迟到确认不能作用于新实例

### Requirement: Explicit reload publishes one consistent view

`/hooks` SHALL 提供清楚标注的手动重载操作，说明只更新用户、工作区项目和已接纳原生插件绑定的 Hook 声明。打开、浏览、返回、渲染和接收运行消息不触发读盘；重载期间只显示已安装快照及进度。成功确认后当前面板、同一宿主后续匹配及之后创建的同工作区实例须使用同一新快照，不重新扫描插件、改变技能、触发脚本或回放错过的事件。新激活实例只取得声明，不继承上一实例的信任、拒绝、委托、停用或未交付正文。

成功重载 SHALL 明示受影响的来源，按来源身份和修订失效变更或移除来源的全部决定、委托、停用和未交付反馈。同一激活实例中未变化且仍精确匹配的来源保留原状态。须独立刷新实际用户归属和文件别名检查得到的委托资格，即使内容未变也不能复用已经失去资格的委托。所选声明已移除时应退回最近有效层级，不把下一项当作原项。任一候选来源失败或发布前取消时 MUST 保留旧快照、原状态和可用的待投反馈，安全说明新配置未生效及失败来源，不能将旧配置与新配置混用。

#### Scenario: Change one source without granting its replacement
- **WHEN** 仅修改项目来源一项命令并成功重载，原声明仍同名，用户来源和插件没有变化
- **THEN** 项目来源的旧授权、停用和待投反馈全部失效。在同一实例内保留其他有效来源状态，实际触发与面板看到同一批新声明。后续恢复或分支采用新声明但不复制此次授权

#### Scenario: Preserve the old view on a failed reload
- **WHEN** 用户配置可解析但一份已绑定插件声明损坏，或重载在发布前被取消
- **THEN** 列表和后续执行继续使用全部旧声明，显示重载未生效。用户可修正后再次显式重载，期间无部分替换、额外信任或触发

### Requirement: Approval delegation is reviewed separately from running a hook

TUI SHALL 仅在 `/hooks` 空闲预审中向已受信的用户级同步 PermissionRequest 提供独立、默认不授权的委托确认，且 matcher 全部为 Patch 或 Write 的文件工具字面名称。用户级身份必须由宿主依据实际打开的配置文件描述符验证当前用户归属，排除硬链接以及与项目、插件等其他来源共用同一文件的别名。无法证明时不提供委托，不得只凭显示名称、路径或内容相同推断资格。视图只读取宿主提供的资格和安全原因，不自行检查磁盘或展示私有文件身份。禁止给项目、插件、通配、含 Exec、异步或其他事件提供代批。审查须显示完整冻结的内联命令、匹配范围、交付给命令的候选、允许每次仅批准当前文件候选一次，以及只允许必要受保护系统资源、禁读工作区和可变脚本、禁写禁网的专用限制。无法完整审查或无法保证限制时不得批准。普通信任确认、浏览、工具批准和历史均不能替代委托。显式撤销委托只清除该项代批权限，普通运行信任保持。

真实 PermissionRequest SHALL 只在最终候选确实需要询问时运行。同步检查先于普通审批面板，信任审查显示实际工具和候选披露范围。拒绝或失败禁止执行，不弹出可覆盖阻断的人工批准。只有全部同步检查没有阻断且存在有效委托、实际返回允许且无需强制人审时，才可显示该次文件候选由 Hook 批准。受托批准不产生人工等待、会话授权或假用户响应。仅建议或仍须人审时，用户须看到完整的最终候选。Exec 逐次人审。异步观察不解决等待或改写结论。

#### Scenario: Offer a separate decision for one eligible declaration
- **WHEN** 用户在真实触发时信任仅匹配 Write 的用户级同步声明，随后在空闲预审中查看其委托选项
- **THEN** 首次信任未产生代批权，单独确认前 allow 仍只作建议。委托后未来实际匹配的单次批准标明来源和候选，不展示虚构的用户操作

#### Scenario: Refuse an ambiguous user source
- **WHEN** 声明的来源标签为用户级，但文件不属于当前用户、存在硬链接、与其他来源指向同一文件或归属不可验证
- **THEN** 不提供可确认的委托操作，安全说明资格不成立。旧快照或同名声明的委托不可复用。仅失去委托资格不撤销其仍合法的普通信任，不因刷新视图读取文件

#### Scenario: Revoke delegation without resetting trust
- **WHEN** 用户在空闲详情显式撤销某项委托，随后该命令再次给出允许建议
- **THEN** 保留其有效运行信任，不重复审查命令。若仍需用户决定，展示最终候选并等待人工审批，不沿用已撤销的委托

#### Scenario: Keep human review mandatory
- **WHEN** 当前工具是 Exec，或同步 PreToolUse 已要求强制人审，即使存在允许建议且没有拒绝
- **THEN** 等待用户对最终命令或文件候选逐次决定，不显示受托通过，不沿用旧授权跳过强制人审

#### Scenario: Never open an approval that can override a block
- **WHEN** 先有受托文件允许，后续同步检查拒绝或失败
- **THEN** 只显示真实阻断及其安全来源，不显示 Running，不出现普通审批、待答通知或已批准状态

### Requirement: Inspection distinguishes observation, background work and delivered context

运行记录 SHALL 以事件、来源、精确声明及真实目标关联当前实例的有界检查状态，区分未运行及跳过原因、排队、执行、清理、完成、失败、取消与不确定。不能将队列已满、等待授权或异步接纳显示为已启动。记录只显示可验证的阶段、匹配范围、执行模式、可用的耗时、输出字节数和安全分类。未启动项不显示虚构统计。迟到结果不得覆盖新操作、改变工具结果、审批或候选。普通回合结束后仍可看到后台活动，不能因此显示新回合正在运行。空闲期间后台完成仍须更新当前实例的运行结果并释放已结算的名额，无须先提交新输入。待投反馈本身不阻止空闲管理。

异步详情 MUST 解释事件输入冻结在触发时，脚本读到的工作区可能已变化。除 SessionEnd 外的事件允许后台观察，只有 PreToolUse、PostToolUse、PostToolUseFailure、UserPromptSubmit、SessionStart 可授权异步 model 反馈。明确显示反馈等待交付、已交付、超出额度或已失效，区分检查成功、原生上下文已提交及 Provider 实际接收。不得据后台完成主动唤醒空闲会话。只有显式授权且已提交的模型正文按已有 Ctrl+O 路径安全分页展示，不在面板泄露待投内容、双流、自由文本理由、进程标识、宿主路径或密钥。恢复不重跑检查、不假设仍有未交付任务。

Notification SHALL 只在存在相应启用声明且满足真实等待条件时提供一次固定的本地提示，保留原问题或人工审批的选择、输入和焦点，不以脚本输出作通知正文。审批、提问从实际等待开始或最近一次用户交互起算，移动选项、滚动 diff、编辑答案等真实操作重置 6 秒计时，流式消息、重绘与自动布局不重置。回合后的 60 秒空闲提醒要求无草稿、活动面板、新工作和用户交互。用户一旦操作便撤销该次空闲提醒，关闭面板或清空草稿不补发。提示及执行前均须核对同一实例、原等待身份及计时起点。

Notification、StopFailure、Interrupt、SessionEnd、PreModelRequest、PostModelRequest、SubagentStart 和 SubagentStop 的观察状态与安全诊断 SHALL 只保留在本次激活实例中，所有允许的执行模式均不产生 Hook journal 记录、历史游标或最近会话排序更新。恢复或切换后不显示旧观察记录，不以原业务事实推断脚本曾执行。其他事件仍按各自已提交的运行事实及上下文交付规则展示。StopFailure、Interrupt 和 SessionEnd 只反映真实失败、中断及退出原因和观察状态，不改变原终态。PreModelRequest 和 PostModelRequest 须能按请求类型、尝试序号及模型对应，展示可用的耗时与已知用量，未知和不适用不能补零，不显示请求、响应或原生推理正文。无新增 headless 外部事件或控制。

#### Scenario: Show late completion only for its original target
- **WHEN** 先前工具的后台检查在新一轮工具运行期间完成，另一个检查因队列已满被跳过
- **THEN** 分别显示原工具的独立完成与新检查的跳过原因。新操作、当前审批和焦点均未改变，未启动项无运行耗时或进程成功状态

#### Scenario: Explain pending context without leaking it
- **WHEN** 已授权的后台反馈在回合结束后就绪，随后到达合格的消费点
- **THEN** 空闲时可见待投状态但不展示正文、不自行发起请求。只有确认原生提交后才能在相应历史详情看到正文，未交付或作废项无虚构游标或输入召回

#### Scenario: Notify a waiting user without acting for them
- **WHEN** 有对应配置的人工审批或提问连续 6 秒无用户操作，或真实回合结束后无草稿、无活动面板且持续空闲 60 秒
- **THEN** 同一等待只显示一次本地提醒，不要求预审脚本成功。重绘不重复提示，用户可立即回答，已提交或取消的旧等待不再提示

#### Scenario: Suppress stale reminders during real interaction
- **WHEN** 用户在审批第 5 秒滚动 diff，或上轮答复结束后开始编辑未提交的草稿
- **THEN** 审批原定第 6 秒的提示和脚本均不发生，仍在等待且又连续 6 秒无用户操作才可提醒一次。编辑草稿后该轮空闲提示与观察均被撤销，不在第 60 秒或清空草稿后补发

#### Scenario: Keep transient observers out of recovered history
- **WHEN** 原实例曾执行等待提醒及请求观察，也有已提交的工具检查，随后恢复该线程
- **THEN** 原有工具检查按已提交事实展示，等待提醒及请求观察不出现在恢复后的运行记录、历史或最近会话排序中，不生成虚构的历史位置

#### Scenario: Display a request observation independently of the request outcome
- **WHEN** 摘要请求已经成功而后置观察失败，部分 usage 未知
- **THEN** 记录准确标识本次摘要尝试与独立检查错误，未确认用量保持未知，不把摘要改成失败或暗示需要重试

### Requirement: Hook browser state expires with its owning interaction

管理操作 SHALL 受当前面板有效期、会话激活、请求和版本约束。针对单个声明的操作还必须绑定完整声明身份，整份配置重载不得依赖选中行。浏览快照的忙碌信息只对当前管理交互有效。关闭面板后 MUST 停止刷新链并撤销已失效的确认。取消在途请求必须等待实际结论或宿主退役，不能以取消意图代替真实回执。

#### Scenario: Reject stale refresh and operation replies

- **WHEN** 面板关闭再打开、会话切换或宿主关闭后收到旧刷新、旧请求结果或其他激活实例的快照
- **THEN** 不启动额外刷新，不覆盖新选择或插件摘要，不撤销新请求的等待，也不对已退役的操作追加提交

#### Scenario: Refresh and reload without an active declaration

- **WHEN** 当前管理宿主没有任何可操作声明，用户按现有流程确认重载
- **THEN** 允许按当前激活与版本请求一次整份重载，不要求存在当前行，不虚构声明。仅支持浏览的宿主不显示可提交操作，也不发起刷新或管理请求
- **WHEN** 重载期间请求撤销，随后匹配的真实成功回执到达且新快照版本已经前进
- **THEN** 按提交时预期版本识别该回执，按已接受的新快照更新界面和插件摘要。不能把撤销意图当成操作从未发生的证明

#### Scenario: Return through the correct navigation level

- **WHEN** 从插件页进入 Hook 浏览器，存在确认、详情或在途操作时用户按退出键
- **THEN** 按原有优先级处理当前层。只有真正离开浏览器才返回插件页并释放局部状态。普通入口不凭空进入插件页，已确认的声明状态仍正确显示

#### Scenario: Keep real management exclusions

- **WHEN** 正在执行、清理、管理或领取输入，或管理所依据的声明已失效
- **THEN** 过期界面不能授予管理权限。遵守原有受理限制，只有待投反馈时仍保留允许的撤销路径。管理限制不能直接替代会话移交的判据

### Requirement: Child hook review explains the exact observation scope

`/hooks` SHALL 分别显示 SubagentStart 和 SubagentStop 的真实时机、角色匹配、实际字段与命令权限、同步或异步、独立预审、共享期限及无反馈限制。不得显示未授权正文或把观察呈现为可阻断门禁。

#### Scenario: Inspect child event trust
- **WHEN** 用户审查一个按角色匹配的停止声明并返回列表
- **THEN** 能辨别角色范围、终态类别、当前信任与执行限制，清楚任务与结论均不传给命令。浏览不执行脚本，不改变批准状态

#### Scenario: Explain actual execution eligibility
- **WHEN** 查看停止观察的取消行为和两个事件的运行详情
- **THEN** 说明首输入确认和子完成凭据分别确定触发时机。只写入 turn_started 不触发，取消时停止观察只有受限清理资格，离线恢复不补执行
