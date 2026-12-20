## ADDED Requirements

### Requirement: Retired panel snapshots cannot veto unrelated controls

聊天界面 SHALL 依据当前交互的有效状态分别决定按键归属、编辑、控制提交和会话切换。已关闭面板的过期忙碌快照 MUST NOT 持续阻止其他有效操作。界面的可操作状态不得替代宿主的最终准入，也不得清空仍在途的请求或未处理输入。

#### Scenario: Request handoff after leaving a busy browser

- **WHEN** Hook 浏览器曾收到忙碌快照，用户随后关闭浏览器，相关工作结束，当前聊天已符合切换条件
- **THEN** 无须重新打开浏览器即可请求切换。真实许可仍由宿主处理。接管前宿主拒绝或候选撤销，且已确认清理成功和来源健康时，保留来源、原草稿和真实宿主反馈。接管后不得重新接受来源输入
- **THEN** 仍有待处理输入、标题修改、推理设置变更或真实进行中的操作时，原有对应限制继续生效

#### Scenario: Keep different exclusions for browsing and switching

- **WHEN** 当前没有管理请求或真实运行，输入队列中只有已退回但尚未处理的条目
- **THEN** 保留该条目，会话切换仍被阻止。已退回条目本身不禁止原本允许的 Hook 管理。已领取和待接纳输入继续受各自限制
- **WHEN** 用户离开曾经忙碌的浏览器并请求查看已有的新会话来源
- **THEN** 旧快照不再阻止来源查看。单纯的查询或设置提示不会被误当成仍在进行的设置写入。新建会话准备就绪时仍需按当前状态复核切换资格

#### Scenario: Preserve a preempted interaction

- **WHEN** 审批、问卷或信任请求抢占已打开的界面，随后收到回执、刷新、尺寸变化或取消
- **THEN** 保持原焦点优先级。同一按键不得继续传给下层。仅恢复仍有效的选择和草稿，不发送重复命令。真实关闭后迟到消息不得重新激活界面
