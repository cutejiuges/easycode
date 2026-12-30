## MODIFIED Requirements

### Requirement: The foreground execution tree bounds a batch to two children

每棵已接管的活动执行树 SHALL 仅允许根深度 0 派生深度 1 的至多两个前台子操作。仅按 runtime/background-subagent 允许一项转入后台并继续占用原名额。后台执行未结算时全树不得出现另一项委派。两项必须来自同一父回合同一采样的相邻委派。已确认次数与待确认保留之和不得超过四。确认只把保留转为已计数。前序屏障关闭后才能保留名额，准备、执行、子结算和关闭期间持续占用。待确认的保留也占名额。父每轮最多四次持久准入，含失败和取消。保留在接收前撤销不计次数。同一父调用或子身份不得重复占用，迟到的确认、归还和用量不能影响其他操作或下一回合。独立普通分支不共用进程内额度。准入绑定父调用、子线程、目录、角色和额度。整批准入完成前禁止为其中任何一项发布子日志、打开子连接或发起远端请求。

#### Scenario: Execute two role combinations
- **WHEN** 同一父采样给出相邻的两项 Explore，或 Explore 和 Review 各一项，且预算充足
- **THEN** 两项可以同时等待模型，各有独立连接、历史、取消来源和启停观察身份。单项真实启动和有效终态至多各触发对应观察一次，未启动不触发。每项独立的读批最多 8 路，两项合计最多 16 路，不能借用对方的 32 个工具位置。父不会在二者完成前开始下一批

#### Scenario: Refuse recursion and a fifth start
- **WHEN** 子模型尝试再次委派，或同一父回合已有四次持久准入后又发出合法委派
- **THEN** 前者按未声明工具拒绝，后者原位置返回受限结果。不得消耗新名额、发起子请求或运行对应 Hook

#### Scenario: Respect pending and retiring owners
- **WHEN** 仅剩一次准入或两个名额之一仍在关闭，或旧保留在新保留生效后再次释放
- **THEN** 不能重复承诺最后一次准入、借用尚未清理的名额或误释放新操作。旧父回合未退出前不得切换到新父回合执行。已交接的单项允许在旧父回合退出后继续，新父回合不得借用其名额

### Requirement: Cancellation and cleanup have one owner and one terminal decision

来源父回合的有效中断 SHALL 传播到该回合的每个活动子操作，包括交接已选定而回执尚未同步的项，宿主关闭传播到本实例全部活动子操作，子超时或普通失败只终止当前子操作。首次得知发布状态不明、持久化失去确认或清理失败时，知情方须立即撤销新父结果提交资格、封锁父执行并中断仍活动的同伴，不得等待清理返回或有序收集。私有资源打开与发布方和已接管资源的子操作都受此约束。普通父取消仍允许结算真实结果，不得屏蔽致命故障。父操作须等待所有未移交的子操作和关闭动作退出。已交接单项的等待和清理确认责任由父会话保持至实际退出，保留已确认前缀，不得越过未确认的结果继续提交。自保留起就覆盖资源打开、发布、首输入和采样。最先确立的取消来源决定尚未交付的失败类别，已被接收的终态先等实际结果。下述普通取消和独立超时场景均以持久化及清理可确认为前提。接收前取消不启动相应动作，已接纳的持久操作必须等待真实结果。每次子启动最多一次终结和一份完成凭据。必须先停止新增工作、收束活动流和读任务、关闭所有已打开资源并确认清理，才能归还名额。清理和持久状态无法确认时必须阻止后续普通执行，超时不得移交给无主后台工作。

#### Scenario: Interrupt before and after admission
- **WHEN** 父取消发生在 started 接收前，或接收后但子首输入尚未提交
- **THEN** 前者无子线程且归还保留，后者先确认提交状态再关闭已打开资源。没有真实启动就不发启停事件

#### Scenario: Preserve a winning completion
- **WHEN** 子成功终态已被接纳并确认，随后父取消
- **THEN** 保留成功结论，按原序补齐必需配对，父不再采样。晚到的取消、超时或进度不能产生第二份结论

#### Scenario: Keep ownership across shutdown timeout
- **WHEN** 子流或读任务阻塞使首次关闭等待超时
- **THEN** 保留名额、必要句柄及排他所有权，升级中断且允许再次等待同一完成信号。实际退出并完成最终同步及关闭后各资源只释放一次

#### Scenario: Cancel between the two admissions
- **WHEN** 第一项 started 已被父写入方接收，第二项尚未被接收时父取消
- **THEN** 等待首项真实回执，仅对已接纳项执行一次取消收尾。第二项不发布子日志或启动请求，按序配对未准入取消。若接收结果无法确认，禁止继续追加普通结果

#### Scenario: Retain an earlier completion from the later call
- **WHEN** 后项成功凭据已经确认，前项服务仍阻塞，此时中断父回合
- **THEN** 前项连接被主动中断。按真实结局先结算前项，再交付后项确认的成功。父回合不再采样。即使首次关闭超时也要等待两项清理完成

#### Scenario: Observe a fatal failure out of order
- **WHEN** 后项发布已不确定且暂存清理阻塞，或后项 writer 写入不明、最终 Sync 失败而 Close 阻塞，前项正在等待模型或进入下一次采样
- **THEN** 解除 Close 阻塞之前前项已收到主动中断，不能再准入新请求。父保留资源所有权并等两项退出，用户随后取消也不能降级故障

#### Scenario: Fence a pending parent write at writer admission
- **WHEN** 后项触发致命封锁，前项已取得父结果票据，写入方正在接收前项的结果
- **THEN** 以成功入队所对应的最后一次取消检查为接收点。封锁先于接收则无新增父结果，接收在先则等真实回执并仅安装确知成功的事实。适用于冻结成功、失败和取消。禁止继续补写后项、后缀、整组输出或普通回合终态

#### Scenario: Keep a local deadline local
- **WHEN** 仅 A 的独立期限到达，B 仍健康且无致命故障
- **THEN** 只中断 A。接收前按未准入取消，已准入且首输入前按 subagent_start_failed，首输入确认后按 subagent_timeout，已确认终态保留。B 继续，父完成配对后仍可采样

### Requirement: A private operation participates in root shutdown

私有资源交给执行者前 SHALL 由打开方收束，接管后由子操作唯一关闭。用户改变前后台归属不得重新打开或移交私有资源。来源父回合取消与子期限均须能主动中断独立子连接。已交接一项时来源回合正常结束及后续回合中断均不得终止该子连接。关停不得依赖界面读取、进度管道或仅对父连接的关闭。父会话须等待真实子执行退出和所有收尾结果，才可释放共享根。

#### Scenario: Close a partially opened child
- **WHEN** 父停止与子资源打开成功同时发生
- **THEN** 返回资源只有一方接管并完成关闭。未启动时零模型调用，不触发启停观察

#### Scenario: Interrupt a blocked private transport
- **WHEN** 子连接阻塞并且父连接关闭或进度消费暂停
- **THEN** 子连接收到独立中断，流持续收束，子名额、共享根和必要 lease 保持至实际退出。正常完成与中断并发也只关闭一次

#### Scenario: Keep a running child independent of normal worker teardown
- **WHEN** 父正常回答并释放本轮资源，或者交接后父请求普通失败但会话仍可继续，子请求尚未完成
- **THEN** 原连接与期限保持有效，后续读取和停止观察不依赖旧回合的输出通道，旧回合的清理取消不得解释为用户中断。若宿主随后关闭，仍能中断原连接

#### Scenario: Cancel before final receipt
- **WHEN** 最后一批子采样已准备好但尚未被持久写入方接收时取消
- **THEN** 丢弃未提交候选，按真实原因关闭，不产生成功终答。若已经接收则等待实际提交结果，不确定要停止后续普通执行

### Requirement: A targeted stop withdraws only the selected foreground execution

系统 SHALL 在父调用的 `tool_execution_started` 确认后、公开对应启动事件前，将本次委派的控制资格绑定到本项执行。仅仍可运行且未过期的项可停。可停止期间覆盖等待同批准入、私有资源准备、采样和工具读取，不能依赖可丢弃的进度。首次有效停止只请求取消所选执行。子终态已确认、确定未启动、已受理取消、期限已到或执行已被封锁时 MUST 退出可停止状态，子结算后的关闭、等待同伴和等待父交付期间不可重入。撤销停止资格不释放名额，迟到控制不能作用于同槽的下一项。交接被接纳时同步撤销前台停止资格，只有交接回执原生配对后仍可运行的项才能取得新的后台停止资格。

停止 SHALL 沿用子执行的取消与持久化边界。定向请求接纳后须立即向原目标发出取消信号。取消实际生效后不得新准入该项的采样、工具或可撤回候选。请求接纳不追溯改变此前已准入的操作。已接纳的写入等真实结果，已成立的终态不改判。已预留的请求费用额度及已确认的父准入次数不退回，不重分配同批份额。启动、结算、启停观察、清理和名额归还均保持唯一所有者。停止不产生父回合的 Interrupt 观察。

#### Scenario: Stop between two durable admissions
- **WHEN** A 的启动已通知，B 仍在等待父写入确认，用户只停止 A
- **THEN** 保留 A 的持久准入与计数，B 继续原准入流程。整批准入结束前不派发。取消已生效的 A 不打开新资源或请求模型，按原位置交付 `subagent_cancelled`，B 不获得 A 的固定份额

#### Scenario: Account for a stop before and after actual startup
- **WHEN** 取消胜出时，子首输入尚未由写入方接收，或首输入已接收并最终确认
- **THEN** 前者只按已发生事实清理，父结果无完成凭据或虚构统计，无启停观察。后者按已启动任务收尾，只形成一份取消凭据。启动观察只在首输入确认后的原触发点判定一次，已取消时不补跑启动脚本。仅在 `subagent_finished` 确认后按原授权和清理期限观察一次停止，状态为 `cancelled`

#### Scenario: Resolve a final answer or read candidate at writer admission
- **WHEN** 目标子线程已准备好终答或含读取调用的采样，停止引发的取消与写入接收竞争
- **THEN** 取消先于接收时不提交候选。接收在先则等待实际结果，已确认终答按原有终答规则结算，已确认的读取组按真实准入和取消配对并收尾。不得因接纳停止而覆盖成功或交付部分答复

#### Scenario: Keep a deadline and a requested stop distinct
- **WHEN** 单项停止与独立期限相遇，或期限已过但超时回调尚未被调度
- **THEN** 达到期限后不得再接纳新停止。先确立的独立超时在子首输入确认前按 `subagent_start_failed`、确认后按 `subagent_timeout` 处理。先确立的主动取消仍为 `subagent_cancelled`。保留任何已接纳并确认的终态。另一项的期限、已扣额度与执行资格不变

#### Scenario: Retain the owner until cleanup is certain
- **WHEN** 目标流、读任务或关闭动作被阻塞，用户又中断父回合或关停等待超时
- **THEN** 仅原持有者负责中断、排空和关闭。正常退出与定向取消相遇时每个资源仍只关闭一次。实际退出前保留必要租约和名额，不借给下一批。若发现发布、提交或清理不确定，立即封锁后续提交并中断健康同伴，按原故障规则等待收尾，禁止降为普通取消

#### Scenario: Withdraw without cutting short resource ownership
- **WHEN** 目标已确定未启动，或子终态已确认但完成凭据、停止观察或关闭尚未结束
- **THEN** 新请求立即失去资格，其他调用不得提前复用名额。只有已完成凭据、观察及关闭的项才可按原规则交付有凭据的结果。父结果确认前仍不得宣告取消

#### Scenario: Stop while opening the private resources
- **WHEN** 子日志发布或资源打开期间定向取消已生效，打开方随后返回成功、可确认的失败或无法确认的清理结果
- **THEN** 已交接的资源由子执行方唯一回收，未交接的由打开方回滚。取消生效后不再准入首输入或采样。已发布的子前缀按事实保留，发布或清理不确定时封锁整批，不能伪造普通取消

#### Scenario: Keep confirmed work and independent accounting
- **WHEN** 定向停止发生在请求已扣账后、读取组已提交后或部分读取已准入后
- **THEN** 已准入读取各按原执行规则派发一次、携带同一取消信号并等待收束，未准入读取不执行。已提交的组按子调用顺序配齐。断流预留不退，统计只含已确认采样和实际读取准入，不把取消当作预算耗尽。不得将读取内容、过程消息或未确认候选返回父调用

#### Scenario: A stop cannot change its target after handoff
- **WHEN** 用户打开前台停止确认时任务仍可停止，随后交接请求先被接纳
- **THEN** 旧确认无效，即使子身份仍相同也不能自动转成后台控制。若前台停止先取得资格，交接必须拒绝
