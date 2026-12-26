# session/list-command Specification

## Purpose

提供不依赖模型连接的本地会话发现入口，让用户从当前目录或全部目录的历史会话元数据中获得明确的恢复目标，同时保持 Session 事实源、安全协调和显式恢复之间的边界。

## Requirements

### Requirement: Session listing is a separate local command

CLI SHALL 提供 `easycode sessions list [--all] [--search TEXT] [--limit N] [--cursor TOKEN]`。默认当前规范化工作目录、空查询、从首条开始、每页 20 条，合法页大小为 1–200。`--all` 只移除目录筛选。`--search` 按 `session/catalog` 的原始元数据与字面匹配规则筛选，显式空串等同省略，非空值不裁剪空格。两个新增选项各至多出现一次。以短横线开头的关键词使用 `--search=-text` 形式传递，避免缺值时吞掉后续选项。

命令 MUST 在加载聊天配置、项目指令或创建聊天资源前分发。无 API key、无配置或无效聊天配置不得阻止列表。命令 MUST NOT 读取 stdin、启动 TUI、Runtime、Provider、工具或创建新的 Session journal。私有数据目录、锁文件及派生索引可按既有显式生命周期创建。首参数不是 `sessions` 时保留既有解析，`easycode --print "sessions list"` 仍为聊天请求。

根帮助 SHALL 可发现离线列表及其详细帮助。`sessions --help` 和 `sessions list --help` SHALL 在 stdout 说明范围、匹配字段、每页限制、续页时保留原筛选及每次调用的全存储协调成本，退出 0 且不打开数据资源。缺失或未知子命令、未知选项、额外位置参数、非整数或越界 limit、缺值、重复新增选项、非法 UTF-8、控制字符、超过 256 个码点的搜索或空、超长、结构非法的游标 MUST 在打开存储前以固定安全英文用法诊断退出 2，不回显参数。诊断写失败按现有规则退出 1。`--json`、`--print`、`--config`、`--resume` 等聊天选项不属于该子命令。

#### Scenario: List without model credentials

- **WHEN** 用户无配置文件或配置损坏，并调用合法列表命令
- **THEN** 程序只访问本地会话存储，不读取 stdin、不发现项目指令、不发起网络请求
- **THEN** 列表不会产生新 thread 或 turn

#### Scenario: Validate before opening resources

- **WHEN** 用户请求帮助或提供 `--limit 0`、`--limit 201`、未知参数或多余位置参数
- **THEN** 帮助返回 0，非法输入返回 2，数据目录和 journal 均未改变

#### Scenario: Preserve a prompt containing the command name

- **WHEN** 用户执行 `easycode --print "sessions list"`
- **THEN** 参数继续作为聊天 prompt，列表路由不接管该请求

#### Scenario: Reject invalid search and cursor syntax without exposing input

- **WHEN** 传入 257 个码点的查询、含换行的关键词、重复的 `--search` 或 `--cursor`、`--search --all`、`--cursor=` 或不符合游标语法的私有字符串
- **THEN** 诊断正常写出时退出 2，stdout 为空，stderr 不含参数原文，不消费 stdin，不创建数据目录，也不做服务探测

#### Scenario: Search older sessions offline

- **WHEN** 当前目录只有排第 201 的会话显式标题含 `Payment review`，用户在没有聊天配置时执行 `easycode sessions list --search "payment review" --limit 1`
- **THEN** 输出该会话完整 ThreadID 与标题，位置为第 1 条，共 1 条匹配，无续页提示。与相同范围、相同观察且无源线程排除的启动选择器结果一致

### Requirement: Session entries offer explicit scope and safe recovery guidance

列表 SHALL 使用无颜色、无终端控制序列的紧凑多行文本，注明当前目录或全部目录范围和最近活动排序。每个条目 SHALL 展示完整 canonical thread ID、UTC RFC3339Nano 更新时间和 Provider family/wire/model。全部目录模式额外展示创建目录。已命名条目另行展示 `Title: <title>`，未命名条目省略该行。分支另行展示 `Branch of: <parent-thread-id>`，使用已验证且完整的 canonical 父 ThreadID，根线程省略该行。ID 不得缩写或截断。有结果时 SHALL 提供 `easycode --resume <thread-id>` 的用法，说明恢复根线程与分支均需匹配 Provider、wire、model 和服务，使用启动时当前目录。提示中 SHALL 一并给出命名配置的通用用法 `easycode --profile NAME --resume <thread-id>`，注明使用显式文件时还须带上 `--config <PATH>`。说明占位项需填入，不能声称仅用默认文件就能恢复所列线程。列表不读取配置，不猜测名称，不显示服务地址或服务标识，不把这些私有信息加入搜索或续页投影。系统 MUST NOT 自动切目录、自动恢复、复制剪贴板或生成带用户路径、搜索内容的可执行 shell 命令。

成功查询 SHALL 显示当前快照内的匹配总数，非空页展示从 1 起算的首末位置。仅当后面还有匹配时才输出一个可复制的下一页游标。游标值单独占一行，说明用 `--cursor` 续页并沿用范围与查询。即使每页 200 条也能继续。当前目录无已索引会话、全部目录无已索引会话、所选范围有候选但无关键词匹配 SHALL 分别说明，均退出 0 且不提供下一页。当前目录空结果提示可尝试 `--all`。现有全存储 busy/invalid 警告适用于所有成功页和空结果，匹配总数不得暗示存储完整或一定可恢复。系统不得把搜索参数或传入游标插入输出、诊断或示例命令。合法元数据恰好包含搜索词时仍按字段原有展示规则输出。

#### Scenario: Display mixed model sessions

- **WHEN** 当前目录列表包含不同 Provider/wire/model 的会话
- **THEN** 输出可辨识各自配置元数据和完整 ID，并提供恢复用法，不声称与当前配置兼容

#### Scenario: Show cross-directory context without changing it

- **WHEN** `--all` 返回不同创建目录的会话
- **THEN** 每项展示安全格式化的创建目录，进程 cwd 不变
- **THEN** 恢复提示不拼接 `cd` 命令或自动替换配置

#### Scenario: Explain empty and bounded results

- **WHEN** 当前目录结果为空或结果因 limit 被截断
- **THEN** 空结果退出 0 并提示扩大目录范围。有后续项时说明实际覆盖的区间、总数与下一页入口，不将单页上限描述为历史上限

#### Scenario: Keep complete recovery identities with duplicate titles

- **WHEN** 列表包含两个同名会话以及一个未命名会话
- **THEN** 两个同名条目各有一行标题，未命名条目省略该行，三个条目都展示各自完整 canonical thread ID
- **THEN** 恢复提示继续使用 thread ID

#### Scenario: Identify a branch with its independent recovery ID

- **WHEN** 离线列表包含同一逻辑 Session 的根线程和一个分支
- **THEN** 两条记录分别显示完整的恢复 ThreadID。分支旁显示独立的 `Branch of` 行，根线程省略该行。分支恢复指向其本身的 ThreadID

#### Scenario: Distinguish no matches from an empty directory

- **WHEN** 当前目录有索引项但关键词无匹配，另有无法更新的忙碌日志
- **THEN** stdout 说明当前范围无匹配、总数为 0 并提示 `--all`，stderr 保留全存储警告，退出 0。不得断言目录中没有会话

#### Scenario: 离线查看同名模型的不同服务

- **WHEN** 没有聊天配置，列表包含协议与模型相同、有效服务不同的两个线程
- **THEN** 两条记录均展示完整线程 ID，指引说明服务也须匹配。输出和游标不含服务标识或配置名，不声称两个线程可共用同一目标。通用用法提示显式文件参数，未从历史猜测原始路径

### Requirement: Listing reports incomplete refresh and operational failures honestly

列表 SHALL 在一次成功协调后展示元数据。协调报告含 busy 或 invalid 时 SHALL 向 stderr 输出安全英文警告，说明这是全存储扫描的报告、列表可能包含未刷新元数据或遗漏会话；只要协调和查询成功，仍返回可用列表并退出 0。MUST NOT 把 busy/invalid 报告包装成“全部历史完整可恢复”，也不得把全局计数标成当前目录计数。

数据资源打开、安全检查、协调、查询或关闭失败 SHALL 返回 1 和安全英文错误；收到取消后 SHALL 清理资源并返回 1，不能输出正常成功列表。stdout/stderr 写入失败 SHALL 返回 1，不重复打印列表、不启动模型作为回退。所有已取得的 journal lease、Catalog 锁、快照与目录句柄 SHALL 在命令返回前按唯一 owner 清理。

#### Scenario: Display available history while another process owns a journal

- **WHEN** 子进程持有 journal lease，使协调报告 busy 或 busy-unindexed
- **THEN** 列表不等待该 journal、不 repair、不生成虚构条目，stderr 说明结果可能不完整
- **THEN** 查询仍成功返回已索引条目并退出 0，既有 `--continue` 对 busy-unindexed 的失败关闭规则不变

#### Scenario: Do not disguise a storage failure as an empty list

- **WHEN** Catalog 快照或目录不安全、无法打开、查询失败或资源关闭失败
- **THEN** 返回 1 及安全英文错误，不输出正常空列表或成功列表

#### Scenario: Cancel or fail output without leaking owners

- **WHEN** 命令执行中收到取消，或输出 writer 返回错误
- **THEN** 返回 1，所有存储资源释放，不重复输出且不创建后台清理 goroutine

### Requirement: Session text output is bounded and terminal safe

显示元数据 SHALL 将换行、制表、ESC、C0/C1、DEL、Unicode 行/段分隔及双向文本控制字符转换为可见转义，不能允许 metadata 注入额外条目或终端操作。每个 model 与 wire 展示值 SHALL 限制为转义后 256 个 Unicode code point，目录展示值限制为 512 个，超限带明确省略标记。显式标题 SHALL 以通过 `session/titles` 校验的有界单行纯文本展示，保留合法字素。显示 MUST 保持 UTF-8 有效且不改变查询、排序或恢复 identity。

列表 SHALL 只使用规定的元数据字段，不展示 prompt、response、native reasoning、API key、base URL、Authorization、checksum、journal 路径或底层错误 cause。格式化 MUST 使用已加载值，不执行文件、数据库、网络或进程操作。

#### Scenario: Render hostile metadata literally

- **WHEN** model 或目录含换行、OSC/ANSI 序列、双向控制符或超长 Unicode 文本
- **THEN** 输出不产生控制序列或伪造条目，字段受限且 UTF-8 有效，thread ID 保持完整

#### Scenario: Keep transcript content out of discovery output

- **WHEN** 合法 journal 含敏感对话正文及 opaque reasoning
- **THEN** stdout/stderr 只出现允许的元数据与安全诊断，不出现正文或 opaque payload

#### Scenario: Render a title as one terminal-safe metadata line

- **WHEN** 已命名会话的标题含中文、ZWJ emoji 或字面反斜杠
- **THEN** 输出单行标题保留合法 Unicode 内容和字面字符，遵循标题长度上限，且该条目的完整 thread ID 保持可复制

### Requirement: Offline continuation detects changes to matching sessions

每次参数合法的列表查询 SHALL 独立完成一次成功协调，关闭本次存储资源后才输出。续页凭据 SHALL 绑定有效目录范围、按匹配规则转换后的查询、上页末项的完整排序键及整份有序匹配元数据。匹配元数据包含完整 ThreadID、父 ThreadID（若有）、精确更新时间、显式标题、Provider family、wire、model 和创建目录。凭据 MUST NOT 包含搜索明文、标题、路径、内部 journal checksum、正文或其他私有字段。用户只需原样传回凭据。语法限于不超过 176 个字符、无填充的 URL 安全 Base64，解码后为规范 UTC RFC3339Nano 时间、完整 canonical UUIDv7 和 64 个小写十六进制字符表示的校验值，字段之间以单个 LF 分隔，无尾随数据。语法不合法适用参数错误规则。

续页前系统 SHALL 确认查询条件和有序匹配元数据与生成游标时相同，锚点仍存在且有后继。校验成功后从锚点的下一条开始返回，允许改变合法页大小。

当前目录续页 SHALL 绑定规范化的启动目录。`--all` 续页不绑定调用时所在的目录，不能与当前目录模式混用，哪怕两次结果恰好相同。关键词按与搜索相同的小写转换判断，空格有意义。无关非匹配行变化、原投影的等价重建或全存储告警变化不得单独使游标过期。每次按当次协调报告给出警告。凭据不授予读取或恢复权限。

语法合法但校验不符、锚点缺失或已无后继时 MUST 以 `session_catalog_failed` 退出 1，给出安全英文提示要求去掉 `--cursor` 重新开始，stdout 为空。禁止自动退回首页、跳到邻近行或输出成功空页。成功校验前不得输出条目、游标或成功页警告。协调、关闭、取消和输出失败仍适用既有运行错误规则，不能归为游标过期。

#### Scenario: Continue from the last returned equal-time thread

- **WHEN** 201 条同名同时间的匹配按每页 200 条查询，再沿用同一范围和查询、用第一页的游标及 `--limit 1` 续页
- **THEN** 第一页为 1–200，末页仅第 201 条。两页的匹配总数均为 201，ThreadID 无重漏，末页不输出游标

#### Scenario: Reject a changed result even if the anchor is unchanged

- **WHEN** 首次查询之后，另一条匹配记录改名或改变排序，或用户改为另一目录范围、不同关键词，即使锚点仍可找到
- **THEN** 续页拒绝交付，退出 1，仅给出重新开始的安全提示，不回显原条件或游标

#### Scenario: Allow equivalent rebuilding and unrelated activity

- **WHEN** 相同范围内只有未命中的条目变化，索引重建后匹配投影不变，用户仅改变搜索词大小写且转换后相同
- **THEN** 游标继续有效，按本次报告显示完整性警告，续页仍从原末项之后开始

#### Scenario: Bind effective search and scope even when the rows coincide

- **WHEN** 当前目录恰好包含全部匹配，用户将当前目录游标用于 `--all`，或将 `pay` 改为仍命中相同条目的 `pay `
- **THEN** 两种续页均拒绝交付。沿用 `--all` 模式的有效游标仅改变启动目录、沿用相同存储和匹配条件时仍能继续

#### Scenario: Separate invalid syntax from a changed continuation

- **WHEN** 传入带填充或多余换行的游标，或保留合法语法但校验值与本次结果不符
- **THEN** 前者在打开存储前退出 2。后者在成功协调后退出 1 并提示去掉 `--cursor`。两者均不输出部分结果，也不回显游标
