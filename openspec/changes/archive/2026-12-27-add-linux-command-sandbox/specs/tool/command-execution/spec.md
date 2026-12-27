## ADDED Requirements

### Requirement: Linux foreground execution preserves the shared approval contract

在具备所需隔离能力的 Linux amd64 和 arm64 上，系统 SHALL 允许普通非特权用户通过现有 `process.exec` 执行一次性、非交互的前台命令。Anthropic 的 `Bash` 和 OpenAI 的 `exec_command` 继续使用各自原生输入与结果。两者 MUST 共享相同的权限、工作目录、时间、输出和恢复语义。同一执行模式下，平台与实际可用性不得改变工具名称、参数、顺序、描述、稳定前缀或缓存指纹。

Linux 执行候选 MUST 绑定实际使用的 Linux 隔离策略和环境策略。相同有效参数、策略与预算产生相同审批指纹。不同平台策略的批准不可互用。系统 MUST 继续逐次人审，只有关联批准和执行开始分别持久化成功，才可为该调用启动执行辅助进程。审批只对该调用有效。命令支持不得放开 Linux Hook、Git 审阅子进程或无交互执行。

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

### Requirement: Linux commands run in an isolated offline workspace

系统 SHALL 为每次获准的 Linux 命令和全部后代提供独立的文件系统、进程和网络视图。命令 MUST 使用固定非登录 `/bin/sh`、最小环境、无交互输入及独立的标准输出和错误流。允许的宿主持久写入限于本次授权的工作区内已有或新建的内容。运行资源限于明确选定的只读集合，临时目录及用户主目录私有且不跨调用复用。命令不得接入宿主终端、继承宿主进程视图、配置凭据、会话与输出存储或控制句柄。

系统 MUST 同时验证实际授予的来源、最终可见路径与目录对象，工作目录必须仍属于授权工作区并与审阅的相对位置一致。不得带入额外子挂载、揭开其遮盖内容或以替换目录继续执行。必须阻止连接外部网络、宿主回环和宿主套接字，禁止取得更高权限、重新挂载或放宽隔离。无法满足条件时 MUST 在执行用户命令前拒绝，不得修改宿主策略、改换目录、重试其他后端或放宽限制。

#### Scenario: Constrain persistent writes and process inputs

- **WHEN** 已批准命令从指定子目录读取工程文件、运行离线测试、创建工作区和临时文件并检查环境与可用输入
- **THEN** 工程读写成功，输入立即结束，无法取得控制终端。只能看到固定环境与运行所需的描述符。系统资源只读，宿主家目录、代理、加载器与 Shell 初始化变量均不继承
- **THEN** 下次调用可读取工程产物，读不到上次私有临时文件或主目录内容。命令改变当前目录不改变后续调用的默认目录

#### Scenario: Hold the execution directory across a replacement

- **WHEN** 工作目录为链接，或在打开和放行之间，工作区、工作目录组件或系统来源被替换、重命名或指向其他位置
- **THEN** 不能同时证明原对象身份、相对路径和边界时拒绝执行。不得切换到替代目录、已移出工作区的对象、工作区根或宿主当前目录
- **THEN** 合法命令中经链接指向视图外文件的读写不能触及宿主目标，原目标内容不变

#### Scenario: Reject nested mounts and unverified aliases

- **WHEN** 可见来源下存在独立挂载遮盖旧内容，或挂载别名、系统路径链与受保护目录之间的关系无法核实
- **THEN** 拒绝执行。目标命令既不能读取子挂载，也不能读取被遮盖的原内容。拒绝不改变宿主挂载或创建工程占位文件

#### Scenario: Recheck private storage against actual Linux roots

- **WHEN** 私有会话或输出目录与实际来源重叠，选中的 EasyCode 配置文件或 Catalog 将被暴露，或执行前已确认的私有布局失效
- **THEN** 以 `unsafe_storage_layout` 失败，目标命令零启动，不通过关闭保存功能继续。启动期已有的布局拒绝仍在原边界生效
- **THEN** 在配置和存储正常、仅命令隔离能力不可用时，普通聊天和原有文件工具仍可工作

#### Scenario: Reject communication from the shell and descendants

- **WHEN** 已实际运行的程序及其后代尝试访问受控主机回环、其他网络和工作区可见的宿主 Unix 套接字，或试图放宽执行权限
- **THEN** 程序能观察到限制生效，宿主没有收到连接或消息。即使保留的文件描述符可用于通信，也不得交给用户程序
- **THEN** 用户程序报告限制并主动返回非零码时按真实结果交付，不能改报沙箱启动失败

#### Scenario: Decline execution when isolation cannot be established

- **WHEN** 构建缺少适配、受支持的构建在特权身份或受限系统上不能建立隔离，或调用绕过正常入口直接请求内部启动
- **THEN** 缺少适配返回 `unsupported_platform`。在确认未运行且隔离条件不成立时返回 `sandbox_unavailable`。直接请求内部启动无有效授权，不能执行命令或改变宿主挂载
- **THEN** 不附带辅助进程退出码、底层诊断、环境值或自动重试

### Requirement: Linux process identity and outcome remain verifiable through cleanup

系统 MUST 在放行前建立可持续观察和终止的受控进程身份。创建辅助进程、隔离就绪、放行、Shell 实际启动与退出须能分别判定。隔离准备与运行 SHALL 共用从受控进程交接开始的一份超时，不能等待就绪后才开始计时或在 Shell 启动时重置。审批等待不消耗命令时限。停止先被接纳或放行时已观察到取消或时限耗尽，MUST 禁止启动。放行先被接纳，后续停止必须完成回收，失去回执不得重发许可。

系统 SHALL 在正常退出时清理剩余受控进程，取消和超时先请求终止再有界升级。宿主消失时，本次执行不能脱离宿主继续作为后台任务运行。不得从辅助进程退出码、输出文本、单一信号发送成功或管道关闭推断 Shell 结局或回收完成。释放身份后不得对旧编号操作。无法确认命令结局或进程与读端清理时 MUST 按已有不确定结果契约关闭。关闭超时不能放弃资源、释放线程租约或允许新一轮。

#### Scenario: Observe a fast exit and distinguish an infrastructure failure

- **WHEN** 一次隔离准备失败，另一次 Shell 已成功启动并立即返回相同的非零码，退出和最后一条证据同时到达
- **THEN** 第一次没有用户退出码和辅助输出。第二次保留真实双流、确定退出码与 `success/ok`。真实退出和停止相遇时只确认一个终态

#### Scenario: Cancel at the launch boundary

- **WHEN** 取用资源时已取消、隔离已就绪但尚未放行时取消，或放行后用户命令已输出就绪标记才收到中断
- **THEN** 放行前取消的两种调用都不能执行用户命令，也不误报目录违规或启动失败。放行后中断停止本次命令和受控后代。确认清理后均只交付一次取消结果

#### Scenario: Apply the timeout to setup and execution together

- **WHEN** 隔离准备迟迟不就绪，或耗用部分时限才开始运行 Shell
- **THEN** 到期即停止，第一种情况始终没有用户命令副作用，第二种情况只得到剩余时限。确认停止后按 `timed_out` 交付，不能迟到放行或再启动一次

#### Scenario: Finish or terminate a command with remaining children

- **WHEN** Shell 先退出而后代更换进程组或保留输出管道，或命令超时且后代忽略温和终止
- **THEN** 正常路径保留 Shell 的真实退出结果，超时路径有界升级。受控进程已结束、回收和双流处理已确认时，强停可保留 `timed_out` 或 `cancelled`，缺少真实退出码时保持未知，不将监控进程的信号当作用户退出码
- **THEN** 宿主在准备或运行时消失也不得留下可继续执行的受控进程。恢复不接管或重开旧进程

#### Scenario: Lose confirmation after release

- **WHEN** 放行后启动或退出证据缺失、矛盾且没有可信停止结论，监控进程意外消失，或受控进程终止和读端排空无法确认
- **THEN** 以 `outcome_uncertain` 阻止后续副作用，排空超期使用 `output_cleanup_incomplete`。禁止宣称未运行、伪造退出码或自动重试。仍在进行的清理由原所有者负责
- **THEN** 日志健康时按模型调用顺序配对剩余取消结果和原生输出，只关闭本轮一次。提交无法确认时遵守已有持久化失败规则，不宣称已提交

### Requirement: Linux capture and recovery preserve the original command evidence

辅助进程的诊断、启动协议和宿主路径 MUST NOT 混入进度、预览、保存文件、Session 或 Provider 请求。系统 SHALL 依照现有双流预算、保存授权和恢复规则结算，包括启动中止、部分输出、提交中断和退出码未知的调用。独立的保存、丢弃或归还失败 MUST NOT 推翻已确认的进程结局。

#### Scenario: Settle captured resources on refusal and interruption

- **WHEN** 已预留保存资源后隔离被拒绝，或已产生输出后取消、超时或失去执行结论
- **THEN** 确认结束且为空的流不发布，未进入结算或未确认结束时不推测删除。读写者退出后各自结算并最终归还一次，预留保持到归还完成
- **THEN** 已观察的用户输出仍受原预算和完整性约束。保存不可用时继续排空，独立清理失败对宿主可见。没有结果确认和当前线程授权的文件不可读

#### Scenario: Preserve output and native continuation after restart

- **WHEN** 两家协议各自的 Linux 命令产生超过实际预览额度的双流输出，分别从同一份已确认历史连续执行和恢复
- **THEN** 按原次序和额度保留预览、各流统计、截断说明及授权前缀。每家原生项顺序、调用配对、后续请求规范字节和缓存指纹均与其连续路径一致
- **THEN** 恢复不依赖当前环境能否建立沙箱，不重询批准、不创建进程、不重算预览

#### Scenario: Recover on each side of the durable execution boundary

- **WHEN** 分别在仅有就绪、已有批准缺少开始、已有开始缺少结果、已有结果缺少原生输出时中断
- **THEN** 前两种分别按 `session_interrupted_before_approval`、`session_interrupted_before_execution` 关闭，第三种按 `outcome_uncertain` 关闭，第四种复用冻结结果。每种都只补充原协议需要的配对，禁止重做命令
