## ADDED Requirements

### Requirement: Provider call identities are unique across all samples of one turn

同一 turn 内，每个已接纳的 Provider 调用 ID SHALL 唯一，按已解码的标识原值精确比较，不裁剪空白、不折叠大小写、不做 Unicode 归一化。范围覆盖所有普通采样，包括工具结果已配对、追加输入、自动压缩、Stop 反馈或异步反馈之后仍属于原 turn 的采样。OpenAI 以原生 `call_id`、Anthropic 以 `tool_use.id` 为准。本地 invocation 身份、原生 item 身份、工具名、参数及调用顺序的变化均不得掩盖冲突。新 turn 重新开始此范围。

#### Scenario: Reject a mixed group before accepting any part of its sample
- **WHEN** 第一组工具输出已经提交，同轮下一采样满足既有完整性、总量和工作模式约束，先给出新 ID，随后复用第一组的 ID
- **THEN** 系统 MUST 以 `stream_protocol_error` 拒绝整次采样，不保存该次 native sample、usage 或任何 ready，不启动该组的工具检查、审批、候选准备或执行，不请求下一次采样
- **THEN** 先前的输入、调用、结果、原生输出与计量保持原样。冲突采样不计入已保存用量和成功缓存观测，不得沿用失败请求的瞬态续写资格。健康 journal 正常提交时只追加一次该 turn 的 `turn_failed`，随后可恢复

#### Scenario: Keep the existing rejection order and failure ownership
- **WHEN** 一个跨采样 ID 冲突也触发原有调用总量上限，或拒绝冲突样本后的失败终态写入无法确认
- **THEN** 触及总量上限的采样 MUST 保持既有超限拒绝语义。终态写入不确定时 MUST 停止当前实例，不得再次写入、将候选标为已保存或自动重试请求

#### Scenario: Preserve valid reuse in a later turn
- **WHEN** 已闭合回合中的 Provider 调用 ID 在新回合首次出现，并满足其余准入规则
- **THEN** 系统 SHALL 使用独立的本地 invocation 身份按原规则处理该调用，在线执行与恢复得到相同的配对和原生顺序

#### Scenario: Keep corrupt evidence distinct from a rejected candidate
- **WHEN** 已保存的同一回合在不同采样中包含重复 Provider 调用 ID
- **THEN** 恢复 MUST 保持 `session_corruption`，禁止丢弃其中一次调用、改写 ID、重放工具、补偿输出或向 Provider 发出请求
