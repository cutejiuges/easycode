## MODIFIED Requirements

### Requirement: Foreground delegation occupies an exclusive tool position

`agent.run` SHALL 按 tool/foreground-subagent 暴露为可执行能力。普通父采样允许，无需普通副作用批准，不触发 mutation 工具检查。仅接受当前实际声明的调用。一项或连续两项委派在前台对其他工具形成独占屏障。只有整个工具组仅含一项委派并按 runtime/background-subagent 完成交接时，父回合才可以在该子操作退出前继续。前序调用、结果预算、同步检查和需要等待的后台命令必须先结清。由当前尚未处理的位置起，只允许同一父采样的两个紧邻 Agent 在名额、推理和两种额度均允许时并行。符合条件时两项必须独立推进，其他情形先处理当前单项再判断下一位置。每一批按调用顺序确认 started，完成准入阶段后才能派发。前台等待期间若父取消且无致命故障，当前批次按序结算所选区间内的真实结论及未接收取消，外层只补该区间之后的未执行位置。致命封锁时不补写后缀。批内结果按调用顺序逐项提交已就绪的连续前缀，两项结果及清理和预算全部结清后才可准入后续调用。等待命令与申请普通审批分别判断，离线核验须拒绝仍存在未结算后台命令时的 Agent started。后续独立工具不因普通委派失败而取消。

#### Scenario: Enforce declaration at the batch boundary
- **WHEN** Plan 或子采样发出 Agent、run_agent 或其他未声明能力，且与合法 Read 混合
- **THEN** 整批按未声明工具处理，无准备、批准、执行、子创建或观察副作用。禁止回退到完整父目录

#### Scenario: Respect foreground order
- **WHEN** 同组依次为 Read、Agent、Grep，且先前的后台命令尚未结算
- **THEN** 允许前序 Read 按既有规则执行。Agent 在前序结果提交且命令收口后才保留资源，Grep 等到本位置确定提交和预算结清后才执行

#### Scenario: Keep distinct child reads
- **WHEN** 子模型请求四项允许的读取工具
- **THEN** 使用各自原始定义与相对顺序及同一严格解码规则。内部读批可并发，输出仍按原调用顺序配对。没有动态后缀、Skill、提问、任务或写执行入口

#### Scenario: Interrupt a pending command barrier
- **WHEN** Agent 仍在等待原后台命令结算时用户取消父回合
- **THEN** 不占用子名额，不写 Agent started，不创建子任务。保留已确认的命令回执及其独立收尾，按原序配对取消结果

#### Scenario: Protect a confirmed admission when notification fails
- **WHEN** 父 Agent started 已确认，随后宿主启动投影失败
- **THEN** 已接收的位置仅进行一次取消派发与清理，禁止实际打开子资源、执行后项或补写未确认后缀。重开只从持久前缀处理

#### Scenario: Execute a pair behind the same barrier
- **WHEN** 前一条后台命令尚未结算，本次采样产生 Read、Explore、Review、Write，满足双项预算
- **THEN** Read 可照常执行。两项委派均等待命令和 Read 结清。第一项的模型请求被阻塞时第二项仍能到达服务。第二项先结束也不得提前提交其父结果或开始 Write 的检查与审批

#### Scenario: Finish a pair before taking more work
- **WHEN** 连续四项委派均符合并行条件，第一项已完成而第二项仍在运行
- **THEN** 可见已确认的第一项，第三项和第四项仍等待。第二项结清后才处理下一对。不在采样间、相隔其他工具的委派间或不同批次间重排调用

#### Scenario: Preserve native output pairing
- **WHEN** Messages 或 Responses 中后一项先完成，前一项最终为普通失败
- **THEN** 两个结果都按父调用索引提交一次，各自匹配原 tool_use_id 或 call_id。整组只提交一批原生 outputs。先前的推理、签名、加密内容和消息阶段保持原序，正常执行时待配对完成才允许同轮追加或父续写

#### Scenario: Settle only the unowned suffix after interruption
- **WHEN** 同组为 A、B、C、Write，前两项已同时准入，B 成功并完成清理，A 未结束时父中断
- **THEN** 本批等待 A 并按 A、B 原序交付，保留 B 的成功，外层只为 C 和 Write 补取消。不得重算 B、开启第三项、准备写入、申请审批或再次请求模型

#### Scenario: Reconsider the next position after an unaccepted start
- **WHEN** 两项已保留，首项在 started 接收前到期但父仍可执行，或仅第二项在接收前到期
- **THEN** 前者归还两份未接收保留，当前批次只结算首项，再从下一位置重新判断。后者仅派发首项，按原序结算第二项的未准入取消。不接收的名额都不计入累计次数

## ADDED Requirements

### Requirement: A running investigation blocks conflicting admissions

后台委派未结算时 SHALL 允许原生配对后的后续采样、普通读取、对话与结束。Patch、Write、Exec、MCP 和其他 Agent 仅可先确认模型调用位置，须等本项结算后才能进行候选准备、检查、领取执行额度、申请批准、占用子名额或执行。禁止提前执行受阻位置之后的调用。后台 Shell 反向阻止 Agent 的规则继续成立。结果待进入父上下文不再占执行名额。原有 Question、Task 和 Skill 按各自目录、权限与顺序执行，不自动归为工作区冲突。等待期间前台被中断时从当前未准入位置开始处理取消，不能跳过此位置、误启动新委派或误记正常取消为持久故障。

#### Scenario: Read immediately and wait before a mutation
- **WHEN** 父收到交接回执并在后续采样要求 Read、Write、Grep
- **THEN** Read 可以完成。后台结算前不启动 Write 的检查或审批，也不越过它执行 Grep。结算后独立校验读证据和权限，子读取不能授权覆盖。父自己的已确认完整读取仍适用原证据规则。后台命令导致的失效条件不扩展到只读委派。

#### Scenario: Preserve cancellation of a waiting suffix
- **WHEN** 后续回合的 Agent 正在等原调查结束，此时取消该回合
- **THEN** 不占新子名额，原顺序补齐未执行位置，旧调查继续执行。不得取消另一回合或把新 Agent 直接转为后台

#### Scenario: Wait at a later exclusive position
- **WHEN** 交接后父依次请求 Task、Question、Exec，用户仍在答题时子操作已结束
- **THEN** Task 和 Question 不需等待委派结算。不得在问卷准入和结果之间插入独立结算。问卷结束后在合法位置先结算，才可以处理 Exec 的执行检查和审批
