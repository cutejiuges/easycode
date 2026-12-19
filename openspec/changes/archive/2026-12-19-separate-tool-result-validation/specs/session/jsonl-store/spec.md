## ADDED Requirements

### Requirement: Complete tool result records are independently verifiable

Session SHALL 在读取完整 `tool_call_result` 行时，仅凭该行的 envelope 和结果字段验证当前形状、唯一匹配的结果分支、内部语义、冻结预览与计费事实的一致性及行内可判定的 artifact 归属。检查 MUST NOT 依赖伪造的调用身份或工具参数。即使记录属于未完成批次，非法完整行也 MUST 在任何尾部修复、结果投影或恢复写入前被拒绝。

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

### Requirement: Result binding uses the selected real invocation before projection

系统 SHALL 在提交在线结果及回放已提交结果时，依据同一调用的真实 ready、门禁决定和适用的执行接纳证据验证身份、工具类型、wire 变体与可由实际输入证明的结果字段。通过改参后按有效输入检查，门禁拒绝按原始输入和未执行语义检查。缺失可信来源或关联冲突时 MUST 拒绝该结果，禁止据此扣费、投影、配对或修尾。只有在线且可信调用证据完整时才能按既有执行器失败规则另行冻结该调用的失败结果。已存的损坏事实 MUST NOT 通过在线失败替代或恢复补偿被修正。

#### Scenario: A valid Grep result describes another output mode
- **WHEN** 成功 Grep 结果的模式和可见匹配项彼此合法，但模式与真实请求指定的模式不同
- **THEN** 行内验证可以成功，关联验证必须失败，完整回放和元数据回放均拒绝该前缀，不能改写日志或重建原生输出

#### Scenario: Online rejection preserves the actual execution boundary
- **WHEN** 已接纳的调用收到与真实输入不符的执行器返回值，原始调用和准入仍可信
- **THEN** 原值不写入、不授权 artifact、不提供覆盖证据。只读调用沿用有界错误，已经进入独占执行器且无法确认效果的调用保留不确定结果语义。不得重试执行或把不确定效果描述为未执行

#### Scenario: Matching identities do not prove the input
- **WHEN** invocation 身份、能力和 wire 一致，但 Read 请求区间、Skill 的名称或参数、ReadArtifact 的 ID 或区间与真实调用不符
- **THEN** 在线与回放均不接受该值为调用的真实结果，即使其内部元数据、附件或页面自洽

#### Scenario: A rewrite or rejection determines the only valid input
- **WHEN** 原始 Write 的路径或内容被已确认的改参替换，或门禁在允许执行前拒绝
- **THEN** 已执行结果必须与有效路径和适用的成功计数一致，门禁拒绝仅接受原调用的未执行结果，二者不可交换证明

#### Scenario: Structured decisions must match their actual prompts
- **WHEN** Question 的回答自身合法但不属于本次提问，或成功 Task 的完整更新与本次提交的任务输入不符
- **THEN** 拒绝该结果，不把回答或更新呈现为已确认，不尝试重问或重做任务

#### Scenario: Valid frozen results round trip without reconstruction
- **WHEN** 合法的当前格式记录经完整回放、元数据回放和恢复读取
- **THEN** 两种回放对合法性结论一致。完整恢复保留原始身份、冻结预览、改参说明、反馈与引用，元数据回放无需构造或发布 Provider 历史
