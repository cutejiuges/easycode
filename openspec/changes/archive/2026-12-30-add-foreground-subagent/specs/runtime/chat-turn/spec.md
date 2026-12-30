## ADDED Requirements

### Requirement: The parent owns foreground delegation and input settlement

父回合 SHALL 保留输入、取消、事件归属及最终结果提交权。前台等待期间只接受带父线程、回合、调用、子线程与单调序号的进程内 `subagent_progress`。受限载荷只含角色、阶段、按四项读取能力分类的已准入计数、已提交采样的归一化用量与已耗毫秒。进度可合并且不能充当持久完成。子流、用量更新、输入、原生提交、工具和回合事件均不得直接进入父事件流或覆盖父统计。子操作不得直接提交父输出。父普通续轮须等整个工具组配对后才能领取新输入。

#### Scenario: Queue input during exploration
- **WHEN** 子正在读取时用户输入新要求或请求取回
- **THEN** 只影响父队列，子任务保持原文。正常完成后父在现有安全点处理尚未取回的输入

#### Scenario: Interrupt during a mixed group
- **WHEN** 前序读取已确认，Agent 正在执行，后续工具尚未启动时用户中断
- **THEN** 前序保留，停止新准入并传播取消，按实际已确认结论和取消规则配对各位置。父回合不再请求模型

#### Scenario: Ignore obsolete progress
- **WHEN** 切换用户会话、父工具结果确认或子操作已结束后收到旧进度
- **THEN** 不得改写新会话、刷新已冻结结果或重启已结束的等待

#### Scenario: Do not depend on progress delivery
- **WHEN** 连续更新间隔小于 100 ms，或进度接收端一直无法读取
- **THEN** 同一调用最多每 100 ms 推送一次进度，允许丢弃全部中间快照。父工具结果与正常终态仍按原可靠路径交付，清理不等待进度消费者

#### Scenario: Separate child failure from cancellation
- **WHEN** 子独立超时，或子结果冻结后父被中断且同组还有后项
- **THEN** 前者不取消健康父回合。后者保留实际结果，未启动的后项按原顺序补取消，不再执行或请求模型
