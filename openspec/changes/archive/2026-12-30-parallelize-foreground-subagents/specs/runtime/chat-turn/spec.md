## MODIFIED Requirements

### Requirement: The parent owns foreground delegation and input settlement

父回合 SHALL 保留输入、取消、事件归属及最终结果提交权。前台等待期间只接受带父线程、回合、调用、子线程与单调序号的进程内 `subagent_progress`。受限载荷只含角色、阶段、按四项读取能力分类的已准入计数、已提交采样的归一化用量与已耗毫秒。进度 SHALL 按调用和子身份独立合并。每项各自限频，保留最新可用快照并公平尝试交付。仅在后一项具有已确认完成凭据、子资源已关闭且等待前项时可报告 awaiting_delivery 阶段，按真实凭据序号提供原有统计，禁止提前公布结果内容或成败。等待快照首次交接前保留为可选发送项。即使已进入控制循环出口，后续转发仍可能丢弃。有效等待期间须在原限频窗口重试同一快照，禁止新造序号、重算耗时、延迟可靠结果或等待消费确认。进度不充当持久完成。子流、用量更新、输入、原生提交、工具和回合事件均不得直接进入父事件流或覆盖父统计。子操作不得直接提交父输出。父普通续轮须等整个工具组配对后才能领取新输入。

#### Scenario: Queue input during exploration
- **WHEN** 子正在读取时用户输入新要求或请求取回
- **THEN** 只影响父队列，子任务保持原文。正常完成后父在现有安全点处理尚未取回的输入

#### Scenario: Interrupt during a mixed group
- **WHEN** 前序读取已确认，Agent 正在执行，后续工具尚未启动时用户中断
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
