## MODIFIED Requirements

### Requirement: Replay never treats command progress as durable state

ReplayPlanner SHALL只从Exec ready、approval、started、result、Provider-native output 和 `background_exec_finished` 判断命令状态。命令progress、PID、spinner、实时输出chunk与后台handle不属于当前record vocabulary；即使宿主曾观察这些瞬态数据，resume也不得据此推断命令仍运行或尝试连接进程。

后台命令的实际完成 SHALL 仅由按原回执绑定的一份独立结算记录证明。

#### Scenario: Resume after a process crash
- **WHEN** journal包含Exec started但没有result且进程已经退出或状态未知
- **THEN** replay生成`outcome_uncertain`补偿而不查找PID、不连接进程、不重新执行命令

以上约束 SHALL 扩展到已实现工具统一活动投影；ready、approval、started、result、native commits 与已验证的独立命令结算是恢复依据，临时 sample 文本、工具进度、折叠组与浏览页不属于事实源。

#### Scenario: Restore without presentation state
- **WHEN** 进程曾显示搜索 running 或未提交文本后中断
- **THEN** 恢复仅从已验证事实生成活动，不保留伪完成状态或未提交文本

#### Scenario: Reject unbound process outcomes
- **WHEN** 完整的结算行位于原生配对之前，引用了不同回执或属于其他线程
- **THEN** 全量回放在任何修复前拒绝记录，不将其解释为进度

### Requirement: Complete tool result records are independently verifiable

Session SHALL 在读取完整 `tool_call_result` 行时，仅凭该行的 envelope 和结果字段验证当前形状、唯一匹配的结果分支、内部语义、冻结预览与计费事实的一致性及行内可判定的 artifact 归属。检查 MUST NOT 依赖伪造的调用身份或工具参数。即使记录属于未完成批次，非法完整行也 MUST 在任何尾部修复、结果投影或恢复写入前被拒绝。

仅 structured Exec 的交接分支 SHALL 允许 `backgrounded/user_backgrounded`。单行只允许相对 workdir、未知退出、零耗时和计数、全 false 标志、两流 `not_needed`、无 descriptor、符合额度的固定正文和适用改写说明。回放再用实际调用逐字核对改写、有效目录、实际额度、逐次批准、准入、组内末项和已记录的检查事实。回执必须使用真实执行的输入选择证据。存在后置计划或同步前置模型反馈义务时禁止交接，不能因反馈正文为空而放行。禁止用当前 Hook 声明推断历史准入。

#### Scenario: A corrupt complete result precedes a torn tail
- **WHEN** checksum 正确的完整结果行混入其他工具的 metadata，或 Task 成功确认与该行携带的更新不一致，后面还有残缺尾行
- **THEN** 读取失败，原 journal 字节不变，不丢弃该完整行、不修尾、不发布新状态

#### Scenario: A self-contained result has no ready record in the decoder
- **WHEN** 结果的所有行内约束成立，但解码单行时还没有 ready、审批或执行证据
- **THEN** 可解码为已验证行内约束的载荷，不据此认定该调用已获准执行、可恢复配对、可授权 artifact 或已应用任务更新

#### Scenario: An incomplete batch does not establish an execution
- **WHEN** 尾批未写完，批内已经写完的每行都通过独立校验，但尚无完整批次可用于真实关联
- **THEN** 只对已提交前缀执行关联校验，保留原有残批修复边界，不把该尾批的单行计入执行、预算、Task 或引用状态

#### Scenario: A contradictory search field cannot disappear during conversion
- **WHEN** Grep 结果的模式为 `content`，某个匹配项同时携带非零 `count`，其余字段均合法
- **THEN** 在完整行解码时拒绝，不得丢弃 `count` 后把该项当作合法内容匹配，也无需等待真实请求才能判定错误

#### Scenario: Reject a fabricated receipt
- **WHEN** 一条完整的交接回执含有退出码、保存引用、真实输出，或其错误码不匹配、所属能力有误
- **THEN** 拒绝单行。完整且形状合法但缺少准入、输入证据不符或不允许交接的回执在回放时拒绝

## ADDED Requirements

### Requirement: An independent command outcome binds to one paired invocation

`background_exec_finished` SHALL 为单条独立批次的唯一当前记录，具备专用强类型构造、严格解码及校验。envelope 使用原 session、thread、turn。负载包含 invocation、原 `tool_call_result` 实际序号、来源、状态、稳定码、冻结本地预览和 Exec 终态元数据。禁止加入 PID、系统句柄、未经授权的正文或宿主存储路径。`execution` 只接受真实进程终态，按原候选正文额度验证预览与元数据、流归属及引用。`recovery` 只允许 `outcome_uncertain/background_interrupted`、固定未知说明、原目录、未知退出和无输出证据，不得带引用。完整非法行即使位于未完成批次也 MUST 在修复前被拒绝。

#### Scenario: Install a late result for the original turn
- **WHEN** 一条已交接且已原生配对的命令在后续回合中结算
- **THEN** 只在配对完成后的空闲边界、后续组已确认且尚未准备下一调用、或完整工具段之间接受。不得拆开输入选择、审批至准入、结果与检查、原生提交、Stop 反馈、压缩与 SessionStart 等连续前缀。原调用不变，来源回合不重开，不改变当前回合、原生历史、预算、使用量或调用顺序

#### Scenario: Reject impossible transitions
- **WHEN** 已结算的回执收到第二条结论，未结算时又开始修改或接管另一命令，或把结论插入受保护的连续前缀
- **THEN** 拒绝回放，不允许以尾修、替换旧记录或创建第二个调用处理

#### Scenario: Validate a complete line before repair
- **WHEN** 有一条完整结算行含未知字段、非法来源、恢复携带文件、伪造状态或超限预览，尾部还有半行
- **THEN** 拒绝加载且保留原文件字节，不投影或补写结论
