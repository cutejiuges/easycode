## ADDED Requirements

### Requirement: Prompt search respects the active input owner

聊天编辑框中的普通 Ctrl+R SHALL 先按既有规则取回最早的返还输入。没有返还项且编辑器可用时，它 SHALL 打开当前会话的输入历史搜索，收起速查、命令、技能和文件候选。普通键指非粘贴且不带 Alt 的按键。已有排队项、队列已满、活动回合及可编辑的手动压缩均不单独阻止搜索。等待提交、取回、模式确认、操作启动、停止清理或会话交接时 MUST NOT 打开搜索。会话选择器列表中的 Ctrl+R 仍刷新。

搜索独占按键。Esc SHALL 仅关闭搜索。Ctrl+C 关闭搜索，只有存在可停止目标时才按当前身份停止一次。审批、问卷和 Hook 信任优先，解除后在原聊天恢复搜索。流式输出、正常回合结束、Plan 邀请及新返还项均不得抢走搜索焦点。会话关闭、退役、替换编辑来源或重新挂载时 MUST 清除本次搜索。被消费的按键不再交给下层。

#### Scenario: Recover a returned input before searching
- **WHEN** 草稿非空且有两条返还输入，用户逐次按 Ctrl+R
- **THEN** 每次至多取回队首一项，合并超限时草稿和托盘均不改变，取回成功或失败的这次按键均不打开搜索。返还项全部处理完后再按一次才打开空查询

#### Scenario: Keep queue control outside the search
- **WHEN** 活动回合有排队输入，用户从空稿速查进入搜索，输入关键词得到两条匹配。此时有输入返还，用户继续按 Ctrl+R、Ctrl+D、Ctrl+B、Ctrl+O，最后按 Esc
- **THEN** 搜索内仅 Ctrl+R 浏览较早匹配，其他按键没有丢弃、交接或打开详情。界面提示有返还输入。Esc 不取回、不停止，回到聊天后可显式取回

#### Scenario: Respect a pending operation
- **WHEN** 已接纳的启动请求尚未取得回合身份，或正在等待取回、Plan 实施启动或压缩停止清理，用户按 Ctrl+R
- **THEN** 不打开搜索，不缓存快捷键。原操作照常结算。回合正式开始后即使原请求仍在，也允许用户再次按键搜索

#### Scenario: Prioritize a blocking request and resume the same search
- **WHEN** 用户已选中较早匹配，期间出现审批、问卷或 Hook 信任，并在该界面操作和缩放
- **THEN** 搜索隐藏且不接收这些按键。解除后原查询和选择仍在，草稿、有效的控制结果及新内容提示保留。若其间发起停止，等待清理时不能回填或重复停止。旧聊天退役后，下一次挂载没有旧查询或可接受的旧结果

#### Scenario: Stop only active work
- **WHEN** 分别在空闲空稿、普通活动回合、随回合进行的自动压缩和独立手动压缩期间打开搜索并按 Ctrl+C
- **THEN** 空闲时只退出搜索，不退出应用。普通回合和自动压缩只中断所属回合，手动压缩只停止该次压缩。均不提交草稿，不给后续工作留下中断意图

### Requirement: Prompt search uses the current bounded recall window

搜索 SHALL 只取打开时本线程上下键召回的实际窗口。窗口沿用已有的换行规范化、全空白过滤和相邻同文折叠规则，最多 100 条、正文合计不超过 8 MiB、单项不超过 4 MiB。超出预算先淘汰最旧项，再按搜索规则去重。只包括恢复进入该窗口的用户原文、本进程已接纳的对话输入、已提交的 Plan 实施正文和已有的可召回本地命令。MUST NOT 从其他会话、磁盘、返还托盘、未提交草稿或转录补入候选，不额外收录助手回答、工具、Hook、推理、Skill 正文或文件内容。

空查询 SHALL 隐藏历史正文，不可接受。非空查询在每条完整输入内按连续子串匹配，ASCII 字母忽略大小写，其余字符精确匹配，不修剪空白，不做 Unicode 归一化。按最近到最早排序，完全相同的原文保留最近一次及其意图，不重写普通召回列表。有效查询变化回到最近命中。Ctrl+R 或 ↑ 找较早一项，↓ 找较新一项，边界不循环。无历史、等待输入查询和无匹配须可区分。结果失效后 MUST NOT 接受旧匹配。

#### Scenario: Find a later line without including other sources
- **WHEN** 恢复会话后，某条用户原文最后一行含 `Retry 支付`，助手回复和文件内容也含这段文字，另一条较旧的输入已被淘汰
- **THEN** 搜索 `retry 支付` 仅匹配窗口内该用户输入，预览能看到命中位置，省略的部分有提示。搜索不会读回被淘汰的输入

#### Scenario: Navigate unique matches without changing recall
- **WHEN** 窗口从早到晚有 `Check A`、`check B`、`Check A`，用户输入 `check`，连续向前再向后浏览
- **THEN** 首项为最近的 `Check A`，较早一项为 `check B`，到边界仍保留当前项，返回后仍有两项。关闭搜索后普通上下键仍可依次到达原三条

#### Scenario: Keep an open search stable while history changes
- **WHEN** 先前被退回的对话输入已从托盘丢弃但仍在召回窗口中，搜索期间 Plan 实施正文正式提交，追加到普通历史且挤出最早一项
- **THEN** 本次搜索的候选、计数、已选原文和顺序保持不变。下一次打开按新的召回窗口取值。取消不撤销新增事实，回填也不消费或重新排队任何输入

#### Scenario: Keep empty and failed searches inert
- **WHEN** 用户打开搜索，先输入命中的查询，再追加至无匹配并按 Enter，最后按 Ctrl+U 清空并按 Tab
- **THEN** 只有实际选中可辨认匹配时才可回填。无匹配和空查询不展示旧结果、不退出搜索、不改草稿

### Requirement: Prompt search edits the query independently

搜索 SHALL 以空查询开始。普通文字、空格、多字符输入和显式粘贴只编辑查询，最多 256 个 Unicode 码点。粘贴中 CR、LF、Tab 各转为一个空格，其他控制字符、非法码点或超限输入整次拒绝，给出不含输入正文的英文提示，保留原查询与选择。空粘贴无操作。Backspace 或 Ctrl+H 删除最后一个完整字素，Ctrl+U 清空，空查询继续删除不退出。粘贴内的按键、Alt+Enter、Ctrl+J、Shift+Tab 和其他未分配按键 MUST NOT 选择、提交或执行聊天动作。

#### Scenario: Type and paste a query without invoking the composer
- **WHEN** 搜索中键入 `?`、`/`、`$` 或 `@`，粘贴含 CRLF 和 Tab 的文字，再按 Alt+Enter、Ctrl+J、Shift+Tab
- **THEN** 特殊前缀仍是查询文字，CRLF 变为两个空格，Tab 变为一个空格。没有速查、补全、模式切换、回填或提交

#### Scenario: Reject the whole invalid edit
- **WHEN** 查询中已有中文、组合重音和 ZWJ 表情，用户删除一个字素，再分别粘贴含 Esc 的文本及超出剩余容量的文本
- **THEN** 删除不拆字素。每次拒绝均保留原查询、选择和草稿，提示不回显被拒内容。下一次有效编辑或清空后撤下错误，按新查询重新匹配

### Requirement: Prompt search accepts only the visible selection

搜索 SHALL 显示当前会话范围、查询、匹配位置和命中附近的摘要，最近项靠近下方查询框。选中标志与首处命中在无色时仍可辨认。控制和双向字符仅作安全显示。查询尾部与插入点一致，具备可靠定位时沿用真实终端光标，失焦或被覆盖时撤下。搜索不移动背景阅读位置，不提供背景点击、滚动或按键目标。

接入整帧写入确认的终端 SHALL 只允许接受本次挂载、当前焦点和尺寸下已经完整显示的当前匹配。查询、选择或有效几何变化后须重新显示。回到可编辑聊天画面前，连续普通 Enter 或 Tab MUST NOT 触发发送、执行命令或接受补全。缺少帧回执能力的界面沿用本地键盘交互，仍只允许接受可辨认的当前项。空间不足时不能盲选或暗中移动，仍可关闭或停止工作。

#### Scenario: Never accept a replaced or unpainted result
- **WHEN** 可见匹配为 A，用户切到同样宽度的 B，或改为同长度查询，先后发生合帧、旧帧迟到、失焦、重新获焦或短写
- **THEN** 之前的画面不能确认新匹配。正常写出当前结果前的 Enter 和 Tab 不回填、不延迟执行。相同选择和布局下的流式刷新不要求用户反复等待。短写沿用原输出失败处理

#### Scenario: Prevent repeated selection keys from submitting a draft
- **WHEN** 用户在已显示的结果上按 Enter 或 Tab，编辑框尚未完整显示时紧接着再按确认键
- **THEN** 仅第一次回填，后续确认不发送、不排队、不打开或接受补全。显示当前编辑框后下一次独立按键才按普通规则处理。审批等更高优先级操作继续由各自界面接收

#### Scenario: Keep selections and Unicode text identifiable across a resize
- **WHEN** 命中在长输入末行、组合字素内部或控制字符旁边，窗口从 80×24 缩到 28×10、1×1 再恢复
- **THEN** 28×10 可搜索和导航，摘要标记命中及省略方向，预览无控制序列注入或越界。极小窗口不接受文本、移动或回填，恢复后查询、选中身份不变。摘要、样式和省略标记均不进入原文

### Requirement: Prompt search restores an editable draft and its intent

普通 Enter 或 Tab SHALL 只用选中条目的完整召回原文一次性替换当前草稿，光标移至末尾，结束普通历史浏览，抑制命令、技能和文件补全。关闭而未接受时 SHALL 保留原草稿、字素光标、普通历史导航和原样发送确认。历史同时追加时，保留仍可召回的位置和浏览前的工作稿，不复活已淘汰条目。

与当前或浏览前受保护草稿完全同文时 SHALL 保留原有保护，优先保留尚需原样发送确认的草稿。其他结果以最近同文条目的意图为准。首词未改变时，已知的普通正文和显式技能意图优先于同名命令。原有本地命令维持命令语义。本进程新接纳的默认对话输入在其自身提交事实到达前沿用正常解析，之后新开的搜索以该次提交是否携带技能为准。禁止从显示文字推断已加载的技能，迟到的提交不得改变其他同文条目的意图。仅实际改变首词才解除其意图保护。下一次独立操作才允许按原规则续行、确认、执行命令或准备输入，提示 SHALL 与实际动作一致。

#### Scenario: Restore a draft under active history navigation
- **WHEN** 用户从带空白和多行的半成稿上翻，打开搜索并修改查询，缩小再放大窗口，按 Esc 后下翻越过最新项
- **THEN** 搜索关闭时仍在原召回位置。越过最新项后恢复之前保存的工作草稿和光标，没有被搜索词或预览覆盖

#### Scenario: Preserve the selected text and intent
- **WHEN** 用户分别回填带缩进和尾换行的多行输入、原为正文的 `/compact @src/x`、原为技能的 `/model` 或本地命令 `/effort help`
- **THEN** 保留完整召回字节，绝不立即执行。另行提交时第一项按当前交互规则准备，第二项不压缩且保留字面文件引用，第三项按当前来源准备技能，不可用时保留草稿并报错。最后一项才执行原本地命令

#### Scenario: Resolve duplicate text and keep the rewind guard
- **WHEN** 同一原文先后曾是不同意图，用户从普通草稿和同文受保护的历史分支草稿分别接受该结果
- **THEN** 普通草稿使用最近一次意图。历史分支草稿保留其原意图和原样发送确认，即使用户先上翻到别项再搜索回来。普通提交键打开确认并默认返回编辑。更改参数解除原样确认但保留首词意图，移动光标或缩放不解除任何保护

#### Scenario: Bind a late confirmation to its original input
- **WHEN** 两份同文对话输入先后进入召回，较早一份的提交确认在同文折叠之后才到达。用户打开搜索，期间较新一份的技能提交也得到确认
- **THEN** 较早确认不改写最近一项。本次搜索仍按打开时的意图回填。下次搜索保留较新输入的已确认技能意图。关闭搜索后，其他输入接纳失败时恢复草稿也不能丢失这项已确认事实

#### Scenario: Show the action that the restored draft will perform
- **WHEN** 原为字面正文的 `/new` 回到编辑框，随后用户按普通 Enter，或用户回填以反斜杠结尾的普通正文并按 Enter
- **THEN** 前者不提示或发起创建会话，仍需原样确认时提示确认。后者按原续行规则处理，不发送。只有真正按创建命令分派的输入才可提示创建

### Requirement: Searching prompts has no execution or persistence effects

打开、修改查询、导航、缩放、退出和回填 SHALL 仅操作本地界面。搜索本身 MUST NOT 触发历史正文补读、工作区发现、附件准备、网络、工具、权限请求、Hook 执行、排队、会话写入或增加输入历史。已有操作仍按各自身份结算，用户明确停止或撤销在途文件候选沿用原路径。旧的补全和局部反馈不得重新打开候选或改写回填结果。查询及展示状态不得写入会话、模型请求、诊断日志、遥测或缓存来源。无头输入和外部控制协议维持原行为。

#### Scenario: Continue the same conversation after searching
- **WHEN** 在已提交历史、输入意图、实际附件、上下文来源与推理设置一致的条件下，一条路径手输，另一条先搜索并回填，再各自显式提交相同最终文本，随后对照未中断与恢复续写
- **THEN** 正式提交前检索与回填没有新增请求或日志事实。两种 Provider 分别保持请求规范字节、原生项顺序和缓存指纹一致

#### Scenario: Discard stale completions and preserve live facts
- **WHEN** 在文件候选尚未返回时打开搜索，期间收到旧文件结果、设置回执和实时消息，随后回填另一条输入
- **THEN** 旧候选与过期的局部反馈不能覆盖当前输入。仍有效的设置观测和真实消息保留，返回聊天时能看到期间的新内容，搜索操作没有额外读取附件、发起文件搜索或补读历史正文
