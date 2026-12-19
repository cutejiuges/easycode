## Context

基线为 `2913635`。本次新增保证见[宿主资源增量规格](specs/runtime/input-control/spec.md)。现有 `runtime/input-control` 已定义宿主脱离、许可和接管规则，`session/resume`、`session/branch`、`session/fresh-session` 已定义持久化事实。这里收敛应用如何兑现这些规则。

| 当前路径 | 源码事实与风险 |
|---|---|
| `internal/app/app.go` 的 `openChatResourcesWithSnapshot` | 从 Provider 解析一直执行到恢复、扩展安装和 `NewChatSession`。现有 `resourceCleanup` 可逆序回收，但查询在初始化成功后才登记，多个错误出口需推断谁持有资源。`selectContinueThread` 成功路径同时有显式及延迟关闭，早期失败的延迟关闭结果被忽略 |
| `Run`、`runStreamJSON`、`runStreamWithEscalation` | 单次模式的 `Start` 失败丢弃关闭错误，正常路径先同步等待 `headless.Run` 返回才开启关闭期限。流式模式另建 `AgentLoop` 并把 `resources.session` 置空，升级只监听父取消 |
| `internal/headless/runner.go`、`stream_runner.go` | 单次 JSON 在增量写失败后中断并排空。流式 `handleOutput` 和 `handleReader` 先调用同步等待的 `requestTransport`，随后才执行 `requestStop`。`running` 等待读取者，而 `cancelRun` 延迟到返回，关 stdin 也无法取消已进入 `PrepareInput` 的读取栈 |
| `internal/runtime/agent_loop_command.go`、`session.go` | `emitResult` 先发送有序输出再回复提交者。`Shutdown` 会停掉宿主投递。若过早关闭会话或停止排空，可能丢失终态或让控制停在发送上 |
| `internal/fault/public.go`、`cmd/easycode/main.go` | `fault.Project` 优先检查整个错误链中的取消。`renderOutcome` 会为 `ReportPending` 的 JSON 输出错误。把主因与清理错误不加区分地合并，可能改变错误码或重复报告 |
| `chatResources.close`、`forceCloseProvider` | 已有最终完成信号，但运行器升级和常规关闭用 `providerClosed` 布尔值衔接。该值无法表示关闭进行中和最终错误。`Shutdown` 返回错误既可能是等待到期，也可能是已结束的运行结果 |
| `chat_environment.go`、`picker_executor.go`、`picker_owner.go` | 终端长期持有根资源与扩展，候选先启动控制并加载首屏，再等待接受。源许可、目标发布、候选就绪和真正激活分别有独立决策点 |

这些是现有调用关系和可验证的失败窗口。当前已有逆序回滚、真实租约和交接保护，不能据此认定已经出现并发数据竞争或资源永久泄漏。

## Goals / Non-Goals

**目标**

- 在每个可失败的步骤上，能指出谁仍有权关闭、哪一步转移所有权、失败后哪些事实必须保留。
- 宿主终止时有独立于运行器返回的升级途径，Provider 只关闭一次，writer 与共享根保留至最后一个使用者完成。
- 保持 G10 能力绑定、G05 恢复决策和 G07 工具提交顺序。这三者不由新的应用装配逻辑重新判断。

**非目标**

不改变公开 CLI、headless JSONL、RuntimeCommand/Event、Session 记录、权限或扩展发现策略。不引入通用生命周期框架、服务定位器、全局注册表、候选引用计数或新跨包接口。第五阶段处理 TUI 的操作取消和子模型。本阶段只管宿主已接纳的会话资源。

## Decisions

### 1. 分开装配、持久化和运行控制

建议在 `internal/app` 内按下表拆分。`app.go` 保留参数、配置与宿主分派，`chat_assembly.go` 负责有序组合，`chat_shutdown.go` 负责已交付实例的关闭。沿用 `assembledSession`、`chatRoots`、`chatExtensions` 和 `resourceCleanup`，每一步只传递实际使用的类型。文件位置可随现有职责微调，验收以所有权和可见副作用为准。

| 步骤 | 负责的决定 | 对后续的保证 |
|---|---|---|
| 解析和只读输入 | `openChatResourcesWithHooks` 校验插件目录，读取或借用项目指令快照，解析 settings 与 Provider 绑定。加载配置、读取环境与项目目录使用显式操作 | 纯绑定与 I/O 可分别识别。`New*` 不探测目录、启动任务或打开资源 |
| 取得根与选择目标 | `acquireChatRoots` 完成仓库、artifact 布局、工作区校验。创建 `sessionService` 和工作区工具。`--continue` 只用 Catalog 选候选，局部作用域统一关闭一次并保留失败，关闭失败不继续打开目标 | 仍把期望目录交给实际恢复路径复核，预览及列表借用仓库时不取得关闭权 |
| 打开 Provider 与会话 | `binding.open` 后立即登记关闭。`bindSession` 交给 `create`、`resume` 或 `createStaged` 中的唯一分支。只有成功返回 `assembledSession` 后外层才登记 writer 清理 | 失败由当前持有者完成回滚。外层不重新取得 lease 或重开 writer |
| 取得会话存储并完成纯绑定 | 持有独占权时 `artifact.Open`，依据已提交的 `ToolArtifactReferences` 构造引用并 `CleanWithReport`。显式取得命令环境，保持 artifact 边界及工具顺序，绑定 `tool.Binding`、上下文与推理设置。创建查询后立即登记关闭，再装入 Stop 与 transcript 历史 | `chatRuntime.New` 使用已验证的 `assembled.bound`、原生提交、任务、用量、缓存基线、投影和同一个 journal。纯绑定不发请求、不启动控制循环 |
| 完成本地恢复 | 消费既有 `pendingTurn`，仅按 `ToolRecoveryPlan` 或 `StopRecoveryPlan` 分派。成功后刷新历史投影，逐条写入延后的异步 Hook 收尾，最后 `finishJournalRecovery` | 清楚区分本次恢复写入和随后在线写入。恢复失败不装载新脚本、不重跑旧工具或 Hook |
| 启动输入与安装扩展 | 复用环境中已发布的扩展或首次 `loadChatExtensions`。工具和输入使用同一技能源。`workspaceInputSource.Start` 使用会话生命周期，成功即登记关闭。安装输入、Hook 及交互 SessionStart 来源 | 继续区分 startup 与 resume，保留分支的恢复缓存基线和新根的空历史。所有可失败步骤结束后才发布新扩展 |
| 交付与宿主启动 | 在最后一个可失败点后复核操作取消。在同一非阻塞交付步骤发布首次扩展、移交完整资源并解除回滚。单次及交互入口在启动前创建并绑定实际 `ChatSession`。stream-json 只持有 `AgentLoop`、`preparedControl`、`StreamRunner` | 不以 `interactiveApprovals` 或 `session == nil` 推断宿主模式。已交付后的启动、运行器创建或首屏失败归接收者，调用同一最终关闭路径 |

**装配拆分的验收边界。** 外层只编排阶段和唯一回滚栈。身份、投影及 writer 移交保持在 `sessionService`。取得执行环境、打开存储等动作先于纯内存绑定且显式可见。`chatResourceHooks` 保留已有局部注入用途，不能继续填入中间资源或状态标记。测试构造与生产入口共享实际控制装配，不增加为兼容旧测试而创建的空闲会话。

**Catalog 的范围。** `selectContinueThread` 在 `Open` 成功后仅注册一次关闭，`internal/session/catalog/storage.go` 在打开或加载失败时自行释放已取得的 store，外层保留原始错误，不重复接管。成功选中也要待关闭成功才交付 ID。查询失败时关闭错误独立留存，不覆盖主因。当前重复 `Close` 在第二次调用时通常是空操作，未证明重复释放底层句柄。列表和预览继续使用 `finishSessionRead` 的失败判定，不能混入在线会话装配。

### 2. 保留 Session 的单一写入与恢复事实

- **普通新建**　`session_service.go` 先用目标身份形成空会话、校验能力及 `bindOnline`，再 `CreateRootJournal`。缺少已启用操作时不能发布新 journal。
- **继续与恢复**　`Repository.Open` 取得独占 lease 后才 load、校验元数据、期望工作区、Provider 及 native/checkpoint、用量和投影。G05 产出恢复计划，G10 绑定成功后才允许按需确认初始根或分支的耐久性、修复尾部并启动 writer。以 `started.transferred` 区分 lease 归属。writer 已接管后的失败由其最终关闭释放 lease，不能出现无锁重开窗口。
- **恢复顺序**　`sessionService` 继续负责中断压缩、PostCompact、SessionStart、PromptSubmit、独立 Hook 及普通中断尾部的既有收尾。需要 Runtime 的工具或 Stop 计划和延后闭合项才交给上一步骤表。只计入已 Sync 的写入，不能按装配成败推断持久化结果。
- **新根、当前分支和历史分支**　`session_branch.go` 继续负责准备、恢复或验证、`bindOnline`、`stage.Sync`、布局复核、`creation.admit`、`Publish`、`TakeLease`、关闭 stage 和启动 writer。按持有者分别清理 stage、已取未交的 lease 或 writer。发布接纳后等待真实结论，取消不能撤销发布。保留未发布、已发布和持久性不确定三种结果及实际 ID，严禁删除已发布文件来模拟回滚。
- **错误证据**　`recoveryAttempt` 分别记录启动写入尝试、已确认写入、不确定写入、artifact 报告和清理失败。`finishManagedJournal` 在等待到期后继续取得同一 writer 的 `CloseResult`。候选恢复回滚使用 `cleanupError()` 区分先前 poison 与本次最终 Sync、描述符或 lease 释放失败。在线最终关闭用 `err()` 保留完整结果。无 attempt 的普通启动同样等到清理完成。
- **只记录一次**　目前 `recoveryAttempt.closeJournal` 会自行记账，`openChatResourcesWithSnapshot` 的外层 defer 又将整个栈的结果登记。保留服务内部未交付时的记账。交付给装配栈后让 writer 清理动作只返回本次结果，由栈统一登记一次，复用同一等待和分类逻辑。装配按逆序清理全部已取得项，不因首个错误短路。错误聚合不能变成第二次关闭。

### 3. 给每项资源指定唯一释放者

| 资源及取得点 | 交付前失败 | 成功接管后的关闭条件 |
|---|---|---|
| 终端快照、repository、layout、workspace | 根未通过 `CheckRoots` 时逆序关闭。通过校验且环境已接收，即使之后本次尝试失败也由环境持有，重借先 `layout.Check`。项目快照在读取成功后可独立缓存 | 交互终端在 `pickerOwner.Wait` 后或启动 owner 前失败的出口释放。headless 由私有 `chatRoots.close` 在 writer 后关闭 workspace、layout、repository。服务只借用同一仓库，禁止再调用一条并列的释放路径 |
| 启动列表、预览与聊天内浏览 | `pickerOperations.execute` 在 `environment.roots == nil` 时沿用临时自有仓库、Catalog 或预览 lease 的清理。已有共享根才借用仓库 | `keepBorrowedRepository` 只免除仓库关闭，本次操作的 Catalog 和 lease 仍须关闭，清理失败继续上报。列表或预览不为取得根而创建在线会话 |
| Provider | `binding.open` 成功立即登记，装配失败调用一次 `Close` | 升级或正常清理使用同一结果，既不操作底层连接也不等其他会话的 Provider |
| writer 与 lease | 服务内部负责未移交的 lease、stage 和 writer。外层仅对成功交付的 writer 逆序登记一次 | 内核终态、Hook、输入准备、查询、存储和传输收口完成后才结束 writer。在线路径在最终 Sync 和关闭完成前一直持有独占权。装配回滚时尚无活动采样，按清理栈逆序关闭，不能与在线退役混用 |
| artifact 存储与 transcript 查询 | 各自创建成功立即登记，先停查询再关存储。维护已发生的变化纳入报告 | `transcriptQueries.Close` 取消并等待读取退出，再关闭 `artifact.Store`，不能提前关闭布局 |
| 插件源、技能目录、Hook 目录 | 新源在 `Load` 前入栈。首次安装全部成功才移交终端，失败只关本地新源。借用的源不入候选栈 | 私有源等输入与扩展使用者结束后关。共享源由 `chatEnvironment.close` 在所有会话、列表与预览退出后先于根释放。不得为一次切换重新发现插件 |
| 文件输入与会话控制 | `Start` 失败由各启动者收回部分启动的工作。已启动输入立即登记，交付前其余安装失败先停输入 | `BeginClose` 停接纳并取消准备，等文件 worker 完成。控制路径由真实宿主负责，不对未启动的 `ChatSession` 无条件等待 `Done` |
| 运行器、终端和 I/O | 启动失败由持有者合并原始错误和关闭结果。已交付后不再执行装配栈 | `StreamRunner` 保持 stdin、stdout 取消与排空责任，`ChatSession` 负责分发，picker 负责候选与当前实例。应用等待它们，不代写输出或关闭其通道 |

装配时用显式的操作 Context 和会话生命周期 Context 替代 `chatResourceHooks.lifetime`。`runInteractiveProgram` 和 `pickerRun.serve` 从终端生命周期派生会话生命周期，操作取消只影响本次选择、加载或首屏。未交付由创建者取消，交付时在任何对外发布前一次移交取消函数。`serve` 在取得非空资源后即移交取消函数，包括控制已启动但首屏失败的返回路径。`PickerPrepared` 发布前必须完成移交。长期资源仅保留取消能力或完成信号。headless 沿用进程的调用上下文，清理等待使用独立上下文。

### 4. 区分发布、准备、接受与激活

| 决策点 | 允许的动作 | 失败或取消 |
|---|---|---|
| 准备源 | `ReserveHandoff` 在真实空闲时冻结源，等待已有后台清理。回溯浏览继续校验匹配的许可和切点。启动选择器没有源，不制造许可 | 许可未取得时不得准备目标。已持有时先处理候选再归还，不自动重启已取消任务 |
| 目标发布 | `executeCreation` 在许可下核对代次、原请求、真实目标身份。分支沿用 SessionID 并生成新 ThreadID，新根的两个 ID 都必须不同于源 | `NotPublished` 没有已保存通知，`PublicationUncertain` 保留真实 ID 并终止接管，只有 `Published` 可继续。`lastCreation` 以发布者证据为准，错误候选不得覆盖或重发 |
| 候选准备 | `finishPickerCandidate` 使用冻结来源。控制已启动、首屏成功且本次仍有效才提供 `PickerPrepared`，不放行输入或激活退役 Hook | 迟到结果先收回本次私有资源，再根据当前请求决定归还许可或继续浏览。保留源草稿、已提交历史及运行设置 |
| 接受 | `pickerOwner.Accept` 在同一状态转换核对当前候选、请求身份、取消、控制存活与 `AcceptHandoff`。源退役原因随接受确定，禁止旧请求再次接受 | 接受前区分可隔离的目标错误、初始恢复失败、源不安全或已退出、真实清理失败。后几类按现有 fatal 规则结束宿主。接受后禁止释放许可回到源 |
| 激活 | `pickerRun.activate` 只取消准备操作。先完成源控制、适用的 SessionEnd、writer 和 lease 关闭，再复核宿主及目标，移交当前实例并 `ActivateHooks`，最后发布 `PickerActivated` | 关闭失败、终端退出或候选失活均收回剩余资源并保留发布结论。未激活候选不得执行 SessionEnd，不在 picker 锁中等待 I/O 或控制结束 |

**取消的粒度。** `CancelPending` 仅淘汰列表或预览，`CancelResume` 才取消匹配的整体操作。过期 worker 只能释放自己的候选，不能把仍在使用的许可还给源。只有整体撤销或本次尝试可安全返回时才走 `returnToSource`，按“关闭候选 → 核对源存活和许可 → 等待 Release 回执 → 再核对存活 → 发布返回”执行。已接受时直接走退役。相同 ThreadID 再次激活也须按实例、请求和代次区分。

**可恢复与致命失败。** 启动选择器没有源，沿用 `attempt.fatal()` 对启动写入尝试、确认或不确定写入和真实清理失败的判定。已有健康源时，单独的目标恢复写入或维护变化可隔离，在安全关闭后回到源并保留提示。源不安全、源控制退出、候选真实清理失败或许可释放失败均进入宿主终态。不能用启动规则误杀健康源，也不能在失败时一律回切。

`Runtime.closeHookOwner` 继续结算后台工作并处理适用的唯一 SessionEnd。`ResumePermit.AcceptHandoff` 通过 `retireHooks` 决定 `resume`、`branch` 或 `clear`。应用不自行追加退役记录。终端退出时 `runPickerTerminal` 先等待 picker，再由 `interactiveCleanupOutcome` 合入环境结果。核对本次请求是否已实际展示，仅在未交付时保留 `CreationNotice`。

### 5. 先让停止生效，再等待运行器返回

沿用 `shutdownTimeout` 的五秒作为每个会话首次关停的等待预算。它控制升级时机，与 G09 五分钟建立期限独立。已经启动的控制及其宿主共享首次截止点，后续阶段只取剩余量。以单调时间记录首个终止通知，父取消与内部停止重叠时取先观察者，不因 select 顺序或重复通知重置。正常运行、用户输入、EOF 排空及单回合取消不计时。

| 宿主 | 首次终止如何被观察 | 不能混淆的路径 |
|---|---|---|
| 交互与候选 | 由 `closePickerResources` 发起对应实例的最终退役。取消会话生命周期，`BeginClose` 阻止新准备，`ChatSession.Shutdown` 停止向已离开的界面交付 | 关闭面板、放弃预览、准备候选均不启动源退役。五秒不限制整个选择、首屏或发布操作 |
| 单次 text / JSON | 应用观察父取消，或通过 `headless.ChatSession` 的局部转发，在运行器因协议或增量写失败调用 `Interrupt` 时发出一次通知并转发原控制。运行器继续排空 | 同一次中断不重复提交。首帧写失败发生在 Submit 之前，text 正文和 JSON 终态写失败发生在排空后，均不假设仍有活动采样 |
| stream-json | 应用观察父取消。`preparedControl` 显式转发给同一个 loop，在 `Stop` 阻塞前通知。只有 `Submit` 成功返回 `CommandShutdown` 且状态为 accepted 才发出协议关闭通知 | `emitResult` 先入输出队列再回复提交方。计时从宿主观察到接纳开始，不在解码、输入 EOF、命令拒绝、普通 interrupt 或压缩取消时启动 |

**处理流式宿主内部的等待环。** 只在应用包装 `Stop` 不足以消除阻塞。`stream_runner.go` 的 `requestTransport` 当前同步等 `request.done`，读者可能正在 `preparedControl.Submit → PrepareInput`，并未停在 stdin。控制端 `emitResult` 又可能等待输出空间。仅关闭 Provider 无法解决这些等待。

1. `StreamRunner` 仍是唯一协议执行者。为命令读取及准备使用从运行上下文派生的可取消范围。首次不可恢复的读取、投影或写入失败先固定原始失败及输出可用性，取消未接纳的读取和准备，发起既有唯一 `requestStop`，再处理描述符关闭。loop 自行退出也先取消尚未结束的 reader。没有启动 reader 时不等待一个不存在的任务。
2. 保留 `ownTransport` 负责描述符关闭。stdin 与 stdout 各有一个固定执行者，独立观察宿主取消。即使输入关闭尚未返回，仍能解除最终错误帧写入阻塞。使运行器可分别发出一次关闭输入、关闭输出的非阻塞通知，已发请求由该 owner 保留至处理完成。退出与请求同时就绪时，先兑现所有已发请求再发布完成。运行器继续排空 `Outputs`、接收 loop 及停止结果，最后等待既有 transport 完成。不能同步等一个可能阻塞的 Close 后才启动停止或恢复排空。无需增加每次关闭的 goroutine。
3. 仅因输入或投影失败而输出仍可用时，保留最后一个错误的交付机会。断管后停止写入。父取消仍可解除初帧、正常交付及最终错误写阻塞。自身取消读取引起的错误不得覆盖原故障。已交付给 AgentLoop 的命令继续等确定回执，未接纳的准备不得变成新输入。不能以取消整条父上下文替代显式 shutdown，否则会丢失控制响应与队列处置。
4. `Run` 返回仍保证 reader、loop、已发起的 Stop 及 I/O 关闭者都已退出。关闭动作本身耗时不可控时，允许超出等待预算，但不得提前报告完成。应用不接管 stdin、stdout 或直接消费 loop 输出。
5. 在原有进程内 `headless.Result` 上用 `TransportCloseFailed` 记录描述符关闭是否明确失败。该标记与运行器的终态交付结果独立。应用把它转换为固定清理错误并汇入会话最终关闭结果。不得传递原始 I/O 文本，也不改变控制接口、命令或机器流字段。

**收敛应用侧等待。** 将 `runStreamWithEscalation` 的固定执行者和缓冲结果复用于两种 headless 模式。另用一个可合并、非阻塞的首次停止通知，承载首次观察时刻。用同一处记录截止点，结果与通知同时就绪时也把已发生的停止预算传给后续关闭。父取消或内部停止时即调用现有文件源 `BeginClose`，不用等运行器退出才取消准备。运行期间不要调用会切断单次投递的 `ChatSession.Shutdown`。只由运行器决定中断、排空和唯一终态。

计时唤醒时先复核最终结果及实际已启动的控制完成信号，单次使用 `ChatSession.Done`，流式使用具体 `AgentLoop.Done`。如果控制已经结束且仅剩宿主交付，继续等待运行器，不把迟到的时钟当成采样超时。尚未进入运行的控制没有可等的 Done。仍在等待控制且预算到期时，记录首次等待超时，在锁外提前关闭该 Provider，随后继续等待原结果。正常返回而此前没有终止时，从常规关闭开始计时。

### 6. 用一个清理方收回资源，分开保留错误与对外报告

**唯一执行者。** 当前 `Run` 私有持有 headless 资源，升级发生在返回 `Run` 的常规关闭之前，两个调用点没有独立并发关闭的必要。将运行器等待和最终清理纳入同一会话清理责任范围。headless 在运行前就固定唯一持有者，先等结果或升级再接续最终关闭。交互由 picker worker 持有。复用 `chatResources.closeMu`、`closeDone` 和最终结果，其他关闭者只在锁外等待，不能越过尚未返回的运行器抢先释放依赖。原有 `forceCloseProvider` 与 `providerClosed` 退出生产路径。

升级和正常收尾由这个执行者消费同一份待关闭的 Provider 引用。提前关闭时只转移这份责任并保存结果，不能清空 Runtime 仍在使用的依赖。最终收尾只关闭尚未消费的引用并汇总一次错误。无需第二套锁、完成通道或通用资源管理器。Provider 关闭只等 G09 自身的工作。禁止从 Provider、运行器回调或文件 worker 反向等待整个会话关闭。

**关闭顺序。**

1. 先停止接纳并取消准备。若是单次模式，等运行器排空后才发起 `Shutdown`。流式运行器已完成自己的控制收尾，不能另关第二个循环。`ChatSession.Start` 部分启动失败已自行取消并等待，宿主只收回其余依赖。
2. `Shutdown(ctx)` 的非空返回可能是运行结果，也可能是等待中断。已完成的运行错误不触发升级。若等待被打断且控制尚未结束，升级一次。即使随后复查发现 Done 已关闭，也要取回同一控制的最终结果，不能漏掉与超时竞争的退出错误。未启动的实例沿用 `Shutdown` 直接返回的契约。
3. 等待文件准备及私有插件源退出，停止查询，再关闭 artifact 存储、尚未关闭的 Provider、writer 和私有根。超时或取消后继续用独立清理上下文等同一资源，不启动第二次工作。`finishManagedJournal` 在原持有者上等最终 Sync 和关闭。没有 Context 的释放直接等待，超时仅记录，不承诺能终止任意磁盘调用。交互共享源与根由环境最后释放。
4. 装配失败没有正在运行的宿主，直接逆序回滚。`resourceCleanup` 继续局部持有回滚动作，使用一次独立清理预算传入可取消的关闭等待，保留超时后再取最终结果。不得只在 `cleanup.close()` 返回后比较墙钟并声称已执行了升级。

**错误优先级。** 内部分别保留启动或运行主因、首次等待中断、实际清理错误。完成时可以 `errors.Join` 供内部检查，选取对外主因时不能把整条组合错误先交给 `fault.Project`。它优先匹配 `context.Canceled`，会让次要清理取消掩盖已知故障。不要把原始错误链放入 `Outcome` 或用户输出。

| 已知结果 | 宿主对外处理 |
|---|---|
| 启动或业务失败且尚未报告 | 先投影真实主因，保留清理证据。没有更早主因时才投影独立的超时或释放失败。G09 上报的响应体关闭错误作为本次释放失败保留，不重置已经确认的业务结果。启动失败不虚构 thread 或 turn |
| 单次 JSON 已写 `turn.failed`，或机器流已交付终止性 `error` | 保持 `ReportComplete` 和失败退出，禁止 `renderOutcome` 再写一帧。stream-json 中单个回合失败并未结束控制进程，不适用该规则 |
| 输出短写或断管 | 保持 `ReportOutputUnavailable`，不再写机器流。失败不取消清理责任 |
| 正常完成后迟到取消，或另有真实释放失败 | 迟到取消不改写已提交终态。真实独立清理失败按现有基础设施错误报告并返回失败，不追加第二个回合终态或修改 journal |
| 交互退役失败与创建通知并存 | 保持清理超时、清理失败、终端输出故障等既有退出优先级。未确认交付的真实发布通知独立保留 |

### 7. 与 G09 的交接验收

G09 只证明底层停止接纳、实际读取退出、消息输出关闭及自有池释放。G11 只调用 Provider `Close`，不直接引用 transport 或重复设置建立计时。升级时的等待关系为“应用等待 Provider → 传输只等待自身清理”，随后应用再等待控制、业务收口和存储。正常退出允许控制先结束再关闭 Provider。应用只依赖 G09 的实际行为完成验收，不依赖主规格提前同步。不能以一次传输关闭充当 durable terminal，也不能要求 Provider 反向等待 Runtime 交还占用。

用一次本地真实 HTTP 阻塞请求串起 G09 和 G11，分别观察请求取消、服务端实际退出、应用取得关闭结果、真实终态和子进程租约探测。用现有可控 Provider 替身单独强制进入五秒升级分支，避免把父取消恰好先解除 HTTP 阻塞误算成升级证据。仅对有因果依赖的节点断言先后，不要求远端通知和本地调度严格同步。

## Risks / Trade-offs

- 仅拆文件会让旧责任更难追踪 → 逐一核对每个取得点及移交点，删除被替代的入口和布尔标记，不保留并行装配或兼容模式。
- 回滚误删真实恢复结果或提前释放源 → 使用持久化报告和真实 lease，覆盖发布前后、接受前后及关闭失败。保留旧 poison 和新清理错误的区别。
- 额外通知误伤健康流 → 只在确定的终止路径通知，复用 EOF、接纳响应、完成胜过取消和断管回归。任意阻塞的外部 `io.Writer` 或磁盘操作没有通用强制中止保证，等待真实持有者退出。
- 验证预算紧 → 优先扩展 `internal/app` 的已有注入点与真实子进程探针。只补独立缺口，避免重复运行相同的跨进程矩阵。

## Migration Plan

以已归档的 G10 和独立验收通过的 G09 为前置。先划清资源和装配边界，再收敛宿主关闭，随后验证候选交接及联合链路。每步保留唯一生产路径，无配置或数据迁移。若回退 G11，保留 G09 的传输关闭保证，已写入的 Session 事实保持原样。
