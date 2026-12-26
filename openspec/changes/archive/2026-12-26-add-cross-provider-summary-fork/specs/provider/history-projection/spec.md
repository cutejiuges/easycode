## MODIFIED Requirements

### Requirement: Active window projection is distinct from complete history

完整历史和 transcript 投影 SHALL 保持原始用户/assistant 消息、真实 turn/InputID、原生提交 ordinal 和工具锚点，不因压缩删除或重新编号。系统 SHALL 另提供有效窗口的只读语义快照供规划，包括带独立来源的摘要文本与 checkpoint 后可见消息。summary MUST NOT 伪造用户/assistant turn。所有投影只从 Provider-native facts 派生且不得反向构造请求。压缩摘要详情 SHALL 从 Provider checkpoint 只读投影产生。目标初始摘要详情只从该 Provider 验证后的 `thread_summary_forked` 原生内容投影。宿主按各自的 Session sequence 插入独立边界，不把两种摘要追加到普通 transcript native ordinal。

#### Scenario: Preserve complete history and expose a shorter window
- **WHEN** 一个含工具的会话完成手动压缩
- **THEN** 原始 ProjectHistory/Transcript 消息和锚点保持不变，有效窗口快照只包含摘要与之后增量
- **THEN** 两种投影均无 I/O、不暴露 opaque reasoning，修改返回副本不影响窗口

#### Scenario: Render a checkpoint summary
- **WHEN** 宿主显示压缩摘要
- **THEN** 使用独立压缩边界和摘要详情，不生成假的用户 InputID、turn 或 assistant completion

含初始摘要的目标在首次本地压缩前 SHALL 按初始摘要、目标有效增量的顺序投影。成功安装 checkpoint 后，初始摘要退出有效窗口，完整历史中仍可独立查阅。有效窗口 SHALL 在已安装原生摘要之后及其后的真实历史之前，保留本 checkpoint 已提交的 compact 上下文。真实 turn 内的 startup/resume、异步上下文和同步输入附件按原生位置参与有效窗口，按模型实际收到的包装计量且每段只计一次。后续 checkpoint 覆盖的旧上下文退出有效窗口，完整历史仍保留真实来源与位置供读取。既有 /resume 预览继续只选择真实用户及 assistant 文本，SessionStart 和异步上下文及同步 Hook 附件不占预览正文或条数预算。

#### Scenario: Project a compacted window after both sources
- **WHEN** 首轮普通自动压缩后依次保存本 checkpoint 的 compact 上下文、当次 resume 上下文和真实输入
- **THEN** 有效窗口保留摘要、compact 上下文、resume 上下文和真实输入的内容顺序。完整历史仍可投影旧事实

#### Scenario: Preview a history with saved hooks
- **WHEN** 离线预览含两种 SessionStart 作用域及真实用户和助手文本
- **THEN** 验证覆盖全部原生事实，预览只返回真实用户和助手文本，且正文预算不会被 Hook 内容占用

#### Scenario: 只读查看目标初始摘要
- **WHEN** 用户在仅含初始摘要的目标会话中打开 Ctrl+O，随后查看历史召回和会话预览
- **THEN** 详情按独立来源分页展示获准的完整摘要，转义只作用于显示副本。真实对话列表、用户召回和预览消息仍为空。摘要不占用工具锚点，也不产生助手完成、任务状态或新的输入身份

#### Scenario: 保留已覆盖的摘要起点
- **WHEN** 目标完成本地回合及一次压缩，用户重新打开并查看初始摘要
- **THEN** 初始摘要与本地压缩分别位于各自的真实记录位置。有效窗口只包含最近压缩及其后续内容。阅读不访问源日志，不改变原生请求字节、计量和指纹

### Requirement: Stored native history supports offline semantic projection

每个受支持 Provider SHALL 提供不依赖连接凭据、base URL、transport 或活动 Runtime 的离线语义投影能力，接收强类型 thread/Provider/wire/model 来源与有序恢复记录，并支持对宿主提供的关联强类型压缩和分支摘要生成用量证据进行离线校验。离线投影与证据校验 SHALL 与正式恢复共享当前 native strict decoder、role/InputID 关联、历史顺序/tool pairing、初始摘要及其前驱、checkpoint 去重/source/fingerprint 和用量证据验证规则；不得绕过未知 shape 检查或使用兼容 reader。

投影 SHALL 只进行可取消的内存计算，无文件、数据库、网络、进程副作用或隐藏后台任务；未完成完整验证不得返回部分成功视图。模型来源 SHALL 使用已验证的存储 metadata，不依赖当前连接模型。返回 SHALL 是独立的完整语义历史快照，保留现有可见文本/真实身份规则，不暴露可执行 Conversation、原生内部对象或 opaque 数据。

#### Scenario: Project both provider histories without connection configuration
- **WHEN** 调用方仅提供合法来源和当前恢复记录，没有任何 API key/base URL
- **THEN** 两家 Provider 均可返回与正常恢复后 ProjectHistory 相同的可见语义，网络/文件/进程操作为零

#### Scenario: Reject inconsistent native or compaction records
- **WHEN** 任一记录包含错误 role、InputID 关联、配对顺序、重复 checkpoint、错误 source 或 usage/provenance
- **THEN** 离线校验拒绝整份输入，其合法性判定与正式恢复的只读校验一致，不返回部分视图

#### Scenario: Cancel an offline projection
- **WHEN** 调用在接收前或逐条验证期间取消
- **THEN** 不返回成功视图，无外部副作用，已创建临时内存状态不成为共享历史

#### Scenario: 首轮之前也核对初始摘要
- **WHEN** 目标日志没有任何普通提交，首批摘要原生包装损坏但外层校验和合法
- **THEN** 离线投影与正式恢复同样拒绝整份日志，不得以没有可见用户消息为由跳过验证

## ADDED Requirements

### Requirement: 导入摘要使用独立的只读转录条目

完成目标原生验证后，宿主 SHALL 在当前线程查询中按本地首条记录位置插入唯一 `imported_summary`，同时支持主线和 Ctrl+O 列表。仅此已验证起点可产生该项。游标为 sequence 1、item 0，固定短文案 `Summary imported`，More 为 true。TurnID、InputID 和 CompactionID 均为空，其他工具、执行、文件、推理、检查、来源和详情序号元数据均为空值。须有专属强类型构造、严格解码和校验。禁止作为普通 Provider 转录、提交或 RuntimeEvent 接纳，不能重置主线的 checkpoint 位置。源端单独生成不产生此条目。

正文 SHALL 仅按当前线程及该游标通过 `TranscriptText` 范围查询提供，复用已有 UTF-8 边界、50 项列表、单页 64 KiB 及共享四页缓存限制。主线不自动加载，详情按需安全展示，不解析 Markdown 或控制指令，不返回源见证、固定包装或任务。切换激活后旧查询结果不能挂入新视图。本地成功压缩可以按原规则截断主线，Ctrl+O 保留起点。

#### Scenario: An initial summary is the only queryable node

- **WHEN** 目标只有首条导入记录，激活后首次查看主线并打开长摘要详情
- **THEN** 首屏只有一个固定提示，未请求正文。主动查看时可跨多字节边界分页取全，不要求原始文件、回合或安装 ID，返回主线不带入详情文本

#### Scenario: No fabricated turn or installation may be attached

- **WHEN** 查询条目使用其他游标、普通输入身份、压缩 ID 或执行元数据，或使用其他线程和非文本来源读取
- **THEN** 严格拒绝不匹配的条目或读取，不降级为用户消息或压缩，不泄露其他激活的正文
