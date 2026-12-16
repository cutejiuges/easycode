## ADDED Requirements

### Requirement: Async hook data does not consume or bypass an input claim

真实用户输入 SHALL 先按原 FIFO 和 strict-next 屏障领取，在对应 UserPromptSubmit 的同一 claim 结算后才可选择本采样点的异步上下文。初始输入全部被拒绝或未能接纳时不得消费待交付反馈。工具输出提交后即使没有 steering 也可交付合格异步内容，但不得跨越 strict-next 把后续项带入当前回合。无 calls 的受限异步续轮不领取真实输入，不消耗 Stop 次数，不主动启动新回合。

异步上下文 MUST 使用独立身份和容量，不属于 UserInput、输入附件、队列、claim 或可取回托盘，不生成 InputID 和输入回执，不触发新的 UserPromptSubmit。真实输入及其已获准的同步附件保留原有审批、身份、顺序及完整编码预检。额外异步内容超限时优先保留真实输入，按 extension/async-hooks 省略放不下的完整项，不截断、退回或拆分本可合法接纳的真实输入。Stop 已冻结反馈及其真实纠正仍只走原交付批次，不插入或借用异步内容。只有同批实际提交才能确认已交付；不确定写入保留已有 poison 及唯一结算语义。

#### Scenario: Leave pending context for a genuine input
- **WHEN** 同一激活实例中已有待交付结果，首个初始 claim 全部被同步检查拒绝，下一次真实输入通过
- **THEN** 第一次不消费反馈，第二次只将合格内容放到该真实输入之前。没有为反馈派发输入门禁、创建额外输入或扩大用户队列占用

#### Scenario: Preserve FIFO and mandatory feedback
- **WHEN** 队首是 strict-next，其后还有自动输入，当前 Stop 反馈已确定且有异步结果就绪
- **THEN** 当前只履行已接纳的 Stop 交付。异步内容和后续自动输入均不越过屏障，strict-next 按原顺序独立启动

#### Scenario: Keep a legal user claim when extra context overflows
- **WHEN** 工具批次已完整交付，真实追加及其冻结附件可通过预检，附加异步结果后超过实际请求上限
- **THEN** 只有无法容纳的额外内容被省略，真实输入保留原身份和唯一提交结果，不因额外内容触发第二次领取、读取附件或摘要
