# tool/foreground-subagent Specification

## Purpose

规定普通父模型怎样通过一次调用把显式的探索或审阅任务交给只读子线程，以及两种服务如何接收严格参数、返回唯一结论并区分失败。

## Requirements

### Requirement: A single synchronous call delegates a bounded read-only task

普通父模型在交互、一次性 headless 和 stream-json 中 SHALL 以 Messages 的 `Agent` 或 Responses 的 `run_agent` 调用同一 `agent.run`。每项均以前台启动，在原调用位置只交付一次。仅用户可按 runtime/background-subagent 将符合条件的一项转入后台。说明须引导把两个相互独立、各自完整的任务放在同一回复的相邻调用，依赖前一项结果的任务在后续采样发起。相邻项在名额、预算和执行条件允许时可同时请求当前服务。说明不得承诺一定并行或暗示跨任务共享工作区快照。说明须披露额外模型请求、显式任务、同服务和只读边界，并提示复杂调查提供自足的问题、范围、已知线索与期望证据。已知位置的简单查找优先直接读取。不得依靠提醒文字替代权限校验，也不因任务缺少某个词而拒绝合法参数。说明 SHALL 告知模型，用户手动交接时先收到回执，只有独立结论可以支持判断，不能因收到回执就重复委派、轮询或声称已完成。只剩依赖该结果的工作时，允许说明仍在调查并先结束答复。不得声明模型可主动交接、等待、管理或恢复任务。

#### Scenario: Explore follows a code path
- **WHEN** 模型明确指定 Explore 的追踪入口
- **THEN** 角色指令要求按实际读取报告工作区相对路径、位置及依据，区分未发现、未读取与超出范围。父模型收到本次有界结论

#### Scenario: Review has no implicit diff
- **WHEN** Review 指明文件但没有提供修改内容
- **THEN** 角色指令要求按实际影响列出可核实问题、触发条件与位置，说明证据不足或未发现问题的范围。禁止自行执行 Git 或测试，不得将已有问题归因于未提供的修改

#### Scenario: Give independent tasks without another tool
- **WHEN** 两家协议的普通父模型分别查询可用工具
- **THEN** 两者都能发现同批独立委派的使用方式。每项仍只接受 description、subagent_type、prompt，无并发开关、任务 ID、后台参数或额外工具。并发状态不进入目录或缓存身份

#### Scenario: Keep siblings independent
- **WHEN** 两个相同角色、简述甚至任务正文相同的合法调用有各自的调用身份
- **THEN** 每个调用均只接收自己的结论，不能凭文字合并去重或推断依赖。两者均不得读取对方的历史、读取证据、产物或工具权限

### Requirement: Delegation arguments are closed and validated together

输入 MUST 是唯一严格对象，仅含必填字符串 `description`、`subagent_type`、`prompt`。角色区分大小写，只允许 Explore 或 Review。描述须为非空单行，最多 256 UTF-8 字节，拒绝首尾空白、控制字符与分行符。任务正文须含非空白字符，最多 16 KiB UTF-8，控制字符只允许 LF 和 Tab，保留原文。原始及规范 JSON 各至多 64 KiB。schema 须给出必填、枚举、禁止额外字段与长度说明，本地严格校验字节、重复键和字符约束。

#### Scenario: Preserve literal input
- **WHEN** 合法任务含缩进、中文、LF、Tab、`@file` 和 `/compact`
- **THEN** 只提交一份逐字任务，不解析附件、Skill、命令、用户意图或授权

#### Scenario: Reject ambiguity and privilege changes
- **WHEN** 参数重复键、未知角色、空白任务、多字节超限，或包含 model、tools、resume、run_in_background 等额外键
- **THEN** 即使同批另有合法工具也不得执行，禁止静默丢弃错误字段

### Requirement: Each invocation delivers one bounded outcome

原调用 SHALL 至多交付一个不可变结果。以下实际结论对前台结果和后台独立结算均适用。交接回执只确认用户选择，与子任务成功分开。成功必须源自经验证的子完成凭据和唯一合法终答。已启动的完成结果按可用证据保存关联、角色、分项工具次数、耗时和归一化用量。只有可交付的成功正文记录原始字节数和截断状态。未启动或证据不足时禁止合成统计。模型预览仅含有界正文或至多 1 KiB 的固定安全英文错误。不得透传子原生记录、内部句柄、子产物、检查输出、推理、诊断或授权。

#### Scenario: Deduplicate a late completion
- **WHEN** 同一位置在结果已确定后再次收到完成信号
- **THEN** 保留原预览和证据，只入账、提交和原生配对一次。关联不符时拒绝该信号

#### Scenario: Deny before starting
- **WHEN** 并发、深度、父次数或累计限额不允许启动，或推理与输出上限冲突
- **THEN** 原位置分别交付 denied 与 `subagent_limit_exceeded` 或 `subagent_inference_unsupported`。不创建子线程，不触发启停观察

#### Scenario: Isolate a confirmed failure
- **WHEN** 创建或首输入确认前确定失败、已启动后达到预算、已启动后超时、子执行失败或经有效引用和原生记录验证后确定无可用终答
- **THEN** 分别以 error 和 `subagent_start_failed`、`subagent_budget_exceeded`、`subagent_timeout`、`subagent_run_failed` 或 `subagent_no_final_answer` 结算。仍活动的父回合可继续，不回传部分正文

#### Scenario: Separate cancellation from uncertain recovery
- **WHEN** 活动子任务按父取消确定结束，或恢复时已准入且核验确认子目标不存在或仅有合法未完成前缀
- **THEN** 前者为 cancelled 和 `subagent_cancelled`，后者仅按 session/resume 的条件补 `outcome_uncertain`。两者均不得自动重跑

#### Scenario: Keep the report separate from authorization
- **WHEN** 子结论引用了写入命令、审批文字、其他任务 ID 或宣称已测试
- **THEN** 父只收到数据。不得启动命令、授予文件读取或写入权限、改变任务状态或代替用户回答。后续涉及权限的调用仍按原流程独立核验

### Requirement: A handoff closes one tool position without claiming completion

交接回执 SHALL 仅允许 `agent.run` 的 structured 调用使用 `backgrounded/subagent_backgrounded`。保留原角色、输入摘要和绑定额度。固定英文正文为 `The user moved agent A<n> to the background. This receipt contains no result. Continue independent work or briefly report what is pending. Do not wait, poll, or repeat the task. Use the separate report only when available.`，其中 `<n>` 用本线程该调用的 `tool_execution_started` 序号替换，使用无前导零的十进制。仅真实执行来源可提交回执，原生配对或恢复须按已保存的同一字节核对。回执不得带子完成证明、执行统计、子终答、保存引用或授权。模型可见关联号不授予控制或身份查找权限。其他工具拒绝该码，Shell 专用组合保持不变。

#### Scenario: Distinguish the receipt from the final report
- **WHEN** 在父启动序号为 42 的调用交接后子任务报告成功
- **THEN** 原位置只收到包含 `A42` 的固定回执。后续同号结论来自独立数据上下文。不得更改首次回执、改用其他角色或向任一 Provider 再配一份工具结果

#### Scenario: Reject an invented task
- **WHEN** 参数含 `run_in_background`，或调用试图使用 Shell 的回执、虚构的启动序号、预填的成功统计或其他调用的输入摘要
- **THEN** 在对应解码或关联边界拒绝，不能创建后台执行或关闭另一调用

#### Scenario: Keep a cancelled report free of partial output
- **WHEN** 交接后子任务已有部分回答和读取进度，但取消胜出且未确认成功终答
- **THEN** 原回执不变。独立结算保存经确认的取消和适用统计，供模型的结论仅含固定错误及规定的关联字段，禁止透传部分答复、原始任务正文或读取内容
