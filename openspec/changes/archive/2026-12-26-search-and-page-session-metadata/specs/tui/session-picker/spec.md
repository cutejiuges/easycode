## MODIFIED Requirements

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
