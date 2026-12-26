# tui/workspace-git-diff Specification

## Purpose

为交互聊天提供独立的工作区 Git 审阅界面，使用户能在不打断正常回合、改变输入意图或污染模型上下文的条件下，切换差异来源、阅读单个文件并主动更新观察结果。

## Requirements

### Requirement: Review opens a local workspace list on demand

在普通聊天编辑器可接收命令的空闲或活动状态下，用户 SHALL 能通过 `tui/input-completion` 定义的无参 `/diff` 打开一份工作区审阅。只有打开、选择详情及显式刷新可启动相应查询。打开时清除旧 effort 局部提示，保留已接受的选择和权威观测。提交、取回、交接、模式切换、实施接纳等待及取消清理的既有保护 MUST 保持。工作区来源覆盖用户、Agent 和其他进程的修改，不归因给当前回合。面板 MUST NOT 跟随回合自动切换或重新查询 Git。

列表 SHALL 明示当前工作区范围及受限 Git 规则，依次提供 Unstaged、Staged、Untracked，有未合并路径时追加 Conflicts。默认选择首个有记录的来源和首项。分来源显示各自的变更条目数，未知不可填零，不将多来源计数之和标为唯一文件数。列表展示状态和相对路径，未比较的行数不得臆测。加载、范围内没有变更、不完整、非仓库、能力不可用及查询失败 SHALL 可辨并可退出。

#### Scenario: Review manual changes with no local turn

- **WHEN** 线程尚未启动本地回合，用户手动修改一个已跟踪文件并在子目录启动聊天
- **THEN** 打开后显示本工作区内的未暂存条目，说明范围和全局规则隔离，不声称修改由 Agent 产生。`/changes` 仍按本地回合事实展示

#### Scenario: Show an empty or conflict-only repository correctly

- **WHEN** 完整结果分别只含基线、只含未合并路径，或只看到不完整结果的一部分
- **THEN** 仅第一种显示当前范围没有变更。第二种选中 Conflicts，可查看冲突状态。第三种持续标明不完整，未确认来源的总数保持未知

#### Scenario: Inspect during a running turn without following it

- **WHEN** 工作模式为 Plan 或 Default，用户打开面板，随后输出流、任务或回合发生变化
- **THEN** 既有事实继续投影。没有 Git 轮询、监听、自动切轮或新增查询，生效设置、排队输入和工作模式不受审阅影响

### Requirement: Selection and detail navigation are reversible

列表 SHALL 用左右键切换来源，到达边界停止。各来源独立保存选择及可视位置。上下键逐项移动，PgUp/PgDn 按实际可见项数翻页，Home/End 可定位该来源首末项。普通 Enter 仅在当前有效且可辨认的条目上打开详情。未合并和不可预览项可查看状态与原因，不提供修改操作。空来源无隐式选择或详情读取。

详情 SHALL 展示来源、相对路径、比较两侧及适用的状态、模式和文本变更。文本区提供按行、按可见页及 Home/End 滚动，以变更块位置和增删标记表达方向，空间允许时展示新旧行号。截断、缺失对象、仅元数据及读取期间变化均有明确提示。详情中的普通 Enter、右键不执行操作。左键或 Esc 从加载中的详情、详情或其错误返回原列表，列表中的 Esc 关闭面板。初始加载、空态或列表错误时 Esc 也能关闭。

#### Scenario: Keep the selected path separately in each source

- **WHEN** 同一路径有两种变更，用户在各来源选中不同的行，随后回到 Staged，按 Enter、左键、Esc
- **THEN** 各来源恢复自己的选择。详情标明 HEAD 到暂存区，左键回到原行，Esc 关闭。没有取回输入、提交、暂存或回滚

#### Scenario: Reach the last item and the last available hunk

- **WHEN** 列表有多页，最后一个文本文件的可用预览超过 400 行，用户在列表和详情分别按 End
- **THEN** 可定位末项和最后一个可用变更块。分页和滚动不请求新文件或 Git 进程。若已到内容上限，明确显示截断原因，不能提示已读完整文件

#### Scenario: Return while loading a detail

- **WHEN** 用户打开某个条目，在内容返回前按 Esc，随后选中另一个条目
- **THEN** 保留来源并撤销旧读取，旧详情及旧错误均不能覆盖新选择。再次从列表关闭时返回原聊天阅读位置

### Requirement: Refresh replaces only the current observation

列表和详情中的独立小写 `r` SHALL 请求刷新。列表刷新只更新列表，详情刷新先更新列表，再对仍存在于同一来源、相同原始路径的条目重新比较。成功时按身份恢复选择，原路径消失则在该来源选择距离原位置最近的有效项，空来源改选首个非空来源。原详情失效时返回列表并提示变化，禁止以同名其他来源或同位置文件接续旧详情。可验证的同一阅读锚点仍存在时保留，无法定位时提示内容已更新并定位到首个可用变更。

刷新期间 SHALL 保留仍获授权的旧内容并明确标注刷新中，冻结来源、选择、阅读位置和打开资格，保留返回、关闭、定向停止和重复刷新。列表刷新失败可保留同一授权范围的旧展示并标注过期，仅允许浏览、返回或重试，不将旧结果标为最新。新列表成功但详情失败时保留新列表并显示该项原因，不混合两次数据。授权或宿主失效时 MUST 清除失效内容。重复刷新合并为最新意图。只有与本次聊天、查询绑定、面板、请求、列表和选中项相符的结果可以安装。回执不得主动夺取焦点。

只有完整新观察才能确认原项不再列出。部分结果中未找到原项时 SHALL 返回新列表并说明未能重新确认，禁止推断原项消失、转移或原来源为空。详情刷新中返回 SHALL 撤销剩余刷新意图，恢复最近一次已安装且仍获授权的列表及相应可用状态。

#### Scenario: Refresh an existing or removed detail

- **WHEN** 正在查看未暂存文件并按 `r`，刷新后该文件仅有暂存记录
- **THEN** 刷新期间旧内容带状态提示。完成后回到列表并提示原条目已变化，不自动进入同名暂存详情

#### Scenario: Distinguish failure from a successful empty refresh

- **WHEN** 同一仓库刷新超时，随后用户重试得到完整空列表
- **THEN** 超时期间旧结果明确标为过期，Enter 不读取旧选择。成功后清除旧内容和旧错误，显示当前范围没有变更

#### Scenario: Do not infer deletion from a limited refresh

- **WHEN** 原详情属于 Untracked，刷新在 Staged 记录中到达上限
- **THEN** 退到新列表，说明结果不完整、原项未能确认。不得提示已删除或已暂存，也不自动打开其他详情

#### Scenario: Leave either phase of a detail refresh

- **WHEN** 用户在新列表到达前，或在新列表已安装但新详情未到时，从详情按 Esc
- **THEN** 前者返回仍有效的原列表，后者返回新列表。解除刷新中的导航限制，迟到的列表不得启动下一次详情，迟到详情不得覆盖选择

#### Scenario: Reject late and repeated results

- **WHEN** 用户连续刷新、关闭重开同一路径、切换聊天，或在同一聊天重新绑定查询服务，旧成功或失败最后才送达
- **THEN** 仅最新有效结果能更新当前视图。旧回执不重开面板、不覆盖提示、不改变草稿，不借相同路径或线程身份复活

### Requirement: Blocking decisions and real cancellation keep priority

问卷、Hook 信任及工具审批 SHALL 保持现有优先级并独占输入和展示。解除后恢复仍有效的面板及阅读锚点，阻塞期间的合法查询回执可更新后台事实。Plan 就绪仅保留可用提案，退出后可手动审阅。打开工作区面板时，已接纳但等待快照的旧交互 `/context`、`/cache` 查询 MUST 失去打开面板的资格，已结算输入不回滚，适用的权威状态观测继续处理。常驻状态、任务与转录使用各自的更新规则。

审阅持有焦点时 SHALL 独占导航、普通字符和粘贴。Esc 只执行本层返回。Ctrl+C 关闭审阅并撤销 Git 查询，仅在有真实停止目标时沿用原中断及去重规则。活动回合及其自动压缩定向到所属回合，独立手动压缩定向到本次压缩。无目标时不得退出进程、取回输入或预定下一次停止。阻塞交互持有焦点时仍执行该交互自己的停止规则。

#### Scenario: Suspend and resume without passing keys through

- **WHEN** 在详情中收到审批、信任请求或问卷，用户完成决定，期间查询完成或 Plan 方案就绪
- **THEN** 只向阻塞交互交付决定，期间不显示审阅正文。解除后回到仍然有效的详情，不自动打开 Plan，不将确认键交给审阅或编辑器

#### Scenario: Retire an older interactive panel without losing state

- **WHEN** 上一次交互查询已经接纳，快照在用户打开或关闭 `/diff` 后到达
- **THEN** 旧查询不得再打开面板，已确认的输入处理及有效的设置观测保留。常驻状态的后续更新仍然生效

#### Scenario: Stop only the active target

- **WHEN** 用户分别在只有 Git 查询、活动回合、自动压缩或独立手动压缩的审阅面板按 Ctrl+C
- **THEN** 首种只关闭审阅并取消读取。其余对正确身份至多停止一次，保留已有停止清理和 Interrupt Hook 语义，不误停后续操作

### Requirement: Local presentation is bounded and isolated from conversation

展示 SHALL 遵守当前行列预算，保留返回操作、可辨状态和现有模式行的适用优先级，辅助说明和行号先让位。列表不可辨时禁止暗中选择或打开。缩放保持原始条目与逻辑阅读位置。路径、正文及其他外部文本 MUST 转义终端控制、双向控制、非法字节和容易混淆的转义表示，按实际显示宽度排版，禁止将展示副本用作身份。无色终端仍可辨选择、方向和不完整状态。

浏览本身 MUST NOT 引发对话输入、工具、Hook、模型请求、附件准备、历史正文补读、Session 写入、诊断正文或缓存变化。Git 查询只供本地审阅，不产生读取或写入资格。普通导航、分页、缩放、渲染与迟到消息不得触发额外 I/O。真实回合、在途请求和用户明确转交的停止仍按原规则处理。退出保留原主线阅读锚点、跟随状态及新内容提示，沿用已有淘汰规则，不挤占转录页预算。

#### Scenario: Fit hostile content and retain the reading anchor

- **WHEN** 无色终端显示含宽字符、换行、字面反斜线、转义序列和双向控制的路径或正文，窗口从 80×24 缩到 28×10、1×1 再恢复
- **THEN** 不输出外部控制序列，字面转义与真实控制字节可区分，行列不溢出。极小窗口仍可退出，不激活隐藏项。恢复后相同条目和可用阅读位置仍可定位

#### Scenario: Return to a detached transcript

- **WHEN** 用户在主线向上回看，打开差异并滚动，期间收到新回答，之后关闭面板
- **THEN** 保留可用的回看位置及新增内容提示，未强制跟随尾部。Git 的浏览和回执不调度文件候选或正文补读，真实主线更新仍可处理

#### Scenario: Keep subsequent and restored requests equivalent

- **WHEN** 对相同已提交历史、上下文来源、实际冻结附件和推理设置，一条路径先审阅再提交同一输入，另一条直接提交，恢复后显式重选相同设置再继续
- **THEN** 审阅本身没有新增请求、日志事实或权限。OpenAI Responses 和 Anthropic Messages 各自的后续请求规范字节、原生项顺序与稳定指纹在对应路径间一致
