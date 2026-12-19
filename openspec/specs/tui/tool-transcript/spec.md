# tui/tool-transcript Specification

## Purpose
定义 Claude Code 风格的已实现工具紧凑会话主线、详细 transcript 和按需保存输出查询，使用户能辨认执行进展、失败与模型可见范围，同时保持草稿、审批、原生历史及资源所有权隔离。

## Requirements

### Requirement: All current tools have consistent user-facing activity

Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question、TaskProgress SHALL 有稳定身份、可辨认名称、操作对象和等待/审批/执行/终态展示。相同能力在两家 Provider 下 MUST 使用一致交互；Exec 展示 Shell，不因 wire facade 名称宣称 Bash 专属语法。普通主线 SHALL 使用紧凑工具行与缩进结果，隐藏 seq、invocation ID、ledger、descriptor、fingerprint 及持续调试状态行。用户与 assistant 正文保持原有顺序与内容。

终态 SHALL 依据成功持久化的结果；非零 exit、权限拒绝、冲突、取消和 outcome_uncertain 必须可区分。未确定 cleanup 完成不能恢复新 turn admission。运行进度允许合并，不能冒充完整历史输出或覆盖终态。

#### Scenario: Show equivalent provider activity
- **WHEN** 两家 Provider 分别请求同样的读取、搜索、修改和命令
- **THEN** 主线呈现相同能力名称和状态规则，仅实际输入/结果不同

#### Scenario: Show nonzero command completion
- **WHEN** 命令确定退出且 exit code 为 1
- **THEN** 用户看到失败退出与退出码，不显示为成功测试或进程启动失败

#### Scenario: Show equivalent task update activity
- **WHEN** Anthropic 使用 TodoWrite、OpenAI 使用 update_plan 更新等价任务清单
- **THEN** 两者显示同一 TaskProgress 能力和真实保存状态，模型工具名差异不改变交互，只有成功结果 Sync 后才改变当前任务清单

### Requirement: Read and search grouping preserves meaningful boundaries

主线 SHALL 折叠相邻正常 Read/Glob/Grep，区分规范相对路径去重后的文件数与搜索调用次数。用户输入、非空 assistant 正文、修改、命令、任务进度更新、审批和异常 MUST 打断分组；ReadArtifact 独立显示保存输出读取且不计为 workspace 文件。分组内异常 MUST 展示明确异常项，不伪装成成功计数。分组只改变显示，不影响调度、调用位置或模型历史。

#### Scenario: Count repeated reads correctly
- **WHEN** 同一文件被读取两次，随后另一个文件被读取并执行两次搜索
- **THEN** 文件数为 2、搜索数为 2，展开仍保留全部五次调用

#### Scenario: Expose an error within a group
- **WHEN** 同一只读批次有一个结果失败而其他成功
- **THEN** 用户能直接辨认失败项，不能只显示绿色成功汇总

#### Scenario: Preserve a task update between reads
- **WHEN** 两组成功 Read/Search 之间出现任务进度调用及其结果
- **THEN** 前后读取分别汇总，任务更新保留独立原调用位置，不合并成文件计数或让后续清单替换该位置

### Requirement: Ctrl O opens the detailed conversation transcript

Ctrl+O SHALL 切换当前会话详细 transcript，包含用户、assistant 与全部已实现工具的稳定位置；不再打开独立命令列表。进入时定位当前主线锚点或最新活动，退出恢复草稿、光标和主线浏览位置。方向键用于浏览，Enter 仅在活动具有详情时打开二级详情；Esc 从详情回 transcript，再回主线。完整命令与冻结结果可以查看，历史 Patch/Write 仅展示已知摘要，不重读当前文件生成历史 diff。

完整助手正文详情 SHALL 支持局部 r 切换 Markdown/安全原文，并尽量保持源位置锚点；分页片段固定安全原文。resize 和审批返回 SHALL 保持阅读锚点，无法保持时说明原因并定位最近保留位置；模式切换不修改草稿或触发查询。

#### Scenario: Inspect an older search and command
- **WHEN** 用户在恢复会话中按 Ctrl+O 并浏览旧 Search 与 Shell 活动
- **THEN** 两者位于相应文本之间，均可查看已有结果，命令保存输出可进一步分页

#### Scenario: Preserve the draft
- **WHEN** 用户在有多行草稿时进入、滚动、resize 并退出 transcript
- **THEN** 草稿正文、光标及发送状态不变，不产生新的用户输入

#### Scenario: Preserve a source anchor when toggling text mode
- **WHEN** 用户在完整助手正文中部切换 Markdown/原文或 resize
- **THEN** 显示仍对应相同源范围，原文和输入状态不变

### Requirement: Detail browsing is bounded and subordinate to approval

列表每页 SHALL 最多 50 个逻辑条目，正文每页最多 64 KiB UTF-8；artifact 单页最多 64 KiB raw/256 KiB escaped。主线与详情 SHALL 共享最多四个查询缓存页，列表页及额外工具输出页均计入，不能复制到展示缓存绕过限制；分页、选择与关闭绑定 generation，迟到回复不得覆盖新状态。Tab 只在命令双流详情切换流；View/resize MUST 无外部 I/O，用户浏览 MUST 不触发模型、executor、审批或 ledger。

审批 SHALL 优先占据焦点并保存浏览位置；Ctrl+O 不得绕过审批。浏览层普通字符/paste/Enter 不得泄漏给 composer；Ctrl+C 对活动 turn 定向中断，idle 保持既有退出规则；Esc 在浏览层只执行返回，不触发主线取回或 stop。查询关闭/取消后资源仍由唯一 owner 等待最终清理。

正文加载 SHALL 优先当前锚点与预算内仍可见的已加载项，离屏页可回收；超额候选显式折叠，不形成加载/淘汰循环。解析和布局派生状态 MUST 独立有界且在来源淘汰时清理。resize 不直接启动补齐，后续导航或事实更新可调度新增可见项。

#### Scenario: Reject a stale page
- **WHEN** 用户切换活动或关闭详情后旧页面返回
- **THEN** 回复被丢弃，当前页面和草稿不变，查询资源最终关闭

#### Scenario: Approval interrupts browsing
- **WHEN** 浏览历史时新审批到达
- **THEN** 键盘由审批接管，浏览输入不能成为 allow；审批结束后可恢复原位置

#### Scenario: Share the budget across main and detail views
- **WHEN** 主线已加载正文，用户打开工具详情并查询额外输出
- **THEN** 合计不超过四个缓存页，优先当前阅读位置，折叠或淘汰不改写模型结果

### Requirement: Disclosure distinguishes presentation model and storage omissions

界面折叠、模型预览缩短、查询采集范围不完整与保存不完整 SHALL 分别表达。只有内容实际可取回时才提供保存输出入口；missing/corrupt 仍保留原冻结预览。普通主线 SHALL 使用用户语言，避免 frozen preview、canary 等实现词。控制字符只在显示副本中净化，布局按终端显示宽度，窄屏、无色和 resize MUST 不改变正文或授权。

#### Scenario: Show a completely saved limited search
- **WHEN** 搜索因输入 limit 只采集部分匹配，但这些内容已全部保存
- **THEN** 明确本次范围有限且已保存内容完整，不宣称搜完整个仓库

#### Scenario: Missing saved output
- **WHEN** 用户展开的已授权对象缺失或损坏
- **THEN** 显示保存内容不可用，原冻结模型结果仍可读，继续会话不改变历史

### Requirement: Main transcript has a bounded reading position

普通主线 SHALL 支持 PgUp/PgDn 在当前最多 50 个逻辑项的窗口内回看。PgUp 退出自动跟随，PgDn 到底部恢复跟随；回看时新输出只提示有新内容，不抢阅读位置。更早记录沿用 Ctrl+O 浏览。已有 overlay、详情、审批的按键规则优先，composer 方向键和正文编辑语义保持不变。

#### Scenario: Return to live following
- **WHEN** 用户翻屏回看后继续向下到达主线底部
- **THEN** 恢复跟随新输出，未提交草稿保持原样

#### Scenario: Lose an old anchor from the bounded window
- **WHEN** 新提交使回看锚点离开最近 50 项窗口
- **THEN** 提示旧位置已离开当前窗口，定位最早保留项，并保留 Ctrl+O 历史入口

### Requirement: Question activity preserves committed decisions in history

主线 SHALL 以独立提问活动打断 Read/Search 折叠，准确显示等待回答、提交中、已回答、跳过、取消、不可用与不确定；终态来自 durable 结果。Ctrl+O SHALL 能查看原问题、全部选项及完整冻结回答，恢复后仍可回看但不可重新提交旧问卷。回答显示为该工具活动的结果，不伪装成普通用户消息或审批。

问卷 modal SHALL 优先于 transcript 并保存原阅读锚点；已 durable 的历史详情通过既有 typed 查询分页，复用最多四页及 64 KiB 原始正文页预算，不能为问卷复制无界历史缓存。浏览、折叠、resize、无色和安全转义不改变模型 preview、原生历史或授权。

#### Scenario: Inspect a restored answer
- **WHEN** 恢复后打开 Ctrl+O 中较早的提问详情
- **THEN** 显示与提交时一致的问题/回答/跳过状态，零模型请求、零 ledger 写入、零重新提问

#### Scenario: Suspend and resume a history page
- **WHEN** 浏览旧工具详情时出现问卷，用户提交后返回浏览
- **THEN** 问卷期间浏览按键不能泄漏到聊天或授权，结束后恢复原锚点并遵守共享页预算

### Requirement: Tool details distinguish post checks from the original outcome

工具主线和 Ctrl+O 详情 SHALL 将 Post 检查关联到原 invocation 的稳定工具位置，不生成假的工具调用或把真实成功改写成失败。详情按确定顺序展示检查事件、来源、合法 id、稳定 code、统计及明确授权的 frozen feedback；未披露 stdout/stderr 不存在正文页。反馈只通过 typed 宿主内存查询获得，复用四页缓存/每页最多 64 KiB 及现有异步取消/generation 规则，不直接读取 Session、脚本或 Provider native。后置正文使用独立 post_hooks source；list/body 绑定最新可见 durable detail_sequence（journal seq，不是格式版本）。查询要求期望 sequence，与当前快照不符则返回 transcript_changed，不混合不同修订页面。后置批次 Sync 并安装快照后发布进程内更新，cache key 绑定 cursor/source/detail_sequence/offset；即使用户停留在详情也失效对应旧页、推进 generation、重新加载该 source 首屏并保持原工具锚点。旧回复不能覆盖新详情，不维护无界历史快照。

界面 SHALL 对显示副本转义控制字符，resize/NO_COLOR/分页/折叠不改变 frozen bytes、模型预算、原生请求或 fingerprint。恢复后的同一工具结果、检查前缀与反馈在可见语义上等价；恢复补偿的 interrupted/uncertain 明确显示而不伪装成已完成检查。

#### Scenario: Inspect a restored successful change with feedback
- **WHEN** 恢复后打开原 Write/patch 的详情
- **THEN** 显示同一成功结果与独立 Post 状态及原授权反馈，零脚本执行、零模型请求

#### Scenario: Render terminal controls safely
- **WHEN** 反馈含有效 UTF-8 的终端控制字符，界面在固定/窄屏/无色尺寸间切换
- **THEN** 只显示安全转义，缓存有界且原反馈/输出 bytes 不变

#### Scenario: Refresh an open detail when post feedback arrives
- **WHEN** 用户在工具成功后、Post 完成前已打开同一工具详情，而新的反馈 durable
- **THEN** 对应旧后置页失效，详情保持原工具并显示新 sequence 的内容；在途旧回复丢弃，四页缓存上限不变

#### Scenario: Do not assemble pages from different detail sequences
- **WHEN** 第二页查询期间后置事实发生更新
- **THEN** 返回 transcript_changed 并从新 sequence 首屏恢复，不用旧 TotalBytes/offset 拼接新正文

### Requirement: Durable history refresh preserves the post check summary

工具列表查询 SHALL 携带不含正文及单项统计的强类型后置摘要，绑定同 invocation 和非零 detail_sequence。工具 outputs 提交后的主线重建及恢复 MUST 保留原工具状态与后置 completed/skipped/cancelled/uncertain 状态，不依赖瞬态 HookActivity 缓存。摘要不得跨调用、使用 Pre 引用或附带原始输出。

#### Scenario: Retain post failure after the native output commits
- **WHEN** Write 成功且后置检查失败，工具 outputs 提交并刷新主线，随后恢复同一会话
- **THEN** 两次投影均显示原成功、同一后置失败和原工具锚点，不重跑 Hook 或读取 artifact

### Requirement: Task progress history preserves each frozen update

任务进度主线 SHALL 在原调用位置显示可辨认更新活动、真实终态及紧凑数量摘要，不将当前清单的后续变化回填到旧活动。Ctrl+O SHALL 可在同一位置读取完整冻结原输入、更新说明、任务内容与状态以及已提交结果；两家 facade 的已知差异 SHALL 在原输入与规范清单之间准确区分，Anthropic 保留原 activeForm，OpenAI 保留原 step 且规范 activeForm 为空，不伪造模型曾提交的字段。未成功调用的详情 SHALL 保留原候选和真实失败/取消状态，不能将候选显示成已生效清单。

历史详情 SHALL 使用既有 typed 宿主查询、共享最多四页及每页 64 KiB 原始正文上限，结果按调用身份和查询 generation 关联；不重读当前项目文件、重新运行任务工具或把当前任务快照当作历史来源。浏览、折叠、分页、恢复、resize 和 NO_COLOR SHALL 只改变安全显示副本，不修改任务原文、模型 preview、原生历史或 fingerprint。审批、问卷及 Hook 审查 SHALL 保持最高焦点优先，返回时保留原调用锚点和草稿。

#### Scenario: Inspect an older update after replacement and clear
- **WHEN** 用户先后成功提交清单 A、清单 B 和显式清除，随后查看 Ctrl+O 中清单 A 的工具详情
- **THEN** 显示 A 当时的完整冻结输入、任务与结果，当前清除状态和 B 不覆盖 A，零模型请求及零 Session 写入

#### Scenario: Inspect a failed candidate independently
- **WHEN** 清单 A 已生效，而后续候选 B 未成功提交结果，用户查看 B 的历史活动
- **THEN** B 显示真实失败或取消及其原输入，当前任务保持 A，B 不被标记为已保存任务

#### Scenario: Resume historical progress without mutation
- **WHEN** 恢复线程后用户打开一个较早任务更新的详情并在窄屏与 NO_COLOR 下阅读
- **THEN** 已知内容与原提交事实可见语义一致，控制字符只做显示转义，原生 bytes 不变且不重新执行更新

#### Scenario: Keep history browsing bounded under a newer update
- **WHEN** 用户停留在旧任务调用详情时较新任务更新成功持久化，或者旧详情查询迟到
- **THEN** 当前任务区域可以更新而旧调用详情保持其冻结事实，过期回复丢弃，主线与详情合计不超过既有四页缓存

### Requirement: Transcript reads retire independently when their source is replaced

宿主 SHALL 控制读取的实际执行期。UI SHALL 分别关联主线、详情与可见正文的请求。替换、重绑、关闭或撤销时 MUST 立即使受影响的请求失效并请求取消，独立读取保持有效。迟到的成功、错误、补读和预取页不得改变内容、缓存、等待状态或阅读位置。最新页查询与指定提交边界的查询必须按各自请求验证。候选首屏受本次交接操作控制。

#### Scenario: A candidate cannot load its first page

- **WHEN** 显式加载候选首屏时上下文缺失、已经取消或在读取期间被取消
- **THEN** 无效调用不得开始读取，在途读取收到取消，取消先于候选交付时不得提供可接管的半成品。仍处于交接前且可用的来源保持可用

#### Scenario: A commit overtakes the initial read

- **WHEN** 启动读取未结束时收到新的有效提交，旧查询在刷新之后返回
- **THEN** 只展示新边界的主线结果，旧响应不会解除新查询的等待或覆盖其错误，已提交与临时展示不会重复

#### Scenario: Compaction replaces a page during hydration

- **WHEN** 主线正文补读尚在进行时压缩完成触发刷新，旧页迟到或取消
- **THEN** 旧补读与被替代的主线读取退出，新主线能继续加载符合条件的可见正文，无需用户滚动或重开详情

#### Scenario: The latest compaction page is newer than a previous sample

- **WHEN** 上一次普通提交已有确定序号，压缩完成后最新页包含更晚的压缩边界
- **THEN** 不以旧提交上限拒绝该页，详情能够读取已确认的新边界。迟到的旧提交不能使边界回退，下一次有效提交仍可正常交接

#### Scenario: A refresh fails during display handoff

- **WHEN** 已确认提交而新主线查询失败，或先前可见正文交接中又发生刷新失败
- **THEN** 结束本次等待并明确提示历史刷新失败，保留尚可展示的有界内容和随后到达的增量。不得将旧页当作新提交、永久遮蔽新内容或自动重复请求。下一次有效刷新可恢复正常展示

#### Scenario: Detail navigation changes during prefetch

- **WHEN** 详情读取中切页、退出或重新绑定同一线程，旧正文、命令输出或附加页随后到达
- **THEN** 旧读取不再启动后续补查，已有迟到结果全部丢弃，新选择和独立的主线刷新不受影响

### Requirement: A transcript selection remains coherent across page sources

主线、详情、已保存输出和可见正文补读 SHALL 按同一挂载内的有效内容身份展示。缓存命中、实时投影和异步查询 MUST 遵守同样的选择、可见范围、来源和内容校验。已失效的内容不得因再打开、预取或页面替换重新出现。分页选择与阅读锚点分开保存，正文更新不应以同一个数组下标代替原有条目身份。

#### Scenario: The same item is reached by cache hit and by reading

- **WHEN** 用户先后通过缓存和重新读取浏览带有多种正文、方向或输出流的同一条目
- **THEN** 展示与所选来源、页边界和权限一致的内容，缓存命中不重复读取，切换流或折返不复用另一内容，继承条目不读取来源线程的输出

#### Scenario: A refreshed list was reached in the reverse direction

- **WHEN** 用户向较新方向翻页，选择非首项，随后刷新当前列表
- **THEN** 除明确推进的边界外保留原方向、范围与游标。新结果按条目身份恢复选择，读取未完成时旧行不能用于操作新目标，失败不得把旧结果标成已刷新

#### Scenario: A Stop Hook detail is read backwards

- **WHEN** 从非零位置反向读取 Stop Hook 详情且已没有可回退的本地偏移记录
- **THEN** 使用与正向相同的关联序号、目标和计划摘要，按反向边界获取相邻内容。任何身份不匹配的页面均不能显示或缓存

#### Scenario: A committed update supersedes the selected content

- **WHEN** 新提交、Hook 更新或 SessionStart 完成改变可读范围或详情内容，用户正在回看
- **THEN** 相关页面按新边界失效或刷新，仍有效的条目按身份保持选中，已提交内容只显示一次，其他阅读位置按既有锚点规则保留或明确降级

#### Scenario: A tool changes without changing the list cursor

- **WHEN** 详情已关闭或正在阅读其他内容，某工具状态在原游标更新，旧列表也可能仍在读取
- **THEN** 相关缓存和已过期的在途结果不能恢复旧状态。重新打开时呈现当前有效内容，无关有效正文和锚点保留。不可见时不为每个进度更新发起查询

#### Scenario: The first pre-check changes the original input display

- **WHEN** 同一调用的原输入已缓存或随命令结果预取，首次前置检查提交改变了原输入的展示形式
- **THEN** 旧输入页及迟到的旧预取不再可用，正在阅读的输入从新表示首屏展示。后续只改变检查内容时不驱逐仍有效的原输入，不混淆原始请求和最终生效参数

#### Scenario: Committed reasoning is already available

- **WHEN** 选中的实时推理转为已提交，所需页面已在缓存或必须异步读取
- **THEN** 命中时立即采用已确认页，不再用旧预览覆盖它。未命中时只在等待期间允许保留既有交接画面，结束后按真实结果展示或明确降级

### Requirement: Reading and prefetch share a single bounded page budget

主线列表、详情列表、正文、命令附加内容、已保存输出与可见补读 SHALL 共享最多四个查询页的预算。自动补读不得驱逐阅读所需的受保护页或反复替换仍可见的正文。用户明确请求的页面优先于可选预取。空间不足时 MUST 按已有规则保留阅读位置并说明缺失内容，不通过额外展示副本突破预算。

#### Scenario: The last slot is contested

- **WHEN** 主线、阅读锚点和详情已占用缓存，命令正文与可选输入或输出一起返回
- **THEN** 有效主页面和受保护页优先，附加内容放不下时明确显示折叠或不可用，缓存不超过四页

#### Scenario: Replacing a protected page fails

- **WHEN** 预算已满，显式替换或自动补读在返回前被取消、校验失败或已无可用空位
- **THEN** 未成功安装的内容不占用展示页或淘汰仍有效的阅读页，保持一致的选择或明确降级，不得另挂第五份页面。后续命中仍能区分预算不足、不可用和存储截断，不额外读取以重建提示

#### Scenario: No replaceable page is available for hydration

- **WHEN** 仍有可见长正文但当前页面都受保护或正在使用，随后用户改变阅读位置
- **THEN** 自动补读不会在原窗口重复请求或挤出受保护页，新的有效位置可在取得预算后按锚点优先补读
