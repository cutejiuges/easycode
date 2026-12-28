## MODIFIED Requirements

### Requirement: Approval requests are typed Runtime events and suspend the matching call

Runtime SHALL 在适用工具 Hook 的最终候选进入实际询问边界时按 extension/permission-request-hooks 先结算同步 PermissionRequest。只有仍需人工决定的交互式 ask 才产生强类型 `tool_approval_requested` RuntimeEvent。event必须携带稳定Session/thread/turn identity、request与invocation identity、capability、candidate fingerprint、能力对应的相对目标或 MCP 工具身份、封闭的有界presentation、reason和内核提供的decisions；Patch/Write overwrite使用完整diff，Write create使用完整新内容或全新增diff并列出父目录。除了必要的批准展示，不得另带完整base/final快照、Provider wire、workspace绝对路径、secret或可执行回调。

发布event后，Runtime SHALL保持当前turn活跃并等待关联response、interrupt、shutdown 或对应 MCP 资格失效，不建立下一Provider sample，也不启动待审调用或后续调用。event只是宿主投影，不得替代Session approval fact；同一request最多发布一个活动提示。response收口后Runtime可发布不含敏感正文的`tool_approval_resolved`事件，使宿主从overlay转回streaming状态。

presentation MUST 区分 Patch、Write create、Write overwrite、Exec 和 MCP，具有专属 typed constructor、strict decoder 和 validator；混合字段/错误操作与 capability 组合失败关闭。事件只消费已经冻结的展示，不触发文件读取。

仅受信且另获独立委托的用户级同步声明可批准本次 Patch 或 Write，限当前候选一次且不产生会话授权。Exec 如需执行 MUST 逐次取得人工批准。强制人审不可绕过。Hook 决定沿用同一 durable 审批门禁，不发布虚构的请求或等待通知。拒绝与原调用的 denied result 同批，原操作不启动。异步结果不得解决、重开或替换任何审批。

#### Scenario: Suspend on an approval request
- **WHEN** patch policy返回ask并完成候选准备，仍需人工决定
- **THEN** Runtime发布一个typed approval request且保持turn active
- **THEN** response到达前没有Patch execution started、下一sample或turn terminal

#### Scenario: Keep approval presentation Provider-neutral
- **WHEN** 相同typed patch分别来自Anthropic Edit和OpenAI apply_patch且需要人工决定
- **THEN** TUI消费相同RuntimeEvent payload而无需解析任一家native item

#### Scenario: Project a new file approval
- **WHEN** 两家 Provider 分别提出相同 Write create 候选且需要人工决定
- **THEN** 宿主收到等价的创建展示、目录清单和 identity，无需解析 Provider item

#### Scenario: Reject a mixed presentation
- **WHEN** approval payload 把 create 与 overwrite 字段混合或 capability 不匹配
- **THEN** 构造/解码失败，不能产生可批准请求

MCP 审批 SHALL 只对已完成输入验证与准入准备的候选发布，包含完整安全参数、声明来源、真实服务与工具、实际作用域和有序的本次选择。不得启动 PermissionRequest 或以服务可用性作为人审结果。关闭提示时须区分真实答复、自动失效与中断。

#### Scenario: Correlate one MCP prompt
- **WHEN** 已发布的 MCP 审批与服务失效同时收到用户答复
- **THEN** 只接纳一个终态并撤下原提示。若失效先到，以失效来源拒绝，若答复先到，保留真实决定并在发送前重验资格

## ADDED Requirements

### Requirement: MCP control is private to one idle interactive activation

交互管理 SHALL 通过强类型 `manage_mcp` 请求与关联回执确认依赖准备、更新、采集本地快照、连接、刷新工具、共享、撤销或断开。请求只允许操作身份、目标引用、预期代次及适用的确认引用，不能携带命令行、工具定义或连接对象。阅读审查内容不长期保留空闲许可。操作必须与输入接纳、切换会话和其他管理动作互斥，发布时重新检查取消、激活、目标与代次。浏览不改变执行状态。不得把管理命令转发到 headless、模型、会话历史或工具审批通道。

共享候选 SHALL 由宿主从当前视图的项引用生成，仅容许同一服务的可用、不重复、非空选择。候选绑定选中的原始身份与定义摘要、激活与实际模型目标、服务实例、发现与通知代次、该服务选择代次及全局共享代次。按替换后的集合核对两家冲突、条数及实际字节，发布时再次核对代次并一次替换。确认不能携带可替换的工具定义。一个服务的变动可以使过期的管理候选失效，不能撤销另一服务已生效的独立权限。模型目标须区分 Provider、模型、实际端点和凭据所属配置实例。仅在内存比对目标身份，展示同名不代表同一目标，禁止将密钥作为权限标识写入提示、指纹或历史。

#### Scenario: Serialize explicit refresh operations
- **WHEN** 健康连接在首次发现后显式刷新，期间再次触发刷新，随后另一轮已开始时收到旧发布回执
- **THEN** 一次只有一个发现操作。新轮核对自身操作身份、连接和通知代次，不继承上一轮的选择或授权，拒绝重入和旧回执

#### Scenario: Lose the idle slot while reviewing
- **WHEN** 用户正在查看连接候选，新的输入先被接纳，用户随后提交旧确认
- **THEN** 拒绝该管理动作，不启动、不发布共享，也不打断已接纳的输入

#### Scenario: Reject a manufactured management request
- **WHEN** 请求重用先前实例的确认，附带替代参数或来自 headless
- **THEN** 不能修改任何服务状态，调用与审批路径也不接受这项请求

#### Scenario: Serialize replacements across services
- **WHEN** 两份共享复核基于同一个余额产生，前一份已发布，另一份仍引用旧的全局共享代次
- **THEN** 后者不得直接发布，需重新计算并复核。原先有效集合不丢失，旧选择替换时只计算最终份额

#### Scenario: Bind sharing to the actual model destination
- **WHEN** 已有共享后切换到显示名相同但端点或配置实例不同的目标
- **THEN** 旧确认与共享资格均失效，原有历史仍按原生规则处理。新目标在单独审阅前不能取得该工具目录

### Requirement: Dependency preparation cannot implicitly grant startup or tool access

每个交互激活实例 SHALL 同时只持有一个依赖准备或更新操作。仅空闲普通模式接纳，更新须在对应服务断开后进行。确认须匹配动作、来源、精确声明、工具链、准备权限和候选代次，建立连接需另外确认运行对象与资料范围，不能互换或重复消费。仅本地浏览时禁止运行版本探针或查询远端。包查询与下载必须在准备授权接纳后开始。准备事件只携带有界阶段、数量、大小与安全原因，不进入模型、Session 或工具审批通道。

本次依赖准备 MUST 仅由宿主包源适配器持有受限出站能力。准备进程完全禁网。仅给 npm 的固定求解适配器授予任务专属的匿名管道，uv 读取任务专属只读索引。安装步骤使用锁内只读制品，不能查询包源或继承元数据管道。各阶段不接触工作区资料。取消先停止接纳，取消上游请求并关闭查询管道，保证阻塞的读写可以结束。等处理者、进程组及管道收尾后再回收准备卷和暂存，不得向服务或下一任务传递旧权限。

每次接纳 SHALL 单独取得并归还空闲许可。取消和发布必须有唯一接纳顺序。发布前失效或取消不得发布候选。已接纳发布必须取得确定结果，无法确认时禁止启动。迟到回执不能重新连接、替换有效集合或重获焦点。关闭、交接及超时须保留对进程、网络请求、管道、只读视图、配额和暂存目录的清理责任，确认完成前不得复用。只有实际依赖与原确认绑定一致的入口可以启动。运行时仅有执行身份变化、模型内容不变时，不得污染工具定义或内容指纹。

#### Scenario: Cancel while a package is being prepared
- **WHEN** 下载或解析在途时关闭面板且取消先于发布接纳
- **THEN** 停止新网络与进程操作，当前所有者等待清理完成。旧回执不能发布候选、启动服务或提交用户输入

#### Scenario: Retire the private channel with its owning operation
- **WHEN** 元数据处理者或求解器正阻塞时取消操作，处理者或进程在面板关闭后才结束
- **THEN** 撤销通道并唤醒读写者，旧答复不能进入新任务。清理未结束时保留所有权及预留，不允许因此发布、启动或重复使用资源

#### Scenario: Reuse content without inheriting authority
- **WHEN** 已核验包可用，用户重复提交准备确认作为启动许可，或用旧实例的连接确认授权重启
- **THEN** 两次均被拒绝。新确认只准许对当前实际入口的一次连接，目录共享与工具调用仍需各自决定

#### Scenario: Retire an unpublished package connection
- **WHEN** 新包握手已完成但发现时清单失效，或完整发现后选择切换未能取得预期代次
- **THEN** 不发布该连接，不覆盖已选关联，原所有者负责退役。旧副本也不能自动启动

#### Scenario: Preserve a committed result after late cancellation
- **WHEN** 本地缓存提交已被接纳，此时应用开始退出
- **THEN** 明确取得该次提交的结论并完成清理，不把已确认副本报告为未发生，也不启动服务或向下一实例转交权限

### Requirement: An operation can lose but never gain dynamic tool eligibility

每个普通操作 SHALL 在实际接纳输入时冻结当前模式、模型和已共享选择的上界。排队期间不提前取得授权。入口、运行时、脚本或已绑定制品失效时撤销未来执行资格。每次采样从中排除已失效服务，规划、预算预检、实际请求、归并和调用验证须使用同一份快照。发送前发现失效只能重新选择与预检，不能重复提交输入、运行 Hook 或重复摘要。发送后保留原解码证据，阻止尚未接纳的失效调用。后续工具、Stop 和异步续轮不能偷偷加入新工具。Plan、headless 和独立摘要均不附加 MCP，摘要仍禁止选择工具。

App 持有的活动绑定 MUST 独立于面板复核来源。准备和启动前、发现发布、共享、每次适用采样的预检，以及调用询问、答复接纳和派发前，按原授权检查相应对象。只核对已有资格，不能自动接纳新配置。操作所有者在锁外完成必要 I/O，回到接纳边界核对激活、操作、绑定与代次。失效先于接纳时，迟到成功无效。没有有效绑定时不因此扫描配置或缓存。来源替换、同名冲突、执行身份变化或原授权无法核实时，撤销相应的后续资格。已经发送的 RPC 仍按原连接结算，不能转移给同名服务。

#### Scenario: Revalidate after the panel closes
- **WHEN** 面板已关闭，首个模型请求已发出，原服务配置被同名文件替换。旧检查结果晚于撤销到达
- **THEN** 原采样按冻结定义归并。已撤销资格不复活，未发送的 RPC 不执行，下一采样不再携带相应声明。已发送的 RPC 不补发

#### Scenario: Revoke after a model request was sent
- **WHEN** 已请求模型，服务目录撤销，模型返回一项原本合法的调用及内置调用
- **THEN** 按请求时目录解码，原调用得到 `mcp_definition_changed` 或 `mcp_unavailable` 而无 RPC，独立内置调用仍可按序完成，续轮去掉被撤销的声明

#### Scenario: Observe invalidation before the UI receives it
- **WHEN** 服务已经发出变更且连接边界已撤销资格，用户界面尚未收到提示，恰有待确认或待发调用
- **THEN** 以接纳顺序判定资格。失效先于答复时只关闭对应审批。已批准且 started 已确认时仍须证明同一绑定有效才可发送，不能等待同名重连

#### Scenario: Recheck before dispatching a prepared request
- **WHEN** 已有一次输入提交和预检，模型请求尚未发出时服务失效
- **THEN** 只重新计算有效声明和预算，模型未收到失效工具，用户输入与已完成的检查各出现一次

### Requirement: Execution admission and possible delivery are separate boundaries

MCP SHALL 在原生 sample、用量与完整 ready 组同批 Sync 后才准备审批。在 `allow_once` 单独 Sync 后方可接纳 started，started Sync 后才可接纳 RPC。尚未询问时无资格或预算不足均直接结算，先前允许但尚未接纳 started 时失效以 `cancelled_before_execution` 关闭。已接纳 started 后必须取得确定提交结论。最后发送接纳须在连接所有者处同时核验同一实例、定义、选择、通知代次和取消状态。能证明零发送时只结算一次未执行结果。可能已发送而无可信终态时 MUST 以不确定结果停止后续执行，在持久化健康时先结清其余调用及有序配对再提交失败。持久化或关联不确定时保留已知前缀并停写，不得自动重放。

#### Scenario: Interrupt after execution admission
- **WHEN** started 已 Sync，取消在发送接纳前获胜，另一次取消在写出部分请求后获胜
- **THEN** 前者以 `cancelled / mcp_cancelled_before_send` 确认未发送且只结算一次，后者结算为不确定并停止后续准入，两次都不重试

#### Scenario: Fail a durable admission
- **WHEN** 批准或 started 的写入无法确认
- **THEN** 不得发送 RPC，也不得把未确认事实当作可继续对话的成功证据

#### Scenario: Invalidate after dispatch without losing the reply
- **WHEN** 已接纳实际调用发送，服务随后发出变更并在原截止前返回合法的同 ID 结果
- **THEN** 原调用只结算一次，后续准入已撤销，不能用通知制造失败、改写关联或再次派发

### Requirement: Each chat owns the retirement of its services

激活实例 SHALL 独占服务资源，切换失败不得泄漏或转移连接。接纳交接后原实例退出，新实例从未连接开始。回滚、关闭或强制取消须先阻止接纳并解除在途等待，再按原提交次序收尾。超时必须保留唯一清理责任与最终结果，不能用停止等待冒充已清理。

#### Scenario: Shut down during a pending call
- **WHEN** 退出时服务阻塞，聊天的同步等待期限已到
- **THEN** 取消与退役继续完成，直到最后一个受管任务和进程回收后才确认清理，不能提前借给下一会话

### Requirement: A snapshot has exactly one retirement owner

用户确认本地范围后，宿主 SHALL 在空闲许可内采集只读快照，每次激活最多一个未启动快照候选。采集不允许下载和启动服务，接纳本地操作后最多 120 秒。等待用户审阅期间不持有调度许可。审批前须复核真实卷与资料摘要，将本次候选在连接接纳时一次转给连接所有者。取消、离开或目标变动必须撤销未消费候选。卷标、口令、清单和未批准的资料内容不得进入记录、进度或错误。

关闭 SHALL 先停止准入及使用者，再关闭句柄，核实设备与使用凭据，卸载自有卷并清理暂存，最后释放预算并报告完成。超时或卷忙不能丢弃责任。禁止按名称操作陌生设备、强制卸载无归属证明的卷或给后续实例复用。崩溃残留只能在显式管理时按私有归属与独占凭据处理，恢复会话不能重挂载。

#### Scenario: Cancel while reviewing a local snapshot
- **WHEN** 快照已完成但用户在启动前退出，稍后到达旧确认
- **THEN** 原宿主撤销候选并完成卸载。服务未启动，网络、工具调用和共享资格均未授予，已验证的离线包保持可用

#### Scenario: Retire a busy mounted view
- **WHEN** 停止时进程仍持有视图且卷忙，宿主等待已超时
- **THEN** 不发布清理完成、不释放原有预留、不转交卷。使用者退出后按真实身份完成卸载与清理，归属不明时不得擅自卸载

### Requirement: Runtime progress has no durable authority

Runtime SHALL 复用进程内事件信封和既有工具 started、terminal 顺序，为交互 MCP 提供专属数值事件 `mcp_call_progress`，使用强类型构造、严格解码和验证。`EventToolProgress` 仍只允许 Exec。新事件绑定当前 session、thread、turn，载荷只允许已开始且在途的 MCP invocation、当前数值及可选总量。单调用只保留最新值，生产者不等界面消费，取消或接纳终态先撤销进度资格并丢弃待发值。不得混入消息、令牌、工作目录、流计数、输出或退出信息。不得改变截止、审批、预算、结果、历史或 Hook。headless 不生产，意外收到须拒绝且不产生外部消息。

#### Scenario: Prevent a progress callback from resurrecting an operation
- **WHEN** UI 阻塞时进度连续到达，随后接纳终态，旧回调在下一调用开始后才运行
- **THEN** 不阻塞协议读取和持久结算，不发布过期数值或第二份终态，下一调用不继承先前进度

#### Scenario: Keep Shell and MCP progress contracts separate
- **WHEN** 将 MCP 的 invocation 放入命令进度，或在 MCP 进度中混入命令输出，或在 started 之前发出数值
- **THEN** 严格校验或运行态关联拒绝该输入，无进度展示、历史记录或 headless 消息，原有 Shell 行为不变
