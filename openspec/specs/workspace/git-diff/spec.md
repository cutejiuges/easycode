# workspace/git-diff Specification

## Purpose

定义交互宿主对当前工作区执行本地只读 Git 审阅的能力，区分仓库基线、暂存内容和打开文件时的磁盘观察，并在路径受限、数据不完整、内容变化及取消时提供可信的有限结果。

## Requirements

### Requirement: Review stays inside the verified workspace

审阅 SHALL 以当前进程实际打开的启动工作区为范围，支持 Darwin 上有工作树的普通仓库、仓库内子目录和可验证的 linked worktree。以最近的 Git 项目边界为准，不读取会话创建路径来扩大范围。仅可读取本工作区、经核验的必要 Git 管理资源及影响当前范围的祖先规则。仓库根相对路径 MUST 精确映射到当前工作区，不允许前缀混淆、越界、符号链接跳转或私有会话存储重叠。目录或文件的权限、身份和类型验证须绑定实际打开的对象。项目指令快照与文件候选过滤规则不授予 Git 访问权限。

宿主 SHALL 区分无 Git 仓库、仓库不受支持、访问受限与有效空结果。遇到不可验证的最近边界、外置目录关联、规则访问或身份变化，不得回退到上级仓库、扩大授权、展示失效范围的内容或宣称结果完整。

#### Scenario: Scope a nested invocation

- **WHEN** 启动目录为 `internal/tui`，同一仓库的 `internal/tui`、`internal/tui-old` 和其他目录均有修改
- **THEN** 只返回第一处，条目 `internal/tui/model.go` 在工作区中显示为 `model.go`，属性与内容均对应同一文件。所需祖先规则可用，兄弟目录正文不获授权

#### Scenario: Verify the linked worktree relation

- **WHEN** 合法 linked worktree 具有独立 HEAD 和索引并共享对象库
- **THEN** 以当前 worktree 的 HEAD 与索引比较，可读所需公共对象，不授予主工作树或其他 worktree 的文件访问

#### Scenario: Fail closed on a changed or invalid boundary

- **WHEN** 最近 Git 标记损坏、反向关联不符、管理目录指向会话存储、父目录被替换或必要规则不可验证
- **THEN** 拒绝不可信范围，绝不沿用旧授权、改查外层仓库或报告工作区干净。没有任何项目标记时单独提示非仓库

### Requirement: Git execution remains local and read only

只有用户发起的工作区审阅 SHALL 能使用限定的只读 Git 操作。必须使用可信本机可执行文件和受限环境，禁止任意命令、用户 Shell、外部差异与转换程序、仓库 Hook、外部文件监控和可执行过滤器。禁止网络、交互认证、远端传输、缺失对象自动获取和仓库写入，包括索引刷新、锁文件、缓存及临时产物。用户与系统级 Git 配置、全局忽略和属性规则及继承的仓库重定向不得影响查询。保留获准的仓库内忽略和属性语义，明确告知范围。无法落实限制时 MUST 安全失败，禁止无隔离回退。

查询不会创建工具执行、审批、文件读取资格、产物或会话记录。错误 SHALL 仅返回安全英文类别和说明，禁止原始诊断、宿主绝对路径、配置值、凭据、路径正文或差异正文进入错误、诊断日志、遥测、会话、模型及持久缓存。

#### Scenario: Keep repository-selected programs inactive

- **WHEN** 仓库设置了 Hook、fsmonitor、外部 diff、textconv、clean 或 process 过滤器，过滤器名包含等号，环境还提供其他 Git 目录或用户级配置
- **THEN** 这些程序均未执行，查询只在当前已验证范围内进行。无法安全解释的内容明确受限，原索引、引用、工作文件与会话字节均无审阅引起的变动

#### Scenario: Refuse unavailable execution

- **WHEN** 平台未支持、可信 Git 缺失、必要能力不受支持或沙箱启动失败
- **THEN** 返回明确的本地不可用结果，不唤起安装、认证、Shell 或普通命令工具，不把空输出当成无变更

#### Scenario: Keep a partial clone offline

- **WHEN** 本地缺少暂存比较所需的历史对象且远端可配置按需获取
- **THEN** 不发起远端请求。能列出的其他条目仍可浏览，受影响的详情提示对象本地不可用，不以空文件替代

### Requirement: Each source exposes its own Git facts

列表 SHALL 从同一次状态观察区分 HEAD 到暂存区的 Staged、暂存区到磁盘的 Unstaged、未跟踪文件 Untracked。原始路径与来源共同标识变更，两个方向分别保留。合并冲突仅列为 Conflicts，不推测普通两侧。区分未建立首个提交、分离 HEAD 及不可读取的基线。未跟踪文件遵循上述仓库规则。关闭重命名推断，保留删除和新增各自的事实。嵌套仓库不递归，子模块仅报告 Gitlink 指向变化，不将内部脏文件列为父仓库文件。

记录 SHALL 保留路径原始字节、对应来源的文件模式、对象身份以及存在或缺失语义，按同一观察中的记录顺序稳定浏览。空路径、非法结构和未知变更不得生成可读取的错误身份。含空格、特殊字符、相似大小写或不同 Unicode 表示的合法路径不得因显示或规范化合并。无法按现有安全路径契约打开的名称仅展示转义元数据。

#### Scenario: Preserve an edit and its reversal

- **WHEN** 同一文件 HEAD 为 A，暂存区为 B，磁盘为 A 或 C
- **THEN** Staged 显示 A 到 B，Unstaged 分别显示 B 到 A 或 B 到 C。两个条目均可独立选择，不因最终内容相同而消失

#### Scenario: Show deletion and reappearance independently

- **WHEN** 某路径从暂存区删除，磁盘又出现同名未跟踪文件
- **THEN** Staged 仅显示原对象到缺失侧，Untracked 仅显示缺失侧到新内容，原始路径相同不合并计数或详情

#### Scenario: Distinguish absent and empty files

- **WHEN** 无首次提交的仓库含已暂存空文件、暂存新增后又编辑的文件及 intent-to-add 路径
- **THEN** 空文件仍显示新增，第二个文件分别体现暂存新增与后续修改。仅登记新增意向的路径显示工作区新增，不虚构已暂存正文或查询不存在的对象

#### Scenario: Keep structural changes visible

- **WHEN** 存在未合并项、仅模式变化、类型替换、改名、Gitlink 变化或未跟踪嵌套仓库
- **THEN** 冲突单列且不自动合并，模式和类型明确可见，改名按两端事实展示，子模块和嵌套仓库不进入内部文件。普通文件仍可比较

### Requirement: Bounded observations declare their completeness

列表 SHALL 限制原始状态输出为 2 MiB，按来源以最多 50 项一页提供浏览。完整输出中的全部有效条目均可到达，显示页大小不得成为总数量上限。仅在仓库及范围已验证、操作成功、必需基线和记录完整且无影响结果的诊断时，才可宣称列表完整、给出精确总数或确认无变更。

超过上限时 SHALL 保留可信且完整解析的记录，显式报告部分结果及已观察数量，未确认总数保持未知。不可将截断的末项拼成另一条路径。执行失败、超时、损坏记录、未完成读取或有诊断但退出成功均不得误报为空。范围不可信时不发布相关记录。

#### Scenario: Allow a late source to remain reachable

- **WHEN** 2 MiB 内依次返回 2,600 条暂存删除和 2,600 条同名未跟踪记录
- **THEN** 两个来源各列 2,600 项，各能到达第 52 页最后一项，翻页只访问已有观察，不逐文件启动 Git

#### Scenario: Cut a stream in the middle of a path

- **WHEN** 输出超过上限且最后一个名称只收到前缀，尚未看到未跟踪记录
- **THEN** 保留此前完整可信的记录并显示部分结果，不打开路径前缀，未跟踪总数显示未知，不能显示为零

#### Scenario: Interpret metadata and warnings separately

- **WHEN** 分离 HEAD 的正常输出只有完整基线信息，另一次查询因祖先忽略规则不可读而有诊断但退出码为零
- **THEN** 前者可确认当前范围没有变更，后者必须标明受限或失败。缺失必要基线、异常退出或无法辨识记录同样不能报告干净

### Requirement: Detail binds a fresh sample to an exact selection

详情 SHALL 只接受当前观察中可用的选择，不接受任意路径、对象编号或展示文本。打开时核对仓库身份、原始路径、来源、比较所需的基线、对象、模式及影响内容解释的属性。对象读取须确认数量、身份、类型、大小和内容边界。只有明确缺失的一侧可按空侧处理。列表并不冻结磁盘正文，涉及磁盘的一侧 SHALL 使用用户打开详情时的稳定只读观察，读取前后验证同一文件，交付前确认路径仍指向所读对象且比较依据仍有效。

单文件变化、删除、替换、来源转移或无法重新确认时，MUST 放弃失效比较并提示刷新或具体限制。单项失败不使其他可用项丧失浏览资格。若失效的是工作区、仓库管理目录、授权范围或其访问权限，MUST 作废整份旧观察及选择，清除旧内容。查询不授予后续写入或 Patch 所需的读取凭证。

#### Scenario: Observe a later edit with unchanged status

- **WHEN** 列表显示未暂存修改，用户再次编辑文件，状态仍为修改，打开详情时该文件已稳定且基线一致
- **THEN** 展示本次打开所读内容与对应暂存对象的比较，不声称正文来自列表时刻

#### Scenario: Detect identity changes even with an open descriptor

- **WHEN** 读取期间正文被改写、文件被原子替换成同大小文件或符号链接，或提交前暂存基线改变
- **THEN** 拒绝发布混合结果，提示刷新。不跟随新目标，不能只依据名称、大小或相同的修改状态判定有效

#### Scenario: Reject a misleading object reply

- **WHEN** 对象读取成功退出但返回缺失、错误类型、另一对象、不符的长度或额外数据
- **THEN** 只报告该详情不可用或无效，不计算虚假删除或新增，仍可查看其他有效文件

### Requirement: Text previews handle limits and ambiguous content explicitly

普通 UTF-8 文本 SHALL 按实际两侧内容提供带上下文、增删位置、换行差异和末尾无换行标记的只读预览。计数指向实际预览比较，未经完整计算不报告完整增删数。单侧最多 1 MiB、20,000 个逻辑行，每行至多 64 KiB。输入超限在昂贵比较前止步，只展示元数据和原因。转义后预览正文最多 256 KiB，超出时保留可完整呈现的前缀并标明截断，不冒充完整补丁。

任一有内容侧禁用文本差异、具有影响解释的自定义转换、过滤、特殊编码或无法核验的属性，或内容含 NUL、非法 UTF-8 时 SHALL 仅返回元数据及原因。单独的 `-text` 不足以判定二进制。符号链接、特殊文件、冲突与 Gitlink 不读取工作区目标正文。受限内容不得落入外部文件、产物或其他持久化位置。

#### Scenario: Respect attributes on both sides

- **WHEN** 一侧标明 `-diff` 或需要外部转换，另一项仅标明 `-text` 且两侧都是合法文本
- **THEN** 第一项明确说明无法可靠预览且不执行转换，第二项可保留真实行尾进行比较。无法获得必要属性时不猜测文本语义

#### Scenario: Preserve text that resembles diff metadata

- **WHEN** 文本含与 `+++`、`---` 相似的变更行、重复行或只改变 CRLF 和末尾换行
- **THEN** 合法正文不被当成文件头丢弃，位置与换行变化可辨，增删数只代表当前比较，不声称等同 Git 的其他比较算法

#### Scenario: Bound comparison and presentation separately

- **WHEN** 文件只有少量字节却超过行数限制、只有一行但超长，或两侧合规而安全转义后的预览超过 256 KiB
- **THEN** 前两种止于元数据，后一种提供明确截断的有限预览，保留文件本身及其他文件的浏览入口

### Requirement: Git queries retain ownership through cancellation

每个交互宿主 SHALL 最多运行一个实际 Git 审阅操作，最多保留一个最新待执行意图。每次列表、每次详情各有 5 秒总工作期限，包含等待、发现、子命令和处理，单个子命令不可重置。操作完成、取消、超时、输出超限或宿主关闭均须收口输入输出、子进程及其进程组。取消前尚未准入的请求不得启动。已启动请求在必要时升级终止并保留唯一清理责任至最终完成，清理不因工作期限到达而被放弃。无法确认清理时不得报告成功或继续启动后继查询。

#### Scenario: Cancel before startup or while draining

- **WHEN** 面板先于延迟命令关闭，或查询已启动但输出阻塞，用户退出、重开并重复刷新
- **THEN** 未准入的命令不运行，已启动的命令先终止并回收。只允许最新仍有效的请求接续，不并发启动也不积累等待任务

#### Scenario: Preserve resource ownership on timeout and shutdown

- **WHEN** 前序检查耗尽工作期限，或宿主在子进程仍持有工作区时超时退出等待
- **THEN** 不再启动后续命令，不发布成功。最终清理仍可等待，完成前不释放借用的工作区资源，不遗留进程、管道读取者或无人管理的任务
