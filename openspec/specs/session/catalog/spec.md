# session/catalog Specification

## Purpose

定义从 append-only JSONL Session 事实源派生、可安全删除并重建的私有 JSON 会话目录，使宿主能够确定性发现和筛选 Session，同时不让索引替代严格回放或 Provider-native history。

## Requirements

### Requirement: Catalog is a rebuildable projection of validated journals

Session Catalog SHALL 将私有快照仅作为 JSONL journal 的可重建只读投影；Session 身份、恢复顺序、Provider-native history、turn lifecycle 和 repair 决策仍 MUST 由现有 Loader 与 ReplayPlanner 校验后的结果决定。Catalog MUST NOT 保存 API key、base URL、Authorization、Cookie、敏感 Header、配置文件路径、用户 prompt 正文或 Provider opaque payload，也不得向 JSONL 反向写入索引状态。

删除、缺失或 schema 不兼容的 Catalog SHALL 能从仍受支持的 journal 重建。重建后的可查询 thread 集合、筛选字段和排序键 MUST 与同一组 journal 的 ReplayPlan 投影等价；快照损坏或重建失败不得删除、重写、重新编号或伪造任何 Session record。

#### Scenario: Rebuild after deleting the snapshot

- **WHEN** 用户删除 `catalog.json`，而 Session 根仍包含多个合法 root thread journal
- **THEN** 系统从 JSONL 重建 Catalog，得到与删除前相同的 thread 身份、兼容性字段和确定性排序
- **THEN** journal bytes、seq、checksum 和 Provider-native payload 保持不变

#### Scenario: Reject unsupported required history during projection

- **WHEN** 一个 journal 包含当前程序不支持的 record kind 或 payload 字段结构
- **THEN** Catalog 不把该 journal 投影为可恢复 thread
- **THEN** 系统不展开、不记录也不复制未知 opaque payload

#### Scenario: Preserve transcripts when catalog rebuild fails

- **WHEN** 快照无法安全打开、创建、校验或提交重建结果
- **THEN** 系统返回稳定英文 `session_catalog_failed` 错误且不调用 Provider
- **THEN** 全部 Session journal bytes 保持不变，显式 `--resume <thread-id>` 的事实源不变

#### Scenario: Rebuild a branch row without opening the parent on its behalf
- **WHEN** 私有快照缺失且分支 journal 合法，父 journal 已移出存储根，或另一进程持有父线程的 lease
- **THEN** 协调只用分支自己的已验证记录投影该条目，恢复其完整 ThreadID、父 ThreadID、标题与排序事实，不因父线程缺失或繁忙排除该分支
- **THEN** 父 journal 仍按各自的缺失或 busy 语义分类，自动继续的现有 busy-unindexed 规则继续适用

### Requirement: Catalog metadata and ordering are deterministic

每个可查询根线程或分支投影 SHALL 至少包含 `session_id`、`thread_id`、journal 相对定位、`created_at`、最后 committed record 的 `updated_at`、最后 committed `seq` 与 checksum、规范化 `creation_cwd`、Provider family、wire、model 和当前线程有效的 `service_id`。所有字段 MUST 从已验证 ReplayPlan 及其 committed records 派生；文件 mtime、ctime、inode、扫描时间和 快照 写入时间 MAY 仅作为重扫提示，不得成为用户可见 recency 或兼容性事实。

私有快照条目 MUST 按 `session/jsonl-store` 的规范保存服务标识。根线程取 `session_meta`，跨 Provider 摘要分支取 `thread_summary_forked` 中的目标服务，复制原生历史的分支取逐段验证后属于本线程的 `thread_forked`。Provider family、wire、model 和创建目录取自本日志已验证的根元数据或摘要分支起点。目录不得包含摘要正文、来源见证、计量证据或原生包装。快照中标识缺失或非法时，按当前结构损坏规则从日志重建。不得从当前配置、父线程条目或配置名推断，也不得保留服务地址、配置名或转移授权。

Catalog SHALL 支持按规范化 `creation_cwd`、Provider family、wire、model 和 `service_id` 精确筛选可恢复的根线程和分支。最近排序 MUST 使用 `updated_at` 降序，并以 canonical `thread_id` 降序打破时间相同的平局，使重复查询、重建和不同进程得到相同结果。

根线程的创建时间和标题 SHALL 从各自已验证的初始元数据及最新标题事实取得。没有已提交标题的根线程 SHALL 投影为未命名。分支的 `created_at` 和父 ThreadID SHALL 来自定位该线程且已验证的 `thread_forked` 或 `thread_summary_forked`，其标题 SHALL 按本线程的创建标题及后续改名投影。父线程身份仅供血缘展示。标题事实成为 journal 最后一条 committed record 时，Catalog SHALL 以它的时间、seq 和 checksum 更新对应字段，继续用同一排序规则参与列表及最近兼容会话查询。重命名成功 SHALL 只以 journal 的持久提交为依据。Catalog 在后续协调取得 lease 并完成验证时更新标题。busy journal 的已索引标题 SHALL 与其他字段一同保留最后一次已验证的值。

一次协调发布的是各 journal 在各自 lease 下验证的快照。某个 journal 在释放 lease 后、快照发布前更新时，该轮查询仍使用本次已验证值。列表与最近兼容会话查询 SHALL 使用该快照的排序；下一次在新事实提交后获取该 journal lease 的成功协调 SHALL 看到更新。预览与实际恢复继续按 thread ID 独立校验 journal。

最后提交事实 SHALL 以当前线程的 journal seq 确定，`updated_at` 使用该记录的实际 UTC 时间。分支的排序事实 SHALL 来自自身创建边界或其后提交的最新记录。系统墙钟回拨时，`updated_at` 可以早于 `created_at`，只按正常排序规则处理，不能因此排除可重放会话或改写 journal。

#### Scenario: Discover the same valid session after a wall clock rollback

- **WHEN** 时钟回拨后成功追加一条记录，最后记录时间早于会话创建时间
- **THEN** Catalog 继续投影该会话与最新 seq、标题和实际 UTC 时间，重建及再打开后仍可查询

#### Scenario: Order by durable record time

- **WHEN** 两个兼容 thread 的文件 mtime 与最后 committed record timestamp 顺序不同
- **THEN** Catalog 按 record `updated_at` 而不是文件 mtime 选择更新的 thread

#### Scenario: Break equal-time ties deterministically

- **WHEN** 两个候选 thread 具有相同 `updated_at`
- **THEN** Catalog 按 canonical `thread_id` 降序返回稳定顺序

#### Scenario: Filter exact compatibility fields

- **WHEN** 同一 `creation_cwd` 下存在不同 Provider family、wire、model 或有效服务的根线程与分支
- **THEN** 精确筛选只返回五个条件全部匹配的候选

#### Scenario: Reconcile the latest durable title and record time

- **WHEN** 已索引会话先后完成两次重命名，第二条标题事实是最新的 committed record
- **THEN** 取得 journal lease 并成功协调后，Catalog 投影第二次标题及该记录的时间、seq 和 checksum
- **THEN** 列表和精确兼容查询仍按该更新时间及 canonical thread ID 排序

#### Scenario: Preserve validated title while the journal is busy

- **WHEN** 另一个进程持有已索引 journal 的 writer lease 并已持久化新标题，而协调无法取得该 lease
- **THEN** 查询可返回上次已验证的标题及该行原有的时间、seq 和 checksum
- **THEN** 后续能取得租约并验证最新 journal 的协调才发布新标题

#### Scenario: Publish a validated observation after the journal changes

- **WHEN** 一次协调读完目标并释放 lease，另一进程在该次 快照发布前完成改名
- **THEN** 已观察到的标题和排序证据可作为本次快照发布，下一次验证目标 journal 的协调取得新标题

#### Scenario: Project branch metadata from its own durable records
- **WHEN** 根线程和分支共享 SessionID，继承前缀含父线程的标题，而分支先创建后改名
- **THEN** 两条不同 ThreadID 的条目独立投影。分支显示本线程创建时间、父 ThreadID 和已提交改名，排序和尾部证据来自分支自身最后提交的记录

#### Scenario: 从分支自身重建当前服务

- **WHEN** 私有快照缺少服务标识，服务 A 的根线程已移走，服务 B 上的授权分支及其普通子分支仍可独立验证
- **THEN** 两个分支均重建为 B，按 A 查询不能选中它们。重建不读取配置、不改写日志

#### Scenario: 从摘要起点及其后代重建目录

- **WHEN** 根线程 A 的日志不可用，摘要分支 B 的日志只有第 1 条创建事实，另一个同 Session 摘要分支 C 已完成本地回合并从 C 复制原生历史创建 D
- **THEN** 重建分别用 B、C 的摘要起点和 D 的原生分支标记确定各自的父、标题、创建时间和服务。B 的最后提交序号为 1，来源序号不参与排序。各线程按自身有效配置筛选，均无需依赖 A 补全条目
- **THEN** D 仍以自身日志的末次提交排序，即使 C 后来另行生成摘要。目标日志中的来源见证和摘要内容均不进入查询字段

#### Scenario: 全局协调仍处理未索引的忙线程

- **WHEN** 指定的摘要目标有合法独立日志，目录协调发现另一个尚未索引且被占用的线程，恰好是其父
- **THEN** 不为取得父子关联去读父正文。全局协调仍报告未索引忙线程，不能据此跳过它并断言目标是最新。指定 ID 直接恢复不以该协调成功为前提

### Requirement: Journal discovery preserves descriptor-bound safety and ownership

Catalog reconciliation SHALL 从已安全打开并校验的 Session 根开始，以 descriptor-relative、no-follow 的方式枚举日期目录与 canonical UUIDv7 journal；目录类型、权限、journal 普通文件类型和权限 MUST 绑定到实际参与枚举与加载的句柄。路径穿越、symlink、非普通文件、非法日期层级或文件名 MUST 在内容读取、repair 或 索引投影前拒绝。

对 journal 执行只读 Loader 前，reconciliation MUST 取得该 journal handle 的跨进程 exclusive lease，并在 Loader、ReplayPlanner 和该 journal 投影完成前保持所有权；同一时刻不得持有多个 journal lease。协调 SHALL 只投影完整 committed 前缀，不执行半行或未完成 batch 的截断/Sync；尾部修复留给完整语义及 Provider 校验后的显式 resume，中段损坏不得因 Catalog 重建被删除或跳过后伪装为合法历史。

#### Scenario: Reject a symlink during catalog scan

- **WHEN** 日期目录或 journal 在枚举边界被替换为指向 Session 根外的 symlink
- **THEN** reconciliation 不读取、repair、截断或索引根外目标
- **THEN** 系统失败或继续使用替换前已经安全取得的目录句柄

#### Scenario: Repair a recoverable tail under one lease

- **WHEN** 未被占用的 journal 仅包含 EOF 半行或未完成尾 batch
- **THEN** reconciliation 在同一 exclusive lease 下只读扫描，原始 journal 全部 bytes 不变
- **THEN** Catalog 只投影只读 ReplayPlan 中的 committed records

#### Scenario: Do not inspect an active journal

- **WHEN** 另一个进程持有目标 journal 的 writer lease
- **THEN** reconciliation 不读取、不 repair、不截断该 journal，也不等待超时猜测 owner 状态

### Requirement: Reconciliation never treats stale index rows as Session facts

一次 reconciliation SHALL 先完成有界 journal 枚举、逐 journal lease/load/replay 和强类型投影，再在 Catalog 锁下原子发布完整快照。发布期间 MUST NOT 获取 journal lease 或等候用户操作。

完整枚举证明 journal 已不存在时，Catalog SHALL 删除对应陈旧行；journal 仍存在但当前 busy 时 SHALL 保留已有行而不得用未验证的文件属性覆盖；journal 存在但无法通过完整校验时 MUST NOT 将旧行继续返回为可恢复候选。只有已完整校验的投影可以新增或更新可查询行。

#### Scenario: Remove a row for a deleted journal

- **WHEN** 一次完整安全枚举确认已索引 journal 不再存在
- **THEN** reconciliation 在同一 Catalog commit 中删除对应 thread 行

#### Scenario: Preserve an indexed busy row

- **WHEN** 已索引 journal 正由另一个进程持有且本次无法取得 lease
- **THEN** reconciliation 保留其最后一次已验证投影，不使用当前 mtime 或 size 修改业务字段

#### Scenario: Exclude a newly corrupted journal

- **WHEN** journal 仍存在但本次 Loader 或 ReplayPlanner 报告中段损坏或语义损坏
- **THEN** reconciliation 不把其旧投影作为可恢复候选返回
- **THEN** 原 journal 保持符合现有 repair 契约，不因索引协调而被删除或重写

### Requirement: Catalog snapshot storage is explicit and private

Catalog SHALL 使用唯一当前 JSON 快照格式，只有已验证的强类型元数据可查询。条目 MUST 包含所需字段和规范类型，拒绝未知或重复字段、重复 ThreadID、错误排序与不完整快照。多个不同线程的条目 SHALL 允许共享逻辑 SessionID。分支条目 SHALL 以 `parent_thread_id` 保存从当前分支边界派生的合法父 ThreadID，根线程条目 SHALL 省略该字段。该字段出现时必须为与当前 ThreadID 不同的 canonical ThreadID，`null` 和空字符串均无效。标题为空字符串表示未命名。缺失或结构损坏的私有快照 SHALL 从 JSONL 重建。派生格式不使用版本标记，不读取或迁移旧 SQLite。

Catalog 配置的构造只在内存中完成。持有资源的实例显式打开、发布和关闭。默认 Catalog SHALL 位于 `~/.easycode/catalog.json`，Session 根和快照路径可分别注入。父目录 MUST 为当前用户拥有的 `0700` 目录，快照、锁与暂存文件 MUST 为当前用户拥有的 `0600` 普通文件。通过同一已持有目录句柄打开，不跟随 symlink。类型、权限及身份以实际句柄核对。跨进程锁须覆盖加载、重建、协调和发布全过程。无法提供等价保证的平台失败关闭。

发布 SHALL 在同一目录创建独占暂存文件，写入并 Sync，再复核暂存和目标身份，原子替换并 Sync 目录。首次发布不得覆盖已出现的陌生目标。仅目录 Sync 成功才替换实例内可查询的快照。目标安全或身份校验错误 MUST 直接返回，不得按损坏重建或删除不认识的对象。发布前取消或失败 MUST 保留原快照；原子替换后同步失败须返回错误，后续打开重新核验所见状态。

#### Scenario: Pure construction has no external effect

- **WHEN** 调用方只创建 Catalog 配置
- **THEN** 系统不创建目录、快照或锁文件

#### Scenario: Rebuild a missing or invalid private projection

- **WHEN** 快照缺失、截断或不满足当前强类型结构，且合法有名及未命名 journal 仍存在
- **THEN** 本次协调以 JSONL 重建当前快照并恢复标题和筛选字段
- **THEN** journal 的 bytes、seq 和 checksum 保持不变

#### Scenario: Reject a substituted file before reading or publishing

- **WHEN** 快照为 symlink、非私有或非普通文件，或暂存及快照目录项在身份复核时与实际句柄不符
- **THEN** Catalog 失败关闭，不读取不安全对象内容，不发布或清理不认识的对象

#### Scenario: Publish only a complete snapshot

- **WHEN** Catalog 更新快照时遇到取消、Sync 失败或进程崩溃
- **THEN** 发布前保留旧代，之后的打开只从仍有效的完整快照或 JSONL 重建恢复
- **THEN** 无法确认持久化时不报告成功且不改写 journal

#### Scenario: Preserve distinct branches of one logical Session
- **WHEN** 当前快照包含多个共享 SessionID 且各有唯一 ThreadID 的已验证条目
- **THEN** 快照接受并重新加载这些条目。重复 ThreadID、非法父 ThreadID 或父线程与自身相等使派生快照无效，再从 journals 重建

### Requirement: Catalog supports bounded thread discovery independent of provider configuration

Catalog SHALL 在同一份已验证的有序元数据上查询根线程与分支。当前目录按规范化绝对 creation cwd 精确相等匹配，不隐式纳入子目录、同名目录或兄弟 worktree。全部目录移除目录筛选。两种范围都 SHALL 先排除指定的源 ThreadID，再对全部合格条目匹配搜索词，最后分页。发现不要求 Provider 选择条件，同目录下不同 Provider、wire、model 或服务均可见。最近兼容会话查询 SHALL 精确匹配目录、family、wire、model 和有效服务五个条件。服务标识仅用于内部匹配，不得向用户输出。

关键词 SHALL 为有效 UTF-8，最多 256 个 Unicode 码点，不接受控制字符。空串匹配全部合格条目。非空查询对原始未截断值与关键词做相同的 Unicode 小写转换后，按字面连续子串匹配，保留空格，不解释正则。显式标题独立匹配，与按 ThreadID、Provider family、wire、model、creation cwd 顺序以单个空格连接的元数据匹配取并集。系统 MUST NOT 跨越标题边界匹配或因同一行多处命中而重复返回。父 ThreadID 仅用于血缘展示，分支类型、SessionID、服务标识、内部定位、时间、校验值、预览、对话、工具及私有原生内容均不参与关键词匹配。不得为标题、正文、摘要或 opaque payload 建立额外搜索索引。

列表 MUST 保持最后 committed seq 对应的 `updated_at` 降序和 canonical `thread_id` 降序，保留原始时间精度。相同 SessionID、标题或时间的不同 ThreadID 仍各占一项。查询 SHALL 区分范围内排除源线程后的候选数和关键词匹配总数，提供页的起始位置、至多指定数量的连续项及 `has_more`。每次请求 1–200 条，搜索覆盖本次观察的全部合格项。`has_more` 仅在当前页之后仍有匹配时为 true。后续页从上页末项之后开始，完整遍历同一结果中的每个 ThreadID 恰好一次。查询 SHALL 支持按完整 ThreadID 定位在全部匹配项中的位置，未命中时不得将同名行认作原目标。

起点 SHALL 以该次匹配的第一条为零。空集合只接受起点 0，结果为空且无后继。非空集合的起点须小于总数。负数、越过末项或来自失效结果的定位请求 MUST 失败，不得当作空页、自动移到末页或改取另一集合。非法范围、目录、排除身份、关键词及页大小 MUST 在查询前拒绝。

#### Scenario: Discover different provider sessions in one directory

- **WHEN** 同一目录存在 OpenAI 与 Anthropic、不同模型的合法 root 会话
- **THEN** 当前目录列表按统一更新时间顺序返回这些会话，不依赖当前 Provider 配置
- **THEN** 最近兼容会话查询仍只返回其精确 selector 对应的会话

#### Scenario: Apply directory filter before limit

- **WHEN** 其他目录拥有更新的会话，而当前目录查询限制为 1
- **THEN** 返回当前目录最新条目，其他目录不占用返回数量
- **THEN** 子目录、同名前缀目录和兄弟 worktree 不被隐式纳入

#### Scenario: Exclude the source thread before limiting candidates

- **WHEN** 恢复选择器从当前会话发起查询，当前会话位于上限内或恰好在上限之后
- **THEN** 仅合格目标计入范围数、匹配数、页大小和后续页判定，当前会话不占位置

#### Scenario: Return exact overflow information

- **WHEN** 筛选后分别存在 N 或 N+1 个可查询条目，调用方请求 N 个
- **THEN** 两次查询均最多返回 N 个，前者 `has_more` 为 false，后者为 true
- **THEN** 时间相同的条目按 canonical thread ID 降序排列，重建快照后结果等价

#### Scenario: Reject invalid query bounds

- **WHEN** 数量为 0、负数、超过 200，或当前目录条件不是规范化绝对目录
- **THEN** 查询失败，不返回部分条目，不执行写入或 journal 加载

#### Scenario: Distinguish an empty first page from an invalid position

- **WHEN** 关键词无匹配时请求首页，或在只含 3 个匹配项时分别从起点 2、3 和负数取页
- **THEN** 无匹配时首页成功且总数为 0。起点 2 仅返回末项且无后继。起点 3 和负数均失败，不改变该匹配结果

#### Scenario: Count root and branch entries within one list limit

- **WHEN** 当前范围存在同一逻辑 Session 的根线程与两个分支
- **THEN** 在相同范围、最近排序和上限规则下按各自的 ThreadID 查询，排除当前线程时仍可看到其合格的源线程和分支

#### Scenario: Find a match beyond two hundred eligible sessions

- **WHEN** 当前范围排除源线程后有 243 条，只有第 201 条的标题含 `Payment`，以 `payment` 查询且每页 1 条
- **THEN** 首页返回该 ThreadID，范围数为 243、匹配总数为 1、无后续页。该词只出现在正文中的其他线程不返回

#### Scenario: Page equal timestamps and locate a sibling by identity

- **WHEN** 五个匹配线程的时间、标题相同，其中包含同一 Session 的多个分支，每页两条
- **THEN** 三页分别返回 2、2、1 条，前两页有后续页。依次拼接得到完整 ThreadID 降序，目标分支的全局位置与其所在页一致。重复查询和相同元数据重建后顺序不变

#### Scenario: Match literal metadata before display escaping

- **WHEN** 搜索词只出现在目录展示截断处之后，或包含模型名中的字面 `.*` 和空格
- **THEN** 按原始元数据匹配，既不匹配显示用省略号和转义文本，也不扩展通配符。一个线程同时命中标题和模型只返回一次

#### Scenario: 发现与继续分开处理同名模型

- **WHEN** 同一目录的两个线程仅服务不同，较新的线程使用另一服务
- **THEN** 两者均可浏览。当前服务的最近兼容查询选择较早的匹配线程，服务标识本身不能作为关键词命中

### Requirement: Session discovery preserves reconciliation and recovery separation

宿主为列表执行协调时 SHALL 沿用既有 descriptor-bound 枚举、单 journal exclusive lease、严格 load/replay、Catalog 锁下的原子发布与 busy/invalid 处理语义。列表查询本身 MUST NOT 自动修复、启动 writer、补偿未完成 turn、恢复 Provider 或执行工具；协调阶段也 MUST NOT 修复，只有 resume 完整验证后才能显式修复。列表不是可恢复性承诺，实际 resume SHALL 重新取得 lease 并校验事实源及 Provider 配置。

#### Scenario: Keep indexed busy metadata without inspecting the journal

- **WHEN** 真实其他进程持有已索引 thread 的 lease
- **THEN** 协调不读取或修复该 journal，列表可返回最后一次已验证元数据
- **THEN** busy 未索引 thread 不凭文件属性创建列表条目，协调报告保留不完整信息

#### Scenario: Rebuild and remove stale rows

- **WHEN** 索引缺失或损坏，或已有条目的 journal 已删除或无法通过校验
- **THEN** 协调按现有规则重建、删除或排除相应投影，不把损坏 journal 当作可恢复条目
- **THEN** 合法完整 journal 的 bytes、record 顺序和 native payload 保持不变

#### Scenario: Leave interrupted turns for explicit resume

- **WHEN** 列表协调读取一个结构合法但 turn 未结束的 journal
- **THEN** 列表只使用已提交事实，不追加 terminal、tool result 或 native output
- **THEN** 后续显式 resume 继续使用既有恢复校验和补偿路径

### Requirement: Cancelled metadata replay aborts reconciliation before publication

目录协调 SHALL 将本次操作的取消和截止时间传递至每份日志的元数据回放。若在回放中观察到取消或超时，协调 MUST 释放当前日志租约，停止处理其余线程，不将该线程计作损坏或忙碌，不发布本轮构建的任何部分结果。首次发布前取消不得安装内存快照或写出新快照文件，原有无效文件不得被覆盖。已有快照在本次发布前取消时保持内存与磁盘内容不变。

协调 MUST 向调用方保留可识别的取消或超时。取得日志租约后，关闭失败必须能独立识别，即使它与取消同时发生。宿主不得把这种失败作为安全取消或可直接重试的普通刷新失败。Catalog 的锁由取得它的所有者按既有生命周期释放。已经发生的快照替换及目录同步失败仍按原发布契约处理。

#### Scenario: Cancel with a previously validated row in memory

- **WHEN** 已有可查询快照，本轮已准备新行，在另一份日志的元数据回放批次间取消，后面还有待处理日志
- **THEN** 不开始下一份日志，已准备的行不可见，旧条目及快照字节不变，成功清理后可重新取得该日志租约。调用者收到取消，不返回一次成功的部分协调报告

#### Scenario: Timeout during initial reconciliation

- **WHEN** 尚未安装快照，回放某份日志时已到截止时间
- **THEN** 不发布初始快照，不写入或修复日志。返回超时错误，不得将空的候选集合当作已完成的刷新

#### Scenario: Do not hide failure to close a journal during discovery

- **WHEN** 选择器协调期间持有的日志租约关闭失败，包括回放同时观察到取消或截止时间到期的情形
- **THEN** 不能查询或安装本轮候选。调用方可分别识别租约清理失败和已发生的取消或超时。选择器按已有致命清理失败流程退出，不因请求已过期而丢弃清理失败
- **THEN** 若仅取消且清理成功，不标记为致命清理失败，旧显示状态不得冒充已完成的新刷新

#### Scenario: Preserve busy and invalid handling without cancellation

- **WHEN** 未发生取消，枚举到真实占用或已确认损坏的日志
- **THEN** 已索引的占用项保留原投影，未索引占用继续报告发现不完整，损坏项沿用既有排除规则

### Requirement: Reconciled discovery remains stable without storage ownership

发现 SHALL 只在完整协调、发布和本次资源清理成功后交付同一次观察的不可变元数据和全存储报告。各行沿用各自 lease 下最近验证的值，保留原有 busy、invalid 及未索引占用语义。浏览期间不得持有本次 Catalog 锁、目标日志租约或专为发现打开的存储句柄。借用的宿主仓库仍归原所有者。

只打开既有索引、协调中止或派生快照发布结论不确定均 MUST NOT 交付新观察。索引内容不变而复用已发布数据时 SHALL 使用本次协调报告。发现资源在打开、协调、发布或返回途中清理失败时，调用方 MUST 能将其与普通读取失败和取消独立区分。后续重复关闭成功不能覆盖此前的清理失败。

已交付视图的查询、定位、翻页和切范围 MUST 只读内存，不能重新打开索引、访问 journal、触发协调或写入搜索状态。外部更新与后续协调不得改变旧视图。取消或超时 SHALL 终止在途查询，不返回部分匹配或错误的空页。预览与恢复仍按选定 ThreadID 独立取得租约和核验事实。

#### Scenario: Query both scopes after releasing the catalog lock

- **WHEN** 一次协调产生含忙碌行的报告，关闭发现资源后其他进程取得 Catalog 锁并更新某个会话
- **THEN** 原视图仍可切范围、搜索和翻页，标题、排序和报告均取自原观察，无存储读取。新协调完成后新视图可看到变化，原视图不变

#### Scenario: Reuse equivalent rows with a different reconciliation report

- **WHEN** 第二次协调时一条已索引线程正忙，验证过的条目值与第一次完全相同
- **THEN** 新观察的行顺序不变，报告包含本次占用。前一次观察的报告不变。未建立索引的忙碌线程不凭空计入候选

#### Scenario: Recognize cleanup failure even when opening the catalog fails

- **WHEN** 打开派生快照时发生取消，已取得的资源在本次打开操作内部关闭失败，随后外层关闭不再持有该资源
- **THEN** 仍可分别识别取消和清理失败，不交付观察，不能按可重试的刷新失败继续浏览

#### Scenario: Cancel filtering without publishing a partial list

- **WHEN** 内存查询已找到若干匹配，尚未完成总数与定位时收到取消
- **THEN** 调用方得到可识别的取消，不安装部分页或计数，已交付视图及存储内容不受影响

### Requirement: Private child journals are excluded from user session discovery

私有子日志 SHALL 使用 Session 根下 `subagents/YYYY/MM/DD/<ThreadID>.jsonl`，只由已验证父关联访问。日期由子身份派生。普通枚举、索引、重建、最近选择、显式恢复、预览、分支和身份查找均不得把子日志作为用户会话。禁止将私有路径或正文写入普通索引。

#### Scenario: Keep continue stable
- **WHEN** 较新的子日志已完成、损坏、仍在写入或目录快照缺失
- **THEN** 重建、搜索、分页计数、忙占位和 --continue 只考虑合法普通线程，子活动本身不刷新父排序，不因子日志损坏阻止无关会话发现

#### Scenario: Reject explicit child selection
- **WHEN** 用户传入子 ID 尝试 --resume、切换、分支或跨服务选择
- **THEN** 不进入私有命名空间，不启动、不修复、不将其作为用户根或普通分支。内部恢复仍可按唯一父关联核验

#### Scenario: Separate private identity checks and ordinary discovery
- **WHEN** 新建普通线程需要排除 ID 冲突或重建普通目录时遇到私有目录
- **THEN** 冲突检查仅能核对目标是否已占用，不能加载私有内容或加入索引。普通发现和显式恢复不借私有路径兜底
