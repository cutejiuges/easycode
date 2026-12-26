# runtime/session-status Specification

## Purpose

让交互宿主在空闲或任务运行中一次读取可信的线程状态和累计用量。明确当前线程的归属、压缩的独立计量、缺失证据和恢复边界，使观察操作不改变会话行为。

## Requirements

### Requirement: A status query returns one coherent local snapshot

当前交互宿主 SHALL 能在空闲、普通回合、工具等待、手动或自动压缩及交接中的分支摘要生成期间，通过一个带合法请求身份的内部 `query_status` 获取当前线程的已发布快照。该命令只接受请求身份，以专用构造器和准入校验限制输入。不得增设 JSON 命令入口。其他宿主、直接向通用循环提交及已关闭的宿主 MUST NOT 获得快照。查询沿用接收顺序、取消、去重和关闭边界，持有会话交接许可时仍可纯读，不消费许可或待审阅方案。

成功时 SHALL 依次交付一次 `status=accepted, disposition=queried` 接纳结果及一个同请求的 `status_snapshot`，拒绝或调用失败不发布快照。事件仅有会话和线程作用域，必须强类型构造、严格解码并校验。原始载荷和稳定编码的整个事件各自不得超过 32 KiB。请求身份由关联控制项携带。

状态 SHALL 给出当前线程身份、存在时的直接父线程、Provider、受限模型标识、普通请求工作模式、活动阶段、已捕获与后续选定的 effort、已提交普通上下文估算及窗口约束，以及本线程用量。活动与 effort 以 `runtime/effort-control` 为准。分支摘要生成属于用户单独发起的手动摘要，快照复用 `manual_compaction` 身份及 `compacting` 活动和真实阶段，交互宿主按本次申请独立标识分支用途。该活动不代表安装了新窗口。活动时窗口对应已捕获设置，空闲时对应当前选择。窗口与用量 MUST 取自同一已发布视图，缓存单独更新和流式展示不能制造跨次组合。窗口观测失败时仅该部分不可用，不得沿用旧估算或丢弃已发布用量。未配置窗口与估算未知分别表达。排队输入、生成中的输出和暂存摘要不属于已提交事实。

#### Scenario: Inspect pending settings during automatic compaction
- **WHEN** high 回合进入自动压缩，后续 effort 已选为 low，新的输入仍在排队
- **THEN** 一次查询显示当前回合正在压缩、捕获 high 及后续 low，普通请求窗口仍对应已捕获设置，压缩与队列的控制流程不变

#### Scenario: Read without consuming a handoff or review
- **WHEN** 当前交互宿主持有交接许可或有有效的 Plan 审阅邀请并发起查询
- **THEN** 仍能取到原线程的一份快照，许可和邀请保持原有效性。其他实例、直接通用提交或关闭后发起的查询均无快照

#### Scenario: Check the session lifetime at admission
- **WHEN** 查询已经送交控制循环，在接纳检查时宿主停止信号或循环的父上下文已关闭
- **THEN** 即使循环先选中了命令，仍按会话关闭处理，既不接纳查询也不发布快照

#### Scenario: Keep the previous pair until publication
- **WHEN** 工具采样已经保存，已有单独的缓存通知，控制循环尚未接收本次窗口与统计的共同发布
- **THEN** 查询仍返回上一份完整视图，接收后才同时看到新窗口和新增采样。文本增量不推进视图

#### Scenario: Isolate unavailable window metrics
- **WHEN** 切换设置后窗口观测失败，已有合法的普通采样
- **THEN** 快照给出有效模型、设置和已保存用量，窗口标为不可用，不复用旧估算，也不触发重试

#### Scenario: Refuse an ambiguous query or reply
- **WHEN** 查询带有正文、使用仍被占用的请求身份，或事件带无关目标、重复键、未知字段、null、缺失必需字段、矛盾的计量状态或超限编码
- **THEN** 无效命令被拒绝且不会发布快照，无效事件不能作为有效结果使用

### Requirement: Ordinary usage follows each committed sample exactly once

普通采样 SHALL 按当前线程的每条 `sample_usage` 计一次，包含工具调用、最终回答和 Stop 检查前提交的采样。在线成功 Sync 并完成原生 finalize 后方可发布。后续失败、阻止、取消或压缩 MUST 保留已提交的用量。不得根据流式增量、工具结果、回合成功汇总或历史显示再次增加，不能以失败回合中未提交的请求估算额外 token。

#### Scenario: Count a multi-sample turn and a later failure
- **WHEN** 一轮工具调用和最终回答分别保存 output 10 和 20，下一轮已保存 output 7 后发生断流
- **THEN** 普通采样数为 3，output 为 37，最后一次未提交请求不计入，普通失败终态保持原样

#### Scenario: Follow a Stop continuation
- **WHEN** 首份回答进入 Stop 检查，检查要求续轮，随后另一份回答成功保存并完成
- **THEN** 两份回答共计两次采样，检查本身、反馈交付和回合完成不增加计数

#### Scenario: Keep provisional usage invisible
- **WHEN** Provider 已返回用量但响应中断，或者完整结果的保存未确认或 Sync 失败
- **THEN** 查询不提前展示该次计量，写入无法确认时沿用原有停止接纳及恢复校验规则

### Requirement: Compaction accounting distinguishes results from missing evidence

压缩 SHALL 对手动和自动处理使用同一口径，独立展示成功安装的压缩、有可信观测的失败压缩两组次数及用量，以及无计量证据的失败次数。成功组依据 `compaction_completed` 的 Sync 和安装，失败组仅依据已保存的 `compaction_failed` 及其 `observed` 或 `unavailable` 状态。每个压缩身份最多计入一组一次。无证据次数 MUST NOT 当作零用量、已发出请求数或计费次数。压缩相关 Hook 和活动通知不得重复计入。

#### Scenario: Distinguish a rejected summary from an interrupted operation
- **WHEN** 手动压缩成功后，自动压缩因未缩减窗口失败且已有可信用量，另一次压缩在得到响应前终止并保存失败
- **THEN** 三类次数各为 1，成功与有观测失败的 token 分别显示，第三次只有不可用计数，普通采样数及用量保持原值

#### Scenario: Avoid double counting an installed checkpoint
- **WHEN** 完成记录已保存并安装，在 PostCompact 审查期间以及成功终态之后分别查询
- **THEN** 两次观测均只有同一份新增压缩用量，后置检查失败不移动或重复累计这个成功结果

#### Scenario: Keep the new window independent of reported zeros
- **WHEN** 已有普通采样，成功压缩明确报告五项均为 0，安装后的普通窗口仍有非零估算，随后恢复并完成一次新采样
- **THEN** 压缩后和恢复时均显示新窗口估算、原普通用量和一次成功压缩，压缩各项为已知零且无缓存比例。续写仅增加一个普通采样

#### Scenario: Exclude an unsuccessful attempt without a durable record
- **WHEN** 压缩在预检阶段被拒绝、开始记录落盘前取消，或失败通知虽有 observed 用量但未确认持久化
- **THEN** 三个压缩组的次数和数值都不变

### Requirement: Thread aggregation keeps uncertainty and bounded cost

每个非空计量组 SHALL 复用 `provider/usage-accounting` 的五项归一化指标与聚合代数。逐项 unknown 优先于任何已知值和溢出，已知零必须保留，仅有不适用项时维持不适用。没有观测与有观测但字段缺失 MUST 可区分。无 unknown 可遮蔽的整数溢出 SHALL 显式标识受影响组无法给出合计，不回绕、截断、伪造零或令合法会话无法继续。其他组及次数保持可读。

比例 SHALL 仅在组内累计的 cache_read 已知、适用输入项均已知且分母可安全相加并大于零时计算，使用累计 cache_read 除以累计 input_uncached、cache_read 和适用 cache_write 之和。不得平均逐次百分比。reasoning_output 属于 output 的细分，不能再次相加。累计值不能推断当前窗口、价格、配额或服务端总账。运行时保留的统计空间和查询成本 MUST 与历史长度无关。

两家 Provider 的缺失数字 SHALL 沿用归一化结果 unknown，不得转成零或 not_applicable。五项全未知但已核验的用量仍为一次观测。OpenAI 的 input 含 cached 分量，归一化后不得再次扣除缓存。Anthropic 写入计入适用输入分母。

#### Scenario: Distinguish missing cache writes from explicit zero
- **WHEN** 两份独立的 OpenAI 观测都报告 input 5,000、cached 3,800、output 500、reasoning 120，一份缺少写入，另一份明确写入 0
- **THEN** 各自的未缓存输入均为 1,200、输出均为 500。前者写入未知且比例不可用，后者写入为 0 且比例为 76.0%。同组合并两次后写入仍未知，比例不可用

#### Scenario: Include Anthropic cache writes
- **WHEN** Anthropic 的普通采样报告未缓存输入 20、缓存读取 60、缓存写入 20
- **THEN** 三项分别保留，缓存读取比例为 60.0%

#### Scenario: Distinguish unknown metrics from an unobserved failure
- **WHEN** 两次失败压缩分别保存已核验但五项全未知的 observed 用量与 unavailable
- **THEN** 有观测组为 1 次，五项均未知，无观测计数也为 1，任何一项均不推断为零

#### Scenario: Retain metric distinctions
- **WHEN** 两个普通采样均报告零缓存读取、写入均不适用，未缓存输入已知且总和为正，其中一次缺少推理明细
- **THEN** 读取为 0、比例为 0%、写入不适用、推理未知，总输出独立求和，未发生压缩的组显示无观测

#### Scenario: Compute a weighted cache ratio
- **WHEN** 可计输入分别为 100 和 900，缓存读取分别为 80 和 90
- **THEN** 组比例为 17%，适用输入缺失、分母为零或相加溢出时不显示确定百分比

#### Scenario: Keep a valid session on overflow
- **WHEN** 跨轮已知值合计超出 uint64，之后该指标出现 unknown
- **THEN** 溢出期间该组无虚假合计，之后按完整集合的 unknown 优先规则重新给出可得指标，在线与恢复结果一致，原始事实不变

### Requirement: Resume and branch preserve ownership without side effects

恢复 SHALL 仅在既有日志关联、所属 Provider 原生证据及压缩计量校验通过后使用已验证事实初始化统计。根线程与以 `thread_summary_forked` 起始的线程覆盖全部本地事实。存在 `thread_forked` 时只累计最后一次该标记后本段的事实。切点 `source_seq` 位于父日志，只有逐字节继承的分支才可用其界定继承范围。日志中实际包含的所有祖先段仍须通过完整校验，不打开外部父日志。切换、重启和重建不得重复累计，压缩前用量不因窗口替换丢失。中断压缩的恢复补偿只有在失败记录 Sync 成功后才计一次无观测。

若普通采样或压缩完成记录已 Sync，但本进程无法 finalize，MUST 沿用现有不可继续状态，不提前发布成功视图，不把本地失败通知计为已保存的失败。再次恢复按实际通过校验的持久化记录归类。

查询 SHALL 只读内存，禁止读取日志、工作区和配置、重新规划窗口、生成输入、推进修订、调用 Provider、工具或 Hook。除已有受控会话标识和设置外，快照不得携带提示词、原生正文、原始计量、密钥、地址、请求头或文件路径。模型标识仅可为受限名称或不可逆摘要。相同条件下检查前后及恢复续写的原生顺序、请求 canonical bytes 和相关 fingerprint MUST 等价。已有进程级 `/cache`、普通回合用量、外部 headless 输出和命令集保持不变。

#### Scenario: Recover a durable completion despite local installation failure
- **WHEN** `compaction_completed` 成功 Sync 后安装失败，本进程仅发出未持久化的失败通知，下次恢复通过完整校验
- **THEN** 恢复后该操作仅计一次成功压缩，失败组均无新增。已 Sync 但未完成 finalize 的普通采样同样由成功恢复的 `sample_usage` 计一次

#### Scenario: Restrict the displayed model before transport
- **WHEN** 模型为普通 `org/model:tag`，或含 URL、查询串、路径跳转、终端控制字符、双向控制字符或超过 512 字节
- **THEN** 常用名称可读，其余输入只产生固定长度摘要。解码拒绝直接夹带上述受限原文的快照，实际请求模型不变

#### Scenario: Switch between a root and nested branches
- **WHEN** A 已有采样和压缩，B 从 A 派生并新增一次采样，C 通过历史切点从 B 派生，然后分别恢复
- **THEN** C 初始用量为空且标明父为 B，B 只含它新增的采样，A 保留原值。继承历史仍用于上下文，查询不打开祖先日志

#### Scenario: Recover an interrupted compaction twice
- **WHEN** 第一次恢复成功补写中断压缩的失败记录，第二次再次打开同一线程
- **THEN** 两次都只计一次不可用，既无再次补写也无模型请求

#### Scenario: Resume without changing continuation
- **WHEN** 两家 Provider 各自从相同已提交历史以相同设置和输入续写，其中一路中途查询和恢复
- **THEN** 查询前后日志字节不变，续写请求满足等价要求，缓存诊断仍保留原进程作用域和恢复基线

#### Scenario: A large parent sequence cannot mask local usage

- **WHEN** A 的切点为 5000，B 的摘要分支在自己的前 50 条记录内完成一次普通采样和一次压缩，再从 B 派生 C
- **THEN** 即时查看和重启 B 都包含这两笔用量，C 的初始统计为空。A 的生成用量只属于 A

### Requirement: The current interactive host can observe status without an admission gap

只有当前交互宿主 SHALL 能以合法、独立的请求身份提交无正文、无目标的内部 `watch_status`。同一控制 owner 在一次有序接纳中确认宿主和取消边界、确定首份有效状态并建立唯一观察关系。成功后在宿主保持连接时，同一有序输出先交付一次 `status=accepted, disposition=watching`，再交付不可被合并掉的首份 `status_updated`，后续替换值沿用该观察身份。接纳时的状态及此后发生的变化之间 MUST NOT 有观察空档。拒绝或调用失败不能建立观察或产生该次更新。单次 `query_status` 仍只对应一次 `queried` 回执和一份 `status_snapshot`。

观察 SHALL 沿用 `runtime/input-control` 的身份和关闭约束。观察身份在有效期内始终占用，不能被已完成请求的有界淘汰释放。相同身份的重复命令以 `duplicate_request` 拒绝，仍可接纳期间另一合法身份的第二次登记以 `session_busy` 拒绝，均保留原观察。接纳前取消无副作用，接纳后结束登记调用不撤销观察。允许在已有交接许可下纯读，不消费许可、方案或输入，不占用输入队列或使空闲会话变忙。排空及关闭期间拒绝新登记，宿主脱离、实例退役或控制流结束时作废观察。清理 MUST NOT 等待额外取消命令、观察确认或最终空闲更新。

#### Scenario: Cover a publication immediately after registration
- **WHEN** 当前交互宿主在窗口 A 登记，紧接着发布窗口 B，此后没有用户输入
- **THEN** 先收到该请求的 watching 回执和 A，再观察到 B。若 B 在登记前已发布，首份即为 B

#### Scenario: Enforce the admission boundary
- **WHEN** 直接通用提交、其他实例或非交互宿主尝试登记，或在接纳检查时调用已取消、宿主已停止或父生命周期已结束
- **THEN** 不接纳、不产生首份或后续更新。已有合法观察不因其他请求受损，未挂载的候选也不会自行产生首份状态

#### Scenario: Keep the watch identity reserved while queries finish
- **WHEN** 已接纳登记的短调用结束，期间完成了超出近期身份保留容量的单次查询，随后以观察身份再次提交命令并以新身份再次登记
- **THEN** 分别收到 duplicate_request 和 session_busy，原观察继续交付。另一个合法身份查询状态只返回该次查询的回执和快照

#### Scenario: Preserve handoff and retirement
- **WHEN** 空闲来源持有交接许可和有效审阅邀请，观察仍有效或此时才完成登记，随后交接失败或成功
- **THEN** 观察不改变许可和邀请。失败返回健康来源时继续原观察，成功退役时清除来源观察，不转移给接管实例，不延迟原有关闭和资源释放

#### Scenario: Detach before the first snapshot is consumed
- **WHEN** 当前登记已被接纳，宿主尚未消费首份状态便退出，或控制循环已开始排空时又收到另一新身份的登记
- **THEN** 脱离后可停止向宿主投递并按原规则排空，不等待首份被确认。排空期间到达 owner 的新登记以 session_closing 拒绝，不产生新观察

### Requirement: Status updates carry a bounded complete ordinary view

`status_updated` SHALL 具有专用强类型构造、严格解码和校验。关联控制项携带观察请求身份，事件外层限合法 SessionID、ThreadID、时间及事件种类和载荷，禁止 TurnID、CompactionID、ItemID 或 CallID 等无关外层目标。原始载荷和完整稳定编码事件各自 MUST 不超过 32 KiB。每份更新独立包含受限模型标识、普通请求模式、含 Provider 家族的完整 effort 状态、窗口可用性及可用时的已提交普通窗口。活动身份仅在 effort 契约内表达。拒绝未知字段、重复键、null、缺失必需值、非法作用域、冲突的预算或活动身份。不得传递线程累计用量、任务正文、提示词、原生历史、地址、路径、密钥或请求头。

更新 SHALL 采用与单次查询相同的模型约束、窗口发布事实和 `runtime/effort-control` 语义。活动时使用捕获的普通请求设置，空闲时使用当前选择。模式确认、选择、捕获、活动身份、阶段、取消标志、实际清理和已发布窗口的有效变化均须纳入变化判断。持续有效的最终状态须可见，尚未入流的中间刷新可合并。只在同一完整状态转换结束后判断变化。观测失败仅使窗口不可用，MUST NOT 拼接旧值。压缩以已安装并发布的窗口为准，不把临时摘要、完成通知、草稿、排队输入、缓存通知或流式输出当作新窗口。

#### Scenario: Track a captured operation across cancellation and cleanup
- **WHEN** 普通回合捕获 high，后续选择 low，经历工具等待、自动摘要、取消请求、终态及延迟的实际清理
- **THEN** 可观察的活动快照始终保留所属操作的 high 和后续 low，取消标志可与阶段共存。终态只进入 finishing，完成清理后才允许展示空闲或下一操作的捕获

#### Scenario: Observe changes without a new history revision
- **WHEN** 切换普通请求模式导致窗口估算变化，或仅 effort 来源改变且选定的请求值相同
- **THEN** 即使历史修订不变也交付变化后的完整状态，不会以来源不同伪造 pending 或把新模式与旧窗口组合

#### Scenario: Keep a newer window after compact hooks
- **WHEN** 压缩安装后发布 18,000，随后 SessionStart 提交上下文并发布 22,000，最后到达的压缩完成通知仍描述 18,000
- **THEN** 最终估算保持 22,000。安装后的取消不回滚，安装前失败且没有后续发布时保留原有效窗口

#### Scenario: Remove stale estimates without losing settings
- **WHEN** 已发布的窗口从可用变成观测失败，宿主已消费此更新，随后得到了估算未知但容量已配置的新窗口
- **THEN** 前一份仅窗口不可用，仍保留模式和设置。后一份明确估算未知与配置容量，两次均不沿用以前的数字

#### Scenario: Reject malformed or identifying data
- **WHEN** 模型配置含地址或控制字符，或收到含重复键、错误身份、未知字段、矛盾预算、缺失可用性、null 或超限编码的更新
- **THEN** 构造时模型只保留与单次查询一致的安全摘要，非法更新不能作为有效状态交付，不在错误中回显原文

### Requirement: Passive updates converge without competing with required results

首份之后，观察 SHALL 仅对语义变化产生更新，在现有有界输出流之外至多保留一份最新待发完整状态。只允许合并尚未入流的后续被动状态。原有回执、审批、输入结算、工具结果、终态和已入流项目的顺序与交付义务 MUST 保留。正常消费恢复且会话仍有效时，即使不再发生变化或输入，也须交付最终有效值。退出时允许作废尚未入流的被动刷新，按原宿主脱离规则排空控制流。

观察 SHALL 只读内存，保留空间和单次投影成本不随历史长度增加。禁止轮询、额外历史遍历、窗口重算、按文本或推理分片构造状态、推进修订、调用模型、Hook 或工具。外部 headless 命令和输出、权限、存储、Provider 原生顺序、请求 canonical bytes 及缓存 fingerprint MUST 保持原契约。

#### Scenario: Converge after a slow consumer
- **WHEN** 首份 A 已入流，输出背压期间依次产生尚未入流的 B、C、D，之后恢复消费
- **THEN** 待发状态不超过一份，无需按键即可观察 D。相邻重复的同一语义值不产生新更新

#### Scenario: Restore an identical idle value after an early failure
- **WHEN** 宿主已观察到空闲 A，随后收到启动控制消息。工作在首次输入提交前失败，活动状态 B 尚未入流，真实清理后回到与先前相同的 A
- **THEN** 允许合并中间刷新，但必须在清理后交付一次最终 A。宿主无需按键或等下一回合就能重新显示正确的空闲状态

#### Scenario: Shut down with a full output stream
- **WHEN** 有待发刷新和正在收口的回合，宿主停止消费并请求关闭
- **THEN** 被动刷新不阻挡脱离和排空，原有回合持久化、唯一终态、清理与最终关闭完成条件保持

#### Scenario: Preserve provider continuation across observation
- **WHEN** 两家协议分别以相同输入和已提交历史比较无观察、开启观察和中途恢复续写，并改变同一响应的增量分片数
- **THEN** 分片不产生额外状态构造或规划，观察没有额外请求、日志写入或工具执行，续写的原生顺序、请求 canonical bytes 和相关 fingerprint 分别等价，外部宿主无观察入口或输出

### Requirement: Fork summary accounting follows the source terminal

交互宿主的线程统计 SHALL 另列分支摘要的有观测组和无证据次数。源侧每个已 Sync 的 `fork_summary_finished` 恰入其中一组一次。有观测组使用同一线程聚合和五项状态规则，含有可信观测的失败或取消。无证据表示无可核验的用量，不能推断无成本或实际请求次数。两组与普通采样及三类切窗压缩统计互斥。复用已安装摘要、导入、撤销发布、目标恢复与反复查询均不产生操作计量。成功终态同步后仅推进用量事实，窗口仍指向同一已提交修订。不得新增摘要正文或原始计量到事件、常驻行或诊断。

#### Scenario: The meter follows the terminal even when the user cancels

- **WHEN** 源生成已保存观测，用户在授权页取消，再次查询并恢复
- **THEN** 分支摘要有观测组保持一次，已安装压缩组不变。若源在开始后中断，只有恢复确认写入中断终态才增加一次无证据计数
