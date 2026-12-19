## ADDED Requirements

### Requirement: Provider sampling tests distinguish setup failure from a contract rejection

两家 Provider 的采样测试 SHALL 在使用成功样本前检查所选推理设置、采样输入及所需目录的装配结果。用例明确要求非默认推理设置、显式缓存策略、插件技能或摘要输入时，构造失败 MUST 在对应准备步骤终止当前用例，不得以默认配置、空目录、其他工作模式或零值继续执行。刻意使用合法默认值和验证配置或模式拒绝的用例仍 SHALL 直接到达预定入口。

#### Scenario: Reject a broken positive setup at its source

- **WHEN** 依赖有效默认采样输入的测试遇到无效推理设置，或完整工具目录无法绑定
- **THEN** 用例在使用该输入前失败，能区分设置构造、采样输入构造和目录绑定三个阶段，不将后续请求或恢复拒绝计为通过

#### Scenario: Distinguish an explicit setting from an intentional default

- **WHEN** 正向用例显式选定的推理参数、缓存策略或技能目录构造失败，下游本可接受缺省配置或空目录
- **THEN** 仍在失败步骤终止该用例，不把回退后的请求与另一份同样回退的请求作等价证明
- **THEN** 明确省略配置的对照继续使用真实默认值，显式选择的有效参数仍原样传入采样与摘要路径

#### Scenario: Keep mode-specific rejection observable

- **WHEN** 用例刻意把完整目录交给 Plan、把受限目录交给默认模式，或用 Plan 输入请求仅允许默认模式的摘要
- **THEN** 用例在相应入口观察到拒绝，合法对照仍通过，不能用准备失败代替预期拒绝。正向摘要输入创建失败时不得继续执行后续断言

### Requirement: Provider recovery checks isolate each changed fact

复用工具历史时，两家适配器 SHALL 使用各自的原生样本与有效冻结证据，保留原有直接恢复、离线预览、预览后恢复、原生顺序、规范请求字节、指纹、窗口及固定样本断言。每次故障验证 MUST 从成功对照单独改变目标事实。用例间不得共享可变会话或历史。后续压缩 SHALL 使用通过正向恢复的原始事实。

#### Scenario: Restore independent evidence before rejecting a changed output

- **WHEN** 两家适配器分别验证含 Post 反馈的有效历史，再只改写目标输出正文
- **THEN** 有效历史通过恢复和请求对照。改写后的记录能成功构造，在读取原生历史时被拒绝。压缩续轮仍能读取原有反馈
- **THEN** 缺失或重复的冻结结果证据分别在构造对应恢复记录时被拒绝，不能用无关的装配失败代替这些判定

#### Scenario: Keep original calls distinct from effective inputs

- **WHEN** Pre 改写用例分别替换原生输出、用实际执行参数冒充原始调用，或续轮用例单独改写输入关联
- **THEN** 每次变体先通过对应记录的构造，再到达原定恢复拒绝点。前一个变体的改写不得使后一个断言提前通过
- **THEN** 相同调用下的正常对照仍保留各家原有的线程、缓存与续轮验证，压缩和恢复不消费故障副本

#### Scenario: Reject failed projections before comparing restored history

- **WHEN** 有效历史在压缩或恢复对照中无法生成 transcript 或上下文窗口
- **THEN** 即使两侧都返回空结果，也必须在投影失败时终止。成功时核对 transcript 内容和下一读取位置，保留上下文窗口及缓存指纹对照
