## MODIFIED Requirements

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

Runtime SHALL 在最终候选进入实际询问边界时按 extension/permission-request-hooks 先结算同步 PermissionRequest。只有仍需人工决定的交互式 ask 才产生强类型 `tool_approval_requested` RuntimeEvent。event必须携带稳定Session/thread/turn identity、request与invocation identity、capability、candidate fingerprint、相对目标、封闭的有界presentation、reason和内核提供的decisions；Patch/Write overwrite使用完整diff，Write create使用完整新内容或全新增diff并列出父目录。除了必要的批准展示，不得另带完整base/final快照、Provider wire、workspace绝对路径、secret或可执行回调。

发布event后，Runtime SHALL保持当前turn活跃并等待关联response、interrupt或shutdown，不建立下一Provider sample，也不启动该Patch/Write或后续调用。event只是宿主投影，不得替代Session approval fact；同一request最多发布一个活动提示。response收口后Runtime可发布不含敏感正文的`tool_approval_resolved`事件，使宿主从overlay转回streaming状态。

presentation MUST 区分 Patch、Write create 和 Write overwrite，具有专属 typed constructor、strict decoder 和 validator；混合字段/错误操作与 capability 组合失败关闭。事件只消费已经冻结的展示，不触发文件读取。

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

## ADDED Requirements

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
