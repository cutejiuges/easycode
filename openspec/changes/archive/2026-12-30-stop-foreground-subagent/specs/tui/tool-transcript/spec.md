## MODIFIED Requirements

### Requirement: Foreground work occupies one expandable parent row

每个父调用 SHALL 保留独立工具行、折叠和阅读锚点。当前帧两项相邻委派都已准入且尚未交付时提供紧凑的双项提示，空间不足时优先逐项状态。禁止仅凭相邻 ready 或历史位置推断并发。两家均按统一方式显示各自的角色与简述，运行中原位更新读取、查找、搜索的有界汇总和耗时，终态区分成功、受限、失败、取消及不确定。从父调用即能显示角色与简述。父 started 仅表明准备中，运行阶段按匹配当前调用的进度更新。最终按可核验事实展示工具次数、耗时、归一化用量和截断状态，用量按已提交样本聚合，三项输入与输出均有值或明确不适用时才合计，禁止再次计入 reasoning，未知保持未知。Ctrl+O 通过现有详情导航查看原任务、计数与同一冻结预览。不得把子输出流、逐项子工具行、文件内容、子推理、内部产物或日志路径加入主线。

当前实例的实时父调用 SHALL 独立显示已发起的单项停止与已确认的结果。无论从列表还是详情发起，返回主线后也能辨认停止请求归属。等待交付优先于停止请求，已确认父结果优先于所有临时状态。进度、控制回执、查询和失焦恢复均不得复活已撤销的操作或泄漏子结论。

#### Scenario: Keep a compact row on a narrow terminal
- **WHEN** 子操作短时间产生多次进度，用户滚动、调整窗口并展开工具详情
- **THEN** 同一父行更新，文字安全换行，焦点与滚动定位遵循现有规则。禁止逐帧追加、阻塞渲染或从 render 读取磁盘

#### Scenario: Restore a completed delegation
- **WHEN** 父结果已确认后迟到旧进度，用户恢复并再次进入 Ctrl+O
- **THEN** 历史仅取父已冻结的任务与证据，不受迟到消息影响，不重算耗时、查子日志或恢复运行态

#### Scenario: Keep existing controls
- **WHEN** 前台等待时用户提交输入、中断父回合或尝试命令后台快捷键
- **THEN** 输入与整轮中断归父回合，不显示虚构的后台、进程、任务或接管入口，不改变 Ctrl+B、/ps 或 /tasks 的现有用途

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

## ADDED Requirements

### Requirement: An explicit transcript action targets one visible foreground agent

Ctrl+O 列表和详情 SHALL 仅在当前选中项具备本次挂载、本回合、匹配的实时委派启动身份并可操作时显示 `x` 停止提示。已确认启动的准备阶段也可请求，无需收到首帧进度。仅有历史快照、尚在等待准入、正在等待交付、已知结束、正提交或已接纳停止、父正在取消、选择失效及目标无法辨认时不允许提交。已确认结果页先于终态通知时同样收回操作。完整帮助说明入口与整轮中断的区别。不得在主线将普通 `x` 解释成停止，也不改变其他面板操作。

普通 `x` SHALL 只打开当前项的确认。列出角色、本回合内稳定可区分的委派序号、已有安全摘要和仅停止此项的影响。摘要沿用现有最多 160 个 Unicode 码点的展示规则。主线、列表、详情和确认用同一活动序号。允许从详情核对完整任务正文。默认 `Keep running`，显示确认画面后按右方向键明确选中 `Stop agent`，按左方向键改回。只有当前有效选择已实际显示且同一目标仍然成立时，普通 Enter 才能提交一次。打开提示与最终确认均绑定终端已写完的对应画面。浏览、滚动、粘贴、带修饰键的输入和程序刷新不能代替确认。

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
