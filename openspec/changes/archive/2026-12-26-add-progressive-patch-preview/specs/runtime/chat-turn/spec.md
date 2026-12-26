## MODIFIED Requirements

### Requirement: Runtime events carry stable Session identity

Session-bound Runtime SHALL 在接受 turn 前获得有效的 `session_id` 与 `thread_id`，并为每次新 turn 分配新的 `turn_id`；同一 turn 消费的自动输入共享该标识，但每条输入保持独立 InputID。该 turn 产生的 `turn_started`、assistant 语义事件、临时 Patch 草稿和唯一终态事件 MUST 携带相同的 session/thread/turn 标识；Provider 产生的语义 payload 不得自行决定或覆盖这些标识。进程内 RuntimeEvent SHALL 使用唯一当前强类型 kind/payload，不携带 format version，也不提供 JSON decoder；headless adapter 仅将外部协议声明的内容单向投影为 JSONL v1。Runtime MUST NOT 接受包含未收口 interrupted-tail turn 的恢复计划；应用必须先 durable 记录对应失败边界。

#### Scenario: Decorate a successful turn
- **WHEN** Runtime 在一个 root thread 中执行成功文本 turn
- **THEN** 从 `turn_started` 到 `turn_completed` 的全部事件携带相同 session/thread/turn ID
- **THEN** 下一 turn 保留 session/thread ID 并获得不同的 turn ID

#### Scenario: Decorate a failed turn
- **WHEN** Provider 请求失败、取消、timeout 或协议错误结束 turn
- **THEN** `turn_failed` 与此前事件携带相同 session/thread/turn ID

#### Scenario: Reject an unresolved resumed turn
- **WHEN** 应用尝试用仍包含 interrupted-tail 活动 turn 的恢复计划构造或调用 Runtime
- **THEN** Runtime 在启动 Provider 或分配新 turn ID 前拒绝该状态

#### Scenario: Project an external version at the adapter
- **WHEN** JSON 模式的 headless adapter 接收已验证且需要映射到外部协议的当前进程内 RuntimeEvent
- **THEN** adapter 生成带 `version: 1` 的外部 JSONL 对象，而内部 event 保持无版本强类型值

用户输入 committed 事件 SHALL 携带已保存正文、InputID 和实际 turn identity；仅在对应输入 Sync/finalize 后发布，不能由队列 admission 推断。

## ADDED Requirements

### Requirement: Patch draft snapshots have temporary sample identities

普通采样 SHALL 通过当前语义通道传递强类型 `patch_draft_updated`。Provider 只能交付尚未绑定宿主身份的快照，Runtime 绑定真实回合和当前采样，关联控制项沿用启动请求身份。载荷 SHALL 具有采样序号、临时草稿序号、累计输入字节数、生成中或已收齐阶段、路径、带方向及间隔标记的单行片段和省略标记。首行不得声明前置间隔，带间隔的快照必须标省略。不得填入保留的 item/call 标识、预分配工具调用身份或生成推理块与原生项绑定。

同一采样首次出现的序号从零连续分配。单份草稿从生成中开始，首次计数可以为零，零计数不得携带内容。生成中计数须递增，唯一的等量例外是一次性撤下此前已显示的目标。凡从有路径变为无路径，必须同时清空片段和省略标记，此后即使计数增加或收齐也禁止恢复内容。同一序号确认路径后不得切换成另一非空路径。仅允许一次非零、不回退的收齐，同计数收齐只能改变阶段，不得修改路径、片段或省略标记，收齐后禁止更新。收齐仅表示该原生项已通过完整解码。内部事件 MUST 严格验证当前字段、组合、编码预算与作用域，拒绝未知、重复、缺失字段、null 和非法顺序。快照必须带有效时间戳，不能携带压缩身份。直达事件与控制项均须验证，队列交付及读取的可写载荷须互相隔离。

#### Scenario: Bind interleaved updates to a later sample
- **WHEN** 采样 0 提交后同轮追加输入，再在采样 1 交错生成两份草稿
- **THEN** 两者都绑定采样 1，序号可从零重新开始，输入提交不推进采样。重复读取控制项或修改已交付副本不影响另一读取

#### Scenario: Allow only a one-way retraction at the same byte count
- **WHEN** 一份已显示路径的生成中草稿收到同计数、空路径、空片段且无省略标记的替换
- **THEN** 该次撤下合法。再次同计数更新生成进度、同计数改写内容或撤下后恢复任何目标均按内部协议错误处理，其他草稿不共享该状态

#### Scenario: Retain target and content across collection
- **WHEN** 已经显示 `a.go` 的草稿收到同字节数的收齐快照，或在计数增长的更新中收到 `b.go`
- **THEN** 同计数收齐只允许阶段变化。改写内容、调换方向、抹除间隔或更换目标均属协议错误。不同序号可合法指向同一路径

#### Scenario: Reject an invalid internal producer
- **WHEN** Provider 越权填入会话或非零采样、在规划模式发草稿，或送来超限、乱序、计数回退、收齐后再更新的内部事件
- **THEN** Runtime 按流协议错误取消并排空，不发布违规载荷，不提交该采样，不把内部契约错误当作可忽略的展示裁剪

### Requirement: Patch drafts retire without entering tool settlement

草稿 SHALL 与正文和推理同属高频临时展示。生产端和控制端 MUST 复用已提交的上下文、缓存与用量快照，不逐次重建窗口、计算指纹、刷新状态观察或写日志。复用有界队列、取消排空和唯一终态，不增加请求、重试、后台所有者或独立完成等待。

Runtime SHALL 校验已接收的草稿序列，Provider 成功终态到达时，已开始的草稿必须均已收齐。未产生草稿无需补发，不以展示数量推断正式调用。取消后抑制向宿主转发新草稿，保留原有终态选择。对宿主而言，首份草稿开启待结算状态。匹配的采样提交或携带当前采样结论的失败 SHALL 结算一次，即使未收到收齐更新也无需等待。仅隐藏内容、收齐或撤下路径均不结算。未结算时直接收到成功回合终态，或收到缺失当前采样结论的失败终态，属于协议错误。异常闭流只能清理显示，不能合成提交或失败记录。输入提交不能替代采样提交。草稿不得进入 Session、原生历史、请求、工具结果、诊断、恢复或压缩来源。完整原生提交、用量与全部就绪事实仍须同批持久化并成功完成原生安装，工具调度、工具 Hook、候选读取和审批才可开始。任何需要批准的修改 MUST 以最终有效参数和真实基线生成完整候选，仍受完整展示预算、授权、执行准入和执行前重验约束。

#### Scenario: Pause before sampling finishes
- **WHEN** 已出现可读草稿，先暂停参数，再在单项收齐后暂停整个响应
- **THEN** 两个时点均无该采样的已提交调用、工具 Hook、目标读取、审批、工具输出或执行。正常提交后先结束临时展示，再发布正式工具活动

#### Scenario: Discard a closed item if the response breaks
- **WHEN** 原生项已收齐，随后在 Messages 终态前断流、Responses 发出失败事件，或同批后续调用违反回合内身份唯一性
- **THEN** 该采样的所有草稿撤下，整组均不进入工具准备或执行。不得重放已发送请求或以预览为由切换传输，先前已提交的其他采样不受影响

#### Scenario: Keep rewritten approval authoritative
- **WHEN** PreToolUse 将原调用的路径和内容改写，或最终完整 diff 超出审批预算
- **THEN** 仅改写后实际用于执行的候选可进入相应批准流程，超限不能借截断草稿获批。原生历史仍保留原调用，拒绝、冲突、已授权及恢复路径不重复执行

#### Scenario: Resolve failures without a second terminal
- **WHEN** 发布受背压时取消、流提前结束、提交失败、Sync 结果不确定或持久化后宿主投影失败
- **THEN** 释放展示并保留真实采样的未提交、结果不确定或已持久化结论，既有清理责任、失败边界及终态数量不变，后续操作不继承草稿

#### Scenario: Keep an accepted completion during cancellation
- **WHEN** Provider 已依次送入收齐事件与成功终态，Runtime 因取消未向宿主转发收齐，但实际采样完成持久化并发布提交
- **THEN** 宿主凭采样提交清除生成中的草稿并只推进一次，后续工具失败或回合取消不再结算这次采样

#### Scenario: Keep fragmentation outside committed state
- **WHEN** 固定历史与提交边界，改变合法输入的增量数量，分别不中断续写和重启恢复
- **THEN** 规划、有效历史投影、原生大小估算及状态快照构建次数不随草稿刷新增长。等价传输条件下续写的 canonical bytes、原生项顺序、调用配对和缓存指纹一致，恢复不重新生成草稿
