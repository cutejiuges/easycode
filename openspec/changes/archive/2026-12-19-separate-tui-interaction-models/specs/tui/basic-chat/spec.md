## ADDED Requirements

### Requirement: Each interaction settles against one effective focus

聊天界面 SHALL 以同一优先级决定可操作界面、渲染和按键去向。一次按键只能按进入时的有效焦点解释一次，允许该语义规定的组合动作，MUST NOT 因关闭、抢占或恢复而向下一个焦点再次派发。被覆盖界面只恢复仍然有效的本地状态，期间收到的有效控制结果不得被旧快照回滚。

#### Scenario: A blocking interaction covers a focused surface

- **WHEN** 用户在帮助、技能或转录页浏览时收到问卷、Hook 信任或审批，随后输入、粘贴、调整窗口或处理决定
- **THEN** 只有最高优先级交互接收按键，解除后可恢复仍有效的浏览身份与草稿，已失效的速查或候选不被强行重开
- **THEN** 在被覆盖期间已完成的提交或取回不会因恢复界面而重做

#### Scenario: Closing an overlay does not replay its key

- **WHEN** 一个 Esc 已用于退出拒绝反馈编辑、关闭帮助、收起补全或从详情返回
- **THEN** 同一个按键不得继续关闭下一层、取回输入、停止回合或退出终端，后续按键按新焦点重新判定

#### Scenario: Different local modes own their exit key

- **WHEN** 用户在问卷编辑、审批反馈、Hook 信任决定或从插件进入的 Hook 浏览页按 Esc
- **THEN** 仅按当前模式执行退回、拒绝或返回原页等已有动作。浏览返回仍保留有效的插件选择，局部退出不触发下一层的取消或决定

#### Scenario: The first edit follows a quick reference

- **WHEN** 编辑器的速查可见时收到第一个普通编辑键，或用户在空闲的完整帮助中按 Ctrl+C
- **THEN** 前者收起速查并且只执行一次编辑，后者仅关闭帮助，均不发出停止或退出请求

#### Scenario: One stop is issued across a focus transition

- **WHEN** 用户在允许关闭并停止活动工作的界面按 Ctrl+C，焦点随即变化，停止尚未结算
- **THEN** 只对规定的回合或独立手动压缩发送一次停止，重复按键不产生第二次决定或意外退出

#### Scenario: A draft competes with completion and a local command

- **WHEN** 含补全的草稿发生提交、局部命令分派或恢复，期间到达较早的文件候选或控制反馈
- **THEN** 每次操作只按其实际结果更新一次正文、光标、历史、选择及原始发送意图，过期候选不能覆盖新编辑或成为一次提交

#### Scenario: A task panel spans confirmed changes

- **WHEN** 用户从候选进入任务面板，期间任务更新、队列返还或主线提交，随后关闭面板
- **THEN** 在当前布局恢复仍属该次打开的原稿、字素光标与有效阅读锚点。保留最新有效历史、任务事实、返还输入与新内容标记，不因草稿修订值重复接受旧检索结果

### Requirement: Ordered control projection preserves independent interactions

同一会话的命令回执、输入状态、事件与关闭信号 SHALL 按交付顺序各处理一次。与当前操作匹配的更新可以影响多个关联界面，MUST NOT 清除无关交互、重复发送操作或跳过后续反馈。本地导航、渲染和尺寸变化不得借由刷新其他界面产生额外业务调用。

#### Scenario: Turn settlement occurs behind a panel

- **WHEN** 阻塞交互、输入队列和只读面板同时存在，收到匹配的已解决、提交或终态事实
- **THEN** 各界面只结算对应事实，保留仍有效的草稿、面板与队列状态，后续回合可继续接收控制反馈

#### Scenario: A rejected projection cannot clear a later interaction

- **WHEN** 收到其他会话的事件、与已知活动身份冲突的终态或失效请求的局部回复，随后收到本次操作的有效控制项
- **THEN** 前者不得重置当前等待、审批、计划或提示，后者仍按序处理一次。合法的启动前失败即使没有活动回合也能结束对应的等待

#### Scenario: Output delivery ends with work still visible

- **WHEN** 最后一项已确认结果到达，控制流关闭且尚有未确认的等待
- **THEN** 已确认事实保留，未确认操作按各自关闭语义收口，既不再次订阅已关闭的流，也不通过自动重提猜测结果

#### Scenario: A local refresh has no unrelated side effects

- **WHEN** 用户浏览帮助、调整窗口或重复渲染时恰有可补读正文、文件候选或待处理通知
- **THEN** 这些本地操作不会触发正文补读、索引查询、提交、授权或重复交接，已在途结果与用户交互对提醒的既有作用仍然有效

#### Scenario: A file target is revealed by resize

- **WHEN** 尺寸变化使已有文件补全目标可以展示，或在已有查询尚未返回时再次缩放
- **THEN** 仅重算布局、选择和可见性，不发出新检索或增设等待者。下次允许检索时按当前目标判断是否需要请求，旧行不得因重新可见而生效

#### Scenario: A session switch supersedes local state

- **WHEN** 切换被拒绝，或切换完成后来源界面的延迟消息到达
- **THEN** 前者按原有规则恢复来源输入和有效交互，后者只展示目标自身初始化结果与明确指定的交接草稿，不继承来源的面板、候选或待回复决定

#### Scenario: A resize arrives after acceptance and before activation

- **WHEN** 宿主已接受候选，目标尚未激活，期间发生缩放并到达来源的嵌套批次
- **THEN** 只保存最新窗口尺寸，不再由来源发起查询或提交。目标激活后按最新尺寸展示，初始订阅与必要读取各按原有规则启动一次
