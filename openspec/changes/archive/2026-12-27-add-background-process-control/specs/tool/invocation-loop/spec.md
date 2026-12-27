## MODIFIED Requirements

### Requirement: Command execution is an exclusive durable invocation

`process.exec` SHALL作为`exclusive`屏障参与既有有序多sample循环。Runtime MUST等待前序parallel-read批次及其results durable后才准备命令候选和请求approval；用户对最终候选的单次 allow fact 与 execution started 依次 durable 后才可启动目标进程。命令 result、适用的同步后置终态与预算结清后才可准入后续调用或提交 Provider-native output。前台命令执行不得与 Patch/Write、另一 Exec 或任意后序工具调用重叠。独立异步观察不持有 Exec 屏障，也不得成为启动依据。

恢复 SHALL NOT重新批准或执行命令：ready且没有approval的Exec关闭为`cancelled/session_interrupted_before_approval`；allow fact后没有started的Exec关闭为`cancelled/session_interrupted_before_execution`；started而没有result的Exec关闭为`outcome_uncertain`。每种补偿 MUST占据原call slot并产生匹配Provider output。

仅用户明确接管的本组最后一个 Exec 允许用持久化交接回执关闭工具位置。整组原生输出提交并完成安装后 SHALL 允许后续对话、Read、Glob、Grep、ReadArtifact、Skill、Question 和 Task 按原顺序继续。每个会话只允许一条未结算的后台命令。后续 Patch、Write 或 Exec 必须在检查、准备、取得额度、审批和执行前等待前一命令结算。模型调用的 ready 及组位置可以已确认，等待期间不可越序，允许用户取消等待中的回合，完成后重新检查当前准入条件。

#### Scenario: Enforce an Exec barrier
- **WHEN** 一个Exec位于两个只读批次之间
- **THEN** Runtime等待前序结果durable，取得人审批准并独占执行 Exec，再等待其 result durable 和同步义务结清后准入后序批次

#### Scenario: Recover an accepted command without a result
- **WHEN** journal包含Exec execution started但没有result
- **THEN** resume不创建进程、不请求批准并以`outcome_uncertain`补偿原call slot

#### Scenario: Wait before preparing a second mutation
- **WHEN** 后台命令仍可能修改文件，后续采样顺序为 Read、Write、Grep
- **THEN** 先完成 Read，然后显示等待状态和 `/ps` 入口。结算后重新检查 Write，不提前审批或越过该项执行 Grep

#### Scenario: Leave a cancelled wait without side effects
- **WHEN** 用户中断等待另一轮后台命令的修改请求
- **THEN** 该请求不准备候选、不产生修改，所有已确认但尚未处理的位置按原顺序补齐取消结果和匹配原生输出。已接管的其他轮次命令保持原状态
