## Context

范围取自[实施计划 F09](../../../../docs/roadmap/feature-development-plan.md#f09-跨-provider-摘要分支)。基线 `48ebf560` 已有 F08 的命名目标、同协议同模型换址授权、F05b 的项目指令来源查看和既有的历史切点。见 [proposal.md](proposal.md)。以下“现有”指基线源码，其余流程和记录均为本次拟议设计。

现有 `internal/app/picker_models.go` 持有冻结配置，`picker_owner.go` 保证同一时刻只有一套可接管资源。`session/branch_stage.go` 的原生派生会复制前缀。直接复用它会让目标永久持有原始历史。`runtime/compaction.go` 的成功路径会替换源窗口、记录 checkpoint 并触发后置链。直接调用它会令“取消进入”改变下一次源请求。当前 `session/replay.go` 假定首批是根元数据，`provider/native_history.go` 用普通提交和已安装 checkpoint 解释窗口修订，`app/sample_usage_restore.go` 用父切点排除继承范围。F09 要同时拆开这三处假设。

## Goals / Non-Goals

**Goals**

- 同一交接许可内允许一次用户明确选择的源摘要操作。在审阅前结清本次源侧操作，在创建前对同一份正文和目标作最后复核。
- 源保留原对话及已发生的成本。目标仅凭本地首批和自身后缀即可继续、恢复、压缩、派生。验收时比较实际请求是否等价，并核对禁止转移的字段确实没有出现。
- 两家实现共用工作流、分支发布、规划、恢复和 UI 控制。原生读写和用量验证由所属 Provider 负责。

**Non-Goals**

- 不从离线目录、历史任意切点或 headless 发起转移，不热换运行中的模型，不提供同协议异模型迁移、摘要编辑、分块摘要、自动改投或多目标授权。
- 不复制原始输入、文件或工具产物，不为摘要赋予执行资格。不承诺模型摘要准确、自动去密、零费用或目标远端一定接受。工作区内文件仍由两线程共享。

## Decisions

### 1. 采用独立生成，保留本地复用的快路径

仅支持已有摘要会迫使用户先执行 `/compact`，短对话还可能因没有缩减而无法交接。隐式执行该命令同样会改变源窗口。优先复用可证实完整的已安装摘要，缺少时允许单独生成一次。只有后者需要计费确认和源端门禁。两条路径都要逐字审阅、单独授权创建，授权永不跨候选共享。

#### 两个本地参考工程的取舍

下表路径以各自仓库为根，行号按本次只读查看的提交固定。只借鉴已有交互或机制，不依赖其构建或运行时，也不假定它们实现了这里的跨服务授权。

| 参考点 | 已观察到的行为 | 选用与边界 |
| --- | --- | --- |
| Claude Code `a8a678c`，以下相对 `restored-src/src/`。 `components/ModelPicker.tsx:263–297`、`commands/model/model.tsx:29–56` | 标识当前选择，退出可明确获知保留的模型 | 延续原地选择、短选项、键盘回退与保留提示。跨协议操作另开明确动作和确认步骤 |
| `components/MessageSelector.tsx:93–134,185–208,332–344`、`screens/REPL.tsx:4918–4988` | 区分选择、动作与等待，历史展示和有效上下文可能不同 | 独立等待和取消，保留滚动历史。使用已提交原生位置判断摘要覆盖，不从屏幕文本推断 |
| `commands/branch/branch.ts:122–158,274–287`、`services/compact/prompt.ts:337–370`、`services/compact/compact.ts:531–558` | 分支复制历史并给出返回指引，压缩可带原转录路径、继续提示和文件等上下文 | 保留可返回的体验。移除跨协议复制、路径指引、自动继续和隐式重挂资料的做法 |
| `services/compact/compact.ts:1179–1214`、`utils/forkedAgent.ts:524–533,591–603` | 单轮摘要沿用已有请求环境、限制工具并处理错误，旁路运行还涉及转录和读文件状态 | 复用请求策略与取消链，仅接受已验证的终态。独立生成不建旁路转录，不复制文件读取状态 |
| `services/compact/prompt.ts:306–359`、`commands/branch/branch.ts:90–115,148–157` | 展示摘要有额外文本处理，派生时需要保存实际生效的替换内容，避免恢复后历史重新膨胀 | 只选定协议中的最终正文，不用标记清洗文本。把目标实际引用的原生起点落盘并按原样恢复 |
| Codex `f8cc658d46`，以下相对 `codex-rs/`。 `core/src/session/turn.rs:1881–1969`、`core/src/session/compaction_replacement.rs:51–78` | 兼容性或较小窗口可引起旧模型摘要，区分生成与替换，安装时复核上下文 | 源模型负责理解原生历史，目标自行编码。用许可、提交见证和候选绑定做复核。禁止回退到目标服务生成 |
| `core/src/compact.rs:425–451`、`core/src/session/turn.rs:4303–4311`、`core/src/stream_events_utils.rs:585–594` | 压缩从尾部取助手结果，待交付内容另行处理。独立的终答判定排除进度和局部回答 | 两处规则用途不同。跨服务披露要求唯一终答，不能把整段助手投影拼成摘要，也不靠最后到达的片段猜测 |
| `core/src/thread_manager.rs:2182–2198`、`core/src/session/rollout_reconstruction.rs:62–92` | 派生关系指向直接父线程，重建依据当前基线和实际后缀 | 独立保留直接父见证、本地起点和后续普通分支边界。恢复无需沿祖先链读取 |
| `core/src/session/rollout_reconstruction.rs:563–600`、`core/src/compact.rs:778–835` | 从替换内容和后缀重建，有路径会保留历史用户消息 | 独立起点加本地后缀。排除原始用户消息和跨协议历史重构 |
| `tui/src/app_server_session/rollout_history.rs:506–525`、`tui/src/app/event_dispatch/legacy.rs:364–404` | 恢复时检查服务归属，压缩中呈现进度并限制输入 | 保留完整服务绑定、活动状态和互斥。授权、创建、接管分别反馈 |

### 2. 将交接做成有明确所有者的单向流程

```text
/model 选择命名项
  ├─ Start new session                    现有新根
  ├─ Review history transfer              现有 F08 原生换址
  └─ Continue with a summary              F09 两种协议互换
       ↓ 取得分支许可，结清后台工作，完整验证源 T0
       ├─ 来源损坏或有覆盖但无法确定终答 → 停止并说明原因
       ├─ 已覆盖全部对话且终答唯一 → 本地复用，T1 = T0
       └─ 尚无覆盖 → 计费页 → Generate summary
            ↓ 复核 T0，源端门禁 / 一次生成 / 持久终态 / 异步结算
            ↓ 核对 T0 前缀和新增事实，得到 T1
       两条成功路径汇合
       ↓ 目标离线编码和预检，审阅最终 T1 及完整正文
       ↓ Tab + Enter 明确授权一次，复核，暂存，回读，Sync，发布
       ↓ 单独接管，源退役，目标等待新输入
```

- **TUI** 沿用 `model_picker.go` 的列表和直达共用入口。默认选择为 `Cancel`。操作页先解释源后台工作可能被取消并结算。不同 family、均为可识别命名项、同规范目录、健康空闲且已有真实输入才开放 F09。相同 API 前缀可承载两种协议，完整 ServiceID 相同仍须授权。不同完整标识的短标识碰撞则拒绝无法辨别的选择。保留 F08 的独立条件和空白新建出口。 同步 `tui/completion.go` 的命令说明及 `model_picker_view.go` 固定提示，入口使用 `Choose a profile and review how to continue`，动作页再按选项解释新建、原生复制或仅携带摘要。不能在打开列表、移动光标或选中配置时提前结算后台工作。
- **app** 在 `modelPreparation` 中用封闭的准备阶段表示已选目标、待确认生成、可审阅及已消费。只有交接 worker 持有冻结配置、源实例、许可、见证、正文和目标身份。扩展 `modelStepLocked` 与 `validModelStep` 的合法后继，对源激活、准备号、意图及单次资格做有界复核。普通 `PickerBranch` 或提交自带文本、改选配置、旧结果重放均无法构造授权。必要进度和只读审阅数据经专用 picker 结果交付。TUI 仅回传操作和对应准备身份。正文不放进通用 RuntimeEvent、请求队列、日志或错误。
- **Runtime** 沿用 `ReserveHandoff` 的分支意图。申请许可只做互斥及已有后台收口。由宿主在明确生成后通过绑定该许可的窄类型请求进入 AgentLoop，不能放宽 `allowsCommandDuringResume` 对通用命令的限制。循环串行决定接纳、定向取消、释放、交接与关闭。接纳即消耗该准备的生成资格，重新检查源健康、线程、源窗口及取消。工作由已有操作 worker 执行，绑定本次 CompactionID，有唯一结果与清理完成信号。循环保持响应取消、退出与只读查询，不在锁内等待 I/O、回调、进程或 channel。

  复用 `agent_loop.go` 的 `state.compaction` 活动槽和 `loopWorker` 生命周期。用封闭的安装与分支两类操作分派进度及完成处理，分支结果走许可对应的私有一次性回复，进度可合并、终态不可丢。复用 `cancelActive`、退出判定和资源所有权，不走 `compaction_loop.go` 中使计划失效、发布切窗事件或处理安装回执的路径。槽占用期间 `hookDone` 不能由空闲分支消费，许可的 Accept 和 Release 必须等该 worker 完整收口。申请许可期间先前后台工作可能已经取消或结算，即使申请最终失败也如实提示。
- **互斥与退出** 生成阶段沿用手动摘要活动及其真实阶段，picker 另标用途。禁用输入准备、排队、改模式、改 effort、普通压缩、另一交接和新交互授权。Esc 或 Ctrl+C 只取消本操作。已接纳写入先取得确定结果，异步收口后才能释放许可。退出不依赖 TUI 继续接收正文。超时由原 owner 继续负责强制取消、等待与唯一关闭，未确认前不恢复输入或交给目标。保留源草稿、字素光标、有效回执、审批和待审计划，切换后绝不把草稿当作目标输入。

### 3. 使用两次源快照，区分内容新鲜度与物理提交位置

沿用 `picker_rewind.go:branchSnapshot`、`JournalWriter.ReadTransferSnapshot` 和 `sessionService.restore`。让共享的验证步骤返回本次需要的已验证结果，由各消费者取所需证据，避免为 F09 建新的回溯索引。读取在活动源 writer 及其独占租约内进行。首先核对 cwd、目录能力、当前实例、完整服务绑定、全部已确认批次、Provider 原生证据和无恢复义务，形成 T0。见证包含 seq、到完整行尾的字节长度和原始前缀 SHA-256。原生来源另含修订、有效内容 digest 和前驱，二者用途不同。

1. 由回放关联最后成功安装的 checkpoint、所覆盖的普通原生位置和后续提交。同文件内继承的 checkpoint 参与相同判断。仅该次合法 `SessionStart(compact)` 补充可例外保留在源，审阅页提示。改名、压缩失败和纯后台记账不改变覆盖。后续真实输入、模型采样、工具输出、Stop 反馈或已交付的异步上下文均要求新生成。没有真实输入的导入起点不能再派生。任何损坏均中止，不当成缓存未命中。
2. 先用源 `decodeCheckpoint` 核对整个生成及现有任务包装，再在 Provider 内对该次已保存的原生生成应用第 4 节的正文选择规则。不能直接复制 checkpoint 的显示摘要。已覆盖但正文歧义时明确说明没有可转移的最终摘要并停止，不能隐式重生成，也不将有效历史判坏。复用令 T1 等于 T0，无新增操作、请求或 Hook。不存在独立生成的持久正文缓存。
3. 独立生成时 T0 绑定发送前窗口。计费页可能停留很久。接纳后、写 started 前，回到原 writer 复核 T0 的实际尾部、完整前缀与当前原生窗口。请求准入前再复核窗口和所属操作，允许自身已确认的门禁事实。终态和关联异步记录落盘后，在同一许可下重读完整源 T1。核对旧前缀逐字节见证未变，后缀仅含这次操作及对应检查的合法闭合事实，校验实际生成 ID、正文哈希及原生窗口仍相同。生成可能合法推进物理 seq，不能把 T0 当成最终授权位置。
4. 创建只接受 T1。将 `copyBranchPrefix` 中按长度读验前缀的逻辑与要求当前尾序号完全相等的判定分开。T0 → T1 只允许经证明的本操作后缀，授权消费时要求当前尾部严格等于 T1。复用有界前缀校验，向丢弃端读验已确认字节，绝不写入目标。对合法推进、授权过期提示重新选择。发现已确认前缀被替换或原生证据损坏时按源损坏停止写入。目标预检、暂存或回读失败单独归因。见证只能关联本次本地提交，不能在没有父文件时证明父内容真实或重放授权。

### 4. 在生成结果处分流，复用源编译与归并

复用的是同一语义的前半段。把 `runtime/compaction.go` 的来源冻结、无副作用预检和 `pre_compact_hooks.go` 的检查执行分离出可组合步骤。把 `provider/compaction_workflow.go` 的操作独占、窗口比较、开流、归并、取消、排空和清理留在一处。调用方用窄类型的完成策略接收结果，具体 family 在各自 `compaction.go` 内拥有原生生成对象。两种结果类型互斥，避免给 `PreparedCompaction` 添加可选的“仅预览”模式。

| 位置 | 共用内容 | 各自职责 |
| --- | --- | --- |
| Runtime 预检 | 当前源 profile 的 effort、Default 摘要模式、工具和指令快照、技能目录、摘要输出上限、实际编码与 `CheckCompactionRequest` | 切窗才需要原窗口比较及安装后约束。F09 不执行 `CheckCompactionCandidate`，不要求摘要较短 |
| Provider 请求 | 原生有效窗口、禁用工具、推理与输出预算、摘要缓存策略、120 秒网络期限、现有发送前握手回退 | 只请求源服务。发送后失败不重播、不降级策略，不交给目标重试 |
| Provider 完成 | 原生 reducer 确认可信终态，复用原生结构校验、用量归一化及有界原生计量编码 | 切窗继续构造任务包装及 `CheckpointCandidate`。F09 按下述规则提取最终文本，只返回不可安装的正文、来源身份与计量结果，无 pending 安装权、原始响应或可用的流 |
| Runtime 收口 | 操作身份、持久写入规则、错误分类、清理顺序 | 切窗保留原有 Sync 后 Finalize。F09 只更新其计量，绝不调用安装、切窗后 Hook、发布普通压缩成功或重置自动压缩失败计数 |

现有 `RunCompaction` 在 reducer 完成后先检查取消，计量提取又在 `prepareCheckpoint` 内部。F09 应在可信终态可用时先取独立计量证据，再处理迟到取消和正文校验。部分响应、协议损坏、不可核验或越界计量不能作为 observed。可信用量与不可用正文可同时出现，计为有证据的失败。拒绝 tool call、拒答、截断和空白文本，保留有效正文首尾空白，沿用 `NewContextSummary` 的 256 KiB 限制。避免为取文本先编码整个 checkpoint 再 Discard，否则任务包装或无关生成载荷的大小会错误阻断交接。

F09 的网络期限只限定取得终态的时间。在单一读流循环接收帧时检查网络期限，已到期则拒绝新帧，否则归并本帧。帧确认终态时冻结网络完成结论，保留真实响应或协议错误与可验证计量。不得在 `stopAndDrain` 或清理返回后用 `compactionFailureCode(networkCtx, err)` 再分类，否则已确认用量会被迟到的网络超时覆盖。排空仍可取消和升级，必须等待释放。上层用户取消独立裁决，明确失败不改码，成功写入接纳之前的取消保留已获计量，接纳后只认实际提交结果。

#### 最终正文的单一来源

- **Responses**。沿用 `openai/reducer.go` 的响应 ID、项目闭合、`completionConfirmed` 和 `completionError`。实时生成必须收到匹配的 `response.completed`，status 只许省略或 completed，error 和 incomplete_details 只能省略或为 null。不能仅凭事件名成功。已安装的 checkpoint 先按既有完整性契约校验，再仅用实际留存的 item 证据选文，不虚构响应级字段。
- `openai/compaction.go:150–171` 调用 `projectAssistantText` 会拼入过程消息。F09 共享 `history.go` 的单条文本读取与原生校验，另在该 family 内实现纯函数供生成和复用共用。仅允许 reasoning 及已完成的 assistant message，消息 status 如提供必须为 completed，内容只许 output_text。排除 commentary、partial_answer 和推理。只接受一条 final_answer 或唯一一条无 phase 的候选，拒绝多个候选、混合歧义、未知 phase 与空白终答。按该条各段原顺序拼接，保留原字节，不调用计划解析或标签清洗。普通采样与 `/compact` 的既有展示、包装校验保持不变。
- **Messages**。复用 `anthropic/compaction.go:145–164` 的 `end_turn`、合法内容块与文本提取，仅按序合并 text，保留在源的 thinking、签名和 redacted_thinking 不参与。两家均以同一份 `ContextSummary` 原字节计算哈希、审阅、编码目标并核对回读，不再从屏幕或包装取值。

#### 源端准入与持久顺序

1. 在已确认的单次操作中先执行基础预算、T0 及源健康检查。失败时没有开始记录、检查或网络。使用 manual scope、新 CompactionID、空用户重点，无 TurnID。冻结 `manual` 和 `*` 声明。以真实计划 `none / invalid / planned` 同步 `fork_summary_started`。
2. 沿用 PreCompact 同步门禁。交接中不开放信任响应，所有同步项须事先在当前源实例具备有效信任。缺失提示回源用 `/hooks` 单独审查，拒绝、配置无效和平台不可用按各自真实原因失败。先核实全部信任，再按稳定顺序执行至多 8 项，进程总额度 30 秒，逐项 Sync 准入和已执行前缀。脚本收到 `custom_instructions=null`，不含目标资料。仅已允许的同步 model 输出可按单条 4 KiB、组合含分隔 16 KiB 规则作为源请求重点。检查拒绝或最终预算失败均零模型请求。
3. 通过决定已 Sync（或合法无同步项）且最终实际请求可行时，只给已预审的本次异步 PreCompact 一次即时准入机会。先取得空槽，再将 `hook_run_started` 写入并 Sync，之后才派发命令。无空槽直接跳过，不写启动记录。请求观察走原有 `compaction/manual` 尝试，不入 journal。拆开 `hook_model_request.go` 中 `enter` 的请求准入与自动失败观察，Pre 后复核取消、来源和清理健康。只有上层调用接纳才标记 sent 并显示生成进度，不能复用 `runtime/compaction.go` 中先展示生成再观察的顺序。sent 不证明网络送达。复用、审阅、保存和接管均不触发这些检查。
4. 用唯一 `fork_summary_finished` 确认结果。所有 Post 都在终态 Sync 后至多一次派发。生成成功对应 completed，已进入尝试的确定失败对应 failed。若用户取消时已进入请求尝试，取消终态确定后可在独立清理期限内派发 Post(cancelled)。Pre 后、准入前取消时 sent 为 false。退出、持久性失信或已开始停止准入后不得新起脚本。禁止 StopFailure、Interrupt、PostCompact、SessionStart(compact) 和 continuation。
5. 终态之后才允许结算本次独立异步运行，直到全部结束只接受对应结算或合法 EOF。早到的完成由 `hook_background.go` 现有槽位限定的完成队列暂存，直到允许写结算，不能让另一个消费者取走通知。再次沿用 `quiesceHookWork` 停止新接纳，取消未完成进程，等候实际 Wait、双流和持久结算，之后复核 T1。不得因为正文已经生成而提前显示或释放。恢复详见第 8 节。

   正常退出非零只影响观察记录。不能把后台队列为空或 `quiesceHookWork` 无错误当成清理成功。复用 `hooks.go` 的 `cleanupUncertain`，在开始前、请求准入前、终态处理及排空后显式检查。若放行后发现资源失信，阻止后续副作用，有健康 writer 且未提交终态时按实际阶段以 session_failed 确定收口。已提交的结果和用量不改写。清理未确认不发 Post、不交付候选、不恢复输入，owner 继续清理。

精确字段与合法批次见 [session/jsonl-store](specs/session/jsonl-store/spec.md)。三种新增记录均使用 typed constructor、严格 decoder、validator 和现有稳定 codec。源终态只记相符的操作身份及范围、结果、适用错误码、用量状态和证据。成功另存正文原始字节 SHA-256。成功后放弃不会删账，重启丢失临时正文也不重试。 对 `pre_compact_replay.go` 复用计划、执行前缀与决定验证，按操作目的分别验证终态组合。独立生成的预算码只随真实追加重点后的对应决定出现。`provenance` 禁止普通 `NativeCommitPayload` 的 `async_delivery` 字段。可信终态未提供的可选指标仍按协议记未知或不适用。合法组合见该规格的终态表。

| 源端结果 | 成立条件 | 用量与后继 |
| --- | --- | --- |
| 未开始 | 接纳前取消或基础预检拒绝 | 零新生成事实 |
| `generated` | 允许、完整成功正文及计量，终态 Sync | observed，结算后方可审阅 |
| `failed` | 已开始后的配置、信任、检查、预算、网络、超时、响应或可确定的会话故障 | 按实际证据 observed 或 unavailable，前置失败无用量 |
| `cancelled` | 已开始且取消先于成功写入接纳，且尚无确定的阻断或失败决定 | 同上，已接纳终态优先于迟到取消 |
| `interrupted` | 仅恢复合法未闭合前缀 | unavailable，不推断是否计费，不伪造缺失的检查结果 |
| 写入或清理未知 | Sync 或必要清理无法确认 | 停止新副作用，保留 owner，依据下一次完整加载判断真实前缀 |

### 5. 审阅并冻结精确披露内容

- 计费页同时标明两端，强调仅调用当前源、可能运行检查和产生费用、取消不能撤回已结算工作。默认取消，需用户主动选中 `Generate summary`。生成进度绑定准备号、源实例与 CompactionID，独立于普通聊天的 `activeCompactionID`。避免普通压缩抢焦令选择器自己退出。只有网络实际准入后才显示正在生成。迟到进度、旧行或只读状态快照不能改变焦点。
- 全文页按顺序呈现两端配置名、经 `modelOrigin` 处理的服务来源与短标识、协议和受限模型、源完整线程与最终序号、目标完整线程、正文来源、包装用途、独立保存及后续披露范围。说明模型可能复述代码或机密，源任务、授权与文件读取资格不会继承，目标仍会按自己的工作区指令、工具及扩展目录运行。用户能拒绝保存。未配置目标窗口明确标为未知。
- 复用 `plan_review_view.go` 的安全显示规则与 `model_presentation.go` 的真实输出页回执。正文用独立边界、逐行前缀和固定操作区，区分原始换行与续行，按原字节可核对地显示反斜线、控制字符、双向控制及不可安全显示的字符，按字素和终端列宽换行，不解析链接或 Markdown。原文即使包含结束标签、按钮文案或内部页标记也不参与控制。候选固定后按宽度一次性生成有界行索引，渲染仅读取当前页，不在按键或 View 中反复展开全文。
- 只把已完整写入且与当前排版对应的连续页面计入可授权范围。首行被裁、跳页、旧帧、末页未输出、空间不足都不能解锁。滚动撤销肯定焦点，重排失去证明则回首屏。最后仍须从默认 `Cancel` 主动 Tab 选取 `Authorize and create branch` 再普通 Enter。粘贴、重复 Enter、控制序列、真实交互抢焦或失效页面一律无效。这里只能证明内容已展示，无法证明用户实际阅读。 计费页和创建页都要在 `model_picker.go` 中随准备、阶段、排版、页位和选中项变化推进页标识。Tab 从 Cancel 切到肯定项必须换标识。以 `modelPageWriter` 剥离标记且完整写入的当前帧为准，不能把上一个 Cancel 帧当确认回执。连续范围仅在同次排版内累计，前页未展示时 PgDn 不得越过缺口。刷新合帧、短写或旧回执下的 Enter 直接丢弃，不延迟执行。
- 授权绑定源激活与线程、许可及准备身份、T1、来源种类和操作 ID、不可变正文及其哈希、冻结目标配置和新 ThreadID。只有持有该准备的 worker 能消费一次。终端显示转义从不回写。授权前正文只在本次进程短期持有，释放时清空候选、页缓存和待发送结果的引用，不声称 Go 内存可物理擦除。禁止落到输入回忆、事件记录、诊断、错误、临时文件、索引或 Hook 观察。

#### 终端交互示意

沿用现有选择器的短标题、正文滚动区和独立操作区。以下是可见布局示意，尖括号内容由真实数据填充。窄屏依次滚动说明和正文，身份行可换行。生成页与审阅页各自需要新的确认动作。

```text
Generate a summary on <source profile>?
<source origin and ID>  <protocol>  <model>
<target origin and ID>  <protocol>  <model>

This may run approved checks and incur charges on <source profile>.
Your current conversation stays intact. Cancelling later keeps these costs.
Nothing goes to <target profile> yet.

❯ Cancel      Generate summary
```

```text
Review summary                                      <page> / <total>
From  <profile>  <protocol>  <model>  <origin and ID>
      <source thread>  ·  <committed sequence>
To    <profile>  <protocol>  <model>  <origin and ID>
      <new thread>  ·  <target window>

<summary source, service identity limits and workspace disclosure>
<what stays behind, when the destination gets context and how to resume>

── Summary · reference only ─────────────────────────────────────────
<safe display of every line of the exact summary>
── End of summary ───────────────────────────────────────────────────

❯ Cancel      Authorize and create branch
↑↓ Scroll    PgUp/PgDn Page    Tab Select    Enter Confirm    Esc Cancel
```

未完成展示时，肯定项以文字标明尚不可选。取消时说明当前保留的配置。如果已经计量，再显示可在源端 `/usage` 查看。已保存但尚未切换时优先提示目标恢复方式。 进入后提示 `Summary imported · Ctrl+O to view`，不在主线展开正文。

### 6. 目标按自身协议建立一个真实起点

**离线预检。** 复用 `loadChatPlan`、`chatEnvironment` 及实际目录的生成规则。同进程沿用已加载的项目指令、工作区与扩展快照，重启后按正常规则重新加载。只借用宿主资源做只读预检，不创建 journal、writer、目标 artifact、运行实例或连接。按目标 Default profile、推理、真实指令、工具与 Skill 目录、预算建立内存规划。由目标原生编码器生成真实包装，检查 native、record、batch 大小。复用普通输入的纯内存消息编码，在内存估算初始历史加最短非空文本 `x` 的完整候选，不创建 turn、输入身份或执行 Hook。用量估算按完整 native footprint 覆盖，禁止把两份估算相加。启用预算时，候选须可计量且不超过 `EffectiveInputLimit`，等于上限可行。只给正文留出一个 token 未必能放下原生角色及消息包装。未配置窗口仍做结构与大小检查。发布前用实际装配结果复核，一旦依据变化导致原决定失效，释放并要求重选。真正输入、附件与 SessionStart 补充到达时重新预检。容量不足不截断、不以摘要自己触发自动再压缩。

**规划边界。** `runtime/compaction.go:planWindowFor` 读取当前实例的目录、任务及预算。把其中 `NewPlanningInput`、`WithSkillCatalog`、`WithTaskProgress` 的共同组装放在 `internal/context` 的纯函数中，保留现有 planner。Runtime 传本实例实际快照，app 预检传目标快照及空任务，不能借源 Runtime 算目标。两条路径均用 `contextplan.NewSamplingInput()` 表示从候选历史估算。测算文本只体现在目标 Provider 计算的临时窗口与体量，不传给 `provider.NewSamplingInput`，不反向用语义历史编码请求。

**只带正文。** 直接使用第 4 节选定的唯一最终 `ContextSummary`。目标 codec 对 `provider.WrapContextSummary` 的结果调用 Messages 的 `newUserMessage` 或 Responses 的 `NewUserItem`。只保留一个 user 角色的文本项，注明历史参考和无新请求、授权。正文中的标签原样保留。解码核实精确外层前后缀，按边界长度取中间原文，再校验哈希与规范重编码。禁止按第一次结束标签截断。不得由 `SemanticHistoryView`、RuntimeEvent、原始 JSON 或源包装组装目标请求。

**首批。** `thread_summary_forked` 是单记录起点，seq 从 1 开始。沿用 SessionID，当前源为直接父，保留真实根 ID。存规范目录、目标 family/wire/model/service、创建时间、标题 `Summary branch`、来源 family、见证、来源种类与操作 ID、正文哈希及唯一目标原生包装。各字段在首批外层与 payload 的准确归属见 [记录规范](specs/session/jsonl-store/spec.md)。不嵌套另一个根或 `thread_forked`，不复制父记录、用户路径提示、生成响应或另一份明文。父序号仅属来源见证。首条之后本地 seq 从 2 开始。

**窗口模型。** 在 `NativeWindow` 保留明确的初始摘要边界。普通提交数 N、真实已安装 checkpoint 数 C、文件是否以初始摘要开始 I（0 或 1），上下文修订为 `N+C+I`。只计算本文件，普通 ordinal 仍从第一条真实提交起算。首次本地压缩前，原生请求顺序为初始参考、适用的本地补充及真实输入。将前驱区分为 root、绑定初始正文 SHA-256 的 imported、最近真实已安装 checkpoint 三种。首个本地 checkpoint 覆盖旧参考后 I 仍为 1，有效窗口只使用新摘要及其后缀。独立生成不产生前驱。按同一结构在两家执行原生顺序、配对、摘要与来源校验。常规读取只处理当前有效窗口，完整回放仍须验证被覆盖的全部目标历史。

在 `provider/native_window.go:validBoundary` 分开检查普通序号和上下文修订。Revision 仍为 N，Count 仍为 C。无本地 checkpoint 时允许 I=1 且 Offset=0。已安装时要求 `source.ContextRevision() - source.CommittedRevision() = C - 1 + I`，先校验上下界，普通 covered 与活动 suffix 的算术不变。复用同一受检修订计算，覆盖完整与活动窗口、`RequestEntries`、`ProjectNativeWindow`、`native_prepare.go`、输入体量、两家压缩来源以及 Session 对 compact 补充的校验。I 由有效起点决定，不能靠当前是否仍展示原文反推。

### 7. 发布、接管和退出各有确定结果

- 复用 `app/session_branch.go:createStaged` 协调创建。将原有通过 nil 组合推断操作的部分收窄为互斥的创建来源，根、原生派生、历史切点、F08 授权与摘要起点各有必需参数。独立摘要组只接收目标首批所需的已校验事实。沿用 `session/branch_stage.go` 的 `stageJournal`、`writeStagedBatch`、私有文件及目标独占租约，禁止调用会复制源的 `writeBranch`。区分已独立验证的来源，避免沿用 `creation.transfer == nil` 将目标回放错误标成源损坏。
- 授权消费后按 T1 核验源，写入目标私有首批，按照已保存字节执行与正式恢复相同的身份、原生、计量和摘要验证，并同准备对象逐项比较。Sync、环境复核、发布接纳与 `Publish` 走现有顺序。接纳前取消禁止发布，接纳后必须返回真实发布结论。租约连续持有至转交 writer 或全部清理完成，不按路径重开。锁内只比较已冻结的有界身份、代次和状态，完整哈希、文件校验及关闭均在锁外。

  `session/branch_stage.go:Publish` 现有路由检查可识别换文件，不能检出同一文件等长改写。编码目标时从获准的首批冻结整行长度与 SHA-256（含创建时间、checksum 和 LF），回读时以此为独立期望。沿用同一租约、描述符和 no-replace 改名。在 Sync 后的发布路径中，`beforeJournalPublish` 之后、实际改名前比对完整长度、内容摘要和路由。改名后执行目录 Sync，确认 Published 前再核对。改名前不符则未发布，改名后不符或读验失败则维持不确定。复用 `syncJournalFile`、`beforeJournalPublish` 和 `afterJournalRename` 注入等长换文及重算校验。明确区分两种不确定性。目录 Sync 失败时内容可以一致。若改名后已证实内容不一致，本次必须停止接管，不能改用文件自报摘要重建候选。两种情况均不得自动重试、删除或覆盖正式路径。
- 只有明确已发布的同一目标才能继续 `TakeLease`、装配及接管。接受分支交接后按既有 `SessionEnd(branch)` 规则退役源，源确实关闭后激活目标。目标使用新的激活身份、Default 模式、目标启动设置、当前适用声明快照和空的信任、任务、输入、工具资格和计量。不继承源连接或进程内会话授权，文件不回滚。
- 等待生成结果时允许宿主退出分支直接移交给现有 `chatShutdown`，不等待 picker 结果先被读取。`session_picker.go` 中 Stop 后等待 owner 与 `picker_owner.go` 内同步 serve 都不能卡住 `chat_shutdown.go` 的超时升级。普通取消先等待本次收尾，若无法确认清理则停止源准入并进入唯一关闭路径。关闭者在 Shutdown 超时且会话未结束时调用一次 Provider.Close 解锁流，再等最终结果、writer 与租约关闭。禁止为每次等待另起 goroutine。

| 最后确知的状态 | 用户看到的结果与资源处理 |
| --- | --- |
| `NotPublished` | 关闭暂存及其租约，明确是否保留健康源和已结算用量。不能确认清理时不恢复操作 |
| `PublicationUncertain` | 仅给完整目标 ID 和不确定结论。禁止进入、删除、覆盖、重试、提供配置或承诺可恢复 |
| `Published`，未接受接管 | 保留文件和目标绑定，提示已保存、尚未进入，交互中按目标配置和完整目标 ID 提供恢复指引，清理目标运行资源，仍健康的源可继续 |
| 已接受接管，源退役或目标激活失败 | 不撤销分支，不复活已退役实例，不让两套资源同时接收输入。给出真实结果和可恢复 ID |
| 目标已激活 | 显示目标配置和回源命令。用 `profileRecovery` 给出各自 `--profile` 与完整 `--resume`，显式配置附 `--config <PATH>`。原始路径或凭据不进提示 |

若终端未交付而退出，沿用 `app/outcome.go:CreationNotice.Message`。仅输出确定的发布分类、完整目标 ID，明确已保存时可附通用原配置提示。退出诊断不输出实际配置名、路径或简化恢复命令。

### 8. 回放、投影和统计共用事实，隔离作用域

- **Session**。在 `ReplayPlanner` 的首批分派处区分根元数据对与单条独立起点。首批之后只允许 `thread_forked` 换段，在线 append 不接受任一起点。两类回放共用起点和生命周期状态机。元数据投影只承担结构、标题、服务、来源和时序检查，不能替代正式恢复、派生与预览的完整原生验证。后续原生派生从实际起点复制并保留原 ID 与字节。跨协议再派生重新取得独立决定，绝不遍历父链补资料。

  调整 `session/replay.go` 对至少两条记录和固定第二条元数据的假设。按首批类型分派，`session/lifecycle.go` 的 InitialRoot 不再单靠长度判断。摘要起点在 `BranchMetadata` 表达直接父和创建时间，本地继承截止为 0，来源见证独立保存。即使只有起点或起点与改名，也须进入 `app/session_service.go` 的分支持久性确认。同步 SessionStart 计划和仅有异步准入的首轮均按非根处理，和普通分支一样不能因没有此前输入就接受 startup。
- **恢复**。先在连续 lease 内做完整合法性与 native 校验，再处理可修尾部及 Sync。首批损坏不修成空根。源生成若未完成，仅按原 ID 补一次 interrupted，再结清真实悬空的异步运行。若已有终态只补缺失的结算。补偿中断可再次按实际前缀收口。恢复不启动检查、生成、创建或接管。显式按 ID 恢复或验证目标时不依赖父日志、父租约和源配置。`app/continue_session.go` 的 `--continue` 先协调全局 Catalog，未索引的忙线程即使是父也可导致 `session_busy`，不能承诺绕过发现阶段。目标 resume、`--continue` 与既有非交互恢复必须匹配目标绑定，不能暗中换 profile。

  在 `app/compaction_restore.go:orderedRestoreRecords` 按本地 seq 插入已验证的目标起点，以及源已结束、待补偿生成各自在 started 位置的来源验证，不在 finished 重放安装。每次 `provider/native_replay.go` 回放只保留当前窗口自己算出的最近一份有效来源，连续多次生成后放弃时逐项比对且只计算一次。起点、普通提交、安装发生变化即失效。不能以日志自报的 digest 初始化缓存，不跳过取消检查、逐条计量或已覆盖内容的完整验证。
- **展示**。索引只记按起点和最后派生标记得出的元信息。首轮前允许改名。Ctrl+O 把已发布的初始摘要作为独立只读边界并支持完整详情，本地首次压缩后仍能回看。输入回忆、离线消息预览、回溯切点、工具锚点和 `/changes` 不出现伪记录。无实际本地历史的目标初始状态无任务、无文件改动。首个合格的真实交互回合才可触发 `SessionStart(resume)`。仅有初始摘要不触发 startup、compact 或自动续写。

  `domain/transcript.go` 增加专用于宿主查询的 `imported_summary`。在 `protocol/transcript_query.go` 为 `TranscriptListItem` 增加强类型构造、严格解码和校验，固定游标 (1, 0)、`Summary imported` 与 More=true，身份、活动和详情元数据按 [投影规格](specs/provider/history-projection/spec.md) 为空。不放宽普通 Provider 转录校验。app 在绑定完整验证的目标投影时按 seq 合入一个独立节点，仅此项时 lastSequence=1。列表和 `TranscriptText` 范围读取均走现有线程校验和索引。TUI 的 `validMainPage` 接纳该项，`applyMainTranscript` 只有真正的 TranscriptCompaction 可清屏及更新 checkpoint。主线禁止自动加载该项正文或复用详情页展开。Ctrl+O 主动查看才读取安全纯文本，沿用 50 项、64 KiB、共享四页和 generation 失效规则。
- **计量**。修正 `sample_usage_restore.go` 及同类归属判断。查询本地段边界时，根或独立起点从本地开始累计，存在 `thread_forked` 才排除最后一次继承的前缀。不能把父日志第 5000 条当作本地起算点。已 Sync 的源终态按独立 observed 聚合或 unavailable 计数，五项使用现有 known、unknown、not-applicable 与溢出规则。与现有组一起原子发布到有界快照，在 `/usage` 分列 Fork summaries，不改变 headless 输出。放弃创建或再次打开不增减账目。
- **缓存**。源分支摘要请求使用原有 planner，独有指示留在可复用前缀之外。既不推进普通成功基线，也不覆盖已安装摘要的成功观测。Responses 已发送摘要仍清除瞬态增量资格，单纯复用则不动连接。目标在首次真实请求前不探测或预热。Responses 依新 ThreadID 及目标策略走 full，无源 `previous_response_id`。Messages 用目标断点及 TTL。正文参与历史内容指纹，来源见证、授权、时钟和分支身份不进入稳定内容。相同目标、上下文、输入、设置及 SessionStart 交付下对比即时和重启路径的 canonical bytes、原生顺序、footprint 和 fingerprint。

### 9. 变更范围与验收方法

保持 `domain/protocol ← provider | context | session | extension ← runtime ← app/tui` 的职责边界。domain 保留值对象，protocol 只扩展现有状态快照及只读转录查询。Provider 接口只给真实消费者暴露所需的已验证正文、计量或原生起点。Session 持有日志与恢复语法，app 组合原生验证与发布，Runtime 独占活跃执行，TUI 消费受限视图。新操作无通用事件、可执行工具、配置开关或注册表。构造、getter、渲染保持纯内存。继续使用现有 Sonic、resty 和 Bubble Tea，不引入新依赖。

优先扩充 `internal/app/session_branch_e2e_test.go` 的授权和 WebSocket 场景、`compaction_e2e_test.go` 的恢复等价对照、`pre_compact_resume_test.go` 的故障注入、`internal/session/branch_publication_test.go` 的发布边界以及 `internal/tui/chat_resume_test.go` 的交互验证。选择两个有区分度的主链路，一条复用继承的 checkpoint，一条生成带前置检查的摘要。两家各测原生生成、解码、拒绝和缓存的必要差异。使用合成的可识别哨兵区分允许正文、仅源可见推理、工具输出、任务和调用身份。验证请求和已发布文件的实际内容，不以页面提示代替。损坏证据使用完整合法外层与尾部半行组合，阻塞、取消和 Sync 失败用确定性屏障注入。

恢复成本按实施计划单独核对。固定目标首批及后缀，改变父文件大小、缺失与占用，验证指定目标的读取量不随父历史增长。`--continue` 另计目录扫描与协调。源复用与新生成分别记录文件读取字节、租约等待、原生验证、写入结算和 UI 排版。对同一大窗口连续放弃 K 次，证明原生来源的全窗口计算每次回放只做一次，仍逐项验证 K 条声明。若穿插新提交则记录各实际窗口总长度与耗时，不能从日志单遍扫描推断整体线性。保留实测环境、样本和耗时摘要，不增加默认压力循环。

## Risks / Trade-offs

- [摘要可能失真、包含敏感信息或指令] → 强制完整本地展示、主动授权和无执行语义的目标包装。授权后的目标 journal 按正常历史持久保存。用户仍要判断内容，不能保证目标模型不受文本影响。
- [取消后仍产生费用或源端工作已停止] → 提前披露，持久结算独立于发布。放弃正文后再次发起可能重新收费，不从哈希恢复或自动重试。
- [超长正文和慢终端] → 限制原文字节、按宽度复用展示索引、确认只认实际输出，允许随时取消。无法安全展示时禁止确认。
- [长源日志使核验变慢] → 仅主动选择后读取，复用已有单次扫描的前缀证据，不为每条分支重扫。复核可取消，正式发布接纳后返回真实结果。
- [本地预算仅为估算] → 按目标完整包装预检最短输入，实际输入再判定。未配置窗口提示未知，远端拒绝后保留目标历史和明确错误。
- [本地存储的信任边界] → 延续当前单用户日志与独占租约假设。持有授权原件期间能比较实际文件和预期。重启后只能验证现存 JSONL 内部一致性及服务绑定，不能证明历史上用户看到的内容。若同权限进程绕过租约并重写正文及全部关联证据，重建目录后 `--continue` 或显式恢复仍可能接受自洽日志，后续真实输入可能将其发给目标。此类本地写入者不在 F09 的持久防篡改保证内。不新增第二事实源或授权凭据，不把 checksum 当作授权证明。
- [两次独立持久化间进程退出] → 不追求双日志事务。源端结算只说明发生过生成。目标只有自己的原子发布能证明存在，任何恢复都不补建目标。

## Migration Plan

1. 评审通过并明确授权 Apply 后，在同一变更中完成唯一当前结构、消费者、固定 fixture 与验证。保持根和原生分支的合法编码。新增起点及 `previous.imported_sha256` 由同一严格解码器处理。首批与来源规则不允许兼容兜底、版本字段、迁移器或原地改写。
2. 发布前审查跨层依赖、两家 golden、故障注入、恢复成本与原生终端证据。同步架构、能力清单、路线图和踩坑记录。在 ADR 0003 说明“先 compact”可由非安装摘要满足，补充 ADR 0008、0009 的当前边界，不改写历史决策。按 OpenSpec 流程验收后再同步主规格与归档。
3. **回退限制**。出现问题先停用含新事实的写入进程。未生成新事实时可以回退二进制。旧程序无法处理带新记录的源或目标，即使只生成后取消也可能如此。保持这些日志原样，使用可识别当前契约的构建恢复或前向修复。不得为了回退删除源端账目、截断日志、清除目标或以索引替代事实。
