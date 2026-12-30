# extension/lifecycle-hooks Specification

## Purpose

为等待用户处理、模型最终失败、用户定向中断和已接管会话退出提供可配置的本地检查，确保提醒能指向真实操作，后台脚本无法拖住交互、撤销取消或改变已保存的工作结果。

## Requirements

### Requirement: Interactive waiting triggers one local notification

交互宿主 SHALL 在真实人工审批或结构化问题等待期间，分别按 `permission_prompt`、`question_prompt` 提供本地固定提示。首次等待或最近一次真实交互后连续 6 秒没有交互才提醒。移动选项、滚动 diff、编辑答案等用户操作重置计时，渲染、流式更新和自动布局不重置。同一请求最多提醒一次。`idle_prompt` 只在真实回合结束后 60 秒内持续空闲、期间无用户交互、无草稿、无新工作且没有活动面板时触发一次。回合结束后用户一旦操作即撤销本次空闲提醒，不能在关闭面板时补发。初始空会话、信任审查和配置浏览不触发。

Notification 的 matcher SHALL 取上面一种或 `*`。输入在共享身份外仅有 `notification_type`、实际等待标识、等待时长与适用的工具公开名称。不得带工具参数、问题内容、选项、用户草稿或对话正文。同步等待检查在通知任务中运行，用户作答无需等待该命令，不拦截原响应。仅交互入口存在相应已启用匹配声明时计时，固定提示不依赖脚本成功。派发前须重新核对实例、实际等待身份和计时起点，答复、取消、切换和关闭撤销旧计时及未启动观察。禁止桌面通知、外发或脚本自行提供提醒正文。

#### Scenario: Cancel a pending reminder

- **WHEN** 已进入提问等待，在 6 秒前已提交回答，此后旧定时信号到达
- **THEN** 旧提醒和检查均不发生，新问题使用自己的等待身份和计时

#### Scenario: Remind once while the approval stays open

- **WHEN** 同一真实审批保持未处理超过 6 秒并多次重绘
- **THEN** 只出现一次固定本地提醒，已预审的匹配声明各触发一次，审批选项和默认焦点保持不变

#### Scenario: Defer a reminder while the user is reading
- **WHEN** 审批等待第 5 秒用户滚动差异，之后只有终端重绘
- **THEN** 第 6 秒不提醒，最后一次滚动后连续 6 秒未操作且仍在相同等待时提醒一次

#### Scenario: Suppress idle notification for a composed answer
- **WHEN** 回合结束后用户输入了尚未提交的草稿，或打开并关闭了详情面板
- **THEN** 本次回合结束不再触发空闲提醒或脚本，不读取或影响草稿

### Requirement: StopFailure reflects a terminal provider failure

StopFailure SHALL 在普通对话采样的传输恢复耗尽并确认最终 Provider 失败或流失败后触发一次。matcher 只接受 `provider_error`、`stream_error` 或 `*`。输入包含真实 turn、sample_index、请求身份与 `error_type`，不含原始错误文本。用户取消、工具失败、Hook 失败、压缩失败、内部回退成功、校验或存储故障均不得冒充该事件。不得调用 Stop、重新请求模型或改变原失败。请求所有者 SHALL 根据首次失败所在阶段和来源分类。启动时的远端请求错误、明确的 Provider 拒绝属于 provider_error，已启动后连接中断或流结束但缺少终态属于 stream_error。事件结构、请求凭据、推理与用量的本地校验错误均排除，不能仅根据共享错误码、错误文本或清理时的取消判断。与最终 PostModelRequest 共享 request_id 及 attempt_number，不依赖是否配置该观察。

#### Scenario: Distinguish two observers of one failure

- **WHEN** 普通采样经历内部重连后最终断流，配置了 PostModelRequest 和 StopFailure
- **THEN** 各触发一次，前者归属请求，后者归属最终失败，只有原回合一个失败终态

#### Scenario: Distinguish two stream protocol failures
- **WHEN** 一个请求在收到终态前断流，另一请求的原生收据在本地校验失败，两者报告相同协议错误码
- **THEN** 仅前者触发一次 stream_error，均不运行 Stop，原错误和重试次数不变
- **THEN** 后者不触发 StopFailure，也不向脚本披露本地校验错误或原始响应

### Requirement: Interrupt observes only accepted targeted cancellation

Interrupt SHALL 只在活动 turn 首次接纳有效 `interrupt` 或 `stop_turn` 且实际发起取消后派发，以二者之一或 `*` 匹配。先取消工作并应答控制命令，再在独立有界清理时间内观察。只附原 turn、请求身份和 `reason`，不得读取尚未提交的内容或重新取得执行权限。重复、错 turn、空闲、主动关闭宿主以及已决定成功的终态均不触发。观察使用独立的实例清理上下文，原回合的取消不能立即将本次观察取消。同一事件命令总执行预算至多 1 秒，不延长原任务、不取消后续回合。

#### Scenario: Interrupt twice during a tool approval

- **WHEN** 同一 turn 连续收到两条中断命令，迟到的审批也到达
- **THEN** 原审批只取消一次，未启动工具，只有第一次生效的中断可触发观察，后续 turn 不受影响

### Requirement: SessionEnd runs only on retirement of an adopted instance

SessionEnd SHALL 仅同步运行，matcher 只接受 `exit`、`resume`、`branch`、`clear`、`shutdown` 或 `*`。触发主体是已取得实际对话提交权的激活实例。正常退出归 exit，宿主有序关闭归 shutdown，接受聊天内恢复、分支或新建根会话交接后旧实例退役分别归 resume、branch、clear。`/clear` 和 `/new` 共用 clear，声明匹配和 `/hooks` 展示均按这一拼写。每次退役只选一个原因，多个关闭请求共享同一结果。输入仅含事件、真实 Session/thread、受限 cwd、激活身份、`reason`，不伪造 turn。普通回合结束、用户中断、同线程无操作、预览、创建或发布分支或新根、候选准备和撤销均不触发。

新根交接 SHALL 在接受时确定源实例的唯一退役原因。关闭先取得退役权时禁止再接受切换，原实例按实际退出原因退役。接受先成功时，随后到达的退出、取消或重复关闭不得把 `clear` 改写为 `exit` 或 `shutdown`。原因的确定不提前执行命令，也不豁免原有预审、健康或时限检查。候选仅在源关闭成功且真正取得对话提交权后成为激活实例。

系统 SHALL 先停止接收、完成活动操作和普通后台清理，健康 writer 仍持有 lease 且工作区仍可用时，以独立清理上下文执行已预审的命令。单项默认 1 秒，事件累计运行至多 1500 毫秒，期限取配置和剩余额度的较小值。不得弹窗、阻止退出或撤销已接受交接。确定的脚本失败以安全摘要供交互宿主或退出诊断读取。超时后仍由原 owner 等待实际清理及 writer 最终关闭，再释放 lease。writer 已失去可靠写入能力时不启动，进程崩溃后不补跑。退役检查只在原实例内进行。不得因观察追加、重写或更新时间记录，不改变源日志末尾、目录最近排序或目标分支的切点。

#### Scenario: Discard a candidate then accept a switch

- **WHEN** 用户先放弃已准备的目标，之后真正接受另一个目标
- **THEN** 放弃时双方均零结束命令，接受后仅旧实例按 resume 退役一次，源 lease 释放前新实例不能接收输入

#### Scenario: End a source after publishing a branch

- **WHEN** 分支精确前缀已发布且交接已接受，源实例配置已预审的 branch 检查
- **THEN** 旧实例仅在内存中收口退役检查，源与目标日志不因观察追加，目标不继承该任务。重建目录后，`--continue` 仍选最后有真实提交的兼容线程

#### Scenario: Respect the shutdown budget

- **WHEN** 退出检查达到期限而进程等待尚未结束，宿主再次关闭
- **THEN** 只发起一次取消和升级，清理完成前不释放资源、不启动第二次检查

#### Scenario: End the old instance only on accepted fresh handoff
- **WHEN** 用户先放弃新根候选，再通过 `/new` 完成交接，源实例已预审匹配 clear 的检查
- **THEN** 放弃候选不触发任一方的退役检查。接受后仅源按 clear 退役一次，执行时源租约仍有效，命令不接收标题、旧聊天正文或目标授权。目标不继承决定，其 SessionStart 遵守新根的 startup 时机

#### Scenario: Resolve shutdown on either side of fresh handoff acceptance
- **WHEN** 源存在已经预审的退役检查，宿主在准备就绪后有序关闭，分别让关闭先于接管或让接管成功后尚未开始关闭源时收到退出
- **THEN** 在原健康条件满足时，前者只按 shutdown 退役一次，后者只按 clear 退役一次。尚未取得提交权的目标不执行任何结束检查

#### Scenario: Avoid synthetic start or end events for a saved but abandoned target
- **WHEN** 新根已保存但尚未取得对话提交权即被放弃，之后用户显式恢复这条空线程
- **THEN** 原尝试不对该目标触发启动或结束检查。另行恢复只在首个合格对话按既有 resume 规则处理，不补跑 startup，也不引入 SessionStart 的 clear 事件

### Requirement: Observation does not acquire control

本规格六类事件 SHALL 只使用当前激活实例预先审查的声明，未授权、无交互、无匹配均不启动进程或索取新信任。命令依据退出状态报告结果，exit 0 通过，其他退出为检查失败。原始流仅用于有界清理，不能解释为模型反馈、审批、重新执行、控制或终端指令。同步与异步都沿用相同限制。用户能按事件、来源、声明、触发原因和安全状态定位一次检查。

本规格六类事件及 PreModelRequest、PostModelRequest SHALL 共用受限命令与清理所有者。同步及异步模式均由当前实例在内存中确认接纳和结束，运行记录只用于实例内有界详情或当次安全退出诊断。禁止写入 Hook 运行记录、业务记录或原生历史，禁止恢复、重放或充当授权和反馈证据。保持原始业务提交、取消和失败分类，资源清理不确定仍须停止新准入并等待终局。

除 SessionEnd 的专属期限外，上述观察每次触发 SHALL 从可派发时起共享 1 秒绝对期限，所有同步和异步声明共用剩余时间，单项取配置与剩余时间的较小值。无可用额度时跳过未启动项。已经接纳的项超时须取消并等待实际清理。不得因分流、排队或逐项执行获得新的一秒。

#### Scenario: Share one observation deadline
- **WHEN** 同一最终失败匹配多个同步和异步观察，其中一项用完剩余期限
- **THEN** 未启动项报告跳过，已运行项进入清理，不延长下一个命令的截止时间，不新增任何观察日志记录

#### Scenario: Keep an untrusted observer passive

- **WHEN** 会话结束或最终失败时用户没有预审相应声明
- **THEN** 不出现命令授权框，不执行脚本，原终态独立收口

### Requirement: Child observations correspond to actual startup and a single terminal decision

父实例 SHALL 仅在关联子线程已发布且首回合的字面首输入对确认后触发一次 SubagentStart，时机早于第一次子请求。仅有 turn_started 不构成启动。真实启动且 `subagent_finished` 已确认后才可触发一次 SubagentStop。在线正常收尾必须成对触发，不确定或中断恢复不得补发。输入固定为 `hook_event_name`、`session_id`、直接父的 `thread_id` 和 `turn_id`、`cwd`、`subagent_thread_id` 及 `subagent_type`。仅 SubagentStop 必需额外的 `status`，只允许 `success`、`failed`、`timeout`、`cancelled`。不得向观察命令传递任务、答案、工具参数、文件名、请求、凭据或推理。同步与异步合计最多 8 项，共用每事件 1 秒绝对期限。只观察，不重试、改写或唤醒。

#### Scenario: Differentiate actual startup
- **WHEN** 准入被拒、子日志只完成创建、普通分支切换、普通对话或离线重放
- **THEN** 两个事件均不触发。对子执行不得派发普通 SessionStart、Stop、模型请求观察或父工具检查

#### Scenario: Observe a cancelled run
- **WHEN** 子首输入已确认且启动观察已触发，随后取消与成功竞争
- **THEN** 仅在实际胜出的完成凭据确认后，按其状态触发一次停止观察。取消收尾使用独立有界清理期，已禁止新进程时不启动脚本

#### Scenario: Limit observation authority
- **WHEN** 未预审、非交互、平台不支持、合并超额、脚本超时或返回控制内容
- **THEN** 不具资格时零进程，超额整组跳过。观察错误及输出不改变任务结果，不放宽现有清理和关闭规则

#### Scenario: A durable turn start alone is insufficient
- **WHEN** 子日志已写 turn_started，但首输入预检失败、写入前取消或进程退出
- **THEN** 无启停观察。首输入已确认但尚未发出首个请求便取消时，按已启动任务的可证明终态处理。离线恢复一律不补观察
