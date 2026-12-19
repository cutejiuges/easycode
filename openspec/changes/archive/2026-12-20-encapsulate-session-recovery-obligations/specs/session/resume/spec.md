## ADDED Requirements

### Requirement: Recovery separates outstanding work from observed target changes

成功回放 SHALL 同时给出唯一主回合结论和全部适用的独立收尾依据。无活动回合不代表无待处理工作。系统 MUST 区分恢复可能进入的修改阶段、实际确认的修改、结果不明的修改和资源关闭失败。需要恢复不得被当作已经写入。完整回放与元数据回放 MUST 对同一前缀作相同合法性判定，后者不获得补偿权限。

#### Scenario: Retain independent work without a main turn

- **WHEN** 已安装手动压缩 checkpoint，随后的 SessionStart 检查尚未结束，没有活动回合
- **THEN** 只结束该检查以及确实共存的独立运行。保持 checkpoint、原生历史和用量，零新回合、零工具、零模型及零 Hook 重跑

#### Scenario: Validate before changing the target

- **WHEN** 目标同时包含待恢复 Stop 的冻结材料和可修复尾部，但当前绑定无法处理该 Stop 证据
- **THEN** 在修复、补偿或启动任何新执行前拒绝，目标字节不变。只读调用不接管，也不得从旧主回合推断补偿权限

#### Scenario: Preserve phase boundaries after partial success

- **WHEN** 同一前缀有需先结束的同步义务、主回合及之前启动的未结束异步运行
- **THEN** 按合法前缀先完成前置义务，再由对应提交者结束主回合，最后逐条结束剩余异步运行。不得越过失败位置。已确认的前缀和后续不确定性分别保留
- **THEN** 再次独占加载后仅从实际缺口继续。停止检查或工具结果已提交时不得重复提交，不重复投递已交付反馈。已有 Stop 决定但仍缺冻结反馈交付时，只补尚未确认的交付

#### Scenario: Report actual mutations on candidate cancellation

- **WHEN** 聊天内恢复在任何补偿被接受前取消，且没有尾部修复、存储维护或清理失败
- **THEN** 不报告已修改目标，不交接候选，来源在许可安全释放后仍可使用
- **WHEN** 修复或部分补偿已确认，随后写入不确定、候选装配失败或取消
- **THEN** 目标已确认变更不得被撤回或被取消提示掩盖。对已发生的不确定性单独提示，维护报告和最终清理失败独立保留。清理不安全时不得宣布来源可继续

#### Scenario: Keep recovery facts when the prepared target is rejected

- **WHEN** 聊天内恢复已确认目标变更，界面对尚未接收的候选进行最终校验时拒绝，宿主清理后允许返回来源
- **THEN** 恢复草稿并保留目标变更的真实结论。界面的候选拒绝原因不能覆盖宿主已报告的持久化或维护结果。过期回执不得污染下一次切换

#### Scenario: Observe cancellation at the correct recovery boundary

- **WHEN** 只有工具恢复待接管，宿主在进入该补偿前已观察到取消
- **THEN** 不启动本次工具补偿。另有已经完成的修复或维护时，仍按实际结果报告
- **WHEN** 工具补偿已接管，取消在结果、配对或终态之间到达
- **THEN** 原持有者等待该段的确定结果或首个不可确认故障。取消不得被报告为撤销成功，不能因此继续派发新的独立工作、交付候选或重开另一补偿者

#### Scenario: Keep startup and live handoff decisions distinct

- **WHEN** 启动恢复已进入可能修改目标的阶段后失败，即使尚无已确认批次
- **THEN** 保留启动阶段原有的保守失败处理，不自动选择别的线程。只读校验失败且清理成功时仍允许原有显式重试。保留启动取消的既有退出语义，不把保守标记本身当作持久化不确定
- **THEN** 聊天内恢复继续依据真实目标变更、清理和来源状态决定能否返回。成功交接后正常在线写入不得计入先前的恢复报告
