## MODIFIED Requirements

### Requirement: Durable references authorize immutable output

可访问 descriptor SHALL 绑定不透明 artifact ID、thread、invocation、stream、保存长度、完整性 digest 与 coverage，不包含宿主路径。只有对象内容与发布目录成功 Sync 且对应前台结果或后台执行结算成为 durable fact 后才可授权访问。冻结 preview 和 descriptor 不得因后续文件缺失、预算或显示策略变化而重算；后续 Provider sample SHALL 等待配对 native output 提交。

转入后台的命令 SHALL 维持原预留与每流连续前缀上限。仅执行来源的 `background_exec_finished` 经 Sync 且已安装时授权本线程的已验证输出。同一结算的双流引用须共同通过归属、长度与冲突检查。读取仍需显式调用并校验归属，回执及恢复未知结论均不授权任何对象。

#### Scenario: Crash after publication before result
- **WHEN** 文件已发布但 result 尚未 durable 时进程崩溃
- **THEN** 文件不授予读取权限，恢复按既有 ledger 处理，不依据文件推断执行成功或重执行命令

#### Scenario: Crash after result before native output
- **WHEN** result 已 durable 而 native output 尚未提交
- **THEN** 恢复仅使用冻结结果补齐配对 output，不打开 artifact，预览 bytes 与不中断路径相同

#### Scenario: Reject an uncommitted object
- **WHEN** 调用方提供实际存在但没有当前 thread durable 引用的 artifact ID
- **THEN** 读取返回安全 unauthorized，不能泄漏内容或宿主路径

来源 SHALL 为封闭 stdout/stderr/search_result，前两者仅属于 Exec，后者仅属于 Glob/Grep。descriptor 与冻结 result MUST 验证能力、来源、归属、长度和完整性一致。保存错误、取消和 shutdown SHALL 复用唯一 cleanup owner；阻塞操作完成前不释放 reservation、store 或 thread lease。

#### Scenario: Authorize a search object only after result Sync
- **WHEN** 搜索对象已发布而 result Sync 失败或无法确认
- **THEN** 不授权读取，无法确认提交时 poison；孤儿仅在持有 thread lease 且 journal 校验后清理

#### Scenario: Authorize output only after confirmed settlement
- **WHEN** 已交接命令发布输出，结算尚未确认或其 Sync 失败
- **THEN** 原回执不能授权读取。失去提交确定性时停止接纳，孤儿按原独占清理规则处理，禁止从文件推断成功

#### Scenario: Keep references in committed order during recovery
- **WHEN** 清理产物前重建引用集合，已有一条合法执行结算和另一条未引用的已发布文件
- **THEN** 保留原线程已结算的合法引用，不授权孤立对象。回放按结算序号授予读取，拒绝更早的成功读取使用后来的引用。冲突或错属在清理、投影或修尾之前拒绝

#### Scenario: Read the actual saved stream
- **WHEN** 执行结算确认并含有合法部分保存引用，本线程与后续分支分别请求读取
- **THEN** 原线程可以按已保存范围读取。分支不继承读取授权，终态和内存预览不随读取而改变
