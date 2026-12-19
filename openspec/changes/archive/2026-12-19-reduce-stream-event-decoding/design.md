## Context

基线为 `7599be2b`。本项落实 [G17 提案](proposal.md) 与[回合增量规格](specs/runtime/chat-turn/spec.md)。G04 的协议门禁、G06 的采样与终态所有权、G14 的 TUI 单订阅均已合入。G12 调整采样前后的历史读取，可以独立实施和回退。

### 一条普通正文的实际路径

| 边界 | 现在的动作 | 必须留下的责任 |
| --- | --- | --- |
| [OpenAI reducer](../../../../internal/provider/openai/reducer.go)、[Anthropic reducer](../../../../internal/provider/anthropic/reducer.go) | 从各自 wire 取得增量，[NewAssistantTextDelta](../../../../internal/protocol/payload.go) 检查非空并用 `MarshalStable` 写入 `Event.Payload` | 保留两家外部归并、原生历史和工具边界。此处是内部文本载荷的构造点 |
| [publishSampleReduction](../../../../internal/provider/sample_stream.go) → [NewSemanticStreamEvent](../../../../internal/provider/provider.go) | 构造时 `StreamEvent.Validate → Event.Validate → DecodeAssistantTextDelta`，通过后复制原始字节 | 语义种类白名单、封闭联合、载荷与信封合法性，terminal 不得夹带语义事件 |
| [consumeProviderStream](../../../../internal/runtime/sample_stream.go) | 逐项再验，`Semantic()` 再复制一次。文本按取消状态交付，[decorate](../../../../internal/runtime/runtime.go) 写入本地身份 | 首错、唯一终态、terminal 后事件、排空至关闭、提交线性化点及真实身份 |
| [handleTurnEvent](../../../../internal/runtime/agent_loop_worker.go) → [NewCorrelatedTurnItem](../../../../internal/protocol/control.go) | 校验 request ID、回合身份、封闭联合和 `Event.Validate`。当前构造和 `TurnEvent()` 均浅拷贝可写字节 | 请求归属、回合范围和控制队列时序。查询项的 `ContextEvent()` 已独立复制 |
| [ChatSession](../../../../internal/runtime/session.go) → [TUI 控制](../../../../internal/tui/chat_control.go) → [正文](../../../../internal/tui/chat_events.go) | 分发时先取一次 `TurnEvent()`。交互模式转交控制项，TUI 再验控制项、核对 scope 和活动请求，读取正文 | 单订阅、过期输出隔离、重订阅、顺序和焦点。直接注入 UI 消息的测试不代表整条链 |
| [流式 headless](../../../../internal/headless/stream_event.go) | [runStreamJSON](../../../../internal/app/chat_headless.go) 直接接 AgentLoop。先验控制项，按 request ID 找到 [projector](../../../../internal/headless/projector.go)，再读文本 | 请求和回合隔离、外部 InputID、JSONL v1 编码与关闭 |
| [单次 headless](../../../../internal/headless/runner.go) | `runSingle` 通过 `ChatSession.Submit` 收到已取出的事件，projector 检查活动回合并读文本，没有再次接收控制项 | 文本模式等待唯一成功终态和流关闭，JSON 模式可逐项输出，失败和断管按原规则收口 |

**评审取证**　基于 `7599be2b`，Go 1.24.13、darwin/arm64，按模式单独运行[现有双协议本地应用测试](../../../../internal/app/reasoning_e2e_test.go) `TestReasoningHeadlessBothProvidersAllModesWithToolAndEOF/.*/<模式号>`，使用 `go test -count=1 -covermode=atomic`，覆盖 protocol、provider、两家适配器、runtime 及 headless。分别核对 `protocol/payload.go` 中的构造返回和严格解析语句、`protocol/event.go` 的文本分支及 `headless/projector.go` 的文本投影。下表只计正文对应的语句块，两家合计，样本含工具续轮及推理。

| 模式 | 标准构造成功 | `Event.Validate` 正文分支 | 宿主正文投影 | `DecodeAssistantTextDelta` 进入严格解码 | 每条解码 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 单次文本（1） | 2 | 6 | 2 | 8 | 4 |
| 单次 JSON（2） | 2 | 6 | 2 | 8 | 4 |
| 流式 JSON（3） | 2 | 8 | 2 | 10 | 5 |

单次与流式相差一次控制项校验。TUI 真实控制项路径从源码推算为五次，仍待计数。`TestModelSubmitsAndProjectsOrderedDeltas` 直接注入 `RuntimeEventMsg`，不能用来证明该值。以上只确认重复工作，未测分配和耗时，覆盖率探针不用于性能计时。

## Goals / Non-Goals

**目标**

- 从构造开始计费，标准构造且内容未变的合法正文完整严格解码上限为一次。优先复用构造时已有的合法强类型值。所有下游仍从原入口读值，各层保留自己增加的校验。独立构造或字节不匹配时走当前严格路径。
- 阻断生产者、语义事件、控制项与取出值之间的可写别名。把新增复制和对象滞留纳入成本，分别判断短增量、较大分包与背压。
- 以每条实际投递增量及整段回复衡量效果，包括请求、转录、完成与失败的可观察顺序。

**范围外**

- 不替换全部 `Event`、引入事件总线、代码生成或并行协议。无内部 JSON reader、格式版本、批处理、池化、全局缓存、新 goroutine 或新缓冲。
- 不改 SSE/WebSocket、Provider-native 归并、历史读取、工具与推理协议、TUI 状态分工、输出字段和 Session 结构。`assistant_reasoning` 的解码成本只作对照，不在本项优化。

## Decisions

### 1. 区分载荷解析与边界校验

Apply 在实际修改前先记录 Git 提交、Go 版本、GOOS/GOARCH、CPU、GOMAXPROCS、GC 设置及驱动版本。沿两家 reducer 和三种消费者取代表样本，同一路径固定身份、历史、提交、有效正文和外部编码。使用可复现的本地输入，禁止网络时延或模型随机分包影响比较。

- **分包**　固定同一段 16 KiB 的有效 UTF-8 正文，包含中文、换行、引号和反斜线。按字符边界分成 1、64、1024 个非空增量。每种分包的前后字节逐条一致，另取一个短答与一次长流背压取消。先用不含推理的普通成功流隔离文本，再用少量混合事件验证控制语义。非法 Unicode 在错误组独立检查。
- **计数**　并发交接用 `-covermode=atomic`，按本次源码定位文本专用语句块，分别计标准构造、`DecodeAssistantTextDelta` 入口、实际进入 [UnmarshalRecord](../../../../internal/codec/shape.go) 的路径、各层信封校验和宿主取值。构造器、误命中后严格读取和控制构造都纳入。以真实接受的正文数为分母，空 wire 增量被 reducer 忽略，不能抵减。拒绝、过期和取消另表。记录原始复制字节与外部编解码，禁止用所有事件的通用解码器计数推算正文。
- **计时**　按同一驱动预热 Sonic，去掉探针和输入生成，用 `go test -run '^$' -bench '<本次基准>' -benchmem -benchtime=1s` 比较构造到宿主取值。主比较交替五对，报告 ns/op、B/op、allocs/op 中位数与范围、每增量成本和整段耗时。两家 reducer 分开复核，进入共享协议后对同一正文驱动分别跑 TUI、流式 JSON 和单次输出，不为相同调用图重复全部模式组合。用本地应用链核对真实输出与队列，计取消到生产者关闭和宿主退出。不能靠少发正文取得收益。
- **存活成本**　用现有屏障暂停消费者，让队列达到已知占用，再释放并确认清理。对照较大转义正文、混合推理及非文本，测峰值、排空后存活、额外副本和结构体变大对其他 kind 的影响。将整份切片背后实际保留的内存与仅记录 len 的估算分开。

**采纳条件**　保留三份可比较的测量结果。原始基线、仅修复控制项隔离、隔离并复用正文分别计量，阶段间使用相同驱动，不在生产代码并存三个实现。对外比较必须以原始基线为准。正常正文的真实严格解析最多一次，各层信封检查和投递数不减少。密集短增量的三条共享宿主路径分别要求 B/op 和 allocs/op 中位数下降且至少四对同向。分开说明身份重绑、交接复制和正文匹配的成本。若只在局部微基准有收益、真实链路无法分辨差异，或大块及取消对照明显回退，则不采纳加速部分。计时不进入 CI。

### 2. 把可复用依据限定在标准正文构造器

[当前正文](../../../../internal/protocol/payload.go)只有一个 `Text string` 字段。两个 reducer 在空文本时均不发布语义事件，非空时都调用 `NewAssistantTextDelta`。原方案在构造时将同一个值编码再严格解码一次，既增加工作，也可能把原来发生在语义校验时的错误提前到归并阶段。修订后使用以下唯一的信任来源。

1. 保持现有非空检查与 `newEventWithPayload` 的编码顺序。仅当 `NewAssistantTextDelta` 的输入是合法 UTF-8 且同一强类型值已由[固定编码器](../../../../internal/codec/json.go)成功编码，才随 [Event](../../../../internal/protocol/event.go) 附带私有不可变结果。它只含独立拥有的编码字符串和对应的 `AssistantTextDeltaPayload`。不能在通用构造器、独立原始输入或 getter 里填充。非法 UTF-8 不授予复用资格，保留原构造错误及后续严格检查顺序。
2. 保留 `Payload` 作为当前载荷依据。`DecodeAssistantTextDelta` 先验 kind，再比较当前字节与私有编码的全部内容。相同才按值返回强类型正文。只改 Runtime 身份不使正文失效，但身份本身仍需重验。更换 kind、同长原地修改、换 backing array 都按当前种类和字节判断。不得以地址、长度、摘要或“曾经合法”放行。
3. 无结果或编码不相同时，仍由原 `codec.UnmarshalRecord` 和非空检查决定。合法替换读取新文本，非法替换返回原错误，即使语义文本相同也不能放过未知字段和重复键。不回写或延迟填充。独立构造和已变更的原始值不承诺一次解码。直接 decoder 不额外要求 Runtime 身份。
4. 私有值用一个可空私有指针随事件拷贝。不能与可写字节共享存储，不得用 `unsafe` 转换。强类型字符串需避免截取并长期保留上游大缓冲。私有值不参与公开字段、编码、诊断、错误、序列化判空、非文本解码或授权。若改变载荷结构或编码规则会影响正文等价性，必须重新核对这一限定条件。

**独立判据**　用同一原始字节另建无私有字段的事件，强制执行严格路径。两者的正文及合法性必须一致，覆盖控制字符、HTML 转义字符、非 BMP 字符、组合字符、换行和纯空白。原地改写成新正文后再次交接，前一个已接纳值不变。额外用不同转义拼法、重复键、未知字段和非法 Unicode 检查不匹配路径。验证私有状态前后对外编码不变，不能以同一优化入口自证。

不改成“只有私有正文且 `Payload` 为空”的第二种载荷，不替换所有事件的公共表示，也不按文本内容建立跨事件缓存。比较字节仍是线性操作，若整条链没有净收益则保留原始严格读取。

### 3. 明确可写字节的所有权

- `NewSemanticStreamEvent` 接纳时以及 `Semantic()` 取出时继续独立复制载荷。实现复核发现交接时只复制字节会使替换前的大正文随队列继续存活，因此将原 `cloneProtocolEvent` 的复制职责收回到 `protocol.Event.Clone`，与控制项共用。当前种类或字节不再匹配时，副本解除对旧结果的引用。可以共享私有不可变结果，不能把其编码副本直接暴露为可写切片。手工组装的事件仍按当前载荷严格验证。
- `NewCorrelatedTurnItem` 通过既有合法性校验后，在返回前独立复制正文载荷。`TurnEvent()` 每次成功读取正文再返回独立字节。隔离同时覆盖没有私有结果的合法文本，不依赖加速是否启用。非文本项和 `ContextEvent` 的语义不变。对其他控制项调用 `TurnEvent` 返回空值和 false，不暴露内部切片。`dispatchOutputs` 为判断回合先取一次，TUI 再取一次，流式 headless 直接从 AgentLoop 取。将两条路径的新增复制分别计量，不新增公开借用接口。
- 交接前调用方保证不并发修改传入值。交接完成后原输入、先前取得的可写字节均不得影响接纳者。普通 Go 结构体浅拷贝本身仍可能共享切片，改变副本后所有指向同一底层数组的调用者都须按当前字节读取。测试按顺序制造改写，race 只用于交接后的独立读写。
- 只在现有构造、严格解码和控制项边界落地。Provider、Runtime、TUI、headless 若无必要不改生产代码，不能新增旁路 getter 让宿主直接读取内部结果。

### 4. 保留新增事实的校验和清理所有权

| 责任方 | 复用正文后仍要成立的条件 |
| --- | --- |
| Protocol 与 Provider | 时间戳非零、保留 ItemID/CallID 为空、无无关 CompactionID。普通文本身份可全空或全部合法，拒绝残缺组合。推理进入 Provider 流时必须无身份且样本序号为零。禁止把推理约束错误套到普通文本 |
| Runtime 与 AgentLoop | Runtime 重绑定 session/thread/turn。控制项继续校验有效 request ID 及完整回合身份。[发布端](../../../../internal/runtime/compaction_loop.go) 和[消费端](../../../../internal/runtime/agent_loop_worker.go) 保留一致的 `IsTransientPresentation`，不逐条重新规划或刷新已提交缓存。未知 kind 失败 |
| 推理 | [BindReasoningSample](../../../../internal/protocol/reasoning.go) 绑定样本并重新编码，[Runtime](../../../../internal/runtime/reasoning.go) 维护块、来源、offset 和顺序。保留增量 16 KiB、预览 64 KiB、载荷 512 KiB 限制及隐藏规则。这些并非普通正文的新限制 |
| 取消及结算 | [Provider](../../../../internal/provider/sample_stream.go) 允许 16 项非终态进度，内部事件通道另留 1 个仅供终态的槽位。[AgentLoop](../../../../internal/runtime/agent_loop.go) 输出 16 项，ChatSession 交互及单次通道均无缓冲。不能扩大展示容量或取消终态保留。首错取消、排空至自然结束，未选中的 prepared sample 仍要丢弃。流终态与回合终态分开，已接纳写入等待实际结果 |
| 宿主 | TUI 保留 request 与会话范围、单订阅和过期消息处理。headless 保留活跃回合检查、流式关联、`assistant.text.delta`、转义和行边界、文本模式的成功输出门槛。断管仍取消、释放 lease，不能用私有正文替代已提交转录 |

**确定性取消对照**　沿用[背压用例](../../../../internal/provider/reasoning_test.go)中“填满非终态额度、继续发布受阻、定向取消、恢复读取”的同步顺序，覆盖普通正文与推理混合。停读期间生产者应能清理传输、发送唯一终态、释放 active 并关闭通道。恢复读取后核对已发布顺序、唯一终态及自然结束。取消观察后 Runtime 不再转交普通正文或推理 Delta，按当前 scope 保留合法 Started/Completed。宿主断开时验收退出、lease 释放与重开，不要求已断开输出再写一条终态。

## Risks / Trade-offs

- **旧值掩盖错误** → 对已命中结果执行同长替换、原地改写、清空、换 kind 以及合法正文加未知字段。用独立构造事件对照同一严格规则。载荷用例保留合法时间和身份，避免提前因信封失败。另测正文不动而仅损坏信封或请求归属。
- **新增指针和复制抵消收益** → 计入不可变字节、解码字符串、控制项双向复制及大块滞留。测队列清空后的持有情况，避免缓存到会话、循环或宿主模型上。不得为了测得收益放松隔离。
- **只测局部而漏掉宿主开销** → 在 [TUI](../../../../internal/tui/model_test.go) 的 `TestOrderedTurnScopeAndSingleSubscription` 中交付真实关联正文和过期正文，原来的消息直投用例仅验证拼接。沿 [Runtime](../../../../internal/runtime/runtime_test.go)、[流式固定字节](../../../../internal/headless/stream_event_test.go)、[单次非法输入](../../../../internal/headless/runner_test.go)及[双协议应用链](../../../../internal/app/headless_e2e_test.go)对照。固定 fixture 保持逐字节比较。真实运行的 request、turn 等动态标识校验关联，不能要求两次新生成的随机标识字面相等。
- **错误归因** → 若 G12 已落地，以其完成后的相同实现再测 G17 前后。固定原生窗口和实际提交数，端到端的合并变化不能全部归给事件复用。

## Migration Plan

先固定原始基线，隔离控制项的可写字节并验证，再评估正文复用。没有磁盘迁移或版本切换。若优化不值得保留，先修订提案、规格和任务，再撤回私有结果及匹配分支。隔离缺口仍独立评估，未达标的增量不同步、不归档。依照[阶段约定](../../../../docs/roadmap/architecture-governance.md#第六阶段历史与事件成本)交接联合回归，避免两个 change 互相等待。
