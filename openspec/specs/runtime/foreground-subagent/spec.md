# runtime/foreground-subagent Specification

## Purpose

规定受限子任务从父调用准入到最终释放期间的运行契约，保证单层前台执行的上下文隔离、累计预算、取消传播和可验证的资源所有权。

## Requirements

### Requirement: The foreground execution tree has one active child

每棵已接管的活动执行树 SHALL 只允许根深度 0 派生深度 1 的单个前台子操作。每个父回合最多四次持久准入，含失败或取消的已准入调用。名额覆盖准备、执行、子结算和清理。前序屏障后才保留名额。父原位置提交前不可再启动后项。每轮可用额度由父回合持有，旧操作的迟到释放不得影响新操作。独立普通分支不共用进程内额度。准入需稳定绑定父调用、子线程、目录、角色与额度。父 started 确认前禁止启动子操作或发起远端请求。

#### Scenario: Serialize delegations
- **WHEN** 父采样产生两项委派
- **THEN** 第一项释放所有子资源并提交父结果后才准入下一项，任一时刻只有一个子操作持有名额

#### Scenario: Refuse recursion and a fifth start
- **WHEN** 子模型尝试再次委派，或同一父回合已有四次准入后又发出合法委派
- **THEN** 前者按未声明工具拒绝，后者原位置返回受限结果。不得消耗新名额、发起子请求或运行对应 Hook

### Requirement: Child input and authority are isolated

子线程 MUST 在同一服务、模型、父回合冻结的推理选择和已核验工作区内，从空历史、固定角色、按值冻结的项目指令与唯一显式任务启动。上下文继承仅支持 none。子请求只可使用四项读能力。两侧原生历史、输入、用量、缓存游标、产物引用、读取证据、调用账本、取消信号和日志必须独立。禁止共享父摘要、推理、Skill、插件、MCP、权限、Hook 反馈、任务清单或队列。不得自动压缩、请求用户或进入普通会话流程。不得通过审批、写入纠错、提示附件或动态工具重新取得未声明能力。

#### Scenario: Freeze sources
- **WHEN** 父已有文件引用、批准、项目指令和排队输入，子启动后又切换下一回合的 effort
- **THEN** 子保持准入时的项目指令与推理选择。父历史、附件、批准和队列均不自动进入子请求。父主动写入任务的字面文字予以保留

#### Scenario: Forbid cross-thread read authority
- **WHEN** 子完整读取一个文件，或一方请求另一线程的产物 ID
- **THEN** 前者不建立父 Write 证据，后者拒绝访问。路径逃逸、目录身份变化和借工作区绕读私有存储均不能放行

### Requirement: Sampling is bounded by local and shared budgets

每个子回合 MUST 在首次保留起的 120 秒与更短上游期限内运行，至多 8 次模型采样、32 个工具位置、131072 个预算 token。父回合所有子采样共用 262144 个预算 token。单次子输出上限取 4096、非零父有效输出限额及已启用窗口的预留输出之最小值。零预留或不满足已选推理约束时准入前拒绝。每次子采样发送前须用完整上下文估算加输出上限预留，两级均须足够。发出后记账取预留和已知归一化输入三项加输出之和的较大者，不重复计 reasoning，不用估算覆盖未知实际用量。

#### Scenario: Account across continuations
- **WHEN** 工具纠错、同一回合追加输入、Hook 续轮或先前子请求断流
- **THEN** 已发出的预留和已准入次数不退回，不重置父额度。发送前撤销的预留可归还，未持久准入不消耗父次数

#### Scenario: Decline unsafe or exhausted work
- **WHEN** 估算不可得、溢出、超过窗口或任一剩余额度，或工具组超剩余位置
- **THEN** 禁止相应新请求或整组执行。父准入前已知累计额度耗尽时拒绝。父已准入但首输入计划预检失败时按启动失败处理，首输入已确认后额度不足时按预算失败处理。禁止换模型、关闭推理、自动压缩或只执行批次前缀绕过限制

#### Scenario: Settle an overrun
- **WHEN** 已提交采样的已知用量超过预留并耗尽剩余额度
- **THEN** 补记差额且不下溢，已有合法终答可返回，需要更多采样的子任务受限结束。父预览额度与子用量独立

### Requirement: Cancellation and cleanup have one owner and one terminal decision

父中断与关闭 SHALL 向子操作传播，子超时只终止当前子操作。自保留起就覆盖资源打开、发布、首输入和采样。最先确立的取消来源决定尚未交付的失败类别，已被接收的终态先等实际结果。接收前取消不启动相应动作，已接纳的持久操作必须等待真实结果。每次子启动最多一次终结和一份完成凭据。必须先停止新增工作、收束活动流和读任务、关闭所有已打开资源并确认清理，才能归还名额。清理和持久状态无法确认时必须阻止后续普通执行，超时不得移交给无主后台工作。

#### Scenario: Interrupt before and after admission
- **WHEN** 父取消发生在 started 接收前，或接收后但子首输入尚未提交
- **THEN** 前者无子线程且归还保留，后者先确认提交状态再关闭已打开资源。没有真实启动就不发启停事件

#### Scenario: Preserve a winning completion
- **WHEN** 子成功终态已被接纳并确认，随后父取消
- **THEN** 保留成功结论，按原序补齐必需配对，父不再采样。晚到的取消、超时或进度不能产生第二份结论

#### Scenario: Keep ownership across shutdown timeout
- **WHEN** 子流或读任务阻塞使首次关闭等待超时
- **THEN** 保留名额、必要句柄及排他所有权，升级中断且允许再次等待同一完成信号。实际退出并完成最终同步及关闭后各资源只释放一次

### Requirement: Sample admission charges both budgets exactly once

两层预算 SHALL 在最终计划就绪后一起判定，每次真正进入一次 Provider 采样操作即扣一次，不受观察开关影响。输入预检、纯内存计划重算及同一采样内部传输重连不重复扣账。超窗、估算错误、整数溢出和任一不足禁止再准入，已发出请求的额度不得因无回包退还。

#### Scenario: Do not charge preflight
- **WHEN** 输入预检与实际发送间发生取消，或上层已进入采样但立即断流
- **THEN** 前者没有已发出采样开销，后者保留预留。两层余额不允许只改其中一层

#### Scenario: Finish at the boundary
- **WHEN** 第八次采样给出完整终答，或合法工具组恰好使用最后一个位置却仍需续轮
- **THEN** 前者正常交付。后者完成本组配对后以预算失败结束，禁止再采样或以早先过程文本冒充成功

### Requirement: A private operation participates in root shutdown

接管前的资源 SHALL 由打开方收束，交接后由子操作唯一关闭。父取消与子期限均须能主动中断独立子连接。关停不得依赖界面读取、进度管道或仅对父连接的关闭。父须等待真实子执行退出和所有收尾结果，才可释放共享根。

#### Scenario: Close a partially opened child
- **WHEN** 父停止与子资源打开成功同时发生
- **THEN** 返回资源只有一方接管并完成关闭。未启动时零模型调用，不触发启停观察

#### Scenario: Interrupt a blocked private transport
- **WHEN** 子连接阻塞并且父连接关闭或进度消费暂停
- **THEN** 子连接收到独立中断，流持续收束，子名额、共享根和必要 lease 保持至实际退出。正常完成与中断并发也只关闭一次

#### Scenario: Cancel before final receipt
- **WHEN** 最后一批子采样已准备好但尚未被持久写入方接收时取消
- **THEN** 丢弃未提交候选，按真实原因关闭，不产生成功终答。若已经接收则等待实际提交结果，不确定要停止后续普通执行
