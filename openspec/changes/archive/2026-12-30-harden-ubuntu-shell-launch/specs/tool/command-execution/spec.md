## MODIFIED Requirements

### Requirement: Linux foreground execution preserves the shared approval contract

在具备所需隔离能力的 Linux amd64 和 arm64 上，系统 SHALL 允许普通非特权用户通过现有 `process.exec` 执行一次性、非交互的前台命令。Anthropic 的 `Bash` 和 OpenAI 的 `exec_command` 继续使用各自原生输入与结果。两者 MUST 共享相同的权限、工作目录、时间、输出和恢复语义。同一执行模式下，平台与实际可用性不得改变工具名称、参数、顺序、描述、稳定前缀或缓存指纹。

Linux 执行候选 MUST 绑定实际使用的 Linux 隔离策略和环境策略。相同有效参数、策略与预算产生相同审批指纹。不同平台策略的批准不可互用。系统 MUST 继续逐次人审，只有关联批准和执行开始分别持久化成功，才可为该调用启动执行辅助进程。审批只对该调用有效。命令支持不得放开 Linux Hook、Git 审阅子进程或无交互执行。

当 Ubuntu 启用非特权用户命名空间限制时，所需能力 MUST 包括受信任的配套安装和在发行版默认安全配置下已核验的分阶段强制隔离。只有 CLI 宽授权、存在系统辅助工具或单独探测成功都不满足要求。不得为本次调用加载规则、增加授权或借用外部程序的权限。无需额外授权的 Linux 环境继续使用原生隔离条件。执行路径须在创建受控进程前唯一确定，不能通过当前目录、PATH、用户配置或模型输入指定。无法确认条件时拒绝，禁止尝试其他路径。

#### Scenario: Approve the same foreground task through either provider

- **WHEN** 在具备所需能力的 Linux 主机上，两家协议分别请求在工作区子目录执行同一条合法测试命令，用户各批准一次
- **THEN** 每次均按最终命令、相对目录、超时、权限和已冻结输出额度审批，分别只执行一次，各自收到与原生调用身份匹配的唯一结果
- **THEN** 更换工作区绝对路径不改变等价候选指纹，改用另一平台的隔离策略会改变指纹，旧响应无法授权执行

#### Scenario: Keep denied or uncommitted actions free of process effects

- **WHEN** 用户在审批期间拒绝或中断、无交互调用缺少批准、审批响应过期，或批准与执行开始中任一项未确认提交
- **THEN** 不启动本次命令的辅助进程和用户进程，旧响应不得替换活动决定，未确认提交遵守原有失败关闭规则
- **THEN** 无匹配 Hook 的无交互调用仍以 `approval_required` 拒绝，没有交互提示或新授权入口

#### Scenario: Keep independent launchers unavailable

- **WHEN** Linux 上普通前台命令可运行，但调用命中必须执行的同步命令 Hook，或宿主请求工作区 Git 审阅
- **THEN** 仍按各自平台与信任规则拒绝不受支持的执行，不能改由前台命令启动该脚本或 Git 子进程，不能略过阻断性检查

#### Scenario: Preserve read-only mode and the separate execution gate

- **WHEN** 处于只读 Plan 模式，或普通模式已批准但在执行开始接纳之前确认取消
- **THEN** 前者不向模型提供命令入口，后者保留批准事实并返回 `cancelled_before_execution`。两者均无进程副作用
- **THEN** 若执行开始已接纳，只在提交确认后按现有契约派发一次。此时已取消的调用不得放行用户命令

#### Scenario: Preserve native capability and reject incomplete managed installations

- **WHEN** 同一调用分别获准在无需额外授权的原生 Linux、使用默认安全配置且整条执行链已验收的受限 Ubuntu 和只有 CLI 宽授权的受限 Ubuntu 上执行
- **THEN** 前两者在其余条件满足时各执行一次，后者在确认零执行后返回 `sandbox_unavailable`。工具定义、权限决定、稳定前缀和恢复规则相同，普通聊天不依赖检查结果

#### Scenario: Keep one execution path when setup is unavailable

- **WHEN** 已有批准和执行开始记录，但唯一选定的隔离链在准备时被拒绝，另一个系统工具存在、曾成功运行固定测试或命令可在宿主直接执行
- **THEN** 在确认零命令和清理完成后按现有契约报告隔离失败。不启动另一工具、随包副本或裸 Shell，不复用旧许可或补发命令
- **THEN** 禁止省略网络或进程隔离、放宽系统调用过滤、映射宿主根或额外子挂载来争取成功。取消、超时和清理不确定仍按原有优先级处理

## ADDED Requirements

### Requirement: Preparation authority never reaches a user command

受限 Ubuntu 上系统 SHALL 在创建用户命名空间前进入固定的非特权准备入口，验证本次真实父子关系、可执行对象、身份、通道、来源和有效策略。仅在确认准备授权已收缩、实际隔离满足原 Linux 契约后才可放行。命令和后代 MUST NOT 继承准备授权、取得新的命名空间权限、操作控制端或再进入准备域。安装可信不能替代本次审批、来源复验和取消裁决。

系统 MUST 分别确认创建命名空间、接管可停止身份、进入无准备权限的受限执行域和最终放行。准备阶段不得取得命令正文。原生链和受管链都只能在原有批准、真实目录复验、剩余期限和单次放行全部满足后交付命令。禁止用监控进程的状态、通道创建者或可重复使用的编号替代本次真实身份。

#### Scenario: Refuse use as an independent execution service

- **WHEN** 同一账号直接调用准备入口、伪造参数或通道、代传授权、替换文件或以其他程序请求使用准备权限
- **THEN** 不能为调用者建立可用的特权环境、装载自选来源或执行命令。直接调用不得产生宿主持久副作用，拒绝信息不包含私有数据

#### Scenario: Stop at the last verified stage

- **WHEN** 已批准但实际对象、权限、命名空间、目录、策略转换或隔离证明在放行前失效
- **THEN** 零用户命令启动，只有原有安全结果。私有布局问题保留 `unsafe_storage_layout`，确认隔离失败返回 `sandbox_unavailable`，取消、超时及清理不确定按既有优先级结算。不得伪造退出码、转交内部诊断或重试

#### Scenario: Authenticate the handoff before granting control

- **WHEN** 两个阶段的身份确认先后顺序不同，或任一消息来自错误进程、携带不匹配的对象、重复、超长、被截断或超出当前阶段
- **THEN** 合法的不同到达顺序都必须等到完整确认后才能推进。放行前发现异常则零命令，处置全部已接收资源，禁止操作未经确认的进程或依重用编号重新绑定
- **THEN** 交接前后发生中断仍须有人承担终止与回收责任。不得用重试启动来补足交接证据

#### Scenario: Verify the actual transition before releasing command text

- **WHEN** 准备和执行使用不同安全域，但同一镜像被复用、程序在同一进程中被替换、原准备线程未全部收权，或切换后无法复核原审批目录
- **THEN** 单凭程序名、进程仍存活、初始检查或就绪消息不能放行。必须同时证明真实转换、准备授权停止可用、目录与对象一致和实际限制继承，否则不发送用户命令
- **THEN** 无法保留原有撤权、禁网、文件视图或过滤条件时保持拒绝，不能改为继承准备域、附加全局权限或运行另一后端

#### Scenario: Preserve the approved view across mount changes

- **WHEN** 已持有批准目录的描述符，但准备期间目录被替换、出现嵌套挂载或无法确认受限视图中的实际工作目录
- **THEN** 只有最终对象身份、非递归来源范围、只读边界和原有挂载限制全部可证时才允许放行。仅凭旧目录句柄、路径或准备前的扫描不能放行
- **THEN** 发现意外可见对象或条件无法证明时拒绝并回收全部已接管资源，不允许先交付命令再验证

#### Scenario: Verify the running command and descendants

- **WHEN** 获准的 Shell 运行工程程序并产生后代，包括重新执行程序或请求额外权限
- **THEN** 实际运行域始终无准备授权。工作区外持久写入、额外挂载、宿主网络和套接字继续被拒绝。命令的真实返回码即使与辅助进程故障码相同也按原规则交付

### Requirement: A staged launch preserves a single execution lifecycle

分阶段启动 SHALL 在首个受控进程交接后共用一份期限。系统 MUST 在允许进一步准备和放行之前建立相应的独立终止与回收能力。每个进程只由其等待者回收，任一级丢失不能留下可脱离控制的命令。命令确实启动才开始计算后台资格。不得以中间进程成功、退出或一条控制消息替代真实命令结局和全链清理证据。

停止意图 MUST 在交接与升级时单调生效。用户命令退出、各级进程等待完成、双流排空与可释放资源是独立事实。真实命令退出或强停后 SHALL 启动原有独立排空期限，额外监督层不得重置命令期限、排空期限或重复消耗每级宽限期。

#### Scenario: Interrupt before and after ownership transfer

- **WHEN** 在准备入口刚启动、命名空间进程交接中、目录复核期间或放行后收到取消、超时、隔离条件失效或失去上级的通知
- **THEN** 放行前已接纳的停止阻止启动。放行后的停止仍按原宽限期终止并在必要时升级，清理整个受控树和读端。即使进程尚未完成交接，也不能遗留可执行命令的后代或对复用编号发信号

#### Scenario: Honor a stop recorded before identity publication

- **WHEN** 停止或强制升级先发生，受控进程的身份、准备成功、许可请求或真实退出通知随后到达
- **THEN** 迟到身份必须先核实，仍存活时执行尚未完成的停止动作。不得恢复准备、发送新许可、丢失强停意图、重复回收或对已关闭的句柄操作
- **THEN** 放行前已拒绝的调用不因迟到消息执行。放行已接纳且送达不明的调用不补发，不按未运行重试

#### Scenario: Keep known command evidence when cleanup stalls

- **WHEN** 收到真实 Shell 退出码后，辅助进程等待、清理或流排空停滞，同时出现截止、中断或后台请求
- **THEN** 关闭后台资格，保留已确认退出码，推进有界排空及必要的辅助终止，不将后续收尾超时误记为命令运行超时
- **THEN** 结果与清理分别判定。清理不确定时保留真实命令证据并按 `outcome_uncertain` 关闭，排空超期仍用 `output_cleanup_incomplete`。未完成的清理继续由原所有者负责

#### Scenario: Preserve one result through concurrent failure and recovery

- **WHEN** 放行后控制通道断开、监控进程退出但后代仍持有输出端、完成帧与退出同时到达，或后台转移遇到关闭
- **THEN** 核实全部证据后只交付一次结果。无法确认执行结局或清理时以 `outcome_uncertain` 阻止后续副作用，未完成清理由原所有者负责。不会重发许可或在恢复时重新执行
- **THEN** 两种原生协议继续按调用顺序配对，已确认的双流、预算和产物引用保持原义。辅助诊断不进入交互输出、产物、会话或模型请求
