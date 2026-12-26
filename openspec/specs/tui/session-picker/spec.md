# tui/session-picker Specification

## Purpose

提供启动和聊天内可用的交互式会话选择器，使用户能通过有界元数据搜索和显式只读文本预览辨认历史会话，并在确认恢复身份与工作目录后安全进入目标会话，保持终端输入、取消和资源清理的一致语义。

## Requirements

### Requirement: Interactive resume is an explicit startup command

系统 SHALL 提供 `easycode resume [--all] [--config PATH] [--profile NAME]`。`--profile` 参数遵守 `cli/command-discovery`，至多出现一次，缺值、空值、语法非法、使用保留名或重复按用法错误处理。默认范围为当前规范化启动目录；`--all` 仅移除目录筛选。命令 SHALL 要求 stdin/stdout 均为终端，并在打开存储前校验参数与终端条件；不得回退读取其他终端。帮助 SHALL 返回 0 且不打开配置或存储；未知参数、多余位置参数、缺失选项值及非终端输入输出 SHALL 返回 2 和安全英文诊断。

命令 SHALL 在启动界面前加载并验证当前聊天配置，未知配置名等配置错误返回 1。启动目录和已加载的配置集合在本次启动中保持固定，按 `config/json-file` 选定的目标用于启动恢复，进入聊天后以当前已激活配置为准。只有首参数 `resume` SHALL 进入该命令。已有 `--resume <thread-id>`、`--continue`、headless 和独立 `sessions list` 使用现有 CLI 参数及输出约束。可选线程范围 SHALL 按 session/resume 和 session/catalog 包含可恢复的根线程及分支。选择前 MUST NOT 创建 Session journal、读取项目指令、执行工具或发起模型请求。

#### Scenario: Open the picker with valid configuration
- **WHEN** 用户在交互终端使用有效配置执行 `easycode resume`
- **THEN** 界面加载当前目录候选，尚未创建新 thread 或发起 Provider 请求

#### Scenario: Reject usage before resource acquisition
- **WHEN** 用户请求帮助或传入未知选项、位置参数，或 stdin/stdout 任一不是终端
- **THEN** 帮助返回 0，非法调用返回 2，配置和存储均未打开

#### Scenario: Preserve a headless prompt
- **WHEN** 用户执行 `easycode --print "resume"`
- **THEN** 文本作为原有 headless prompt，不进入选择器

#### Scenario: Resolve a named choice before browsing
- **WHEN** 用户在终端以 `easycode resume --profile work` 启动，文件默认项为另一配置
- **THEN** 选择器按 work 检查兼容性，不自动改选。重复参数返回 2，合法但不存在的名称返回 1，两者都未打开会话存储

### Requirement: Discovery and metadata search have explicit bounds

启动和聊天内选择器 SHALL 按 `session/catalog` 对同一次成功协调的当前范围全部合格根线程与分支先匹配再分页，按已提交更新时间和 canonical ThreadID 双降序浏览。当前目录精确匹配规范化 creation cwd，不包含子目录或兄弟 worktree。搜索深度不受单页大小限制，不隐藏其他 Provider 或不同配置的候选。只搜索原始显式标题和 ThreadID、Provider family、wire、model、创建目录组成的元数据，按 Unicode 小写转换后的字面子串匹配。标题独立匹配，不跨标题边界，不解释正则，不搜索正文、父 ThreadID 或分支类型。

可输入搜索时，普通文字、一次到达的多字符文本和粘贴 SHALL 只修改查询，即使内容与快捷键名称相同也不能触发按键操作。空格与路径分隔符 `/` 同样可搜索。输入限制为 256 个 Unicode 码点，已解码粘贴的 CR、LF、Tab 逐个转为空格，非法或超限编辑整体拒绝，保留原查询、选择和列表。退格按字素边界删除。长查询在窄屏仍能辨认正在编辑的末尾，显示裁剪不改变匹配值。键入、清空、切范围、跳转、翻页、缩放和渲染 MUST NOT 扫描 journal 或重新打开 Catalog。

界面 SHALL 说明当前范围与元数据搜索，非空结果展示选中项在全部匹配中的一基序号和匹配总数。区分加载或筛选中、范围无候选、范围有候选但无匹配、读取失败。busy/invalid 警告 MUST 标明全存储范围及可能陈旧或遗漏，切范围或翻页仍保留，不能声称每行都可恢复。窄屏和无色下优先保证查询、所选行、位置和过期或失败状态可辨，完整身份通过详情可读。极小窗口允许提示扩大终端，恢复尺寸后保持选择。

#### Scenario: Search a bounded mixed-provider list

- **WHEN** 当前目录超过 200 条且包含两家 Provider 的会话，只有第 201 条的模型命中输入
- **THEN** 无需先翻页即可看到第 201 条，所选位置为 1/1。模型不兼容仍可辨认，不搜索正文，不能按该行直接切换模型

#### Scenario: Distinguish no matches from incomplete discovery

- **WHEN** 范围有候选、关键词没有匹配且协调报告 busy/invalid
- **THEN** 界面说明本次快照中无匹配，保留不完整提示，不宣称存储中不存在该会话

#### Scenario: Reject excessive pasted search text

- **WHEN** 一次粘贴经空白规范化后使查询超过 256 个 code point
- **THEN** 原查询、选择和列表不变，界面显示安全的输入上限提示

#### Scenario: Treat batched text as search input

- **WHEN** 列表已有选中项，终端一次送达文字 `enter`、`esc` 或 `down`，或用户粘贴包含空格与斜线的路径
- **THEN** 对应文字按字面进入查询，未发生确认、取消、移动或切换搜索模式。详情、预览和跨目录确认中同样不得把批量文字当作操作键

#### Scenario: Search by title without changing scope or identity

- **WHEN** 第 1 与第 201 条是仅标题大小写不同的两个匹配，其他目录也有同名会话
- **THEN** 当前目录查询同时列出这两个独立 ThreadID，扩大范围后才包含其他目录的结果。其他元数据仍可搜索

#### Scenario: Avoid matching across the title boundary

- **WHEN** 查询只匹配标题末尾与另一个元数据字段开头拼成的字符串
- **THEN** 该条目不因拼接命中，查询完整标题或原元数据仍按各自规则返回

#### Scenario: Keep branch lineage out of the search keys

- **WHEN** 已加载分支的父线程 ID 未出现在该分支既有可搜索元数据中，用户搜索该父 ID
- **THEN** 不因分支血缘命中该行。使用分支自身的标题或完整 thread ID 仍可辨认和选定该分支

#### Scenario: Keep the query and global position across resize

- **WHEN** 在第 201 个匹配项处缩窄终端，再恢复原尺寸，期间开启无色显示
- **THEN** 原查询、选中 ThreadID 和在全部匹配中的位置不变，不出现仅覆盖最近 200 条的说明。恢复后可查看完整身份

### Requirement: Keyboard routing preserves explicit selection and cancellation

界面 SHALL 支持上下键、PageUp/PageDown、输入搜索、Ctrl+A 切换范围、Ctrl+R 刷新、Ctrl+V 预览、Tab 详情和 Enter 请求恢复。上下移动一项，翻屏按本次可见候选行数移动，跨越内部页界不额外停顿等待用户再次按键。首末项不循环。连续导航 SHALL 在同一匹配集合内以尚未到达的目标位置为基准累计位移并限制在首末项之间，不因迟到页面反向跳转。窗口上下滚动应保持选中行可见，页边界或不足一页的尾部不缩短本次翻屏步长。预取不得移动选择、遮挡当前可用行或强制用户等待才能操作当前行。

输入改变、清空、切范围和刷新后，按最近确认的 ThreadID 在全部匹配项中重新定位。仍匹配时 SHALL 保留该身份，否则选中首项。零匹配时无可操作选择，只在同一次浏览中暂记此前的定位身份，修改或清空查询后可找回该线程。若新结果已有其他选中项，以新选择为准。原目标消失时不得沿用旧序号恢复其他线程。

没有候选、结果与当前意图不符、刷新或跨页定位尚未完成、窗口无法辨认选中行时 MUST NOT 对旧行进入详情、预览或恢复，也不缓存按键用于稍后确认。只在列表可操作时按完整 ThreadID 选择。预览、详情和跨目录确认独占自己的导航，退出后恢复列表位置。启动跨目录确认默认返回，绑定所选线程及当时展示的创建目录与启动目录。确认选项因缩放不可辨时 MUST 撤销继续选择，窗口恢复后需要重新明确选择。启动恢复取得目标租约后若实际创建目录与所选条目不同，MUST 在修复或接管前拒绝，提示刷新再选。显式 ID 直达沿用各自入口的目录规则。

Esc SHALL 优先关闭详情、预览或跨目录确认，再清空非空搜索，最后取消启动并在清理成功后返回 0。启动列表中 Ctrl+C 或信号取消在清理成功后返回 130，清理失败返回 1。正式恢复已受理后的退出遵守 `session/resume` 的取消与持久化结果规则。加载中取消 MUST 等待清理，不能创建替代 Session。进入正式恢复后重复 Enter MUST NOT 发起第二次恢复，普通输入不得成为聊天 prompt。聊天内取消和交接继续遵守该入口的焦点与清理规则。

#### Scenario: Return from preview without losing the selection

- **WHEN** 用户打开预览后按 Esc
- **THEN** 返回原列表并保留原查询、全局位置和所选 thread，预览正文被丢弃

#### Scenario: Clear search and then exit

- **WHEN** 用户在列表非空搜索中按 Esc，再按 Esc
- **THEN** 第一次清空搜索，第二次取消启动。没有新 Session 或自动模型请求

#### Scenario: Ignore repeated confirmation while resuming

- **WHEN** 正式恢复已被接收，用户继续按 Enter 或输入字符
- **THEN** 只存在一个恢复请求，没有自动提交的聊天输入

#### Scenario: Refresh named sessions without losing the selected identity

- **WHEN** Ctrl+R 刷新成功，同一所选 thread 仍匹配当前搜索，但标题或列表位置发生变化
- **THEN** 展示本次加载的标题，保留当前查询与按完整 thread ID 绑定的选择

#### Scenario: Clear a search and return to a deep result

- **WHEN** 243 个候选中第 19 与第 201 条标题相同，用户搜索、选中第 2 个匹配，打开预览后返回并清空搜索
- **THEN** 返回时仍是 2/2，清空后选中原 ThreadID 并显示 201/243，无需从首页重新寻找

#### Scenario: Clear a temporary miss without activating a hidden choice

- **WHEN** 选中第 201 条后追加一个使结果为空的字符，按 Enter，再按 Esc 清空查询
- **THEN** 空结果期间没有选择或恢复。清空后原线程仍在范围内就回到该线程，不自动确认。已离开选择器的定位身份不能带入下次打开

#### Scenario: Recheck the workspace attached to a paged selection

- **WHEN** 启动选择器已选中同目录目标或已确认另一目录，随后同一 ThreadID 的实际日志换成了创建目录不同的有效日志
- **THEN** 启动恢复拒绝使用过期选择，不修复、不启动 writer、不切目录。清理成功后保留查询和选择，用户可刷新并按当前目录信息重新决定

#### Scenario: Cancel an invisible affirmative choice

- **WHEN** 跨目录确认选择了继续，窗口缩小到不能辨认确认选项，期间用户按 Enter
- **THEN** 不请求恢复。放大后默认返回，只有在可辨认的确认界面重新选择继续才能提交

#### Scenario: Navigate across a window while a previous reply is delayed

- **WHEN** 还有足够匹配项，当前选中全局第 49 条，可见 8 行，用户连续按两次 PageDown 再按一次向上，期间跨页结果未到
- **THEN** 最终选中第 64 条，旧页迟到不改变选择。等待期间按 Enter 或 Ctrl+V 不发起操作，定位后需重新按键

#### Scenario: Reverse a pending jump or step back from a short last page

- **WHEN** 可见容量为 8，在 51 条结果中从第 43 条翻屏到末项，第 51 条尚未返回时立刻按 PageUp，稍后再移至末项并按 PageUp
- **THEN** 反向按键立即回到第 43 条。迟到结果不抢焦点。从末项向上翻屏也落到第 43 条，整个过程不改变筛选条件

#### Scenario: Do not carry a position into another result set

- **WHEN** 跨页中改变关键词或刷新，原目标已移出匹配集合
- **THEN** 清除上次待到达位置，选择新集合首项或清空。不得把旧页号、同名项或上次 Enter 当作新的恢复选择

### Requirement: Display is bounded terminal-safe and identity-preserving

列表 SHALL 优先使用显式标题辨识已命名的条目，并显示更新时间、Provider/model。分支条目 SHALL 标明分支类型。无标题的条目 SHALL 沿用现有元数据展示。界面 SHALL 在选择详情中提供完整 thread ID、wire、创建目录和实际恢复目录。时间 SHALL 使用当前机器本地时区的固定日期时间并显示时区。列表与详情 SHALL 按已选配置比较 family、wire、model 和有效 `service_id`。不匹配时说明差异字段，服务差异只标明不匹配，不展示服务标识、地址或凭据。启动及聊天内均不得按不匹配条目恢复，不自动更换配置或隐藏历史。

model/wire 的转义展示 SHALL 限制为 256 个 code point，目录为 512 个；元数据的换行、Tab、ESC、C0/C1、DEL、Unicode 行/段分隔符及双向控制符 MUST 可见转义。显式标题 SHALL 遵守 session/titles 的 256 UTF-8 bytes 上限，以通过校验的纯文本展示并保留合法字素，列表按列宽截断，详情可滚动查看完整标题。分支预览 SHALL 展示已从所选 journal 校验出的完整父线程 ID，可经换行或滚动读完。预览 SHALL 使用从所选 journal 校验出的标题，与其他预览内容一同滚动，标题独立于正文展示预算。预览正文 SHALL 保留可见换行和制表布局，其他终端控制符必须转义，并遵循预览展示预算。窄屏、resize 和无色模式 MUST 保持选择与查询不变、无负尺寸，并能辨认当前选择；完整身份可换行/滚动，不得使用缩写身份发起操作。render MUST 无 I/O。

#### Scenario: Render hostile metadata and narrow screens
- **WHEN** model/cwd 含终端控制字符、中文、emoji 或超长文本，且终端被缩窄
- **THEN** 输出无可执行控制序列，展示有界，所选身份不变且详情可查看完整 ID

#### Scenario: Show compatibility without claiming availability
- **WHEN** 候选的 family、wire 或 model 与当前配置不匹配
- **THEN** 界面显示不匹配字段，仍允许符合 session/preview 契约的只读预览，不自动转换历史

#### Scenario: Preview the title from the selected journal
- **WHEN** 同一 thread 的缓存列表标题与已验证 journal 标题不同，或者预览正文达到展示上限
- **THEN** 预览显示其 journal 标题（无显式标题时无标题字段），标题独立于正文限额；列表查询和当前选择仍按原有规则保留

#### Scenario: Keep a long Unicode title and its identity accessible

- **WHEN** 已命名条目标题含 ZWJ emoji 且超出当前列宽，用户缩小终端并打开详情
- **THEN** 列表裁剪不拆开字素，详情显示完整合法标题与 thread ID，所选会话仍按该 ID 关联

#### Scenario: Verify the parent identity for a branch preview
- **WHEN** 用户在窄屏中打开同名根线程和分支的预览或切换选择
- **THEN** 列表可辨认分支，分支预览显示经本次目标 journal 校验的完整父线程 ID。预览、选择与恢复按各自完整 thread ID 关联

#### Scenario: Distinguish different services in a mixed list
- **WHEN** 列表中有两个同协议、同模型的线程，仅一个使用选定服务
- **THEN** 仍可查看两条记录及只读预览。另一条标明服务不匹配，跨目录确认也不能授权其恢复

### Requirement: Async loading cannot corrupt current state or leak owners

初次加载、刷新、搜索、切范围、翻页和预览 SHALL 可区分请求身份，内存查询与相应协调快照、来源线程、范围、关键词及导航意图绑定，预览还绑定目标 ThreadID。普通过期结果或错误 MUST NOT 覆盖新意图、预览、选择、计数或错误状态。系统最多运行一个存储或恢复操作，快速输入和切范围只保留最新待处理意图。替换可取消的操作时，下一操作在旧操作清理后开始。首次协调或显式刷新期间已接收的搜索和范围变化不得使同一次协调重复启动。

首次打开、重新打开和 Ctrl+R 明确刷新 SHALL 各从一次成功协调取得可服务两种目录范围的同一快照及其报告，在本次资源成功清理后统一交付。首次失败不能把磁盘旧索引、上次打开的快照或空页冒充成功，不因编辑查询而隐式重试。切范围复用已交付快照。刷新时新意图已到达，只展示与最终意图一致的结果。新快照、当前条件下的条目、计数、报告与选择必须一致后才能一起成为可操作结果。即使用户改回原来的词，旧请求也不能重新生效。

刷新失败且清理成功时 SHALL 保留先前可见的列表、选择与警告，注明失败。可用快照仍在时用最终条件核对或重新筛选该快照，成功后可浏览、选择和预览，刷新失败提示持续到下次刷新成功。不得因查询或切范围自行重试存储操作。新协调已成功但当前筛选失败时，上一观察的旧页 MUST 保持不可操作，即使范围和关键词相同。允许通过再次编辑或显式刷新恢复。

有旧行但尚未取得有效结果时 MUST 标明旧结果及实际范围，禁止按旧行操作。翻页失败不得冒充末页或无匹配，保留已确认位置和总数并允许显式重试，不自动循环请求。预取转为用户正在等待的翻页后，失败适用前台翻页规则。进入预览或详情后，预取回执不得改写焦点、状态或错误。

离开选择器、回到源聊天或接管成功后 SHALL 释放发现快照与查询结果，重新进入同一线程也不能安装前次结果。清理失败即使伴随取消或请求已过期也 MUST 结束交互并报告失败。退出或终端输出失败时停止接收新操作、取消在途操作并等待唯一所有者完成清理，超时不得遗弃资源。选择器到聊天的输入和终端所有权连续且唯一，不得并存两个输入读取者。

#### Scenario: Ignore an old scope response

- **WHEN** 用户连续切换范围，旧请求在新意图建立后返回
- **THEN** 旧结果不更新当前范围，存储操作不并发，最终显示最新范围的结果

#### Scenario: Fail a refresh without faking an empty result

- **WHEN** 刷新失败但已有成功加载的列表
- **THEN** 原列表和选择保留，失败提示与成功空列表可区分，同范围既有快照仍可预览或选择，只有显式操作才重试

#### Scenario: Exit during preview or terminal failure

- **WHEN** 预览正在加载时收到退出请求或终端输出失败
- **THEN** 取消查询并等到 lease、目录与任务释放后退出，迟到结果不会重新打开界面

#### Scenario: Toggle scope against the last reconciled view

- **WHEN** 已协调列表仍打开，派生索引其后暂不可用，用户切换范围
- **THEN** 界面使用同一次协调的匹配结果和提示，显式刷新才能用新的协调结果取代

#### Scenario: Change the search during reconciliation

- **WHEN** 启动协调或 Ctrl+R 尚未完成，先后接收 `p`、`pay`、切范围及 `payment`，期间旧筛选回执迟到
- **THEN** 此次只协调一次，最终使用新快照和最终范围查询 `payment`，旧页不能启用操作。无成功快照时查询不得自行启动存储读取

#### Scenario: Retry a failed window without losing the current row

- **WHEN** 跨页失败且资源清理成功，用户随后再次请求同一方向
- **THEN** 失败时保留原选中行、总数、告警及可重试提示。重试从该行重新计算，成功后按新目标定位，期间不重新协调

#### Scenario: Revisit a query after a superseded filter and failed refresh

- **WHEN** 已展示查询 A，改为 B 后其回执尚未到达，刷新期间又改回 A，刷新失败且资源清理成功
- **THEN** 只在确认剩余快照与 A 的匹配结果一致后才接受翻页和选择。B 的回执不更新画面，后续页仍来自 A，保留刷新失败和原观察的全存储提示

#### Scenario: Refuse old pages after a successful refresh and failed filter

- **WHEN** 新一轮协调已成功，但首个匹配结果未能交付，旧画面恰好与当前查询文字相同
- **THEN** 旧画面不可操作，不拼入新计数或新报告。再次编辑时只查新快照，匹配成功后才允许操作

#### Scenario: Keep browsing when a startup candidate is rejected

- **WHEN** 启动选择器在深处选中目标，目标在提交前已被其他进程占用，恢复未改变日志且清理成功
- **THEN** 回到原查询、原位置与原选择，可继续翻页或预览，不隐式重新协调。聊天内已受理的正式恢复失败仍按原交接规则返回源聊天

#### Scenario: Keep fatal cleanup visible after cancellation

- **WHEN** 切换意图或退出后，已过期的发现或预览请求报告租约或本次资源关闭失败
- **THEN** 仍按致命清理失败结束，等待所有者清理，不提供可继续选择的旧快照或成功取消提示

### Requirement: In-chat resume opens the existing picker or selects an exact thread

交互聊天 SHALL 提供 `/resume` 与 `/resume <thread-id>`。无参数时打开同一终端内的选择器，默认按规范化的启动工作目录列出候选，复用全部合格元数据的有界分页、搜索、刷新、Ctrl+A 范围切换和显式只读预览。两种范围均 MUST 在计数、搜索和分页前排除当前线程。显式参数 SHALL 只接受一个完整、规范的 UUIDv7 thread ID，直接按该 ID 定位，跳过 Catalog、列表、搜索和预览，适用于未出现在已加载列表中的线程。当前线程 ID、非法 ID 和多余参数 SHALL 在开始目标恢复前以安全英文诊断拒绝。命令本身不得成为对话输入、Skill 调用、文件引用或 Provider 请求。

当前目录没有其他候选时，选择器 SHALL 明示该范围没有其他会话，并继续支持 Ctrl+A 切换范围及 Ctrl+R 刷新。发现、刷新和预览可恢复失败时 SHALL 保持选择器可用，显示安全英文诊断并保留查询和原选中身份。已显示结果的可操作性仍遵守范围与刷新契约。

只有当前会话真正空闲，并且没有接纳前准备、待提交、排队、取回中或尚未处理的返还输入时，系统才 SHALL 接受该命令。遇到忙碌状态 SHALL 提示处理当前操作或输入后重试。系统 MUST NOT 自动排队执行恢复、自动中断当前工作或丢弃未处理的输入。

#### Scenario: Find another session in the current workspace

- **WHEN** 空闲聊天提交无参数的 `/resume`
- **THEN** 同一终端打开选择器，按启动工作目录列出其他线程，用户可以跨页搜索全部合格标题或其他元数据，也可刷新和预览

#### Scenario: Explore another scope when the local list is empty

- **WHEN** 当前目录只包含活动线程，用户打开 `/resume`
- **THEN** 选择器说明当前范围没有其他会话，保留 Ctrl+A 与 Ctrl+R。扩大范围后仍不显示活动线程

#### Scenario: Keep picker state after a recoverable browsing error

- **WHEN** 已设置查询并选中线程的用户遇到可恢复的刷新或预览错误
- **THEN** 选择器保留查询和源选中身份，标明错误与已显示结果的状态，可返回列表、刷新或取消

#### Scenario: Resume by an ID outside the loaded list

- **WHEN** 用户提供未出现在已加载列表中的同目录兼容线程的完整 ID
- **THEN** 只尝试恢复该线程。提交标题、当前线程 ID、部分 ID 或多个参数时均显示本地错误，不启动目标恢复

#### Scenario: Preserve pending work on a busy resume attempt

- **WHEN** 用户在当前操作尚未收口或仍有排队、取回中或未处理的返还输入时尝试 `/resume`
- **THEN** 恢复不进入后台队列，当前操作与输入仍按原路径处理，界面提示待空闲后显式重试

### Requirement: In-chat resume isolates directory and provider selection

聊天内只允许接管 creation cwd 与启动工作目录一致、Provider family、wire、model 与有效 `service_id` 均和当前已激活配置匹配的根线程或分支。名称不参与身份比较，不能根据名称、模型或所选线程自动切换配置。全目录范围中的其他目录线程 SHALL 可浏览和只读预览。只有在选择器列表中按普通 Enter 才能发起所选线程的恢复。预览不接收恢复操作，Esc 关闭预览并返回原列表与选项。启动选择器的跨目录明确确认对根线程和分支同样适用。

列表拒绝跨目录选择时 SHALL 保留原查询与选中身份，并显示安全转义的创建目录和独立恢复命令，提示从其创建目录以兼容配置启动。按下述统一指引给出含完整 ID 的恢复用法，提示按原文件选择兼容配置，不猜测历史配置名或文件。提示中的命令与完整 UUID SHALL 可通过换行或滚动读取，窄屏也不得丢失完整 ID。上述四项兼容条件中任一不匹配 SHALL 显示差异并阻止接管，目录与配置同时不匹配时 SHALL 允许查看两方面信息。直接指定 ID 遇到目录不匹配时可使用带完整恢复命令的通用目录提示，遇到配置不匹配可使用安全的配置不兼容诊断。提示不得展示配置文件路径、自动切换目录、生成可执行的目录切换命令或操作剪贴板。实际恢复仍按 `session/resume` 从日志重新核验目录与全部兼容条件，不能用列表结果或跨服务分支授权替代。

#### Scenario: Browse another workspace without entering it
- **WHEN** 用户在窄屏通过 Ctrl+A 找到其他目录的线程，在预览中按 Enter，按 Esc 返回列表后再按 Enter
- **THEN** 预览不启动恢复。列表拒绝接管并保留查询和选择，用户能从可滚动或换行的详情读取创建目录、完整 UUID 和独立恢复命令，当前聊天和工作目录保持原状

#### Scenario: Keep incompatible sessions discoverable
- **WHEN** 列表中某线程同时来自其他工作目录且 Provider family、wire 或 model 不匹配
- **THEN** 仍可查看其已支持的只读预览，选择器提供目录提示和配置差异并拒绝接管

#### Scenario: Resume either side of a branch in the same directory
- **WHEN** 原线程和分支都使用当前工作目录及兼容配置，用户从任一侧在选择器选取另一侧，或提供对方完整 ID
- **THEN** 恢复只尝试用户选定的线程，当前线程仍从列表排除。分支使用与根线程相同的兼容和目录校验

#### Scenario: Resume with the newly activated service
- **WHEN** 用户从服务 A 切到同目录、同协议和同模型的服务 B，尝试从列表或用 `/resume <thread-id>` 恢复 A 的线程
- **THEN** 两个入口都拒绝，B 仍是当前服务。B 的兼容线程可以恢复，即使配置名称不同。若用户在接管前取消切到 B，仍按 A 核验

### Requirement: In-chat resume owns focus through cancellation and handoff

选择器及直接恢复进度 SHALL 独占终端输入，显示加载、恢复或清理状态。列表中的 Esc 沿用关闭详情或预览、清空搜索的返回层级，最外层 Esc 取消并返回聊天。接管前，Ctrl+C 取消聊天内恢复，正式恢复中的 Esc 也 SHALL 请求取消。终端事件循环在选择器或交接等待期间收到的按键由当前焦点消费。重复 Enter、文字或粘贴不得产生第二次恢复或缓存为后续聊天输入。

接管前取消，或已受理的正式恢复发生可恢复失败时，系统 SHALL 在确认清理后返回原会话并显示安全通知，按当前终端尺寸还原原 composer 的准确正文和光标。发现、预览及列表拒绝仍留在选择器。目标的有界初始历史页及身份 SHALL 在接管前验证，已验证的空历史以明确空状态处理。初始页缺失、无效或与目标身份不符时，正式恢复 SHALL 在接管前失败。

接管获准后，界面 SHALL 等待旧会话清理完成，显示目标身份与已验证的初始历史或空状态，再启用目标输入。清理期间的 Esc SHALL 被消费，保持进度可见且继续交接。Ctrl+C 或终端退出信号 SHALL 由宿主接手退出和清理，不能回滚至源会话。旧草稿不得成为目标输入。两次进入同一线程也 SHALL 有独立的界面操作身份，迟到的列表、预览、控制流或详情结果不得替换当前状态。启动选择器的按键、退出和跨目录确认仍遵循启动入口的契约。

#### Scenario: Cancel a pending switch and continue the original session
- **WHEN** 用户在目标接管前取消正在加载或恢复的会话，期间调整终端尺寸
- **THEN** 等待取消清理完成后返回原聊天，保留原正文和光标且采用新尺寸，目标不会因迟到结果成为活动线程

#### Scenario: Return from a failed formal recovery
- **WHEN** 列表确认或直接 ID 恢复已受理，但目标忙碌，或其初始历史缺失、无效或身份不匹配
- **THEN** 在清理确认后返回原聊天，显示可安全展示的失败原因，原正文及光标准确复原

#### Scenario: Ignore escape while completing an accepted handoff
- **WHEN** 已接受接管但旧会话尚在关闭，用户按 Esc
- **THEN** 继续显示清理进度，不退出或回滚。清理成功后，显示目标身份及已验证历史，再接收第一条输入

#### Scenario: Ignore replies from an earlier activation of the same thread
- **WHEN** 用户从 A 切换至 B，再切回 A，第一次打开 A 时发出的异步结果迟到
- **THEN** 第二次打开 A 仅接受本次激活的结果，旧界面投影和草稿不能进入当前会话

### Requirement: Branch creation uses the active chat handoff and reports durable outcomes

`/branch [标题]` 和 `/fork [标题]` SHALL 在当前交互聊天请求创建本地分支。只有当前启动工作目录与源 journal 的 creation cwd 相同，且源真正空闲、无未确认输入、取回中输入或待处理返还文本时才能开始。界面忙时 SHALL 保留草稿并提示显式重试。创建无需另开选择器或二次确认。普通分支和 `/rewind` SHALL 使用当前已激活配置及当前线程的有效服务校验和创建，不能以启动时的旧选择覆盖。`/model` 的跨服务分支仅按 `tui/model-selection` 与 `session/branch` 的独立授权创建，沿用下述交接和发布反馈，跨配置指引遵循本规格的统一规则。目标准备期间独占终端，显示创建或清理进度，重复 Enter、普通字符与粘贴均由当前焦点消费。

界面接管前 Esc 或 Ctrl+C SHALL 请求取消，等待匹配的创建结果与清理确认。若源仍健康，界面恢复源草稿和光标。反馈 SHALL 区分分支未发布、分支已持久化但未切换、发布耐久性不确定。同配置已持久化分支必须提供带完整 thread ID 的 `/resume <thread-id>` 恢复提示。耐久性不确定时必须说明状态，以完整目标 ID 帮助定位，不能承诺目标存在或可恢复。取消后到达的候选不得切换界面。

只有同一次尝试的已验证目标身份及有界初始 transcript 足以接管时才确认切换。接管获准后，等待源资源关闭，Esc 不撤销接管，Ctrl+C 按宿主退出清理。完成后 SHALL 显示新线程身份、已确认标题和返回源线程的完整指引（同配置使用 `/resume <thread-id>`），再启用目标输入。窄屏下完整命令必须可经换行或滚动读完。源草稿不得带入目标，源异步结果不得覆盖目标界面。终端没有机会交付本次已发布或不确定结果时，由宿主完成清理并通过安全 CLI 诊断报告完整目标 ID。

#### Scenario: Cancel creation and retain the actual publication outcome
- **WHEN** 用户在目标接管前按 Esc 或 Ctrl+C，发布可能尚未发生、已完成或无法确认
- **THEN** 只有清理完成且源健康才返回源草稿，分别显示取消、已保存分支及完整恢复 ID，或明确的耐久性不确定诊断。重复输入和迟到候选不产生额外分支或切换

#### Scenario: Show the source recovery command in the activated branch
- **WHEN** 分支目标通过校验并被接管，用户在源关闭期间调整为窄屏并按 Esc
- **THEN** 完成源关闭后显示新分支，保留可读的完整源恢复命令及目标历史。Esc 不回滚已接受交接，等待期间按键不会成为目标输入

#### Scenario: Branch from the active target
- **WHEN** 用户已切换到配置 B 并完成一个合格回合，随后使用 `/rewind` 或 `/branch`
- **THEN** 浏览与创建都按 B 核对原生历史并绑定 B 的服务，不再使用最初启动的配置，也不沿用此前对其他服务的授权

### Requirement: Fresh session handoff reports a usable way back

提交 `/clear [标题]` 或 `/new [标题]` SHALL 直接请求一次创建和切换，不另开选择器或二次确认。通过 `/model` 确认创建空白根后 SHALL 遵循相同的交接规则。准备、取消和旧实例关闭阶段独占按键并展示真实进度。重复 Enter、文字及粘贴不得创建第二个目标或进入目标输入。接管接受前 Esc 或 Ctrl+C 请求取消，等待实际发布结论、清理和许可释放。源健康且可返回时恢复原编辑状态。接管前继续处理本次源实例的有效回执。若有返还输入或未决控制使其不能切换，则停止接管。恢复草稿时保留其光标、召回位置、首词意图和期间到达的有效结果，返还输入仍在原列表供用户处理。已接受后 Esc 不撤回，Ctrl+C 交由宿主退出清理。过期候选及旧界面的异步结果不得改变当前会话。即使随后重新进入相同 ThreadID，激活前的旧回执也不得生效。

成功接管 MUST 在源最终关闭后显示空白聊天、新线程身份、可选标题和返回原线程的完整命令。同目录同配置用 `/resume <源 ThreadID>`。若源通过跨目录入口启动，在本地详情安全显示受限的原创建目录，说明须在该目录使用兼容配置并给出独立恢复指引（文件来源与命名项按下述统一规则处理），不得绕开聊天内目录限制或将目录插入命令。新界面不得显示为恢复或分支，不自动发送输入，不操作终端模拟器的外部滚动缓冲。

未进入目标时 SHALL 分别报告未创建、已保存且有恢复指引（同配置为 `/resume <目标 ThreadID>`）、保存结果不确定且只能提供目标完整 ID。当前会话的直接返回入口 SHALL 保留到下一次成功切换，与最近一次未进入目标且有定位依据的创建结果分别展示。普通输入、查看状态和未创建的失败尝试不覆盖已有的返回信息。窄屏或无色时仍可通过换行或 Ctrl+G 的可滚动详情读完提示，Esc 返回，极小尺寸恢复后仍能获取完整命令。

已保存或不确定的结果 SHALL 与本次请求和创建种类匹配。候选就绪、接管接受及旧请求的回执均不能证明本次结果已经展示。正常交付时无需重复报告。终端未能交付或输出失败时，宿主在清理后用安全 CLI 诊断补报创建种类、同一分类及完整目标 ID，保持原退出类别和错误优先级，不带标题、目录或输入正文。不得因无法确认展示而重试创建。

#### Scenario: Read the return path after a fresh start
- **WHEN** 用户在分支上发起新建，旧实例关闭期间缩窄终端、按 Esc 并粘贴文字
- **THEN** 目标只在旧实例关闭后启用，输入框和聊天记录为空。用户仍可读到完整源分支恢复命令

#### Scenario: Start from a thread created in a different directory
- **WHEN** 用户从启动时跨目录恢复的会话新建
- **THEN** 目标属于当前启动工作区，旧会话提示使用完整独立恢复命令，进程目录不变

#### Scenario: Retain two distinct recovery destinations
- **WHEN** 从 A 成功进入 B，又在 B 创建 C 后取消进入，接着发生一次未发布失败，终端使用窄屏且关闭颜色
- **THEN** B 仍是当前会话。用户能通过详情区分返回 A 和打开已保存的 C，读完两条命令并返回原稿。右侧裁剪或重排不得混淆两个 ID

#### Scenario: Reject stale output after returning to the same thread
- **WHEN** 从 A 新建 B，再恢复 A 后收到旧 A 的异步转录、任务、状态、文件结果或上一尝试的接管消息
- **THEN** 新激活的 A 只显示当前有效事实，草稿与焦点不受影响，不重新执行旧请求或暴露 B 的状态

#### Scenario: Keep the publication result despite losing focus
- **WHEN** 用户在新根已发布但尚未接管时取消，或输出在结果交付前失败
- **THEN** 前者保留目标，清理后可在健康源看到恢复命令，后者由 CLI 在清理后报告完整目标 ID。结果不确定时不得承诺可恢复

#### Scenario: Exit after accepting but before displaying the target
- **WHEN** 先前创建的提示已展示，本次新根已获接管但在安装目标界面前收到退出信号或发生源关闭失败
- **THEN** 等待资源清理后报告本次新根已保存和完整目标 ID，不用上次提示抵消本次结果，不泄漏标题、目录或原始错误正文

#### Scenario: Cancel a profile change after saving the root
- **WHEN** 配置 A 的聊天已在配置 B 保存新根，用户在接管前取消
- **THEN** 清理后仍在 A，原草稿可编辑，提示中有 B 的独立恢复命令。新根保存成功本身不切换配置

### Requirement: Recovery instructions identify the configuration of each destination

通过 `/model` 跨配置创建空白根或授权分支时，成功后的返回指引 SHALL 使用源配置，已持久化但未接管的恢复指引 SHALL 使用目标配置。即使工作目录、服务和模型相同，跨配置也须独立启动。使用该侧的有效配置名、文件来源和完整 ThreadID，提醒在对应创建目录使用原配置文件。不得将路径插入命令或显示配置文件路径。配置名无法确定时只可标明待填的 `<profile>`，不得按模型、地址或当前默认值猜测。保存不确定时仅以完整 ID 定位并明确不确定，不提供恢复承诺或重试。

独立启动时，原用默认文件的命名项给出 `easycode --profile NAME --resume <thread-id>`，原用显式文件时 MUST 给出 `easycode --config <PATH> --profile NAME --resume <thread-id>`，明确这是需先替换路径占位符的模板。单目标省略命名参数，仍须保留适用的文件参数和环境提示。离线条目或配置不兼容时，只提示如何指定兼容文件和目标，不把当前选择说成原配置。终端未交付且需退出诊断时，只保留发布分类、完整 ID 和适用的通用原配置提示，不输出实际配置名、路径或遗漏选择条件的命令。

#### Scenario: A named target belongs to an explicit file

- **WHEN** 默认和显式文件都包含 work 和 lab，服务与模型相同但凭据不同。用户从显式文件的 work 切到 lab，或在 lab 已保存后取消进入
- **THEN** 返回 work 和恢复 lab 的指引分别带正确配置名、完整 ID 与待替换的 `--config <PATH>`。即使窄屏也能读全。没有裸命令或真实路径

#### Scenario: Keep the configuration attached to each recovery instruction
- **WHEN** 用户从 work 成功切到 lab，随后在 review 已保存另一目标但取消接管
- **THEN** lab 中的返回提示使用 work 与原线程 ID，未进入目标的提示使用 review 与新线程 ID。窄屏仍可经详情读完两条命令，不显示服务地址、密钥或配置文件路径
