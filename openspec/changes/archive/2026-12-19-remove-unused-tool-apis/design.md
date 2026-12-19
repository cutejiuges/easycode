## Context

以 `main` 的 `f96e6bc7` 为基线。[G10](../2026-12-18-validate-provider-operation-bindings/design.md) 已按实际操作检查 Provider 依赖。G19 利用这条装配链确定删除面，见[提案](proposal.md)和[调用增量](specs/tool/invocation-loop/spec.md)。G18 的指令归属、Hook 配置与输出不会提供 G19 需要的生产接口。

### 当前引用证据

`git grep` 扫描全部受控 Go 文件，覆盖当前平台未选中、带 build tag 及测试支持文件。再用工作树检索核对未跟踪源码。四个标识符共命中 9 行（含注释），只在 [tool.go](../../../../internal/tool/tool.go) 和 [task_test.go](../../../../internal/tool/task_test.go) 中出现。另以 `CGO_ENABLED=0` 对 `darwin/arm64`、`linux/amd64`、`windows/amd64` 执行 `go list -deps -test ./...`，三组均选入这两个文件。此处验证的是文件选择与依赖解析，尚未验证改造后的构建和运行。

| 入口与基线位置 | 发现 | 处理 |
|---|---|---|
| `ParseCapabilityID`，34–41 | 把字符串转为 `CapabilityID` 后调用 `Valid`，无调用方或函数值引用 | 删除包装。保留十项能力的 `Valid`，真实 Provider 解码、类型构造、调用身份解析和持久化校验不变 |
| `ReadOnlyPolicy`、构造和 `Decide`，664–675 | 注释只称三项，实际允许五项，遗漏问答和任务。唯一调用是任务测试第 158 行。生产未装配 | 先迁移测试，再连同构造与方法移除。保留 `Policy` 注入点、`PolicyDecision`、`ApprovalPolicy` 和生产只读结果校验 |
| `CapabilityMismatchError`，698–701 | 无调用方，是该文件唯一使用 `fmt` 的位置 | 删除函数与 `fmt` 导入。其他校验仍需 `errors`，不修改任何在用错误文本或机器码 |
| `ApprovalPolicy` 注释、工具系统 5.5、5.7、13.1 节 | 只提 Patch、固定只读策略，或把内部分类写成立即发起审批和生成结果 | 按下表修正文档和注释。路线图和已归档 `add-read-tool-loop` 是历史依据，不改写历史 |

## Goals / Non-Goals

- 删除上述工具 API 和测试依赖，保留真实装配、拒绝能力、调用配对和用户可见的工具定义。以生产可达性、跨平台编译和实际行为共同判定。
- 生产只改 `internal/tool/tool.go` 的四个标识符、附属方法、导入和注释。不动目录定义、能力枚举、权限算法、审批协议、宿主可用性、G07 有序提交、G15 结果验证、G16 预算、Hook 或 Session 结构。不引入替代策略、兼容接口或永久禁用名单。
- G19 维护工具包的任务测试、Runtime 样本与任务拒绝测试、必要的 Session 任务回放断言和 `docs/architecture/tool-system.md`。G18 只消费这里的目录和授权结果，负责 Hook 与采样指令及总体架构文档。两项不共享生产写入点，主规格增量分别落在 `tool/invocation-loop` 与 `architecture/single-current-contract`。

## Decisions

### 1. 沿生产绑定确认可删范围

[工作区工具](../../../../internal/app/tool_binding.go)的 `newWorkspaceTools` 选择 `NewApprovalPolicy()`。[聊天装配](../../../../internal/app/chat_binding.go)传入 `Components.Policy`。[NewBinding](../../../../internal/tool/binding.go) 检查非空策略、十项组件及对应准备器，创建完整目录。[Runtime](../../../../internal/runtime/runtime.go) 再由完整快照派生 Plan 目录。这条链没有旧策略的构造、默认回退或按模式替换。

`tool.Policy` 只有 `Decide(ReadyCall) PolicyDecision`。检查 Go 隐式接口要同时核对具体方法、方法值、构造和组件赋值。测试用 `allowPatchPolicy` 控制批准相关路径，`taskDenyPolicy` 用于拒绝，后者当前无条件拒绝所有调用。`AutoCompactionPolicy.Decide` 签名和语义不同。保留注入点，避免将生产策略硬编码进每个入口。

### 2. 分别约束声明、默认分类和调度

[目录](../../../../internal/tool/catalog.go)的 `PlanModeAllows` 与 `ForPlanMode` 按能力过滤。`ValidateForWorkMode` 不允许将两种目录互换。默认策略只接收完整调用，不拥有工作模式、交互条件或已授予的权限。

| 合法调用 | 默认 / Plan 可见性 | 默认策略分类 | 调度及授权边界 |
|---|---|---|---|
| `fs.read`、`fs.glob`、`fs.grep`、`artifact.read`、`skill.read` | 均可见 | `allow` | 可进入普通读取调度，仍受各自输入、来源及执行条件约束 |
| `user.question` | 均可见 | `allow` | 独占，仍检查交互宿主。回答不授权，headless 不得伪造回答 |
| `task.progress` | 均可见 | `allow` | 独占，必须完整提交替换结果。无文件或命令审批、授权、工具 Hook 和普通只读结果路径 |
| `fs.patch`、`fs.write` | 默认可见 | `ask` 分类 | 独占，保留候选证据、信任、强制人审、受托决定及各自会话授权边界 |
| `process.exec` | 默认可见 | `ask` 分类 | 独占，逐次批准，不能继承文件授权 |
| 无效调用或未知能力 | 不新增声明 | `deny` | 不生成执行许可或审批请求 |

两家默认目录各 10 项，Plan 各 7 项。按顺序比较实际 facade、wire kind、定义字节和指纹。下面列出基线 `exec_continuation.golden.json` 的完整序列，去掉加粗的三项即为两家 `plan_mode_exec_continuation.golden.json` 的声明顺序。

- [OpenAI](../../../../internal/provider/openai/testdata/exec_continuation.golden.json)　ReadArtifact、Glob、Grep、**apply_patch**、Read、**Write**、**exec_command**、Skill、update_plan、request_user_input。
- [Anthropic](../../../../internal/provider/anthropic/testdata/exec_continuation.golden.json)　ReadArtifact、Glob、Grep、**Edit**、Read、**Write**、**Bash**、Skill、TodoWrite、AskUserQuestion。

完整目录用于历史和恢复，限制目录用于已冻结的 Plan 普通采样。两个 headless 入口仍使用默认目录。`Exclusive` 包含问答、任务和三个变更能力，`RequiresApproval` 仅覆盖三个变更能力。Plan 集合与默认策略允许集合当前重合，但一个决定可声明的能力，另一个校验整个调用，不抽成相互调用的同一判断，也不添加模式专属策略。

### 3. 以提交位置区分拒绝语义

1. [commitCallSample](../../../../internal/runtime/sample_commit.go) 对 Plan 整组先检查能力，失败为 `CodeStreamProtocol`。此时尚未登记 Provider 调用身份，不生成本地调用身份、就绪草稿或执行。已有写入授权不能放宽模式。已提交的用户输入和回合终态按原规则保留。
2. 模式检查通过后才登记 Provider ID、准备样本并逐项检查策略。`PolicyDeny` 导致 `CodeTurnFailed`，整批不提交，不伪造已就绪调用的结果。此时前序项可能已有内存身份或草稿，只断言无本组 durable 就绪事实和执行。`PolicyAsk` 在这里是内部分类，采样仅消费拒绝分支。
3. [审批契约](../../../specs/tool/approval/spec.md)约束正式决策。现有源码在采样时已能返回内部枚举 `PolicyAsk`，与规格所称“产生 ask”有用词歧义。前置检查只比较 `PolicyDeny`，允许继续准备并不产生审批候选、请求或记录。就绪持久化后，`exclusive.go` 在有效输入替换时重查拒绝，`patch.go`、`write.go` 生成真实候选后再查策略，`exec.go` 直接要求逐次批准。`decideApproval` 独立处理强制人审、授权命中、PermissionRequest、交互与非交互拒绝。只有批准事实和 started 分别成功 Sync 才可按契约执行。此处不提前弹窗、不移除预检、不修改 `tool/approval`。
4. [调度器](../../../../internal/runtime/tool_scheduler.go)保留前序提交屏障。[问答](../../../../internal/runtime/user_question.go)独立校验可交互性。[任务](../../../../internal/runtime/task_progress.go)先判预算，充足时要求明确 `PolicyAllow`。已就绪的调用未获允许时，正常写入下按原身份持久化 `tool_call_result`，状态 `denied`、码 `permission_denied`，有序配对原生输出。不得产生本次 `tool_execution_started`、执行器调用、批准、工具 Hook、grant 或任务投影变更。预算失败保持自身错误码。
5. 成功路径保留 Provider 输出预检、Session 完整结果预检和 Sync，投影来源取真实结果序号。恢复只认已提交结果。保留 `NewReadonlyResultMaterial` 等只读执行契约，禁止按名称前缀批量清理。

### 4. 拒绝路径需要三组不同证据

**样本尚未提交。** [现有混合样本](../../../../internal/runtime/work_mode_test.go)为 Read 后跟 Write，写入授权已存在。继续保留该场景。原方案在默认模式直接注入 `taskDenyPolicy{}` 会让第一项读取就失败，无法证明后项拒绝时前项草稿被丢弃。

- 复用现有 `taskDenyPolicy` 的注入位置，改成仅对指定 `tool.ProviderCallID` 返回指定 `tool.PolicyDecision` 的测试替身，其他调用交给真实 `ApprovalPolicy`。每个用例只绑定一次，无状态，无调用次数分支。默认模式混合样本指定 Write 返回 `PolicyDeny`。任务用例中的 `PolicyAsk` 只验证自定义策略接入边界，生产默认仍允许合法任务。
- 用相同合法 Read、Write 和原绑定构造每组独立的新样本、journal 和 Runtime，保留 Plan + 已有 grant 场景。默认模式对照先实际允许 Read，再在 Write 处拒绝。用现有 `Config.GenerateInvocationID` 注入点观察分界。基线中 Plan 为零，默认对照只为首项生成一次。计数用于证明走到了后项拒绝，不能把内存分配次数写成永久的外部契约。防止两组都在第一项提前失败却给出相同的“无执行”假象。
- 断言 Plan 为 `CodeStreamProtocol`，默认对照为 `CodeTurnFailed`。两组均保留 `turn_started`、用户输入批次与 `turn_failed`，不提交本组 `provider_native_commit`、`sample_usage`、`tool_call_ready`、审批或执行事实。保留原有样本丢弃、无 finalize、事件序列、读取次数和输出准备次数断言。限定为本次工具样本，不能误删初始用户输入的原生记录。

**已持久化的任务。** [executeReadyFixtureCalls](../../../../internal/runtime/input_selection_helpers_test.go) 人工登记就绪来源，只调用 `executeToolCalls` 并收集结果。它没有走 [toolGroup.run](../../../../internal/runtime/tool_scheduler.go) 的 `commitToolOutputs`，单凭返回 `denied` 不能证明输出已配对。

- 固定返回 `PolicyDeny` 的策略会在采样预检时拦下整批。保留 `TestTaskStampBindsOrdinaryInputCandidateQueryFailureAndRestoredPlanning` 中已就绪任务的直接拒绝、原清单和内容标记断言，仍对该调用注入 `PolicyDeny`。这条仅验证执行入口。
- 在 `TestTaskIsExclusiveWithoutApprovalHookOrGrantAuthority` 保留未受信的工具 Hook，把原先两次手工登记改为一个包含两项任务的样本。复用 `hookRuntimeFixture`、`newPreparedSampleWithReady`、`runFixtureTurn` 和[问答用例](../../../../internal/runtime/user_question_test.go)的工具采样后接普通终答的方式。首项沿用默认允许，次项固定返回 `PolicyAsk`。两项一起持久化就绪，次项在执行入口因没有得到明确允许而拒绝。不要手动补 ready、调用输出提交或模拟第二次策略查询切换。
- 用 `taskCountingExecutor`、事件与 `countRewriteFact` 代替重复日志遍历。两条 ready、两条结果，只有首项有 started、执行和成功更新通知。仍检查零信任请求、工具 Hook、批准和新增授权。保存首项更新时的完整清单与来源，回合结束后完全相等。次项输入保留，结果是 `denied / permission_denied` 且无应用更新。
- 核对 `fixtureToolOutputs` 只准备和完成一次，结果按原顺序分别关联两条 ready 的 Provider call ID 和 Runtime 分配的 invocation ID。不能拿构造 ready 之前的测试临时身份作期望。保留[预算与输出预检失败](../../../../internal/runtime/task_boundary_test.go)的独立分类。该回合验证 Runtime 提交，真实协议字节仍看双协议用例。
- [Session 任务用例](../../../../internal/session/task_progress_test.go)的 `TestTaskReplayEnforcesExclusiveNoApprovalAndNoHookGrammar` 已含开始前失败和取消，补一个 `denied_before_start` 合法分支，检查调用身份和无应用更新。沿用 `TestTaskProgressUsesActualResultPrefixAcrossReplacementsAndFailedTurns` 证明预算失败不推进来源序号，额外复用其第二轮失败样本验证已配对的 `permission_denied` 不覆盖先前成功来源，两类失败无需重复运行第一轮的逐前缀检查。`TestTaskRecoveryUsesCommittedResultAndNeverRepeatsCompensation` 负责真实恢复不重复补偿，它自身不覆盖策略拒绝。

**合法调用与授权。** `TestTaskResultsAreCompleteBoundedAndRequireAdmission` 保留合法任务的默认允许、独占、无需批准、普通只读材料拒绝、失败无更新、内容不进预览和克隆身份。以同一真实任务检查 Plan 准入，再以无效调用检查默认拒绝。实际七项由两家固定请求验证。`TestPatchApprovalDurabilityPrecedesExecution`、`TestAcceptedExecApprovalSurvivesCancellationBeforeStart` 和 `TestQuestionAcceptedAnswerRetainsShutdownOwnerUntilSync` 仅验证各自执行边界。尤其 Exec 执行入口固定要求批准，不能由其测试反推默认策略分类。删除前后直接审查 `ApprovalPolicy.Decide`、`CapabilityID.Valid`、`Exclusive`、`RequiresApproval` 函数体以及真实装配无变更。复用 `TestTaskSSEChunkingAndRejectedSamples` 和 `TestExecNativeResultsRestoreExactly` 对照两家请求、流式调用、历史配对及恢复字节。

### 5. 先核算删除和回归的净成本

基线 `P=97,916`、`T=65,261`，`2P−3T=49`。按现有行范围估算，解析 9 行、旧策略 13 行、错误辅助 5 行、导入 1 行，预计 `ΔP=−28`，若测试不变差额为 −7。含所有新增断言的测试净变化至少应减少 3 行。改动前、迁移测试后、删除入口后分别核算实际工作树以及独立于 G18 的 `49 + 2ΔP − 3ΔT ≥ 0`，只统计本项真实变化。

1. [task_test.go](../../../../internal/tool/task_test.go) 的 `taskTestInput` 仅经 `taskTestInvocation` 使用，两处调用都是 `TaskProfileUpdatePlan`。删除无调用的 profile 分支和参数，以 `DecodeUpdatePlanInput` 构造同一条 `Implement the unique task`、`in_progress`、无说明输入。保留错误、身份与 `unique` 不进预览的断言。按现有 15 行辅助函数替换为解析和错误检查，预计净少约 13 行，仅此一项可容纳约 10 行新增测试。
2. [task_presentation_test.go](../../../../internal/tool/task_presentation_test.go) 已有两协议的逐字节输入输出表。将末尾独立构造的 `Read`、`pending`、无 explanation 用例放入该表，沿用原固定 JSON 和缺失字段断言。`DecodeUpdatePlanInput` 仍调用原先三步领域和任务构造，额外覆盖成功、失败详情。将输入表中逐次选择 decoder 的分支改成每例明确指定对应解码函数，保持两家输入、空清单、原说明、非法详情和名称可辨。独立的 `TestTaskFacadeInputsStrictAndBounded` 仍检验非法形状。
3. 上述节省为预算估计。优先复用现有样本、事件观察与日志断言，以实际增减和耗时验收。脚本预算 4,933 行已满，不增脚本。若仍不足，先排除重复搭建并报告实测差额，禁止压行、删减断言、移动统计口径、扩大预算或增加无业务价值的生产实现。

## Risks / Trade-offs

- [静态检索漏掉平台实现或新增调用] → 对照全部受控及新文件、接口实现、app 装配与各平台包图。若实施基线出现新生产消费者，先修订删除范围。
- [默认放行被误解为授权] → 同时核对目录、采样、候选、实际提交和恢复，保留显式拒绝与批准测试。禁止恢复旧策略或为测试发明另一套权限规则。
- [两项共同改写 Plan 期望] → G19 仅使用阶段起点固定的默认、Plan 和 Hook 阻断 golden，验证十项和七项的实际顺序。比较同一协议完整请求，不要求恢复全量与存活连接的增量帧字节相同。

## Migration Plan

1. 先在旧 API 尚在时迁移任务断言、精简重复输入构造并验证三条拒绝路径。随后删除四个导出标识符及附属方法，修订注释与[工具系统](../../../../docs/architecture/tool-system.md)。不改旧归档或外部协议。
2. 用覆盖受控、新增和平台条件文件的 Go 源码检索确认零引用。`git grep` 只覆盖受控文件，需另查未跟踪文件。设计、任务、历史归档中的删除说明允许引用旧名。以 `go list -deps -test ./...` 检查三组目标。Linux 与 Windows 的 amd64 分别设置平台和 `CGO_ENABLED=0`，用 `go test -c -o` 将 tool、runtime、session、app 测试二进制编译到各自的仓库外临时目录。原生 macOS 执行全局质量门。区分检索、包选择、交叉编译与原生执行。
3. G19 单独交付删除清单、净成本、默认分类及三条拒绝路径证据。后完成的 change 对照阶段起点汇总联合回归，覆盖双协议默认与 Plan、续轮与压缩恢复、任务更新与拒绝、Hook 信任与变更批准。若 G19 回归，按删除面、测试和文档整体回退，不需要回退 G18 或迁移数据。
