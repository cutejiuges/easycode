## MODIFIED Requirements

### Requirement: Catalog metadata and ordering are deterministic

每个可查询根线程或分支投影 SHALL 至少包含 `session_id`、`thread_id`、journal 相对定位、`created_at`、最后 committed record 的 `updated_at`、最后 committed `seq` 与 checksum、规范化 `creation_cwd`、Provider family、wire、model 和当前线程有效的 `service_id`。所有字段 MUST 从已验证 ReplayPlan 及其 committed records 派生；文件 mtime、ctime、inode、扫描时间和 快照 写入时间 MAY 仅作为重扫提示，不得成为用户可见 recency 或兼容性事实。

私有快照条目 MUST 按 `session/jsonl-store` 的规范保存服务标识。根线程取 `session_meta`，分支取逐段验证后属于本线程的 `thread_forked`。快照中标识缺失或非法时，按当前结构损坏规则从日志重建。不得从当前配置、父线程条目或配置名推断，也不得保留服务地址、配置名或转移授权。

Catalog SHALL 支持按规范化 `creation_cwd`、Provider family、wire、model 和 `service_id` 精确筛选可恢复的根线程和分支。最近排序 MUST 使用 `updated_at` 降序，并以 canonical `thread_id` 降序打破时间相同的平局，使重复查询、重建和不同进程得到相同结果。

根线程的创建时间和标题 SHALL 从各自已验证的初始元数据及最新标题事实取得。没有已提交标题的根线程 SHALL 投影为未命名。分支的 `created_at` 和父 ThreadID SHALL 来自定位该线程的、已完成验证的 `thread_forked`，其标题 SHALL 按本线程的创建标题及后续改名投影。父线程身份仅供血缘展示。标题事实成为 journal 最后一条 committed record 时，Catalog SHALL 以它的时间、seq 和 checksum 更新对应字段，继续用同一排序规则参与列表及最近兼容会话查询。重命名成功 SHALL 只以 journal 的持久提交为依据。Catalog 在后续协调取得 lease 并完成验证时更新标题。busy journal 的已索引标题 SHALL 与其他字段一同保留最后一次已验证的值。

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
