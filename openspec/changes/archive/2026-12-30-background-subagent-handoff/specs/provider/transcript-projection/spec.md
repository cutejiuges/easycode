## MODIFIED Requirements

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
