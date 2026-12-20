## ADDED Requirements

### Requirement: Manual compaction fallback checks distinguish progress from timeout

手动压缩握手回退的 App 集成验证 SHALL 在同一恢复会话依次验证拒绝与放行。准备和每次操作各使用一次独立的有界等待，操作覆盖接纳直至确认空闲。前段成功退出不得缩短后段的等待或取消仍需使用的会话。收到事件、查询或握手回退 MUST NOT 刷新期限。仍须服从测试父取消和进程上限。不得以重试、迟到成功、放宽生产超时或削弱断言消除失败。

#### Scenario: Keep a denied operation independent of a later fallback
- **WHEN** 完成种子回合及恢复，第一次手动压缩被前置检查阻止，第二次获准后在生成请求写出前收到握手不支持响应
- **THEN** 每次接纳分别关联唯一请求、压缩身份和终态。第一次得到持久化的 `hook_denied`，相对种子不增加任何模型请求。确认该操作已空闲后才发起第二次
- **THEN** 第二次仅依次发生一次 426 握手和一次完整 HTTP/SSE 摘要。摘要携带原历史、用户指令与获准的重点，不引用前一响应。两次合计两次前置检查和一次安装后检查。安装后检查失败不撤销成功终态
- **THEN** 额外、乱序、无法读取或不合要求的请求均导致失败，包括额外普通请求和收尾期间才观察到的请求

#### Scenario: Bound setup without shortening a later decision
- **WHEN** 种子回合、关闭及恢复或首次拒绝在各自期限内完成，但累计耗时已接近原共享上限
- **THEN** 后续阶段获得独立预算。分别保留各段、退出和整体耗时，能与原共享期限对照。准备失败或命令未接纳不得算作预期业务拒绝

#### Scenario: Correlate each terminal and its subsequent idle observation
- **WHEN** 等待压缩终态或终态后查询控制状态
- **THEN** 只有成功接纳的查询及对应快照能证明空闲。通道提前关闭、拒绝查询、错配或重复终态、错误关联及超时均失败。无关通知不能证明进展，等待空闲不得吞掉额外终态

#### Scenario: Explain and release a stalled operation
- **WHEN** 准备、交付后等待命令结果、等待事件或确认空闲超时，或父上下文取消
- **THEN** 停止继续提交和阻塞投递，保留唯一资源持有者的最终回收和关闭检查。即使退出较晚或清理也失败，仍能识别原始失败阶段和独立的清理结果
- **THEN** 可区分操作次序、提交与接纳、最后相关事件或尚无事件、终态与空闲、耗时及受控请求计数。不得输出正文、历史、凭据、目录、原始事件或未脱敏错误

#### Scenario: Keep a failed integration run visible
- **WHEN** 普通阶段失败，随后定向诊断、交接对照或另一次运行通过
- **THEN** 按源码、平台、参数和实际执行范围分别报告，原失败及未运行的 race 保持可见。期限干扰对照与真正停滞的反例分别记录，不凭一次成功或并发变慢认定历史根因
