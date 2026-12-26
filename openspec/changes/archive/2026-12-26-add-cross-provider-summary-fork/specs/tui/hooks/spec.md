## MODIFIED Requirements

### Requirement: Hook trust review is distinct and correlated

支持真实触发审查的同步声明在其事件规定的时机首次匹配且无有效决定时 SHALL 显示独立 overlay，完整展示命令、实际来源、声明匹配范围与当前真实目标、相对执行范围、timeout、读取内容、反馈用途、只读/禁网限制与脚本可变性。真实触发审查默认拒绝，仅提供本会话信任和拒绝。当前激活实例已有精确绑定的信任或拒绝时按其决定处理，不重复弹窗。此处不得提供代批委托。全部异步声明以及 SessionEnd、Notification、StopFailure、Interrupt、PreModelRequest、PostModelRequest 的同步声明只能使用空闲预审取得的信任，不在实际事件发生时请求授权。普通工具批准与 Hook 信任 overlay MUST 互斥，任何按键不得同时消费到 composer 或其他请求。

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
