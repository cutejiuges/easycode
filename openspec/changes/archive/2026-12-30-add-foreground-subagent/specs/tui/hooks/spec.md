## MODIFIED Requirements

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

## ADDED Requirements

### Requirement: Child hook review explains the exact observation scope

`/hooks` SHALL 分别显示 SubagentStart 和 SubagentStop 的真实时机、角色匹配、实际字段与命令权限、同步或异步、独立预审、共享期限及无反馈限制。不得显示未授权正文或把观察呈现为可阻断门禁。

#### Scenario: Inspect child event trust
- **WHEN** 用户审查一个按角色匹配的停止声明并返回列表
- **THEN** 能辨别角色范围、终态类别、当前信任与执行限制，清楚任务与结论均不传给命令。浏览不执行脚本，不改变批准状态

#### Scenario: Explain actual execution eligibility
- **WHEN** 查看停止观察的取消行为和两个事件的运行详情
- **THEN** 说明首输入确认和子完成凭据分别确定触发时机。只写入 turn_started 不触发，取消时停止观察只有受限清理资格，离线恢复不补执行
