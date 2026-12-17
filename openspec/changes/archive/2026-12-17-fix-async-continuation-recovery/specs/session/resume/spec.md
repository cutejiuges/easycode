## ADDED Requirements

### Requirement: Completed tool groups cannot reopen after an async continuation

同一回合的工具结果及原生输出已经完整配对，后续无调用 sample、对应的 `sample_usage` 和带 continuation 交付凭据的 `async_hook_context` 原生增量已同批 Sync 时，系统 SHALL 按最后仍未完成的义务恢复。旧工具组只贡献已提交历史，不再产生待执行或待配对义务。完整回放与仅元数据回放 MUST 对该前缀作出相同的合法性判断。

#### Scenario: Stop after a committed continuation that follows tool outputs
- **WHEN** 进程在该批次 Sync 后退出，下一次采样尚未提交，无待闭合的同步 Stop 或新工具组
- **THEN** 对可获得租约的合法会话，目录核对保留条目，离线预览显示未完成且不写 journal。在线恢复在原生验证、必要修复和应前置的同步义务完成后，以原回合身份仅补一次 `turn_failed(code=session_interrupted)`
- **THEN** 两家协议均保留先前工具输出、两项续轮原生增量和每个已提交样本各一份真实用量。恢复旧回合不执行工具或检查脚本、不重新交付反馈、不自动采样。异步上下文不进入用户输入召回

#### Scenario: Repeat recovery or complete the next sample normally
- **WHEN** 已补过中断终态再恢复，或对照回合已正常保存后续最终样本和成功终态
- **THEN** 系统 SHALL 保持已有终态、历史及计量，不补写第二份终态或重复输出。相同配置和相同已提交前缀下，恢复得到的下一请求与原生基准的规范字节、条目顺序和缓存指纹一致

#### Scenario: Settle a different pending background run after the turn
- **WHEN** 已消费反馈的来源已结算，另一个独立后台运行仍缺少结束记录。恢复进程已保存该回合中断终态，在结算另一运行之前再次退出
- **THEN** 下次恢复 SHALL 只补缺失运行的恢复来源 `hook_run_finished`，不得再次补回合终态、消费旧凭据或生成新反馈。若独立结束记录已经存在，继续恢复不得重复结算

#### Scenario: Distinguish delivery after tools from an extra sample
- **WHEN** 工具输出后仅保存工具后异步增量，或该增量连同真实追加输入保存，没有新的无调用样本
- **THEN** 恢复 MUST 保留已配对输出和实际交付，不重复提交或虚增样本计量。该交付不消耗无调用样本触发的一次异步续轮额度

#### Scenario: Classify a new obligation after the continuation
- **WHEN** 续轮之后已有新的待配对工具组或未闭合的 Stop 检查
- **THEN** 系统 MUST 按新的工具或 Stop 义务恢复，不得用普通中断收口跳过它们

#### Scenario: Reject an invalid continuation before selecting recovery
- **WHEN** 交付凭据被重复消费、采样序号不符，或同一回合试图提交第二次无调用样本触发的异步续轮
- **THEN** 系统 MUST 拒绝非法组合且不写补偿，不得通过尾部分类放宽语法或原生校验

#### Scenario: Discard a torn batch without consuming its feedback
- **WHEN** 只留下续轮批次的合法未提交前缀，且完全满足现有尾部修复条件
- **THEN** 系统 SHALL 依据前一个完整边界选择恢复工作。只有在线恢复完成校验后可按原规程修复，残批中的 sample、usage 与交付均不生效，禁止补发未提交反馈
