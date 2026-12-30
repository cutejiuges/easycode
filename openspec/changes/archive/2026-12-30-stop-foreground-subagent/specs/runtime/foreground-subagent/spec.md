## ADDED Requirements

### Requirement: A targeted stop withdraws only the selected foreground execution

系统 SHALL 在父调用的 `tool_execution_started` 确认后、公开对应启动事件前，将本次委派的控制资格绑定到本项执行。仅仍可运行且未过期的项可停。可停止期间覆盖等待同批准入、私有资源准备、采样和工具读取，不能依赖可丢弃的进度。首次有效停止只请求取消所选执行。子终态已确认、确定未启动、已受理取消、期限已到或执行已被封锁时 MUST 退出可停止状态，子结算后的关闭、等待同伴和等待父交付期间不可重入。撤销停止资格不释放名额，迟到控制不能作用于同槽的下一项。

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
