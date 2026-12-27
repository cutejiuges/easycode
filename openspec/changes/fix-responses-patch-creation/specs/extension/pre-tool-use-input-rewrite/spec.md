## MODIFIED Requirements

### Requirement: Input replacement is complete typed and capability preserving

系统 SHALL 仅在已信任同步 PreToolUse 正常 exit 0、cleanup confirmed、未取消或超时、I/O 正常且输出有界时接纳结构化结果。空白或空对象表示继续。其余结果只接受唯一 `hookSpecificOutput` 对象，包含 `hookEventName=PreToolUse` 和至少一项有效的权限决定、完整参数替换或授权上下文。

`permissionDecision` SHALL 仅接受 deny、ask、allow。deny 必须且仅可附带非空、最多 4 KiB 的 UTF-8 `permissionDecisionReason`，不得与改参或反馈混用。ask 强制人工审批，allow 只是建议，两者均可独立返回或与 `updatedInput`、`additionalContext` 组合。没有决定时仍允许独立改参、独立授权反馈或二者组合。异步声明只按 extension/async-hooks 处理，不能改变此门禁。

`updatedInput` MUST 使用当前 stdin 的规范 tool_input 形状，不接受 Provider facade wire、半个对象、默认值补齐或对象合并。

Patch SHALL 要求 file_path 与有序非空 replacements，每项完整含 old_text/new_text/replace_all/line_based；Write SHALL 要求 file_path/content；Exec SHALL 要求 command/workdir/timeout_ms。替换 MUST 经过同能力全部现有 typed input 校验，并保留 invocation ID、Provider call ID、sample/call index、capability、wire kind、workspace 及固定 shell/environment/sandbox/预算策略。updatedInput 内部不得携带权限决定、其他能力或上述身份/执行策略字段。

已有文件的 Patch 替换 MUST 保持来源 facade 的匹配范围。Edit 只能有一个 replacement、line_based=false；apply_patch 只能有 1..1024 个完整 LF 行 replacement、全部 line_based=true/replace_all=false，文本不含 CR 且满足当前行终止符规则。该 profile 从原调用的受控身份派生，不能由 stdout 自报或通过规范中间对象切换。Write content 与根 workdir 的空字符串可以合法，但成员不得缺失。

未知/缺失/重复字段、null、类型错误、尾随 JSON、非 UTF-8、跨能力输入、错误决定组合或仅返回事件名 SHALL 以 hook_output_invalid 阻断，不回退原参数执行。双输出各 16 KiB、stdin 512 KiB、单项 timeout 及每调用同步工具检查共用的 30 秒执行额度 SHALL 保持；超限对象不得截断成可执行参数。

完整 updatedInput 的 canonical bytes SHALL 独立最多 16 KiB，并核对包含身份、反馈和 effect 的完整当前 finished 编码可保存。原始输出、规范参数、后项 stdin、持久化包装与模型/UI 表示 MUST 分别按各自实际转义/framing 后的字节校验；原始输出未超限但规范参数超限属于 hook_output_invalid，不伪报原始流计数。规范等价的替换也必须先通过全部边界验证，不能从 no-op 快速路径绕过。

#### Scenario: Replace a complete command input
- **WHEN** 已信任 Pre 返回完整合法的 command/workdir/timeout_ms
- **THEN** 系统构造同一真实调用的 Exec 检查候选，保留原调用身份；完整 gate 通过前尚未选择 E，也未授权或启动命令

#### Scenario: Replace a complete file input
- **WHEN** 已信任 Pre 返回完整合法的 Write 或规范 Patch 对象
- **THEN** 替换只适用于原能力和单个目标，仍需后续候选、安全与权限检查

#### Scenario: Reject a partial or mixed replacement
- **WHEN** 替换缺失 workdir、timeout_ms、Patch 布尔字段等任一必需成员，或与 deny 混用
- **THEN** 返回 hook_output_invalid，零目标工具执行，没有隐式默认化或合并

#### Scenario: Combine a review request with an effective input
- **WHEN** 同步声明返回 ask、完整 updatedInput 和明确获准的 additionalContext
- **THEN** 下一检查读取已提交的新参数，最终合法候选仍须人审，反馈不提前发送

#### Scenario: Reject conflicting controls atomically
- **WHEN** deny 缺少非空理由、与反馈混用或权限字段被放入 updatedInput
- **THEN** 整项以 hook_output_invalid 阻断，不接纳部分变化、授权或正文

#### Scenario: Reject a changed identity or capability
- **WHEN** 替换携带 call ID、sandbox、Provider 选择或另一能力的字段
- **THEN** 整个替换拒绝，不能通过 Hook 改变调用归属或执行权限

#### Scenario: Preserve output and failure limits
- **WHEN** 输出超过 16 KiB、timeout/取消或 cleanup 不确定与合法 JSON 同时出现
- **THEN** 使用既有更高优先级的故障分类，替换不接纳，截断后的 JSON 不能放行

#### Scenario: Preserve each Patch facade profile
- **WHEN** Edit 提出多个或 line_based=true 的 replacement，或 apply_patch 改为子串、replace_all 或 CR 文本
- **THEN** 返回 hook_output_invalid，即使一般 Patch 输入验证能接受部分形状，也不能切换源调用匹配模式

#### Scenario: Reject canonical expansion beyond the replacement limit
- **WHEN** 原始 stdout 小于 16 KiB，但 HTML/Unicode 等转义使 canonical updatedInput 超过 16 KiB
- **THEN** 以 hook_output_invalid 和 unchanged effect 收口，零目标工具执行，不提高 finished 上限或保存截断对象

#### Scenario: Validate bounds before accepting an equivalent object
- **WHEN** 输出对象等于当前候选，但规范编码超过替换上限
- **THEN** 仍拒绝该 updatedInput；脚本可用合法空输出表示继续，不存在超限 no-op 兼容入口

#### Scenario: Distinguish malformed runner evidence from script output errors
- **WHEN** runner 返回错调用/事件、错 profile 或绕过 parser 的超限 typed 候选
- **THEN** 按 runner 结果错配记录 Hook 不确定并阻止后续副作用，不能把未验证结果视为普通继续

## ADDED Requirements

### Requirement: File creation rewrites preserve the original authority

编辑入口提出的只创建操作 SHALL 按 `fs.write` 和规范 Write 输入参加已有 Pre、PermissionRequest 及适用后置检查。Write 或通配匹配器按原声明顺序各适用一次，更新专属匹配器不作为写入授权。后续匹配、上下文、审批与执行基于同一有效操作。完整的 `file_path` 与 `content` 可按既有规则替换，原生来源、只创建约束、强制人审、调用身份和真实 wire 不可由 Hook 提供、撤销或改变。

改写后 MUST 重新确认目标范围、完整展示、目录和排他条件。声明尝试切换能力、改为覆盖、补丁结构或改变授权时按原无效输出处理，合法改参指向已有目标也不能覆盖。拒绝与不确定状态仍阻断。整批未执行输入不得触发任何工具 Hook。

#### Scenario: Rewrite a proposed creation
- **WHEN** 一次受信的 Write 检查改写添加请求的内容与路径并建议允许
- **THEN** 原生输入不变，后续检查与审批显示真实有效路径及完整内容，仍须人审，仅可排他创建

#### Scenario: Reject promotion to an overwrite
- **WHEN** 改写指向已存在的文件，用户此前已完整阅读并授予 Write 会话许可
- **THEN** 在审批或执行前返回冲突，不读目标正文准备覆盖，不退回原参数
