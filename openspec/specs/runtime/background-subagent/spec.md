# runtime/background-subagent Specification

## Purpose

规定用户将一项正在运行的只读委派转入后台时，交互宿主如何维持执行、结算及清理责任，并在不唤醒空闲会话的前提下将唯一结论交给实际发起委派的父线程。

## Requirements

### Requirement: A user can hand off one running read-only delegation

普通交互父会话 SHALL 只允许用户主动交接当前完整工具组中唯一的 Explore 或 Review。该项必须已获父持久准入、已确认子首输入、具备有效的交互观察且仍可运行。自子首输入确认起满两秒且仍在原绝对期限内才可提供操作。直至当前活动项结算且其待送达结论进入历史前，本线程不得再次把子代理转入后台。后台运行与前台使用同一子线程、任务、权限、连接、读取证据、原生历史和期限，只有一次启动、一次真实收尾和至多一份子凭据。交接不确认调查成功。

#### Scenario: Return to the parent while the child is silent
- **WHEN** 子首输入已确认满两秒，模型仍未发回正文，用户提交有效交接
- **THEN** 无需等到下一块输出。原调用只提交交接回执，整组原生配对完成后父模型可以继续采样和回复，允许开始下一回合，子请求仍由原执行者推进

#### Scenario: Exclude ambiguous or ineligible targets
- **WHEN** 仅有父启动、子首输入仍在同步、工具组还含另一项、前台双项已有一项结束、处于无头入口或先前结论仍待交付
- **THEN** 不提供交接。即使调用方重放先前的合法目标也不得切换，已接纳的其他工作不变

#### Scenario: Preserve the original accounting
- **WHEN** 用户交接后父回合结束，子模型随后发生一次新的采样和一次用量补差
- **THEN** 沿用原剩余期限、原回合和子项的余额及实际预留。新回合不承担旧开销，不多记启动、工具调用或观察，不刷新已耗额度

### Requirement: One decision separates foreground delivery from background ownership

系统 MUST 串行裁决交接、定向停止、来源中断、期限与子终态撤销。子终态写入已接收时须等真实结果，终态同步核验并撤销控制后不再接受交接或停止。交接先被接纳时固定回执分支。父回执同步前前台负责等待清理，成功后立即由父会话负责，即使父侧投影尚未完成。原执行者始终独占资源关闭。原生配对同步和安装都完成后才能继续普通执行或停止后台项。任一确认丢失时保留真实前缀，禁止改投另一条路径。

#### Scenario: Race a handoff with a stop and a final commit
- **WHEN** 前台停止先取得取消资格或子终态已确认后到达交接请求
- **THEN** 拒绝交接，等真实结局并只交付一次前台结果。已被写入方接纳的子终答不因迟到控制改判

#### Scenario: Resolve an accepted child write without reselecting the delivery path
- **WHEN** 子终答写入已被接收但仍未确认，交接先取得资格。父随后同时看到确定的子成功和交接信号
- **THEN** 交接与真实终答都保留。原位置只交付回执，结算时保留子成功。若子终态已确认并撤权在先，则只交付前台结果。信号读取次序不能改变已经作出的决定

#### Scenario: Finish between the receipt and native pairing
- **WHEN** 交接先被接纳，回执同步或原生配对期间子任务结束
- **THEN** 保留完成值，先确认回执及其原生配对，才允许独立结算和后台完成通知。不能把回执替换成刚取得的结论

#### Scenario: Keep one cleanup owner when receipt installation fails
- **WHEN** 父回执已同步，预算或转录安装失败，或原生配对已同步但安装失败
- **THEN** 会话仍要中断子连接并等全部关闭。禁止父继续、重新派发、补写前台结果或在线宣告后台结算。下一次恢复检查真实前缀，已成功写入的部分不重复提交

#### Scenario: Lose confirmation while the parent is active
- **WHEN** 子持久写入失去确认且关闭阻塞，父正在采样或准备进入后续执行
- **THEN** 即使控制输出拥塞，关闭返回前也已直接中断父并封锁新派发和新提交。封锁先于写入接收则不再写入，接收在先则等确定结果。禁止改判为普通取消、转入队列的下一轮或另写一份结果

### Requirement: The session settles work once without waiting for a new prompt

后台执行 SHALL 保留原名额直到真实清理完成。后台完成须独立唤醒宿主。父写入方只在合法边界同步并安装一份结论。空闲时不得等待输入或触发新回合、Hook 续轮或模型调用。前台和空闲收取不能竞争写入。确认后释放运行限制，仅保留一份有界待交付结论。单项停止、来源回合中断、子期限和宿主关闭都保留已确认终态与单一清理责任。

#### Scenario: Settle during another operation
- **WHEN** 子结果就绪时原线程正处理下一轮的输入、压缩、问卷或检查
- **THEN** 等到首个合法结算边界，不能拆开原有连续事实。父操作转为空闲时无需新的输出或用户动作，结论安装一次

#### Scenario: Keep later cancellation local
- **WHEN** A 回合交接后正常结束，用户中断正在等待这项调查的 B 回合
- **THEN** 只取消 B 的工作。A 仍可由原用户从详情单独停止。若 A 仍为活动回合且接纳整轮中断，则向属于 A 的执行传播

#### Scenario: Settle a completion observed by a retiring worker
- **WHEN** 活动回合收到完成唤醒但仍在受保护的批次中，随后回合或手动压缩结束，没有新输入
- **THEN** 转为空闲后仍可取得原完成值，确认并安装一次独立结算。没有竞争写入、轮询、模型调用或重复通知

#### Scenario: Shut down through a blocked transport
- **WHEN** 宿主退出，子流、观察或关闭动作未能在第一次等待内结束
- **THEN** 主动中断并允许升级和再次等待。保留回收责任、名额、父写权限及所需租约至实际结束。只关闭一次。仅在已配对且可安全写入时结算，余下缺口留给离线恢复

### Requirement: A settled outcome enters only an already authorized sample

已结算的成功、失败、取消、超时或确认缺证的结果 SHALL 由原父线程在下一次可容纳它的正常采样前交付。只允许真实首输入已提交或正常工具组已配对且已处理适用追加输入的普通模式采样。不得中断流、启动额外请求、代替用户输入或接管 Stop、Hook 专用续轮、纠错、Plan、压缩、探测及子采样。交付以独立原生增量确认，单项在本线程至多消费一次，后续请求继续按已有历史使用。仅确认落盘不等于远端收到。报告自带来源关联号、原角色与原短描述，压缩移除原调用后仍可辨识。确认交付前不能用相似正文、通知已读或新回合替代待交付项。

#### Scenario: Complete after the current request was frozen
- **WHEN** 本次采样已经选定输入，此后后台任务成功，父按原流程完成回答
- **THEN** 当前请求和回答不变。空闲时可读结论，下一次合法采样使用已保存的那份数据。没有额外回合、输入身份、工具输出或自动采样

#### Scenario: Defer a result that does not fit
- **WHEN** 基础请求可发送，增加结论后明确超过输入窗口或编码容量
- **THEN** 保留原文、标明待交付原因，按基础请求继续。禁止静默丢弃、二次截短、挤掉用户输入或自行启动压缩。后续请求能容纳时交付一次。持续超限期间允许正常前台工作，不允许覆盖该待交付项或新交接。基础请求自身失败时按真实错误处理。

#### Scenario: Preserve delivery across cancellation
- **WHEN** 准备完毕后取消先于写入接收，或写入已接收并确认后在发送前中断
- **THEN** 前者保留待交付义务，后者保留已交付历史。恢复时依据真实记录区分二者，均禁止主动重发旧请求

#### Scenario: Preserve two equal reports as distinct work
- **WHEN** 两个回合先后交接同名调查，第二次发生在第一份报告已加入历史后。两项的短描述、结果和服务端调用号均相同
- **THEN** 按各自来源线程与交接序号区分，分别形成一份独立结算、一份报告和一个本次挂载的提示。禁止按消息内容消重
