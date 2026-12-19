## Context

基线 `main@9985f2f2`。[提案](proposal.md)与[测试契约增量](specs/engineering/test-execution/spec.md)只涉及有效输入准备和恢复证据的验证。通用准入、成本、故障覆盖与执行集合继续按[测试执行主规格](../../../specs/engineering/test-execution/spec.md)执行。

| 基线 | 从源码与现有检查得到的证据 |
|---|---|
| 全仓 | `make test-ratio` 得 P=97,960、T=65,276、余量 92，脚本 4,933/4,933，固定样本 324 份共 5,177,412 字节。[计数器](../../../../scripts/test_ratio.py)读取所有受控与未忽略文件，含全部平台、构建条件和测试支持代码 |
| Provider | OpenAI T=4,988，Anthropic T=4,451，[testsupport](../../../../internal/provider/testsupport/) T=2,274。三处合计 11,713 行。节省按三处与全仓净值交叉核对 |
| App 与 Runtime | App T=18,338，Runtime T=9,669。部分服务看似相同，但关闭时机、进程所有权和断点不同。G20 将依赖这些故障证据。本轮不合并这些入口，也不挪动 Session 初始事实、CLI helper 或原生冒烟 |

### 实际重复位置

在两个适配器的 `*_test.go` 内搜索 `testSamplingInput(t, …).WithToolCatalog(testsupport.ToolCatalog(t))`，包含参数里先做类型断言的两处 `test_helpers_test.go`。按装配意图逐项核对，计数为源码位置，循环内只计一次。

| 类别 | OpenAI | Anthropic | 当前行为 |
|---|---:|---:|---|
| 完整默认目录，显式判断 err | 18 | 16 | 调用方重复绑定和错误处理，局部变量有声明与重新赋值两种形式 |
| 完整默认目录，忽略 err | 5 | 4 | 两家各在 `compaction_stream_test.go`、`plugin_restore_test.go`、`reasoning_request_test.go`、`session_start_test.go` 一处，另有 OpenAI [WebSocket 摘要](../../../../internal/provider/openai/websocket_test.go)一处 |
| 裸输入或定制输入 | 2 | 3 | 两家 `input_fixture_test.go` 绑定传入目录，`provider_test.go` 先附项目指令。另有 Anthropic [Plan 正反对照](../../../../internal/provider/anthropic/plan_mode_test.go)必须显式检验完整与受限目录的错配 |

[NewSamplingInput 和 WithToolCatalog](../../../../internal/provider/provider.go) 分别验证推理设置和当前模式的目录。后者失败会返回零值输入。现有两份 `testSamplingInput` 只检查第一步。[目录装配](../../../../internal/provider/testsupport/catalog.go)已构造真实 binding 和完整目录，仍不能代替绑定到特定模式时的校验。上述 9 处是错误被忽略的源码证据，未观察到正常目录实际失效。

### 原方案遗漏的调用边界

- [InferenceSettings](../../../../internal/domain/inference_settings.go) 构造失败返回零值。两家 `New` 都调用 `ResolveInferenceSettings`，将零值当成合法缺省。此时再检查采样输入也无法发现显式设置已丢失。
- [NewSkillCatalog](../../../../internal/domain/skills.go) 构造失败也可能返回零值，而空技能目录可通过 Validate。两份 `plugin_restore_test.go` 从技能来源到绑定连续忽略错误。连续会话和恢复会话可能在同一份错误准备上得到相同请求。
- [NewCompactionInput](../../../../internal/provider/compaction_request.go) 会独立检查工作方式、目录及摘要额度。两家 `effort_test.go`、`reasoning_request_test.go`、`compaction_stream_test.go` 和 OpenAI `websocket_test.go` 共 7 处忽略其错误。[CompactToolHistory](../../../../internal/provider/testsupport/checkpoint.go) 另有一处。以上均为正向构造。
- [Responses](../../../../internal/provider/openai/compaction_test.go) 和 [Messages](../../../../internal/provider/anthropic/compaction_test.go) 的 `assertCompactionAfterToolSteering` 各有 Post、Pre 改写和 Steering 三个调用方。它拿到 envelopes 和 outputs 后立即重建 records。若按原方案让恢复 helper 同时返回两份会话、envelopes、records，就会保留重复的转换和可变数据出口。

## Goals / Non-Goals

- **目标**　检查显式选择到使用输入之间的必要前置。只共享相同的成功准备步骤，原生 wire、正常对照、目标故障与业务断言继续由各适配器持有。按真实净差验收。
- **边界**　仅修改两家 `*_test.go` 与现有 Provider 测试支持包。保留顶层用例、子用例、默认 fuzz seed、原有请求次数、并发隔离、进程所有权和固定 fixture。测试支持也计入 T。无业务代码、比例、脚本、runner、钩子、CI 或 race 清单修改。
- **范围限制**　仅跟进表中输入直接依赖的推理选择、技能目录、摘要输入，以及工具历史恢复和原有压缩续轮。不开展全仓忽略错误清扫，不改变生产校验、协议或缓存语义，不承担 G20 回归或新增速度门槛。

## Decisions

### D1　按实际装配阶段检查，不隐藏输入意图

在 [testsupport/request.go](../../../../internal/provider/testsupport/request.go) 复用两家 [OpenAI](../../../../internal/provider/openai/test_helpers_test.go) 和 [Anthropic](../../../../internal/provider/anthropic/test_helpers_test.go) 目前相同的成功准备。裸输入入口只接收当前测试与选定的 `domain.InferenceSettings`，调用 `provider.NewSamplingInput`。默认目录入口在它的结果上绑定新建的完整 `testsupport.ToolCatalog`。前者有 5 处定制消费者，后者覆盖 43 处默认装配。迁移后删除失去消费者的本地包装。不要引入通用 must、可变全局目录、多个模式开关或统一 Provider 工厂。

| 阶段 | 允许复用与必须保留的差异 |
|---|---|
| 显式配置 | 在 Provider 接管前检查 thinking、推理设置和显式 effort 选择的构造错误。Anthropic 压缩流与 [reasoningRestoreSettings](../../../../internal/provider/anthropic/reasoning_restore_test.go) 参数一致，可直接复用。OpenAI 插件、推理恢复和两处 WebSocket 的 `high / auto / 16384` 与摘要取消的 `high / detailed / 32768` 不可混用。刻意省略设置的对照仍用生产缺省 |
| 默认采样 | 调用点保留原参数表达式，尤其两家的 `selected`、恢复实例设置和 [task cache](../../../../internal/provider/openai/task_cache_test.go) 中的重新赋值。保留 `testOpenAITurnInput` 等先提交输入的动作，采样 helper 不隐式提交。检查 err 作用域和 import，避免赋值改成遮蔽 |
| 定制与拒绝 | 传入目录、项目指令及附着次序保留在原处。OpenAI 从完整 Default 进入 Plan，分别保留默认请求与 Plan golden。Anthropic 在同一裸输入验证 `WithPlanMode(full)`、`WithToolCatalog(filtered)` 及用有效 Plan 创建摘要的拒绝。正向目录、工具数、TTL 和缓存标记对照不变 |
| 插件与摘要 | 两家插件固定样本均按来源、元数据、目录构造、绑定顺序检查，保留 `qa:demo` 及独立私有 revision 对照。正向摘要用同一受检查的测试准备，显式传递采样值、原 instructions 和额度，保留 [WebSocket](../../../../internal/provider/openai/websocket_test.go) 后续 `WithInstructions`。Plan 的负向构造直接留在调用处 |

复审确认，两家显式缓存策略创建失败都会得到零值并被实例解析为默认值。按采样准备的同一原则，分别在 [Responses](../../../../internal/provider/openai/test_helpers_test.go) 和 [Messages](../../../../internal/provider/anthropic/test_helpers_test.go) 包内检查有效策略，保留各调用方选择的模式、传输和有意省略的配置。

共享准备使用 `t.Helper()`，失败阶段可区分。在当前测试或子测试 goroutine 终止，保留原关闭责任，尤其循环内的实例和先于请求启动的服务。不能让新失败分支绕开关闭，不能把 `FailNow` 交给 HTTP handler 或 worker。按现有作用域清理，不把大量循环资源推迟到顶层测试结束。

### D2　用通过正向恢复的记录贯通压缩续轮

1. **入口保持包内。** 两家现有 [Responses](../../../../internal/provider/openai/native_contract_test.go) 与 [Messages](../../../../internal/provider/anthropic/native_contract_test.go) 的 `restoreToolHistory` 都接收本包私有 native entries 和一组真实冻结输出。让调用点创建 live 并交给 helper，返回 restored 和本次有效 records 两个结果。Exec、ReadArtifact、Post 保留各自原有 live 构造。[OpenAI](../../../../internal/provider/openai/hook_input_rewrite_test.go) 和 [Anthropic](../../../../internal/provider/anthropic/hook_input_rewrite_test.go) 的 Pre 改写用例 已显式设置 threadID，不能用没有 threadID 的会话替掉。Steering 自行经历 preview、discard、finalize，不能重复追加历史。
2. **只做一次共同准备。** 按原顺序向 live 追加并编码每项，使用两家各自的 `testRestoreRecords` 将真实输入关联、Ready、样本、冻结输出绑定到原 turn。envelopes 是局部中间值，无需额外的四字段结果类型。继续经 `testRestoreAfterPreview` 和 [RestoreAfterPreview](../../../../internal/provider/testsupport/restore.go) 验证直接恢复、离线投影、篡改投影后的再次恢复。Exec 与 ReadArtifact 只需两份会话。Post 保留原始输出 envelope 的独立 golden 及缺失、重复证据检查。
3. **只传有效对照。** 两家 `assertCompactionAfterToolSteering` 改接经验证的 records。Pre 与 Post 使用 helper 返回的原记录。Steering 保存首次用 `testRestoreRecords` 生成且已恢复成功的记录，保留自身原 envelopes 做关联对照。逐家核对三个调用点，保留原有进入压缩的条件和各自真实输出。给 `CompactToolHistory` 独立切片或限制容量后再追加 checkpoint，保留两次压缩、失败回合及后续同轮 steering。压缩会改变 live，仍在依赖原历史的断言之后执行。
4. **负向输入彼此隔离。** [RestoreRecord](../../../../internal/provider/restore.go) 以构造器或值方法返回新记录。每个变体从有效记录重新复制切片，只替换目标项。先克隆原生对象再改正文，不共享可变内层数据。不得让第二个拒绝测试以已经损坏的第一个副本为起点。保留各自真实的 Reader、模型、wire、线程及约定的拒绝层次。

| 用例 | 必须到达的生产路径 |
|---|---|
| [Responses Post](../../../../internal/provider/openai/post_output_test.go) 与 [Messages Post](../../../../internal/provider/anthropic/post_output_test.go) | 分别改写 `ToolOutputs[0].Output` 或 `ToolOutputs.Content[0].Content`。合法编码与记录构造先成功，`ProjectStoredHistory` 拒绝伪造正文。另用有效原文和原 TurnID，在 `NewToolOutputRestoreRecord` 分别拒绝缺失与重复证据 |
| Pre 改写 | 独立验证伪造正文与在选择发生变化时替换原调用的 Ready 事实。取得有效执行调用并成功构造对应记录后，`RestoreConversation` 都必须报错且无半成品。保留原始与生效参数、缓存分支、Responses 全量与增量及 Messages 签名和 redacted thinking |
| [Responses Steering](../../../../internal/provider/openai/steering_test.go) 与 [Messages Steering](../../../../internal/provider/anthropic/steering_test.go) | 单独改变同轮输入关联。错误关联仍需是合法的结构，显式核对关联和 `NewInputRestoreRecord` 构造成功，再由原恢复和预览对照拒绝，不能拿零值记录当作关联不匹配 |

复审确认，工具压缩前后如果两份 transcript 投影都失败，比较两个空结果也会通过。对照之前先确认投影、窗口、摘要来源和 checkpoint 记录取得成功，分别核对有效记录与故障副本。

保留 [RestoredRequest](../../../../internal/provider/testsupport/request.go) 的规范请求字节、请求段指纹和上下文 footprint 断言。它没有替代原生顺序、Provider 缓存来源或实际 golden 的能力。保留 Patch、Write、Exec 成功与失败，Post 的 completed、between、cancelled 和仅 Exec 的 start-failed 切点，原结果状态、预览、opaque 内容和反馈进入真实摘要的检查。不为这些差异引入跨包私有类型适配或通用回调。

### D3　证明拒绝发生在目标边界

| 对照 | 验收方法 |
|---|---|
| 输入前置 | 两家各选一个原来忽略绑定错误的用例。对同一通过样本在仓外用临时 Go overlay 分别传入无效采样设置、合法但已过滤的 Plan 目录。应分别在采样构造、默认目录绑定失败。另选一个显式配置构造失败的代表，必须早于 Provider 默认值解析。变体须编译并实际命中该断言，不能把编译错误、超时或无用例执行当作有效证据 |
| 请求和模式 | 两家 `TestExecNativeResultsRestoreExactly` 的 zero 分支进入各自 `assertPlanExecRestore`。核对默认十项与 Plan 七项及原有模式差异。核对 effort、插件私有 revision、SessionStart、摘要取消、OpenAI WebSocket 独立摘要连接和 Anthropic 文件缓存桥 |
| 工具证据 | 两家分别保留 `TestReadArtifactNativeResultsRestoreExactly`、`TestPostOutputGoldenRestoreAndForgedBody`、`TestFailureOutputGoldenRestoreAndForgedBody`、`TestPreInputRewriteNativeGoldenRestoreAndCache` 和 `TestSteeringInputsPreviewCommitRestoreAndRequestEquivalence`。临时还原一处伪造正文及一处 Ready 替换，负向断言应各自在预期位置失败。原样本必须重新通过，不保留变体 |
| 执行集合 | 同一平台按阶段、包路径、完整测试名与结果对照。用 runner 清单检查发现与选中范围，用实际事件核对子测试、默认 seed 和跳过。重点 race 的未选只比较已发现包，不把不同 Provider 的同名项抵消，不以名称相同代替断言复核 |

### D4　计算真实成本及交接顺序

- 先固定 G21 起点，记录源码快照、平台、Go、资源和并发、普通和重点 race 集合、分段及总耗时。使用同平台同入口，测试结果缓存关闭，构建缓存可以复用。独立报告如已覆盖相同树与相同配置就复用。时间是观察值，本项不承诺提速。
- 34 处分支的约 102 行是重复处理的毛数。核算 D1 必需的上游检查、测试支持和 D2 记录隔离与调用侧改动。分组说明净差，按 gofmt 后完整工作树 `make test-ratio` 验收。G21 独立要求 ΔP=0、ΔT<0。脚本、固定 fixture 和策略不变。每净减一行 T 增加 3 点余量，不设每包指标。
- 按 [G20 D5](../2026-12-19-cancel-single-headless-io/design.md) 排序。G20 先交付时，以上一项已验收树作为 G21 起点，包括它新增的回归与经审核的 race 项。否则用不含 G20 待交付文件的独立快照验证 G21，只交接实测节省。不得把 G20 的生产行增长计入本项。
- 后交付方在最终树上负责一次联合验收。以 G20 D4 检查 stdin、活动 JSON、成功文本、清理报告和主动释放。以本项 D3 检查两家采样、模式、压缩和恢复。复用 [Headless 双协议](../../../../internal/app/headless_e2e_test.go) 的 `TestHeadlessProvidersPreserveResumeRequestAndOutputBoundaries`、[缓存请求](../../../../internal/app/cache_e2e_test.go) 的 `TestCachedProvidersSameThreadLiveAndRestoredCanonicalRequests` 和[工具恢复](../../../../internal/app/tool_loop_e2e_test.go) 的 `TestToolLoopCrashPointsReconcileLocallyForBothProviders` 核对历史、请求与指纹。三个 App 入口不替代原生 CLI 阻塞或测试准备故障验证。
- 用最终树完整报告承接已覆盖路径，只补缺失证据。以首项起点 `S + 2ΔP总 − 3ΔT总` 对照最终实测余量，核实两项独立差值未重复计算。起点变化先重测。联合结论与两份独立验收分别记录。

## Risks / Trade-offs

- 有效但不合预期的默认输入 → 在显式设置、目录及摘要的生产构造点检查错误，仍保留真实请求与固定样本对照。
- 复用导致状态串扰或失去拒绝定位 → 按用例隔离 live 和有效 records，逐个副本验证真实生产入口。不得修改 fixture 或用被测逻辑重造期望值。
- 新的共享准备开销抵消节省 → 分别复查 D1 和 D2 的消费者、净差和定位能力。若恢复组没有实际复用价值或整体无法净减，回到设计评审，不改删其他测试、压行或扩大排除范围。

## Migration Plan

先完成 D1 并验证两包，再逐家完成 D2 和全部压缩调用方的迁移，最后执行 D3、D4。无生产数据迁移。按组恢复测试准备时保留前置错误检查和原生断言。若 G20 已使用本项释放的余量，回退前复算完整快照并保留 P1 修复及其必要回归。
