# tui/mcp Specification

## Purpose

在聊天中用熟悉的列表和逐级详情完成本地服务管理。用户可以分开决定是否启动服务、是否把工具声明发给所选模型、是否允许本次具体调用，并在操作被抢占或服务退出后回到可理解的位置。

## Requirements

### Requirement: The server browser makes local status and scope inspectable

交互式 `/mcp` SHALL 提供按用户和项目来源分组的服务列表、服务详情、工具列表和工具详情。上下移动、Enter 进入或确认、Esc 逐级返回，关闭后恢复原草稿、光标和焦点。区分无配置、来源错误、不可启动、待准备、准备中、准备失败、本地采集中、快照待审阅、可离线复用、缓存损坏、未连接、连接中、发现中、已连接未共享、已共享、需刷新、失败和停止中。显示各状态的可用动作、数量与安全原因。无配置时指明两个配置位置。非 Darwin 仅说明限制并保留历史阅读。

#### Scenario: Inspect a tool without sharing
- **WHEN** 用户从连接成功的项目服务进入工具详情再逐级返回
- **THEN** 可核对来源、原名、模型名、说明、有效参数约束及不可用原因，未将信息发送给模型，返回保留选中项和草稿

### Requirement: The user can review preparation and reuse without hidden updates

包服务详情 SHALL 同时说明声明来源、原始运行器写法与实际准备和执行方式。冷启动提供 `Download and prepare`，默认取消，明确目标包、版本是否浮动、仅宿主可访问的公共包源、候选及传递依赖的查询和下载、配额与私有写入范围。说明求解器、安装器和服务均禁网。准备中显示有界阶段、计数及取消。完成后停在 `Ready to connect`，显示锁定版本、实际入口、运行时、依赖数量和可展开清单。用户脚本及可离线复用的已验证集合进入本地范围与连接审阅，不显示多余下载提示。

`Refresh tools` 仅在原健康连接重新发现工具。`Reconnect` 关闭原连接、重审实际入口与当前资料范围，需要快照时重新采集。两者不下载、不升级。`Update dependencies` 必须独立、显式且仅在服务断开时可用。不得后台探测版本。更新之后展示新旧版本与依赖差异。失败时保留明确选择仍有效旧副本的入口。工具链缺失或不支持隔离、候选不足、声明不支持、完整性失败和权限不满足须提供对应原因与下一步，不提供关闭隔离或转交 Shell 的选项。

#### Scenario: Review a cold package and cancel launch
- **WHEN** 用户批准获取依赖，准备成功后在连接确认选择取消
- **THEN** 保留已验证副本但服务未启动，下一次进入可以离线审阅，无模型请求或共享

#### Scenario: Keep discovery separate from package updates
- **WHEN** 已连接服务使用浮动版本，用户刷新工具列表
- **THEN** 对原连接重新发现工具，不查包源或替换依赖。断开后才可独立选择更新并查看差异

#### Scenario: Keep the offline boundary visible throughout preparation
- **WHEN** 用户审阅包服务，开始后在查询依赖或按锁安装时取消
- **THEN** 确认前说明仅宿主访问哪些公共源。取消后显示清理中，不显示原始日志或包源报文。已验证副本可用时不要求再装求解器，不会因取消而自动启动

#### Scenario: Show a locally correctable problem
- **WHEN** 脚本来自项目配置、运行时未找到或缓存内容与清单不一致
- **THEN** 分别提示使用用户配置、选择合格运行时或显式重新准备。错误中不输出原始 stderr、凭据和私有内容

### Requirement: The local review explains what is copied and how to refresh it

需要本地快照时，服务详情 SHALL 在 `Prepare snapshot` 之前显示代码和资料来源、文件及字节上限、会用到的临时空间、只读范围和回收时机，默认不采集。普通浏览、自动恢复和查看缓存不触发采集。采集可取消。连接确认展示实际相对目录、项数、总字节和变化，说明启动即能读取这一份内容。`Refresh tools` 仅刷新工具，允许重连并重新审阅以取得资料更新。无授权资料时显示不能读取工作区。不能建立隔离时给出安全原因与可行操作，不建议提权。

#### Scenario: Recognize a stale document snapshot
- **WHEN** 服务已连接，用户编辑项目文档并查看刷新动作
- **THEN** 详情说明本次仅使用连接时快照，刷新工具不会同步文档。用户可断开后重新采集并确认，无自动重载或共享

#### Scenario: Cancel a local review without initiating download
- **WHEN** 用户在离线复用页面确认本地采集，看到实际范围后取消启动
- **THEN** 不发网络请求、不运行服务。界面展示清理状态，待当前候选退出后可重新审阅，已核验的包保留

### Requirement: Starting and sharing require separate explicit consent

连接确认 MUST 展示真实来源、实际程序或解释器、服务入口、依赖版本或脚本范围及变化、逐项服务参数、运行限制、获准的资料快照及启动即能读取的含义，默认不启动。共享确认 MUST 列出实际选中的全部原名、模型名、相对当前共享的变化、目标 Provider、模型、不含凭据的端点标识和披露范围，默认不共享。空集不得共享。过期视图与未完整展示关键范围的准备、启动和共享候选都不能确认。撤销与断开须说明只影响后续声明和调用，已入历史的输入和结果仍可能随上下文发送。支持显式刷新与重连，均不自动恢复共享。

#### Scenario: Accept launch but decline disclosure
- **WHEN** 用户批准连接后在共享确认中按 Esc
- **THEN** 服务保持已连接未共享，可继续本地查看或断开，下一普通请求无该服务声明

#### Scenario: Review a refreshed definition
- **WHEN** 已共享工具变更，用户主动刷新成功
- **THEN** 按原名展示上次完整清单与本次的新增、移除、说明或约束变化及可用性变化。只保留最近一份有界旧视图供比较。即使内容相同也要重新选择并复核，不能复用旧焦点上的确认

### Requirement: Users choose which tools are disclosed

`Share tools` SHALL 进入本服务的工具选择。首次或失效后初始为空，编辑现有有效共享时显示当前已选项。按原名过滤只影响显示，空格切换当前可用项，禁用项显示原因。`Select all eligible` 明示选择该服务全部可用项，不受过滤影响。显示已选与总数、替换后的全局数量和两家声明用量。Enter 单独复核并默认取消，复核不能隐藏过滤掉的已选项。Esc 丢弃草稿，空集不能确认，`Unshare` 独立撤销。冲突、超限或过期时解释原因并给出调整路径，不自动截取、驱逐或应用部分选择。

#### Scenario: Fit the selected tools into the remaining capacity
- **WHEN** 其他服务已共享 62 项，本服务发现 90 项且两家字节预算足够，用户过滤后勾选两项并确认
- **THEN** 模型只新增选中的两项。选择三项或全部会提示超过 64 项，原有有效共享不变，无隐式替换

#### Scenario: Keep filtered choices visible during review
- **WHEN** 用户已勾选 search，换过滤条件后勾选 lookup，再进入复核或按 Esc 返回
- **THEN** 复核显示两项和对应的披露目标。放弃编辑不会撤销旧选择，过滤状态不成为共享许可

### Requirement: Browser activity respects chat control and stale responses

回合中只允许浏览。依赖准备、更新、采集本地快照、连接、刷新、重连、共享、撤销和断开 SHALL 由空闲控制权接纳。Plan 仅允许浏览、撤销或断开。上层审批、问卷与退出优先。异步状态只可更新匹配的激活实例、操作、服务和视图。已过期或取消的回执不得抢占焦点、发布目录或替换选中对象。取消操作不得导致未被持有的常驻进程。

#### Scenario: Receive an old response after interruption
- **WHEN** 浏览被问卷抢占、目标改变或视图关闭后旧发现回执到达
- **THEN** 旧回执不能重开面板或产生授权，仍适用的浏览位置按原身份恢复

#### Scenario: Restore navigation without reviving stale choices
- **WHEN** 勾选工具时通知使目录失效，或面板离开期间声明被替换，重新进入时同名项仍在
- **THEN** 只恢复仍匹配的浏览位置。丢弃旧勾选和确认，指出需要刷新或重新审阅的原因。健康连接可再次手动刷新，失效连接须重连，旧目录仅供比较

### Requirement: Each invocation is reviewed at the input position

每次合法调用 SHALL 在输入区呈现原服务与工具、配置来源、完整安全参数、限时、发送对象、结果披露和保存范围。只展示本次允许、拒绝、拒绝并反馈，默认拒绝，Esc 中止。不得提供长期、会话或批量放行。提供键盘选择、反馈和分屏阅读。不可见、尚未完整展示、过期或窗口变化后无法证明展示完整时 MUST 禁止批准，仍支持拒绝和中断。来自外部的控制字符、双向控制和终端链接不得作为指令渲染。

#### Scenario: Decline with feedback on a narrow terminal
- **WHEN** 参数跨屏，用户未读完就按默认确认，或选择附反馈拒绝
- **THEN** 不启动调用，反馈仅随对应拒绝提交，焦点回到正确的会话

#### Scenario: Invalidate while approving
- **WHEN** 用户读完全部参数后定义已失效，原提示撤下，此时旧确认到达
- **THEN** 不执行也不批准新定义，界面显示失效原因，不把该事件显示成用户拒绝
