## MODIFIED Requirements

### Requirement: Runtime activates and invalidates complete Read observations explicitly

Runtime SHALL 只将实际 Read executor 返回、与 invocation/result 匹配的 complete observation 暂存于对应 call slot；只有该组 results 和原生 outputs 均成功 Sync/finalize 后，才允许供后续 sample/turn 的 Write 使用。当前 sample 内尚未回传的观察不得满足 Write 前置条件。

观察表 MUST 由单一 Runtime owner 持有，最多 1024 个规范路径，按完整 Read 的确定提交顺序淘汰；不得使用包级状态、I/O getter 或 worker 完成时间驱动顺序。失败/截断的新 Read、冲突及该路径 Patch/Write 的 accepted started SHALL 使相关旧观察失效，且不能在该 sample outputs 提交后重新激活被后续写入否定的 pending 观察。若实际 catalog 中已有命令执行，其 accepted started SHALL 使整个 workspace 的当前及 pending 观察失效。

Runtime 关闭、workspace/Provider 改变、resume 或 poisoned 状态 SHALL 清空观察。不得从历史恢复、成功 Write 或模型自报字段制造完整 Read 证据。观察仅影响未来工具执行前置条件，不修改已持久化的模型请求历史。

与尚未结算的后台命令重叠的 Read MUST NOT 生成未来覆盖授权。批次开始时冻结是否允许积累证据，即使实际读取之前或原生输出安装之前命令已结束也不补授。

#### Scenario: Do not promote before native durability
- **WHEN** Read result 已 durable 但 outputs Sync/finalizer 失败
- **THEN** 观察不生效且 Runtime 按既有失败/poisoned 契约收口

#### Scenario: Invalidate an earlier pending Read
- **WHEN** 一个 sample 先完整 Read(a)，再成功 Patch(a)，然后提交全部 outputs
- **THEN** 前一个 Read 证据不能在该次提交后重新生效

#### Scenario: Permit a later complete Read
- **WHEN** Patch(a) 之后在同一 sample 又有完整 Read(a)，且 outputs 提交成功
- **THEN** 只有后置 Read 对应的新观察可供下一 sample 使用

#### Scenario: Bound observation memory
- **WHEN** 按提交顺序读入第 1025 个不同文件的完整观察
- **THEN** 淘汰最早提交的路径；被淘汰路径下一次覆盖需要重新 Read

#### Scenario: Invalidate after an integrated command
- **WHEN** 已实际实现的命令调用取得执行准入
- **THEN** 所有旧及 pending Read 证据失效，不解析命令文本推断写入路径

#### Scenario: Do not reuse overlapping observations
- **WHEN** 后台命令运行期间完成完整 Read，结算后模型尝试覆盖同一路径
- **THEN** 旧读取不能授权覆盖。只有结算后新取得且按规则提交的完整 Read 才可采用

### Requirement: Command execution preserves durable ordering and cleanup ownership

Runtime SHALL将每个`process.exec`作为exclusive调用处理：ready batch与Provider finalizer成功后冻结候选并请求approval，matching allow fact与execution started依次成功`Sync`后才可把进程交给executor。前序调用results未durable、approval未收口或started未accepted时不得启动进程；命令result与匹配Provider-native output未durable时不得启动后序调用或下一sample。

execution started是命令副作用接收线性化点。此前取消不得创建进程；此后Runtime与executor的唯一owner MUST即使在turn取消、timeout、approval abort或shutdown下仍持有进程组、stdout/stderr readers与最终done信号，直到终止、wait、输出关闭和cleanup完成。shutdown等待期限到达时可以升级终止手段，但不得释放资源所有权或关闭Session writer；无法确认进程结果 SHALL poison Session，前台按 `outcome_uncertain` 配对收口，已交接的命令以独立的不确定结论收口。

用户主动交接后，原工具位置的 result 为唯一交接回执。Runtime SHALL 在原组输出与预算结清后允许继续采样及接收下一回合，继续持有执行资源和收尾责任。仅转后台成功允许在健康进程仍运行时释放来源回合。尚未交接的执行、取消清理与无法确认的清理均不适用。

#### Scenario: Persist approval and admission before spawn
- **WHEN** 用户批准一个Exec调用
- **THEN** ready、allow fact和execution started按顺序durable后executor才可启动进程

#### Scenario: Cancel an accepted command
- **WHEN** 前台命令 execution started 已接纳后回合取消
- **THEN** Runtime恰好调用一次executor并等待进程组终止、两个输出reader关闭和最终result
- **THEN** turn在cleanup完成前不发布terminal也不接受下一turn

#### Scenario: Keep an Exec exclusive
- **WHEN** 同一sample按顺序包含Read、Exec和Grep
- **THEN** Read完成且result durable后Exec独占执行，Exec result durable后Grep才可准入

#### Scenario: Retain process identity through cleanup
- **WHEN** 前台直接子进程已退出但原组清理尚未结束
- **THEN** process owner保留未回收leader身份，完成组信号和探测后才最终Wait
- **THEN** Runtime仍等待cleanup done且不得提前开启下一turn，回收后的旧PGID不得用于shutdown升级

#### Scenario: Incomplete output cleanup poisons the session
- **WHEN** 直接命令退出后输出reader在排空期限内无法完成
- **THEN** owner关闭自身pipe并等待reader退出，Runtime保存outcome_uncertain并禁止后续Provider或工具副作用
- **THEN** result不能代替cleanup done，尚未Wait的直接子进程仍由唯一owner持有

#### Scenario: Finish the turn without dropping the supervised process
- **WHEN** 一条运行中的命令完成交接和原生配对，来源回合正常返回
- **THEN** 允许下一轮对话，关闭上一轮的普通操作上下文不停止进程。进程仍由当前会话负责，结算不打开新的回合

#### Scenario: Keep execution uncertainty separate from a receipt
- **WHEN** 已交接的命令无法按期完成输出清理
- **THEN** 立即封锁后续副作用并取消阻塞中的当前操作，保留实际清理责任。仅在前缀可信且原生配对已确认时可记录独立不确定结论，不能扩大当前失败回合的提交权限。不重写已确认的回执，不添加第二份模型输出

### Requirement: Command progress is typed bounded and transient

RuntimeEvent SHALL提供命令started、progress和terminal的强类型语义投影，全部绑定当前session/thread/turn/invocation identity。progress SHALL只包含规范化命令摘要、workspace相对workdir、elapsed time、累计stdout/stderr行数与字节数、truncated状态和有界近期输出；payload MUST验证UTF-8与大小，不得包含PID、绝对路径、完整环境、secret、Provider wire、Session record或无界输出。

progress属于宿主瞬态视图，不得写入Session事实源，也不能替代最终tool result。Runtime可以合并或丢弃中间progress以施加背压，但 MUST保持started先于progress、terminal晚于最后已交付progress，且任何progress都不能在turn terminal之后出现。

命令 terminal SHALL 额外携带来自冻结结果的非空 UTF-8 活动摘要。摘要取不超过 4096 字节的完整字符前缀，正文未超限时逐字节一致，完整详情由宿主从已确认历史提供。实时 recent 尾部独立限为 4096 字节。started/progress MUST 拒绝携带结果摘要。摘要不得增加 Session record 或 headless JSONL 词汇，须在对应 result 已持久化并安装后发布，前台终态还须已完成清理。

交接回执 SHALL 以 `backgrounded/user_backgrounded` 关闭一次 Shell 活动，携带冻结回执的有界摘要。该组合不允许其他工具使用，禁止附加退出、执行统计或保存引用。之后的进程观察只经本次激活的独立交互控制流传递，严禁继续向原回合发进度或第二条工具终态。

#### Scenario: Project a frozen result only at terminal
- **WHEN** 命令已完成清理，工具结果已持久化且预览不超过 4096 字节
- **THEN** 终态活动携带相同预览，TUI 无需直接访问 Session 或执行器
- **THEN** started/progress中的result preview字段被strict decoder拒绝

#### Scenario: Project bounded process output
- **WHEN** 活动命令持续产生stdout与stderr
- **THEN** Runtime发布有界typed progress并累计正确的行数、字节数与elapsed time
- **THEN** Session journal不增加progress record

#### Scenario: Reject progress after terminal
- **WHEN** executor在命令terminal或turn terminal后尝试发布输出更新
- **THEN** Runtime拒绝该协议顺序且不把迟到内容交给TUI或headless

#### Scenario: Keep the disclosure when the activity text is shorter
- **WHEN** 包含改写说明的完整冻结回执超过 4096 字节，摘要边界落在多字节字符内
- **THEN** 活动摘要退到完整字符边界。宿主详情仍可阅读完整说明和回执，模型收到原冻结字节，不能把摘要或实时尾部当作历史

#### Scenario: Separate an invocation terminal from its running process
- **WHEN** 回执已持久化，仍有输出到达且原回合即将结束
- **THEN** 已结束的工具和回合不会收到迟到进度。新观察仅更新宿主的同一命令，不改变已冻结的回执
