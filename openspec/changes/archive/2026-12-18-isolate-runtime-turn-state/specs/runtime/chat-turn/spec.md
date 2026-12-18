## ADDED Requirements

### Requirement: Each admitted turn retires its own state before the next operation

同一会话中，每个已开始的回合 SHALL 使用本次启动时捕获的模型设置、工作模式和输入归属。回合内的续轮沿用本轮计量、额度、调用身份与已提交附件。下一回合 MUST 从新的采样位置和本轮额度开始，不得继承上一轮的临时展示、能力票据或已经结算的输入。尚未领取的排队输入、仍有资格交付的异步反馈、已提交的原生历史、线程用量、有效的会话授权与观察仍按各自契约存续。

#### Scenario: Keep control with the running session

- **WHEN** 同一 Runtime 已有运行中的控制循环，另一个循环尝试启动，或启动前恢复尚未完成便尝试接管
- **THEN** 争用失败的实例不能宣告就绪或接受命令，等待其启动或结束的宿主能得到失败结果。它不得打开流、写日志、刷新会话快照、消费 Hook、撤销授权或关闭原实例的通道
- **THEN** 正常控制循环即使暂时空闲也持有控制权。只有它可以启动下一操作并负责最终清理，自动压缩沿用本次回合的执行权

#### Scenario: Run a second turn after a recoverable failure

- **WHEN** 第一轮已经提交工具结果，后续采样确定失败，写入与会话仍健康，第二轮使用相同的 Provider 调用 ID
- **THEN** 第一轮流清理、输入结算、失败终态和操作退出后才启动第二轮。第二轮从样本 0 开始，允许复用该 ID，工具额度、显式技能、临时推理和本轮用量均独立
- **THEN** 第一轮已安装的历史、仍有效的完整读取证据及已提交的线程用量继续可见。迟到的第一轮中断不得取消第二轮

#### Scenario: Change effort while a turn is continuing

- **WHEN** 工具、Stop 或异步续轮期间用户切换努力程度，并提交后续输入
- **THEN** 当前回合的请求、输入预检和操作快照仍使用原选择。查询可以同时表明当前值与后续选择。下一独立操作在实际接纳时捕获新选择
- **THEN** 排队输入按原有领取规则交付。提交调用方在接纳后取消不撤回输入，严格下一轮输入不会被本轮领取

#### Scenario: Keep the original request through a partial claim rejection

- **WHEN** 承载回合的首条自动输入被提示检查拒绝，同批后续输入通过，随后发生定向停止
- **THEN** 被拒输入只返还一次，通过项只按实际提交结果结算。回合事件仍关联起始请求，停止只影响匹配回合，已领取的项不得同时作为排队输入返还
- **THEN** 结算的条数与字节只释放一次。起始请求在 worker 结束前仍阻止重复提交，迟到回复不结算后续领取

#### Scenario: Wait for cleanup before handing off the conversation

- **WHEN** 用户已经收到终态，但本轮仍在结束提交后派发或清理，排队输入和关闭信号同时存在
- **THEN** 不因终态或事件通道关闭就提前启动下一操作。排空请求等待已接纳的输入，立即关闭或已观察到宿主运行取消时不再启动新回合
- **THEN** 已被接纳的写入仍须等待真实结果，无法确认时按既有规则停止后续提交。挂起的等待和未领取项按原规则结清，控制权保留至实际清理完成

### Requirement: Sample settlement and host termination follow confirmed facts

每个有效的待提交普通样本 SHALL 有且仅有一次最终安装或丢弃，联合异步候选与其来源共享该责任。提交结果、展示解析及宿主回合终态 MUST 分别依据已确认的事实决定。已发布开始事件的回合在宿主可消费时必须交付一个终态。展示或观察失败不得补写矛盾终态、重复发布或重复执行已提交动作。

#### Scenario: Resolve a combined continuation once

- **WHEN** 无调用样本先尝试附加异步上下文，部分候选因预算被舍弃
- **THEN** 试选不提前丢弃基础样本。成功合并后只安装联合结果一次，原生计量和展示各结算一次。没有可合并项时基础样本仍能按原 Stop 或完成路径提交
- **THEN** 若整批接纳前取消，未提交候选只丢弃一次。接纳后等待确定结果，已提交样本不因取消重试或再丢弃

#### Scenario: Preserve a durable sample when installation or projection fails

- **WHEN** 普通或联合样本的写入已确认，随后在正常展示提交之前安装或必要投影失败
- **THEN** 若有已确认的样本序号与绑定，失败通知使用 `durable`。持久性不确定时用 `uncertain`，不得伪造位置。已正常解析的样本不得再次解析
- **THEN** 停止后续采样和工具执行，不改写提交事实。恢复沿用可验证的日志前缀

#### Scenario: Do not publish partial success when a required projection fails

- **WHEN** 直接完成或 Stop 放行的终结批次已同步，样本也已安装，但对应的必要历史投影未成功
- **THEN** 线程用量和最近样本保留一次已安装的结果，最近成功回合合计保持原值。宿主不收到本次成功合计，不重复提交样本，不补写相反终态
- **THEN** 工具执行或后续检查的失败不能把已经成功结算的模型请求重新报告为流失败

#### Scenario: Stop decision persists but host projection fails

- **WHEN** Stop 决定已经同步，发布该决定所需的投影失败，宿主尚未收到回合终态
- **THEN** 宿主只收到一个关联原回合的失败终态，已发布提交的样本不再附带失败解析。不得追加第二次决定或替代终态，也不得开始新的采样、Hook 或排队回合
- **THEN** 重开以已保存的决定为准。终结决定不再补写回合终态，已承诺的待交付反馈仍只按恢复规则结算

#### Scenario: Return a recovery error independently of a settled Stop outcome

- **WHEN** 本地恢复完成未决定 Stop 的决定写入或已承诺反馈的交付写入，随后必要投影失败
- **THEN** 接管返回实际错误，不启动聊天或发送回合终态。再次打开按日志继续，已终结的决定不再写入，已交付反馈只允许补尚缺的中断终态
- **THEN** 相同中断或结果未知的业务结论在写入和投影成功时可以正常完成恢复，不重跑脚本、不启动采样、不把业务结论当作设施错误

#### Scenario: Cleanup fails after the terminal has been delivered

- **WHEN** 完成或失败终态已经交付，随后派发产生错误或操作仍需清理
- **THEN** 保留原终态与原有错误优先级。不得由可跳过的观察、清理结果或后续错误触发第二个回合终态、相反日志或重复请求
- **THEN** 依赖提交的派发失败导致会话无法继续时，停止后续输入执行并完成清理。只有操作已退出且会话仍健康时才允许下一回合
