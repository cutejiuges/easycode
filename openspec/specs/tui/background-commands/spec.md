# tui/background-commands Specification

## Purpose

定义交互聊天中由用户主动把已批准的 Shell 命令转入后台、阅读运行状态和输出、明确停止所选命令及查看最终结论的操作，保护编辑内容、当前焦点和原调用的身份。

## Requirements

### Requirement: Only a visible eligible command can leave the foreground

交互聊天 SHALL 在当前已显示帧的 Shell 行旁提供 `Ctrl+B  Run in background`。仅受限 Shell 就绪满 2 秒且仍在原时限内、普通聊天焦点、空草稿、无候选、无速查且有唯一可转命令时可见且可操作。提示以就绪后的单调时间为准，不能从审批、第一块输出或重新聚焦时开始计算。仅普通 Ctrl+B 提交本次目标。不能通过输出文本、补全、粘贴、按键重复或过期画面触发。交接进行中撤销提示，命令仍占原行。

#### Scenario: Avoid showing controls for a short or expired command
- **WHEN** 审批已通过数秒但 Shell 刚就绪，或在就绪后 2 秒内退出，或显示时原时限已到
- **THEN** 不出现可执行提示。无输出且仍合格的命令满 2 秒即可提示，失焦后恢复须复核原目标与时限

#### Scenario: Forward the default tmux prefix exactly once
- **WHEN** 在 tmux 中看到提示，用户按默认前缀的透传方式键入两次 Ctrl+B
- **THEN** 提示说明默认前缀与透传方法，应用收到一个 Ctrl+B 即可交接一次。自定义前缀不要求应用再等待第二个按键

#### Scenario: Return to conversation while a silent command runs
- **WHEN** 已批准的最后一条命令正在运行且没有输出，当前帧已经显示可用操作，用户按 Ctrl+B
- **THEN** 交接无需等待新输出。回执已确认且命令仍在运行时原行显示 Background，显示运行数量和 `/ps` 入口，可以按普通规则继续对话，无需等待进程实际结束

#### Scenario: Do not consume unrelated editing input
- **WHEN** 草稿非空，包括仅含空格，或处于候选、审批、问卷、其他面板或不可用焦点
- **THEN** 不发出交接请求，保留所属编辑或面板操作。清空后须等可用提示实际呈现

#### Scenario: Resolve an exit at the key boundary
- **WHEN** 用户按键时命令已进入退出处理或显示目标刚被替换
- **THEN** 不作用于下一条命令，前者展示真实前台结论，不生成后台成功通知

### Requirement: A local process view separates current and historical work

`/ps` SHALL 只展示当前线程已接管且尚未结算的命令和按结算序号倒序排列的最近八项已结算命令。选择跟随调用，方向键选择，Enter 打开详情，Esc 逐层返回。展示命令、相对目录、耗时、两流统计、运行、停止请求中、退出后排空、待保存或结束状态。底栏运行数只计仍存活的已接管命令。尚在排空和保存时保留入口，禁止再次停止。进行中仅保留安全的最近 4 KiB 文本，主线最多三行。详情与列表在窄屏、无色和内容变化时仍须明确当前选择与可用操作。

#### Scenario: Inspect a bounded running view
- **WHEN** 用户在一条命令输出不断增长时查看详情并返回
- **THEN** 最新尾部和累计统计有界刷新，命令内的控制序列不能影响终端或触发操作。无输出也可查看状态

#### Scenario: Review recent executions
- **WHEN** 当前线程没有活动命令并有九条已结算命令
- **THEN** 列表仅列最近八条，可从原调用阅读更早详情。历史状态不能停止，祖先线程无控制入口

#### Scenario: Ignore stale snapshots when a process exits
- **WHEN** 列表查询期间选中命令已退出，较早的运行快照、旧交接确认或过期详情随后到达
- **THEN** 保留最新状态和对原调用的选择，不复活运行项或停止入口。原项移出八条历史范围时返回列表，不能让操作落到相邻行

#### Scenario: Handle missing data honestly
- **WHEN** 列表没有记录或刷新失败
- **THEN** 无记录时显示空状态，失败时保留可用旧内容并标明失效，不能据此提交控制

### Requirement: Stopping requires deliberate confirmation against one running command

仅当前列表选中项或详情对应真实可停的后台命令时，`x` SHALL 打开停止确认并显示有效命令及相对目录。过长时可滚动核对，无法辨认时不得提交。默认 Keep running。左右键显式选中 Stop command 后须在可见帧按普通 Enter 确认。确认绑定当前目标和激活实例，Esc 或默认确认无副作用，返回原列表或详情。其他焦点的 x 仍属原操作。任何过期的肯定选择 MUST 被撤销。

#### Scenario: Cancel or confirm a single stop
- **WHEN** 用户打开确认后直接回车，随后重新打开，明确选中停止并等待该选择显示后回车
- **THEN** 第一次命令继续执行，第二次只提交一次该命令的停止请求。界面显示停止中，清理结束但尚未保存时显示待保存，不能承诺已停止

#### Scenario: Keep a stable target through output updates
- **WHEN** 用户在列表或详情已主动选择停止，计时和双流统计仍在更新
- **THEN** 同一可停止目标的纯进度刷新不撤销已显示选择。退出或目标发生变化时立即撤销。停止请求已接纳但自然退出先确定时展示实际退出结论

#### Scenario: Retire affirmative intent when focus changes
- **WHEN** 肯定选择后发生失焦、尺寸不足、信任或人审接管、命令不再可停、会话切换或输入来自粘贴
- **THEN** 不得停止任何命令，不把按键传递给底层输入或新交互。恢复后必须重新选择

### Requirement: The host reports each actual outcome once

交互宿主 SHALL 在确认结算后按来源更新原活动，并对本次激活期间的新结论各给一次紧凑通知。区分正常退出、非零退出、用户停止、超时、失败和结果未知。不得自动生成模型输入、改变任务进度、抢焦点或移动阅读位置。

#### Scenario: Report completion while reading
- **WHEN** 用户在阅读较早内容时命令以非零值结束，连续收到合并与重复刷新
- **THEN** 退出码仅通知一次，焦点和阅读位置不变，`/ps` 可查结论，`/tasks` 仍只展示已有计划

#### Scenario: Catch up beyond a single list window
- **WHEN** 同一次观察中已安装的结论被合并，未读数量超过最近八项
- **THEN** 按本线程结算序号有界补取，每项只报告一次，不阻塞执行或覆盖用户输入。接纳停止的反馈不算完成通知

#### Scenario: Restore without another notification
- **WHEN** 重开会话或重新订阅时已有完成结果
- **THEN** 从历史读取状态，不重播完成通知或重新请求模型
