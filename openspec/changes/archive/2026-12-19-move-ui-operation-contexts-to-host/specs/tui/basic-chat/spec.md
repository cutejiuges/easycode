## ADDED Requirements

### Requirement: Interactive operations are bound to a live host

宿主 SHALL 在交互操作实际执行时检查会话寿命，为需要 Context 的操作提供独立的取消范围，保留上游值、期限和取消信号。长期 UI 状态不得保存 Context 或以后台 Context 继续操作。缺少必需上下文、执行权已撤销或宿主已停止接纳时 MUST 拒绝尚未开始的调用。已开始的调用由目标按自身提交点决定结果，撤销不代表退出。仍有效的请求按原有交互规则解除等待并保留应恢复的输入，失败使用安全英文反馈。

#### Scenario: An operation has no valid context

- **WHEN** 聊天装配缺失必需的生命周期，或提交、查询、审批、问卷、Hook 信任等操作无法取得有效上下文
- **THEN** 相应目标未被调用，未产生输入、授权、回答或读取副作用，当前请求不得永久停留在发送中

#### Scenario: A scheduled command starts after retirement

- **WHEN** 某次挂载的命令尚未执行，该会话已关闭或命令所属请求已撤销
- **THEN** 命令迟到执行时不得再发起目标调用，也不得影响新挂载，即使新挂载指向相同线程

#### Scenario: One panel yields while other work continues

- **WHEN** 用户关闭或替换仍在等待的面板查询，旧响应、快照或交付错误随后到达
- **THEN** 旧查询不得重开面板、覆盖新请求或再次恢复草稿，活动回合和其他有效查询保持独立

#### Scenario: A panel closes after acceptance but before its snapshot

- **WHEN** `/context` 或 `/cache` 已收到成功接纳，快照尚未到达，用户关闭该次查询或切换会话
- **THEN** 关闭只作用于对应查询，保留已经结算的输入事实，不误触取回、退出或下一回合的停止。该查询的迟到快照不得打开面板
- **THEN** 对应请求尚未接纳就关闭时，恢复应保留的草稿一次。更高优先级交互已经消费的键不能同时关闭它

#### Scenario: A reminder outlives the wait that produced it

- **WHEN** 提醒已生成但尚未投递，用户已有新交互、原等待结束或会话已退役
- **THEN** 尚未开始投递的旧提醒不得再调用通知目标。已交付的提醒由控制器按原等待身份复核，不因界面刷新重复投递

### Requirement: Interactive cancellation follows the authoritative admission outcome

TUI MUST 区分撤销本次交付、显式请求停止、显式取回和关闭。进入控制器的命令 SHALL 按自身提交点和确定回执结算。调用返回不得重复安装有序反馈。停止意图只作用于可证明关联的目标。过期的局部反馈不得撤销已确认的设置或恢复旧界面。

#### Scenario: Cancellation wins before admission

- **WHEN** 提交在开始执行前已撤销，或在接纳前取消并确认未接纳
- **THEN** 草稿、光标与历史浏览状态恢复一次，未增加输入记录，旧停止意图不得触及下一次提交

#### Scenario: Explicit stop races with a starting input

- **WHEN** 用户在等待接纳时显式请求停止，随后输入被确认立即启动，匹配的回合开始事件到达
- **THEN** 按已接纳输入结算一次，仅对该回合发送一次定向停止，等待真实终态，不把已接纳输入恢复成未提交草稿

#### Scenario: A queued input outlives its submission context

- **WHEN** 输入已进入队列，交付上下文结束或用户已要求停止原活动回合
- **THEN** 不产生隐式取回、重提或对后续无关回合的停止，预览、认领和返还遵循控制器的有序状态

#### Scenario: A compaction has its own stop target

- **WHEN** 手动压缩在停止意图之后才确认启动，或用户停止回合内自动压缩
- **THEN** 前者只定向取消已接纳的压缩，后者只中断所属回合，迟到失败不能撤销另一目标的等待

#### Scenario: An active turn overlaps a pending submission

- **WHEN** 活动回合期间追加输入仍在准备，用户明确停止当前工作，随后自动压缩开始或该输入获准排队
- **THEN** 可撤销尚未接纳的准备。停止只针对已显示的回合一次，自动压缩不得重复中断所属回合。排队输入按实际认领或返还结算，不转移停止意图

#### Scenario: Admission succeeds before the control stream closes

- **WHEN** 只有接纳事实已经确认，后续快照、回合开始或终态尚未到达，控制流关闭
- **THEN** 保留最后确认的事实并按原关闭规则报告未确认的结果，不推断拒绝、重复提交或保留可作用于另一请求的停止意图

#### Scenario: Resolving a blocking request races with its terminal

- **WHEN** 审批、问卷或信任回复已发送，原交互已解决或终止，同类新请求出现后旧交付错误才返回
- **THEN** 新请求的选择、反馈和可操作性保持不变，不重复回复或本地伪造已解决事实

### Requirement: Session handoff and shutdown retain ownership of interactive operations

会话切换准备、候选聊天和来源聊天 SHALL 具有可区分的有效期。宿主关闭时 MUST 先拒绝新操作并取消在途操作，允许控制流解除背压，等待已实际开始的操作结束后再释放其借用的资源。最终清理不得依赖 UI 继续接收消息，调用方超时不转移清理责任。

#### Scenario: A candidate is rejected or activated

- **WHEN** 候选准备被取消，或候选成功接管后结束本次切换操作
- **THEN** 接受候选前的取消只回收候选并保留健康来源，已经发布的创建结果仍可定位。激活后仍能在目标上查询和提交，来源迟到结果无效

#### Scenario: Source retirement fails after acceptance

- **WHEN** 交接已经接受，来源清理失败或目标在激活前结束
- **THEN** 不重新启用已经退役的来源，不向未激活候选投递聊天命令，宿主完成剩余清理并保留失败与已发布创建事实

#### Scenario: The terminal exits with work in flight

- **WHEN** 宿主不再消费控制输出，存在尚未运行的命令和已开始的操作，关闭等待达到期限
- **THEN** 未运行的命令不占用清理等待，已开始的操作收到取消，控制器可退出，唯一清理方在操作结束后完成资源释放并保留失败信息
