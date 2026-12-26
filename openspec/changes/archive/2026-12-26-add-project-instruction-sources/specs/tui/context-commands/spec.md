## ADDED Requirements

### Requirement: Context shows the frozen project instruction list separately from estimates

交互聊天的 `/context` SHALL 在现有可滚动面板的预算与缓存摘要之后展示独立的项目指令分组，标明本进程冻结和项目根相对路径的含义，给出实际入选数量及整体字节预算截断状态。有来源时从 1 开始按原顺序编号，每份文档占一个逻辑条目，以项目根相对路径呈现。MUST NOT 排序、按文件名合并、补全缺失层级、推断未入选数量、标记某一项被截断或暗示服务端已接收或遵守了指令。

来源分组 SHALL 独立于普通已提交窗口的分类和总量。沿用同次查询的已有项目指令汇总估算，缺失该分类时不补造。MUST NOT 分摊逐文件 token、改变上限和压缩阈值，或将项目字节截断解释为上下文超限。正文、绝对目录和来源清单不得追加到聊天主线、输入历史、其他面板或常驻行。原有命令参数和本地回忆规则保持不变。

当分组位于首屏下方时，常规尺寸（80×24）的面板 SHALL 就地提示可向下查看。若快照已截断，首屏及分组标题滚出视口后的长清单仍须提示项目指令截断。提示不含路径、不占用额外正文行，不干扰原有退出和滚动提示。窄屏可省略辅助提示，分组内的完整说明仍可通过滚动查看。

#### Scenario: Inspect a complete nested set
- **WHEN** 快照完整保留 `AGENTS.md` 和 `lib/AGENTS.md`，窗口未配置
- **THEN** 分组显示冻结、2 份、未截断，依次编号展示两个相对路径。原有项目指令估算只计一次，窗口仍为未配置

#### Scenario: See truncation independently of window pressure
- **WHEN** 字节预算使快照只保留一份文档，整体已截断，普通窗口仍在上限内
- **THEN** 显示 1 份和整体字节截断提示，只列保留项。普通窗口状态与自动压缩提示保持原值

#### Scenario: Distinguish the two empty states
- **WHEN** 一次快照没有候选，另一次因预算不足连首份文档都未保留，两次普通窗口均省略项目指令分类
- **THEN** 前者明确未加载项目指令，后者明确零份入选且因字节预算截断。两者没有路径或虚构的零 token 分类

#### Scenario: Discover details before scrolling a long list
- **WHEN** 80×24 终端首次打开面板，已截断的来源分组在可见区下方且路径折行后超过一屏
- **THEN** 首屏能发现项目指令详情和截断提示。向下翻页可读到分组的冻结说明、路径基准和字节截断原因，End 可见末项及截断提示，向上仍能读到首项，窗口与缓存信息保持原顺序

### Requirement: Source inspection follows the lifetime of the accepted context panel

TUI SHALL 仅在当前聊天挂载中已接纳且仍有效的 `/context` 查询收到匹配、有效、可用于打开面板的快照时，从该挂载的宿主读取一次冻结来源并与窗口一起展示。仅有提交返回或接纳回执时不得读取来源。查询被拒绝、撤销、过期、解码失败或只允许更新 effort 观测时，MUST NOT 读取或安装来源。其他命令及常驻状态更新不得触发读取。

面板 SHALL 持有本次只读结果。重绘、导航、缩放、流式输出和高优先级交互覆盖期间，来源展示 MUST NOT 再次读取宿主、访问文件或改变清单。后台已有操作、草稿、队列、审批、问卷、Hook 信任、取消和会话交接规则保持不变。面板关闭、控制流关闭、作用域替换或挂载退役后不得沿用旧结果。新挂载即使指向相同线程，也只接受自身的查询。重新绑定其他作用域时，未接纳的查询须一并撤销并返还原稿，旧回执不得锁住输入。

#### Scenario: Receive a valid reply once
- **WHEN** 用户在活动回合查询，依次收到接纳结果、有效上下文快照和后续常驻状态更新，并滚动、缩放、按 Esc 关闭后再次查询
- **THEN** 接纳时尚未读取来源，每次成功打开仅取一次。后续更新与重绘不改变已打开的内容，Esc 只关闭面板。面板获得焦点时按 Ctrl+C 仍在关闭后走原有取消路径

#### Scenario: Discard a superseded reply
- **WHEN** 快照到达前，Esc、新的共享面板查询或 `/diff` 已撤销原查询的展示资格，或原操作代次失效、挂载退役
- **THEN** 迟到快照不读取来源、不重开面板、不影响新查询及已结算的草稿。原有允许的 effort 观测仍按既有选择序号处理

#### Scenario: Respect a later cancellable operation
- **WHEN** 查询已接纳但快照未到，用户提交普通输入、切换模式、进入方案审阅、编辑或保存标题，或打开转录详情、插件、任务等会被面板遮盖的视图
- **THEN** 旧查询失去展示资格。无论迟到快照在取消键之前或之后送达，均不读取来源、不抢占新操作的取消键。合法 effort 观测仍可更新。

#### Scenario: Dismiss candidates while a snapshot is pending
- **WHEN** 查询已接纳但面板尚未打开，用户输入新的命令前缀并在候选可见时按 Esc
- **THEN** 界面仅收起候选，保留草稿和光标，不取回队列或停止回合。待展示的查询同时失效，迟到快照不得读取来源或打开面板

#### Scenario: Reject a reply from a previous mount with matching IDs
- **WHEN** 同一会话和线程重新挂载，两次挂载的首个查询具有相同请求 ID。新查询已接纳，先送达旧挂载的有效快照，再送达新挂载的快照
- **THEN** 旧消息不读取任何挂载的来源，不结算新查询。新消息只读取当前宿主一次并打开当前面板

#### Scenario: Preserve higher priority interactions
- **WHEN** 查看时出现审批、问卷或 Hook 信任请求
- **THEN** 高优先级交互独占输入，决定按键不同时滚动或关闭面板。返回仍有效的面板时保持原来源和有效阅读位置，不重复调用宿主

#### Scenario: Keep replies with their originating chat
- **WHEN** 聊天内选择器暂时遮挡来源会话，此前已接纳的查询收到有效快照
- **THEN** 仍在挂载的来源会话可在后台结算自己的查询，不抢走选择器焦点。交接取消可回到原会话。进入退役后不再读取或显示旧来源，接管成功的目标没有继承原面板

### Requirement: Instruction paths remain readable and safe in a terminal

面板 SHALL 在布局前把路径内的换行、制表、终端控制序列、双向格式控制和 Unicode 行段分隔符转成可见的单行转义文本，保留可打印中文和目录层级。不得执行路径内的控制指令或允许其伪造条目。长路径 SHALL 依显示列宽折行，仅首行显示编号，所有路径续行有独立标记并保留原有空格。用户可通过原有导航阅读，不把视觉折行计为额外文件或预算截断。无色终端用文字传达状态，极小尺寸优先保留可用的关闭操作。

#### Scenario: Inspect an unusual directory safely
- **WHEN** 项目相对路径含中文、空格、引号、换行、ESC 和双向控制字符，且超过一行
- **THEN** 该路径有且仅有一个序号，控制字符显示为转义文本，无额外终端操作。常规宽度下可滚动读到完整文件名和后续来源

#### Scenario: Distinguish continuation text from a second file
- **WHEN** 合法目录名的普通字符恰好在换行后以 `  2. AGENTS.md` 开始，用户滚动至上一行已不可见
- **THEN** 新行仍有明确的续行标记，不能冒充第二份文件。真实下一项保留独立编号，放大后路径内容和数量不变

#### Scenario: Resize while reading
- **WHEN** 无色终端缩至路径前缀后仅剩两列，目录名含占四列的 `⸻`，随后缩至单列或仅能容纳页脚，再放大查看
- **THEN** 滚动位置仍在有效范围内，无法同时容纳标记和字素时可暂隐路径，不能溢列或显示无标记的片段。关闭操作始终可用。恢复空间后可阅读原状态及全部条目，无额外查询或输出到聊天主线
