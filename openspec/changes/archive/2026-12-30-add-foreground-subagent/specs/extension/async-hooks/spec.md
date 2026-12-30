## MODIFIED Requirements

### Requirement: Background checks have separate authority and admission

除 SessionEnd 外的十六类 command 声明 SHALL 允许显式布尔 `async: true`。缺省为同步。只有 PreToolUse、PostToolUse、PostToolUseFailure、UserPromptSubmit、SessionStart 的异步声明允许 `feedback: model`，其余只允许 none。输出不能选择或切换执行模式。异步声明只消费显式预审的当前实例信任，首次触发不弹窗，未受信、拒绝、平台不可用或被停用均零进程。没有同步门禁时，异步项被跳过不阻断交互业务。无交互的 mutation 仍遵循 tool/approval 的信任前检，其他异步观察在无交互宿主跳过。

系统 MUST 在同一操作快照内匹配一次，按同步与异步分流，单事件匹配数按两者合计。只为达到真实触发点的声明冻结一次输入。PreToolUse 只观察原始规范输入 O。送模及详情均标明只检查了该输入，不得声称检查过后续有效参数或取得改写权。UserPromptSubmit 只派发已通过且真实提交的输入。Post 两分支按执行准入和确定结果互斥选择。Stop 只观察已保存的完成候选。SessionStart 的 startup/resume 只在真实首轮 initial 输入批次成功提交后派发。压缩前后共享原事件的身份与披露范围，PreCompact 仅在无需同步检查或其通过决定已 Sync 后且实际摘要调用前获得派发机会。PostCompact 和 SessionStart(compact) 均在已安装 checkpoint 的连续同步检查链结束后首个安全点派发。其余按各自事件的触发条件。异步输入保留事件当时的内容，脚本读取的工作区可能已有后续修改，详情 MUST 说明这一差异。

#### Scenario: Observe without granting permission

- **WHEN** 已预审的异步 PermissionRequest 返回允许，用户已拒绝原候选
- **THEN** 原拒绝保持，工具启动次数为零，不生成第二次审批，异步返回的控制字段仅产生安全诊断

#### Scenario: Never dispatch a rejected input

- **WHEN** 同批两条真实输入只有第一条通过同步门禁且完成提交
- **THEN** 后台 UserPromptSubmit 最多接收第一条一次，不读取第二条或任何附件展开正文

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

## ADDED Requirements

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
