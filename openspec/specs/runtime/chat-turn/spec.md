# runtime/chat-turn Specification

## Purpose

定义共享 Runtime 执行一次文本 turn 时的生命周期和终态语义，使 TUI 等宿主只消费稳定 RuntimeEvent，并能可靠区分成功、失败、取消和流意外关闭。

## Requirements

### Requirement: Turn lifecycle requires an explicit provider terminal

Runtime SHALL 在用户 turn 的首次 Provider 请求前产生一次 `turn_started`。对该 turn 的每个 Provider sample，Runtime MUST 创建独立派生 context，逐项验证事件，记录唯一 terminal，并持续消费直到生产者关闭 channel；channel 关闭且此前恰好收到一个合法 completed terminal时，该 sample 才成功。provider channel 关闭本身 MUST NOT 被解释为 sample 或 turn 成功。

成功 sample 含 ready calls 时，Runtime SHALL 在工具处理和原生 outputs durable 后开始下一 sample；成功 sample 不含 calls 时才可进入回合完成边界。仅在尚未规划 Stop 前可按本规格接纳一次有界异步续轮。进入最终检查且存在同步 Stop 时还 MUST 在 sample 已保存、全部同步 Stop 检查通过并且最终决定及 turn_completed 同批成功 Sync 后，才产生一次 `turn_completed`。任一 sample 的零值/非法事件、terminal 前关闭、多个 terminal或terminal 后事件 MUST 作为 stream protocol failure，并由同一 owner 取消、排空、等待生产者清理后收口。一个 turn 无论包含多少 samples 都只能产生一个成功或失败终态。

#### Scenario: Complete a successful turn
- **WHEN** 首个 sample 产生文本和唯一合法 completed terminal且不含 tool calls，未接纳异步续轮，并且无同步 Stop 或同步 Stop 全部通过
- **THEN** Runtime 输出一次 `turn_started`、中间文本和一次 `turn_completed`

#### Scenario: Fail when stream closes before terminal
- **WHEN** 任一 Provider channel 在 completed、failed 或 cancelled 之前关闭
- **THEN** Runtime 输出一次 `turn_failed`并返回 `stream_protocol_error`

#### Scenario: Propagate provider failure
- **WHEN** 任一sample产生唯一合法failed terminal并完成清理
- **THEN** Runtime输出一次 `turn_failed`并且不输出 `turn_completed`

#### Scenario: Drain after an invalid stream event
- **WHEN** 任一 sample 发布非法事件、重复 terminal或terminal 后事件
- **THEN** Runtime 立即取消并排空该 sample至 channel关闭，随后只输出一次 `turn_failed`

#### Scenario: Complete a tool turn
- **WHEN** 首个 sample 请求 Read，结果提交后第二个 sample 返回最终文本且不含 calls，没有可交付的异步反馈
- **THEN** Runtime 在两个 Provider channel均完成清理后只发布一个 `turn_completed`

#### Scenario: Keep a checked sample active
- **WHEN** 无 calls sample 与 Stop plan 已保存，但检查尚未通过
- **THEN** sample 已 committed，turn 仍 active，不发布 completed 或接收并发回合

### Requirement: Assistant text uses a typed semantic payload

RuntimeEvent SHALL 为 assistant 文本增量定义稳定的强类型 payload，至少包含本次追加的文本。宿主 MUST NOT 解析 OpenAI Responses event 或 provider-native item 才能显示文本。

#### Scenario: Project provider text delta

- **WHEN** provider 产生 assistant 文本增量 `hello`
- **THEN** Runtime 输出 `assistant_text_delta`，其 typed payload 的 text 为 `hello`
- **THEN** payload 不包含 OpenAI wire event 对象

#### Scenario: Reject invalid semantic payload construction

- **WHEN** Runtime 尝试构造缺少必需文本字段的 assistant 文本增量
- **THEN** 系统返回明确错误而不是产生不可消费的 RuntimeEvent

### Requirement: Cancellation has a single observable outcome

Runtime SHALL 将调用 context 的取消传播到每次 Provider stream 的派生 context，并等待该 stream 的输出 channel 关闭。用户取消、消费端协议错误或其他需要提前停止消费的失败 MUST 先请求取消，再由同一消费 owner 同步排空 channel 直到 Provider 清理路径退出；Runtime MUST NOT 通过停止读取遗留阻塞的生产 goroutine。

用户取消 SHALL 按既有终态选择和提交线性化得到一个结果，MUST NOT 同时产生 completed 和 failed。没有选中合法 completed 进入 sample 提交时，取消按可识别的 context.Canceled 或稳定错误码失败；除下文异步续轮须等 writer 接纳整个批次外，sample 进入提交路径后 SHALL 屏蔽该操作取消并等待真实提交结果，不能以 Sync 返回前收到取消为由回滚或伪造未保存。无同步 Stop 路径最终 sample 与 completed 同批提交成功时只有成功终态。有 Stop 时 sample+plan 成功仅保存 sample，取消仍可阻止检查或续轮并使 turn 失败，不能否认该 sample 已保存。工具 sample 提交后取消后续操作可以失败，但不能否认该 sample 已保存。提交结果不确定时沿既有 poisoned/cleanup 契约处理，不承诺恢复时无记录。取消与 Provider terminal 竞态仍根据唯一 terminal、调用 context 和首个消费错误选择结果，不产生两个 terminal。推理取消后仍校验并交付当前 scope 的 Started/Completed 边界以闭合宿主状态，只抑制后续 Delta；若随后 completed 被选中并提交成功，宿主不能因之前抑制增量遗留活动块，取消提示仍具有 UI 优先级。

#### Scenario: Cancel an active turn

- **WHEN** 用户在 provider stream 活跃时取消 turn context
- **THEN** Runtime 停止继续转发新的文本增量，取消派生 stream context并排空 channel
- **THEN** Runtime 在 Provider 清理完成后产生一次可识别的取消结果

#### Scenario: Cancel races with provider completion

- **WHEN** context 取消与 provider completed 几乎同时发生
- **THEN** Runtime 消费到 channel 关闭并只发布一个最终终态
- **THEN** 不会同时发布 `turn_completed` 和 `turn_failed`

#### Scenario: Protocol failure cancels the producer

- **WHEN** Runtime 在消费中发现非法事件且 Provider 正等待继续发送
- **THEN** Runtime 取消派生 context以解除生产者发送或 transport 阻塞，并继续读取直到 channel 关闭
- **THEN** RunTurn 返回前生产 goroutine 已退出，下一 turn 不会收到残留事件

#### Scenario: Cancellation arrives after commit admission
- **WHEN** 已选中合法 completed 且 writer 已接纳该 sample 提交，用户在 Sync 返回前取消，随后提交成功
- **THEN** 当前 sample 的推理与正文为已保存；无同步 Stop 的最终 sample 只发布成功，已接纳异步续轮的候选、有同步 Stop 的候选及工具 sample 后续取消不得倒退其保存状态，回合仍按后续完成门禁决定

#### Scenario: Persistence cannot be confirmed
- **WHEN** sample 提交已接收但写入/Sync 结果不能确定
- **THEN** 当前 sample 解析为 uncertain，保留原 owner 与 poison 规则，UI 不声称 journal 无此项，恢复由实际批次验证决定

Stop passed/failed terminal batch 的接收 SHALL 决定唯一终态，接收后迟到取消不能撤回确定提交。continued 决定接收后形成必须完成的本地反馈交付义务；取消阻止摘要/下一请求，确定未写入的用户 claim 返还，反馈按冻结字节单独完成本地交付再关闭 turn。复合交付已被接收且 Sync 成功时，反馈及真实输入均保存、真实输入不返还；Sync 不确定 poison 且禁止重提。不得撤回或重复决定/terminal。Hook 清理未完成时取消不得提前报告 idle 或释放资源。

#### Scenario: Cancel between sample durability and check admission
- **WHEN** 最终候选 sample 已 Sync，而 Stop started 尚未接收便取消
- **THEN** sample 保留，零检查进程，turn 以唯一取消终态结束

#### Scenario: Cancel an admitted passing decision
- **WHEN** passed/completed batch 已接收且最终 Sync 成功，期间发生取消
- **THEN** 只有成功 terminal，不回滚答复或重复结束回合

### Requirement: Only one active turn mutates a conversation

同一个会话级 Runtime SHALL 在任意时刻最多允许一个活动 turn 修改 provider 原生历史。并发提交 MUST 由唯一控制 owner 排队或拒绝，不能并行写入同一 conversation history。

#### Scenario: Submit while a turn is active

- **WHEN** 一个 turn 尚未结束时再次提交输入
- **THEN** 第二次提交不会启动并发 provider stream
- **THEN** 已运行 turn 的原生历史顺序保持不变

### Requirement: Runtime events carry stable Session identity

Session-bound Runtime SHALL 在接受 turn 前获得有效的 `session_id` 与 `thread_id`，并为每次新 turn 分配新的 `turn_id`；同一 turn 消费的自动输入共享该标识，但每条输入保持独立 InputID。该 turn 产生的 `turn_started`、assistant 语义事件、临时 Patch 草稿和唯一终态事件 MUST 携带相同的 session/thread/turn 标识；Provider 产生的语义 payload 不得自行决定或覆盖这些标识。进程内 RuntimeEvent SHALL 使用唯一当前强类型 kind/payload，不携带 format version，也不提供 JSON decoder；headless adapter 仅将外部协议声明的内容单向投影为 JSONL v1。Runtime MUST NOT 接受包含未收口 interrupted-tail turn 的恢复计划；应用必须先 durable 记录对应失败边界。

#### Scenario: Decorate a successful turn
- **WHEN** Runtime 在一个 root thread 中执行成功文本 turn
- **THEN** 从 `turn_started` 到 `turn_completed` 的全部事件携带相同 session/thread/turn ID
- **THEN** 下一 turn 保留 session/thread ID 并获得不同的 turn ID

#### Scenario: Decorate a failed turn
- **WHEN** Provider 请求失败、取消、timeout 或协议错误结束 turn
- **THEN** `turn_failed` 与此前事件携带相同 session/thread/turn ID

#### Scenario: Reject an unresolved resumed turn
- **WHEN** 应用尝试用仍包含 interrupted-tail 活动 turn 的恢复计划构造或调用 Runtime
- **THEN** Runtime 在启动 Provider 或分配新 turn ID 前拒绝该状态

#### Scenario: Project an external version at the adapter
- **WHEN** JSON 模式的 headless adapter 接收已验证且需要映射到外部协议的当前进程内 RuntimeEvent
- **THEN** adapter 生成带 `version: 1` 的外部 JSONL 对象，而内部 event 保持无版本强类型值

用户输入 committed 事件 SHALL 携带已保存正文、InputID 和实际 turn identity；仅在对应输入 Sync/finalize 后发布，不能由队列 admission 推断。

### Requirement: Durable facts precede Provider side effects and completion

Runtime SHALL 在首次普通 Provider 请求前依次保存含当前激活实例 `activation_id` 的 `turn_started`、完成适用的自动压缩与 SessionStart 检查、纯内存预检最终候选输入、durable 提交 initial 用户输入 batch 并 finalize。初始批次交付 async_hook_context 或应用 SessionStart 上下文时，适用的原生异步增量及 applied 关闭必须与真实输入事实同批提交。必要步骤失败时不得建立普通采样流。每个获准提交的 completed sample 的 `provider_native_commit`、`sample_usage` 和全部 ready-call facts MUST在同一batch append/Sync后finalize，随后才允许候选准备或executor I/O。

Runtime SHALL按call index与调度屏障完成policy及所需approval。Patch候选只能在ready durable且前序批次结果durable后读取目标；ask decision只有在匹配`tool_approval_decided(allow*)`成功Sync后才可进入执行准入，deny decision必须与denied result同batch durable且零executor I/O。Runtime SHALL按调度批次逐一durable`tool_execution_started`：连续`parallel_read`批次的全部准入完成后最多启动8个workers，每个`exclusive` Patch在前序批次完成后准备候选、请求approval并独占执行。worker/executor只返回固定call slot的typed result，不得写Session或Provider history；协调owner按call index durable result facts。全部results durable后，匹配的Provider-native tool outputs MUST在下一Provider sample前append/Sync并finalize。无 calls sample 若接纳异步续轮，MUST 原子提交 native sample、sample usage 和 async_hook_context 后 finalize，不生成 Stop 计划或终态。其余无同步 Stop 的最终无 calls sample 的 native commit、sample usage 和 turn_completed SHALL 同批 durable；有同步 Stop 或来源不可判定时 SHALL 先同批保存 native sample、usage、Stop plan；通过/失败时决定与 terminal 同批，合法阻断时 finished 与 continued 决定同批冻结反馈义务，再经独立一/三记录 batch 原子交付 native feedback 及适用的真实用户输入；携带聚合usage的`turn_completed` RuntimeEvent只有在finalizer成功后才能发布。

Provider/工具/approval失败、取消、协议错误或append/Sync失败 MUST通过合法result/output配对与唯一`turn_failed`收口。任何durability状态不确定的Session MUST poisoned并拒绝新turn或新副作用，直到重新加载验证。若后续started admission失败，更早已经accepted的invocation仍由Runtime拥有并恰好执行一次；未accepted的invocation不得执行。approval等待、worker和executor均由同一turn owner持有明确取消与最终完成路径。

上述 Patch 的 exclusive、approval、started/result/output 顺序 SHALL 同样适用于 Write。Write 的发布成功后取消不能覆盖已经确定的文件结果：成功 Sync/cleanup 的 Write result 保持 success，turn 仍可独立取消。Read 观察只能在整组原生 outputs 成功 durable/finalize 后生效。文件结果不确定导致 Runtime poisoned 时，禁止后续工具执行/Provider 请求；若 journal 仍健康，owner SHALL 继续保存已取得结果及配对 output 并收口失败，journal 自身不健康则留待本地恢复补偿。

#### Scenario: Persist before starting a Provider request
- **WHEN** Session无法durable append`turn_started`
- **THEN** Runtime返回Session错误且Provider、候选准备和任一executor均不被调用

#### Scenario: Complete a durably committed sample
- **WHEN** 最终sample不含calls、没有同步 Stop 且其 native commit、usage 和 completion 成功 Sync
- **THEN** Conversation finalize该sample，随后Runtime发布一次带聚合usage的完成事件

#### Scenario: Fail while persisting a completed sample
- **WHEN** sample已完整归并但ready batch append或Sync失败
- **THEN** Runtime不finalize sample、不准备patch候选、不调用任何tool executor并将当前进程Session poisoned

#### Scenario: Cancel before Provider commit
- **WHEN** 首个sample在成功terminal前取消
- **THEN** Runtime不写入 sample native commit 或 sample usage，已经 durable 的用户输入保持不变，并以唯一失败边界收口

#### Scenario: Persist a call before Read
- **WHEN** Provider完成包含合法Read call的sample
- **THEN** native commit、usage、ready与execution-start依次durable后，Read才可接收调用

#### Scenario: Persist approval before Patch
- **WHEN** Provider完成包含合法Patch call的sample且用户批准
- **THEN** native commit、usage、ready、allow decision与execution-start依次durable后，Patch executor才可接收调用

#### Scenario: Persist all admissions before parallel I/O
- **WHEN** Provider完成含Glob、Grep、Read的合法连续只读批次
- **THEN** native commit、usage和全部ready facts先在一个batch成功Sync
- **THEN** started facts再按call index逐个成功Sync，之后workers才可并行接收调用

#### Scenario: Enforce an exclusive patch barrier
- **WHEN** 一个已批准Patch位于两个只读批次之间
- **THEN** Runtime等待前序workers完成再准入并执行Patch，Patch结果durable后才准入后序批次

#### Scenario: Persist results in model order
- **WHEN** 多个workers以与call index不同的顺序完成
- **THEN** Runtime按call index写入results并构造outputs，Session writer只由协调owner调用

#### Scenario: Continue only after durable outputs
- **WHEN** tool results已生成但tool-output native commit尚未Sync
- **THEN** Runtime不得建立下一Provider stream

#### Scenario: Retain ownership after partial admission failure
- **WHEN** 一个早期started已accepted而后续started append返回失败
- **THEN** Runtime恰好执行早期invocation、禁止后续未accepted invocation并等待所有已启动工作结束
- **THEN** Session进入失败或poisoned状态且不发起下一Provider sample

#### Scenario: Separate committed Write from turn cancellation
- **WHEN** Write 发布并完成 Sync 后 turn 被取消
- **THEN** 文件 result 保存 success，后续未执行调用按取消收口，turn 只有一个取消终态

#### Scenario: Stop after an uncertain Write
- **WHEN** Write 发布或清理的结果无法确认
- **THEN** Runtime poisoned，等待所拥有清理完成，不执行后续 sibling 或发起下一 sample

中途输入 SHALL 只在整组工具 outputs 成功 Sync/finalize 后，或 Stop continued 决定闭合后的受控交付安全点提交。writer admission 前取消不得写入；接收后必须返回确定提交结果，成功则 finalize 一次，即使取消也不得返还，无法确认则 poison 并禁止后续副作用。

#### Scenario: Cancel around user input durability
- **WHEN** 取消分别发生在 writer 接收前、接收后 Sync 成功或结果不确定
- **THEN** 输入分别确定返还、保留为 committed 或标记 uncertain；每条只有一种结果，后两者不得自动重试

同步 Stop 检查 SHALL 在 sample/plan Sync/finalize、预检、全部信任及对应 started Sync 后执行。模型续轮 SHALL 在 continued 决定、候选预检与独立 native 交付全部确定后开始；交付有真实追加输入时两种 native entries 必须同批保存并 finalize，随后经过普通采样守卫；不得将冻结反馈放入当前输入旁路、从展示反建请求或先发布 turn_completed。Stop 决定/反馈失败不得重新调用已运行脚本。

#### Scenario: Persist feedback before sampling
- **WHEN** Stop continued 决定已保存，而最终 native 交付 batch 尚未 Sync
- **THEN** 下一 Provider 请求次数不增加；只有确定 Sync/finalize 后才进入采样准备

### Requirement: Host submission carries an explicit operation context

所有直接执行单个 turn 或等待异步清理的操作 SHALL 接收显式 `context`，并将其取消传播到当前 turn。nil context MUST 返回稳定英文错误，不得替换为 background context；context 不得保存到长期 Runtime、Session facade、输入队列或 UI 状态结构中。

长期输入控制器 SHALL 由显式生命周期 context 拥有，使用该 context 或其子 context 驱动每个已开始 turn 和最终清理。命令提交的 context 只控制 admission 等待：在 owner 接受前取消 MUST 无副作用；一旦命令被接受，调用方 context 的后续取消不得隐式撤回已排队或已开始的输入，宿主必须使用定向 interrupt 或 shutdown。owner MUST NOT 将命令调用方 context 保存进 follow-up queue。

#### Scenario: Reject a nil submission context

- **WHEN** headless、TUI adapter 或其他宿主使用 nil context 直接提交 turn
- **THEN** Session 在创建 goroutine、写入 `turn_started` 或发起 Provider 请求前返回明确错误

#### Scenario: Cancel through the submitted context

- **WHEN** 宿主取消已接受的直接单 turn 提交 context
- **THEN** 相同取消信号到达 Provider stream，Runtime durable 收口唯一失败终态并完成清理
- **THEN** Session 不遗留活动 goroutine 或可继续发送事件的 channel owner

#### Scenario: Cancel a long-lived command before admission

- **WHEN** 长期控制器的命令提交 context 在 owner 接受前取消
- **THEN** 命令无副作用失败，且 context 不进入 follow-up queue

#### Scenario: Caller cancellation does not retract accepted input

- **WHEN** 长期控制器已接受输入后，提交调用方取消其 admission context
- **THEN** owner 继续拥有该输入，调用方取消不等价于 interrupt
- **THEN** 后续 turn 使用控制器生命周期的子 context，而不是保存的调用方 context

#### Scenario: Application shutdown retains cleanup ownership

- **WHEN** 优雅 shutdown 的等待期限到达而 Provider stream 仍阻塞
- **THEN** 唯一资源 owner 强制关闭 transport 以解除阻塞，并继续等待既有清理完成信号
- **THEN** 超时返回不会使 writer、lease、stream 或 goroutine 失去 cleanup owner

### Requirement: Prepared completion is valid before durable persistence

Runtime SHALL 在写入 `provider_native_commit` 和 `turn_completed` 前验证 completed terminal 携带尚未 finalize、结构完整且可独立复制的 prepared sample。零值、已 finalize、family/wire/revision/payload 非法或复制失败的 sample MUST 作为 stream protocol failure 收口，且不得写入 native commit 或成功终态。

#### Scenario: Reject a zero-value prepared sample

- **WHEN** Provider 产生 completed terminal 但 prepared sample 为零值或无法返回有效 envelope
- **THEN** Runtime durable 记录 `turn_failed`，不记录 `provider_native_commit` 或 `turn_completed`
- **THEN** Conversation history 不执行 finalizer

#### Scenario: Revalidate before durable append

- **WHEN** Provider 提供的 prepared sample 在创建后不满足公共 native envelope 不变量
- **THEN** Runtime 在 Session append 前拒绝该 sample
- **THEN** journal 中不存在代表该 sample 成功的事实

### Requirement: Turn completion exposes typed aggregated usage

成功 `turn_completed` RuntimeEvent SHALL 携带强类型 normalized turn usage；payload 必须遵守统一指标状态和聚合规则，不得包含 Provider wire、raw usage、价格或上下文占用。单 sample turn的payload MUST等于该sample usage；多 sample Tool Loop MUST按durable sample顺序聚合所有usage。

失败或取消终态 MUST NOT 携带伪造的成功 turn usage。已经 durable 保存的 sample usage 即使发生在后续工具或 Provider 失败之前，也不得删除或改写；当前 `turn_failed` 仍不暴露部分 usage。

#### Scenario: Publish current text turn usage
- **WHEN** 单sample文本turn durable完成
- **THEN** `turn_completed` payload与该sample usage完全相同

#### Scenario: Do not publish usage before durability
- **WHEN** 最终完成batch尚未成功Sync
- **THEN** Runtime不发布 `turn_completed`或任何成功聚合usage

#### Scenario: Keep failed terminal shape unchanged
- **WHEN** turn在已有中间sample后失败或取消
- **THEN** Runtime只发布既有强类型 `turn_failed`，同时Session保留已提交sample usage

#### Scenario: Publish aggregated tool-turn usage
- **WHEN** 一个成功Read turn包含三个durable samples
- **THEN** `turn_completed` payload等于按顺序聚合三个sample usage的结果

### Requirement: Runtime revalidates complete prepared sample facts

Runtime SHALL 在构造 Session drafts 前同时复制并重新验证 prepared sample 的 native envelope 与 normalized usage。任何一部分为零值、缺失、已 finalized、复制失败或违反语义不变量时，Runtime MUST 以 stream protocol failure 收口，并不得 append native commit、sample usage 或成功终态。

#### Scenario: Reject invalid normalized usage before append

- **WHEN** completed terminal 的 prepared sample 含非法 metric state 或计数关系
- **THEN** Runtime durable 记录失败边界且不执行 Provider finalizer
- **THEN** journal 中不存在该 sample 的成功记录

### Requirement: Runtime plans context before Provider side effects

Runtime SHALL 在 `turn_started` 已 durable、每次 Provider stream之前，使用同一不可变项目指令与Tool Catalog snapshots、当前已提交Conversation history以及本轮输入状态生成上下文计划。首轮和中途用户输入均先以候选历史预检，通过后独立提交；实际 sample 只从已提交的 Provider-native 用户输入、tool outputs、合法独立的 hook_feedback、session_start_context 与 async_hook_context 继续，不得把result、RuntimeEvent或SemanticHistoryView伪造成新的共享user文本。

规划失败或预算明确 `over_limit` 时，Runtime MUST durable收口当前turn且不得建立该Provider stream。Tool Catalog segment必须参与stable-prefix fingerprint和估算，但catalog、workspace绝对路径、invocation identity、ledger和结果正文不得新增RuntimeEvent或独立prompt文本。

#### Scenario: Stop a confirmed over-limit turn before networking
- **WHEN** tool outputs加入history后下一sample规划明确over-limit
- **THEN** Runtime不发起网络请求并以 `context_limit_exceeded` durable收口turn

#### Scenario: Continue when no window is configured
- **WHEN** 任一sample计划的预算状态为 `not_enforced`
- **THEN** Runtime使用相同snapshots和原生history启动Provider stream

#### Scenario: Continue with an indeterminate estimate
- **WHEN** 已配置窗口但计划因必需估算unknown而为 `indeterminate`
- **THEN** Runtime不把不确定性转换为明确超限并继续既有生命周期

#### Scenario: Close a planning failure durably
- **WHEN** 已durable开始的turn在任一sample规划中失败
- **THEN** Runtime写入唯一失败边界且不建立该Provider stream

#### Scenario: Keep public event and journal vocabularies unchanged
- **WHEN** Tool Catalog规划成功或失败
- **THEN** Runtime不为ContextPlan本身新增RuntimeEvent或Session record，并且不持久化prompt正文

#### Scenario: Plan the first tool sample
- **WHEN** 一个新turn开始
- **THEN** 计划按固定顺序包含Provider profile、Tool Catalog、可选项目指令、历史和当前输入

#### Scenario: Plan after tool outputs
- **WHEN** Read outputs已durable并finalize到原生history
- **THEN** 下一sample从更新后的Provider history编译，且不把同一tool result再作为共享user输入附加

用户输入 SHALL 在 Sync 前经过纯内存候选上下文预算与请求编码大小预检；本地超限必须 discard 并返还本次输入，不改变已提交历史。初始预检失败收口 turn，中途预检失败可以继续未追加输入的原循环。提交后的网络失败保留输入；当前采样状态不携带额外用户正文。

Stop 反馈 SHALL 先作为有界冻结交付义务保存，再与已领取真实输入准备合并候选。需要自动摘要时 discard 预备对象，只摘要旧 committed 窗口，再重建相同最终反馈字节及真实 InputIDs/正文；最多一次。交付之后、目标 sample 首次请求之前不得重新摘要该反馈。真实输入导致本地超限则明确返还该 claim、重建反馈单独候选，不额外摘要。反馈单独仍不可请求时完成其本地交付并以预算错误结束，零下一普通请求，不生成第二个 Stop 决定。

#### Scenario: Enforce the window after a stop block
- **WHEN** 候选最多一次旧窗口摘要后，反馈单独的下一普通请求仍 over_limit
- **THEN** 保留 sample/反馈，零下一普通请求，以明确预算失败结束，不伪造检查通过

### Requirement: Approval requests are typed Runtime events and suspend the matching call

Runtime SHALL 在适用工具 Hook 的最终候选进入实际询问边界时按 extension/permission-request-hooks 先结算同步 PermissionRequest。只有仍需人工决定的交互式 ask 才产生强类型 `tool_approval_requested` RuntimeEvent。event必须携带稳定Session/thread/turn identity、request与invocation identity、capability、candidate fingerprint、能力对应的相对目标或 MCP 工具身份、封闭的有界presentation、reason和内核提供的decisions；Patch/Write overwrite使用完整diff，Write create使用完整新内容或全新增diff并列出父目录。除了必要的批准展示，不得另带完整base/final快照、Provider wire、workspace绝对路径、secret或可执行回调。

发布event后，Runtime SHALL保持当前turn活跃并等待关联response、interrupt、shutdown 或对应 MCP 资格失效，不建立下一Provider sample，也不启动待审调用或后续调用。event只是宿主投影，不得替代Session approval fact；同一request最多发布一个活动提示。response收口后Runtime可发布不含敏感正文的`tool_approval_resolved`事件，使宿主从overlay转回streaming状态。

presentation MUST 区分 Patch、Write create、Write overwrite、Exec 和 MCP，具有专属 typed constructor、strict decoder 和 validator；混合字段/错误操作与 capability 组合失败关闭。事件只消费已经冻结的展示，不触发文件读取。

仅受信且另获独立委托的用户级同步声明可批准本次 Patch 或 Write，限当前候选一次且不产生会话授权。Exec 如需执行 MUST 逐次取得人工批准。强制人审不可绕过。Hook 决定沿用同一 durable 审批门禁，不发布虚构的请求或等待通知。拒绝与原调用的 denied result 同批，原操作不启动。异步结果不得解决、重开或替换任何审批。

#### Scenario: Suspend on an approval request
- **WHEN** patch policy返回ask并完成候选准备，仍需人工决定
- **THEN** Runtime发布一个typed approval request且保持turn active
- **THEN** response到达前没有Patch execution started、下一sample或turn terminal

#### Scenario: Keep approval presentation Provider-neutral
- **WHEN** 相同typed patch分别来自Anthropic Edit和OpenAI apply_patch且需要人工决定
- **THEN** TUI消费相同RuntimeEvent payload而无需解析任一家native item

#### Scenario: Project a new file approval
- **WHEN** 两家 Provider 分别提出相同 Write create 候选且需要人工决定
- **THEN** 宿主收到等价的创建展示、目录清单和 identity，无需解析 Provider item

#### Scenario: Reject a mixed presentation
- **WHEN** approval payload 把 create 与 overwrite 字段混合或 capability 不匹配
- **THEN** 构造/解码失败，不能产生可批准请求

MCP 审批 SHALL 只对已完成输入验证与准入准备的候选发布，包含完整安全参数、声明来源、真实服务与工具、实际作用域和有序的本次选择。不得启动 PermissionRequest 或以服务可用性作为人审结果。关闭提示时须区分真实答复、自动失效与中断。

#### Scenario: Correlate one MCP prompt
- **WHEN** 已发布的 MCP 审批与服务失效同时收到用户答复
- **THEN** 只接纳一个终态并撤下原提示。若失效先到，以失效来源拒绝，若答复先到，保留真实决定并在发送前重验资格

### Requirement: Approval wait has one cancellation owner

活动approval wait SHALL由当前turn owner创建、取消和完成。定向interrupt、turn context取消或shutdown必须解除等待，并等待decision/result/output与Provider stream清理完成后才能释放turn；不得为每次等待创建无人管理的helper goroutine。response与取消竞态时，owner只接受一个终态：已接受allow则继续其durable路径，取消先被接受则不得启动executor。

#### Scenario: Race approval response with interrupt
- **WHEN** 合法allow response与匹配turn interrupt并发到达
- **THEN** owner依据唯一admission顺序得到一个确定结果
- **THEN** patch要么在allow和started均durable后恰好执行一次，要么零执行并以取消收口

#### Scenario: Shutdown while awaiting approval
- **WHEN** Runtime在approval wait中接受shutdown
- **THEN** wait被同一owner取消，旧request不能影响后续turn，shutdown仍等待durable terminal与全部清理完成

### Requirement: Runtime activates and invalidates complete Read observations explicitly

Runtime SHALL 只将实际 Read executor 返回、与 invocation/result 匹配的 complete observation 暂存于对应 call slot；只有该组 results 和原生 outputs 均成功 Sync/finalize 后，才允许供后续 sample/turn 的 Write 使用。当前 sample 内尚未回传的观察不得满足 Write 前置条件。

观察表 MUST 由单一 Runtime owner 持有，最多 1024 个规范路径，按完整 Read 的确定提交顺序淘汰；不得使用包级状态、I/O getter 或 worker 完成时间驱动顺序。失败/截断的新 Read、冲突及该路径 Patch/Write 的 accepted started SHALL 使相关旧观察失效，且不能在该 sample outputs 提交后重新激活被后续写入否定的 pending 观察。若实际 catalog 中已有命令执行，其 accepted started SHALL 使整个 workspace 的当前及 pending 观察失效。

Runtime 关闭、workspace/Provider 改变、resume 或 poisoned 状态 SHALL 清空观察。不得从历史恢复、成功 Write 或模型自报字段制造完整 Read 证据。观察仅影响未来工具执行前置条件，不修改已持久化的模型请求历史。

与尚未结算的后台命令重叠的 Read MUST NOT 生成未来覆盖授权。批次开始时冻结是否允许积累证据，即使实际读取之前或原生输出安装之前命令已结束也不补授。

#### Scenario: Do not promote before native durability
- **WHEN** Read result 已 durable 但 outputs Sync/finalizer 失败
- **THEN** 观察不生效且 Runtime 按既有失败/poisoned 契约收口

#### Scenario: Invalidate an earlier pending Read
- **WHEN** 一个 sample 先完整 Read(a)，再成功 Patch(a)，然后提交全部 outputs
- **THEN** 前一个 Read 证据不能在该次提交后重新生效

#### Scenario: Permit a later complete Read
- **WHEN** Patch(a) 之后在同一 sample 又有完整 Read(a)，且 outputs 提交成功
- **THEN** 只有后置 Read 对应的新观察可供下一 sample 使用

#### Scenario: Bound observation memory
- **WHEN** 按提交顺序读入第 1025 个不同文件的完整观察
- **THEN** 淘汰最早提交的路径；被淘汰路径下一次覆盖需要重新 Read

#### Scenario: Invalidate after an integrated command
- **WHEN** 已实际实现的命令调用取得执行准入
- **THEN** 所有旧及 pending Read 证据失效，不解析命令文本推断写入路径

#### Scenario: Do not reuse overlapping observations
- **WHEN** 后台命令运行期间完成完整 Read，结算后模型尝试覆盖同一路径
- **THEN** 旧读取不能授权覆盖。只有结算后新取得且按规则提交的完整 Read 才可采用

### Requirement: Command execution preserves durable ordering and cleanup ownership

Runtime SHALL将每个`process.exec`作为exclusive调用处理：ready batch与Provider finalizer成功后冻结候选并请求approval，matching allow fact与execution started依次成功`Sync`后才可把进程交给executor。前序调用results未durable、approval未收口或started未accepted时不得启动进程；命令result与匹配Provider-native output未durable时不得启动后序调用或下一sample。

execution started是命令副作用接收线性化点。此前取消不得创建进程；此后Runtime与executor的唯一owner MUST即使在turn取消、timeout、approval abort或shutdown下仍持有进程组、stdout/stderr readers与最终done信号，直到终止、wait、输出关闭和cleanup完成。shutdown等待期限到达时可以升级终止手段，但不得释放资源所有权或关闭Session writer；无法确认进程结果 SHALL poison Session，前台按 `outcome_uncertain` 配对收口，已交接的命令以独立的不确定结论收口。

用户主动交接后，原工具位置的 result 为唯一交接回执。Runtime SHALL 在原组输出与预算结清后允许继续采样及接收下一回合，继续持有执行资源和收尾责任。仅转后台成功允许在健康进程仍运行时释放来源回合。尚未交接的执行、取消清理与无法确认的清理均不适用。

#### Scenario: Persist approval and admission before spawn
- **WHEN** 用户批准一个Exec调用
- **THEN** ready、allow fact和execution started按顺序durable后executor才可启动进程

#### Scenario: Cancel an accepted command
- **WHEN** 前台命令 execution started 已接纳后回合取消
- **THEN** Runtime恰好调用一次executor并等待进程组终止、两个输出reader关闭和最终result
- **THEN** turn在cleanup完成前不发布terminal也不接受下一turn

#### Scenario: Keep an Exec exclusive
- **WHEN** 同一sample按顺序包含Read、Exec和Grep
- **THEN** Read完成且result durable后Exec独占执行，Exec result durable后Grep才可准入

#### Scenario: Retain process identity through cleanup
- **WHEN** 前台直接子进程已退出但原组清理尚未结束
- **THEN** process owner保留未回收leader身份，完成组信号和探测后才最终Wait
- **THEN** Runtime仍等待cleanup done且不得提前开启下一turn，回收后的旧PGID不得用于shutdown升级

#### Scenario: Incomplete output cleanup poisons the session
- **WHEN** 直接命令退出后输出reader在排空期限内无法完成
- **THEN** owner关闭自身pipe并等待reader退出，Runtime保存outcome_uncertain并禁止后续Provider或工具副作用
- **THEN** result不能代替cleanup done，尚未Wait的直接子进程仍由唯一owner持有

#### Scenario: Finish the turn without dropping the supervised process
- **WHEN** 一条运行中的命令完成交接和原生配对，来源回合正常返回
- **THEN** 允许下一轮对话，关闭上一轮的普通操作上下文不停止进程。进程仍由当前会话负责，结算不打开新的回合

#### Scenario: Keep execution uncertainty separate from a receipt
- **WHEN** 已交接的命令无法按期完成输出清理
- **THEN** 立即封锁后续副作用并取消阻塞中的当前操作，保留实际清理责任。仅在前缀可信且原生配对已确认时可记录独立不确定结论，不能扩大当前失败回合的提交权限。不重写已确认的回执，不添加第二份模型输出

### Requirement: Command progress is typed bounded and transient

RuntimeEvent SHALL提供命令started、progress和terminal的强类型语义投影，全部绑定当前session/thread/turn/invocation identity。progress SHALL只包含规范化命令摘要、workspace相对workdir、elapsed time、累计stdout/stderr行数与字节数、truncated状态和有界近期输出；payload MUST验证UTF-8与大小，不得包含PID、绝对路径、完整环境、secret、Provider wire、Session record或无界输出。

progress属于宿主瞬态视图，不得写入Session事实源，也不能替代最终tool result。Runtime可以合并或丢弃中间progress以施加背压，但 MUST保持started先于progress、terminal晚于最后已交付progress，且任何progress都不能在turn terminal之后出现。

命令 terminal SHALL 额外携带来自冻结结果的非空 UTF-8 活动摘要。摘要取不超过 4096 字节的完整字符前缀，正文未超限时逐字节一致，完整详情由宿主从已确认历史提供。实时 recent 尾部独立限为 4096 字节。started/progress MUST 拒绝携带结果摘要。摘要不得增加 Session record 或 headless JSONL 词汇，须在对应 result 已持久化并安装后发布，前台终态还须已完成清理。

交接回执 SHALL 以 `backgrounded/user_backgrounded` 关闭一次 Shell 活动，携带冻结回执的有界摘要。该组合不允许其他工具使用，禁止附加退出、执行统计或保存引用。之后的进程观察只经本次激活的独立交互控制流传递，严禁继续向原回合发进度或第二条工具终态。

#### Scenario: Project a frozen result only at terminal
- **WHEN** 命令已完成清理，工具结果已持久化且预览不超过 4096 字节
- **THEN** 终态活动携带相同预览，TUI 无需直接访问 Session 或执行器
- **THEN** started/progress中的result preview字段被strict decoder拒绝

#### Scenario: Project bounded process output
- **WHEN** 活动命令持续产生stdout与stderr
- **THEN** Runtime发布有界typed progress并累计正确的行数、字节数与elapsed time
- **THEN** Session journal不增加progress record

#### Scenario: Reject progress after terminal
- **WHEN** executor在命令terminal或turn terminal后尝试发布输出更新
- **THEN** Runtime拒绝该协议顺序且不把迟到内容交给TUI或headless

#### Scenario: Keep the disclosure when the activity text is shorter
- **WHEN** 包含改写说明的完整冻结回执超过 4096 字节，摘要边界落在多字节字符内
- **THEN** 活动摘要退到完整字符边界。宿主详情仍可阅读完整说明和回执，模型收到原冻结字节，不能把摘要或实时尾部当作历史

#### Scenario: Separate an invocation terminal from its running process
- **WHEN** 回执已持久化，仍有输出到达且原回合即将结束
- **THEN** 已结束的工具和回合不会收到迟到进度。新观察仅更新宿主的同一命令，不改变已冻结的回执

### Requirement: Runtime publishes cache observations only after durable finalization

Runtime SHALL 为每次实际 sample 关联同一冻结请求来源、实际 full/incremental transport 与 normalized usage，并在 native commit/sample_usage 及 ready 或最终完成 batch 成功 Sync、prepared sample finalize 成功后，恰好一次接收成功缓存观测。该观测不新增 Session record，不修改现有 ready、approval、execution_started、result、tool-output 或 turn terminal 次序。输入候选预检和查询 MUST NOT 更新缓存基线；Sync/finalize 失败 MUST 遵循现有 poisoned 规则且不得发布成功观测或启动下一请求。

独立摘要使用 CompactionID 与原有 checkpoint durable 边界，普通 sample、成功 turn 聚合及摘要观测 MUST 分离。活动 worker SHALL 通过既有有序 publication 向唯一 AgentLoop owner 发布不可变诊断快照；查询不得并发读取正在修改的 Provider staging、执行 I/O 或等待活动请求结束。停机排空必须包含已接收查询响应并等待原有 transport owner 完成。

#### Scenario: Observe an intermediate tool sample once
- **WHEN** 带工具调用的 sample native/usage/ready 已 Sync/finalize
- **THEN** 该 sample 的缓存观测推进一次，工具仍必须在既有批准及 started durable 后才能执行

#### Scenario: Keep a failed commit out of diagnostics
- **WHEN** Provider completed 后 native batch Sync 失败
- **THEN** 成功统计和续写基线不推进，Session poisoned，后续请求与工具副作用被禁止

#### Scenario: Preserve a committed sample before a later tool failure
- **WHEN** 中间 sample 已 durable，而后续工具失败导致 turn_failed
- **THEN** 最近成功 sample 观测保留，最近成功 turn 聚合不被部分用量覆盖，原有失败终态 shape 不变

#### Scenario: Query while a worker is blocked
- **WHEN** 普通 stream、工具审批或摘要正在等待外部输入
- **THEN** owner 返回最近 committed 快照及 activity，查询不阻塞在网络、Provider 锁或 journal I/O 上

### Requirement: Sample presentation has explicit committed identity bindings

每个 prepared sample SHALL 在纯内存中提供已验证、独立且有界的展示块到 native item ordinal 绑定；零推理 sample 提供空表，不改变 native envelope。宿主提交通知 SHALL 明确区分 input 与 sample；input 禁止 sample 字段，sample 必须包含 SampleIndex、成功提交 Sequence 与绑定，不依赖工具 ready facts 推测。

绑定 SHALL 在提交 admission 前完成字段/数量/编码预算预检；只有 Sync/finalize 与宿主投影成功后发布普通 sample committed 通知。相同块和位置唯一，不能跨 sample，不能按正文相等去重。映射不写 Session、请求或 fingerprint；目标被列表淘汰也应能按精确 cursor 阅读。

#### Scenario: Commit steering input between samples
- **WHEN** sample 0 保存后提交同轮用户追加，再保存 sample 1
- **THEN** 三次通知来源明确，input 不冒充任一 sample，两个 sample 的块各自映射真实 Sequence/item

#### Scenario: Reject an invalid prepared binding before writes
- **WHEN** 绑定含重复块、重复位置、错误来源或超过 serialized 512 KiB
- **THEN** 提交 admission 前拒绝，不产生部分 journal 写入，不用持久化后丢弃展示数据掩盖错误

### Requirement: Sample failures resolve presentation using actual persistence facts

当前 sample 因失败需要解析时，内部 failure SHALL 携带强类型 SampleIndex 与 not_committed、durable 或 uncertain disposition；没有当前 sample 时不得伪造解析。not_committed 只能用于确定未提交；durable 必须有已确认 Sequence/绑定，用于 Sync 后 finalize/投影失败；uncertain 不得伪造已确认位置或声称未写入。正常 sample commit 与 failure resolution 不能重复解析同一个 sample。

真实失败/取消 SHALL 一次结束当前所有活动推理块，即使没有块 Completed；先前 committed sample 不改变，后续不得接受该失败 sample 的新内部 delta。不增加推理补偿记录、独立后台 owner 或自动重跑。

#### Scenario: Fail after Sync but before host projection
- **WHEN** Sync 已成功而 finalize 或宿主投影失败
- **THEN** 解析为 durable，界面标已保存且刷新失败，Runtime 按既有 poison/清理结束，不误标未保存

#### Scenario: Fail later tool work without resolving an old sample again
- **WHEN** 工具 sample 已正常发布 committed，后续工具拒绝或取消且没有活动 sample
- **THEN** failure 不重复解析旧 sample，不将其推理标未保存，外部仍只有真实 turn terminal

### Requirement: High frequency presentation reuses committed context snapshots

普通文字和推理增量 SHALL 复用最近 committed 的 context/cache 快照，不逐 delta 调用上下文规划、有效历史投影或 native footprint，不改变 committed revision。推理 start/completed 不改变上下文，也不需要重新规划；真实提交和上下文操作继续刷新。生产 publication 与控制 owner 消费端必须采用一致的封闭分类，未知事件仍失败。

新增推理传递 SHALL 保持每个输出队列最多 16 项、单个 serialized payload 最多 512 KiB，不新增无界队列、每 delta goroutine/tea.Cmd 或 timer。取消、审批、输入及 shutdown 继续由原 owner 处理；展示预算不改变模型成功性。

#### Scenario: Keep planning counts independent of delta fragmentation
- **WHEN** 相同历史/提交边界分别以 1 次和 10000 次推理 delta 到达
- **THEN** 上下文规划/投影/footprint 调用计数相同，不产生额外请求或 revision

#### Scenario: Process controls while output is active
- **WHEN** 推理仍在生成且插入中断、审批或草稿编辑事件
- **THEN** 通过确定性调度证明控制事件在最终输出前被处理，owner 最终完成，无 sleep 或概率竞态证明

### Requirement: Stop continuations preserve one task and its accounting

Runtime SHALL 以同一 turn owner 执行 Stop 状态机；continued 至多两次，不重置 16 sample/64 tool call、结果预算或 Stop 的同 turn 30 秒额度。正常 exit0/model 阻断尝试续轮而无下一普通 sample 时，必须在 continued 决定前以 tool_loop_limit_exceeded 关闭，仍允许当前候选通过。Hook 不伪造用户输入；自动续轮前须由既有输入 owner 领取一次队首 auto，保持 strict-next 屏障及每条真实 InputID。最终成功聚合全部 durable 普通 sample usage；失败保留 sample usage，但不伪造成功聚合。

#### Scenario: Continue within the original turn
- **WHEN** Stop 两次阻断后模型第三次候选通过
- **THEN** 一个 turn_started、同 TurnID 的三次答复、两段反馈、一个 completed；用量按实际普通 samples 顺序聚合

#### Scenario: Preserve queued user intent
- **WHEN** 检查期间队首为 auto A、strict-next B、auto C，随后阻断并允许继续
- **THEN** 只领取 A 并与反馈候选一起预检，B/C 保持 FIFO；A 的取消/Sync/返还沿真实输入生命周期

### Requirement: SessionStart admission preserves the first input and its cancellation boundary

新建或成功接管的交互线程 SHALL 在首个符合条件的真实对话 turn 消费已准备的来源。新建根线程使用 startup，创建并进入分支或恢复根线程及分支使用 resume。消费时机位于 `turn_started` 耐久提交及原初始自动压缩阶段之后、初始输入批次之前。已匹配的首个回合 SHALL 先验证真实输入自身可通过普通预算、请求编码和完整记录预检。预检失败保留待处理来源，零本次 SessionStart 审查及执行。未接受的输入、普通命令与只读预览 MUST 不触发 SessionStart 进程。计划接纳前的确定取消保留待处理来源。已 Sync 的同步计划消耗本次同步启动机会，即使后续无交付。异步 startup/resume 仅在首个合格 initial 批次确认提交后的首个安全点派发一次，不能在准备时读取用户输入或替代同步计划。无匹配时保持相同输入和相同其他 Hook 交付条件下的原生请求与持久化行为等价。

同步 SessionStart 路径中 Runtime SHALL 在全部冻结同步声明独立获得信任、执行前置条件通过、对应 started Sync 后才调用 runner。获准的有界上下文与真实原文、已有附件及本次拟交付的异步上下文使用同一候选窗口完成普通预算、请求编码与批次预检。只有已知的窗口、Provider canonical、单记录或批次额度错误可以视为上下文导致的超限。仅因异步内容超限时先移除该段，保留其余合格候选。仅因 SessionStart 内容超限时 SHALL 关闭为跳过，并以同一真实初始输入重新进行原有预检。该退回策略不重复运行脚本、摘要或准备新的附件。applied 批次接纳前的取消保留原有输入归还规则。接纳后等待确定结果，成功时上下文和真实输入一起 finalize 一次，durability 不确定则 poison 并停止新副作用。确认 Sync 后若原生 finalize 或必要宿主投影失败，保留同批历史事实供恢复，不执行后续采样或让宿主将输入标记为可重试。

#### Scenario: Keep genuine input when context is too large
- **WHEN** 用户输入自身通过预检，但合并合法 SessionStart 上下文后超过可用窗口或完整编码限制
- **THEN** 保存跳过状态并提交原始用户输入，候选上下文不进入模型历史，不补跑脚本或摘要

#### Scenario: Cancel on either side of combined admission
- **WHEN** 合并批次在 writer 接纳前被取消，或在接纳后已确定 Sync 成功时被取消
- **THEN** 前者保留未提交输入的归还资格且不交付上下文，后者保留两个已提交原生位置，取消不返还已提交输入

### Requirement: Prompt checks precede candidate history and preserve continuation duties

Runtime SHALL 在 `turn_started` 和本次输入领取后，在初始、工具后追加或 Stop 纠正的安全点完成适用的 `UserPromptSubmit`。只有通过项及其获准的同步附加上下文可成为该次用户输入候选，保持真实 InputID 与原文。被拒、取消或未提交的输入不得携带附件进入历史。异步上下文不触发用户输入门禁。待执行 startup/resume 的 `SessionStart` 保持在首条合格输入的自动压缩和输入预检之后。没有通过项的初始 turn SHALL 在采样和压缩请求之前收口。

Stop continued 的耐久决定 SHALL 先于真实纠正检查。遇到拒绝或取消时按既有路径单独履行未交付反馈。已提交的工具输出与既有采样、usage、原生项提交边界保持。当前检查的进程清理仍由唯一 turn owner 完成。

确定拒绝全部工具后追加时，当前 turn SHALL 继续使用已提交窗口和配对完整的工具输出。可按该窗口自身预算触发现有自动压缩。拒绝正文和附件不得成为候选。取消或运行结果未知时 SHALL 禁止下一次远端请求。同步检查的信任审批、进程执行和必要清理均计入活动 worker，活跃期间沿用现有会话交接的忙状态。

#### Scenario: Close a poisoned correction check on recovery

- **WHEN** Stop 的反馈已接纳，随后用户纠正门禁的结果写入不确定
- **THEN** 当前 owner 禁止继续采样。恢复在本地验证和收口门禁后才按既有契约补偿反馈

#### Scenario: Continue after rejecting all ordinary steering

- **WHEN** 原生工具结果已提交，当前安全点的追加全部确定被拒，旧回合及 writer 健康
- **THEN** 追加逐项返还，下一次请求仍只使用已提交的合法窗口与工具结果

### Requirement: Async feedback can accompany existing samples and extend a turn once

Runtime SHALL 只在同一激活实例的安全点领取已经结算、授权送模且仍未消费的结果。消费前须验证准入和结束的 `activation_id` 与目标 `turn_started.activation_id` 一致，包括手动压缩后异步 SessionStart 的结果。空闲期间仍须及时结算独立运行，无须等待下一次输入。等待真实初始输入或整组工具 outputs 提交后的普通采样时，按 extension/async-hooks 的额度与次序冻结本次集合，执行完整候选、原生请求与记录预算预检。已有自动压缩只覆盖旧提交窗口。异步内容不能额外触发压缩、挤掉合法输入、延迟待运行的采样或唤醒空闲会话。领取不赋予控制权，不改变工具、审批、提示门禁或 Stop 的结果。

同轮无 calls 的已验证 sample 在进入 Stop 计划或最终提交前，若已有合格非空异步上下文，SHALL 在普通采样额度、实际请求与批次预检允许时合并接纳最多一次额外续轮。由持有当前 `PreparedSample` 的同一 owner 扩展候选并预览，不得提前 finalize、丢弃原 sample 或再次申请独立原生提交。此时不领取用户输入，不专门压缩，不等待后台运行。原子提交成功且未取消时继续下一连续 sample，保持同一推理策略，累计本 turn 的 16 sample、64 call、工具预算与真实 usage，不占用或重置 Stop 续轮额度。后续拟完成的 sample 仍须正常检查。额度不足、没有可交付结果或本轮已用过机会时走原完成路径。终态一经接纳不得重开。

异步续轮的提交线性化点 SHALL 是 writer 接纳完整的 [native sample, sample_usage, async_hook_context] 批次。候选冻结和预检期间保持可取消。接纳前确定取消时，同一 owner 整体 discard，既不回退到普通完成或 Stop，也不保存孤立的 sample、usage、异步增量或消费凭据。保持已有提交，按既有取消失败路径收口一次。接纳后 MUST 等待确定提交结果。期间取消且 Sync 成功时，三条记录均保留并一次 finalize，阻止下一请求并以唯一取消失败终态收口。结果不确定时遵循原 poison 规则。

#### Scenario: Cancel on either side of continuation admission
- **WHEN** 分别在异步续轮批次被 writer 接纳前、已接纳但 Sync 尚未返回时取消，后者随后确定提交成功
- **THEN** 前者整个候选未提交，后者保留两个原生增量及一份 usage。两者均无下一次请求、无 Stop 计划、无成功终态，分别只收口一次取消失败

#### Scenario: Continue once before the final Stop plan
- **WHEN** 无 calls 候选保存前已有授权反馈且预算足够，额外采样期间又有后台反馈完成
- **THEN** 只为第一组提交一次异步续轮。后续无 calls 候选进入正常 Stop 或最终提交，不插入真实 steering，成功时只报告一次聚合 usage

#### Scenario: Preserve a real input under aggregate pressure
- **WHEN** 原输入和同步附件可交付，加入待交付异步内容后完整请求超过限额
- **THEN** 不因额外内容退回真实输入，不新增摘要或模型请求，不把未交付异步正文写入 Session

#### Scenario: Avoid a continuation after terminal admission
- **WHEN** 异步命令在唯一终态已接纳后完成，或候选已用尽普通 sample 额度
- **THEN** 原终态与已提交用量保持，零额外采样，后台任务不接管会话

### Requirement: A blocked tool turn can still seal a confirmed failure

独占工具的结果、同调用同步 Pre 决定或同步 Post 终态表明结果不确定时，当前 Runtime MUST 阻止新的工具执行、审批授权、Hook 执行、模型请求和新回合。原回合的唯一提交者 SHALL 保留已接纳调用的清理及记账责任。仅在结果、适用的同步检查终态、有序原生输出及其安装均已确认且 journal 健康时，提交者 SHALL 为该回合持久化唯一 `turn_failed(code=outcome_uncertain)`。回合失败原因不得覆盖每个调用的真实结果。

#### Scenario: Persist the uncertain result and cancel unstarted siblings
- **WHEN** 已准入的独占工具返回不确定结果或无法与该调用匹配的结果，组内另有尚未准入的调用，全部必要持久化与安装成功
- **THEN** 目标调用以不确定结果收口，未准入项按序保存取消结果且不执行。每个调用仅有一个结果，整组原生输出仅提交一次，随后保存一个失败终态
- **THEN** 宿主只收到一个失败终态，沿用现有对外错误分类，禁止将回合报告为成功或因迟到取消抹去不确定事实。完成收尾不恢复当前实例的执行资格

#### Scenario: Close a frozen post plan without executing hooks
- **WHEN** 目标结果已按该调用确认为 `ResultOutcomeUncertain`，其冻结的同步 Post 计划尚未启动，选择为 `none`，结果已持久化并安装且 writer 健康
- **THEN** 原提交者 SHALL 仅补一条 `tool_post_hook_completed`，沿用 `execution` 来源、`skipped` 处置和 `HookToolNotSuccessful`，不生成检查 started、finished 或 Post 反馈，不调用脚本或派发异步检查
- **THEN** 按既有顺序确认终态与预算结算后才能提交后续取消和配对输出。无 Post 计划时不得虚构检查，有终态时不得再补

#### Scenario: Keep check uncertainty separate from the target
- **WHEN** 同步 Pre 决定为 `HookUncertain`，或目标已取得确定结果而其同步 Post 终态为 `PostHookUncertain`，组内必要提交均确认
- **THEN** 前者保留未执行与目标取消，后者保留原目标结果、路由和已提交检查终态。两者都 MUST 仅以不确定原因结束回合，不得为目标捏造一次执行、第二份结果或一次跳过

#### Scenario: Resolve competing terminal causes
- **WHEN** 当组不确定事实和有序输出都已确认，收尾时同时观察到用户取消或结果正文预算耗尽
- **THEN** 终态记录 SHALL 为 `outcome_uncertain` 且 `cancelled=false`。宿主仍只收到一次 `session_write_failed` 失败，不能报告成功、取消或预算耗尽。不得继续领取输入或创建下一请求

#### Scenario: Do not write across an unconfirmed boundary
- **WHEN** 存在尚未闭合的调用或同步检查，或结果、检查收尾、预算结算、必要的提交观察、输出安装及终态提交中的任一步失败而无法确认安全推进
- **THEN** 提交者 MUST 立即停止后续提交，不提前写终态，不在写入结果未知时重试。宿主收到一次失败，后续恢复仅依据重新加载的事实推进。已 Sync 但安装失败的记录仍须保留

#### Scenario: Preserve definite results and ordinary cancellation
- **WHEN** 工具结果已确定且未发生其他不确定事实，随后回合被取消
- **THEN** 系统 SHALL 保留真实结果和原有取消收口，不将确定成功、确定拒绝或普通取消改判为执行结果不确定

### Requirement: Each admitted turn retires its own state before the next operation

同一会话中，每个已开始的回合 SHALL 使用本次启动时捕获的模型设置、工作模式和输入归属。回合内的续轮沿用本轮计量、额度、调用身份与已提交附件。下一回合 MUST 从新的采样位置和本轮额度开始，不得继承上一轮的临时展示、能力票据或已经结算的输入。尚未领取的排队输入、仍有资格交付的异步反馈、已提交的原生历史、线程用量、有效的会话授权与观察仍按各自契约存续。

#### Scenario: Keep control with the running session

- **WHEN** 同一 Runtime 已有运行中的控制循环，另一个循环尝试启动，或启动前恢复尚未完成便尝试接管
- **THEN** 争用失败的实例不能宣告就绪或接受命令，等待其启动或结束的宿主能得到失败结果。它不得打开流、写日志、刷新会话快照、消费 Hook、撤销授权或关闭原实例的通道
- **THEN** 正常控制循环即使暂时空闲也持有控制权。只有它可以启动下一操作并负责最终清理，自动压缩沿用本次回合的执行权

#### Scenario: Run a second turn after a recoverable failure

- **WHEN** 第一轮已经提交工具结果，后续采样确定失败，写入与会话仍健康，第二轮使用相同的 Provider 调用 ID
- **THEN** 第一轮流清理、输入结算、失败终态和操作退出后才启动第二轮。第二轮从样本 0 开始，允许复用该 ID，工具额度、显式技能、临时推理和本轮用量均独立
- **THEN** 第一轮已安装的历史、仍有效的完整读取证据及已提交的线程用量继续可见。迟到的第一轮中断不得取消第二轮

#### Scenario: Change effort while a turn is continuing

- **WHEN** 工具、Stop 或异步续轮期间用户切换努力程度，并提交后续输入
- **THEN** 当前回合的请求、输入预检和操作快照仍使用原选择。查询可以同时表明当前值与后续选择。下一独立操作在实际接纳时捕获新选择
- **THEN** 排队输入按原有领取规则交付。提交调用方在接纳后取消不撤回输入，严格下一轮输入不会被本轮领取

#### Scenario: Keep the original request through a partial claim rejection

- **WHEN** 承载回合的首条自动输入被提示检查拒绝，同批后续输入通过，随后发生定向停止
- **THEN** 被拒输入只返还一次，通过项只按实际提交结果结算。回合事件仍关联起始请求，停止只影响匹配回合，已领取的项不得同时作为排队输入返还
- **THEN** 结算的条数与字节只释放一次。起始请求在 worker 结束前仍阻止重复提交，迟到回复不结算后续领取

#### Scenario: Wait for cleanup before handing off the conversation

- **WHEN** 用户已经收到终态，但本轮仍在结束提交后派发或清理，排队输入和关闭信号同时存在
- **THEN** 不因终态或事件通道关闭就提前启动下一操作。排空请求等待已接纳的输入，立即关闭或已观察到宿主运行取消时不再启动新回合
- **THEN** 已被接纳的写入仍须等待真实结果，无法确认时按既有规则停止后续提交。挂起的等待和未领取项按原规则结清，控制权保留至实际清理完成

### Requirement: Sample settlement and host termination follow confirmed facts

每个有效的待提交普通样本 SHALL 有且仅有一次最终安装或丢弃，联合异步候选与其来源共享该责任。提交结果、展示解析及宿主回合终态 MUST 分别依据已确认的事实决定。已发布开始事件的回合在宿主可消费时必须交付一个终态。展示或观察失败不得补写矛盾终态、重复发布或重复执行已提交动作。

#### Scenario: Resolve a combined continuation once

- **WHEN** 无调用样本先尝试附加异步上下文，部分候选因预算被舍弃
- **THEN** 试选不提前丢弃基础样本。成功合并后只安装联合结果一次，原生计量和展示各结算一次。没有可合并项时基础样本仍能按原 Stop 或完成路径提交
- **THEN** 若整批接纳前取消，未提交候选只丢弃一次。接纳后等待确定结果，已提交样本不因取消重试或再丢弃

#### Scenario: Preserve a durable sample when installation or projection fails

- **WHEN** 普通或联合样本的写入已确认，随后在正常展示提交之前安装或必要投影失败
- **THEN** 若有已确认的样本序号与绑定，失败通知使用 `durable`。持久性不确定时用 `uncertain`，不得伪造位置。已正常解析的样本不得再次解析
- **THEN** 停止后续采样和工具执行，不改写提交事实。恢复沿用可验证的日志前缀

#### Scenario: Do not publish partial success when a required projection fails

- **WHEN** 直接完成或 Stop 放行的终结批次已同步，样本也已安装，但对应的必要历史投影未成功
- **THEN** 线程用量和最近样本保留一次已安装的结果，最近成功回合合计保持原值。宿主不收到本次成功合计，不重复提交样本，不补写相反终态
- **THEN** 工具执行或后续检查的失败不能把已经成功结算的模型请求重新报告为流失败

#### Scenario: Stop decision persists but host projection fails

- **WHEN** Stop 决定已经同步，发布该决定所需的投影失败，宿主尚未收到回合终态
- **THEN** 宿主只收到一个关联原回合的失败终态，已发布提交的样本不再附带失败解析。不得追加第二次决定或替代终态，也不得开始新的采样、Hook 或排队回合
- **THEN** 重开以已保存的决定为准。终结决定不再补写回合终态，已承诺的待交付反馈仍只按恢复规则结算

#### Scenario: Return a recovery error independently of a settled Stop outcome

- **WHEN** 本地恢复完成未决定 Stop 的决定写入或已承诺反馈的交付写入，随后必要投影失败
- **THEN** 接管返回实际错误，不启动聊天或发送回合终态。再次打开按日志继续，已终结的决定不再写入，已交付反馈只允许补尚缺的中断终态
- **THEN** 相同中断或结果未知的业务结论在写入和投影成功时可以正常完成恢复，不重跑脚本、不启动采样、不把业务结论当作设施错误

#### Scenario: Cleanup fails after the terminal has been delivered

- **WHEN** 完成或失败终态已经交付，随后派发产生错误或操作仍需清理
- **THEN** 保留原终态与原有错误优先级。不得由可跳过的观察、清理结果或后续错误触发第二个回合终态、相反日志或重复请求
- **THEN** 依赖提交的派发失败导致会话无法继续时，停止后续输入执行并完成清理。只有操作已退出且会话仍健康时才允许下一回合

### Requirement: Assistant text reuse is bound to the current payload

标准强类型构造器从非空合法 UTF-8 正文产生的 `assistant_text_delta`，在种类和编码字节未变时，系统 SHALL 从构造开始到任一实际宿主取得正文为止，最多进行一次进程内文本载荷的完整严格 JSON 解码。复用 MUST 只对与合法强类型值完全对应的当前种类和编码有效。无此依据时按唯一当前契约严格解析，不能凭身份、共享地址、内容长度或曾通过验证来放行。

#### Scenario: Forward one unchanged delta
- **WHEN** 同一条合法文本增量经过 Provider 发布、Runtime 绑定身份、控制项传递和 TUI 或 headless 消费
- **THEN** 各层可独立验证并读取正文，结果与对相同字节执行独立严格解码一致。重复读取、合法的身份绑定与按值交接不增加该载荷的完整解码次数
- **THEN** Provider 外部协议解析及 headless 外部编码仍在各自边界独立完成

#### Scenario: Preserve the exact value of typed text
- **WHEN** 文本含多字节字符、引号、反斜线、换行、需要转义的字符或只有合法空白
- **THEN** 当前构造器的编码和各层取得的完整正文保持原样，不裁剪、不规范化、不改变转义层级。空正文仍按原契约拒绝
- **THEN** 不合法的 UTF-8 输入绝不能作为可复用强类型结果，外部 wire 解析和错误处理边界不变

#### Scenario: Replace or mutate payload bytes
- **WHEN** 调用方在取得过合法文本后原地修改字节、替换相同长度的内容或更换事件种类
- **THEN** 仍为合法文本时读取当前正文，内容非法或种类不匹配时文本读取失败，绝不返回旧值
- **THEN** 即使正文相同，含额外字段或重复键的载荷也不能沿用旧的成功结果

#### Scenario: Strictly decode an independently supplied event
- **WHEN** 独立构造的事件没有可复用结果
- **THEN** 合法的当前文本载荷仍可读取，包括语义等价但转义形式不同的合法字节。缺字段、大小写错误、空正文、null、错误类型、未知字段、重复键、非法 Unicode 或尾随数据均按原契约拒绝

### Requirement: Text publication isolates writable values and preserves scope checks

Provider 语义事件和关联回合控制项 SHALL 各自持有稳定的文本内容。构造完成后，修改传入值或单次读取返回的可写字节 MUST NOT 改变已接纳内容或后续读取。可复用的正文不证明信封、控制归属或流状态合法。

#### Scenario: Mutate the producer or a returned copy
- **WHEN** 提交文本后依次改动生产者持有的字节、一次语义事件读取结果或一次控制项读取结果
- **THEN** 已接纳值的再次读取和其他消费者观察的文本仍与接纳时一致，各自修改的副本按自身现状验证。这对标准构造和独立提供的合法正文均成立

#### Scenario: Reject an invalid envelope despite valid text
- **WHEN** 载荷未变但出现零时间、保留身份、无关压缩标识、不完整的回合身份、无效请求 ID 或错误关联
- **THEN** 负责该约束的原边界仍拒绝或隔离该事件，不能用已解析的正文绕过校验或把正文交给其他请求
- **THEN** 合法 Provider 文本进入已有会话时仍由 Runtime 决定会话、线程和回合身份

#### Scenario: Revalidate the receiving scope
- **WHEN** 一条合法正文经过身份绑定后被交给不同的活动请求、已结束的回合或错误的会话
- **THEN** TUI 按原有规则隔离过期控制项并保持唯一订阅，headless 按原投影规则处理身份或顺序错误。不得把正文复用当作接收授权
- **THEN** 普通文本的合法身份组合不扩展到推理事件，终态也不能因文本已验证而携带多余语义载荷

### Requirement: Reusing text preserves streaming and host observability

进程内文本处理 SHALL 保持既有增量边界、发布顺序、背压、唯一终态与取消清理语义，不增加历史规划、缓存计算或持久化次数。文本复用 MUST NOT 改变推理展示范围、非文本载荷校验、转录提交边界或外部输出契约。

#### Scenario: Project identical fragments to each host
- **WHEN** 相同分包的回复包含多字节文本、转义字符、推理及工具续轮
- **THEN** TUI 按原范围与顺序呈现。固定身份的流式输出保持请求关联、对外事件序列和 JSONL v1 字节。单次 JSON 仍逐项输出，纯文本仍只在确认成功且流关闭后交付正文
- **THEN** 不合并或拆分原来的文本增量，私有推理与 Provider 原始内容不因复用而暴露

#### Scenario: Cancel a blocked semantic publication
- **WHEN** 宿主暂停消费，Provider 非终态发布额度已满，调用方在流终态接纳前取消
- **THEN** 生产者仍能停止新的非终态发布、排空传输、完成清理并发布唯一取消终态。消费恢复后按原顺序读完已发布项并迭代至结束
- **THEN** 不增加展示队列或挤占终态通路，取消后 Runtime 按原规则抑制正文及推理增量，处理必要的推理边界

#### Scenario: Keep failure and durable outcomes independent
- **WHEN** 出现非法事件、缺少终态、重复终态、终态后正文，或在已接纳持久化后观察到取消或输出断开
- **THEN** 协议失败仍由原所有者取消并排空，不能转成成功。已接纳的写入等待真实结果，断开不能抹掉已提交内容或把结果不确定误报为未保存
- **THEN** 回合只结算一次。已断开的宿主无需收到终态，后续请求不继承残留文本

#### Scenario: Vary only the fragmentation
- **WHEN** 固定历史、工具与提交边界，把同一段合法正文改用更多增量发送
- **THEN** 请求数、窗口投影与规划次数、已提交修订及缓存观察不随分包数增加，不引入额外输出队列或逐条后台任务

### Requirement: Tool settlement authority cannot be widened by a secondary failure

工具组交还控制权时 SHALL 明确区分未完成配对、已确认配对和已确认配对且存在不确定事实。已禁止新执行、写入仍健康、某调用已完成、整组可提交和可结束回合是不同事实。只有原提交者持有完整证据才能继续该次必要记账。系统 MUST NOT 从公开错误码、错误文本或复合错误中存在某个原因推导写入许可。任何未确认提交或必要安装失败优先阻止继续提交，保留已确认前缀。

#### Scenario: Close a pending check before declaring the position complete

- **WHEN** 独占工具的不确定结果已经确认并安装，存在尚未启动的冻结 Post 计划，真实路由为 `none`，仍有该计划应结算的额度
- **THEN** 在写入健康且无其他失败时，只允许原提交者完成一次适用的跳过和额度结算。该位置在此之前仍未完成，不得提交后继取消结果或原生输出
- **THEN** 如果跳过、投影或额度结算失败，立即停在实际前缀。已开始的检查、其他位置的结果、后台检查和权限请求的失败都不能授予该许可

#### Scenario: Use the evidence of a rejected input

- **WHEN** 同步 Pre 已提交并安装不确定决定与目标取消结果，原调用没有选中的执行输入，也没有执行准入
- **THEN** 以原始调用和实际拒绝决定核对该位置。不得要求或伪造执行输入、启动记录、Post 跳过或第二个结果。在全组其他证据完备时，仍按已确认的不确定原因配对和封存

#### Scenario: Stop settlement after a second failure

- **WHEN** 已确认独占调用或同步检查不确定，随后未启动同组项的取消结果、检查收尾或必要观察失败
- **THEN** 保留此前已确认事实，不再调度、补齐后续缺口、提交整组原生输出或追加回合终态。即使附加错误仍携带原不确定原因且 writer 健康也不得继续。单纯的迟到取消或普通预算耗尽不等同于这类附加失败
- **THEN** 宿主收到唯一失败，下一次恢复只依据可验证的前缀处理

#### Scenario: Do not infer installation from a persisted batch

- **WHEN** 结果、同步 Post 或原生输出写入成功后，对应的必要安装或投影失败
- **THEN** 系统停止当前实例的新执行，禁止重新提交该批次或跳过安装写终态。不改写已提交用量、工具事实或历史。重开后已配对的调用不会重复配对

#### Scenario: Consume one terminal decision

- **WHEN** 必要结果、同步检查及原生输出均已确认且安装成功，组内存在已确认的不确定事实，同时发生取消或预算耗尽
- **THEN** 只允许一次 `turn_failed`，持久化原因为 `outcome_uncertain`，不标记取消，宿主按既有 `session_write_failed` 分类接收一次失败。终态提交自身失败时不得退回普通失败分支再次尝试
- **WHEN** 整组已确定且无不确定事实，后续发生普通失败、预算耗尽或取消
- **THEN** 保持当前已确定结果与对应的普通收口规则。仍有继续资格时才允许领取输入或进入下一采样

#### Scenario: Keep an unconfirmed boundary closed to later work

- **WHEN** 工具执行已接纳，但后续写入结果不明，或者独立后台失败已使当前执行失去继续资格
- **THEN** 已接纳工作仍由原持有者完成清理。不因队列已就绪、另一个调用已安装或当前错误可归类为取消而重新开始外部执行。写入不确定后同一实例不再尝试追加

#### Scenario: Separate accepted dispatch from new work

- **WHEN** 只读段已有位置取得有效启动回执，随后另一个位置在接收前失败，或本次启动回执已确认但安装到展示历史失败
- **THEN** 先前已接纳的调用由原持有者完成一次派发并等待退出。已接纳后展示失败的位置也在其中。此时使用已取消的执行范围，不新增搜索预留或产生其他新的外部效果。缺少有效接纳证据的位置不得派发
- **THEN** 仅当前置失败确定未接收、写入健康且可以安全安装时，才保留合法连续结果。未配对时不得补写回合终态。捕获资源关闭不构成结果安装或配对的证明

### Requirement: Patch draft snapshots have temporary sample identities

普通采样 SHALL 通过当前语义通道传递强类型 `patch_draft_updated`。Provider 只能交付尚未绑定宿主身份的快照，Runtime 绑定真实回合和当前采样，关联控制项沿用启动请求身份。载荷 SHALL 具有采样序号、临时草稿序号、累计输入字节数、生成中或已收齐阶段、路径、带方向及间隔标记的单行片段和省略标记。首行不得声明前置间隔，带间隔的快照必须标省略。不得填入保留的 item/call 标识、预分配工具调用身份或生成推理块与原生项绑定。

同一采样首次出现的序号从零连续分配。单份草稿从生成中开始，首次计数可以为零，零计数不得携带内容。生成中计数须递增，唯一的等量例外是一次性撤下此前已显示的目标。凡从有路径变为无路径，必须同时清空片段和省略标记，此后即使计数增加或收齐也禁止恢复内容。同一序号确认路径后不得切换成另一非空路径。仅允许一次非零、不回退的收齐，同计数收齐只能改变阶段，不得修改路径、片段或省略标记，收齐后禁止更新。收齐仅表示该原生项已通过完整解码。内部事件 MUST 严格验证当前字段、组合、编码预算与作用域，拒绝未知、重复、缺失字段、null 和非法顺序。快照必须带有效时间戳，不能携带压缩身份。直达事件与控制项均须验证，队列交付及读取的可写载荷须互相隔离。

#### Scenario: Bind interleaved updates to a later sample
- **WHEN** 采样 0 提交后同轮追加输入，再在采样 1 交错生成两份草稿
- **THEN** 两者都绑定采样 1，序号可从零重新开始，输入提交不推进采样。重复读取控制项或修改已交付副本不影响另一读取

#### Scenario: Allow only a one-way retraction at the same byte count
- **WHEN** 一份已显示路径的生成中草稿收到同计数、空路径、空片段且无省略标记的替换
- **THEN** 该次撤下合法。再次同计数更新生成进度、同计数改写内容或撤下后恢复任何目标均按内部协议错误处理，其他草稿不共享该状态

#### Scenario: Retain target and content across collection
- **WHEN** 已经显示 `a.go` 的草稿收到同字节数的收齐快照，或在计数增长的更新中收到 `b.go`
- **THEN** 同计数收齐只允许阶段变化。改写内容、调换方向、抹除间隔或更换目标均属协议错误。不同序号可合法指向同一路径

#### Scenario: Reject an invalid internal producer
- **WHEN** Provider 越权填入会话或非零采样、在规划模式发草稿，或送来超限、乱序、计数回退、收齐后再更新的内部事件
- **THEN** Runtime 按流协议错误取消并排空，不发布违规载荷，不提交该采样，不把内部契约错误当作可忽略的展示裁剪

### Requirement: Patch drafts retire without entering tool settlement

草稿 SHALL 与正文和推理同属高频临时展示。生产端和控制端 MUST 复用已提交的上下文、缓存与用量快照，不逐次重建窗口、计算指纹、刷新状态观察或写日志。复用有界队列、取消排空和唯一终态，不增加请求、重试、后台所有者或独立完成等待。

Runtime SHALL 校验已接收的草稿序列，Provider 成功终态到达时，已开始的草稿必须均已收齐。未产生草稿无需补发，不以展示数量推断正式调用。取消后抑制向宿主转发新草稿，保留原有终态选择。对宿主而言，首份草稿开启待结算状态。匹配的采样提交或携带当前采样结论的失败 SHALL 结算一次，即使未收到收齐更新也无需等待。仅隐藏内容、收齐或撤下路径均不结算。未结算时直接收到成功回合终态，或收到缺失当前采样结论的失败终态，属于协议错误。异常闭流只能清理显示，不能合成提交或失败记录。输入提交不能替代采样提交。草稿不得进入 Session、原生历史、请求、工具结果、诊断、恢复或压缩来源。完整原生提交、用量与全部就绪事实仍须同批持久化并成功完成原生安装，工具调度、工具 Hook、候选读取和审批才可开始。任何需要批准的修改 MUST 以最终有效参数和真实基线生成完整候选，仍受完整展示预算、授权、执行准入和执行前重验约束。

#### Scenario: Pause before sampling finishes
- **WHEN** 已出现可读草稿，先暂停参数，再在单项收齐后暂停整个响应
- **THEN** 两个时点均无该采样的已提交调用、工具 Hook、目标读取、审批、工具输出或执行。正常提交后先结束临时展示，再发布正式工具活动

#### Scenario: Discard a closed item if the response breaks
- **WHEN** 原生项已收齐，随后在 Messages 终态前断流、Responses 发出失败事件，或同批后续调用违反回合内身份唯一性
- **THEN** 该采样的所有草稿撤下，整组均不进入工具准备或执行。不得重放已发送请求或以预览为由切换传输，先前已提交的其他采样不受影响

#### Scenario: Keep rewritten approval authoritative
- **WHEN** PreToolUse 将原调用的路径和内容改写，或最终完整 diff 超出审批预算
- **THEN** 仅改写后实际用于执行的候选可进入相应批准流程，超限不能借截断草稿获批。原生历史仍保留原调用，拒绝、冲突、已授权及恢复路径不重复执行

#### Scenario: Resolve failures without a second terminal
- **WHEN** 发布受背压时取消、流提前结束、提交失败、Sync 结果不确定或持久化后宿主投影失败
- **THEN** 释放展示并保留真实采样的未提交、结果不确定或已持久化结论，既有清理责任、失败边界及终态数量不变，后续操作不继承草稿

#### Scenario: Keep an accepted completion during cancellation
- **WHEN** Provider 已依次送入收齐事件与成功终态，Runtime 因取消未向宿主转发收齐，但实际采样完成持久化并发布提交
- **THEN** 宿主凭采样提交清除生成中的草稿并只推进一次，后续工具失败或回合取消不再结算这次采样

#### Scenario: Keep fragmentation outside committed state
- **WHEN** 固定历史与提交边界，改变合法输入的增量数量，分别不中断续写和重启恢复
- **THEN** 规划、有效历史投影、原生大小估算及状态快照构建次数不随草稿刷新增长。等价传输条件下续写的 canonical bytes、原生项顺序、调用配对和缓存指纹一致，恢复不重新生成草稿

### Requirement: MCP control is private to one idle interactive activation

交互管理 SHALL 通过强类型 `manage_mcp` 请求与关联回执确认依赖准备、更新、采集本地快照、连接、刷新工具、共享、撤销或断开。请求只允许操作身份、目标引用、预期代次及适用的确认引用，不能携带命令行、工具定义或连接对象。阅读审查内容不长期保留空闲许可。操作必须与输入接纳、切换会话和其他管理动作互斥，发布时重新检查取消、激活、目标与代次。浏览不改变执行状态。不得把管理命令转发到 headless、模型、会话历史或工具审批通道。

共享候选 SHALL 由宿主从当前视图的项引用生成，仅容许同一服务的可用、不重复、非空选择。候选绑定选中的原始身份与定义摘要、激活与实际模型目标、服务实例、发现与通知代次、该服务选择代次及全局共享代次。按替换后的集合核对两家冲突、条数及实际字节，发布时再次核对代次并一次替换。确认不能携带可替换的工具定义。一个服务的变动可以使过期的管理候选失效，不能撤销另一服务已生效的独立权限。模型目标须区分 Provider、模型、实际端点和凭据所属配置实例。仅在内存比对目标身份，展示同名不代表同一目标，禁止将密钥作为权限标识写入提示、指纹或历史。

#### Scenario: Serialize explicit refresh operations
- **WHEN** 健康连接在首次发现后显式刷新，期间再次触发刷新，随后另一轮已开始时收到旧发布回执
- **THEN** 一次只有一个发现操作。新轮核对自身操作身份、连接和通知代次，不继承上一轮的选择或授权，拒绝重入和旧回执

#### Scenario: Lose the idle slot while reviewing
- **WHEN** 用户正在查看连接候选，新的输入先被接纳，用户随后提交旧确认
- **THEN** 拒绝该管理动作，不启动、不发布共享，也不打断已接纳的输入

#### Scenario: Reject a manufactured management request
- **WHEN** 请求重用先前实例的确认，附带替代参数或来自 headless
- **THEN** 不能修改任何服务状态，调用与审批路径也不接受这项请求

#### Scenario: Serialize replacements across services
- **WHEN** 两份共享复核基于同一个余额产生，前一份已发布，另一份仍引用旧的全局共享代次
- **THEN** 后者不得直接发布，需重新计算并复核。原先有效集合不丢失，旧选择替换时只计算最终份额

#### Scenario: Bind sharing to the actual model destination
- **WHEN** 已有共享后切换到显示名相同但端点或配置实例不同的目标
- **THEN** 旧确认与共享资格均失效，原有历史仍按原生规则处理。新目标在单独审阅前不能取得该工具目录

### Requirement: Dependency preparation cannot implicitly grant startup or tool access

每个交互激活实例 SHALL 同时只持有一个依赖准备或更新操作。仅空闲普通模式接纳，更新须在对应服务断开后进行。确认须匹配动作、来源、精确声明、工具链、准备权限和候选代次，建立连接需另外确认运行对象与资料范围，不能互换或重复消费。仅本地浏览时禁止运行版本探针或查询远端。包查询与下载必须在准备授权接纳后开始。准备事件只携带有界阶段、数量、大小与安全原因，不进入模型、Session 或工具审批通道。

本次依赖准备 MUST 仅由宿主包源适配器持有受限出站能力。准备进程完全禁网。仅给 npm 的固定求解适配器授予任务专属的匿名管道，uv 读取任务专属只读索引。安装步骤使用锁内只读制品，不能查询包源或继承元数据管道。各阶段不接触工作区资料。取消先停止接纳，取消上游请求并关闭查询管道，保证阻塞的读写可以结束。等处理者、进程组及管道收尾后再回收准备卷和暂存，不得向服务或下一任务传递旧权限。

每次接纳 SHALL 单独取得并归还空闲许可。取消和发布必须有唯一接纳顺序。发布前失效或取消不得发布候选。已接纳发布必须取得确定结果，无法确认时禁止启动。迟到回执不能重新连接、替换有效集合或重获焦点。关闭、交接及超时须保留对进程、网络请求、管道、只读视图、配额和暂存目录的清理责任，确认完成前不得复用。只有实际依赖与原确认绑定一致的入口可以启动。运行时仅有执行身份变化、模型内容不变时，不得污染工具定义或内容指纹。

#### Scenario: Cancel while a package is being prepared
- **WHEN** 下载或解析在途时关闭面板且取消先于发布接纳
- **THEN** 停止新网络与进程操作，当前所有者等待清理完成。旧回执不能发布候选、启动服务或提交用户输入

#### Scenario: Retire the private channel with its owning operation
- **WHEN** 元数据处理者或求解器正阻塞时取消操作，处理者或进程在面板关闭后才结束
- **THEN** 撤销通道并唤醒读写者，旧答复不能进入新任务。清理未结束时保留所有权及预留，不允许因此发布、启动或重复使用资源

#### Scenario: Reuse content without inheriting authority
- **WHEN** 已核验包可用，用户重复提交准备确认作为启动许可，或用旧实例的连接确认授权重启
- **THEN** 两次均被拒绝。新确认只准许对当前实际入口的一次连接，目录共享与工具调用仍需各自决定

#### Scenario: Retire an unpublished package connection
- **WHEN** 新包握手已完成但发现时清单失效，或完整发现后选择切换未能取得预期代次
- **THEN** 不发布该连接，不覆盖已选关联，原所有者负责退役。旧副本也不能自动启动

#### Scenario: Preserve a committed result after late cancellation
- **WHEN** 本地缓存提交已被接纳，此时应用开始退出
- **THEN** 明确取得该次提交的结论并完成清理，不把已确认副本报告为未发生，也不启动服务或向下一实例转交权限

### Requirement: An operation can lose but never gain dynamic tool eligibility

每个普通操作 SHALL 在实际接纳输入时冻结当前模式、模型和已共享选择的上界。排队期间不提前取得授权。入口、运行时、脚本或已绑定制品失效时撤销未来执行资格。每次采样从中排除已失效服务，规划、预算预检、实际请求、归并和调用验证须使用同一份快照。发送前发现失效只能重新选择与预检，不能重复提交输入、运行 Hook 或重复摘要。发送后保留原解码证据，阻止尚未接纳的失效调用。后续工具、Stop 和异步续轮不能偷偷加入新工具。Plan、headless 和独立摘要均不附加 MCP，摘要仍禁止选择工具。

App 持有的活动绑定 MUST 独立于面板复核来源。准备和启动前、发现发布、共享、每次适用采样的预检，以及调用询问、答复接纳和派发前，按原授权检查相应对象。只核对已有资格，不能自动接纳新配置。操作所有者在锁外完成必要 I/O，回到接纳边界核对激活、操作、绑定与代次。失效先于接纳时，迟到成功无效。没有有效绑定时不因此扫描配置或缓存。来源替换、同名冲突、执行身份变化或原授权无法核实时，撤销相应的后续资格。已经发送的 RPC 仍按原连接结算，不能转移给同名服务。

#### Scenario: Revalidate after the panel closes
- **WHEN** 面板已关闭，首个模型请求已发出，原服务配置被同名文件替换。旧检查结果晚于撤销到达
- **THEN** 原采样按冻结定义归并。已撤销资格不复活，未发送的 RPC 不执行，下一采样不再携带相应声明。已发送的 RPC 不补发

#### Scenario: Revoke after a model request was sent
- **WHEN** 已请求模型，服务目录撤销，模型返回一项原本合法的调用及内置调用
- **THEN** 按请求时目录解码，原调用得到 `mcp_definition_changed` 或 `mcp_unavailable` 而无 RPC，独立内置调用仍可按序完成，续轮去掉被撤销的声明

#### Scenario: Observe invalidation before the UI receives it
- **WHEN** 服务已经发出变更且连接边界已撤销资格，用户界面尚未收到提示，恰有待确认或待发调用
- **THEN** 以接纳顺序判定资格。失效先于答复时只关闭对应审批。已批准且 started 已确认时仍须证明同一绑定有效才可发送，不能等待同名重连

#### Scenario: Recheck before dispatching a prepared request
- **WHEN** 已有一次输入提交和预检，模型请求尚未发出时服务失效
- **THEN** 只重新计算有效声明和预算，模型未收到失效工具，用户输入与已完成的检查各出现一次

### Requirement: Execution admission and possible delivery are separate boundaries

MCP SHALL 在原生 sample、用量与完整 ready 组同批 Sync 后才准备审批。在 `allow_once` 单独 Sync 后方可接纳 started，started Sync 后才可接纳 RPC。尚未询问时无资格或预算不足均直接结算，先前允许但尚未接纳 started 时失效以 `cancelled_before_execution` 关闭。已接纳 started 后必须取得确定提交结论。最后发送接纳须在连接所有者处同时核验同一实例、定义、选择、通知代次和取消状态。能证明零发送时只结算一次未执行结果。可能已发送而无可信终态时 MUST 以不确定结果停止后续执行，在持久化健康时先结清其余调用及有序配对再提交失败。持久化或关联不确定时保留已知前缀并停写，不得自动重放。

#### Scenario: Interrupt after execution admission
- **WHEN** started 已 Sync，取消在发送接纳前获胜，另一次取消在写出部分请求后获胜
- **THEN** 前者以 `cancelled / mcp_cancelled_before_send` 确认未发送且只结算一次，后者结算为不确定并停止后续准入，两次都不重试

#### Scenario: Fail a durable admission
- **WHEN** 批准或 started 的写入无法确认
- **THEN** 不得发送 RPC，也不得把未确认事实当作可继续对话的成功证据

#### Scenario: Invalidate after dispatch without losing the reply
- **WHEN** 已接纳实际调用发送，服务随后发出变更并在原截止前返回合法的同 ID 结果
- **THEN** 原调用只结算一次，后续准入已撤销，不能用通知制造失败、改写关联或再次派发

### Requirement: Each chat owns the retirement of its services

激活实例 SHALL 独占服务资源，切换失败不得泄漏或转移连接。接纳交接后原实例退出，新实例从未连接开始。回滚、关闭或强制取消须先阻止接纳并解除在途等待，再按原提交次序收尾。超时必须保留唯一清理责任与最终结果，不能用停止等待冒充已清理。

#### Scenario: Shut down during a pending call
- **WHEN** 退出时服务阻塞，聊天的同步等待期限已到
- **THEN** 取消与退役继续完成，直到最后一个受管任务和进程回收后才确认清理，不能提前借给下一会话

### Requirement: A snapshot has exactly one retirement owner

用户确认本地范围后，宿主 SHALL 在空闲许可内采集只读快照，每次激活最多一个未启动快照候选。采集不允许下载和启动服务，接纳本地操作后最多 120 秒。等待用户审阅期间不持有调度许可。审批前须复核真实卷与资料摘要，将本次候选在连接接纳时一次转给连接所有者。取消、离开或目标变动必须撤销未消费候选。卷标、口令、清单和未批准的资料内容不得进入记录、进度或错误。

关闭 SHALL 先停止准入及使用者，再关闭句柄，核实设备与使用凭据，卸载自有卷并清理暂存，最后释放预算并报告完成。超时或卷忙不能丢弃责任。禁止按名称操作陌生设备、强制卸载无归属证明的卷或给后续实例复用。崩溃残留只能在显式管理时按私有归属与独占凭据处理，恢复会话不能重挂载。

#### Scenario: Cancel while reviewing a local snapshot
- **WHEN** 快照已完成但用户在启动前退出，稍后到达旧确认
- **THEN** 原宿主撤销候选并完成卸载。服务未启动，网络、工具调用和共享资格均未授予，已验证的离线包保持可用

#### Scenario: Retire a busy mounted view
- **WHEN** 停止时进程仍持有视图且卷忙，宿主等待已超时
- **THEN** 不发布清理完成、不释放原有预留、不转交卷。使用者退出后按真实身份完成卸载与清理，归属不明时不得擅自卸载

### Requirement: Runtime progress has no durable authority

Runtime SHALL 复用进程内事件信封和既有工具 started、terminal 顺序，为交互 MCP 提供专属数值事件 `mcp_call_progress`，使用强类型构造、严格解码和验证。`EventToolProgress` 仍只允许 Exec。新事件绑定当前 session、thread、turn，载荷只允许已开始且在途的 MCP invocation、当前数值及可选总量。单调用只保留最新值，生产者不等界面消费，取消或接纳终态先撤销进度资格并丢弃待发值。不得混入消息、令牌、工作目录、流计数、输出或退出信息。不得改变截止、审批、预算、结果、历史或 Hook。headless 不生产，意外收到须拒绝且不产生外部消息。

#### Scenario: Prevent a progress callback from resurrecting an operation
- **WHEN** UI 阻塞时进度连续到达，随后接纳终态，旧回调在下一调用开始后才运行
- **THEN** 不阻塞协议读取和持久结算，不发布过期数值或第二份终态，下一调用不继承先前进度

#### Scenario: Keep Shell and MCP progress contracts separate
- **WHEN** 将 MCP 的 invocation 放入命令进度，或在 MCP 进度中混入命令输出，或在 started 之前发出数值
- **THEN** 严格校验或运行态关联拒绝该输入，无进度展示、历史记录或 headless 消息，原有 Shell 行为不变

### Requirement: The parent owns foreground delegation and input settlement

父回合 SHALL 保留输入、取消、事件归属及最终结果提交权。前台等待期间的子进度只接受带父线程、回合、调用、子线程与单调序号的进程内 `subagent_progress`。受限载荷只含角色、阶段、按四项读取能力分类的已准入计数、已提交采样的归一化用量与已耗毫秒。进度 SHALL 按调用和子身份独立合并。每项各自限频，保留最新可用快照并公平尝试交付。仅在后一项具有已确认完成凭据、子资源已关闭且等待前项时可报告 awaiting_delivery 阶段，按真实凭据序号提供原有统计，禁止提前公布结果内容或成败。等待快照首次交接前保留为可选发送项。即使已进入控制循环出口，后续转发仍可能丢弃。有效等待期间须在原限频窗口重试同一快照，禁止新造序号、重算耗时、延迟可靠结果或等待消费确认。进度不充当持久完成。子流、用量更新、输入、原生提交、工具和回合事件均不得直接进入父事件流或覆盖父统计。子操作不得直接提交父输出。父普通续轮须等整个工具组配对后才能领取新输入。

单项停止 SHALL 由父交互控制入口核对并仅传给匹配子操作。该决定不改变父取消状态、输入队列或同伴进度，不撤销同轮后台 Hook，不为停止动作单独创建模型输入、工具输出或提交。未交接时只有目标在原调用位置的实际结论参与父结果、预算和原生配对。用户交接后原位置只接受一次回执，实际结论按 runtime/background-subagent 独立结算和交付。健康父回合按原屏障推进。父中断、额度耗尽、持久化或清理故障的原规则仍然生效。

#### Scenario: Queue input during exploration
- **WHEN** 子正在读取时用户输入新要求或请求取回
- **THEN** 只影响父队列，子任务保持原文。正常完成后父在现有安全点处理尚未取回的输入

#### Scenario: Interrupt during a mixed group
- **WHEN** 前序读取已确认，Agent 正在执行，后续工具尚未启动时用户中断父回合
- **THEN** 前序保留，停止新准入并传播取消。父仍可写且清理成功时按实际已确认结论和取消规则配对各位置。父回合不再请求模型

#### Scenario: Ignore obsolete progress
- **WHEN** 切换用户会话、父工具结果确认或等待条件解除后收到旧进度
- **THEN** 不得改写新会话、刷新已冻结结果或重启已结束的等待

#### Scenario: Do not depend on progress delivery
- **WHEN** 连续更新间隔小于 100 ms，或进度接收端一直无法读取
- **THEN** 同一调用最多每 100 ms 推送一次进度，允许丢弃全部中间快照。父工具结果与正常终态仍按原可靠路径交付，清理不等待进度消费者

#### Scenario: Separate child failure from cancellation
- **WHEN** 子独立超时，或子结果冻结后父被中断且同组还有后项
- **THEN** 前者不取消健康父回合。后者保留实际结果，未启动的后项按原顺序补取消，不再执行或请求模型

#### Scenario: Keep the other update pending
- **WHEN** 两个调用在同一限频窗口交替上报，随后前项父结果先确认
- **THEN** 前项待发进度清除，另一项正常运行快照仍按本项时限尝试发布。依赖前项的等待重试停止。相同角色或序号互不覆盖。父取消、封锁或回合结束清除所有待发快照

#### Scenario: Separate reporting from settlement
- **WHEN** 后项进入 awaiting_delivery，或者宿主未能读取该进度
- **THEN** 两种情形都只有父结果确认后才能发布该项可靠终态。headless 不输出私有快照，公开 JSONL、父用量及退出约定保持不变

#### Scenario: Recover a waiting snapshot after transient pressure
- **WHEN** 后项私有关闭完成后不再产生进度，首次交接没有接收者，随后出口占用或宿主转发丢弃，前项一直未结束
- **THEN** 可发送时仍能将等待快照交给控制循环。控制循环在后续可用窗口继续尝试相同序号和内容，每项最多每 100 ms 一次。持续拥塞允许丢失全部进度，无排队累积或额外确认

#### Scenario: Stop pending retries at the boundary
- **WHEN** 首跳仍未交接时前项已就绪，或重试期间前项终态、父取消或故障封锁已到达
- **THEN** 撤销相应等待发送或重试，不制造终态、不延误结果收集。下一批同角色、同序号不能复用上一批快照

#### Scenario: Continue a healthy mixed group after stopping one child
- **WHEN** 同一采样依次要求 Read、A、B、Grep，两项前台委派已启动。用户只停止 A，B 正常完成，父回合仍有预算
- **THEN** 保留 Read，A 与 B 各按原位置提交一次真实结论。待两项清理及结算完成后才执行 Grep。Messages 和 Responses 各自只提交一批按原调用身份配对的原生输出，父可按原规则继续采样。若后项需要审批，仍须独立通过

#### Scenario: Stop the later child without advancing the queue
- **WHEN** B 在 A 之前因用户单项停止而取得取消凭据，A 仍在运行，此时父有排队输入
- **THEN** B 可按既有规则显示等待交付，不提前展示取消结论、正文或统计之外的内容。不得越过 A 写父结果、停止 A 的进度、提前交付或退回输入。若 B 在首输入前取消而无凭据，不得生成等待快照。配对前仍可按原规则取回排队内容

#### Scenario: Preserve a completed peer and obey a later parent interrupt
- **WHEN** B 已确认成功并结束清理，用户要求停止 A 后又中断父回合，A 尚未交付
- **THEN** 在持久化和清理可确认时按序保留 A 的真实结论与 B 的成功，剩余未执行位置按父取消处理。只完成必需的配对和收尾，不再采样或另发停止结果

#### Scenario: Restore the actual prefix after a targeted stop
- **WHEN** 进程在单项停止回执后、父结果提交前退出，或在父已提交取消和同伴成功后恢复
- **THEN** 停止请求和进度都不能证明结局。按既有恢复规则核验所有缺口，有据时仅补缺失的冻结结果，确认缺证时为 `outcome_uncertain`，核验冲突或受阻时不修改父日志。已有结果不重复提交，不恢复控制资格，不重启任务或补发观察。对中断时尚未配齐的工具组，按恢复规则补齐后以失败收尾，不自动接续该回合的采样

#### Scenario: Stop the sole child or stop both independently
- **WHEN** 用户停止唯一的前台活动委派，或对同批两项先后发出各自的有效请求。各目标均在终答前被取消，父仍健康且预算充足
- **THEN** 每项仍按原位置交付一份 `subagent_cancelled`。全部子操作退出后允许执行原后缀，配对后允许父继续。不得通过统计剩余活动项推断父中断、清空队列或触发 Interrupt

#### Scenario: Keep queued progress independent of the stop acknowledgement
- **WHEN** A 已请求停止，窗口中还有 A 的普通统计和 B 的等待交付快照，父结果尚未到达
- **THEN** 回执不清空整组进度，不结束等待重试。迟到的统计只能更新对应计数，不得覆盖请求状态或恢复控制资格。仅按原父结果、整轮中断、故障或等待条件解除规则撤下相应进度

### Requirement: A handoff permits normal work before the child finishes

父回合 SHALL 在已交接调用的原生输出确认后按既有规则领取尚未取回的输入和继续普通采样。交接不提前领取输入、不放宽工具组屏障、不替代中断和失败，也不触发新采样。原调用只发布一次 `backgrounded/subagent_backgrounded` 终态，不能携带子统计或结论。其后实时活动通过宿主观察归属到原调用，不借用新回合的工具事件。

在真实输入与适用的检查、压缩、异步上下文处理完毕后，符合 runtime/background-subagent 的普通采样 SHALL 在冻结请求和采样观察前选取已就绪的结论一次。在同一有效目录、推理参数和窗口上先验证基础请求，再预检含该项的完整候选。预检不开始网络、占用采样计数或触发模型请求观察。仅新增内容引起的明确容量不足可保留待交付项并用原计划继续。其他错误不能静默忽略。确认提交后才更新实际计划、缓存身份和历史。仅按实际采用的计划进入一次模型请求观察。动态工具失效引起的重新规划、连接回退或网络失败不得再次交付。

#### Scenario: Accept queued input without waiting for a private stream
- **WHEN** 用户已经排入一条追加输入，交接已接纳但输出配对还在同步
- **THEN** 同步前仍可按原规则取回。完成后只给父线程正常处理一次。子任务内容和配置不变，父的后续请求无需等待子流

#### Scenario: Preserve an already prepared input and its obligations
- **WHEN** 本次已交付适用的 SessionStart、异步 Hook 反馈和首条输入，后台结论也已就绪
- **THEN** 不重跑检查或输入提交。在原有完整批次之后独立追加可容纳的结论，采样只记一次。Stop、异步续轮次数、原用户召回、父使用量及缺失指标按原契约处理

#### Scenario: Distinguish the immediate predecessor from prior continuations
- **WHEN** 结论在文件纠错、带真实纠正的 Stop 续轮或无调用的异步专用续轮前已就绪，之后该续轮返回了正常工具调用
- **THEN** 专用续轮保留待交付项。正常工具已配对且有剩余采样额度时，下一次普通请求重新判断资格。先前的纠错或续轮计数不能永久阻止本轮交付

#### Scenario: Keep a report after an interrupted request
- **WHEN** 报告已经加入原生历史，实际请求尚未发出即取消、服务中途断流或请求未形成完整样本
- **THEN** 父按已有失败规则收尾，不捏造成功样本。后续请求从实际已提交窗口继续，恢复不再插入一份相同的报告，不自动发起新请求
