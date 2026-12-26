## ADDED Requirements

### Requirement: The current interactive host can observe status without an admission gap

只有当前交互宿主 SHALL 能以合法、独立的请求身份提交无正文、无目标的内部 `watch_status`。同一控制 owner 在一次有序接纳中确认宿主和取消边界、确定首份有效状态并建立唯一观察关系。成功后在宿主保持连接时，同一有序输出先交付一次 `status=accepted, disposition=watching`，再交付不可被合并掉的首份 `status_updated`，后续替换值沿用该观察身份。接纳时的状态及此后发生的变化之间 MUST NOT 有观察空档。拒绝或调用失败不能建立观察或产生该次更新。单次 `query_status` 仍只对应一次 `queried` 回执和一份 `status_snapshot`。

观察 SHALL 沿用 `runtime/input-control` 的身份和关闭约束。观察身份在有效期内始终占用，不能被已完成请求的有界淘汰释放。相同身份的重复命令以 `duplicate_request` 拒绝，仍可接纳期间另一合法身份的第二次登记以 `session_busy` 拒绝，均保留原观察。接纳前取消无副作用，接纳后结束登记调用不撤销观察。允许在已有交接许可下纯读，不消费许可、方案或输入，不占用输入队列或使空闲会话变忙。排空及关闭期间拒绝新登记，宿主脱离、实例退役或控制流结束时作废观察。清理 MUST NOT 等待额外取消命令、观察确认或最终空闲更新。

#### Scenario: Cover a publication immediately after registration
- **WHEN** 当前交互宿主在窗口 A 登记，紧接着发布窗口 B，此后没有用户输入
- **THEN** 先收到该请求的 watching 回执和 A，再观察到 B。若 B 在登记前已发布，首份即为 B

#### Scenario: Enforce the admission boundary
- **WHEN** 直接通用提交、其他实例或非交互宿主尝试登记，或在接纳检查时调用已取消、宿主已停止或父生命周期已结束
- **THEN** 不接纳、不产生首份或后续更新。已有合法观察不因其他请求受损，未挂载的候选也不会自行产生首份状态

#### Scenario: Keep the watch identity reserved while queries finish
- **WHEN** 已接纳登记的短调用结束，期间完成了超出近期身份保留容量的单次查询，随后以观察身份再次提交命令并以新身份再次登记
- **THEN** 分别收到 duplicate_request 和 session_busy，原观察继续交付。另一个合法身份查询状态只返回该次查询的回执和快照

#### Scenario: Preserve handoff and retirement
- **WHEN** 空闲来源持有交接许可和有效审阅邀请，观察仍有效或此时才完成登记，随后交接失败或成功
- **THEN** 观察不改变许可和邀请。失败返回健康来源时继续原观察，成功退役时清除来源观察，不转移给接管实例，不延迟原有关闭和资源释放

#### Scenario: Detach before the first snapshot is consumed
- **WHEN** 当前登记已被接纳，宿主尚未消费首份状态便退出，或控制循环已开始排空时又收到另一新身份的登记
- **THEN** 脱离后可停止向宿主投递并按原规则排空，不等待首份被确认。排空期间到达 owner 的新登记以 session_closing 拒绝，不产生新观察

### Requirement: Status updates carry a bounded complete ordinary view

`status_updated` SHALL 具有专用强类型构造、严格解码和校验。关联控制项携带观察请求身份，事件外层限合法 SessionID、ThreadID、时间及事件种类和载荷，禁止 TurnID、CompactionID、ItemID 或 CallID 等无关外层目标。原始载荷和完整稳定编码事件各自 MUST 不超过 32 KiB。每份更新独立包含受限模型标识、普通请求模式、含 Provider 家族的完整 effort 状态、窗口可用性及可用时的已提交普通窗口。活动身份仅在 effort 契约内表达。拒绝未知字段、重复键、null、缺失必需值、非法作用域、冲突的预算或活动身份。不得传递线程累计用量、任务正文、提示词、原生历史、地址、路径、密钥或请求头。

更新 SHALL 采用与单次查询相同的模型约束、窗口发布事实和 `runtime/effort-control` 语义。活动时使用捕获的普通请求设置，空闲时使用当前选择。模式确认、选择、捕获、活动身份、阶段、取消标志、实际清理和已发布窗口的有效变化均须纳入变化判断。持续有效的最终状态须可见，尚未入流的中间刷新可合并。只在同一完整状态转换结束后判断变化。观测失败仅使窗口不可用，MUST NOT 拼接旧值。压缩以已安装并发布的窗口为准，不把临时摘要、完成通知、草稿、排队输入、缓存通知或流式输出当作新窗口。

#### Scenario: Track a captured operation across cancellation and cleanup
- **WHEN** 普通回合捕获 high，后续选择 low，经历工具等待、自动摘要、取消请求、终态及延迟的实际清理
- **THEN** 可观察的活动快照始终保留所属操作的 high 和后续 low，取消标志可与阶段共存。终态只进入 finishing，完成清理后才允许展示空闲或下一操作的捕获

#### Scenario: Observe changes without a new history revision
- **WHEN** 切换普通请求模式导致窗口估算变化，或仅 effort 来源改变且选定的请求值相同
- **THEN** 即使历史修订不变也交付变化后的完整状态，不会以来源不同伪造 pending 或把新模式与旧窗口组合

#### Scenario: Keep a newer window after compact hooks
- **WHEN** 压缩安装后发布 18,000，随后 SessionStart 提交上下文并发布 22,000，最后到达的压缩完成通知仍描述 18,000
- **THEN** 最终估算保持 22,000。安装后的取消不回滚，安装前失败且没有后续发布时保留原有效窗口

#### Scenario: Remove stale estimates without losing settings
- **WHEN** 已发布的窗口从可用变成观测失败，宿主已消费此更新，随后得到了估算未知但容量已配置的新窗口
- **THEN** 前一份仅窗口不可用，仍保留模式和设置。后一份明确估算未知与配置容量，两次均不沿用以前的数字

#### Scenario: Reject malformed or identifying data
- **WHEN** 模型配置含地址或控制字符，或收到含重复键、错误身份、未知字段、矛盾预算、缺失可用性、null 或超限编码的更新
- **THEN** 构造时模型只保留与单次查询一致的安全摘要，非法更新不能作为有效状态交付，不在错误中回显原文

### Requirement: Passive updates converge without competing with required results

首份之后，观察 SHALL 仅对语义变化产生更新，在现有有界输出流之外至多保留一份最新待发完整状态。只允许合并尚未入流的后续被动状态。原有回执、审批、输入结算、工具结果、终态和已入流项目的顺序与交付义务 MUST 保留。正常消费恢复且会话仍有效时，即使不再发生变化或输入，也须交付最终有效值。退出时允许作废尚未入流的被动刷新，按原宿主脱离规则排空控制流。

观察 SHALL 只读内存，保留空间和单次投影成本不随历史长度增加。禁止轮询、额外历史遍历、窗口重算、按文本或推理分片构造状态、推进修订、调用模型、Hook 或工具。外部 headless 命令和输出、权限、存储、Provider 原生顺序、请求 canonical bytes 及缓存 fingerprint MUST 保持原契约。

#### Scenario: Converge after a slow consumer
- **WHEN** 首份 A 已入流，输出背压期间依次产生尚未入流的 B、C、D，之后恢复消费
- **THEN** 待发状态不超过一份，无需按键即可观察 D。相邻重复的同一语义值不产生新更新

#### Scenario: Restore an identical idle value after an early failure
- **WHEN** 宿主已观察到空闲 A，随后收到启动控制消息。工作在首次输入提交前失败，活动状态 B 尚未入流，真实清理后回到与先前相同的 A
- **THEN** 允许合并中间刷新，但必须在清理后交付一次最终 A。宿主无需按键或等下一回合就能重新显示正确的空闲状态

#### Scenario: Shut down with a full output stream
- **WHEN** 有待发刷新和正在收口的回合，宿主停止消费并请求关闭
- **THEN** 被动刷新不阻挡脱离和排空，原有回合持久化、唯一终态、清理与最终关闭完成条件保持

#### Scenario: Preserve provider continuation across observation
- **WHEN** 两家协议分别以相同输入和已提交历史比较无观察、开启观察和中途恢复续写，并改变同一响应的增量分片数
- **THEN** 分片不产生额外状态构造或规划，观察没有额外请求、日志写入或工具执行，续写的原生顺序、请求 canonical bytes 和相关 fingerprint 分别等价，外部宿主无观察入口或输出
