# provider/transcript-projection Specification

## Purpose
定义双 Provider 原生历史到宿主会话记录的单向只读展示投影，使文本、用户追加与工具调用保持真实顺序，恢复后能够重建同一活动位置，同时不泄漏原生私有内容或改变请求与缓存。

## Requirements

### Requirement: Transcript projection preserves ordered text and tool anchors

两家 Provider SHALL 从已提交 native history 返回强类型用户文本、assistant 文本、独立推理项、工具调用锚点及具有独立来源的 Stop 反馈、SessionStart、已交付异步上下文、后台委派结果上下文及附属于真实输入的同步检查条目，保持 native entry 和内部 item/block 顺序。推理只含 provider/reasoning-display 白名单正文或无正文 unavailable。OpenAI 非空 summary_text parts 保留原序和空白，两个 LF 分隔，零字节段不加分隔，不改变原生 parts。文本 MUST 原样保留空格与换行，用户关联保留 InputID，调用锚点与当前 thread ready fact 唯一对应。推理/text/call/text 不得被合并重排，位置不依赖时间、宽度、完成顺序或正文匹配。

宿主主线模式 SHALL 在排除推理项、SessionStart、异步上下文、后台委派结果上下文及同步检查附件详情项后，默认取最近最多 50 项。显式浏览时可请求当前可见主线的最早一页，或用原生游标向任一方向读取相邻主线项，每次最多 50 项。详情模式包含这些独立条目并按全部逻辑项翻页。两个模式各自保持同一原生 cursor 的顺序和明确模式，主线窗口预算只计该模式的可见项。正文范围读取 SHALL 与完整展示字节语义一致，不为每页重新拼接全部 summary parts。

#### Scenario: Project interleaved sample content
- **WHEN** sample 依次保存推理 R、文本 A、调用 C、文本 B
- **THEN** detail 保留 R/A/C/B，main 保留 A/C/B，结果更新或阅读不移动 cursor

#### Scenario: Preserve same-turn steering
- **WHEN** 同 turn 的工具 outputs 后保存追加输入，再保存后续 sample
- **THEN** 输入以原 InputID 位于两次 sample 之间，不误判新 turn 或合并前序输入

#### Scenario: Reject mismatched anchors
- **WHEN** call 锚点与 ready facts 的身份、能力、数量或次序不符
- **THEN** 拒绝整份投影，不按时间或名称猜测配对

#### Scenario: Filter before limiting the main window
- **WHEN** 最近历史含超过 50 个推理项及多条普通回答/工具项
- **THEN** main 的 50 项窗口按主线可见项计算，detail 仍能按真实 cursor 翻到推理，无伪造或重编号

hook_feedback SHALL 位于真实 native cursor，保持候选答复/反馈/可选真实纠正/续答的提交顺序，不使用用户 InputID 或伪工具锚点。仅显示已授权且 durable 的规范正文，不包含原始脚本双流。live committed 与 restored 必须同源同 cursor，压缩及详情分页不重编号原历史。现有窗口/正文页预算继续适用。continued 决定只产生待交付检查状态，不制造 native cursor。一记录或三记录交付 Sync/finalize 后才按实际 native entries 发布反馈及真实输入 cursor，不能重用 sample cursor 或把用户纠正合并进 Hook 条目。

#### Scenario: Render a checked continuation consistently
- **WHEN** 模型先答复、Stop 反馈与真实纠正同批被提交、模型再答复，随后重启恢复
- **THEN** live/restored 均保留答复/Hook/user/续答同一顺序、来源、正文与 cursor。recall 只包含真实用户纠正，不包含 Hook 正文

#### Scenario: Keep repeated answers at separate cursors
- **WHEN** 两次候选答复文本恰好相同而中间有 Hook 反馈
- **THEN** 保留两个原生位置，不按文本相等合并或替换旧答复

SessionStart SHALL 在 Ctrl+O 产生独立有界详情摘要行。用户明确读取该条目时，复用现有有界正文范围读取返回实际保存的规范文本。位置 SHALL 使用持有 native envelope 的关闭事实真实 seq 和原生 item 下标。startup/resume 项在同批真实用户输入之前，compact 项紧随实际 checkpoint 边界并位于其后原生输入、工具续写或 Stop 交付之前。手动压缩按真实 CompactionID/scope 标识，自动压缩保留真实 scope。两种来源均不占用户召回身份、Stop sample 次序或工具锚点。摘要行只携带有界来源和安全统计，宿主按既有终端安全规则转义正文副本。

#### Scenario: Read an authorized compact context detail
- **WHEN** 用户查看带有 compact 上下文的成功压缩，随后在 Ctrl+O 定位该项并读取正文
- **THEN** 详情列表按实际 seq 显示摘要边界和独立来源行，已授权正文按实际保存字节语义分页。主线和用户召回不出现该正文

#### Scenario: Keep identical bodies at distinct positions
- **WHEN** compact 和 startup/resume 的两个上下文具有相同正文并分别提交
- **THEN** 详情分别锚定两条实际关闭事实的位置与来源，读取不按正文相等合并或重编号

已提交的 subagent_result_context SHALL 使用真实提交序号和原生位置提供独立的详情来源与有界读取，不占用户输入、工具锚点或新的主线行。原调用的交接与本地结算共用原锚点。结算只更新该行的详情版本，不能生成新的原生位置。报告加入历史后，独立详情与原调用可以按来源对应，二者各自使用真实游标。已提交的 async_hook_context SHALL 以真实增量 seq 和原生位置展示独立详情，不伪造 InputID 或工具锚点。同步 UserPromptSubmit 附件按所属真实用户输入及原生内容位置分别标明来源，主线和召回只保留用户原文。同步 PreToolUse 正文仅投影到对应的工具输出详情。未获准、未投递、原始脚本流或诊断不形成模型正文条目。

#### Scenario: Distinguish the same text across three origins
- **WHEN** 同一段文字分别作为异步结果、真实用户输入及该输入的同步检查附件提交
- **THEN** 主线和召回只含一次真实原文，详情按提交位置区分三种来源，翻页不按文字去重或重排

#### Scenario: Read adjacent filtered ranges in either direction
- **WHEN** 同一原生记录包含多个逻辑项，在指定已提交上界以内，按主线游标请求较早或较新的一页
- **THEN** 先按模式和上界限定可见集合，再按完整序号及项下标排除边界本身，返回该方向最近的指定数量，两个方向均按从新到旧返回
- **THEN** 可继续向较早方向读取的标志只表示存在更早项，不能据此断言是否有更新项，边缘可返回合法空页

#### Scenario: Read the beginning without walking all intermediate pages
- **WHEN** 显式请求当前挂载、当前提交上界内最早的主线范围，前方有详情专属记录及可见压缩边界
- **THEN** 经过相同过滤后直接选择最早的指定数量，按从新到旧返回。默认未指定位置仍取最新一页。首段选择与相邻方向或游标冲突时拒绝，不改变详情的现有查询语义
- **THEN** 没有获准主线内容时返回合法空页。首段没有更早记录并不意味着没有后续记录。查询不重扫全部历史或访问来源线程

#### Scenario: Preserve authorization and native order across boundaries
- **WHEN** 用户跨压缩边界阅读当前挂载可见历史，再在相同已提交历史上恢复并继续请求
- **THEN** 主线仅含已授权主线项及其真实边界，不将详情专属正文、来源线程输出或未提交项并入历史页
- **THEN** 浏览不改变 Provider 请求 canonical bytes、原生项顺序与 fingerprint，不生成新游标、持久记录或模型交互

#### Scenario: Inspect an agent result after scrolling and recovery
- **WHEN** 原工具行已经离开主线窗口，另一回合提交独立结论上下文，用户从 Ctrl+O 先后查看两处并重新恢复
- **THEN** 原调用保持唯一且原游标不变，后续交付详情能定位到对应的真实原生条目。待交付阶段没有伪造的原生位置，恢复后的顺序和正文相同

#### Scenario: Keep a result addressable across equal text and closed turns
- **WHEN** 原调用不在最近一页，后续回合存在同名调用或与报告相同的文字，当前尚有本地结算待送入上下文
- **THEN** 从原调用身份可以定位该行及冻结结论，页大小与顺序不变。已提交报告出现后只有它获得新的原生位置。定位不依靠当前活动回合、正文搜索、加载全部历史或打开子日志

### Requirement: Transcript projection excludes private data and has no effects

投影 SHALL 是独立、纯内存快照；只有明确允许的 thinking/summary 文字可进入独立推理值。signature、redacted data、encrypted content、raw reasoning/content、phase、Provider ID、原始 JSON 和未知扩展 MUST NOT 暴露。unavailable 禁止正文；SemanticHistoryView 完全排除推理，文本估算/Hook 等消费者不获得新内容。投影不得改写 native、Session、请求或工具授权，返回集合的修改不得影响其他视图或会话。

#### Scenario: Preserve native continuation
- **WHEN** 相同历史被反复投影、阅读或修改返回副本
- **THEN** 后续请求 canonical bytes、native 顺序和 fingerprint 不变，展示仅含白名单值

#### Scenario: Keep semantic consumers private
- **WHEN** 同一历史分别生成 transcript 与文本语义视图
- **THEN** 只有 transcript 含允许推理，语义历史和摘要请求不被展示派生值扩充

### Requirement: Live committed projection matches restored transcript

成功 sample SHALL 以相同 native 投影生成 live committed 与 restored 内容，包含准确来源、文字和 unavailable。活动 `{turn,sample,block}` SHALL 通过经过验证的纯内存绑定连接 `{sequence,item}`，不依赖正文相等、最新列表是否保留目标或工具 ready facts。streaming 推理/文本与 block Completed 均不证明已保存；只有真实提交结果才能解析保存状态。

成功提交后临时范围恰好替换一次；提交结果不确定时 MUST 明示未知，恢复以严格验证的实际事实为准，不推断记录必定不存在。partial tool arguments 仍不得产生 ready、审批或执行；先前已提交用户输入和 sample 保留。未提交失败内容不得伪造恢复历史。

启动与恢复 SHALL 完整核对 native 与 tool facts 的锚定。实时 commit SHALL 仅投影此次已提交原生条目及其相关事实，原子更新受影响的条目和索引。不可见原生条目仍按真实 ordinal 推进，复合 Stop、SessionStart 首轮及携带异步上下文的三种批次分别按实际原子提交发布。已有条目的 cursor 和正文不会因追加或计划归并而重算或重编号。当前工具事实错配的拒绝同样覆盖无界面宿主。

#### Scenario: Finalize streamed text without duplication
- **WHEN** 推理和文本 sample 成功 Sync/finalize
- **THEN** 按真实映射替换临时范围，恢复后内容和 cursor 相同，无重复

#### Scenario: Disconnect during arguments
- **WHEN** 工具参数未完整时断线且 sample 未进入提交
- **THEN** 不展示 ready/执行，本 sample 明确未保存，先前 durable 输入与结果保留

#### Scenario: Commit a selection outside the latest list page
- **WHEN** 用户正在阅读的活动块提交后不在最新 50 项详情页
- **THEN** 仍通过精确 cursor 读取相同正文，不退回正文搜索或错选其他项

#### Scenario: Append an atomic transcript suffix
- **WHEN** 已有长历史的会话完成一个复合 Stop 提交和后续带工具调用的 sample
- **THEN** 每次实时发布只访问新原生位置及相关事实，读者只能观察完整发布，恢复后 cursor、顺序、正文和工具关联一致

SessionStart 的现时详情 SHALL 使用已确认 Sync 并完成 native finalize 的事实与真实 cursor 构建。首轮批次的上下文位置与真实输入位置一次发布，随后才发布各自的有界宿主通知。compact 上下文是 checkpoint 已安装后的独立完成事实，原有摘要及其 cursor 保持，详情按实际关闭事实插入。过期实例、未应用关闭或 Sync 结果不确定 SHALL 不创建已保存详情。恢复使用同一规范投影，不重新读取脚本或依赖历史信任。现有 headless 协议只映射其当前公开事件，不透传此详情或正文。

#### Scenario: Publish the initial context and input together
- **WHEN** 查询与带上下文的首个输入 commit 竞争，随后恢复同一会话
- **THEN** 可见快照要么同时含两部分，要么两部分均不可见。实时与恢复的 seq、文本、来源、真实 InputID 及阅读锚点一致

#### Scenario: Keep unconfirmed context out of the detail index
- **WHEN** 关闭事实尚未确定成功，或者旧会话的已保存通知在切换后迟到
- **THEN** 当前详情不新增已保存行。恢复时以实际已验证的持久化事实为准

同步检查附件和已交付的异步上下文 SHALL 与同批原生条目一起在 Sync 和 finalize 后一次发布。未提交的计划、完成提示、等候送模的反馈不得抢占真实原生位置，已确认条目在历史恢复和详情重读时位置相同。

#### Scenario: Publish compound details once
- **WHEN** 首轮同批含异步上下文、SessionStart 应用和带检查附件的真实输入，随后恢复会话
- **THEN** 实时与恢复的详情序位、来源、正文和分页一致，任何一次投影均无只有增量而缺失用户输入的半批状态

### Requirement: Main answers have authorized prompt and body coordinates

主线回答和有真实回合归属的工具项的进程内列表投影 SHALL 在可证明时提供同一挂载、同一线程、同一回合内最近一条先于该回答的已提交真实用户输入引用，含原 cursor、InputID 和有界安全摘要。关联取决于原生顺序、可见范围及提交上界，不依赖相邻页是否装载。来源不明、无权读取或跨压缩及继承边界时 MUST 省略。工具结果、反馈、附件、队列草稿和检查上下文不得成为提问。

助手的正文坐标 SHALL 对应当前授权的 `TranscriptText` 原文。真实用户输入 SHALL 提供独立、仅含已提交用户原文的范围读取。两者均以对应原文的 UTF-8 字节计量总长与偏移，沿用原 cursor 和正反向正文读取，不将短摘要当作完整正文，不引入持久化显示索引。用户文字读取 MUST NOT 访问或拼接技能、文件内容、同步检查或内部提示，不能通过复用带附件的详情页返回更多内容。详情原有的显式来源与完整范围不变。

#### Scenario: Read a long question without opening its attachments
- **WHEN** 用户输入含多行中文和文件或技能附件，输入原文超过列表摘要，详情完整正文曾被缓存
- **THEN** 主线前后读取的总长度和拼接结果只对应已提交的用户文字，既不查附件也不返回任何附件分隔与正文。相同 cursor 的主线用户文字页和详情页不能相互命中
- **THEN** 原文为空或短于摘要上限而附件标志存在时，不以附件长度扩展主线。非真实用户项、错误来源及非法偏移不得借该入口读取

#### Scenario: Identify a question outside the current main window
- **WHEN** 同轮真实用户输入后出现超过 50 个工具项，随后有回答、同轮追加输入和另一回答
- **THEN** 两条回答分别关联各自之前的真实输入，工具项关联它发生时已经提交的提问，不能用后来的追加输入覆盖。即使问题不在返回页内也不扫描全部历史或为生成置顶摘要额外查询其正文
- **THEN** 在相同获准范围恢复后引用一致。压缩后没有可用输入时不引用旧问题，撤销可见性后不能返回旧摘要

#### Scenario: Page by source bytes despite an abbreviated preview
- **WHEN** 同一助手回答包含多个原生文本片段，含中文、空白与代码块，长度大于两页，列表只含短摘要
- **THEN** 用相邻的实际起止偏移双向读取，拼合后逐字节等于投影原文，没有分片附加的换行、重叠或漏字。两端均为 UTF-8 边界
- **THEN** 分页不包含推理、检查附件、未授权来源或工具原始输出，不扫描工作区或修改历史

### Requirement: Sample text presentation proves live to native positions

两家 Provider、Runtime 和 TUI SHALL 使用同一份强类型、只在进程内存活的 sample 文字定位契约。以当前回合、采样序号和该 sample 依序发布的非空助手文字增量的累计 UTF-8 字节为源坐标。只有原生位置、具体文本段及段内偏移可核实时，才能将源半开区间绑定到对应真实原生 item 或 block 及其投影正文偏移。校验可比对已知坐标处的字节，MUST NOT 依靠正文搜索、时间、工具完成顺序、可见数组位置或推理数量推断身份。

当前 `SamplePresentation`、`SampleCommitPayload` 和 durable 失败解析 SHALL 一并携带有界文字定位信息，区分无文本、精确可定位和缺少证明。推理绑定保持独立。合法但身份不足、增量与最终正文无法逐段对应或纯展示追踪超出预留时，保留正式投影并明确无法精确交接。已声称精确的非法绑定必须在提交 admission 前拒绝。样本提交的整体编码上限仍为 512 KiB。输入提交不携带 sample 数据。正常路径只有 Sync、finalize 和宿主投影成功后才发布，失败解析只按实际持久化事实发布一次。

新增定位信息 MUST NOT 携带原始正文或 Provider 私有标识，不进入 Session、native envelope、模型请求、外部 headless 事件、日志、快照或 fingerprint。不得改变增量切分、队列上限、取消语义或每个 sample 的提交次数。

#### Scenario: Bind repeated text around a tool in both provider families
- **WHEN** 样本依次包含推理、助手文字 A、工具和另一段同文 A，Responses 的消息可有多个 output_text part，Messages 使用实际内容块
- **THEN** 两段活动源位置分别绑定到各自真实原生位置，第二段不会被第一段吸附。推理绑定及正文中已有的空白和次序保持不变
- **THEN** 未输出推理时原推理绑定为空。通过新一轮或下一 sample 后，旧偏移不能穿透到新样本

#### Scenario: Preserve absolute live offsets across clipping
- **WHEN** 文字超过活动尾片段上限，前部被释放，追加输入、工具或推理事件穿插其中，随后 sample 完成
- **THEN** 已保留源位置仍按自本 sample 起点累计的字节偏移定位。只有真实 sample 边界重置坐标，输入提交不负责解析当前文字
- **THEN** 相邻且同源连续的区间合并，定位成本有硬上限，不能随 delta 数量无界增长

#### Scenario: Separate absent evidence from invalid claimed bindings
- **WHEN** 合法文字流缺少定位字段、仅有最终消息、投影不是已发布段的逐段延续，或纯展示追踪抵达上限
- **THEN** 依实际情况提供无活动文字或不可精确定位的状态，仍展示已提交内容，不搜索相似正文，不因缺少可选定位证据使本来合法的请求失败
- **WHEN** 声称精确的绑定存在无效序号、源区间重叠或缺口、非文本目标、越界、溢出或编码超限
- **THEN** 预检拒绝，提交前没有部分写入，不允许将损坏的结构静默改成不可定位

#### Scenario: Resolve a failed sample only against confirmed persistence
- **WHEN** 取消抑制了尚未交付的尾段、写入结果不确定，或 Sync 成功后宿主投影失败
- **THEN** 仅对已收到且可证明的源位置交接。未提交或不确定时不生成正式 cursor，durable 失败保留已确认位置并提示刷新失败，不再次消费同一解析
- **THEN** 两家 Provider 的正常、失败与恢复路径均保持原生顺序、请求 canonical bytes、fingerprint 及外部事件可见边界
