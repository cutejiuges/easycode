# tui/turn-change-review Specification

## Purpose

让开发者在交互聊天中随时核对本轮已提交的文件修改与前台命令结果。运行时更新已打开的视图，恢复后保留可追溯的调用顺序、结果归属与不确定性。

## Requirements

### Requirement: Review follows one local turn

在聊天编辑器可操作的空闲或普通运行状态下，用户 SHALL 能以无参 `/changes` 打开只读面板。当前范围 SHALL 是本线程已确认开始的活动回合，空闲时为本线程最近开始的一轮，包括随后失败、取消或恢复收口的回合。无本地回合与本轮无相关调用 MUST 分别说明。禁止向前搜索最近有修改的回合、混合祖先历史，或按最近一条输入重新切轮。

#### Scenario: Open while work is in progress

- **WHEN** 上轮写过文件，本轮已开始，当前只有文本、只读工具或同轮追加输入
- **THEN** 显示当前轮尚无 Patch、Write、Exec，后续相关调用自动出现，无需关闭重开

#### Scenario: Start without committing input

- **WHEN** 本地回合已确认开始，但首条输入尚未提交，此时打开审阅，随后该回合在输入提交前失败
- **THEN** 开始后即显示新轮无相关调用，结束和恢复后仍可定位该空轮，不显示上轮的文件或命令

#### Scenario: Do not select an unstarted turn

- **WHEN** 新输入仍在排队、在开始前被拒绝或取消，或执行独立手动压缩
- **THEN** 所选回合保持不变。只有新的回合开始已确认时才切换

#### Scenario: Preserve local scope after resume and branch

- **WHEN** 恢复的最近一轮仅有开始和失败事实，或新分支只有祖先的修改
- **THEN** 前者显示本轮无相关调用，后者显示尚无本地回合，不把先前调用统计为当前线程的修改

### Requirement: Review distinguishes operations from workspace state

列表 SHALL 仅按模型调用顺序显示本轮 Patch、Write、Exec，每次调用保留独立位置。仅确定成功的 Patch 与 Write 计入文件汇总，按完整的已确认相对路径去重，并对重复路径显示成功操作次数。Patch 的增加、删除和替换数按次展示。Write 区分创建和覆盖，字节数与行数是写入总量。汇总和逐次记录 MUST 区分，不据此声称工作区净变化。

#### Scenario: Keep repeated operations visible

- **WHEN** 同一文件先被创建，随后两次 Patch，其中一次冲突，最后成功覆盖
- **THEN** 可见四次调用、一个确认路径和三次成功文件操作。冲突独立可见，不计入成功数。覆盖行数不会与 Patch 增删行相加

#### Scenario: Attribute the effective target

- **WHEN** 前置 Hook 将候选路径从 A 改到 B，最终对 B 成功执行，后置检查失败
- **THEN** 仅 B 计入文件统计，标出改写和后置检查结论，详情仍可核对原输入。无生效候选的拒绝仅展示原请求与拒绝事实

#### Scenario: Retain material status in a narrow view

- **WHEN** 文件写入成功且后置检查失败，或生效输入已被改写，用户在普通或窄屏查看选中项和结果详情
- **THEN** SHALL 保留执行结论和独立的失败、改写提示，优先于路径与计数。详细检查仍可按原授权查看，空间不足时明确提示放大

#### Scenario: Keep external changes outside the report

- **WHEN** 用户自行编辑文件，或 Shell 命令、Hook 可能改变工作区
- **THEN** 不据此增加文件条目。审阅没有 Git、回滚或历史逐行差异，不重读当前文件补历史，不断言没有其他修改

### Requirement: Only confirmed outcomes advance review totals

审阅 SHALL 根据已提交事实区分待处理候选、检查中、已准入未完成和已提交结果。只有当前有效的交互审批界面可显示待用户决定并接收操作。审阅 MUST NOT 从候选、准入、结果或未出现交互提示推断审批来源、决定或历史审批过程。`denied`、`conflict`、`error`、`cancelled` 和 `outcome_uncertain` MUST 各自可辨，均不计入成功。回合结束仍没有已确认结果时 SHALL 标明结果未确认，不继续宣称正在执行，不合成任何工具终态。Shell SHALL 区分工具结果和进程退出，展示可用的生效命令摘要、已知耗时及退出码。未知值不得填零。

交接回执 SHALL 只表示交接，既不增加成功数也不代表进程结论。仅当前激活的匹配观察可标注仍在运行。实际退出后按最新观察标明排空或待保存。迟到的旧回执与旧快照不得覆盖已确认的结论。实际结算仅更新来源回合的同一 Shell 项，禁止增加调用计数、推断文件变化或改变当前审阅回合。

#### Scenario: Observe a write across approval and cancellation

- **WHEN** 用户批准 Write，执行已准入但尚无结果，稍后成功结果已提交，回合再被取消
- **THEN** 批准和准入均不增加文件数。结果确认后只增加一次，回合取消不抹除这次成功

#### Scenario: Preserve the distinction between a grant and execution

- **WHEN** 文件操作沿用会话授权而没有弹出审批，或审批通过后在执行准入前取消
- **THEN** 不补造一次交互审批，未准入的操作不得显示已执行，只有确认成功才累计。恢复后的结果与实时已提交事实一致，不再请求审批

#### Scenario: Interpret a nonzero exit accurately

- **WHEN** Shell 工具正常收集进程退出码 7，另有一条命令在启动前被拒绝
- **THEN** 前者显示非零退出与 7，不标为测试通过或启动失败。后者显示拒绝，不推断退出码、执行耗时或文件修改

#### Scenario: Distinguish a missing result from recorded uncertainty

- **WHEN** 结果写入无法确认，恢复后有明确的 `outcome_uncertain` 补偿结果
- **THEN** 确认前只显示缺少结果，恢复后显示已记录的不确定结论。两者均不计成功，不因审阅重试工具

#### Scenario: Review late completion against its source
- **WHEN** 上一回合的命令在新回合审阅打开时以非零值结束
- **THEN** 不抢焦点、不切回旧轮、不增加新轮统计。查看来源回合时只有一项并显示正确退出码

#### Scenario: Show lost execution evidence honestly
- **WHEN** 恢复时只找到了交接回执，随后补入结果未知
- **THEN** 原项明确显示结果未知，不宣称仍在运行，也不展示虚构的退出或文件统计

### Requirement: Keep the open panel current without stealing focus

面板打开期间 SHALL 持续展示当前轮的提交变化。连续提交时用户无需按键即可在结束前看到已读取的中间结果，结束后自动核对最终结果。只有未固定选择且未被阻塞交互打断的列表可自动跟随末项。用户手动离开末项、进入详情或被审批等界面打断时，刷新 MUST 保留仍有效的调用选择和滚动锚点。下一轮确实开始时 SHALL 切换到新轮，丢弃旧轮内容与旧详情并提示范围变化。问卷、Hook 信任和工具审批优先显示且独占输入，面板在其后继续接收刷新。关闭后后续更新不得自动重开。

#### Scenario: Update a stable selection

- **WHEN** 用户正在读第二次调用，后续结果、检查或新调用依次提交
- **THEN** 无额外按键即可看到更新的汇总与对应行，仍选中原调用。查看该调用详情时同样更新，变化的来源页按现有规则失效

#### Scenario: Resume after a blocking interaction

- **WHEN** 审阅期间出现审批、问卷或信任请求，期间还有结果到达
- **THEN** 只有高优先界面可操作，解除后显示已更新的同轮审阅及有效锚点，按键不穿透，不复用原浏览选择作决定

#### Scenario: Pin the last visible call while reading

- **WHEN** 用户正在阅读第 50 项的详情，第 51 项到达并触发审批，之后同一路径再次写入成功
- **THEN** 审批解除后仍在第 50 项，返回列表保持原页和原调用，展示更新后的整轮统计并提示后续项。用户主动回到末项后才恢复跟随

#### Scenario: Keep refresh and turn changes visible

- **WHEN** 在宽度 24 列且能显示列表的终端上，新轮已开始且仍有刷新在途
- **THEN** 标题 SHALL 同时保留切轮与刷新提示，优先缩短固定标题，不能误示为旧轮或已完成刷新

#### Scenario: Retain notices while retrying a failed refresh

- **WHEN** 新轮列表读取失败，已合并的下一次刷新正在进行
- **THEN** 即使只有 24 列也 SHALL 同时说明切轮、刷新和上次读取失败。此时不提示必须重开，不开放过期详情。无后续读取时才提示重开

#### Scenario: Follow a queued successor

- **WHEN** 面板停留在上轮详情，排队输入获准并实际开始下一轮
- **THEN** 自动返回新轮列表并提示切轮，即使新轮为空也不保留旧数据。旧回复不得覆盖新轮

### Requirement: Review navigation is local and reversible

方向键和翻页 SHALL 浏览可见记录，Enter 仅对有效选择打开同一工具详情。Esc 从详情退到列表，再关闭审阅并按既有规则恢复主线位置与保留的编辑状态。Ctrl+C SHALL 关闭审阅，仅在当下具有可停止操作时沿用现有定向中断和去重规则。面板不得执行、重试、批准、发送聊天或取回输入。普通字符和粘贴不得泄漏到编辑器。显示副本 SHALL 安全转义，在窄屏、缩放和无色模式保留状态含义。

#### Scenario: Inspect a command and return

- **WHEN** 用户打开命令详情，查看获授权的保存输出，再连续按两次 Esc
- **THEN** 先回原调用，再回主线。未重新执行，未触发停止，编辑位置和仍可用的主线锚点保持

#### Scenario: Resume a pending main body

- **WHEN** 在审阅详情中收到可完整补读的长回答并结束回合，用户退出审阅
- **THEN** 主线 SHALL 在原缓存预算内自动恢复可见正文补读，不依赖额外按键，不重复提交或在普通浏览、渲染和缩放时启动补读

#### Scenario: Rehydrate an evicted visible answer

- **WHEN** 主线已补读的单页回答仍可见，审阅详情在四页预算内逐出其正文，随后用户关闭审阅且已有空位
- **THEN** 主线 SHALL 自动恢复丢失的正文，保留已缓存的其他回答，不重复读取在途、已失败或需分页的正文

#### Scenario: Restore visible Markdown on a cache hit

- **WHEN** 主线四份可见回答中有已补读的单页正文，用户查看工具详情再退出，该正文仍在缓存
- **THEN** 返回时 SHALL 直接显示完整可用内容，不因工具详情占用 Markdown 名额而折叠，不重复读取或依赖缩放

#### Scenario: Keep a non-Markdown reading anchor

- **WHEN** 回看锚点落在用户消息或工具活动，审阅期间第四份可见回答提交，先前长回答的单页正文仍在缓存
- **THEN** 返回主线 SHALL 维持阅读位置，非 Markdown 锚点不占用四份文档名额。已有正文直接排版，不额外读取或放宽页数与内存限制

#### Scenario: Prioritize a visible complete answer without a cached layout

- **WHEN** 主线历史超过四份回答，回看时可见长回答已补齐单页正文但没有派生排版，较新的回答在屏外
- **THEN** 主线及退出审阅后 SHALL 优先排版预算内当前可见的完整回答，保留阅读锚点。屏外回答不得挤占这些名额，不为缓存命中项再次补读，不扩大文档数或内存预算

#### Scenario: Preserve visible answers across a main page handoff

- **WHEN** 用户回看多行正文时主线提交，旧视口暂时保留，回复中还有更新的屏外回答
- **THEN** 新主线首次显示时 SHALL 保留仍可定位的各行归属和阅读位置，优先排版仍可见的完整回答，不依赖缩放、按键或重复补读

#### Scenario: Follow the newest complete answer after handoff

- **WHEN** 主线跟随底部，四条短回答都在上一屏内，下一条回答提交并完成单页补读
- **THEN** 主线 SHALL 优先给最新可完整排版的回答保留名额，无需额外按键或重复读取即可看到末尾。回看仍优先保留锚点和可见正文，计划与详情的显式选择继续受保护，四份文档与内存预算不变

#### Scenario: Keep the latest loaded answer through handoff

- **WHEN** 主线跟随底部，旧视口尚未交接，同次提交中多个回答需要单页补读，所需页面超过四页缓存的剩余名额
- **THEN** SHALL 按完整游标优先保留较新的已补齐正文。较早回答放不下时保留真实节选提示，不发起注定无法安装的补读。交接完成即可读到最新回答的末尾，回看锚点和原缓存预算不变

#### Scenario: Make room for a new answer when all body slots are occupied

- **WHEN** 主线跟随底部，主线列表和三条仍可见的旧正文已占满四页，新提交追加两条可补齐的单页回答
- **THEN** 交接时 SHALL 优先保留较新的完整回答，必要时从最早且可替换的旧正文开始让位。仅在补读成功并可安装时替换，失败或需要分页时保留旧页。最新回答末尾无需额外操作即可见，旧项按真实原因提示节选，不反复补读。回看锚点、显式选择及页数上限不变

#### Scenario: Restore recent complete answers when returning to the bottom

- **WHEN** 三份可见正文与主线列表占满缓存，回看、Ctrl+O 浏览或审阅详情期间又提交两份可补齐的回答，用户按 PgDn 回到底部或退出浮层恢复跟随
- **THEN** 主线 SHALL 在恢复跟随时重新按完整游标优先保留最新可见正文。五份回答均可见且可补齐时，保留后三份完整回答。继续回看时保护阅读位置，失败或需分页时不提前回收。不因渲染、缩放或已命中缓存重复补读

#### Scenario: Reclaim a detail page after returning to visible answers

- **WHEN** 主线列表与三份可见长回答已占满四页，用户在 Ctrl+O 阅读较新的推理正文后退出
- **THEN** 主线 SHALL 自动恢复三份可补齐的回答。只有主线确实需要补读的助手回答才按游标享有较新正文优先权。已经离开的推理、用户输入等详情即使较新也可回收。仍在阅读的详情与回看锚点继续受保护，缓存命中的正文不重读

#### Scenario: Release unusable body pages without moving the reading anchor

- **WHEN** 主线有三份可补齐的可见助手回答，用户在 Ctrl+O 查看另一份超过 64 KiB 的回答首页，或查看回看锚点所在的用户输入后退出
- **THEN** 主线 SHALL 在四页内恢复三份完整回答，保留原阅读位置和分页节选提示。只有主线需要且能直接展示的完整助手正文才享有可见或锚点正文保护。不得为已知需要分页的正文反复自动补读，显式翻页与当前详情保护保持有效

#### Scenario: Keep incomplete anchors outside the Markdown budget

- **WHEN** 阅读锚点位于需分页、补读未完成、不可用或仅有节选的回答
- **THEN** 主线 SHALL 保留该行位置、正文节选及其真实提示。未能完整排版的回答不占四份 Markdown 名额，不挤走符合条件的完整回答

#### Scenario: Navigate only readable command streams

- **WHEN** 命令未执行、只有一个可读流或两个流均可读
- **THEN** 共享详情 SHALL 仅提供可用的保存输出入口。无流时切换不发读取，单流时方向键能定位该流，双流时可用 Tab 切换。继承来源、损坏和失权继续执行原授权规则

#### Scenario: Identify saved output in a short terminal

- **WHEN** 在 36 列 10 行的无色终端通过共享详情切换仅保存前缀的 stdout 和保存完整的 stderr，命令另有工作目录与耗时
- **THEN** 详情 SHALL 在可选元数据之前明确当前流、保存完整性及是否已到保存内容末尾。前缀末尾不能误示为完整输出

#### Scenario: Separate saved streams from the frozen preview

- **WHEN** 在共享详情中切换到保存的 stderr，读取尚未完成或已经失败，原模型预览含 stdout 文本
- **THEN** SHALL 明示读取状态，不能把预览当作 stderr 正文。已有预览仍可按原来源查看，切回模型结果和保存输出权限不变

#### Scenario: Interrupt only existing work

- **WHEN** 审阅在空闲时或活动回合中收到 Ctrl+C
- **THEN** 空闲时只关闭审阅，运行时至多请求停止当前操作一次，不能退出进程、误停后续回合或发送草稿

#### Scenario: Leave while a review query retires

- **WHEN** 空闲时在列表或详情读取期间退出审阅，随即使用 Ctrl+G 或 `/resume`，旧查询稍后才完成
- **THEN** 在其他条件允许时两个入口均能按原规则使用，不必重开审阅。审阅退出不解除排队输入、交接或停止清理原有的限制

#### Scenario: Resize without a visible selection

- **WHEN** 终端缩到无法分辨列表项，再输入导航键、Enter 或粘贴文本，随后放大
- **THEN** 不触发隐藏项，不修改草稿。恢复可见时按身份定位，颜色关闭仍能区分等待、拒绝、失败与不确定
