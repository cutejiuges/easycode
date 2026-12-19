## Context

基线为 `main` 的 `f96e6bc7`。G04 已恢复跨平台依赖与契约检查。G18 的目标和新增约束分别见[提案](proposal.md)与[架构增量](specs/architecture/single-current-contract/spec.md)。

[hooks.go](../../../../internal/domain/hooks.go) 有 737 行。配置拼写、规范范围、声明身份、执行证据和输出文案在同一文件里变化。反过来，[work_mode.go](../../../../internal/domain/work_mode.go) 很短，但一个方法同时决定两个请求字段、一个稳定来源和一项估算。按消费者决定归属，文件长度只用来定位问题。

## Goals / Non-Goals

- 配置只解释拼写。领域层验证规范值，Runtime 选择触发时机并生成阻断摘要，TUI 只决定如何显示，Session 仅恢复已提交事实。上下文规划提供唯一模式文本，两家协议适配器决定字段位置。
- 不改变十五项事件、工具匹配集合、信任和委托、后台接纳、回放、沙箱或 UI 行为。不迁移 Session 数据，不调整上下文容量、提示、缓存算法、工具清单、推理参数或稳定来源顺序。
- 与 G19 可独立合入。G18 只读 `internal/tool` 的目录与权限，仅迁移 `tool/builtin` 中直接引用旧 Hook 入口的测试。G19 负责工具包 API、任务用例和工具系统说明。两项共用的 `runtime/plan-mode` 维持现状。

## Decisions

### 1. 用消费关系确定 Hook 的边界

下表指向基线文件。迁出规则与保留理由一起验收。

| 当前职责 | 真实消费者和约束 | 处理 |
|---|---|---|
| 限额、来源、能力、匹配集合、错误码 | `extension/hook` 和 `extension/plugin` 共享配置上限。输入、输出上限以及 `MaxHookMatches` 被执行、Session、协议和恢复使用 | 留在领域层。64 KiB 配置、单来源 32 条、合计 64 条、单事件匹配 8 条及输出溢出标记保持 |
| 声明、`HookReference.Key` 和 `NewHookCommand` | 规范范围、命令、来源、事件、反馈、异步位、超时和执行环境参与指纹。`FileApprovalOnly` 对用户同步文件类 PermissionRequest 绑定委托环境。`Loader.Capture` 再按实际文件资格决定 `Delegatable` | 保持规范内容、内容指纹、动态委托资格三者的区别。禁止把当前信任、批准或宿主路径纳入指纹，也不能从指纹恢复委托 |
| `HookPlan`、引用顺序、运行身份、结果与决策 | 在线门控和崩溃补偿都依据冻结引用、摘要、序号和结果证据 | 保留强类型构造、校验与严格解码。将相互依赖的执行事实按完整类型和方法组归在同包，不新设运行时对象 |
| 快照、诊断、列表、活动摘要 | `runtime/hooks.go`、`runtime/hook_management.go`、`protocol/hooks.go` 和 TUI。`Enabled` 必须访问私有切片 | 快照的纯查询和过滤与[选择逻辑](../../../../internal/domain/hook_selection.go)同属领域层。停用键、当前来源选择、信任与发布权留在 Runtime，列表值保留副本语义 |
| 事件、输入、范围、目标、反馈 | `hook_event.go`、`hook_target.go`、`hook_input*.go`、`permission_hook_input.go` 与 `hook_observation.go` 约束实际目标。`hook_response.go`、`post_hooks.go`、`hook_feedback.go`、`frozen_hook_feedback.go`、`hook_finished_encoding.go`、`hook_context.go`、`async_hook_context.go` 关联执行、记录与恢复 | 保留封闭事件、模式与绑定关系、规范编码、回放材料。只迁移下文列出的配置拼写和展示规则，其他文件不批量改名或搬包 |
| 配置匹配词、阻断摘要、范围标签 | `decodeSource`、`writeHookGateResult` 和 `hookBrowser` 分别是生产使用入口 | 分别交给声明加载、工具调用编排、终端展示。取消依赖旧领域接口的测试写法 |

先解除对外部语法和展示的依赖。`hooks.go` 保留声明与身份，快照的构造、复制和选择相邻放置，运行事实与其解码、验证一同移动。既有 `hook_event.go` 和 `hook_target.go` 保持各自职责。禁止围绕文件行数继续细分，禁止为跨文件调用导出私有字段、增加回调注册表或复制第二套选择算法。

### 2. 在声明加载时消除别名

[配置加载](../../../../internal/extension/hook/config.go)的用户与项目路径经 `decodeConfig` 进入 `decodeSource`，插件携带插件 ID 进入同一入口。这里承担配置语法，领域层仍决定事件、范围和目标能否组合。

1. 将 `ParseHookMatcher` 的外部拼写处理移到 `extension/hook` 私有函数。领域层为 `HookMatcher` 的 patch、write、exec 定义有类型的位常量，沿用 1、2、4，通配是三项并集。`Valid`、`Matches`、工具范围构造和规范 JSON 保持一套定义，加载器只组合常量。禁止引用 G19 的工具目录、从 facade 动态推导或扩大通配范围。
2. 使用 `domain.HookEvents()` 串起十五项固定顺序。`configEvents` 保留强类型字段和严格解码，只提供一个私有的事件到字段映射。Stop、UserPromptSubmit 仍由 `configUnfilteredGroup` 禁止出现 matcher，含空字符串也拒绝。其余组要求 matcher。未知事件失败，不反射、不遍历无序 map、不用语法宽松的统一结构组装。保持 `SessionEnd` 禁止显式 `async`（含 false）、超时默认值 1 秒与其他事件 5 秒、反馈默认值及来源内 ID 唯一。
3. 配置层只负责将工具别名交给 `NewToolHookScope`，按事件选择已有的无条件、压缩和会话范围构造。领域的 `targetKind`、`ValidFor` 和 `Validate` 独占合法性规则。观察范围需要共享的强类型构造，接收事件和过滤值，同时供声明入口与 [DecodeHookScope](../../../../internal/domain/hook_target.go) 调用，保留观察事件限制。两处切换后移除原 `ParseHookScope`。`ParsePreCompactHookScope` 仅透传 `ParseCompactionHookScope`，六处测试直接使用共享压缩解析后删除别名，保留真实的前后置计划差异。
4. 规范化后仍按原有组和数组顺序生成 revision，再计算声明指纹。`Edit|apply_patch` 合并成一次 patch，`Bash|exec_command` 合并成一次 exec，`Write` 为 write。重复相同字面、空分支、混合 `*`、多余空格、大小写变体及 `fs.patch` 配置值一律拒绝。来源顺序仍为用户、项目、按 ID 排序的插件。匹配集合等价不代表不同声明可以去重。

**三个不同的验证入口**

| 入口 | 应验证的实际内容 | 错误处理 |
|---|---|---|
| 文件加载与候选发布 | 用户、项目与插件共用 `decodeSource`。`Capture` 对用户或项目产生诊断，对错误或超出合并上限的插件返回无效插件 ID。私有文件与其他来源指向同一文件时保留对委托资格的限制 | 不得把插件故障变成全局诊断，也不能在用户或项目来源损坏时仅执行剩余声明。失败的重载不覆盖已安装配置 |
| [进程内信任请求](../../../../internal/protocol/hooks.go) | 声明包含 `HookScope`。经 `DecodeHookTrustRequested` 和 payload 校验绑定目标。工具 matcher 是数值集合。观察范围在独立的规范解码中校验事件和过滤词，观察事件与异步声明不得进入交互信任请求。`Delegatable` 不序列化 | 拒绝错型、跨事件和目标不符。不能根据配置别名重解或根据 UI 回执重建授权 |
| [Session 工具检查](../../../../internal/session/hooks.go) | `HookPlan` 只有 `invocation_id`、`event`、`capability`、`hooks` 引用和 `plan_digest`。压缩检查另存规范 matcher，会话启动另存来源 matcher，见 [pre_compact_hooks.go](../../../../internal/session/pre_compact_hooks.go) 和 [session_start.go](../../../../internal/session/session_start.go) | 不向工具计划添加范围或命令，不在回放时读取配置。严格复核原有引用顺序、摘要、压缩触发和启动来源。进程内载荷往返不能代替回放验证 |

**边界取舍**　不把 `HookEvent.targetKind` 的完整映射复制给扩展包，不为测试添加新的领域便利构造。`NewHookRunResult` 与 `NewAssistantSampleReference` 在当前调用清单中没有直接使用点。它们属于运行事实与采样引用的构造契约，留给第八阶段按强类型边界单独核对，G19 的删除范围仍限工具包。

### 3. 纯选择与触发、执行保持分离

- [Runtime 捕获](../../../../internal/runtime/hooks.go)与候选绑定校验继续用当前停用键过滤快照。无停用项时复用冻结值，过滤后保留诊断、原序和独立视图。`HasAsync` 只是事件预筛，`MatchesTool` 包含异步声明，headless 拒绝条件不能缩成仅看同步项。
- `Match`、Stop、Prompt、压缩与会话的同步查询共用 `selectModes`。先查诊断，再按事件和目标合计匹配数。恰好 8 项允许，混合 9 项含同步时整组失败。纯异步 9 项的同步查询返回空且无错，`SelectChecks` 的完整选择报告 `hook_match_limit`。只有具备后台派发条件才由 `dispatchAsync` 或观察入口记录超额并跳过整组，不能在 headless 绕过 `hook_trust_required`。
- [工具门控](../../../../internal/runtime/hook_gate.go)保持 PreToolUse、PermissionRequest、成功与失败后置事件的独立判定。`hook_triggers.go`、`hook_observers.go`、`hook_background.go` 和 `hook_notification.go` 保留触发时机、迟到结果处理、排队与取消权。`SelectChecks` 校验输入与目标，实际进程入口 [hook_process.go](../../../../internal/tool/builtin/hook_process.go) 仍复核 `MatchesTarget` 与 `MatchesScope`。信任、委托资格与最终工具批准各自生效。
- 领域层保存的 shell、环境、sandbox 标识及委托 PATH、locale 是声明指纹输入。Darwin 的 `hook_process_darwin.go` 等执行文件继续负责兑现这些约束。挪走标识会割裂身份和执行，迁入进程操作会反转依赖。

### 4. 分离两类输出

**模型结果。** `domain.HookSummary` 唯一生产调用在 `writeHookGateResult`。改为该路径私有的纯格式化函数，按原校验生成 `Hook %s:%s stopped %s: %s. Detailed hook output was not recorded.`，依次填入 `SourceID()`、ID、能力和封闭码。保留插件来源限定与非法输入的 `Hook stopped: hook_config_invalid`。不把尚未建计划的简短失败、其他阶段的反馈或转录诊断合并到该函数。

该函数同时服务在线和恢复路径。输出来源和状态须分开验收。

| 路径 | 引用与结果 |
|---|---|
| 在线阻断 | 取 `p.Hooks[blocking]`，不能把已完成数量当下标。`HookBlock` 对应 `denied`，`HookCancel` 和 `HookUncertain` 对应 `cancelled`，其他错误保持原码和状态。按原输入证据冻结，门控决定与工具结果保持同批次 |
| [恢复未决计划](../../../../internal/runtime/hook_recovery.go) | 仅有计划或已完成前缀时按已完成数量及最后一项上界选引用，使用 `session_interrupted_before_hook`。有未收尾的 started 时取其 ordinal，保留 `hook_outcome_uncertain`、恢复来源的 finished 及不确定终态。两者工具状态都是 `cancelled`，沿用恢复预算，不查当前脚本或信任 |
| [已有结果或已配对输出](../../../../internal/runtime/tool_recovery.go) | 使用原冻结结果，只补缺失的原生配对或终态。不得调用格式化函数重算预览，不重写记录，不重跑工具。已放行且工具还未完成的路径继续使用原工具补偿契约 |

[恢复样本](../../../../internal/provider/testsupport/tool_restore.go)使用独立固定的 `project:check`、`process.exec` 拒绝和不确定预览，去掉仅用来生成期望的声明构造。`TestExecNativeResultsRestoreExactly` 对拒绝有固定 golden，对不确定只验证冻结内容和恢复配对。因此在真实 [门控](../../../../internal/runtime/hooks_test.go) 核对 `project:check-a`、`fs.patch`、`hook_denied` 的完整固定文案，在[恢复矩阵](../../../../internal/runtime/hook_recovery_test.go)补前缀与 started 的阻断引用、码和预览对照。测试支持包不能导入 Runtime。

**终端范围**

- [hook_browser.go](../../../../internal/tui/hook_browser.go) 的 `matches`、`rows`、`hookRow.same`、`install`、`enter` 和 `ascend` 过去共享展示字符串。`HookScope` 当前所有字段均可比较，用其值直接作为分组、筛选、刷新和返回定位的键。零值只表示未选范围，实际行保持已校验的非零范围。外层保留插件与事件过滤，详情、信任和操作仍按完整 `HookReference` 与视图代次绑定。禁止复用显示行号或把状态、计数、换行写入选择键。
- [hooks.go](../../../../internal/tui/hooks.go) 的私有格式化只负责范围行、标题和审查文案。移除领域 `HookScope.String` 及仅展示用的 `HookMatcher.String`，复用工具、压缩、会话访问器，只为观察过滤值补同形只读访问器。工具按 `fs.patch|fs.write|process.exec` 顺序显示命中的集合，全选不显示星号。保留各类字面通配解释。Stop、UserPromptSubmit 不进入 matcher 分组，详情仍为 `Turn completion`、`Each submitted prompt`。`sessionStartHookTiming` 读取会话范围，禁止解析标题。

### 5. 唯一模式指令由上下文规划提供

[总体架构 4.2 节](../../../../docs/architecture/overall-architecture.md)允许中间层单向组合。对 `f96e6bc7` 的 macOS 生产包取 `go list -deps` 集合差，`context` 相对 `provider` 只多 `easycode/internal/context` 自身，没有增加底层第三方依赖。`context` 负责稳定来源与估算，保留纯函数 `WorkModeInstructions(mode domain.WorkMode) string` 与私有文本常量。`domain.WorkMode` 只表示 default、plan 并校验合法性。`WithWorkMode`、[TurnInput.Validate](../../../../internal/provider/provider.go) 与目录校验仍在已有入口拒绝未知模式和快照错配。

| 消费点 | 改造及必须保持的行为 |
|---|---|
| [上下文规划](../../../../internal/context/planning.go) | `ProviderProfile.canonical` 继续只对非空原文取 `ContentFingerprint` 并写入 `planning_instructions_digest,omitempty`。推理身份或指令摘要存在时由规范 profile 取 revision，否则保留现有基础 revision。`Plan` 中 `estimate.String` 使用同一原文 |
| [公共采样来源](../../../../internal/provider/request_evidence.go) | `ReadSamplingSources` 保持原顺序，输入与 family 通过后才读取有效窗口，随后取项目指令和工具视图。将原 `SamplingSources.WorkMode` 收为私有的强类型模式，两个适配器只读 `ModeInstructions()`，由该方法从冻结模式调用上下文纯函数。保留项目快照 `Instructions`。不增加可独立写入的字符串、setter、缓存或第二次窗口读取 |
| [Responses](../../../../internal/provider/openai/user_input.go) 和 [Messages](../../../../internal/provider/anthropic/user_input.go) | 各自只把派生值写到 `request.Instructions` 与 `request.System`。保留项目和 Skill 排序、原生历史、推理、工具、缓存键、marker、WebSocket 增量与完整请求的分支 |
| [压缩请求](../../../../internal/provider/compaction_request.go)和 Runtime | 工具续采样、同轮输入、Stop 反馈和同一操作自动压缩后的普通采样均冻结原选择。摘要要求 default、完整目录并禁用工具调用。`CompactionInput.Instructions()` 是压缩关注点。显式批准方案后的实施属于新的 default 操作。恢复与切换成功的新会话也从 default 开始，不持久化模式 |

新增生产依赖仅限 `provider → context`。选择现有上下文包能让离线预检和在线编译都从同一模式计算原文，不增加新的包或注入参数。`domain` 不反向依赖上下文，`context` 不依赖 Provider，具体协议只决定字段位置。禁止将模式塞入项目快照、推理设置、估算包或持久化格式。

### 6. 独立对照和回归

以 `f96e6bc7` 的 Go 原始字符串和两家现有 `testdata` 为共同基线。下表各请求均按现有测试去除文件首尾空白后计算 SHA-256。模式原文按实际解码的 UTF-8 字节取值，不修剪换行。原文估算按 [ByteCount](../../../../internal/context/estimate/estimate.go) 为 316，仅指模式本身。下表是请求文件摘要，不等同于 profile、目录、原生项或缓存段指纹。

| 对照 | 字节 | SHA-256 |
|---|---:|---|
| Plan 四段原文，两家请求内均已核对 | 1,263 | `1f12ca556656133166a2f1fc8e7352eb166d286c6e704f0a61491a411f3995e1` |
| [OpenAI 默认](../../../../internal/provider/openai/testdata/exec_continuation.golden.json) | 8,486 | `b0d2b02b3e7a3d160aadfec73211cf9db9f533784d80a3a0f072c9fb09234a96` |
| [OpenAI 阻断](../../../../internal/provider/openai/testdata/hook_denied_continuation.golden.json) | 8,563 | `98b1a517bdd3cef0161f17a258376099420f753c8f2ce4ae91bfc970812534c7` |
| [OpenAI Plan](../../../../internal/provider/openai/testdata/plan_mode_exec_continuation.golden.json) | 7,961 | `1513fda5798830081269b9ec2aa9be6365ef2e0cb08c6d4a42a1ccdbd69a5ea8` |
| [Anthropic 默认](../../../../internal/provider/anthropic/testdata/exec_continuation.golden.json) | 8,287 | `612782878f4fb5567c9c09d5f9a9adcaeb730882b41c9aa79cbdb17483528ef5` |
| [Anthropic 阻断](../../../../internal/provider/anthropic/testdata/hook_denied_continuation.golden.json) | 8,374 | `6ba8e22ecefe741f6a59e760742e35f71d6f5247e340eb5f5fb58ef9ff43fc02` |
| [Anthropic Plan 一小时缓存](../../../../internal/provider/anthropic/testdata/plan_mode_exec_continuation.golden.json) | 7,804 | `2b813f141956f67f02fb039d0bbca7b1219c16a8dbf0edb9e061134fd47dfd95` |

**Hook 证据**

- 用 `TestConfigNormalizesModeAndEnd` 的乱序混合声明和 `TestLoadFreezesSourcesAndInvalidSourceBlocksAllMutations` 的单来源样本，在变更前固定规范顺序、revision 与指纹。对照 `Edit`、`apply_patch`、组合别名及非法重复。仅比较两份由新逻辑生成的结果无法发现共同漂移。结合 `TestPluginCaptureKeepsBindingsAndSourceEligibility` 验证错误插件隔离、文件资格、重复身份和重载不发布。
- `session/replay_test.go`、`tool/builtin/hook_process_darwin_test.go` 改用 Write 位，`runtime/hook_input_rewrite_boundaries_test.go` 改用 patch 位并继续验证委托，别名断言留给加载入口。`runtime/hook_background_test.go` 的 `probeDeclaration` 只构造调用所需规范范围，`provider/testsupport/async_context.go` 直接使用用户提交构造。压缩别名的六个测试文件分别在 app、protocol、runtime、tool/builtin、tui，用全仓检索核对。不得在测试复制别名解析。
- `TestCompactionHookConfigUsesSharedSourceAndMatchLimits` 已覆盖同步超额。`TestAsyncHookAdmissionAndShutdown` 已覆盖纯后台超额的派发诊断和无部分接纳，复用其九条声明验证同步查询为空，再将其中一条改为同步并按原规则重新构造指纹，验证总数超限。复用 `TestHookBindingRejectsUnusableSelection` 核对停用、来源可达性与反馈依赖。保留非交互分支的独立判定。
- 沿用 `TestHookTrustDefaultDenyInputIsolationAndCancellation` 的真实事件验证声明解码、事件与目标。复用 `TestNarrowReviewAndLateRunStayBoundToTheDeclaration` 校验多范围和刷新，保留窄屏、迟到活动及完整命令断言。`TestPermissionChecksResolveOnlyFrozenCandidate`、`TestHookGateContinueStillRequiresOrdinaryApproval` 和 `TestPermissionReplayRequiresMatchingCompletedDelegation` 覆盖授权分离。
- `TestHookGateKeepsTrustSeparateAndCachesDurableDenial`、`TestHookRecoveryMatrixNeverCallsExternalCapabilities` 及 `TestHookResumeReconcilesEveryBatchBeforeLoadingNewSnapshot` 核对在线、补偿与再恢复。原生 macOS 复用 `TestHookBothProvidersRealSandboxAndThreeCapabilities`、`TestDelegatedApprovalCanReadOnlyCandidateAndSystemResources` 验证真实声明、执行范围、回执及冻结输出，不复建启动矩阵。

**Plan 证据**

- 迁移 `context/plan_mode_test.go`、`app/plan_mode_test.go`、`runtime/stop_hooks_test.go`、`provider/openai/websocket_test.go`、`provider/anthropic/plan_mode_test.go` 中的原方法引用。`TestPlanModeStableSourcesAndCatalog` 当前以生产函数生成期望，应使用上表独立原文摘要和估算，检查稳定来源只在 profile 与目录变化，返回默认模式后恢复原值。结合 `TestCacheSourceChangeMatrix` 与 `TestPlanModeHostDiagnostics`。
- 两家 `TestExecNativeResultsRestoreExactly` 的成功分支调用 `assertPlanExecRestore`。分别比较同一线程、稳定输入和缓存配置下的完整规范字节、工具顺序、原生项与内容证据。Anthropic 的关闭、5m、1h 检查各自 marker 和 TTL，现有完整 Plan golden 对应 1h。
- [WebSocket](../../../../internal/provider/openai/websocket.go) 以完整请求生成内容证据，传输时才按偏移截取输入。`TestWebSocketDurableIncrementalAndReset` 核对复用连接的后缀、重连或恢复的全量输入、`previous_response_id` 及 thread key，`TestWebSocketSummaryUsesSeparateFullConnectionAndResets` 核对摘要独立连接。不得直接比较增量帧与恢复全量帧，也不能把 reset reason 当内容指纹。
- `TestPlanModeCompactionAndRestore` 的手动分支是 OpenAI 的恢复后显式重选，双协议自动分支先批准方案，后续实施应当是 default，不能据此声称覆盖同一 Plan 操作的自动续轮。用 `TestPlanCompactionSeparatesSummaryFromOrdinaryWindowPolicy` 检查窗口与摘要，`TestStopRuntimeContinuesTwiceWithoutCompletingEarly` 检查 Stop，两个协议的普通 Plan 恢复分别由各自 golden 覆盖。
- 在 [TestAutomaticCompactionRealProvidersAndResume](../../../../internal/app/auto_compaction_test.go) 复用成功场景的本地 HTTP 服务、长历史、预算和 `submitCheckedAutoTurn`，只为 Anthropic 补一条保持 Plan 的交互路径。保留原默认模式和审批交接样本。选 Plan 后先完成一次普通回答，第二次提交带唯一标记的普通输入，不批准方案、不切换模式。用 `prepareAutomaticWindow` 的软阈值和摘要预留核对输入规模。要求恰好一次自动摘要，`compaction_completed` 已提交且活动窗口确已替换。摘要有十项工具、禁用调用、无 `system` 和待提交标记。紧随摘要的普通请求须包含摘要和一次新输入，恢复七项工具，`system` 逐字节等于首次 Plan 原文并符合独立摘要。若未实际触发压缩，用例必须失败。

**成本与依赖**　用 `go list -deps -test ./...`、`TestDependencyDirections` 和 `TestProductionPackageVariables` 检查环、反向依赖与全平台文件。每组迁移前后核对 `make test-ratio`，以该项独立的 `49 + 2ΔP − 3ΔT ≥ 0` 和实际工作树同时过门。测试支持计入 T。只扩能检出独立故障的现有样本，禁止重写 golden、增加脚本或依靠 G19 抵账。

## Risks / Trade-offs

- [改变身份导致信任漂移] → 用固定输入比对来源 revision、声明指纹、选择顺序、权限和执行证据。出现差异先停下查明原因，禁止添加兼容解析。
- [同一错误同时污染估算与请求] → 使用独立指令摘要和六份原有请求 golden，分别核对默认模式、审批交接、压缩、恢复与传输差异。
- [新中间层依赖扩大] → 对照 `go list -f '{{.ImportPath}} {{.Imports}}' ./internal/context ./internal/provider` 和架构门禁。出现反向依赖、环或需要新增配置入口时先修订设计。

## Migration Plan

1. 先保存只读基线与现有回归结果。成组替换配置入口和规范构造，再调整事实文件和输出投影。各组同步修改直接调用方，独立检查 Hook。
2. 在同一可编译变更内切换上下文、公共采样来源、两家适配器与模式用例，随后执行模式、缓存和恢复对照。按需更新[总体架构](../../../../docs/architecture/overall-architecture.md)的依赖、稳定前缀与 12.1 节旧 `ParseHookScope` 说明。
3. 逐项回写任务、路线图与验收证据，通过全局检查后交付 G19 可复用的指令摘要、请求摘要及目录顺序。G19 不依赖新的 Go 接口。如果 G19 已先交付，则由 G18 汇总 Plan、Hook、任务拒绝和变更批准的联合回归。任一组失败按调用方与提供方整体回退该组，重跑对照，无日志重写、数据迁移或并行契约。
