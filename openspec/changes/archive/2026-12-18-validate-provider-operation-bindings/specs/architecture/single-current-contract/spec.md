## ADDED Requirements

### Requirement: Online admission proves every required provider operation before its first effect

在线装配 SHALL 根据同一实际会话、已启用的功能、模型可见声明及经验证的恢复事实，确认对应的编码、准备、预检、配对与清理能力。静态必需操作缺失或声明与实际能力矛盾时 MUST 在该路径首次依赖它的提交或外部动作前拒绝，并报告可识别的配置错误。不得通过删减工具、探测网络、执行空请求、伪造输出或改判日志损坏来弥补缺失。数据相关的后续校验及只读入口保留原有职责。

#### Scenario: Reject an unusable online conversation before journal publication

- **WHEN** 实际在线会话无法执行流式采样、不能编码或准备用户输入，不能配对当前工具目录的输出或缺少宿主必需的展示投影，即使工厂声明可用
- **THEN** 在新建根日志、发布暂存目标或对恢复日志进行修复及补写前，以 `invalid_configuration` 拒绝接管。不得返回输入超限、接纳用户命令、启动 Hook、请求模型或执行工具
- **THEN** 暂存目标在同步、接纳与发布之前拒绝。已取得的租约和临时资源按原有归属清理。健康的来源会话不得因目标配置错误被标记为损坏

#### Scenario: Check the visible tool definitions against the actual conversation

- **WHEN** 结构化、自由格式或文件补丁声明所要求的能力缺失，或只具备输出预检和整组原生输出准备中的一项
- **THEN** 拒绝提供该工具目录的在线配置，零工具审批、执行和结果写入。不得等到完成工具调用后才发现缺少配对操作
- **THEN** 同一会话的 Default 与 Plan 视图均受约束。只要求本协议实际使用的传输种类，结构化补丁无需自由格式能力。并行调度本身不要求模型声明并行工具调用能力
- **THEN** 正式请求的工具声明与执行依赖仍由同一完整绑定产生，保留各模式声明顺序、指纹、请求字节及输出配对

#### Scenario: Validate only outstanding recovery duties

- **WHEN** 恢复发现仍需安装工具输出或交付已决定的 Stop 反馈，而相应操作缺失
- **THEN** 在确认耐久性、修复、启动写入者、恢复追加和安装之前拒绝。即使存在可修复尾部也保持原日志字节不变，不运行外部工具、Hook 或模型，不消耗待交付事实
- **THEN** 已配对组或已交付反馈不重复准备。无需为仅补终态的恢复动作索取新的执行权限，后续在线使用仍须独立满足其配置要求

#### Scenario: Resume a previously accepted continuation without current hooks

- **WHEN** 已持久化 Stop 继续决定但未交付反馈，当前配置没有 Stop 脚本或新的反馈编码操作
- **THEN** 缺少交付准备器时按配置错误拒绝。具备交付准备器且内容合法时仅凭既有事实交付一次，重开不重复。无需重新编码决定、运行脚本、领取新输入或请求模型
- **THEN** 未决定和已交付的 Stop 不增加反馈能力要求。能调用准备器但已保存内容确实无效时保留原恢复错误

#### Scenario: Reject a newly enabled delivery path without changing the active selection

- **WHEN** 初次安装或更新 Hook 时，拟启用的同步 Stop 模型反馈缺少编码或交付能力，启动上下文缺少准备能力，或可在工具后单独交付的异步模型反馈缺少独立准备能力
- **THEN** 在新选择生效和首次相关执行之前拒绝。更新失败保留原快照、代次、信任和待交付结果。不得通过执行脚本测试能力
- **THEN** 仅观察、禁止向模型反馈或在当前宿主不可触发的声明不增加上述要求。停用或拒绝仍可按既有规则执行。已有信任不替代能力检查，能力检查不授予信任

#### Scenario: Check the source that becomes reachable last

- **WHEN** 先安装声明再登记启动来源，或已有来源后才安装匹配声明
- **THEN** 在后一步生效前核对该组合，失败保留此前有效状态，不交接缺能力的宿主。已消费或不匹配的来源不触发检查，可由手动压缩触发的来源仍需检查
- **THEN** 独立异步增量需要相应会话操作。输入和无调用样本的联合交付在实际候选上校验，装配不预造候选或保证任意正文可编码

#### Scenario: Preserve hook management rejection and admission order

- **WHEN** 在空闲许可内重新启用或重载声明，新的有效集合会增加当前会话缺少的操作
- **THEN** 未变的停用项仍停用，同名新修订按新声明判断。有效请求在变更生效前返回 `invalid_configuration`，不得误报忙碌或清空共享目录、委托和反馈，许可按原流程释放
- **THEN** 过期、占用、取消或失去许可的请求仍遵循既有拒绝与接纳顺序，不能提交旧候选。后装声明的失败不得改写此前合法完成的恢复事实

#### Scenario: Distinguish enabled compaction from an unavailable manual operation

- **WHEN** 配置存在有效自动压缩阈值但缺少摘要预检或执行能力
- **THEN** 在接纳依赖此配置的聊天操作前拒绝配置，不将缺失解释为未到阈值
- **THEN** 无有效阈值时不得因此拒绝普通聊天。缺少可选手动压缩能力仍按现有命令规则拒绝，且没有压缩开始事实

#### Scenario: Retain dynamic continuation and optional projection semantics

- **WHEN** 当前配置允许瞬态续写，或已建立的会话后来按协议回退为完整请求
- **THEN** 启用续写时须具备清理能力。运行时根据实际状态决定续写资格，回退后不沿用旧资格，不引入额外重试。传输未启用且会话也未声明续写时无需实现该清理操作
- **THEN** 缺少可选的方案审阅投影时保留原有无审阅入口的结果，不合成正文，不妨碍普通回合

#### Scenario: Preserve the read-only path and validation precedence

- **WHEN** 用户离线预览、读取目录、只读计算回退点，或恢复中发现原生证据错误
- **THEN** 只读路径不要求在线执行策略，不新增凭据、网络或写入依赖。日志身份、原生证据、取消和租约冲突仍由原边界识别，配置检查不得覆盖更早的真实失败
