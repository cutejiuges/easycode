## ADDED Requirements

### Requirement: Only the current interactive host can request one foreground stop

交互宿主 SHALL 通过唯一有序控制入口提交 `stop_foreground_subagent`。每条命令具有独立请求 ID 和封闭的强类型目标，目标恰好包含会话、直接父线程、父回合、父工具调用的本地身份和子线程。工具调用使用 EasyCode 分配的调用 ID，不允许使用服务端调用 ID、任务名称、显示序号或列表位置寻址。构造、解读与校验 MUST 拒绝无效身份、父子相同、无关字段及其他类型夹带的停止目标。当前交互实例的控制资格由宿主绑定，不能由调用者传入文字声明。外部 headless、模型工具、Hook、普通用户文本和历史读取均无提交权限。

当前控制所有者 SHALL 沿用原请求去重、关闭和交接顺序。仅当宿主仍有效、直接父回合仍活动、未进入中断或封锁且本项已准入并可取消时，允许接纳一次。最后核对提交者与宿主的撤销信号后决定是否接纳。接纳前取消无控制效果，接纳后提交者取消不撤回决定。命令不进入输入队列，不分配新输入或回合，不授予权限，不写命令记录。

成功时 SHALL 在发出本项取消信号后返回同一请求的 `accepted` 和 `stopping`，只证明已请求取消。沿用有序输出的背压，宿主正常消费时不得等待子流、存储或清理结束才应答。方法返回与控制流中的同一决定不得被当成两次动作。新拒绝码 `subagent_mismatch` 及固定英文提示 `foreground subagent is no longer available to stop` MUST 只用于本命令，不能借任何外部命令的回执输出。

#### Scenario: Stop a child through its live parent
- **WHEN** 交互实例对本轮已准入的 Explore 提交有效请求，子连接的关闭被阻塞
- **THEN** 宿主仍能取得关联的停止回执。此时没有已停止的结论，查询、同伴的控制和父回合中断仍可处理

#### Scenario: Reject inactive and mismatched work
- **WHEN** 没有活动回合且收到有效形状的目标，或当前会话、直接父线程、父回合与目标不符
- **THEN** 前者拒绝为 `no_active_turn`，后者拒绝为 `turn_mismatch`。禁止寻找名称相同的替代项、加载历史子线程或取消当前父回合

#### Scenario: Reject a stale child or a repeated request
- **WHEN** 仍在处理或近期去重范围内的请求 ID 重复，或以新请求 ID 指向当前回合内不匹配的调用与子身份、未准入项、已请求停止项、已失效项或正在等待交付的项
- **THEN** 重复请求沿用 `duplicate_request`。父仍可执行时，无可停止的匹配项返回 `subagent_mismatch` 和固定英文提示。即使旧请求 ID 已被淘汰，也不得对已受理的目标重新执行取消。无输入变化或子任务重启

#### Scenario: Order against caller cancellation and retirement
- **WHEN** 提交者在接纳前撤销请求，或在接纳后放弃等待，或原实例已开始关闭、交接或被替换
- **THEN** 提交在接纳检查时已撤销，沿用提交取消错误并清理本次登记，不发布控制回执或触及目标。接纳后原实例仍完成一次确定的接纳决定与清理。退役后不得重新接纳或转发到新实例

#### Scenario: Keep the action private to interactive chat
- **WHEN** 非交互调用者直接提交内部命令，或 stream-json 输入试图使用该操作，或提交混合其他类型载荷的目标
- **THEN** 在执行前拒绝，沿用相应入口的无效请求处理。外部协议及一次性输出均不新增事件、字段或操作。内部命令的回执不可投影为外部事件，现有命令的拒绝回执及 `input.discarded` 夹带该拒绝码也不能通过编码校验

#### Scenario: Resolve a stop against a retiring parent
- **WHEN** 父已处理整轮中断但还在清理，或本项停止先获接纳之后宿主关闭
- **THEN** 前者在父未封锁且会话仍开放时拒绝为 `no_active_turn`。后者保留确定的提交结果，关闭可以停止向已退出界面转发，但仍须排空控制输出、等待资源释放。不能因回执不可见重发或推断子结论

#### Scenario: Recheck an unavailable target at admission
- **WHEN** 合法请求到达仍在执行的同一父回合，但当前没有可用的委派执行树，或核对期间目标进入清理、宿主已停止或批次封锁
- **THEN** 无可匹配目标时拒绝为 `subagent_mismatch`。观察到宿主关闭或执行封锁时分别按 `session_closing` 或 `session_failed` 拒绝。不得为匹配目标创建执行树、打开连接、加载子日志或递交父停止
