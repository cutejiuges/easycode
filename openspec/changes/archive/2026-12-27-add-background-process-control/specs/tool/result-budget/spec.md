## MODIFIED Requirements

### Requirement: Budget finalization respects tool semantics

Read SHALL 优先返回原请求范围的既有有界结果；若该结果超过当前 allowance，返回安全 `result_budget_exceeded` 并提示缩小范围，不自动转存或事后默默缩短，完整观察不可用。ReadArtifact SHALL 在实际消费时按额度生成有进度的页，不能先推进游标后裁正文。Glob/Grep SHALL 使用稳定首尾与真实省略统计，并按策略保存本次采集结果。前台 Exec SHALL 按冻结额度生成双流头尾，保存是否需要依据最终额度判断。Patch/Write SHALL 保留实际终态/计数，不因预算改变已发生副作用或缩短审批候选。

交接时 SHALL 按原候选实际额度冻结完整固定回执和适用的输入改写说明，若不能完整表示则不开放交接。预检本身不扣账，禁止以缩写错误或丢弃改参说明来容纳回执。后续进程预览按同一已冻结的正文额度单独生成，仅供本地读取。

#### Scenario: Preserve Write evidence safety
- **WHEN** executor 完整读过文件但最终 Read 因当前预算拒绝
- **THEN** 模型得到有界错误，完整观察与该路径已有观察失效，后续 Write 不借用该次读取授权

#### Scenario: Save output made large by aggregate pressure
- **WHEN** Exec 输出小于 256 KiB 但超过本次冻结 allowance
- **THEN** 输出按私有策略保存且模型预览缩短，不提前以原单次上限判定 not_needed

Skill SHALL 完整返回经过展开及来源包装的主文档或资源全文；超出当前 allowance 时只返回有界 result_budget_exceeded，不裁剪指令、不报告加载成功、不自动保存 artifact 代替缺失正文。

#### Scenario: Reject a partial skill result
- **WHEN** Skill 完整 preview 小于单次上限但超过有序累计分配的 allowance
- **THEN** 返回配对预算错误，没有任何部分成功指令进入 Provider 历史

Task.progress SHALL 保留完整 typed 任务 metadata；它不是可截断模型 preview。成功确认必须能完整放入当前 allowance；完整 raw input、canonical snapshot、结果 metadata、Session record 与 Provider output 的实际编码分别须通过当前上限检查。确认额度不足或完整结果的实际编码超限时，必须生成匹配原调用的安全预算错误，保留旧任务状态，不裁剪任务文字、不省略条目、不改为部分成功，不通过 artifact 绕过限制。只有确定成功 durable 的完整任务结果才生效；恢复不重新裁剪确认或任务快照。

#### Scenario: Refuse an entire task update under budget pressure
- **WHEN** 当前 allowance 不足固定确认，或合法原始任务文字在完整 JSON 编码后超过实际 record/output 上限
- **THEN** 返回配对预算错误且当前清单不变，不截断 metadata 后保存成功，也不把预算错误当作新任务快照

#### Scenario: Restore the frozen task result
- **WHEN** 完整任务结果已 durable 且进程重启时当前预算参数或 UI 状态变化
- **THEN** 使用原任务更新和原确认 bytes 重建状态及原生 output，不重新分配、扣账或渲染成新的模型结果

#### Scenario: Keep the original allowance when handing off
- **WHEN** 前置检查改写命令且用户批准的候选剩余额度有限
- **THEN** 回执和实际改写说明须完整容纳。即使合计大于 4 KiB 也仅受已分配的模型额度限制，不由界面摘要上限裁剪。最终预览仍按原正文额度判定是否保存，不借用后续回合的额度

### Requirement: Final results freeze budget and saving decisions before persistence

每个结果 SHALL 在 durable 前冻结实际 preview、分配额度、实际 bytes 与封闭处理原因，搜索与前台命令保存状态与引用同时冻结。保存失败 MUST 返回有界预览和明确 unavailable，不回退大正文。恢复 SHALL 仅使用已保存结果补齐原生 outputs，不按当前预算重算、不访问 workspace/artifact、不重复执行；补偿结果遵守安全结果上限。预算与 UI 状态不得污染 stable catalog。

后台命令的原调用 SHALL 仅扣交接回执实际 bytes 一次。回执没有保存引用，最终本地预览和真实保存判定只随独立结算冻结，禁止再扣 sample 或 turn 额度、改变已提交回执或加入后续模型历史。

#### Scenario: Restore after a policy or artifact change
- **WHEN** result 已 durable 而 outputs 未提交，此后 artifact 删除或当前内存预算参数变化
- **THEN** 恢复得到原 preview bytes、同一原生顺序及等价 canonical request/fingerprint，不读取对象

#### Scenario: Keep state out of stable prefixes
- **WHEN** 仅改变使用余额、页面位置、活动 ID 或保存配额
- **THEN** 静态 catalog canonical bytes 与 stable prefix fingerprint 不变

#### Scenario: Do not charge for a later local result
- **WHEN** 模型已收到回执且进程在另一轮生成大输出
- **THEN** 原额度记录、下一轮可用模型预算和原生输出均不受这次本地结算影响
