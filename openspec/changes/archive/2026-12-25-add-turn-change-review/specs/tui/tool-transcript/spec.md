## ADDED Requirements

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
