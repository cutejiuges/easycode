# tui/tool-transcript Specification

## Purpose
定义 Claude Code 风格的已实现工具紧凑会话主线、详细 transcript 和按需保存输出查询，使用户能辨认执行进展、失败与模型可见范围，同时保持草稿、审批、原生历史及资源所有权隔离。

## Requirements

### Requirement: All current tools have consistent user-facing activity

Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question、TaskProgress、Agent、MCP SHALL 有稳定身份、可辨认名称、操作对象和等待/审批/执行/终态展示。相同能力在两家 Provider 下 MUST 使用一致交互；Exec 展示 Shell，不因 wire facade 名称宣称 Bash 专属语法。普通主线 SHALL 使用紧凑工具行与缩进结果，隐藏 seq、invocation ID、ledger、descriptor、fingerprint 及持续调试状态行。用户与 assistant 正文保持原有顺序与内容。

终态 SHALL 依据成功持久化的结果；非零 exit、权限拒绝、冲突、取消和 outcome_uncertain 必须可区分。未确定 cleanup 完成不能恢复新 turn admission。运行进度允许合并，不能冒充完整历史输出或覆盖终态。

MCP 的执行行 SHALL 只用当前运行调用的 `mcp_call_progress` 更新数值，不追加主线项、不跳转阅读位置、不刷新详情分页。Shell 进度仍只用于命令。无数值时保留运行状态，有总量时显示当前值与总量，不推断百分比或成败。每次调用只保留最新一项，刷新间隔至少 100 ms。终态即时覆盖，清除待发进度。服务消息、RPC 标识、令牌和 Shell 计数不得显示，历史详情不回放数值。

#### Scenario: Show equivalent provider activity
- **WHEN** 两家 Provider 分别请求同样的读取、搜索、修改和命令
- **THEN** 主线呈现相同能力名称和状态规则，仅实际输入/结果不同

#### Scenario: Show nonzero command completion
- **WHEN** 命令确定退出且 exit code 为 1
- **THEN** 用户看到失败退出与退出码，不显示为成功测试或进程启动失败

#### Scenario: Show equivalent task update activity
- **WHEN** Anthropic 使用 TodoWrite、OpenAI 使用 update_plan 更新等价任务清单
- **THEN** 两者显示同一 TaskProgress 能力和真实保存状态，模型工具名差异不改变交互，只有成功结果 Sync 后才改变当前任务清单

#### Scenario: Recognize a service and its original tool
- **WHEN** 两家模型分别调用同一项具有缩短模型名的工具
- **THEN** 主线按真实服务名、原名、MCP 身份和当前状态显示，不显示 RPC ID、启动路径或执行凭证

#### Scenario: Display numeric progress without leaking server text
- **WHEN** 运行中连续收到带外部文字的进度，最后一次刷新前先收到持久化失败终态
- **THEN** 主线只显示已接纳的数值或运行状态，随即切换至失败，不被待发提示覆盖，回放无进度消息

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

普通主线 SHALL 初始跟随最新内容，支持 PgUp/PgDn 和终端纵向滚动在同一阅读位置双向连续浏览。单个主线列表窗口最多 50 个主线逻辑项。越过边缘时按需读取相邻项，能从末尾到当前线程最早可见的主线记录再回到末尾，无须切换详情。跨页不得按文本去重、漏项、乱序、重复拼接或永久累计页面。保持主线与详情共用四页、正文分片、输出和派生布局预算。分页或暂时折叠的正文须标明显示范围及可用入口。

向上离开末尾时 SHALL 停止跟随，使用真实项身份与源位置保持阅读点。新输出到达时提示有新内容，不强制跳回底部。翻屏依据扣除输入和临时区域后的实际正文高度，前后画面必须相接或重叠。到达实际最新内容或主动返回成功才恢复跟随，选字暂停期间适用显式恢复规则。Ctrl+O 可查看对应位置的详情。编辑、召回、审批与各独立界面维持原有优先级和语义。

#### Scenario: Return to live following
- **WHEN** 用户翻屏回看后继续向下到达主线底部
- **THEN** 恢复跟随新输出，未提交草稿保持原样

#### Scenario: Lose an old anchor from the bounded window
- **WHEN** 新提交使回看锚点离开最近 50 项窗口
- **THEN** 只要该锚点仍获准可读，保留原位置并提示有新内容。确实不可恢复时说明原因并定位相邻可见内容，保留 Ctrl+O 历史入口

#### Scenario: Read beyond two window boundaries
- **WHEN** 当前线程有至少 121 项可区分的主线内容，中间夹杂推理、同文消息、分组工具和已授权可见的压缩边界
- **THEN** 从最新向上跨越两个以上窗口能看到最早的可见记录，再向下经过全部相邻范围回到实时末尾
- **THEN** 保留压缩边界及来源标识，隐藏项不占主线配额，触及首尾不清空已显示内容，同边界无新事实时不重复请求空页

#### Scenario: Preserve a source while reading a long reply
- **WHEN** 用户停在一条多屏回复中间，继续收到增量、正式提交、正文补齐或调整窗口宽度
- **THEN** 按同一消息的源位置恢复，仍在原段落附近，旧消息与新提交各显示一次
- **THEN** 详情、帮助、审批或问卷结束后保持阅读点、草稿和光标。只有实际新增内容产生新内容提示

#### Scenario: Keep a visible live excerpt when its source rolls past the tail
- **WHEN** 用户回看或暂停选字时仍停在活动回复，后续增量使正在看的原文滑出 64 KiB 活动尾片段
- **THEN** 在现有派生预算内仅保留当前可见的安全行和绝对来源，提示暂时无法衔接的范围。不得把已释放的中段当作相邻正文、移动到最新或无限留存旧片段
- **THEN** 提交后按可验证位置重接并释放临时行。确实不可恢复时说明限制，用户仍可主动回到最新

#### Scenario: Keep a contiguous last screen
- **WHEN** Patch 预览、Thinking、长草稿或回看提示使回看高度与跟随高度不同
- **THEN** 逐屏向下不会跳过末屏首行，必要时先显示交界部分，直到能衔接实时画面
- **THEN** 无正文空间时不消费移动距离、不错误恢复跟随，放大后仍可继续浏览

#### Scenario: Retry a failed or superseded fetch
- **WHEN** 邻页读取失败，或发出请求后反向滚动、主动返回、切换会话或关闭
- **THEN** 失败时保留仍有效的画面和重试入口，不循环重试，失效回复不得改变内容、提示、缓存、等待状态或锚点
- **THEN** 在途读取有界并可取消、可等待清理，不触发模型、工具、Hook、文件发现、额外 Session 记录或权限变更

#### Scenario: Open details from an older main range
- **WHEN** 回看超过最新 50 项，用户从一个仍有效的历史位置打开 Ctrl+O 并返回
- **THEN** 详情定位对应真实条目，返回原主线范围，不拿默认页中的同序号或同文条目代替，所有列表和正文合计不超过四个缓存页
- **THEN** 详情维持原有倒序及独立的可读上界，不因主线过滤限制详情内容。对选中的助手消息进入正文时使用对应源位置，无法定位时给出提示，不能悄悄打开其他条目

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

### Requirement: Turn review queries use one committed transcript snapshot

宿主 SHALL 通过强类型只读查询提供当前挂载下活动或最近开始的本地回合的文件及命令操作摘要，使用已核对的工具来源、原生 cursor、调用身份、生效输入、准入和结果证据。列表和整轮计数 MUST 来自同一次一致读取。候选、检查、准入和结果只在对应事实提交并安装后可见。运行事件只用于定位范围和触发读取，禁止以显示文本、进度或事件到达顺序推断成功。恢复通过现有校验和补偿后，同一组已提交事实 SHALL 产生相同的顺序、路径、统计和命令结论。

#### Scenario: Project live and restored operations equivalently

- **WHEN** 两种 Provider 各自完成包含改写、重复路径和非零退出码的回合，随后恢复同一线程
- **THEN** 各自的实时最终页与恢复页保持相同的操作、次序和结果，不读取工作区、重启执行或发送 Provider 请求

#### Scenario: Reject inconsistent review facts

- **WHEN** 页内重复调用身份、文件统计出现负值、页内确认操作或命令超过整轮计数，或完整单页与整轮计数矛盾
- **THEN** 查询页 SHALL 拒绝交付和安装。跨页只核对本页能证明的关系，不从局部数据重算整轮

#### Scenario: Read while results are being installed

- **WHEN** 查询与写入结果的提交并发，或出现重复进度和刷新通知
- **THEN** 返回安装前或安装后的完整一致页面，汇总与条目来自同一边界，不混合状态、不增加重复行

#### Scenario: Exclude other scopes without losing an empty turn

- **WHEN** 当前本地回合没有相关工具，之前的回合或祖先线程有已确认的写入
- **THEN** 当前轮显示零项，审阅不提供其他回合的列表。错配的线程、已失效的目标或损坏的调用关联不得作为空成功或其他轮的结果交付

### Requirement: Review paging and details share the transcript budget

查询 SHALL 先按来源、回合和工具过滤，再按固定调用顺序分页，每页最多 50 项，同一快照的整轮计数不随页改变。其他页的提交影响汇总或同路径成功次数时，旧页 MUST NOT 通过翻页、重开或缓存命中重新显示为最新。详情必须精确定位到原调用，复用正文、Hook 及已保存输出的来源校验、授权和截断说明。主线、审阅、详情、正文、输出和预取 MUST 共用至多四个缓存页，保留既有正文 64 KiB、artifact 64 KiB 原始与 256 KiB 转义上限。打开、翻页及刷新不重扫 journal 或全部历史。View 和 resize 不触发 I/O。

#### Scenario: Review more than one page

- **WHEN** 一轮有 51 个相关调用，期间还夹有其他工具与文字，同一成功路径跨页重复
- **THEN** 翻页覆盖全部调用且不重不漏，整轮路径计数只算一次。选择主线窗口以外的调用也能定位原详情，缓存合计不超过四页

#### Scenario: Revisit a page after another page changes its totals

- **WHEN** 第一页仅第 1 项成功写入 A，第二页第 51 项对 A 的修改从待处理变为成功，期间没有新的原生消息
- **THEN** 最新汇总与返回后的第一页都显示一个确认路径、两次成功文件操作，第 1 项也显示对 A 成功操作两次。旧页不能使统计回退

#### Scenario: Respect artifact access

- **WHEN** 选中的命令只有冻结预览，或保存内容损坏、已丢失或来源无权读取
- **THEN** 保留可用摘要和既有省略说明，不扩大授权，不回退读取其他线程、工作区或隐藏 Hook 输出

### Requirement: Shared tool details preserve the selected source

Ctrl+O 与回合审阅 SHALL 按同一调用、来源和已安装的检查序号核对更新。正文展示、附加页预取和失败恢复 MUST 使用对应的页面身份，保留当前授权与四页预算。

#### Scenario: Keep a check already confirmed by the list

- **WHEN** Ctrl+O 已安装同一调用较新的前置或后置检查快照，随后收到较早或相同序号的该来源通知
- **THEN** 已确认的检查、原输入、阅读位置和有效在途读取保持，不向宿主请求过期页。更新序号到达时只刷新变化的来源，首次绑定原输入时才切换输入表示

#### Scenario: Keep independent paging after an already confirmed check

- **WHEN** Ctrl+O 已安装前置或后置检查，用户正在读详情或翻向另一页，先前页面的相同或更早检查通知到达
- **THEN** 该通知 MUST NOT 使已确认的列表过期、重复请求同一目标或丢弃有效翻页回复。缺少确认依据的旧快照及真正受更新影响的读取仍须失效

#### Scenario: Recognize confirmations across cached pages

- **WHEN** Ctrl+O 第一页已确认调用的前置、后置、准入或结果，第二页已安装，第三页尚在读取，仍有效的第一页所对应的相同或更早通知到达
- **THEN** SHALL 保留第一页和独立翻页的代次并接收第三页回复。失效页不得提供确认，新事实仍须生效，不能用旧页掩盖当前行的变化

#### Scenario: Keep a disjoint read when another page changes

- **WHEN** 有效列表页能定位调用，新检查、准入或终态到达时 Ctrl+O 在读取另一页
- **THEN** SHALL 失效过期的列表和相关来源。若查询上界、翻页方向与严格游标边界能排除该调用，须保留在途代次并接收有效回复。可能覆盖该调用或无定位依据时仍须重新核对，不能把失效页用作证据

#### Scenario: Keep confirmed tool facts in the transcript browser

- **WHEN** Ctrl+O 已安装同一调用的准入或终态，随后收到对应或更早的工具通知
- **THEN** 终态 SHALL 优先于启动和进度，保留结果、保存输出、在途读取及各自的阅读位置。未变的详情不重复读取。首次确认结果仍须更新可读来源并失效过期读取

#### Scenario: Keep confirmed facts on the main transcript

- **WHEN** 主线已安装同一调用的终态及结果摘要，随后收到迟到的等待、启动或进度通知并退出浏览
- **THEN** 主线 SHALL 保留终态、退出信息、结果摘要和检查信息。未确认的活动仍可更新

#### Scenario: Stop at the newest transcript page

- **WHEN** Ctrl+O 从历史向上翻回最新列表，继续向上查询得到有效空页
- **THEN** SHALL 保持当前非空页、选择和向下翻页边界，同一上界不再重复向上查询。翻页期间失效的原列表仍须按原范围刷新，刷新后仍然到顶。首次查询确无历史时仍显示空态

#### Scenario: Refresh a reverse page after reaching its upper bound

- **WHEN** Ctrl+O 反向页已确认到顶，用户选中该页较早的回答，新提交使该条目落到默认最新页之外
- **THEN** 刷新 SHALL 沿用原方向和游标，只推进上界，按身份保持仍有效的选择。Enter 打开原回答，PgUp 可读取新提交，PgDn 仍能返回历史。不得因到顶将刷新改为跳到最新页

#### Scenario: Follow the selected reasoning block across a reverse page boundary

- **WHEN** Ctrl+O 反向页已到顶，用户选中的实时推理随 sample 提交绑定正式游标，原反向页已满且不含该游标
- **THEN** 列表刷新或从正文返回时 SHALL 按绑定的完整游标定位同一推理，Enter 仍打开该块。不得替换成同名、同文或首行条目，原页中的普通历史选择继续按原范围刷新

#### Scenario: Keep a selection displaced from the newest page

- **WHEN** 默认最新页中选中的旧条目因新提交移出最近 50 项
- **THEN** 自动刷新 SHALL 在有界查询内恢复仍有效的选择，允许继续双向翻页。确实无法恢复时明确提示，不静默打开其他内容。用户主动翻页按目标页移动，迟到回复不能恢复之前的选择

#### Scenario: Keep the latest detail range independent of the filtered main page

- **WHEN** 恢复手动压缩的会话，最新的 SessionStart 上下文在主线检查点之后，主线首屏先于或晚于 Ctrl+O 返回
- **THEN** 未指定上界的详情查询 SHALL 能读到该上下文。主线可见首项不得收窄详情范围，迟到主线不得使已选条目无法打开。从正文返回后仍可打开原条目。明确的提交上界、检查点与请求代次继续生效

#### Scenario: Keep installed detail facts ahead of a delayed notification

- **WHEN** Ctrl+O 最新页已选中第 28 条用户输入，随后收到同批第 26 条 SessionStart 通知，或压缩刷新返回较早的检查点
- **THEN** 自动刷新 MUST NOT 收窄已安装的详情范围或使原选择暂时不可用。Enter 仍可打开原条目，返回后选择不变，不对排除目标的范围补查。后续提交通知仍按真实顺序推进，失效回复与其他挂载不能提供范围依据

#### Scenario: Reconcile a live block with an already visible committed row

- **WHEN** 宿主已发布推理和回答，Ctrl+O 先安装最新页，随后收到同一推理块的活动通知和正式提交绑定
- **THEN** 绑定后每个正式游标 SHALL 只显示一次，保持正式页顺序和用户选中的条目。若正在阅读该块，仍按同一游标交接正文。同文但游标不同的条目不能合并

#### Scenario: Reconcile a bound block outside an already installed page

- **WHEN** 最新详情页已含某次提交的 50 条较新记录，迟到的推理绑定指向同次提交中位于该页之外的条目
- **THEN** 列表 SHALL 在绑定后或从正文返回时恢复为最多 50 条倒序正式记录。选择该推理时按完整游标定位并可翻回较新的记录，选择页内回答时保留原回答，用户主动翻页仍按目标页移动

#### Scenario: Keep the reading position when a live reasoning block is committed

- **WHEN** 用户正在阅读实时推理，正式正文按提交绑定命中缓存或异步返回
- **THEN** 同一块 SHALL 保留原文或 Markdown 选择及正文源位置。范围变化时按可用源位置恢复并说明必要的降级。切换条目、翻页或旧回复不得把原阅读状态带给其他内容

#### Scenario: Respect the visible scroll boundary and the selected entry

- **WHEN** 实时推理的 Markdown 已滚到底部，继续按 ↓，随后同一块提交，或从已滚动的另一条正文返回列表再进入实时推理
- **THEN** 同一块 SHALL 按实际可见首行交接，末尾仍可见，再按一次 ↑ 即可上移。进入另一条正文从其起始位置开始，后续增量不重置当前阅读位置

#### Scenario: Retain source offsets in a fallback excerpt

- **WHEN** 助手或推理正文超过 Markdown 排版预算，用户滚动节选后缩放终端、切换原文或等待同一推理块保存
- **THEN** 详情 SHALL 使用节选实际可见行的原文偏移恢复阅读位置。目标仍可见时不得跳到开头或结尾，超出可读范围时提示最近位置。缩放和原文切换不得触发额外查询

#### Scenario: Advance post checks independently of the tool result

- **WHEN** 主线快照已确认工具终态，后置检查仍在运行，随后收到同一调用、同一计划的更新提交及对应活动
- **THEN** 主线 SHALL 在下次历史刷新前展示新的检查结论，保留工具结果、保存状态和游标。较旧的检查或迟到的 checking 不得覆盖已确认的检查终态，前置检查不得重开

#### Scenario: Wait for confirmation before opening a result in the browser

- **WHEN** Ctrl+O 中仅有等待、准入或进度证据，用户选择结果来源
- **THEN** SHALL 提示结果未确认，不访问结果缓存、查询正文或预取附加页。若仍选中该来源，首次确认终态时自动加载一次。用户可随时切换来源或退出

#### Scenario: Show result limits on the first terminal read

- **WHEN** Ctrl+O 选中待确认的结果，首次收到终态并读取该调用的结果正文
- **THEN** SHALL 立即保留终态已确认的截断提示。结果正文页随同一次读取提供与宿主列表一致的模型缩减、搜索范围受限及仅有历史摘要标记。只接受当前调用和来源的有效回复，无须退出重开或重复查询，不能把保存截断当作模型缩减

#### Scenario: Show result limits when switching directly to saved output

- **WHEN** 工具终态已确认，结果正文尚未返回或尚未读取，用户直接切至已授权的保存输出
- **THEN** 保存输出页 SHALL 随同一次读取携带同一冻结结果的提示，区分模型缩减、搜索范围受限和保存完整性。仅接收当前调用、来源和代次的提示，不依赖旧正文回复或额外查询

#### Scenario: Retain both result limits in a short saved search view

- **WHEN** 在 36 列或 32 列、7 行终端中，模型结果已缩减、搜索范围受限，用户从结果切到已完整保存的搜索输出
- **THEN** 保存页 SHALL 同时说明模型缩减、搜索范围限制、当前流及保存完整性，并能区分还有后续页与已到保存末尾。Ctrl+O 详情占满屏幕时首行工具与执行状态仍可见，不因额外空行被裁掉。切换和缩放不能丢失这些事实或引发额外补查

#### Scenario: Keep known search limits during a pending or failed saved read

- **WHEN** 在 32 或 36 列、7 行终端已确认模型缩减与搜索范围限制，切换保存流或翻页的读取尚未完成或已失败
- **THEN** 详情 SHALL 同时保留工具标题、已知的两项限制、保存流与保存状态，并明确当前读取进度或错误。不显示旧页内容或未确认的分页结论，不因缩放补查

#### Scenario: Keep known search limits on return to the model result

- **WHEN** 在 32 或 36 列、7 行终端首次打开 Grep 结果或从保存流返回，模型结果首页正在加载或读取失败，列表已确认模型缩减和搜索范围受限
- **THEN** 共享详情 SHALL 同时保留工具与执行状态、读取状态、两项限制及保存完整性。可省略字节数，保留已有首页预览的位置，不显示上一来源正文，不因排版或缩放补查

#### Scenario: Preserve saving status when byte counts do not fit

- **WHEN** Grep 保存的字节数和保存状态无法在同一行完整显示，用户在 32 或 36 列下打开结果、等待成功、切换来源或缩放
- **THEN** 详情 SHALL 优先完整显示保存状态，允许省略字节数。模型缩减、搜索范围限制与保存完整性各自独立

#### Scenario: Distinguish admission from live execution

- **WHEN** Ctrl+O 打开或刷新时，调用已准入且尚无终态，实时启动或进度可能先于列表到达
- **THEN** 列表与详情 SHALL 使用一致的执行证据。仅有准入时显示已准入，有匹配的实时运行证据时显示运行中及可用进度。终态的统计和正文不能被旧进度替换，浏览不得改变审阅计数

#### Scenario: Show only the selected body

- **WHEN** 输入、前置检查、后置检查、保存流或结果后续页尚未读完或读取失败
- **THEN** 明示读取状态，不能用工具结果预览填充。仅模型结果首页可沿用该预览。返回提示须与当前来源的实际按键一致

#### Scenario: Recover a failed optional read

- **WHEN** 命令结果的附加页预取失败，随后显式读取同一调用的同一输入或保存流首页成功
- **THEN** 返回结果时清除对应失败提示，其他流或调用的成功不得清除该提示。恢复后再被预算逐出时说明折叠，保留存储截断提示，不自动重试

#### Scenario: Reuse matching input and saved output

- **WHEN** 结果首页需要读取，原输入或首个可读流首页已有匹配缓存
- **THEN** 只预取缺失的附加页，仍按完整身份追踪命中项。若交付时页面已被逐出，按当前预算说明折叠，不复制旧正文或触发补查

#### Scenario: Prefer the displayed input when replacing cached pages

- **WHEN** 主线与列表各占一页，用户从命令结果切到前置检查再返回，结果已逐出而匹配的原输入仍在缓存
- **THEN** 安装结果 SHALL 优先回收已离开的无关页，保留原输入且不补查。只剩一个附加页名额时，当前结果展示的输入优先于保存流预取。可预知无位的预取不发起，保存流仍可显式打开。返回时继续保护主线锚点、当前选择和四页上限

#### Scenario: Replace the main page without evicting the displayed input

- **WHEN** 主线、审阅列表、命令结果和原输入各占一页，审阅期间连续安装两个新主线快照
- **THEN** 新主线 SHALL 替换旧主线，保留仍有效的结果和已展示输入，不折叠或补查该输入，不突破四页

#### Scenario: Install the first main page while displaying a command

- **WHEN** 首个主线快照迟到，审阅列表、当前结果、展示中的原始输入和预取的保存流已占满四页
- **THEN** SHALL 优先回收可选保存流，保留输入和结果，不补读输入。仍可显式查看保存流，不长期固定附加页或扩大预算

#### Scenario: Preserve the displayed input on late main body delivery

- **WHEN** 主线补读发出后进入审阅，主线列表、审阅列表、命令结果与已展示的原输入占满四页，此时主线正文才到达
- **THEN** 可选补读 MUST NOT 逐出该输入或改变详情位置。退出后按主线可见范围恢复补读，不复制正文、长期固定附加页或补查输入

#### Scenario: Protect the displayed input while a result is loading

- **WHEN** 审阅从前置检查切回命令结果首页，已命中的原输入正在显示，主线补读先于结果返回
- **THEN** 补读和结果安装 SHALL 保留同一调用、同一来源的原输入，优先回收已经离开的无关页。必要时让可选补读等待退出后的恢复。不得补查输入、长期固定附加页或突破四页预算

#### Scenario: Release an old anchor when following the live transcript

- **WHEN** 回看长回答后返回底部，后续输出已使原锚点离屏，再进入命令结果
- **THEN** 旧锚点 MUST NOT 阻止有空间的原输入预取或安装。仍在回看时继续保护有效锚点

### Requirement: Review refresh is bounded and scoped to the current mount

系统 SHALL 在同一挂载、线程、回合和页目标内合并提交变化。新的提交通知本身不作废正在读取的同目标列表。连续更新期间 SHALL 展示已完成且不回退的一致快照，标明仍在刷新。变化停止后自动核对最新事实，禁止定时扫描或因文本增量查询。

关闭、替换目标或重绑后 MUST 立即作废并请求取消受影响的读取。按请求代次核对归属，失效回复不得更新内容、缓存、焦点或等待状态，宿主负责最终清理。列表和详情独立更新，已变化的正文、输出和预取不得随旧回复重新出现。读取失败须结束本次等待，明示过期或不可用，不以空成功或无界自动重试掩盖。

#### Scenario: Show progress under continuous commits

- **WHEN** 连续三次对同一页的读取均在取得快照后、交付前遇到新提交，回合仍在运行
- **THEN** 面板在回合结束前就能依次显示已取得的进展，计数不回退，仍提示刷新。只保留一次后续读取的需求，不因提交密集而一直保留空白首屏

#### Scenario: Refresh a result independently of the native message boundary

- **WHEN** 用户阅读同一调用，检查、执行准入和结果依次提交，原生消息边界保持不变
- **THEN** 列表随已安装事实更新，已变化的详情来源重新核对。原输入等仍有效的内容与阅读位置保留，不把旧输出或迟到预取当成当前结果

#### Scenario: Switch sources during a hook update

- **WHEN** 前置或后置检查已更新，用户在列表新快照到达前切到该来源，正文或列表回执先后到达
- **THEN** SHALL 使用最新确认的来源身份恢复详情，旧页和旧错误都不能覆盖新内容，无须手动切换。无关调用的变化不阻塞已确认来源，未变的正文与位置保持

#### Scenario: Hold a result until the review list confirms it

- **WHEN** 审阅列表仍显示待处理或已准入，用户切向结果，宿主已安装或即将安装结果但通知尚未到达
- **THEN** 审阅 SHALL 保留所选来源并提示未确认，不读取或命中结果及其预取。列表确认同一调用的结果后自动展示，之前仍能返回输入或退出。终轮无结果时保持未确认

#### Scenario: Reject a newer input representation under an older key

- **WHEN** 列表尚未绑定前置检查，宿主在输入正文或预取读取前已安装首个检查
- **THEN** 查询 SHALL 核对是否应展示原始请求，不匹配时返回 `transcript_changed`，不交付错配正文。审阅按确认后的来源恢复，不能将新正文放入旧缓存或复用绑定不符的预取

#### Scenario: Bind the original input before the first hook notice

- **WHEN** 同一调用的列表先确认首个前置检查，通知稍后才到，期间用户在原输入和检查之间切换
- **THEN** 原输入 SHALL 按新快照的原始请求语义读取和显示。检查前的缓存、预取及在途回复不得复用为已绑定输入，迟到通知不得干扰已确认的检查详情

#### Scenario: Preserve confirmed input after leaving details

- **WHEN** 当前页已确认前置检查，用户读完 Shell 结果退回列表或改选另一项，先前的检查通知才到达
- **THEN** SHALL 继续核对列表，保留匹配的检查和原始输入。重新进入时不因该通知丢失预取、重复读取或误报缓存空间不足

#### Scenario: Preserve a result already visible before notification

- **WHEN** 列表已安装准入或终态，用户正在阅读该结果或保存输出，随后收到对应或更早的启动和结果通知
- **THEN** 面板 SHALL 继续核对列表，保留未变的详情页与滚动位置，不重复读正文。若已安装来源确实改变，旧正文和在途回复仍须失效

#### Scenario: Coalesce changes without missing the last result

- **WHEN** 初次查询未返回时出现多次工具提交和回合结束，随后没有新输入
- **THEN** 同时至多一个有效审阅列表读取，合并后的刷新自动取得最后结果。同目标中间页不能覆盖更新结果或消除待刷新标记。即使在途读取失败，仍须完成已合并的最后一次读取

#### Scenario: Ignore an earlier instance of the same thread

- **WHEN** 用户关掉面板再开，或挂载从 A 切到 B 再回到 A，先前列表、详情或输出回复随后抵达
- **THEN** 忽略旧成功、错误和预取，主线独立读取仍有效。新面板只展示当前挂载的结果，撤销的工作由原所有者完成清理

#### Scenario: Recover from a failed refresh

- **WHEN** 有效刷新失败，之后再收到提交或用户关闭重开
- **THEN** 失败时不把旧页说成最新，不允许通过失效选择读取详情。下一次有效查询能正常恢复

### Requirement: Live chat distinguishes proposed fragments from file changes

当前聊天跟随实时输出且有可用空间时 SHALL 在主线末端显示最近更新的一份 Patch 草稿。两家使用相同能力名称，标题以 `Draft` 和采样内从 1 开始的稳定序号区分草稿，另显示生成中或等待采样结束、累计参数字节数及已确认的相对路径。展示序号不代表执行次序或任何正式调用身份。增删片段至多六行，按方向标识，截断与省略须可见。不连续片段前须显示间隔，不能伪装成连续替换。禁止显示推测的行号、替换次数、百分比、保存状态或批准选项。内容为纯文本，控制字符、方向控制符和换行不得伪造终端控制、标题或其他操作。

草稿 SHALL 让位于输入、队列、补全、状态、取消、错误、审批与其他独占交互。随尺寸先收缩正文再收缩标题，无法完整标明草稿身份时隐藏整体。标题与片段始终连续，正式正文不得穿插其中，不得留下失去标题的片段。只在允许颜色时着色。只持有最新一份有界展示内容，按键及无关正文变化不得重新转义未变化的草稿源文，列宽未变时不得从源文重新计算裁剪边界。公共终端排版仅处理按当前视区裁好的可见行。回看历史或打开面板时隐藏，仍按当前采样接收更新，不改变阅读锚点，回到实时位置只显示仍有效的最新快照。

#### Scenario: Follow a slow edit
- **WHEN** 模型开始修改、逐步给出相对路径和增删文字，随后该原生项收齐但采样仍在进行
- **THEN** 从轻量进度过渡到可辨别的拟议修改，之后明确等待采样结束。单次更新替换原快照，切到另一份草稿时整块替换，不追加临时消息

#### Scenario: Disambiguate interleaved edits to one target
- **WHEN** 两项草稿交错更新 `x.go`，从 `Draft 1` 的 900 B 切到 `Draft 2` 的 20 B，再切回第一项。最终显示第二项时，第一项的正式候选先进入审批
- **THEN** 每次进度和片段均归属当前可见的稳定序号，切回时不会串项。审批只使用正式调用、有效候选、独立的选择及反馈，不从临时序号匹配或继承

#### Scenario: Fit narrow and untrusted content
- **WHEN** 片段含宽字符、组合字符、控制序列或超长行，在普通、窄屏和极小终端间切换并禁用颜色
- **THEN** 可见文字无可执行控制序列，增删仍有符号。优先保留草稿标记和进度，空间不足时隐藏，不裁掉输入光标、批准选项或关键状态

#### Scenario: Leave the live view while updates continue
- **WHEN** 用户编辑多行输入、查看补全、翻阅历史、打开 Ctrl+O 或审阅面板，期间收到多帧更新
- **THEN** 不抢焦点或改变文本、光标、队列和阅读位置。草稿不占用正式条目、详情页或缓存页，单独到达的草稿不触发补全搜索、历史补读、Markdown 重排或审阅刷新，有效高度变化后可见正文保护范围与实际显示一致，后续控制消息正常到达

### Requirement: Patch previews disappear at the owning sample boundary

界面 SHALL 仅安装当前活动挂载、请求、回合和采样的更新。直达消息也要校验信封和宿主身份。未结算时出现无采样结论的终态，清空显示并报告协议错误，禁止推断已提交。实际发起停止时立即撤下，停止等待期间继续核对顺序，禁止重新显示。停止交付失败后，只能由同一有效采样的后续合法新快照恢复。仅关闭面板或取回队列时不得误停。匹配的采样提交在正式工具活动前清除全部草稿，失败、取消、回合结束、控制流关闭和宿主退役也必须清除。迟到的旧更新不得覆盖新采样、审批、Hook 审查或问卷。草稿不能成为历史、`/changes`、`/diff`、审批输入或可操作的工具行。

#### Scenario: Transition to a changed target
- **WHEN** 生成草稿时用户打开只读面板，采样随后提交且 Hook 改写路径，审批抢占焦点
- **THEN** 审批只展示最终完整候选，默认选择和反馈按既有规则处理，返回面板和主线后旧草稿均不复现。无需人审时同样撤下

#### Scenario: Interrupt or change owners
- **WHEN** 草稿生成时定向停止、断流或宿主退出，随后同一线程的新轮或另一挂载收到旧快照
- **THEN** 停止等待无旧内容，失效更新不恢复草稿或阻断订阅。新采样可独立复用序号，重启后只显示已提交历史

#### Scenario: Preserve the composer and the answer on cancellation
- **WHEN** 用户在只有草稿、没有正式回答时取消，或在同一段助手文字之间出现草稿后取消
- **THEN** 已接纳输入仍按原规则留在主线，不自动回填或重发。草稿不创建、拆分或终结助手消息，已有回答保持原有未完成标识，用户正在编辑的文字不变

#### Scenario: Ignore a late update before another turn starts
- **WHEN** 控制流已异常关闭，下一轮尚未开始，两种事件入口又分别收到身份相同、序号为零的旧快照
- **THEN** 已退役的挂载不重新安装草稿，不重开订阅，不以仍保留的回合身份或已清空的请求号推断回合有效

### Requirement: Main conversation distinguishes roles and outcomes by layout

主聊天 SHALL 按真实顺序在统一正文列展示输入、回复、工具、结果和错误。用户、助手、工具和错误采用在无色模式也可区分的标记。普通段落换行后保持悬挂缩进，列表、引用、代码和结果在所属正文列内保留各自缩进。独立消息组之间最多增加一行装饰间隔，不在组首、组尾或工具与结果之间插入装饰空行。原文空行及代码空白不受装饰规则裁剪。能容纳正文的窄屏优先显示内容，保留足以识别来源和异常的标识。

工具分组、审批和持久化结果语义 SHALL 沿用各自契约，异常独立可见，省略的详情有可用入口。已有安全错误摘要 SHALL 与当前操作相邻或位于可见通知区，优先显示可操作原因，不能仅因长错误码、路径或单行裁剪而失去原因。不得从错误、预览或展示副本扩展披露范围。可见内容重排 MUST 保持来源和阅读位置，装饰不充当历史条目。展示不改变原始输入、Markdown 源码、原生顺序或缓存证据。

#### Scenario: Read a mixed conversation with and without color
- **WHEN** 用户发送多行中文，助手输出段落、列表和代码，工具执行后出现结果与后续解释
- **THEN** 在有色和无色布局中能逐组识别作者、操作、结果及先后次序，折行不移入标记列，代码缩进和内部空行得以保留
- **THEN** 调整宽度后仍定位到同一内容，组间留白不成为可单独停留的历史位置

#### Scenario: Keep failed tools and safe error reasons legible
- **WHEN** 连续只读操作间出现失败，或用户输入后出现带长错误码的安全摘要
- **THEN** 失败独立呈现，窄屏可辨识错误标记和原因，普通尺寸能读到允许展示的字段与修正提示，不重复渲染同一通知
- **THEN** 不把未经提交的状态绘制成成功，不显示原始工具参数或底层错误，不凭空新增对话记录

#### Scenario: Hydrate a visible group without moving the draft
- **WHEN** 同一消息从流式内容切到已提交渲染，或恢复时补齐可见正文
- **THEN** 相同来源不产生重复消息、空白组或额外标记，编辑位置稳定，正文预算按最终可见区域计算

### Requirement: Reading cues stay separate from message content

主线 SHALL 将用户输入呈现为独立块，助手文本保持连续阅读宽度，工具名、已授权目标摘要及其结果分层显示。只读分组保留可辨识的实际范围。无色或窄屏时仍以形状、来源文字或缩进表达相同语义。每个内容行 SHALL 保留可追溯的消息来源及在该来源中的位置，工具组成员可区分。临时工作反馈、占位、间距和提示不得构造消息或替代结果事实。

#### Scenario: Reflow a tool group next to user and assistant content
- **WHEN** 用户问题、两条相邻成功读取、一条失败读取及带代码块的回答同时出现，之后改变宽度或关闭颜色
- **THEN** 提问独立、读取正确聚合，失败保留真实状态，缩进结果可追溯到对应调用，代码块内部空白保留
- **THEN** 换行、回看与再绘制不会把各组来源都映射到第一项，装饰行和阶段反馈不计入逻辑消息或持久化记录

#### Scenario: Make narrow output safe and readable
- **WHEN** 带中文、制表符、表格、代码、链接和终端控制字符的消息与工具结果先后在常规宽度、窄屏和无色模式下显示
- **THEN** 先扣实际前缀与缩进，再给正文分配列宽。按可用宽度降级表格与装饰，不能让前缀吞掉唯一正文列或拆坏宽字素。样式在行末结束，不能污染下面的输入区
- **THEN** 只有可信显示层可以产生受控样式。正文中形似角色、提示、终端内部标记或按钮的内容不产生相应身份、动作、终端控制或加载请求，链接不自动打开

#### Scenario: Keep tool outcomes distinct from live activity
- **WHEN** 多个工具交错更新，含成功、非零退出、拒绝、取消、结果未确认或只能看到部分输出，随后样本切换为正式展示
- **THEN** 按原始调用位置显示每项结果，自身状态、已保存范围和可读取入口分别保留。临时活动行收起不能抹掉真实结果或把未保存输出称为可读
- **THEN** 只有符合现有分组规则的相邻成功项可以合并。无色或紧凑布局中不能只用颜色、图标或被截掉的行尾来表达失败和省略

#### Scenario: Keep a corrective error understandable in compact mode
- **WHEN** 命令工具的安全失败消息含错误码、失败字段与修正方向，窗口压缩到 28×10 或 20×5 后恢复
- **THEN** 先保留可区分失败的文字和字段，余量再给修正方向与错误码。缩放到足够宽高时仍在有效期内的通知可显示原安全内容，不把被截断的片段写回消息

### Requirement: Terminal scroll and return controls respect chat focus

可用交互终端的普通聊天 SHALL 默认接收终端上报的纵向滚轮与触控板事件，每个普通有效报告请求移动一个显示行，突发积压有界合并。主线获得导航按键时，PgUp/PgDn 提供键盘路径，Ctrl+Home 可直接请求最早可见范围。回看中 Ctrl+End 或 Ctrl+L SHALL 一步请求最新内容，无需逐页返回。在普通聊天按 Ctrl+] 可切换本次终端会话的鼠标报告，关闭后允许终端原生选字。禁用或未收到鼠标报告时不得影响键盘浏览。终端退出与异常清理 MUST 恢复程序接管的模式。

只有获得焦点的主线可处理主线移动。候选、速查、面板、详情、选择器、审批、问卷与 Hook 审查的已有操作 SHALL 优先。可见候选保留原键盘分派，不响应新增跳转或报告切换，不因这些按键自动关闭。普通方向键、Home/End、历史召回、粘贴、提交、取回与中断语义不变。滚动、按下、释放、拖拽或修饰键手势 MUST NOT 生成正文、提交选择或授权。

#### Scenario: Mix trackpad reports and paging
- **WHEN** 在主线内先向上滚动再 PgUp、反向滚动并按 Ctrl+L 或 Ctrl+End
- **THEN** 行移动与翻屏共享位置，返回直接定位最新内容，取消早先的移动意图，已跟随时不重复请求。向上离开跟随后只有真实进展才进入回看

#### Scenario: Keep selection and plain terminals usable
- **WHEN** 鼠标报告关闭、终端没有上报滚轮，或启用无色显示
- **THEN** 键盘仍可跨窗读到开头并直接返回，关闭报告后可由终端接管选字，模式变化不丢失阅读点或草稿
- **THEN** 正常退出、错误退出及取消清理后不遗留程序开启的鼠标报告，非交互输出不含鼠标控制序列

#### Scenario: Keep wheel input out of editing and decisions
- **WHEN** 指针位于输入或状态区，或当前焦点为候选、帮助、审批、问卷、Hook、详情或会话选择器
- **THEN** 不移动背景主线，不把事件透传为编辑、发送或确认，回到聊天仍能从原位置继续

#### Scenario: Act only on a confirmed return control
- **WHEN** 回看时编辑区上方已经实际显示返回最新的控件，主键无修饰地在同一持续有效的已绘制控件内按下和释放且未经拖动
- **THEN** 与 Ctrl+L 执行同一返回动作。控件尚未完整写出、已被替换、位置已失效、仅按下或释放、跨控件、拖动及审批抢占均不执行
- **THEN** 其余点击不能选择答案、改变输入、发送或授权。无鼠标时保留清晰的纯键盘入口

#### Scenario: Jump to the start and the original question
- **WHEN** 用户需要回到超过两个窗口之前的提问，点击可定位的置顶问题或按 Ctrl+↑，之后按 Ctrl+Home
- **THEN** 第一次直达原问题的真实位置，第二次直达当前获准的最早主线项，均不逐页遍历。普通 Home、↑ 与历史召回不受影响，未读、草稿与光标保留
- **THEN** 重复提问按身份区分。没有可操作标题、目标不可证、已更换、越权或读取失败时不跳到其他项，保留可用位置。必要时提示原因

#### Scenario: Keep scrolling while a stream repaints
- **WHEN** 同一层的文字或阶段内容持续刷新，滚轮报告快于实际写出，期间用户按下并释放一个仍处于原位置的有效控件
- **THEN** 相同已绘制区域的连续滚动仍有可见进展。只有文字变化时不能吞掉后续滚轮或使同一控件永远无法点击
- **THEN** 区域、目标、终端焦点或挂载变动时立即撤销旧手势。相同文字重新出现也不能接受旧释放，等待重绘期间键盘仍可操作

#### Scenario: Do not turn terminal reports into draft or decision input
- **WHEN** 终端的滚轮或焦点报告分片、合并到达，或与粘贴、键入、模式切换和阻塞界面交错
- **THEN** 支持的分片边界上每份完整报告至多分派一次，不作为 Esc、方向键、普通输入或授权。粘贴中相似内容仍是文字，用户实际键入的相似内容不被吞掉
- **THEN** 未完成的手势、无效区域或过期报告不会重置审批等待、启动补全或改变草稿。关闭时终端读取可取消并释放

#### Scenario: Pause for native selection while new text arrives
- **WHEN** 在最新内容处按 Ctrl+] 关闭报告，随后有新输出，再次启用报告
- **THEN** 暂停跟随、保留阅读位置并将选字交给终端。期间不以新内容推移画面，仍可用键盘阅读，恢复报告不跳过新内容
- **THEN** 原本跟随且未经移动、没有新变化时可恢复跟随。显式返回和成功发送可恢复跟随，但不能擅自重开已关闭的鼠标报告

### Requirement: Detail scrolling stays inside the active layer

Ctrl+O 的列表与正文 SHALL 各自处理本层区域内的纵向滚动和 PgUp/PgDn。先逐行或逐屏浏览当前范围，再向相邻范围前进。保留现有可选项、Enter、Esc、Tab、原文切换、保存输出的授权与详情上界。移动不得影响主线、直接执行项目动作、跳过片段中间的内容或触发新的模型活动。

#### Scenario: Scroll the newest-first list and read forward inside its body
- **WHEN** 详情列表高于可见区域，选中的回答跨多个正文页，先向下滚动列表，再 Enter 并向下翻屏
- **THEN** 列表向下走向更早的项，正文向下走向更晚的字节。先移动当前页面内的可见行，到边界再取相邻页，反向可原路阅读
- **THEN** 审批抢占期间不滚动任一背景层，Esc 逐层恢复详情选择、主线位置、草稿与光标。过期响应不能覆盖当前层

#### Scenario: Reverse immediately at the last visible row
- **WHEN** 用户在高于一屏的详情列表或正文末尾重复向下，反向一次，再换到另一来源、切换显示模式或调整窗口
- **THEN** 首次有效反向立即移动，不需要抵消此前越界次数。列表可见起点独立于选中项。选择仍可见时保持选择，移出范围才就近选择
- **THEN** 各来源恢复自身的源位置，失效时说明并按现有更新规则处理。正文和列表以扣除实际标题、限制说明、模式行及操作行后的高度翻屏，零高度不消费距离

### Requirement: Reading preserves the current question and marks unseen content

回看 SHALL 在当前可见回答的问题已离屏、关联可靠且空间足够时，在顶部显示最多一行原问题摘要。置顶只能关联本段同一真实提问。原提问仍可见时、正好到达下一轮边界时、不可确定关系、失去授权或过小视口均不额外显示。工具组位于顶部时也使用同一关联规则。展示层 SHALL 保持可验证的首个未读来源，随新内容显示可发现的返回动作，在该来源进入视口时显示一次分隔。新增文字可位于同一条回复内部。装饰与未读分隔不得占用历史项、成为滚动锚点或改变正文及输入。

#### Scenario: Keep the right question in view
- **WHEN** 同轮多次追加输入后从回答中间往前翻到提问，再越过压缩边界
- **THEN** 仅在关联提问已离开可见区域时显示其安全摘要。原问题进入视口立即去重，越过边界或无法证明同源时隐藏
- **THEN** 缩放、切换提示及长草稿不引发标题反复开关或跳过正文。空间紧张时优先保留阅读位置、返回动作和可编辑输入

#### Scenario: Track first unseen content without counting chunks
- **WHEN** 回看期间同一回答继续输出多次，随后提交、补齐、分组、缩放，又有新的工具结果
- **THEN** 分隔只标出最早可定位的新内容，未读提示保持一份。预览变完整、旧页安装、详情专属事件和同一内容的正式交接本身均不新增未读
- **THEN** 无法定位分隔时保留变化提示，不猜测位置。仅当已接到实际最新内容时清除，失败、打开帮助或仅到历史窗口底部都不清除

### Requirement: Following resumes only for real navigation or accepted input

主线 SHALL 在到达真正末尾、显式返回或本次用户发出的对话输入成功被接收为开始或排队时请求跟随。只有成功显示当前获准尾部才能完成切换。暂时失焦时不得抢占前台。草稿变化、发送尝试、拒绝、取回、返还、控制命令、普通审批与重复提交通知不得独立触发返回。

#### Scenario: Accept a send or queued follow-up exactly once
- **WHEN** 用户在旧位置发送本次输入，宿主确认开始或成功排队，之后输入才真正提交
- **THEN** 取消旧移动并直达一次，保留排队的真实状态。用户随后再次上翻时，迟到的输入提交、重复接收和其他来源事件不能再次拉回末尾

#### Scenario: Retain a position when a send or return fails
- **WHEN** 仅编辑、召回、补全、取回、打开帮助、接收失败或返回最新的读取失败
- **THEN** 保留仍有效的位置、未读状态与原有草稿处理语义。读取失败允许重试，不能重复发送或伪造发送失败

### Requirement: Long questions and assistant answers scroll through bounded body ranges

已提交、可取回的用户提问和助手回答 SHALL 可以仅用主线滚动从首字节读至末字节并返回，无须打开详情。已知多页正文只在实际导航进入时按需读取相邻范围。完整单页助手正文沿用 Markdown，用户文字及分页片段展示安全原文，节选标示范围。活动尾部、未保存内容、无权限或读取失败必须说明限制。列表、详情、审阅、正文与输出共用原四页，不得以显示缓存另存正文。

#### Scenario: Read through more than two body pages in both directions
- **WHEN** 正文超过两页，含跨分片的代码块、长行、中文、组合字素、Tab 和换行
- **THEN** 行移、翻屏和反向能越过每个 64 KiB 边界。相邻视口相接或重叠，原文逐字可达，分片不制造额外换行、漏字、重复段落或错误的 Markdown
- **THEN** 缩放或补齐后保留源位置，直到抵达真实内容端点才转到相邻逻辑项。活动流只有尾片段时明确说明，提交成功后可向前读回已保存部分

#### Scenario: Read a long pasted question from its first line
- **WHEN** 置顶问题指向一条长于摘要、有附件的多行提问，用户回到原提问再向下读
- **THEN** 从原文开头显示用户文字，跨页不重复开头，不显示或自动加载附件正文。问题仍在正文中时不能同时置顶
- **THEN** 跳转、折行和翻页不进入输入历史、不自动回填草稿、不产生授权或重新执行输入

#### Scenario: Keep the reading budget shared
- **WHEN** 读取一条多页回答期间打开详情，再打开工具结果或有审阅需要页面
- **THEN** 当前前台和必需来源按现有规则受保护，能回收时才装入。不得突破四页、反复加载已知多页正文、覆盖已展示的必需工具输入或提前逐出仍有效的定位页
- **THEN** 关闭后按保存的源偏移恢复。失败、无位与不可读有区别和可行的下一步，不自动读取用户附件、工具原始流或检查内容

### Requirement: Reading work is bounded per movement

跨窗阅读 SHALL 对过滤后的逻辑项成批取邻页。预算内保留真实交界，折叠组及高窗口不得迫使每个逻辑项独立往返。主线始终最多 50 个活动逻辑项。同批未展示的邻项至多占四页中的一个可回收槽，不得挤走当前正在阅读的必要来源或绕过总预算。相同布局内的滚动复用现有行与索引，连续输入有界合并，无每个滚轮事件一次的历史查询、Markdown 全量解析、后台任务或定时器。

#### Scenario: Traverse a full window collapsed into one group
- **WHEN** 一条用户问题后跟 60 次可折叠的连续成功读取，最近 50 项合成一行，用户向前滚动
- **THEN** 一次邻页查询即可覆盖此前的 11 项并看到问题，向后可以重新覆盖尾部。保留实际成员、续接标记与正确详情，不将交叠成员重复计数
- **THEN** 在高于 50 行的视口也能成批前进，不因保留全部可见项而退化成逐项请求，不瞬间越过未读内容

#### Scenario: Avoid dropping the opposite half of a tall screen
- **WHEN** 视口容纳接近或超过 50 条一行消息，用户只滚动一行、随即反向或连续翻屏
- **THEN** 只移走实际离开视口的内容，不能因为加载 25 项就令尚应可见的另一半正文突然消失或出现大块可避免的空白。可见范围不能超过既有主线和共享页预算
- **THEN** 有空槽时连续同方向移动可复用已读取的邻项，反向按实际交界返回，不重复越过同一条或把预取当作已读

#### Scenario: Bound a burst of wheel reports and stale reads
- **WHEN** 同向连续输入跨越窗口，在途时反向、缩放、遇到边缘或超时
- **THEN** 只保留有上限的移动量与一个有效导航目标，反向不继承旧惯性。未越界且无需补齐时，列表和正文查询及旧文档重解析均为零
- **THEN** 输入结束、回复到达或失败后工作量可收敛。View 与 resize 不发起读取，边缘不空转，关闭可等待回收

### Requirement: A command has one activity and separately inspectable outcome

同一调用 SHALL 在主线、Ctrl+O、`/ps` 与回合审阅中共享详情来源，标清模型收到的交接回执与实际结论。交接不得显示零耗时、零退出、无输出或保存成功。长回执详情使用完整冻结文本，禁止以活动摘要或实时尾部替代。进程结束后只按来源显式读取本地预览与获准保存内容，共享原四页上限。

#### Scenario: Keep the original invocation after completion
- **WHEN** 命令转后台并在后续回合完成，用户展开原行
- **THEN** 仅一次工具调用，交接说明不变，可区分实际双流统计、退出、截断和各流保存状态。只有本线程可用的输出才展示可供用户主动提供给模型的 artifact ID。真值缺失时显示未知。

#### Scenario: Ignore late responses across selections
- **WHEN** 用户切换命令、结束项替代运行视图或更换会话后收到迟到页面
- **THEN** 当前选择和分页游标不被替换。不从祖先线程读取文件，不新增独立预取预算或在渲染中执行 I/O

### Requirement: Historical MCP details do not require a live connection

主线 SHALL 区分等待、拒绝、服务失效、执行成功、服务错误、结果未交付、取消、不确定和整批未执行。Ctrl+O 详情使用同一已提交来源和已有分页预算，展示有限的安全参数、结果表示、预览、保存范围及授权读取状态。外部文字不得触发终端控制、链接执行或再次调用。持久化后不因连接、目录或目标改变而改写展示。`/changes` 不猜测 MCP 内部文件或命令效果。

#### Scenario: Review a previous long response after disconnect
- **WHEN** 当前连接已断开，用户打开已确认调用详情并翻页
- **THEN** 使用原服务与原工具身份，按原引用授权读取内容，离开后恢复原锚点，不重连或重新取得执行资格

#### Scenario: Explain a lost result
- **WHEN** 调用可能已送达但没有可信终态
- **THEN** 主线和详情明确说明效果不确定，提示先核实，不显示为普通拒绝或确认未执行

### Requirement: Foreground work occupies one expandable parent row

每个父调用 SHALL 保留独立工具行、折叠和阅读锚点。当前帧两项相邻委派都已准入且尚未交付时提供紧凑的双项提示，空间不足时优先逐项状态。禁止仅凭相邻 ready 或历史位置推断并发。两家均按统一方式显示各自的角色与简述，运行中原位更新读取、查找、搜索的有界汇总和耗时，终态区分成功、受限、失败、取消及不确定。从父调用即能显示角色与简述。父 started 仅表明准备中，运行阶段按匹配当前调用的进度更新。最终按可核验事实展示工具次数、耗时、归一化用量和截断状态，用量按已提交样本聚合，三项输入与输出均有值或明确不适用时才合计，禁止再次计入 reasoning，未知保持未知。Ctrl+O 通过现有详情导航查看原任务、计数与同一冻结预览。不得把子输出流、逐项子工具行、文件内容、子推理、内部产物或日志路径加入主线。

当前实例的实时父调用 SHALL 独立显示已发起的单项停止与已确认的结果。无论从列表还是详情发起，返回主线后也能辨认停止请求归属。等待交付优先于停止请求，已确认父结果优先于所有临时状态。交接回执只结束前台等待，后续显示按同一项的后台观察、独立结算和原生交付依次推进。进度、控制回执、查询和失焦恢复均不得复活已撤销的操作或泄漏子结论。

#### Scenario: Keep a compact row on a narrow terminal
- **WHEN** 子操作短时间产生多次进度，用户滚动、调整窗口并展开工具详情
- **THEN** 同一父行更新，文字安全换行，焦点与滚动定位遵循现有规则。禁止逐帧追加、阻塞渲染或从 render 读取磁盘

#### Scenario: Restore a completed delegation
- **WHEN** 父结果已确认后迟到旧进度，用户恢复并再次进入 Ctrl+O
- **THEN** 历史仅取父已冻结的任务与证据，不受迟到消息影响，不重算耗时、查子日志或恢复运行态

#### Scenario: Keep existing controls
- **WHEN** 无合格交接提示的前台等待期间用户提交输入、中断父回合或尝试命令后台快捷键
- **THEN** 输入与整轮中断归父回合，不显示虚构的后台、进程、任务或接管入口，不触发 Ctrl+B 交接，不改变 /ps 或 /tasks 的现有用途

#### Scenario: Keep the terminal row when progress is lost
- **WHEN** 任务简述包含较长中文，子进度被全部丢弃，结果正文超过主线预览限制
- **THEN** 主线安全截短简述并从已确认结果显示终态，不因缺进度停留在准备中。Ctrl+O 从父历史按调用查看完整任务及冻结预览。无统计凭据时明确不可用，不捏造数字

#### Scenario: Follow an early second completion
- **WHEN** 前项还在搜索，后项收到 awaiting_delivery，用户正阅读后项详情
- **THEN** 后项显示等待交付，未确认的父结果页不提前显示成功、错误或正文。前项随后结束时撤下等待前项的提示，保留后项选择、草稿和滚动位置。后项交付后原位更新为其真实结果

#### Scenario: Preserve individual controls
- **WHEN** 两项简述相同且快速交错更新，用户在窄屏或无色模式通过 Ctrl+Y 切换一项并用 Ctrl+O 查看另一项
- **THEN** 展开状态、统计和任务各自绑定原调用。错误子身份、过时或迟到消息不能改变另一行。历史重开后保留两项终态，不显示活动批次提示

#### Scenario: Ignore repeats and expired waiting updates
- **WHEN** 等待交付快照以同一序号重复到达，或前项已经交付才收到等待快照
- **THEN** 同序号不重复计数、不改变耗时与阅读位置，不显示已失效的等待。若持续拥塞使等待快照全部丢失，仍按可靠父结果正常更新各行

#### Scenario: Distinguish a requested stop from a confirmed cancellation
- **WHEN** 用户已提交停止但尚无回执，随后收到接纳回执，再收到等待交付或父结果
- **THEN** 依次区分提交中、已请求停止、适用的等待交付和真实结论。父结果确认前不得声称已取消。成功先成立时显示原成功。失败或拒绝回执只能提示目标的控制状态，不改写调用结果、更新其他任务或自动重试

### Requirement: An explicit transcript action targets one visible foreground agent

对前台委派，Ctrl+O 列表和详情 SHALL 仅在当前选中项具备本次挂载、本回合、匹配的实时委派启动身份并可操作时显示 `x` 停止提示。交接接纳后立即撤销对应前台确认。后台项使用独立的已配对回执和实时观察重新取得停止资格。前台已确认启动的准备阶段也可请求，无需收到首帧进度。对前台项，仅有历史快照、尚在等待准入、正在等待交付、已知结束、正提交或已接纳停止、父正在取消、选择失效及目标无法辨认时不允许提交。已确认结果页先于终态通知时同样收回操作。完整帮助说明入口与整轮中断的区别。不得在主线将普通 `x` 解释成停止，也不改变其他面板操作。

前台普通 `x` SHALL 只打开当前项的确认。列出角色、本回合内稳定可区分的委派序号、已有安全摘要和仅停止此项的影响。摘要沿用现有最多 160 个 Unicode 码点的展示规则。主线、列表、详情和确认用同一活动序号。允许从详情核对完整任务正文。默认 `Keep running`，显示确认画面后按右方向键明确选中 `Stop agent`，按左方向键改回。只有当前有效选择已实际显示且同一目标仍然成立时，普通 Enter 才能提交一次。打开提示与最终确认均绑定终端已写完的对应画面。浏览、滚动、粘贴、带修饰键的输入和程序刷新不能代替确认。

#### Scenario: Stop the intended one of two identical descriptions
- **WHEN** 同一回合内两个 Explore 的简述相同，用户在倒序列表选中后一项或进入它的原任务详情并按 `x`，或两个合法简述只在展示截断位置之后不同
- **THEN** 列表、详情和确认对同一委派使用一致的序号。按右方向键选中停止并在其显示后回车，只为该项提交一次。完成顺序、刷新、翻页和同名均不能将目标转给另一项

#### Scenario: Keep work by default and retain the reading position
- **WHEN** 确认中直接回车或按 Esc，或选中停止后改回继续并确认
- **THEN** 关闭确认，保留原列表或详情的调用、来源和阅读位置。无控制提交，不触碰草稿、光标、输入历史或队列。Esc 继续逐层返回，Ctrl+O 关闭整个浏览层。Ctrl+C 仍按原语义中断活动父回合

#### Scenario: Require a displayed affirmative selection
- **WHEN** 选择移动后新目标尚未显示便按 `x`，或停止选项的画面被合并、输出写入不完整、尚未写完时收到 Enter
- **THEN** 没有控制提交。不能把本次按键排队留给后续刷新，也不能将它交给下层编辑或审批

#### Scenario: Invalidate stale intent while keeping progress independent
- **WHEN** 用户已选中停止，随后只有同一任务计数更新，或发生窗口缩放、失焦、粘贴、宿主交接、目标变化、父中断、问卷或审批抢占
- **THEN** 纯进度不移动选择或取消同一目标的确认。其余变化撤销肯定选择，恢复后必须重新选择并看到有效画面。焦点恢复和旧按键不能自动提交。失焦报告与回车在同一批输入到达时，仍必须先撤销选择

#### Scenario: Stay safe without progress or color
- **WHEN** 进度全部丢失，用户在窄屏无色终端核对包含长中文简述的活动调用，或者某项已结束但等待提示丢失
- **THEN** 有足够空间时可凭已确认启动按键，选择和两种决定无需颜色即可区分，长简述可滚动核对。显示不全而无法辨认操作时不接受确认。已失效的请求由运行时拒绝，不能停止下一项

#### Scenario: Preserve a waiting outcome and dismiss late replies
- **WHEN** 确认期间目标进入等待交付、已确认父结果或换到新回合，随后收到旧控制回执、迟到进度或旧列表页
- **THEN** 原确认失效，目标不得重新变得可停。等待交付提示撤下后显示仍在等结果，不得退回运行、重新开放停止或提前显示取消。仅按所属调用的真实事实更新，返回历史界面只供阅读

#### Scenario: Consume obsolete confirmation keys
- **WHEN** 确认已撤销但下一层尚未显示，用户继续按方向键、`x`、Esc 或 Enter，或同一目标被移开又选回，旧的肯定画面回执迟到
- **THEN** 旧选择和相关按键不能停止任何项、移动新选择、提交草稿、批准工具或回答问题。新目标重新核对，重新打开时从默认继续开始。可见确认中 Esc 仍可返回，Ctrl+C 保留父中断语义

#### Scenario: Settle two requests and one unavailable target
- **WHEN** 在 A 的回执到达前又为 B 确认停止，A 已结束且其等待快照丢失，B 仍在运行
- **THEN** A 的 `subagent_mismatch` 只将 A 标为当前不可停止，在真实结果到达前不再提供动作。B 的回执只更新 B。提交后关闭确认并留在原列表或详情，返回主线仍可看到各项状态

#### Scenario: Distinguish delivery failure from an unavailable result
- **WHEN** 交互操作确定未投递、接纳前已撤销、等待结束但接纳与否不明、宿主失去控制输出，或父回合因持久化或清理故障结束且没有目标的工具终态
- **THEN** 确定未投递或接纳前已撤销时只清除对应在途状态并给出固定提示，目标仍有效时可重新打开确认。接纳与否不明、控制输出丢失或父失败时撤销关联操作，未结项只提示结果未确认，不得永久显示提交中、猜测已取消、构造持久错误或自动重试

### Requirement: A visible single foreground agent can be moved to the background

普通交互主线 SHALL 仅在已收到当前目标的有效交接资格，且原行可见、聚焦、草稿完全为空、没有补全、速查或其他面板时，显示 `Ctrl+B to run in background` 或等义紧凑提示。使用默认 tmux 前缀时说明 Ctrl+B 的透传操作。仅普通 Ctrl+B 能提交一次终端已完整写出的目标。画面或焦点变化时重新校验。仅同一目标计数更新可以沿用可见资格。失效后即使目标位置相同也须等待新的有效画面。单项停止确认、父中断、失焦、粘贴、过期观察、目标更换、待显示的帧及无法完整辨认操作时均禁止交接。帮助须说明适用条件、如何查看、停止及两种回执的区别。

#### Scenario: Move a slow investigation without another output block
- **WHEN** 唯一 Explore 没有产生进度，但已实际启动满两秒且当前显示了合格提示，用户按 Ctrl+B
- **THEN** 当前行显示交接中，立即撤销前台操作。收到控制回执仍不显示已交接。原生配对确认后才显示后台，提供 Ctrl+O 入口。重复按键不增加后台项

#### Scenario: Distinguish rejection from an uncertain handoff
- **WHEN** 用户按键后请求确定未投递、被明确拒绝、接纳结果暂不可知，或交接回执已确认而配对尚未安装
- **THEN** 确定未投递时给出失败提示，仍须有新的有效画面才能再试。拒绝后撤销旧资格。结果不明时撤销操作并等可靠更新，不重发、不猜测成功或停止。仅有回执时仍显示交接中，不开放后台停止

#### Scenario: Keep editing and navigation intact
- **WHEN** 用户正在回看导致原行不可见、使用历史或补全、从失焦中恢复、调整窄屏尺寸或在另一个面板按下 Ctrl+B
- **THEN** 保留原焦点、输入、导航与阅读位置，不对未展示的目标提交。过期按键不能排队到下一次有效提示

### Requirement: A background investigation remains reachable through its original call

后台委派 SHALL 沿用原调用行及 Ctrl+O 列表、详情。显示可区分的来源关联号、角色、安全摘要及已确认统计，清楚区分交接中、后台运行、停止已请求、清理或保存中、本地结果待交付和已进入上下文。独立结果须区分成功、截断、停止、失败、超时和不确定。交接回执、原任务和结论可分别核对。结论因窗口不足未能交付时说明原因，保留本地可读的全部冻结预览。不得用统计或控制回执提前显示真实结果，不假定远端已收到消息。

当前线程存在活动或待交付项时，原行离开窗口也 MUST 能通过紧凑提示和 Ctrl+O 定位。首次打开时取得包含原项的有界详情页。已有浏览保留选择、滚动位置和阅读锚点，禁止固定额外历史页、扫描所有旧页或按简述匹配。父等待冲突操作时明确给出阻塞项关联号及查看入口，只在可停时显示停止提示。继承的未投递结算标明仅供历史查看，已被压缩的报告不能宣称当前模型窗口仍有原文。

后台停止 SHALL 沿用 `x`、默认 `Keep running`、右移至 `Stop agent` 并在画面实际显示后回车。列表和详情都须能核对原关联号、角色和影响。后台资格只来自本次挂载中已配对且仍可停止的原目标，允许在父空闲时操作。不得凭原工具已有交接回执、旧回合结束或原行已不在主线缓存中判定后台任务结束。焦点切换、操作类别变化、页面过期或源身份失效时撤销旧选择。无颜色、长中文、丢进度或跨回合时仍须可辨认。状态无法确认时撤销动作，禁止自动重发。

#### Scenario: Find and stop an older live call
- **WHEN** 原行已翻出主线，后续回合正在等待新委派或处理其他工具，用户从 Ctrl+O 核对旧项并明确停止
- **THEN** 沿用正常分页预算，目标为原后台项。当前回合和草稿保留。若确认之前旧项已经结束或身份改变，动作失效，不能落到其他行

#### Scenario: Stop while the source turn is no longer active
- **WHEN** 父已空闲，原工具行已有交接回执，主线无原调用缓存，当前观察仍提供同一后台项的停止权
- **THEN** Ctrl+O 可定位该项，核对并完成确认后只发送一次后台停止。不得要求活动父回合、另开聊天回合或向前台停止入口发请求。新审批抢占或旧项已结束时撤销确认

#### Scenario: Read the true outcome after a stop request
- **WHEN** 停止回执到达后，已有被接纳的子终答最终同步成功
- **THEN** 先报告停止请求，再以真实结算显示成功。原交接回执不变，详情标明结论是否已进上下文，不能显示两次完成

### Requirement: Completion notices are local and follow settlement order

当前交互挂载 SHALL 对观察起点之后安装的每个后台结算按本线程结算序号提供一次紧凑可见通知。合并进度时有界补取，通知不占模型输入或任务清单，不移动焦点或阅读位置。与审批、提问或窄屏冲突时保留待读提示，恢复可见后继续。已完成的历史只供回看，恢复或重新观察不得重放旧通知。只在展示该项的完整通知帧真正写出后推进已显示位置。取得查询结果、将提示排入界面、发布报告或用户查看详情均不能代替通知显示。

#### Scenario: Settle while another surface owns focus
- **WHEN** 用户正在审阅早期内容或回答问题，后台结算到达多次重复刷新，随后切换到另一回合并恢复同一线程
- **THEN** 原界面不被抢占。活跃挂载中只通知一次，消息不携带未经核验的正文。恢复仅显示已安装状态和待交付入口，没有额外通知、模型调用、任务清单或 /ps 项

#### Scenario: Do not lose or replay a coalesced notice
- **WHEN** 第一份结算与原生交付已同时可见，通知帧被合并或未完整写出，此后又有另一项结算，列表与通知查询乱序返回
- **THEN** 可见空间恢复后按原线程序号依次显示两份安全摘要，各自只确认一次。过期回复不得推进游标、抢占焦点或再次提示。换挂载后旧提示不补弹
