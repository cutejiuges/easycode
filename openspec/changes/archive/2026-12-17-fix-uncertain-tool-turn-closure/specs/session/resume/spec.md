## ADDED Requirements

### Requirement: Recovery preserves uncertainty across the tool output commit boundary

活动工具组的结果或与该组绑定的同步前置、后置检查已有可验证的不确定事实时，恢复 SHALL 保留回合级 `outcome_uncertain` 原因，包含配对输出已经持久化而回合终态未持久化的情况。工具和检查各自的身份、结果及执行事实 MUST 分开保留。已配对的恢复计划 SHALL 只携带本组的有限结论，不保留可再次编码的调用。未配对时 MUST 根据真实调用及补偿结果推导，不能注入自选原因。已完整收口的回合不得重分类或改写。

#### Scenario: Resume on either side of the output boundary
- **WHEN** 一组调用中较早的调用结果不确定，后续调用已取消，两个合法前缀分别结束于结果已保存但输出缺失、输出已保存但缺少终态
- **THEN** 仅前者按冻结结果补齐有序输出，两者都以原回合身份补唯一 `turn_failed(code=outcome_uncertain)`。再次恢复不重复写入或触发任何外部执行

#### Scenario: Interrupt reconciliation after it has saved outputs
- **WHEN** 初次恢复为已开始但无结果的调用补写不确定结果、适用的 Post 跳过及输出，在终态提交前再次中断
- **THEN** 再次恢复 MUST 从已保存的事实得到相同的不确定原因，禁止丢失原因、重跑工具、重新授权或自动采样

#### Scenario: Distinguish check uncertainty and ordinary interruption
- **WHEN** 仅同步检查不确定而目标工具未执行或已有确定结果，或对照组所有调用及其检查均确定
- **THEN** 仅检查不确定时 SHALL 保留目标工具原有结果和准入状态，回合原因体现不确定性。无不确定证据的已配对工具组在等待下次采样时中断，仍以 `session_interrupted` 收口

#### Scenario: Keep the conclusion local to the current group
- **WHEN** 工具输出之后仅追加合法 steering 或 `AsyncAfterTools`，或者后续已接受新的样本批次
- **THEN** 前者保留已配对组的结论。后者 SHALL 依据新前缀选择工具、Stop 或普通中断计划，禁止历史组、独立 `PermissionRequest` 或异步运行改写本组归因。不同边界仍须分别满足现有合法性约束

#### Scenario: Reload the actual terminal after an uncertain write
- **WHEN** 上次未确认 `turn_failed` 的写入结果，随后在新的连续租约下重新加载
- **THEN** 已存在合法终态时 MUST 复用，缺失时仅按完整验证后的活动前缀补缺。损坏或原生校验失败时拒绝恢复，不得猜测已保存或重放执行
