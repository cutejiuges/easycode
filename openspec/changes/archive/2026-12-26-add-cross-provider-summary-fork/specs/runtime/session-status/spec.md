## MODIFIED Requirements

### Requirement: A status query returns one coherent local snapshot

当前交互宿主 SHALL 能在空闲、普通回合、工具等待、手动或自动压缩及交接中的分支摘要生成期间，通过一个带合法请求身份的内部 `query_status` 获取当前线程的已发布快照。该命令只接受请求身份，以专用构造器和准入校验限制输入。不得增设 JSON 命令入口。其他宿主、直接向通用循环提交及已关闭的宿主 MUST NOT 获得快照。查询沿用接收顺序、取消、去重和关闭边界，持有会话交接许可时仍可纯读，不消费许可或待审阅方案。

成功时 SHALL 依次交付一次 `status=accepted, disposition=queried` 接纳结果及一个同请求的 `status_snapshot`，拒绝或调用失败不发布快照。事件仅有会话和线程作用域，必须强类型构造、严格解码并校验。原始载荷和稳定编码的整个事件各自不得超过 32 KiB。请求身份由关联控制项携带。

状态 SHALL 给出当前线程身份、存在时的直接父线程、Provider、受限模型标识、普通请求工作模式、活动阶段、已捕获与后续选定的 effort、已提交普通上下文估算及窗口约束，以及本线程用量。活动与 effort 以 `runtime/effort-control` 为准。分支摘要生成属于用户单独发起的手动摘要，快照复用 `manual_compaction` 身份及 `compacting` 活动和真实阶段，交互宿主按本次申请独立标识分支用途。该活动不代表安装了新窗口。活动时窗口对应已捕获设置，空闲时对应当前选择。窗口与用量 MUST 取自同一已发布视图，缓存单独更新和流式展示不能制造跨次组合。窗口观测失败时仅该部分不可用，不得沿用旧估算或丢弃已发布用量。未配置窗口与估算未知分别表达。排队输入、生成中的输出和暂存摘要不属于已提交事实。

#### Scenario: Inspect pending settings during automatic compaction
- **WHEN** high 回合进入自动压缩，后续 effort 已选为 low，新的输入仍在排队
- **THEN** 一次查询显示当前回合正在压缩、捕获 high 及后续 low，普通请求窗口仍对应已捕获设置，压缩与队列的控制流程不变

#### Scenario: Read without consuming a handoff or review
- **WHEN** 当前交互宿主持有交接许可或有有效的 Plan 审阅邀请并发起查询
- **THEN** 仍能取到原线程的一份快照，许可和邀请保持原有效性。其他实例、直接通用提交或关闭后发起的查询均无快照

#### Scenario: Check the session lifetime at admission
- **WHEN** 查询已经送交控制循环，在接纳检查时宿主停止信号或循环的父上下文已关闭
- **THEN** 即使循环先选中了命令，仍按会话关闭处理，既不接纳查询也不发布快照

#### Scenario: Keep the previous pair until publication
- **WHEN** 工具采样已经保存，已有单独的缓存通知，控制循环尚未接收本次窗口与统计的共同发布
- **THEN** 查询仍返回上一份完整视图，接收后才同时看到新窗口和新增采样。文本增量不推进视图

#### Scenario: Isolate unavailable window metrics
- **WHEN** 切换设置后窗口观测失败，已有合法的普通采样
- **THEN** 快照给出有效模型、设置和已保存用量，窗口标为不可用，不复用旧估算，也不触发重试

#### Scenario: Refuse an ambiguous query or reply
- **WHEN** 查询带有正文、使用仍被占用的请求身份，或事件带无关目标、重复键、未知字段、null、缺失必需字段、矛盾的计量状态或超限编码
- **THEN** 无效命令被拒绝且不会发布快照，无效事件不能作为有效结果使用

### Requirement: Resume and branch preserve ownership without side effects

恢复 SHALL 仅在既有日志关联、所属 Provider 原生证据及压缩计量校验通过后使用已验证事实初始化统计。根线程与以 `thread_summary_forked` 起始的线程覆盖全部本地事实。存在 `thread_forked` 时只累计最后一次该标记后本段的事实。切点 `source_seq` 位于父日志，只有逐字节继承的分支才可用其界定继承范围。日志中实际包含的所有祖先段仍须通过完整校验，不打开外部父日志。切换、重启和重建不得重复累计，压缩前用量不因窗口替换丢失。中断压缩的恢复补偿只有在失败记录 Sync 成功后才计一次无观测。

若普通采样或压缩完成记录已 Sync，但本进程无法 finalize，MUST 沿用现有不可继续状态，不提前发布成功视图，不把本地失败通知计为已保存的失败。再次恢复按实际通过校验的持久化记录归类。

查询 SHALL 只读内存，禁止读取日志、工作区和配置、重新规划窗口、生成输入、推进修订、调用 Provider、工具或 Hook。除已有受控会话标识和设置外，快照不得携带提示词、原生正文、原始计量、密钥、地址、请求头或文件路径。模型标识仅可为受限名称或不可逆摘要。相同条件下检查前后及恢复续写的原生顺序、请求 canonical bytes 和相关 fingerprint MUST 等价。已有进程级 `/cache`、普通回合用量、外部 headless 输出和命令集保持不变。

#### Scenario: Recover a durable completion despite local installation failure
- **WHEN** `compaction_completed` 成功 Sync 后安装失败，本进程仅发出未持久化的失败通知，下次恢复通过完整校验
- **THEN** 恢复后该操作仅计一次成功压缩，失败组均无新增。已 Sync 但未完成 finalize 的普通采样同样由成功恢复的 `sample_usage` 计一次

#### Scenario: Restrict the displayed model before transport
- **WHEN** 模型为普通 `org/model:tag`，或含 URL、查询串、路径跳转、终端控制字符、双向控制字符或超过 512 字节
- **THEN** 常用名称可读，其余输入只产生固定长度摘要。解码拒绝直接夹带上述受限原文的快照，实际请求模型不变

#### Scenario: Switch between a root and nested branches
- **WHEN** A 已有采样和压缩，B 从 A 派生并新增一次采样，C 通过历史切点从 B 派生，然后分别恢复
- **THEN** C 初始用量为空且标明父为 B，B 只含它新增的采样，A 保留原值。继承历史仍用于上下文，查询不打开祖先日志

#### Scenario: Recover an interrupted compaction twice
- **WHEN** 第一次恢复成功补写中断压缩的失败记录，第二次再次打开同一线程
- **THEN** 两次都只计一次不可用，既无再次补写也无模型请求

#### Scenario: Resume without changing continuation
- **WHEN** 两家 Provider 各自从相同已提交历史以相同设置和输入续写，其中一路中途查询和恢复
- **THEN** 查询前后日志字节不变，续写请求满足等价要求，缓存诊断仍保留原进程作用域和恢复基线

#### Scenario: A large parent sequence cannot mask local usage

- **WHEN** A 的切点为 5000，B 的摘要分支在自己的前 50 条记录内完成一次普通采样和一次压缩，再从 B 派生 C
- **THEN** 即时查看和重启 B 都包含这两笔用量，C 的初始统计为空。A 的生成用量只属于 A

## ADDED Requirements

### Requirement: Fork summary accounting follows the source terminal

交互宿主的线程统计 SHALL 另列分支摘要的有观测组和无证据次数。源侧每个已 Sync 的 `fork_summary_finished` 恰入其中一组一次。有观测组使用同一线程聚合和五项状态规则，含有可信观测的失败或取消。无证据表示无可核验的用量，不能推断无成本或实际请求次数。两组与普通采样及三类切窗压缩统计互斥。复用已安装摘要、导入、撤销发布、目标恢复与反复查询均不产生操作计量。成功终态同步后仅推进用量事实，窗口仍指向同一已提交修订。不得新增摘要正文或原始计量到事件、常驻行或诊断。

#### Scenario: The meter follows the terminal even when the user cancels

- **WHEN** 源生成已保存观测，用户在授权页取消，再次查询并恢复
- **THEN** 分支摘要有观测组保持一次，已安装压缩组不变。若源在开始后中断，只有恢复确认写入中断终态才增加一次无证据计数
