## MODIFIED Requirements

### Requirement: The parent owns foreground delegation and input settlement

父回合 SHALL 保留输入、取消、事件归属及最终结果提交权。前台等待期间的子进度只接受带父线程、回合、调用、子线程与单调序号的进程内 `subagent_progress`。受限载荷只含角色、阶段、按四项读取能力分类的已准入计数、已提交采样的归一化用量与已耗毫秒。进度 SHALL 按调用和子身份独立合并。每项各自限频，保留最新可用快照并公平尝试交付。仅在后一项具有已确认完成凭据、子资源已关闭且等待前项时可报告 awaiting_delivery 阶段，按真实凭据序号提供原有统计，禁止提前公布结果内容或成败。等待快照首次交接前保留为可选发送项。即使已进入控制循环出口，后续转发仍可能丢弃。有效等待期间须在原限频窗口重试同一快照，禁止新造序号、重算耗时、延迟可靠结果或等待消费确认。进度不充当持久完成。子流、用量更新、输入、原生提交、工具和回合事件均不得直接进入父事件流或覆盖父统计。子操作不得直接提交父输出。父普通续轮须等整个工具组配对后才能领取新输入。

单项停止 SHALL 由父交互控制入口核对并仅传给匹配子操作。该决定不改变父取消状态、输入队列或同伴进度，不撤销同轮后台 Hook，不为停止动作单独创建模型输入、工具输出或提交。未交接时只有目标在原调用位置的实际结论参与父结果、预算和原生配对。用户交接后原位置只接受一次回执，实际结论按 runtime/background-subagent 独立结算和交付。健康父回合按原屏障推进。父中断、额度耗尽、持久化或清理故障的原规则仍然生效。

#### Scenario: Queue input during exploration
- **WHEN** 子正在读取时用户输入新要求或请求取回
- **THEN** 只影响父队列，子任务保持原文。正常完成后父在现有安全点处理尚未取回的输入

#### Scenario: Interrupt during a mixed group
- **WHEN** 前序读取已确认，Agent 正在执行，后续工具尚未启动时用户中断父回合
- **THEN** 前序保留，停止新准入并传播取消。父仍可写且清理成功时按实际已确认结论和取消规则配对各位置。父回合不再请求模型

#### Scenario: Ignore obsolete progress
- **WHEN** 切换用户会话、父工具结果确认或等待条件解除后收到旧进度
- **THEN** 不得改写新会话、刷新已冻结结果或重启已结束的等待

#### Scenario: Do not depend on progress delivery
- **WHEN** 连续更新间隔小于 100 ms，或进度接收端一直无法读取
- **THEN** 同一调用最多每 100 ms 推送一次进度，允许丢弃全部中间快照。父工具结果与正常终态仍按原可靠路径交付，清理不等待进度消费者

#### Scenario: Separate child failure from cancellation
- **WHEN** 子独立超时，或子结果冻结后父被中断且同组还有后项
- **THEN** 前者不取消健康父回合。后者保留实际结果，未启动的后项按原顺序补取消，不再执行或请求模型

#### Scenario: Keep the other update pending
- **WHEN** 两个调用在同一限频窗口交替上报，随后前项父结果先确认
- **THEN** 前项待发进度清除，另一项正常运行快照仍按本项时限尝试发布。依赖前项的等待重试停止。相同角色或序号互不覆盖。父取消、封锁或回合结束清除所有待发快照

#### Scenario: Separate reporting from settlement
- **WHEN** 后项进入 awaiting_delivery，或者宿主未能读取该进度
- **THEN** 两种情形都只有父结果确认后才能发布该项可靠终态。headless 不输出私有快照，公开 JSONL、父用量及退出约定保持不变

#### Scenario: Recover a waiting snapshot after transient pressure
- **WHEN** 后项私有关闭完成后不再产生进度，首次交接没有接收者，随后出口占用或宿主转发丢弃，前项一直未结束
- **THEN** 可发送时仍能将等待快照交给控制循环。控制循环在后续可用窗口继续尝试相同序号和内容，每项最多每 100 ms 一次。持续拥塞允许丢失全部进度，无排队累积或额外确认

#### Scenario: Stop pending retries at the boundary
- **WHEN** 首跳仍未交接时前项已就绪，或重试期间前项终态、父取消或故障封锁已到达
- **THEN** 撤销相应等待发送或重试，不制造终态、不延误结果收集。下一批同角色、同序号不能复用上一批快照

#### Scenario: Continue a healthy mixed group after stopping one child
- **WHEN** 同一采样依次要求 Read、A、B、Grep，两项前台委派已启动。用户只停止 A，B 正常完成，父回合仍有预算
- **THEN** 保留 Read，A 与 B 各按原位置提交一次真实结论。待两项清理及结算完成后才执行 Grep。Messages 和 Responses 各自只提交一批按原调用身份配对的原生输出，父可按原规则继续采样。若后项需要审批，仍须独立通过

#### Scenario: Stop the later child without advancing the queue
- **WHEN** B 在 A 之前因用户单项停止而取得取消凭据，A 仍在运行，此时父有排队输入
- **THEN** B 可按既有规则显示等待交付，不提前展示取消结论、正文或统计之外的内容。不得越过 A 写父结果、停止 A 的进度、提前交付或退回输入。若 B 在首输入前取消而无凭据，不得生成等待快照。配对前仍可按原规则取回排队内容

#### Scenario: Preserve a completed peer and obey a later parent interrupt
- **WHEN** B 已确认成功并结束清理，用户要求停止 A 后又中断父回合，A 尚未交付
- **THEN** 在持久化和清理可确认时按序保留 A 的真实结论与 B 的成功，剩余未执行位置按父取消处理。只完成必需的配对和收尾，不再采样或另发停止结果

#### Scenario: Restore the actual prefix after a targeted stop
- **WHEN** 进程在单项停止回执后、父结果提交前退出，或在父已提交取消和同伴成功后恢复
- **THEN** 停止请求和进度都不能证明结局。按既有恢复规则核验所有缺口，有据时仅补缺失的冻结结果，确认缺证时为 `outcome_uncertain`，核验冲突或受阻时不修改父日志。已有结果不重复提交，不恢复控制资格，不重启任务或补发观察。对中断时尚未配齐的工具组，按恢复规则补齐后以失败收尾，不自动接续该回合的采样

#### Scenario: Stop the sole child or stop both independently
- **WHEN** 用户停止唯一的前台活动委派，或对同批两项先后发出各自的有效请求。各目标均在终答前被取消，父仍健康且预算充足
- **THEN** 每项仍按原位置交付一份 `subagent_cancelled`。全部子操作退出后允许执行原后缀，配对后允许父继续。不得通过统计剩余活动项推断父中断、清空队列或触发 Interrupt

#### Scenario: Keep queued progress independent of the stop acknowledgement
- **WHEN** A 已请求停止，窗口中还有 A 的普通统计和 B 的等待交付快照，父结果尚未到达
- **THEN** 回执不清空整组进度，不结束等待重试。迟到的统计只能更新对应计数，不得覆盖请求状态或恢复控制资格。仅按原父结果、整轮中断、故障或等待条件解除规则撤下相应进度

## ADDED Requirements

### Requirement: A handoff permits normal work before the child finishes

父回合 SHALL 在已交接调用的原生输出确认后按既有规则领取尚未取回的输入和继续普通采样。交接不提前领取输入、不放宽工具组屏障、不替代中断和失败，也不触发新采样。原调用只发布一次 `backgrounded/subagent_backgrounded` 终态，不能携带子统计或结论。其后实时活动通过宿主观察归属到原调用，不借用新回合的工具事件。

在真实输入与适用的检查、压缩、异步上下文处理完毕后，符合 runtime/background-subagent 的普通采样 SHALL 在冻结请求和采样观察前选取已就绪的结论一次。在同一有效目录、推理参数和窗口上先验证基础请求，再预检含该项的完整候选。预检不开始网络、占用采样计数或触发模型请求观察。仅新增内容引起的明确容量不足可保留待交付项并用原计划继续。其他错误不能静默忽略。确认提交后才更新实际计划、缓存身份和历史。仅按实际采用的计划进入一次模型请求观察。动态工具失效引起的重新规划、连接回退或网络失败不得再次交付。

#### Scenario: Accept queued input without waiting for a private stream
- **WHEN** 用户已经排入一条追加输入，交接已接纳但输出配对还在同步
- **THEN** 同步前仍可按原规则取回。完成后只给父线程正常处理一次。子任务内容和配置不变，父的后续请求无需等待子流

#### Scenario: Preserve an already prepared input and its obligations
- **WHEN** 本次已交付适用的 SessionStart、异步 Hook 反馈和首条输入，后台结论也已就绪
- **THEN** 不重跑检查或输入提交。在原有完整批次之后独立追加可容纳的结论，采样只记一次。Stop、异步续轮次数、原用户召回、父使用量及缺失指标按原契约处理

#### Scenario: Distinguish the immediate predecessor from prior continuations
- **WHEN** 结论在文件纠错、带真实纠正的 Stop 续轮或无调用的异步专用续轮前已就绪，之后该续轮返回了正常工具调用
- **THEN** 专用续轮保留待交付项。正常工具已配对且有剩余采样额度时，下一次普通请求重新判断资格。先前的纠错或续轮计数不能永久阻止本轮交付

#### Scenario: Keep a report after an interrupted request
- **WHEN** 报告已经加入原生历史，实际请求尚未发出即取消、服务中途断流或请求未形成完整样本
- **THEN** 父按已有失败规则收尾，不捏造成功样本。后续请求从实际已提交窗口继续，恢复不再插入一份相同的报告，不自动发起新请求
