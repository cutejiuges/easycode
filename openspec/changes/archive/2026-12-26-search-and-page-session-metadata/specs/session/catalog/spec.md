## MODIFIED Requirements

### Requirement: Catalog supports bounded thread discovery independent of provider configuration

Catalog SHALL 在同一份已验证的有序元数据上查询根线程与分支。当前目录按规范化绝对 creation cwd 精确相等匹配，不隐式纳入子目录、同名目录或兄弟 worktree。全部目录移除目录筛选。两种范围都 SHALL 先排除指定的源 ThreadID，再对全部合格条目匹配搜索词，最后分页。发现不要求 Provider 选择条件，同目录下不同 Provider、wire 或 model 均可见。最近兼容会话查询仍 SHALL 精确匹配目录、family、wire、model 四个条件。

关键词 SHALL 为有效 UTF-8，最多 256 个 Unicode 码点，不接受控制字符。空串匹配全部合格条目。非空查询对原始未截断值与关键词做相同的 Unicode 小写转换后，按字面连续子串匹配，保留空格，不解释正则。显式标题独立匹配，与按 ThreadID、Provider family、wire、model、creation cwd 顺序以单个空格连接的元数据匹配取并集。系统 MUST NOT 跨越标题边界匹配或因同一行多处命中而重复返回。父 ThreadID 仅用于血缘展示，分支类型、SessionID、内部定位、时间、校验值、预览、对话、工具及私有原生内容均不参与关键词匹配。不得为标题、正文、摘要或 opaque payload 建立额外搜索索引。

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

## ADDED Requirements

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
