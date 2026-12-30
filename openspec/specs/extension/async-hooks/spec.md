# extension/async-hooks Specification

## Purpose

定义受信命令在后台执行和反馈的条件，让用户在等待检查时继续工作。迟到结果有明确归属，不能追认权限、改变已经保存的执行结果或在空闲时自行发起模型请求。

## Requirements

### Requirement: Background checks have separate authority and admission

除 SessionEnd 外的十六类 command 声明 SHALL 允许显式布尔 `async: true`。缺省为同步。只有 PreToolUse、PostToolUse、PostToolUseFailure、UserPromptSubmit、SessionStart 的异步声明允许 `feedback: model`，其余只允许 none。输出不能选择或切换执行模式。异步声明只消费显式预审的当前实例信任，首次触发不弹窗，未受信、拒绝、平台不可用或被停用均零进程。没有同步门禁时，异步项被跳过不阻断交互业务。无交互的 mutation 仍遵循 tool/approval 的信任前检，其他异步观察在无交互宿主跳过。

系统 MUST 在同一操作快照内匹配一次，按同步与异步分流，单事件匹配数按两者合计。只为达到真实触发点的声明冻结一次输入。PreToolUse 只观察原始规范输入 O。送模及详情均标明只检查了该输入，不得声称检查过后续有效参数或取得改写权。UserPromptSubmit 只派发已通过且真实提交的输入。Post 两分支按执行准入和确定结果互斥选择。Stop 只观察已保存的完成候选。SessionStart 的 startup/resume 只在真实首轮 initial 输入批次成功提交后派发。压缩前后共享原事件的身份与披露范围，PreCompact 仅在无需同步检查或其通过决定已 Sync 后且实际摘要调用前获得派发机会。PostCompact 和 SessionStart(compact) 均在已安装 checkpoint 的连续同步检查链结束后首个安全点派发。其余按各自事件的触发条件。异步输入保留事件当时的内容，脚本读取的工作区可能已有后续修改，详情 MUST 说明这一差异。

#### Scenario: Observe without granting permission

- **WHEN** 已预审的异步 PermissionRequest 返回允许，用户已拒绝原候选
- **THEN** 原拒绝保持，工具启动次数为零，不生成第二次审批，异步返回的控制字段仅产生安全诊断

#### Scenario: Never dispatch a rejected input

- **WHEN** 同批两条真实输入只有第一条通过同步门禁且完成提交
- **THEN** 后台 UserPromptSubmit 最多接收第一条一次，不读取第二条或任何附件展开正文

### Requirement: Background work is bounded and independently accountable

每个激活实例 SHALL 最多同时执行 4 个后台命令、等候 32 项。每项有独立运行身份，绑定实例、线程、来源 revision、事件、真实目标和序位。同一触发按声明顺序提交调度，不用进程完成时间重新排序，异步执行不占用已关闭的同步预算。满载时未接纳项以 `hook_queue_full` 跳过并合并提示，不得阻塞业务或伪造启动。已接纳项受单项超时和只读禁网限制。等待执行、运行、待结算和待送模均有界，不能为每个排队项无限创建等待者。入队仅保留不可变输入和关联，不占运行槽、没有 started。获得槽位后须复查激活身份、取消状态、目标时效及剩余期限，才可进入实际执行准入。取消或过期的队列项直接释放，不能产生虚假启动、运行统计或反馈。

除 extension/lifecycle-hooks 与 extension/model-request-hooks 定义的纯观察外，后台命令只有在对应 `hook_run_started` 确定 Sync 后才可执行。持久化的准入和收口 SHALL 由同一会话写入方在明确安全点串行提交，不拆开业务批次、受保护的检查前缀或 checkpoint 与后续激活的紧邻关系。已接纳的后台进程可以与后续工具、采样并行。进程不得自行写历史或操作 UI。正常失败只影响该次检查，持久化或资源清理不确定按原会话故障规则停止接收。

有严格前置时机的 PreCompact、PreModelRequest，以及依赖当前等待状态的 Notification 不能在时机消失后启动。PreCompact 与 PreModelRequest 仅在各自窗口内可即时取得执行名额时派发。无空槽时按容量跳过，即使队列仍有空间也不等待，不得延迟到摘要或请求发出后补准入。Notification 在用户已作答或等待已取消时作废。纯观察按实例内接纳，其他项的 started 只证明已获执行准入，不保证实际进程已创建。

#### Scenario: Miss a narrow launch window
- **WHEN** 四个后台名额都被占用但等待队列为空，此时即将发起摘要请求，异步 PreCompact 和 PreModelRequest 同时匹配
- **THEN** 两个前置观察均明确跳过，不创建 started，不阻塞摘要，释放名额后不补跑

#### Scenario: Cancel a queued check
- **WHEN** 一条 PostToolUse 已排队但未取得名额时所属实例开始交接
- **THEN** 释放冻结输入，不启动进程或生成 started、finished、模型正文及恢复义务

#### Scenario: Prove that background work overlaps sampling

- **WHEN** 已提交工具结果，后台检查在可控屏障上等待，原调用没有其他同步义务
- **THEN** 下一次采样可以先开始，随后解开的检查仅向原调用归属的详情交付一次结果，不重新打开工具预算

#### Scenario: Preserve a protected interval

- **WHEN** 后台命令在 PostCompact 关闭与 SessionStart(compact) 计划之间完成
- **THEN** 结果等待合法写入点，两个既有批次的前驱关系不变，后台等待不会阻止前台收口

#### Scenario: Saturate without lying about starts

- **WHEN** 运行和排队容量均满时触发另一条检查
- **THEN** 该项无 started、无进程、无模型正文，用户能看到队列已满的跳过原因

### Requirement: Only explicit background context can reach a later request

异步命令不能改变原操作的许可、参数、状态、压缩重点或 Stop 决定。只有明确授权的五类事件在清理确认、I/O 有界、正常 exit 0 后可接收空输出、严格空对象或唯一的 `hookSpecificOutput`，后者仅含正确 `hookEventName` 与非空 `additionalContext`。单项上限 4 KiB UTF-8，禁止 NUL。额外控制、错事件、重复或未知字段、原始文本、未授权输出和非零退出均不得送模。观察模式只提供安全状态。不得将原始双流、脚本生成的 systemMessage 或任意理由转发给用户或模型。

同一激活实例 SHALL 仅保留已确认且未消费的结果，至多 32 项、完整送模包装合计 64 KiB。新结果超出任一待投上限时放弃该项正文，报告 hook_feedback_budget_exceeded，保留已有待投项及原顺序。每个消费点按本次已就绪的准入序号取有序完整前缀，包装合计最多 16 KiB，不等待其他进程，不跨越真实输入的 FIFO 屏障。因单批上限未选入的有序后缀留到下一合法边界。已选前缀中无法在剩余请求空间中容纳的项及其后续选中项整项舍弃并报告 `hook_feedback_budget_exceeded`，不截断，不挤掉真实输入或已承诺的 Stop 反馈，不为它单独压缩。未入队正文不落盘。一次交付 SHALL 把来源和原生内容同批确认，只以已提交事实判重。单项的完整包装若自身超过单次上限，须在进入待投队列前拒绝，不能永久挡住后续结果。冻结本次消费点后才结算的结果只参与以后选择。

#### Scenario: Consume only the allowed structured field

- **WHEN** 两条已信任异步 Post 返回相同上下文，一个 feedback=model，另一个为 none
- **THEN** 只有前者的合法字段可以进入带来源的模型上下文，不把反馈拼回旧 tool output，后者无正文持久化

#### Scenario: Preserve user input under pressure

- **WHEN** 已通过检查的下一条输入能独立通过预算，但加上待交付整块反馈将超限
- **THEN** 保留用户输入，省略不能容纳的反馈并记安全原因，不回退截断正文或增加摘要请求

### Requirement: Delivery uses existing sampling boundaries without waking an idle session

系统 SHALL 在工具批次输出已提交后和下个真实回合已通过的初始输入前消费就绪反馈。在无调用的成功候选进入 Stop 检查或最终提交前，若已有可交付内容且尚有采样额度，允许每 turn 至多一次仅由异步上下文产生的额外采样。该决定与本次 sample、usage、`async_hook_context` 同批，不能另发成功终态或消费 Stop 续轮次数。本次不领取用户追加，不重置原 16 次采样和 64 次工具调用限制。后续拟完成答复仍走正常 Stop。错过决定点或已用完这次续轮机会的结果等待下一合法消费点。

异步反馈 SHALL 不打断流，不伪造输入、触发 UserPromptSubmit、授予权限或主动唤醒空闲会话。仅实际交付的原生内容成为历史。普通回合结束允许同一实例后台工作继续。显式中断在接纳时划定边界，取消该回合此前的关联任务并作废未交付内容。其他回合结果不受影响。此后派发的 Interrupt、PostModelRequest(cancelled) 和已取得确定完成凭据的 SubagentStop 只剩独立清理观察资格。撤销信任、停用或替换来源后禁止新交付。切换及关闭前停止接纳、取消并等待清理，候选实例不继承任务、授权或未交付正文。恢复仅结算已保存前缀，不从磁盘重建待投队列，不重跑命令或自动送模。已结束的任务在无用户输入时仍须按 runtime/input-control 及时结算，结算不会触发新回合。

#### Scenario: Miss the last boundary

- **WHEN** 回合已确定结束才收到反馈，随后用户先提交一条被拒绝的输入再提交一条合格输入
- **THEN** 空闲期间零请求，拒绝输入不消耗反馈，合格输入前只提交一次反馈

#### Scenario: Avoid a feedback loop

- **WHEN** 当前回合已由异步反馈额外采样一次，新反馈又在无调用答复到达时就绪
- **THEN** 不因该反馈再次延长回合，正常执行完成检查，不增加 Stop 计数

#### Scenario: Recover without background execution

- **WHEN** 已有 started 缺失结果，或已有合法 finished 尚未提交原生上下文，或内容已同批交付
- **THEN** 分别结算未知、丢弃未交付正文或精确恢复已交付内容，无额外网络、脚本和重复原生记录

### Requirement: Asynchronous child observations remain local to the parent

两种子观察的异步执行 SHALL 仅持有父实例的有界事件快照与既有执行资格。不得持有子会话或名额，不得写入 Hook 运行日志、生成反馈、唤醒输入或作为补偿依据。关闭或切换时由父实例按原有上限与清理约束收束。派发顺序不保证两个脚本按同序完成，不能以脚本状态推断子任务结果。

#### Scenario: Allow completion during asynchronous observation
- **WHEN** 子已完成，获信任的异步观察仍运行
- **THEN** 子清理和原位置唯一交付不依赖脚本输出。脚本不可造成第二次交付或修改结果，父关闭需等其清理确认

#### Scenario: Never replay observations
- **WHEN** 之前存在子线程启停观察，父会话重新加载
- **THEN** 不重建运行、状态、反馈、通知或历史记录，禁止因完成凭据存在补执行脚本

#### Scenario: Preserve only bounded cleanup eligibility
- **WHEN** 父已接纳中断且当前子刚确认完成凭据，或父实例已停止接纳进程
- **THEN** 前者仅可按原信任、平台和一秒共享期限派发停止观察，不得恢复启动观察或反馈队列。后者不再运行新进程，已启动工作仍由唯一所有者回收
