## MODIFIED Requirements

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
