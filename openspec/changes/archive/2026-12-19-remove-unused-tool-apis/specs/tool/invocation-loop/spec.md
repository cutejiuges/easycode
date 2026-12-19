## ADDED Requirements

### Requirement: Mode visibility, default admission and scheduling are independent

应用默认工具绑定 SHALL 分别确定当前可声明的能力、完整调用的准入分类和执行顺序。Plan 仅按目录和采样规则限制能力，不装配单独的只读策略。模式可见性不得代替权限检查，独占执行不得隐含批准。采样阶段 MUST 只将明确拒绝作为策略阻断条件，不得把内部分类当作候选审批决定、已取得的授权或可发布给宿主的请求。

#### Scenario: Default binding admits valid interactions without granting effects
- **WHEN** 应用接收 `fs.read`、`fs.glob`、`fs.grep`、`artifact.read`、`skill.read`、`user.question` 或 `task.progress` 的完整合法调用
- **THEN** 两种模式均可声明，默认权限分类为允许。交互可用性、预算、来源及实际执行前提仍独立生效
- **THEN** 问答与任务更新保持独占顺序，等待前序结果提交，不进入普通只读并发执行器，不取得文件或命令授权

#### Scenario: Permission classification cannot authorize a mutation
- **WHEN** 默认模式采样中出现合法的 `fs.patch`、`fs.write` 或 `process.exec` 调用
- **THEN** 三项均仅在默认模式声明。调用通过其他前检后按各自的候选和审批规则处理，只有就绪事实持久化且合法候选已形成才可进入审批。审批完成前不能执行
- **THEN** 文件授权仅按既有范围适用，强制人审不能由旧授权跳过，命令仍逐次批准。无效调用不得进入批准或执行

#### Scenario: Restoring prior effects does not unlock Plan
- **WHEN** 历史中已配对的变更调用随会话恢复，随后显式选择 Plan
- **THEN** 既有事实按完整目录恢复，不重放副作用。新采样仍只声明七项能力，旧的读取或批准证据不能扩大目录或准入

### Requirement: Tool denial preserves the correct sample boundary

系统 MUST 区分样本提交前的整组拒绝与已持久化任务调用的拒绝结果。前者不得安装本组原生采样、用量、就绪或工具结果。后者在写入健康时 SHALL 按原身份和顺序配对结果，只有成功提交的任务替换才能更新当前任务投影。

#### Scenario: A forbidden Plan call invalidates its whole sample
- **WHEN** Plan 模式收到包含合法读取和写入的完整候选样本，当前会话已有写入授权
- **THEN** 在登记本组调用身份和提交样本前按协议错误拒绝整组，不执行先前读取，不请求审批或伪造输出。已提交的用户输入保留

#### Scenario: A later policy denial cannot commit an earlier draft
- **WHEN** 默认模式允许声明同组读取与写入，绑定策略先放行读取、再明确拒绝写入
- **THEN** 按策略拒绝结束回合，丢弃本组已准备的草稿。没有部分 `tool_call_ready`、审批、执行或补偿输出，既有历史保持有效
- **THEN** 恢复时无待补偿的本组调用，不能因已生成内存身份而启动工具

#### Scenario: A durable task update loses admission
- **WHEN** 同组两次任务更新均已就绪并持久化，首项成功，预算充足且结果可正常提交。自定义策略对次项始终返回 `PolicyAsk`，采样时没有明确拒绝，任务执行入口也未得到明确允许
- **THEN** 次项产生唯一配对的 `tool_call_result`，状态 `denied`、码 `permission_denied`，无本次 `tool_execution_started`、执行器调用、工具审批、工具类 Hook 或新授权
- **THEN** 两项输出按就绪顺序一次提交，各自保留原调用身份。只通知首项成功，任务内容和来源序号仍取首项。恢复后保留原投影，不重复执行或补写已配对的输出
