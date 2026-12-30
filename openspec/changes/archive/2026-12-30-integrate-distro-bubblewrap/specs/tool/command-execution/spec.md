## ADDED Requirements

### Requirement: Select one system sandbox for an approved Linux command

具备发行版受限 Bubblewrap 部署条件的 Linux 主机 SHALL 遵守批准的离线范围，使用系统工具准备一次命令。选择必须先于本次首个辅助进程，且不得由模型、工程、搜索路径、配置或审批选项指定。启动 CLI、帮助、构建能力检查和恢复不得试运行命令。系统 MUST NOT 修改宿主保护、自动安装依赖、要求管理员权限、借用 CLI 专用授权或在失败后换路。

#### Scenario: Use the daily CLI on a protected Ubuntu installation

- **WHEN** 普通用户在具备发行版工具及默认保护的 Ubuntu 26.04 上，分别通过两家 Provider 请求从工作区子目录运行离线命令
- **THEN** 仍展示同样的命令、相对目录和逐次审批，默认 No。批准与执行开始均确认持久化后才启动一次准备，命令仅执行一次
- **THEN** 保留工具目录和原生调用配对，审批绑定涵盖程序单文件范围与挂载传播方向的当前策略。旧批准不得覆盖改变后的范围。拒绝、过期响应或执行接纳前取消均不启动辅助进程

#### Scenario: Decline an unavailable or untrusted system tool

- **WHEN** 安装形态不明、已选工具消失、可由普通用户替换、带额外特权、准备被拒绝或无法确认隔离，且已确认用户命令未运行、资源已收回
- **THEN** 按 `sandbox_unavailable` 结束，现有命令详情给出简短提示。不得显示 Shell 退出码、泄露底层诊断、询问扩大权限或自动重试
- **THEN** 普通聊天和独立文件工具仍可用。可执行文件存在、系统版本或以往成功均不能批准下一次执行

#### Scenario: Preserve independent native execution

- **WHEN** 首次选择前已确认缺少完整的发行版部署
- **THEN** 原生隔离能独立满足条件时只按原生路径执行，无新增依赖或程序挂载。仅有规则文件不会禁用已可用的原生隔离。两条路径都不得在尝试失败后改用另一条，不放开 Hook、Git 审阅或无交互执行
- **THEN** 缺少工具且原生隔离也不成立时拒绝执行，不能通过新增或借用授权继续

### Requirement: Verify the final workspace produced by the system tool

系统工具准备的初始视图 MUST 与审批的离线工作区一致。系统 SHALL 在放行前确认实际来源、最终可见范围、工作目录身份、只读边界、挂载传播方向、隔离权限和内层监督程序身份。系统 SHALL 复用当前运行映像，不为每次调用复制整份程序，也不保留跨调用副本。准备权限、控制通道和用于验证来源的文件描述符不得交给用户命令或后代。

#### Scenario: Expose only the approved executable

- **WHEN** 系统工具准备的当前程序已经属于本次核准可读范围，或属于明确批准的公开系统 CLI 单文件
- **THEN** 在本次私有根内仅增加该程序的只读可执行绑定。后者必须由系统持有、普通用户不可替换或修改。两者均不得附带额外特权
- **THEN** 命令可以看到这个文件，不因此获得安装目录、相邻文件或宿主进程视图。再次执行该文件不会获得原控制通道、执行许可或额外权限。清理后不留副本

#### Scenario: Reject a mismatched executable before sending the command

- **WHEN** 读根外的私有安装未获准可见，或程序在交接期间发生删除、替换、重定向，或实际运行对象与固定来源不能确认为同一文件
- **THEN** 不向未核准的进程传递命令正文，不启动用户命令。不改用安装路径、目录映射、临时复制或开放宿主进程视图继续执行

#### Scenario: Use only the approved view

- **WHEN** 普通工程通过准备，Shell 从审阅的目录执行读取、写入和离线测试
- **THEN** 初始视图仅授予工作区持久写入，临时目录与 HOME 每次独立，系统目录按原清单只读。命令无宿主终端、凭据、私有存储或额外可用句柄
- **THEN** 后代仍受同一过滤和权限限制，不能访问宿主回环、外网或宿主套接字，也不能操作挂载或取得更高权限

#### Scenario: Allow inbound mount events from the host

- **WHEN** 放行前检查已确认授权对象、权限和可见内容符合要求，工作区或系统目录只接收宿主的挂载事件
- **THEN** 允许执行本次获批命令。仅有上游传播关系不等于已经带入子挂载，不要求宿主修改共享设置
- **THEN** 放行后宿主独立在工作区空子目录挂入只读临时文件系统再卸载，运行中的命令可看到对应变化并正常结束。宿主不出现沙箱私有挂载，命令和后代始终不能自行挂卸载或提权

#### Scenario: Preserve only the approved devices

- **WHEN** 发行版工具向沙箱逐项映射核准的 null、zero、random、urandom 四个字符设备
- **THEN** 实际对象、设备号和用途符合授权时允许正常使用，不因设备挂载可写而拒绝。目标替换、额外设备或暴露宿主设备目录均须在放行前拒绝
- **THEN** 设备权限不得扩大到系统目录、普通文件或绑定的 CLI

#### Scenario: Reject a change between approval and release

- **WHEN** 放行前检查发现来源或目录被替换、移出工程，最终视图包含额外子挂载或遮盖内容，存在向宿主传播挂载的路径，或无法验证实际边界
- **THEN** 目标命令零启动，不换目录、不修改宿主挂载、不在工程中建占位文件。私有存储冲突仍返回 `unsafe_storage_layout`
- **THEN** 仅凭根目录身份相同或准备前检查成功不得放行。直接调用内层入口或交接身份不符也不能运行命令

### Requirement: Retain command ownership across the system tool

外层进程、内层监督和 Shell 的状态 MUST 分别确认。准备和运行 SHALL 共用从受控进程交接开始的期限、唯一放行决定和同一清理责任。不得将系统工具的启动、输出、退出或管道关闭作为用户命令结局。

#### Scenario: Cancel before the inner process is identified

- **WHEN** 只有外层进程启动，内层身份仍未送达、被截断、重复或与当前调用不符，期间发生取消或强停
- **THEN** 不允许启动 Shell，身份通知不等于隔离就绪。迟到的身份和未接管的句柄必须收回。不能确认内层已结束时不得仅凭外层退出报告清理成功

#### Scenario: Stop during preparation or after release

- **WHEN** 仅有子进程创建通知、准备尚未完成，或就绪与停止请求同时到达，或停止在放行后到达
- **THEN** 停止先接纳或放行时已取消、已到期，Shell 零启动。放行先接纳则只停止和收回本次执行，不重发许可，不重置时限
- **THEN** 只有真实 Shell 启动才能开始计算后台提示时间。转后台只交接等待，同一进程和输出继续受管，回执和最终结算各至多一次

#### Scenario: Distinguish a real exit from supervisor failure

- **WHEN** 一次准备失败，另一次 Shell 启动后迅速以相同非零码退出，并在退出前写入两路输出
- **THEN** 前者没有用户退出码或辅助输出，后者保留真实退出码和两路用户输出。退出与最后回执同时到达仍只结算一次
- **THEN** 恢复继续使用原生记录和已保存的输出证据，即使系统工具已不可用也不重新执行

#### Scenario: Lose a supervisor or the host

- **WHEN** 宿主或外层工具在准备或运行阶段消失，或后代在 Shell 退出后仍持有输出管道
- **THEN** 未放行的命令不能启动，已运行的命令与后代不得脱离监督继续执行。宿主仍在时须由原所有者分别确认内外层结束和双流收尾。并发调用的进程、通道和结果不得串用
- **THEN** 放行后结局无法确认或清理不明时按 `outcome_uncertain` 阻止后续副作用。关闭超时不放弃清理，不使用已释放的进程编号

## MODIFIED Requirements

### Requirement: Linux commands run in an isolated offline workspace

系统 SHALL 为每次获准的 Linux 命令和全部后代提供独立的文件系统、进程和网络视图。命令 MUST 使用固定非登录 `/bin/sh`、最小环境、无交互输入及独立的标准输出和错误流。系统授予的持久写入范围限于本次授权的工作区。系统目录和程序文件仅授予明确选定的只读集合，临时目录及用户主目录私有且不跨调用复用。不得将宿主终端、宿主进程视图、配置凭据、会话与输出存储或控制句柄提供给用户命令。

系统 MUST 在放行前同时验证实际授予的来源、最终可见路径与目录对象，工作目录必须仍属于授权工作区并与审阅的相对位置一致。不得带入额外子挂载、揭开其遮盖内容或以替换目录继续执行。必须阻止连接外部网络、宿主回环和宿主套接字。命令及后代 MUST NOT 取得更高权限、挂载、卸载、重新挂载、改变传播关系或放宽隔离。无法满足条件时 MUST 在执行用户命令前拒绝，不得修改宿主策略、改换目录、重试其他后端或放宽限制。

原生路径 SHALL 保持私有传播。发行版工具路径 SHALL 接受私有或仅接收宿主事件的挂载，MUST NOT 将沙箱的挂载变化传播至宿主。放行前按最终复核时的布局判断。此后宿主独立发起的挂载或卸载可以改变已绑定目录内的可见内容和实际访问权限，系统不承诺冻结宿主挂载树。每次新调用仍须重新核对当时的布局。

#### Scenario: Constrain persistent writes and process inputs

- **WHEN** 已批准命令从指定子目录读取工程文件、运行离线测试、创建工作区和临时文件并检查环境与可用输入
- **THEN** 工程读写成功，输入立即结束，无法取得控制终端。只能看到固定环境与运行所需的描述符。授予的系统目录和程序文件只读，宿主家目录、代理、加载器与 Shell 初始化变量均不继承
- **THEN** 下次调用可读取工程产物，读不到上次私有临时文件或主目录内容。命令改变当前目录不改变后续调用的默认目录

#### Scenario: Hold the execution directory across a replacement

- **WHEN** 工作目录为链接，或在打开和放行之间，工作区、工作目录组件或系统来源被替换、重命名或指向其他位置
- **THEN** 不能同时证明原对象身份、相对路径和边界时拒绝执行。不得切换到替代目录、已移出工作区的对象、工作区根或宿主当前目录
- **THEN** 合法命令中经链接指向视图外文件的读写不能触及宿主目标，原目标内容不变

#### Scenario: Reject nested mounts and unverified aliases

- **WHEN** 放行前检查发现来源或目标下已有额外子挂载、被遮盖内容或替换对象，或挂载别名、系统路径链与受保护目录之间的关系无法核实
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
