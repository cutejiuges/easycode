# extension/pre-compact-hooks Specification

## Purpose

在手动与自动会话压缩向模型请求摘要前，为用户提供受限的本地检查。用户可以授权检查阻止本次压缩，或为交接摘要提供工作区重点，并在取消、失败和恢复时保留可验证的压缩边界。

## Requirements

### Requirement: PreCompact matches a frozen compaction trigger

系统 SHALL 从本次压缩冻结的同一操作快照选择 `PreCompact` 命令声明，使用最后成功发布的用户、项目及已接纳原生插件来源。group 的 `matcher` MUST 是单一字面值 `manual`、`auto` 或 `*`。`*` 匹配两种压缩触发，空值、组合表达式、大小写别名和正则 MUST 拒绝。同步声明的 `feedback` SHALL 为 `none` 或 `model`，异步声明只允许 `none`，省略等同 `none`。按用户、项目、插件 ID 的 ASCII 顺序及各自声明数组顺序匹配一次，排除本实例明确停用的声明。每次匹配上限 8 项按同步与异步合计，适用共享每来源 32 项、合计 64 项及来源内唯一 ID 上限。配置和授权的变更不得替换已冻结的操作快照。

只有基础纯预检接纳并冻结本次压缩身份、来源和作用域后 SHALL 选择匹配项。合法来源无匹配时 MUST 沿用原有摘要路径，零检查、零审查、零摘要请求字节差异。用户或项目配置无效，或匹配超限且包含同步门禁时，MUST 持久化无尝试的阻止结论，以 `hook_config_invalid` 停止本次压缩，不以另一合法来源部分放行或推断无匹配。合法配置只有异步观察且匹配超限时整组跳过，报告 `hook_match_limit`，不阻止本次压缩。该门禁独立于工具 Hook、Stop 及普通采样。

#### Scenario: Select only the current trigger

- **WHEN** 用户配置 `manual`，项目按顺序配置 `auto` 和 `*`，自动阈值接纳本次压缩
- **THEN** 只选择项目 `auto` 和 `*`，在审查通过后按声明顺序各运行一次

#### Scenario: Keep nonmatching compaction identical

- **WHEN** 配置只匹配 `manual`，且自动压缩合法接纳
- **THEN** 不生成检查尝试或信任请求，发送与无 Hook 配置相同的 canonical 摘要请求

#### Scenario: Reject invalid source or more than eight matches

- **WHEN** 用户或项目来源损坏，或同一次压缩有同步声明且同步及异步匹配合计超过八项
- **THEN** 零脚本、零摘要网络调用、不安装候选窗口，不用剩余合法声明部分放行

#### Scenario: Skip excessive background checks without blocking the summary

- **WHEN** 合法来源匹配九条异步 PreCompact 且没有同步声明
- **THEN** 跳过全部九项，不创建同步计划或独立运行记录，摘要请求仍按原有规则接纳

#### Scenario: Freeze the published sources for a single operation

- **WHEN** 项目命令已在本实例停用，用户与两个已接纳的原生插件同时匹配本次手动压缩，运行期间磁盘又有变化
- **THEN** 按已发布快照选取用户和两个插件的命令，保留每一来源的实际身份与顺序。磁盘变化不改变本次审查、执行或摘要请求

### Requirement: All matching declarations are trusted before execution

每项信任 SHALL 依 `extension/command-hooks` 绑定当前激活实例、workspace、事件、用户或项目或具体插件来源及 revision、声明与命令身份、匹配范围、执行模式、披露策略和受限执行环境。可使用空闲预审的有效授权。同步声明在真实触发时的审查请求及响应 MUST 另外绑定当前 session/thread、真实 compaction ID 与作用域、计划摘要及声明。手动目标无 TurnID，自动目标使用当前真实 TurnID 和采样下标。任何已有工具/Stop 信任、已完成或错误作用域响应 MUST 无法授权本次检查。全部同步匹配项先通过有效信任再启动本次同步检查。非交互同步匹配 SHALL 以 `hook_trust_required` 停止本次压缩，在本次 Hook 执行前检、审查和启动之前收口。先前已观察的平台能力不得覆盖该分类。交互同步路径在平台和安全执行能力不可用时 MUST 在审查前失败。异步项只使用事先明确给予的本实例预审信任，未获准时跳过，不触发询问或阻断摘要。

预审及真实触发审查 MUST 说明 matcher 的全部授权范围和本地命令会收到的数据。真实触发另显示本次实际 trigger。匹配 `*` 时，即使本次是 `auto`，仍须说明同一信任将适用于后续 `manual`，两种 feedback 模式下命令均可读取 `/compact` 用户重点。本次自动触发不包含该重点。`manual` 和 `*` 的审查还须说明信任适用于跨 Provider 分支的源端摘要生成，该操作不含用户重点，持有交接许可时不再询问信任。同步 model 还须说明合格的脚本重点会提交给源摘要 Provider，生成内容可能复述这些资料。只有用户另行审阅并授权保存的摘要才能供目标服务后续使用。

同步进程 SHALL 复用共享只读、禁网、最小环境的命令执行和清理契约，串行执行稳定顺序的连续前缀。本次压缩检查的进程阶段总执行额度至多 30 秒，单项期限不超过声明超时及剩余额度。信任等待和之后的 Provider 请求独立于该额度。到达执行期限后仍须完成进程组、Wait 和流清理。取消 SHALL 停止未准入后缀并等待当前已接收命令及双流实际清理，未准入项不得伪造 started 或 timeout。

#### Scenario: Later denial prevents all matching scripts

- **WHEN** 第一个同步项获得会话信任，但用户拒绝第二个同步项
- **THEN** 本次压缩失败关闭，两个脚本都不启动，不请求摘要，活动窗口保持旧提交状态

#### Scenario: Isolate response targets

- **WHEN** 旧 compaction ID、另一作用域、另一声明或工具/Stop 目标的响应到达
- **THEN** 授权和执行次数不变，手动检查不接受伪造的 TurnID

#### Scenario: Stop the remainder when process budget is exhausted

- **WHEN** 第一个已信任命令用尽本次检查的进程额度，第二项还未启动
- **THEN** 零新增进程，保留已确认前缀，按已知额度耗尽收口且不发摘要请求

#### Scenario: Explain the manual scope of an automatic wildcard review

- **WHEN** 一条 `*` 声明首次匹配自动压缩，用户进入本次真实信任审查
- **THEN** 同时显示本次为自动触发、本次不含用户重点及未来手动匹配时的明文披露。仅解释当前自动输入而遗漏手动范围时不得完成授权

### Requirement: PreCompact wire exposes only scoped input and bounded control

stdin MUST 是共享输入上限内的严格 UTF-8 JSON。它 SHALL 包含 `hook_event_name: PreCompact`、`session_id`、`thread_id`、真实 `compaction_id`、当前规范 `cwd`、`trigger` 及 `custom_instructions`。`custom_instructions` 只包含本次基础预检冻结的规范用户指令，空指令为 JSON `null`。`manual` MUST 不含 turn/sample 字段。`auto` MUST 含实际 `turn_id` 和 `sample_index`。系统 SHALL 为所有声明提供相同的原始用户指令，不把前一条 Hook 的输出放进下一条 stdin。MUST NOT 发送 transcript 路径、摘要历史、Provider 原生或推理内容、待提交输入、工具参数或凭据。

stdout/stderr SHALL 分别按共享 16 KiB 限额捕获。以下控制和摘要重点仅适用于同步声明。限额未超且进程清理确定时，exit 0 的空白、严格空对象 `{}` 或 `{ "continue": true }` 允许继续且不添加内容。只有单字段 `{ "continue": false }` 明确阻止压缩。继续分支可包含 `hookSpecificOutput` 对象，`continue` 可显式为 `true` 或省略。该对象完整字段必须为 `hookEventName: PreCompact` 与非空 UTF-8 `summaryInstructions`，只在声明为 `feedback: model` 时可进入接纳。普通非零退出（包括 2）、格式错误、未知字段（包括 `stopReason` 和 `decision`）、重复字段、纯文本、错误事件、`null`、尾随值、阻止与反馈混合及未经允许的披露 MUST 使本次压缩失败。清理不确定优先于取消，取消优先于超时，超时优先于流失败/超限，流失败/超限优先于退出码与 exit 0 解析。

#### Scenario: Pass the same scoped manual input to each declaration

- **WHEN** 用户以非空 `/compact` 重点触发两条匹配声明，第一个提供合法摘要重点
- **THEN** 双方收到同一规范用户重点和真实压缩身份，第二项不收到第一项的结果，手动输入无 turn/sample 字段

#### Scenario: Keep pending input out of automatic hook input

- **WHEN** 轮到一条带文件附件的待提交用户输入，阈值决定先自动压缩
- **THEN** Hook 只接收真实自动作用域和 `custom_instructions: null`，没有待提交输入、附件或上次会话文本

#### Scenario: Distinguish explicit block from exit failures

- **WHEN** exit 0 返回 `continue:false`，或另一次命令在 exit 2 下返回相同 stdout
- **THEN** 前者记录明确阻止，后者记录退出失败，二者均无摘要请求或新窗口

#### Scenario: Stop the checked sequence on explicit block

- **WHEN** 三项声明均已获得信任，第一项继续，第二项以 exit 0 返回 `continue:false`
- **THEN** 第三项未准入，当前操作记录 `hook_denied`，无摘要请求。若第二项同时携带 `stopReason`，则按 `hook_failed` 关闭且隐藏自由文本

#### Scenario: Reject unsupported feedback

- **WHEN** 同步声明为 `none` 仍返回摘要重点，或任一同步声明返回纯文本、重复字段或混合阻止和摘要重点
- **THEN** 拒绝该输出、不发布正文、不产生摘要请求、不启用任何其他 Hook 的输出语义

### Requirement: Accepted summary instructions are bounded and ephemeral

每条已授权且成功接纳的同步 `summaryInstructions` SHALL 经首尾空白规范化并受 4 KiB UTF-8 上限。组合后的规范用户指令在前，Hook 输出在后，内容按执行顺序以固定空行分隔。完整组合含分隔符 MUST 最多 16 KiB。空用户指令不生成空前缀。组合超限 MUST 以 `compaction_budget_exceeded` 停止本次压缩，不静默截断、部分合并或发送原请求作为替代。

只有所有同步匹配项结果允许继续，且以同一冻结来源、历史、推理与输出配置通过完整摘要预算重新预检后，组合指令 SHALL 成为本次摘要请求的额外关注点。已接纳文本只发给该摘要请求，不形成普通用户消息、新普通采样输入、Tool 调用、授权、稳定缓存前缀或目录来源。生成的摘要仍可能包含获授权提交的资料。切换窗口的压缩将摘要保存在 checkpoint。独立分支摘要只在用户另行授权后作为目标历史参考保存，不能另附脚本重点或源 checkpoint。

异步声明及同步 `feedback: none` 声明 MUST 不向模型披露脚本输出。原始双流、自由文本、已解析或组合的指令正文 MUST NOT 直接写入 Session、诊断、错误、artifact、界面或 headless。检查事实仅保留验证所需的身份、状态、字节长度、摘要和有界计数。摘要模型生成的 checkpoint 不用于重建 Hook 原输出。

#### Scenario: Reveal accepted context only in the summary request

- **WHEN** 受信任的 model 声明返回有界合法重点，且完整请求通过预算
- **THEN** 两家 Provider 的摘要请求各按同一顺序附带重点，普通请求和稳定缓存前缀不直接附带此输入，检查事件和 Session 检查记录不含其正文

#### Scenario: Recheck the actual expanded request

- **WHEN** 基础请求预算通过，但新增重点的实际编码超出摘要请求预算
- **THEN** 以确定预算错误关闭压缩，零摘要网络调用，旧窗口仍有效

### Requirement: PreCompact facts close once without replaying effects

匹配的同步压缩检查 SHALL 由当前 compaction ID、作用域、已验证来源和冻结声明计划统一关联。计划及每次执行准入 MUST 在进程启动前 Sync。检查结果和唯一决定 MUST 按执行前缀顺序保存，摘要调用只在完整允许决定已 Sync 且最终请求预检通过后开始。网络准入前 MUST 再次观察取消。若取消先于网络准入，已持久化的允许决定仍保留，零摘要请求。切窗压缩以 `compaction_cancelled` 收口，独立分支摘要以 `cancelled` 收口。Hook 阻止、失败、取消或预算拒绝 MUST 通过对应操作的唯一失败或取消终态收口，不能安装新窗口或撤销已提交用户、工具或 Stop 事实。写入结果不确定时沿用 poisoned 和资源所有权收口。

同步门禁失败时两种操作的终态 SHALL 按对应的安全失败分类发布 `hook_config_invalid`、`hook_trust_required`、`hook_trust_denied`、`hook_denied` 或 `hook_failed`。取消与摘要预算沿用既有压缩失败分类。更细的检查原因只以有界内部 Hook code 保存或展示。

恢复 SHALL 只从验证通过的已提交压缩与检查事实构成安全结果，不重启脚本、不恢复授权、不重新读取 Hook 文件重建旧输出、不补发旧摘要请求。成功切换窗口的压缩使用既有原生 checkpoint。

独立分支摘要在 `fork_summary_started` 成功 Sync 后沿用相同检查事实与决定顺序，合法配置下无需同步门禁或同步决定已允许，且最终请求预检通过后，才允许发起请求。它以 `fork_summary_finished` 唯一收口，生成成功时源端只保留正文哈希、已观测用量及其有界计量来源证据，不写生成正文、不安装 checkpoint、不触发 PostCompact 或 SessionStart(compact)。恢复时已有终态不补写，合法未闭合的分支摘要只补 `interrupted`，不推断进程通过或补造缺失的同步检查结果。两种未完成操作均保持原窗口。

#### Scenario: Recover a crash after hook admission

- **WHEN** 进程在检查准入 Sync 后、确定结果尚未提交时退出
- **THEN** 恢复验证已有前缀后以必要的本地失败事实收口，零旧 Hook 或摘要网络调用，重复恢复不重复补偿

#### Scenario: 分支摘要生成前已明确阻止

- **WHEN** 源端独立生成已保存开始记录，受信的同步声明明确阻止
- **THEN** 按序保存检查结果和拒绝决定，再以 `failed` 和 `hook_denied` 关闭本次生成。零摘要请求，无摘要审阅或分支创建，源窗口保持不变

#### Scenario: 分支摘要检查中断后恢复

- **WHEN** 源日志在同步命令准入后或通过决定保存后中断，缺少分支摘要终态
- **THEN** 恢复只为本次生成补一次 `interrupted`，不补同步检查、授权或用量，不请求摘要。再次恢复不重复结算

### Requirement: Background PreCompact observes the admitted summary without controlling it

同一压缩的同步计划 SHALL 只包含同步声明。仅有异步匹配时使用 `pre_compact=none`，不伪造同步计划、准入或决定。只有本次 `compaction_started` 或 `fork_summary_started` 已 Sync、无需同步门禁或同步通过决定已 Sync、最终摘要预算通过且操作尚未取消，才可在实际摘要调用前的安全点为本次预审通过的异步 PreCompact 提供一次派发机会。原始输入和真实作用域在本次压缩冻结，不能使用合并后的摘要重点。模型传输回退或请求重试不重复触发该事件。

异步 PreCompact SHALL 仅在上述窗口内立即取得空闲执行名额并确认独立的 `hook_run_started` 已 Sync 后才可执行。没有空闲名额时即使普通队列尚有空间也跳过。接纳前须复核本次压缩身份、允许决定、取消状态与请求阶段。窗口已过、目标失效或取消先获接纳时同样跳过。跳过只报告安全原因，零进程、零 started、零 finished，不等待、不延后排队、不在下一次摘要或传输重试时补跑。已接纳后遇取消则保留真实准入事实，沿 `extension/async-hooks` 取消和结算。

在此窗口，`session/jsonl-store` 仅允许新增本次异步 PreCompact 的独立准入记录。摘要的 PreModelRequest、PostModelRequest 无论执行模式都只有实例内状态，不写入 journal。异步 PreCompact 结果须延后至该次压缩及其适用的连续后置和激活链结束后结算。独立分支摘要在 `fork_summary_finished` 成功 Sync 后才能由同一操作所有者结算其异步检查，先到的完成通知保持待结算，不能触发空闲写入。进入正文审阅或释放交接许可前 MUST 停止本次新增接纳，取消仍在运行的检查并确认所有关联进程清理和必要写入的结果。恢复时先收口未完成的生成，再按原准入身份结算未关闭的独立运行。发出请求前必须重新检查取消，不等后台脚本完成。后台跳过、检查退出、超时、输出和任何控制字段均不能阻止摘要、追加重点或改变已保存的决定与 checkpoint。不能确认持久化或资源清理时仍按原故障规则停止接纳。恢复只结算真实前缀，不启动脚本。

#### Scenario: Dispatch only after a successful gate

- **WHEN** 手动压缩同时匹配同步 model 及异步观察声明，同步脚本已提供摘要重点且最终预算通过
- **THEN** 同步决定先保存，异步项在摘要调用前取得一次准入机会，其 stdin 只含原用户重点。即使后台尚未完成也可请求摘要，异步返回的 `continue:false` 或摘要重点不改变决定或请求
- **THEN** 若同步检查拒绝、预算未通过或派发前已取消，本次异步检查零准入、零进程

#### Scenario: Miss the pre-request window without queuing a late observer

- **WHEN** 异步 PreCompact 的准入窗口内四个执行名额均忙但队列仍有空间，或已错过本次摘要调用前的接纳点
- **THEN** 该项跳过，不写运行记录、不等待空位，摘要继续按原条件发送。空位稍后释放或 Provider 回退时不补跑该项

#### Scenario: Preserve a protected compaction interval

- **WHEN** 只匹配已预审的异步 PreCompact，命令在摘要期间完成，安装成功后需依次运行同步 PostCompact 和 SessionStart
- **THEN** 不创建同步 PreCompact 计划。独立完成记录在连续链结束后才写入，不插入 checkpoint 与其后续同步计划之间，检查不消耗同步执行额度

#### Scenario: 分支摘要等待关联后台检查收尾

- **WHEN** 已预审的异步 PreCompact 在独立摘要发送前获准运行，生成结束时其进程仍未退出
- **THEN** 启动记录已先于命令保存，命令没有拖延摘要请求。生成终态先于独立结束记录，确认清理及结算前不开放审阅、不释放许可，不向目标交付检查结果

### Requirement: 分支摘要生成仅使用源会话已有的信任

交接许可本身 MUST NOT 触发检查。用户明确选择在源服务生成分支摘要，且本次许可内的独立操作通过基础预检后，系统 SHALL 以源线程、新的 CompactionID 和 `manual` 作用域执行本规格的完整前置门禁。沿用同一冻结来源、匹配顺序、数量上限、输入与输出约束和预算复核。`manual` 和 `*` 声明适用，`auto` 不适用。各项输入的 `custom_instructions` 均为 JSON `null`，没有普通回合、采样下标、目标服务信息或目标线程标识。仅本地复用已验证摘要、审阅、发布和恢复均不得据此触发检查。

源会话 SHALL 在计划已 Sync、平台和输入前检通过后按冻结顺序核对全部同步声明，仅可使用当前激活实例已有的精确信任。以首个未获信任的声明决定终态。缺少有效决定时使用 `hook_trust_required`，已有明确拒绝时使用 `hook_trust_denied`。两者均不运行任何本次命令、不请求摘要，不在交接中询问、修改或转移信任。空闲预审和普通压缩时取得的有效决定均按相同绑定核对。全体同步项获信任后仍须执行实际门禁，检查通过不授予摘要转移权。

#### Scenario: 独立生成只匹配手动范围

- **WHEN** 同一快照有受信的 `manual`、`auto` 与 `*` 同步声明，用户选择生成分支摘要
- **THEN** 只按既有顺序运行 `manual` 与 `*`。两项收到相同的源端手动身份和空用户重点，经授权的同步重点仅供本次源请求，完整预算不通过时零网络

#### Scenario: 不以交接许可或部分信任放行

- **WHEN** 第一条同步声明已受信，第二条尚无有效决定或已被用户拒绝
- **THEN** 两种情况分别以 `hook_trust_required` 或 `hook_trust_denied` 结束，零脚本、零网络，无现场信任请求。旧回执与分支创建确认均不能补授信任
