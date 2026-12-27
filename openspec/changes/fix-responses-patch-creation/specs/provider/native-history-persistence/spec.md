## MODIFIED Requirements

### Requirement: Task tool inputs and results restore as Provider-native facts

两家 Provider SHALL 分别保存自身完整任务调用与匹配原生输出：Anthropic 为 TodoWrite tool_use/tool_result，OpenAI 为 update_plan function_call/function_call_output。合法源参数、调用顺序、call identity、wire kind 和冻结成功/错误确认不得因共享归一化而丢失；共享层只消费已验证的工具层封闭 TaskInput、typed ready/result 与纯规范领域 TaskUpdate，不解析或重建 Provider opaque payload。TaskInput 的来源 profile 仅存在于工具输入及其 Session 工具事实/Provider facade 映射中，表达当前输入语法而非内部格式版本或备用兼容 reader；领域 TaskUpdate、TaskProgressState、checkpoint 的 task_progress 和 tasks.snapshot 均不得重复该 profile。

Provider 当前 decoder SHALL 将任务 native 输入与同组 ready/result 的 TaskInput profile、完整纯规范 TaskUpdate、能力、调用身份和来源交叉验证。实时参数解码显式绑定 family/profile，不按 JSON 字段猜测 facade；恢复、补齐输出与离线历史正文读者 SHALL 复用同一份已验证工具输入/result evidence，不从 preview、UI 或自由文本重新猜测已应用状态。只有完整成功结果构成任务生效事实；错误、取消、中断补偿、未完成 sample 和缺失成功 result 不得因原生参数含 completed 就更新清单。任务输出准备保持纯内存，使用已经冻结的最多 1 KiB 英文计数确认，遵守既有 result 配对、预算及成功 Sync 后 finalize 契约；不把 UI 任务事件作为 native history 或创建额外 user_inputs。

#### Scenario: Preserve both task facade inputs
- **WHEN** 两家分别恢复含合法任务调用、完整 typed TaskUpdate、成功结果和 native outputs 的固定 current facts
- **THEN** 原生参数、工具输入 profile/来源、条目文字、activeForm/explanation、call/output 顺序与 wire kind 完整保留，当前纯领域任务等于最近成功结果且不重复 profile

#### Scenario: Reject a mismatched task source or result
- **WHEN** 已保存 native 调用的任务、facade/call identity 或 wire kind 与 typed ready/result 的来源或完整任务内容冲突
- **THEN** 恢复整体失败，不提供部分 Conversation、当前任务投影、repair 或网络请求

#### Scenario: Restore a committed result whose output is missing
- **WHEN** task.progress 成功结果已 durable 但 native tool-output 未提交
- **THEN** 使用冻结确认纯内存补齐原 call 的输出并重建同一任务状态，不重跑工具、Hook、文件或进程

#### Scenario: Ignore a failed task update
- **WHEN** 原生调用输入包含新清单但其对应结果为错误、取消或恢复补偿
- **THEN** 保留真实错误 output 和原配对，当前任务仍来自此前最近成功结果


OpenAI 当前 request/result/native restore 路径 SHALL 保留 update_plan explanation 可省略、null 被拒绝的同一语义，实际请求明确 strict:false，工具层 strict decoder 不放宽。每 facade 的强类型服务端 schema 模式 SHALL 参与静态 catalog 和请求属性证据；各 function 遵循当前目录的统一声明策略，custom 与 Anthropic 保持省略。原生调用的合法性不能依赖当前 UI、服务端是否遵循 schema 或恢复时另选默认 profile。

#### Scenario: Restore an omitted explanation under the explicit server mode
- **WHEN** 本地验证服务核验实际首请求中 update_plan 的 strict:false 后返回省略 explanation 的合法原生调用，随后完整保存并离线恢复
- **THEN** 实时与恢复得到相同 TaskInput 和纯规范 TaskUpdate，原生参数和输出 bytes 保持；explanation:null 或缺失显式服务端 false 不能用假服务无条件成功掩盖

#### Scenario: Reject forged task success in every evidence reader
- **WHEN** fixed current bytes 的 ready/result、profile 或原生参数被改为不一致但外层 checksum 合法
- **THEN** 正常恢复、缺 outputs 补齐及离线任务正文读取全部基于同一 evidence 拒绝，在任何 repair、append、网络请求或工具 I/O 前失败，不显示伪造已应用清单

## ADDED Requirements

### Requirement: File action identity survives native round trips

两家 Provider SHALL 按原生调用名称、wire、原始完整参数、实际解析出的操作与能力核对事实。`apply_patch` 的添加和 `Edit` 的空旧串创建必须匹配含原始来源的只创建输入。`Write` 始终匹配普通写入输入。相同路径、结果文本或最终字节不能替代来源核验。有效参数由已验证改写事实独立决定，原生调用不因工具路由或改写而变化。

#### Scenario: Detect a swapped creation source
- **WHEN** 原生项、ready 或 output 中的创建与更新、只创建与普通写入、来源或 wire 被调换，即使路径和正文相同
- **THEN** 准备和恢复均拒绝，不安装部分历史，不访问目标，不用工具名推导缺失信息

### Requirement: Rejected samples and outputs share one atomic native transition

闭合的整批未执行响应 SHALL 使用既有 sample 与 tool-output 两个连续原生条目。二者、用量和未执行证据共同完成一次不可分割的准备、提交与确认或丢弃。输出不可独立提前安装，不能为纠错合成用户输入、虚假 tool use、工具执行或额外用量。固定反馈必须与原始输入判定、全体成员、次序、类型、原因与冻结字节匹配。禁止混入普通工具结果。

完整历史、检查点前后与正常续写 MUST 复核同一组身份、输入、未执行事实及配对。保留各家原生消息、reasoning、thinking 与签名顺序和真实用量。相同配置下，恢复与不中断的等价全量请求须有相同 canonical bytes、稳定前缀和指纹。连接与增量基线仅在完整交付后按真实远端已接收位置推进，未发送的 output 不得省略或重复。

#### Scenario: Continue after a rejected custom call
- **WHEN** 一次包含推理与混合工具的响应整批未执行，同组已完整提交，随后继续模型调用
- **THEN** 未中断与恢复的逻辑请求各携带一次原始输入及匹配错误结果，只有原 sample 贡献用量，不得对未发送的反馈假定服务端已缓存

#### Scenario: Reject a forged feedback record
- **WHEN** 有人把正常组伪造成未执行组，互换错误与同组取消，篡改任意反馈字节或移除一项配对，即使校验和有效
- **THEN** 恢复和只读投影在安装前拒绝，不从历史展示或当前文件补造依据
