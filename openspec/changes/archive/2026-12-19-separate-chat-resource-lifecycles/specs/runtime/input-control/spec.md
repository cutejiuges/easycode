## ADDED Requirements

### Requirement: Host assembly retains ownership until successful transfer

宿主 SHALL 在交付会话前持有本次装配中新取得且尚未移交的每项资源。准备、恢复或启动失败时 MUST 停止已启动的工作，等待其完成并按依赖关系释放所持资源。交付完成后只有接管方负责最终关闭。系统 MUST 同时保留初始失败和清理结果，不撤销已经发生的持久化事实，不把既有写入故障当成本次清理失败。

#### Scenario: Assembly fails after the writer and private sources are acquired

- **WHEN** 已取得独占 writer 的会话在输入源启动后、宿主交付前失败
- **THEN** 该尝试停止输入源并等待其退出，所有自有依赖只释放一次，清理结束后同一线程可重新取得租约
- **THEN** 已确认的修复、恢复写入和维护结果继续可见，失败不触发补偿性改写或重放

#### Scenario: Host startup and final cleanup both fail

- **WHEN** 已转交资源的宿主启动失败，随后最终关闭也报告错误
- **THEN** 宿主保留启动原因和最终清理失败，清理取消不覆盖先发生的启动错误，不遗留运行任务，不重复写出用户可见的终态或泄露底层细节

### Requirement: Terminal resources outlive every borrowing session

终端已持有的共享资源 SHALL 由源、候选和只读操作按需借用。共享资源尚未取得时，只读操作 SHALL 负责释放其临时取得的资源，不得为浏览而启动会话。候选失败、撤销或源退役 MUST NOT 关闭其他使用者仍依赖的共享资源。终端 SHALL 等待全部借用者退还资源后才完成最终释放。无共享终端的宿主 SHALL 在自身清理中完成同类资源的释放。

#### Scenario: Browse before the first session is created

- **WHEN** 启动选择器在没有活动会话及共享工作区时只列出或预览线程
- **THEN** 临时打开的目录、索引和读取租约由本次操作释放，不构造在线控制或持有写入权
- **THEN** 已有共享仓库时同类操作只归还借用，不关闭共享仓库

#### Scenario: A prepared target is abandoned before acceptance

- **WHEN** 已有源的切换在目标启动后、接管前整体取消，或当前候选失活且可以安全清理
- **THEN** 候选的私有任务、writer 和租约先完成清理，再向仍健康的源归还匹配的许可
- **THEN** 源继续使用原工作区及扩展快照，无须重新发现扩展，已确认的目标发布结果仍可见

#### Scenario: A stale operation cannot release another handoff

- **WHEN** 同一选择流程只取消列表或预览，或者旧代次的准备结果在当前请求生效后才返回
- **THEN** 仅处理旧操作的自有资源，不归还仍属当前流程的许可，不发布旧候选，也不把旧结果应用到同线程的新实例

#### Scenario: Publication is uncertain before candidate startup

- **WHEN** 新根或分支取得发布接纳，持久化结果不确定
- **THEN** 保留原请求绑定的真实目标身份和不确定结论，不把该目标作为可接管候选，不重新发布
- **THEN** 只有确认本次清理完成且源仍健康时才可返回源，源不安全或实际清理失败则结束宿主

#### Scenario: The terminal exits after acceptance while the source is retiring

- **WHEN** 宿主已接受交接，源仍在清理，此时宿主退出或源清理失败
- **THEN** 不重开源输入，不激活目标，等待两侧私有资源和全部借用操作退出后才关闭共享资源
- **THEN** 各侧的最终关闭结果和真实发布结论均可追溯，不重复执行退役动作

### Requirement: Host termination can escalate before a runner returns

宿主 SHALL 为每个会话从首次观察到终止请求起提供一次有界等待，覆盖交互实例退役、单次输出中断、流式控制确认接纳关闭及输入输出故障引发的停止。停止已发出时 MUST 能取消仍在进行的输入准备并推动活动操作结束，不依赖输入输出关闭先返回。运行器仍在等待内核收口时，宿主 MUST 能在等待超时后主动关闭该会话的 Provider，保留超时并继续等待原运行器及其清理完成。升级和正常释放 SHALL 共享同一次 Provider 关闭的最终结果。超时 MUST NOT 提前释放运行中的依赖、跳过已接纳的写入或制造另一份终态。

运行器持有的输入或输出描述符关闭失败 SHALL 作为独立清理失败保留。仅有清理失败时宿主返回失败，已有终止错误时不得覆盖主因或重复报告。

#### Scenario: One shot output fails during active sampling

- **WHEN** 单次 JSON 输出在交付增量时失败并发出中断，宿主仍在等待活动流结束，首次关停等待到期
- **THEN** 即使调用者没有取消也会触发升级，实际读取退出并完成内核收口前仍保有工作区和 writer 租约
- **THEN** 等待结束后关闭所有私有资源，不向已损坏的输出追加错误

#### Scenario: Stream control stops while its parent remains live

- **WHEN** 流式宿主已接纳 `session.shutdown` 或因协议错误请求停止，父上下文仍有效且活动操作未在等待期限内结束
- **THEN** 升级无需等到流式运行器返回，保留原有响应、排队输入处置及终态顺序，最终清理错误与等待超时均不丢失

#### Scenario: Broken stream output overlaps input preparation

- **WHEN** 流式宿主发现输出已损坏，另一条输入仍在准备附件，关闭输入描述符也暂时受阻
- **THEN** 停止和取消准备均可独立推进，关停等待不会被描述符关闭阻塞，未被接纳的输入不进入新回合
- **THEN** 在准备栈、控制循环及输入输出清理实际退出前不释放仍被使用的工作区或租约，不重复关闭输入输出

#### Scenario: Normal draining and individual controls do not retire the host

- **WHEN** 仅输入到达 EOF、一次关闭命令被拒绝，或仅指定回合被中断
- **THEN** 不因这些事件启动整会话的强制关闭，已接纳工作仍遵循各自的排空或取消契约
- **THEN** EOF 正常排空后如果输入关闭失败，宿主仍返回清理失败，保留已提交的回合终态

#### Scenario: A reported failure is followed by a cleanup error

- **WHEN** 单次 JSON 已交付失败终态或流式宿主已输出结束机器流的错误，此后资源释放也失败
- **THEN** 仍返回失败并在内部保留清理证据，机器流不追加第二份错误，已交付的终态不变
- **THEN** 仅有一次普通回合失败且流式控制进程仍健康时，不把该回合的终态等同于整条机器流已经结束

#### Scenario: Multiple stop signals race with completion

- **WHEN** 宿主取消与内部停止重叠，或正常关闭与超时升级先后到达
- **THEN** 不延长首次等待期限，不重复关闭 Provider，真实控制已结束且仅剩输出收尾时，不因运行器尚未返回而误判为活动采样超时
- **THEN** 所有关闭者在同一最终结果发布后返回，既有输出已报告或不可用的分类保持不变
