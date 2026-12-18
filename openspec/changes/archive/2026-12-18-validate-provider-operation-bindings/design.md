## Context

基线 `1cd420e`。见[提案](proposal.md)与[装配增量](specs/architecture/single-current-contract/spec.md)。下列路径相对 `internal/`。当前两个正式适配器已有相应实现。以下缺失场景是可构造的边界风险，不代表已经发生线上故障。

- `runtime/provider_operations.go` 在 `New` 中做十次断言，忽略未命中结果。`inputEncodingFits` 把编码器缺失与编码超限都表示为 false。`commitToolOutputs` 在执行之后才检查输出准备器。任务和提问的专项预检保护不了所有工具。
- `app/app.go` 先通过 `sessionService` 创建或恢复会话，再装配工件、执行器、投影和 Runtime，随后结算未完成回合，最后安装扩展及启动来源。仅在 `runtime.New` 增加检查不足以保护根日志、恢复修复与候选发布。反过来，提前加载新 Hook 配置来决定旧日志能否恢复，会破坏现有恢复顺序。
- `provider.Factory` 与实际 `Conversation` 都有 `Capabilities()`。`provider/openai/provider.go` 在 HTTP 回退后会收回 `PreviousResponse`。`provider/anthropic/provider.go` 不声明它。两者都没有给独立异步交付、Stop、SessionStart、压缩或方案投影单设布尔标记。
- `tool.NewBinding` 要求当前全部执行组件及策略。`samplingInputFor` 始终携带完整或 Plan 目录，`ForPlanMode` 从十项筛出七项。`fakeConversation`、`controlledConversation`、`orderedConversation` 只声明 Streaming，但现有测试可能同时装入全目录。这是装配与替身意图的真实差异。

## Goals / Non-Goals

- 绑定只从将实际使用的实例取得。能在装配时确定的配置错误不进入命令、日志提交或执行阶段。运行中才能知道的数据错误仍在实际边界判定。
- 保持策略小接口和现有 Provider 生命周期。没有新配置开关、能力位、工具子集、默认空实现、按厂商分支、试运行或重试。无新网络调用和文件格式。G06 负责执行过程，G07 管工具组，G09 管流强制清理，G11 再拆资源装配。

## Decisions

### D1 一次绑定，按事实出现的先后检查

采用私有字段的 `runtime.BoundConversation` 值。`BindConversation` 是纯内存入口，只持有将实际使用的 Conversation、`bindProviderOperations` 一次取得的十项策略、同一次解析的缓存与自动压缩策略。两项策略决定操作需求，从原 `Config` 移入此值，预算、恢复证据、工具目录和生命周期资源留在原边界。`runtime.New` 的首参改为该值，拒绝零值，不另留裸会话入口。由 App 将同一实例交接给一个 Runtime，不在切换、分支或恢复之间复用。值拷贝本身不能证明独占，沿用操作准入和原有资源所有者。

- `app/provider_binding.go` 选择并打开工厂，`sessionProvider` 的在线路径接收与工厂相同的已解析设置。`emptySession` 和 `service.restore` 在首次使用会话前确认返回值及 family 与本次身份、wire 一致，避免在 `ProjectHistory` 之后才发现实例无效。保留空会话不可用和已保存身份不符的分类。通过 `bindTranscriptProjector` 从同一实例取得宿主展示接口。`assembledSession` 的在线结果移交绑定和展示投影，恢复后的历史刷新也读取该实例。即使只读阶段曾使用裸会话，后续也没有另传会话覆盖操作的入口。
- 静态需求以真正调用的 Conversation 为准。`Factory.Capabilities()` 不能替它证明能力，也不在会话创建前据此拒绝或按整份位图比较。按 `WithDefaultCachePolicy` 和 `ValidateFamily` 处理有效传输策略，按 `Threshold()` 的可用标志判断自动压缩。实际会话的 `Streaming`、输入、输出和 D2 需求无条件核对。`New` 保留标识、预算、真实工具绑定与模式的校验。共享流程不再探测接口，不把动态能力布尔值冻结到下一次请求。
- 缺静态操作、所需声明或展示接口用 `fault.CodeInvalidConfiguration` 及稳定英文原因，不含正文、凭据、请求或原始配置。真实输入超限、候选编码错误、日志损坏、取消与占用仍由原边界分类。不得探测性调用 `Stream`、`Prepare*`、预检、清理或网络。
- 保留小接口。合并成全能 `Conversation` 会要求只读消费者和未启用路径提供无用操作。另建注册表、断言掩码或允许自由组合的选项也无法保证实例一致性。新增的纯校验只读已有绑定，不能代替执行和清理。

### D2 在执行器就绪前推导需求，实际目录只构造一次

**审查结论**　`app/app.go` 在日志移交后打开线程工件库并组装 `tool.Components`。`tool/binding.go` 的 `NewBinding` 将完整组件与声明同时封闭。若提前发放完整 `CatalogSnapshot` 再传给另一组组件，反而增加了配错目录的入口，也让无关消费者承担迁移。按 `architecture/single-current-contract` 保留该构造签名及唯一的正式目录来源。

1. Tool 将 `catalog.go` 中 `FacadeCapability` 已有的固定能力枚举提取成同包可复用的纯值，复用 `facadeWireKind` 和 `PlanModeAllows`。向 Runtime 仅提供当前 family 所需的传输种类和是否含补丁的只读查询，不暴露 schema、执行权或新的注册入口。Default 是必经的完整集合，Plan 从它过滤且不改传输，静态需求取完整集合一次即可。不在 App 或 Runtime 维护第二份工具清单，也不让 Tool 依赖 Provider。
2. 结构化要求 `FunctionTools`，自由格式要求 `CustomTools`，`CapabilityPatch` 另需 `FilePatch`。Anthropic Edit 是结构化补丁，OpenAI 的补丁使用自由格式。这两个事实只用于检查 Tool 映射与验收，运行时不能按厂商分流。两种模式都要求完整 `ToolResultPreparer`。本地调度与 `ParallelToolCalls` 独立。没有无工具聊天模式。
3. 在真实目录的既有构造校验中让 `Facade.validate` 对照同一 `facadeWireKind`，当前它只验证传输类型合法和定义形态，未强制该映射。保留 `newCatalogSnapshot` 的唯一性、每家数量、模式、排序检查及 `New` 的实际视图校验。使用两家真实 `View` 逐项对照早期投影与 Default 十项、Plan 七项，验证声明字节和指纹。不能仅比三个布尔值掩盖错项，也无需在生产生成第二份快照比指纹。组件缺失仍由 `NewBinding` 拒绝，不能为补偿后期装配失败而改写已发布日志。

### D3 十个绑定的启用矩阵

表内操作名沿用 `runtime/provider_operations.go`。基础会话已经静态提供流、历史和窗口投影，另由 App 负责 `TranscriptProjector`，不将它们混入十项可断言操作。

| 绑定及消费者 | 何时必需 | 检查后仍保留的行为 |
|---|---|---|
| `inputEncoding`，`input_commit.go`、`input_queue.go`、`plan_review.go` | 聊天接纳前必需。首轮、追加、前缀预算和批准计划都依赖同一编码器 | 对实际输入做无副作用编码和事件、记录体量检查。真实超限仍可拒绝 |
| `userInputs`，`input_commit.go`、`auto_compaction.go` | 聊天必需。不能仅有编码器 | 完整候选仍做 Preview、请求检查及安装或丢弃。预估候选不能成为已提交输入 |
| `toolOutputs`，`runtime.go`、`task_progress.go`、`user_question.go` | 任何可见工具及尚需配对的恢复。`ToolResultPreparer` 一次断言须同时具备 `PrepareToolOutputPreflight`、`PrepareToolOutputs` | 不合成调用探测。任务、提问在原边界按实际调用预检，其他工具仍整组配对。实际输出不合法或安装失败走原有失败路径 |
| `async`，`async_delivery.go` | 交互下可产出送模反馈的异步声明，且有工具后无新输入的独立交付路径 | 输入前缀、联合续轮分别使用已准备候选的 `PreviewAsync`，不通过独立能力重新准备。候选内容、请求尺寸及预算仍在试选时判断 |
| `stopEncoding`，`stop_hooks.go` | 可执行同步 Stop 且允许 `feedback=model`，必须能在保存 continued 决定前验证反馈编码 | 保留实际反馈大小、额度、取消和编码失败规则。异步 Stop、无反馈与无交互信任拒绝无需该编码器 |
| `stop`，`stop_delivery.go`、`stop_recovery.go` | 可产生上述继续决定时与编码器成对。恢复 `PendingFeedback()` 另行要求此准备器，即使当前禁用 Hook | 在线支持仅反馈和带纠正输入的候选。恢复只准备已承诺反馈，不重新要求编码决定、运行脚本或领取队列 |
| `sessionStart`，`session_start_input.go`、`session_start_compact.go` | 交互宿主中同步且允许送模，并匹配未消费的 startup/resume 或可达 compact 来源 | 现有一个接口同时覆盖真实输入与 checkpoint 后上下文。只观察无正文时不要求。异步启动按异步规则 |
| `compaction`，`compaction.go`、`auto_compaction.go` | 已解析策略的 `Threshold()` 有效时提前要求同时具备 `PreflightCompaction` 与 `RunCompaction` | 未启用或窗口不可用时不强求。手动请求缺能力保留 `invalid_command` 预检拒绝。空窗口、真实预算不足、忙状态和失败抑制保持独立 |
| `continuation`，`releaseFailedContinuation` | 有效 `CachePolicy.Transport()` 为 `OpenAIWebSocketAuto`，或绑定时实际会话声明 `PreviousResponse` 时要求 `ContinuationResetter` | 只验证清理能力，绝不据此授予增量资格。沿用原清理 owner、回退和只读查询语义。回退不会使已绑定清理责任失效 |
| `planProposal`，`plan_review.go` | 保持可选 | 仍按当前交互代次、成功末样本、空闲与计划模式检查。缺少投影或没有可审阅正文时不提供邀请，不阻塞会话或从事件拼接正文 |

`provider/async_context.go` 的 `PreviewAsync` 由具体候选持有的 `asyncExtension` 提供。有方法不保证带有可用的扩展函数，独立准备器也不能证明联合候选合法。两家适配器用真实输入、带 SessionStart 的输入、无调用样本和工具后独立增量验证。缺扩展或数据非法按真实错误退出，只有既有预算拒绝可以缩减反馈后缀。禁止为装配探测制造候选、重建基础提交权或把异常当成无反馈。选择、取消和最终处置归 G06。

### D4 在线装配和恢复的检查位置

把检查放在会话已真实创建且尚未授权后续动作处。`app/provider_binding.go` 的在线输入持有已解析策略。`sessionService` 只将取得的实际会话、验证后的恢复结论交给同一装配函数，不依赖具体厂商。只读 `restore` 可返回待验证的原生结果，执行入口与只读回退点明确区分。校验成功后复用同一绑定，不重新打开工厂、申请租约或发起第二次恢复。

| 路径 | 放置点和失败保证 |
|---|---|
| 普通创建 | `emptySession` 取得实际会话后，`service.create` 调用 `CreateRootJournal` 之前完成在线与宿主投影校验。身份生成和已有根目录取得可以在前，不创建可见日志 |
| 在线恢复、继续、会话切换 | `service.resume` 持有独占 lease。`service.restore` 完成身份、原生证据、checkpoint、计量、任务及取消检查，由 `service.resume` 消费一次 `plan.TurnRecovery()`。在 `ConfirmJournalDurability`、`recovery.mutating()`、`Repair`、启动 writer、补写独立事实或终态之前核对在线及恢复需求，保留接管前取消检查。失败走原关闭与清理记录，损坏或占用按原优先级返回 |
| 新会话暂存、分支、历史回退目标 | `createStaged` 在目标空会话或还原成功后、`stage.Sync`、`creation.admit` 和 `Publish` 之前校验。允许已有临时暂存，失败关闭并清理，不转交 lease，不把能力缺失送入 `MarkBranchSourceUnsafe` |
| 纯读取 | `picker_rewind.go` 的只读来源 `restore`、目录、预览和原生读取器不经过在线接管，不新建 Runtime，不索取工具执行器或额外凭据 |
| 交接给 Runtime | 后续工件、执行器、实际目录、查询绑定和恢复分派顺序保持。线上缺失策略不应拖到 `hooks.recovery.mutating()` 才报错。真实资源启动失败仍按既有资源及已接纳发布规则处理，不承诺撤销已发布日志 |

仅从 G05 已分类的值决定增量需求。`nil` 和 `InterruptedTail` 不增加操作。`ToolRecoveryPlan.Outputs().Committed()` 为假时须具备整组输出准备器，当前完整聊天绑定已保证，不为已配对或不确定但已配对的组再准备输出。`StopRecoveryPlan.State().PendingFeedback()` 为真时只额外要求 `stop`，未经决定或已经交付均不要求。已终结的 Stop 不会产生新的待恢复决定。不要调用 `Calls()` 复制全部证据、二次分类或读取新 Hook 来推断旧义务。

仅为待交付反馈在绑定上提供窄检查，App 在上述写入前调用。直接调用 `ReconcileStopTurn` 时，在原计划验证、健康和排他准入后、任何写入前复用。`ReconcileToolTurn` 直接消费已保证的输出操作。不要另建恢复分派器或把绑定反向传给 Session。缺准备器与真实 `PrepareStopContinuation` 拒绝已保存内容分别验证，后者保持恢复数据的原错误分类。若准备与写入成功后才发生投影错误，由 G06 保留日志事实并报告，不回滚到准入。

### D5 对拟生效的 Hook 选择检查一次

**审查结论**　`InstallHookCatalog` 会更换激活、代次及授权表，`InstallSessionStartSource` 单独写入来源。`ManageHooks` 的 `applyHookChange` 使用布尔返回，控制循环会把拒绝映射为 busy。发布后再检查或仅在这个布尔分支返回 false 都会丢失必要信息。

1. 启动时复用 `InstallHookCatalog` 的 Domain 验证，在替换激活之前检查拟安装快照。`InstallHooks` 共用此入口。App 先安装目录再登记来源，两者谁后到谁检查该次新增的组合。无来源不猜 startup，已消费的 startup/resume 不因 reload 复活，手动压缩可用时即使未启用自动阈值也要考虑 compact。来源登记失败不写来源、不替换前一步的有效状态，App 按现有失败清理退出，不交接半就绪宿主。共享 `HookCatalog` 为新实例取出的快照重新按本实例核对，不复用旧实例授权或判断。
2. 复用 `HookSnapshot.Enabled`、`HookScope.MatchesSessionStart` 和 `HookFeedbackPolicy.ValidMode`。只考虑交互宿主、安装时 `availability == HookOK`、无来源诊断并且作用域可达的模型反馈声明。`domain/hook_selection.go` 对带诊断的快照整批拒绝，不能借准备器检查覆盖该诊断。重载得到有效快照时再按新集合判断。同步 Stop 需要编码和交付，同步 SessionStart 需要对应输入操作。异步仅有 PreToolUse、PostToolUse、PostToolUseFailure、UserPromptSubmit 和 SessionStart 可带正文，按异步要求检查。其他同步反馈走既有输入、工具或压缩路径。无交互时不增加反馈要求，保留同步 Stop 等已有信任拒绝。
3. 静态需求按有效声明的潜在路径判断，不授予信任。不要依据本次尚未授权、暂时没有可消费项或单次目标匹配超限免检，停用另一声明可能让余项重新落入上限。执行阶段仍由现有规则处理坏来源、匹配超限、拒绝、沙箱与实时预检。信任、委托、撤销、重置和停用不引入新的声明，无需反复验证或妨碍收权。
4. `ManageHooks` 在原空闲许可内核实代次、动作和目标，保留加载诊断与取消的优先级。仅对 reload 和 enable 推导变更后的有效集合。按 `hookState.publish` 的完整 `HookReference` 继承仍存在项的停用状态，改变修订的同名项重新判断。启用只从停用副本移除目标。锁内仅复制有界状态，锁外计算需求，不调用 Provider 或试跑脚本。缺操作由 `ManageHooks` 在提交命令前返回 `invalid_configuration`，已过期、忙或取消仍走原规则。
5. 复用原 `hookChange`、`Expected` 与许可携带已核对的同一候选或启用动作。控制 owner 提交时仍检查许可、代次、宿主、等待者与空闲状态，禁止重新加载、接受裸命令或跨代次复用结果。只有通过才进入 `publish/manage`、代次推进和旧反馈清理。失败时原快照、共享目录、启用集合、信任、委托和反馈不变，释放许可。无需新协议状态、二次回滚或另一把锁。

### D6 对替身和架构门禁的处理

- 区分测试需要表达的边界。离线 reader、仅测试回放或工厂失败的替身保持最小接口。走完整聊天构造的场景已启用完整工具目录，复用 `runtime_test.go` 的真实配对和预检夹具，或将流控制替身与本地真实装配的操作组合。保留原阻塞点、取消、请求计数、身份与回调断言。`session_service_test.go` 的可执行成功样本使用满足本路径的工厂结果。故意缺失的替身用于拒绝对照。未启用的 Stop、异步、压缩、续写及可选的方案审阅投影不得强迫补齐。
- 负例直接从满足条件的窄接口组合中去掉目标操作，保留其他必需项并断言错误来源。不能让测试因缺另一项、没有合法日志或没有配置工具而提前通过。禁止依据替身类型或单一 `Streaming` 标记绕过检查，禁止测试专属放宽开关、空方法或虚假成功。
- `architecture/provider_flow_test.go` 已把 Provider 断言限制在装配点。保留 `bindProviderOperations`、`bindTranscriptProjector`，不扩展豁免、不在共享流程按实现或厂商判断。新入口只组合已绑定的值。App 先核对读取证据，再进行装配，避免让只读 `restore` 依赖在线能力。
- G10 可独立先实施。G06 合入时保留单一构造路径，把冻结策略传给各操作。G10 不移动 `runTurn` 和 `agentLoopRunState`。若顺序反转，沿 G06 的新操作入口注入同一绑定，不退回会话上的临时状态或分支内断言。双方共用待交付 Stop 的恢复前缀和管理许可用例。G10 核对写入前准入与拟生效内容，G06 核对接管排他、提交后的必要投影、终态与重开。交付落盘后投影失败只允许按日志补未完成事实，不得重新准备已交付的反馈。

## Risks / Trade-offs

- **校验时点过早。** 尚未可达的扩展不能成为日志恢复前提。只检查已经确定的条件。新 Hook 在既有恢复之后单独接纳，拒绝该批配置不承诺撤销更早的合法恢复记录。
- **静态需求与实际目录可能漂移。** 同一能力与传输映射、组件闭合检查、真实视图和双协议请求对照共同约束。在有序声明或缓存指纹变化时先查原因，禁止刷新 golden 掩盖偏差。
- **错误覆盖。** 延续 ADR-0007 对验证与修复的顺序。对照坏日志、真实预检失败和缺策略，检验错误码、日志字节、来源可写性和最终资源关闭，不靠错误文案分派。
- **跨包迁移成本。** 必须同步改造调用处，保留各风险夹具。基线 `2P - 3T = 11`，业务代码行数不变时仅可再容纳 3 行测试，脚本预算已满。优先合并重复装配，按变更后的全树实测净成本，禁止为满足比例保留空生产层。

## Migration Plan

先用现有完整目录和双协议样本固定成功基线，并证明缺失绑定的晚失败。复用 Tool 的纯映射后整体切换绑定、构造和 App 交接点，再接入恢复与 Hook 路径。迁移中保持每个可交付状态只有一条生产路径。检查所有调用方、负例和动态回退后再验收。若发现生产合法路径误拒，撤回本变更的装配及其调用方，保留 G06 已完成的生命周期调整。无数据迁移，不回滚真实会话记录，不留下兼容构造器。
