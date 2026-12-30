# tool/invocation-loop Specification

## Purpose

定义首个可恢复 Tool Loop 的目录、调用、持久化与多次采样行为，使模型能够安全调用真实能力，同时保持 Provider 原生历史、Session ledger、取消和崩溃恢复的一致性。

## Requirements

### Requirement: Tool catalog snapshots are deterministic and executable

每次普通 Provider sample SHALL 使用从当前完整工具注册目录派生的不可变声明快照。快照按回合捕获的模式筛选同一套当前定义，实际请求编译与流式参数解码 SHALL 使用同一冻结快照。完整目录中每个 facade MUST 为每个已支持的输入语义唯一绑定一项当前、已注册且可执行的 capability、强类型 input/result、Provider facade及其wire kind、validator、policy、适用的 sandbox planner、executor 和结果 renderer；系统 MUST NOT 暴露缺少任一真实消费者的 schema或freeform定义，也 MUST NOT 通过 input revision、result codec revision 或版本后缀类型选择实现。

文件编辑入口的声明仍按 `fs.patch` 固定排序；仅在同一快照声明 `fs.write` 时可同时公开只创建语义。两种操作的能力选择须在解释完整输入后唯一确定，缺失任一必要绑定不能声明该组合。

当前注册目录的内置分区 SHALL 恰好包含 `fs.read`、`fs.glob`、`fs.grep`、`fs.patch`、`fs.write`、`process.exec`、`artifact.read`、`skill.read`、`user.question`、`task.progress` 与 `agent.run`。Anthropic SHALL 将 patch/command 分别暴露为 structured `Edit`/`Bash`，OpenAI SHALL 将同一 patch/command 能力分别暴露为 custom freeform `apply_patch` 与 structured `exec_command`。内置 facade 按稳定 capability ID、wire kind 与 facade name 确定性排序。snapshot SHALL 具有非空内容派生 source revision、canonical definition bytes 和 fingerprint；调用方修改 getter 返回值不得改变 snapshot。时间戳、cwd、Session/thread/turn identity、随机 invocation/approval ID、权限临时状态、base evidence、diff、命令环境实际值和文件系统枚举顺序 MUST NOT 进入 definition bytes 或 fingerprint。

父线程普通模式（含两个 headless 入口）SHALL 声明完整十一项内置能力。仅获准的 macOS 交互普通采样可以在末尾追加本次已共享的 `mcp.call` 入口，按原始服务名、工具名字节序排列，按原始身份、facade 和执行绑定分别查找。每个调用只能对应一个已声明定义，允许多个工具具有同一 MCP capability。动态调用 SHALL 按原采样已选 facade 的身份和 wire 找到不可变校验证据，不能只把 capability 传给通用解码器。未选条目不是声明，发现表不能作为兜底。TUI Plan Mode SHALL 恰好声明 `fs.read`、`fs.glob`、`fs.grep`、`artifact.read`、`skill.read`、`user.question` 与 `task.progress`。前台子线程仅声明 `fs.read`、`fs.glob`、`fs.grep` 和 `artifact.read`。各角色和模式下同一能力的 facade 名称、wire kind、schema、description、服务端 schema 模式及本地参数与结果约束 SHALL 相同。声明快照的 canonical bytes、source revision 与 fingerprint MUST 对应实际声明的定义及顺序，同一目录在相同输入下可重现，声明变化须反映到普通及适用的规划模式指纹。模式筛选只适用于当次采样，子线程的恢复与原生历史核验 SHALL 始终限制在四项读取能力内。父 Session 恢复及原生历史核验 SHALL 使用完整当前内置分区及各次 MCP 调用的冻结证据并保留先前全部已提交的调用与结果。

两个 Provider SHALL 都以 structured Write 暴露 fs.write。Write 的 request、strict decoder、native restore、result codec、候选、policy、executor 和审批展示缺一不可；创建/覆盖证据和 Read observation MUST NOT 进入稳定 definition bytes。

#### Scenario: Build the same catalog twice
- **WHEN** 两次使用相同 Skill、Read、ReadArtifact、Glob、Grep、Write、Edit、apply_patch、Bash和exec_command描述与定义创建catalog snapshot
- **THEN** facade顺序、wire kind、canonical bytes、source revision和fingerprint完全相同

#### Scenario: Reject a facade without an executor
- **WHEN** catalog尝试注册只有schema或freeform描述而没有匹配executor、validator、policy、sandbox planner或result renderer的facade
- **THEN** snapshot构造失败且该facade不会出现在任一Provider请求中

#### Scenario: Expose the complete current catalog
- **WHEN** Runtime 在没有共享 MCP 工具时编译普通模式的 Provider 请求
- **THEN** catalog只声明Read、ReadArtifact、Glob、Grep、Write、对应Provider的Edit或apply_patch以及Bash或exec_command，额外声明 structured Skill、对应 Provider 的 structured 提问、任务进度和委派 facade，不声明MCP、后台进程或write_stdin

#### Scenario: Expose the complete read-only catalog
- **WHEN** 将当前catalog中的只读子集投影给审计或测试
- **THEN** 该子集仍恰好包含Read、ReadArtifact、Glob、Grep、Skill，Patch、Write、Exec、Question、Task 与 Agent 作为独立 exclusive 能力存在且不冒充只读工具

#### Scenario: Expose only current contracts
- **WHEN** 将当前catalog与早期开发期catalog比较
- **THEN** 当前唯一内置分区包含十一项能力，Plan Mode 从中派生声明快照，系统不保留旧 catalog、旧 schema 或兼容分支

#### Scenario: Expose Provider-specific mutation wire
- **WHEN** 分别读取 Anthropic 与 OpenAI 的普通模式声明快照
- **THEN** 两者分别路由到相同`fs.patch`与`process.exec`能力，但保持各自Edit/apply_patch与Bash/exec_command facade及wire

#### Scenario: Expose only Read
- **WHEN** 将当前catalog与最早只暴露Read的开发期catalog比较
- **THEN** 当前唯一内置分区包含 Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question 与 Task，系统不保留旧 catalog 分支

#### Scenario: Expose Provider-specific patch wire
- **WHEN** 分别读取 Anthropic 与 OpenAI 的普通模式声明快照
- **THEN** 两者都路由到`fs.patch`，但Anthropic使用structured JSON而OpenAI使用custom freeform定义

#### Scenario: Expose structured Write beside native Patch
- **WHEN** 获取两家完整当前 catalog
- **THEN** 两者均有 structured Write，OpenAI 同时保留一个 custom apply_patch
- **THEN** Write 定义顺序与 fingerprint 不受目标存在性和 Read 证据变化影响

两家 Provider SHALL 使用 structured ReadArtifact 暴露 artifact.read；保存路径、ID、计数、动态配额使用量 MUST NOT 进入 catalog definition 或 fingerprint。

#### Scenario: Expose executable artifact reading
- **WHEN** 构造两家 Provider 的普通模式声明快照
- **THEN** 内置分区恰好十一项能力，ReadArtifact 具有完整 request、reducer、native restore、policy、executor 和 result codec

两家 Provider SHALL 以 structured Skill 暴露 skill.read，具备完整读取、validator、policy、来源范围约束、renderer 与恢复实现。目录为空仍保留真实 executor，未知名称返回安全错误，不暴露未来来源能力。

#### Scenario: Expose executable Skill loading
- **WHEN** 两家 Provider 构造普通模式声明快照
- **THEN** 内置分区均恰好十一项能力，Skill 的主文档与资源分支都有 typed input/result，定义不包含实际目录正文或绝对路径

user.question SHALL 具有完整 typed input/result、strict decoder、policy、实际交互执行消费者、renderer 和 native restore。Anthropic facade 为 AskUserQuestion，OpenAI facade 为 request_user_input，均为 structured wire。该能力不操作文件、进程或网络，不生成虚构 sandbox 候选或副作用批准；无交互宿主由真实执行路径返回配对不可用结果。目录定义中不得出现动态题目、回答、请求身份、结果余额或 UI 状态。

#### Scenario: Expose executable user questions
- **WHEN** 两家 Provider 构造完整当前 catalog
- **THEN** 内置分区均恰好十一项真实能力，提问 facade 按既有规则排序，不能只提供 schema 而没有交互、拒绝及恢复消费者

#### Scenario: Keep the read-only subset precise
- **WHEN** 检查可并行读取子集
- **THEN** 仍为 Read、Glob、Grep、ReadArtifact、Skill，提问不因没有文件写入而被放入并行读批次

`task.progress` SHALL 是当前真实内置能力之一，Anthropic facade 为 structured `TodoWrite`，OpenAI facade 为 structured `update_plan`。两家 SHALL 使用各自严格参数契约并归一化为同一有界完整清单替换；schema、decoder、validator、结果消费者、展示、持久化及恢复缺一不可。任务能力为无需普通副作用批准的 exclusive 调度屏障，不冒充并行读取或文件写入，不触发 PreToolUse/PostToolUse/PostToolUseFailure。任务标签、activeForm、状态、说明、来源身份与当前清单 MUST NOT 进入静态定义或 catalog fingerprint。

#### Scenario: Expose Provider-specific task progress facades
- **WHEN** 读取两家完整当前 catalog
- **THEN** 内置分区恰好十一项真实能力，Anthropic 声明 TodoWrite，OpenAI 声明 update_plan，二者映射 task.progress
- **THEN** 改变当前任务清单不改变定义 bytes、source revision 或 fingerprint，五项并行只读子集保持不变


每个 facade SHALL 具有固定且强类型的服务端 schema 模式，参与不可变 catalog 的 canonical definition、source revision/fingerprint 与实际 Provider 请求属性证据。Responses function 的显式模式 MUST 与完整 schema 一致。任何层级有可省略成员且不接受 null 时保留可省略语义，显式编译 `strict:false`。只有所有对象均明确禁止额外成员、全部属性均必需且符合当前严格子集时才可声明 `strict:true`。不会因工具输入带可选值而改变声明。custom apply_patch 与 Anthropic 不带该字段。显式 false 必须在序列化中保留，不使用零值省略或服务端默认代替；本地 strict decoder/validator 不因该模式降低要求。服务端模式不属于领域 TaskUpdate 或动态任务状态，不能在请求编译时按字段猜测或只特判名称而让 catalog 证据遗漏策略。

任务工具的原生参数 SHALL 以显式 Provider family/facade profile 进入工具层封闭 TaskInput，持有纯规范领域 TaskUpdate；ready、result 和 native restore evidence SHALL 验证该映射。profile 不存入领域值、当前三态、checkpoint 或 tasks.snapshot，也不得作为版本/历史 reader 分派。静态 description 必须完整披露 tool/task-progress 的数量、UTF-8 字节、原始/规范编码、唯一性、状态、完整替换、清除、跨回合及验证证据边界；schema 字符 maxLength 不能代替 UTF-8 bytes 校验。

#### Scenario: Preserve the explicit nonstrict server mode for update_plan only
- **WHEN** 对照同一 task.progress 能力的 update_plan 和 TodoWrite 两个原生入口
- **THEN** 仅前者显式传 `strict:false`，后者不带此字段。前者允许省略 explanation 且不接受 null，其他能力的模式由各自定义决定

#### Scenario: Preserve explicit modes for all function tools including update_plan
- **WHEN** 两家实际请求编译完整十一项内置能力目录
- **THEN** Responses 的 Read、Glob、Grep、ReadArtifact、Skill、exec_command 与 update_plan 显式 `strict:false`，Write、request_user_input 与 run_agent 显式 `strict:true`。custom 与 Anthropic 不带该字段。同一模式进入目录和实际请求属性证据

#### Scenario: Reject a facade mode omitted from catalog identity
- **WHEN** facade schema 模式变化但 catalog canonical definition、source revision 或 fingerprint 没有对应变化
- **THEN** 当前目录验证或相应回归断言失败，不让请求编译器与目录证据各自维护矛盾定义

#### Scenario: Validate actual first request definitions before emitting fixtures
- **WHEN** 两家真实 CLI 连接本地协议验证服务并发送首个请求
- **THEN** 服务先核对真实 schema/description、全体入口及嵌套对象与模式的一致性，再决定是否返回 SSE。错误定义不能借预置成功响应通过验收

#### Scenario: Advertise the seven planning facades without changing their contracts
- **WHEN** Anthropic 与 OpenAI 分别编译同一已冻结 Plan Mode 回合的普通采样请求
- **THEN** 两者都只声明 Read、Glob、Grep、ReadArtifact、Skill 及各自现有的 AskUserQuestion 和 TodoWrite，或 request_user_input 和 update_plan，沿用各自参数、wire 和本地验证规则
- **THEN** 共同 facade 与默认模式保持相同定义和相对顺序，OpenAI update_plan 保留显式 strict:false，规划快照的定义证据与请求中的七项声明一致

#### Scenario: Keep history independent of advertised tools
- **WHEN** 同一会话已在普通模式提交文件修改或命令调用及配对原生输出，随后在 Plan Mode 续写或退出后重新装载该会话
- **THEN** 当前声明的筛选只影响新采样准入，已经提交的历史调用和配对输出保留完整内容与顺序，恢复按完整内置分区及已有 MCP 证据验证

#### Scenario: Append distinct executable entries without disturbing builtins
- **WHEN** 同一服务两个工具和另一服务一个工具在不同顺序下完成共享
- **THEN** 两家均先保留相同内置声明再附加三项确定性定义，调用按原身份找到各自绑定，Plan 和 headless 均无动态入口

#### Scenario: Use a specific facade for each dynamic invocation
- **WHEN** 同一服务的两个已选工具同属 mcp.call 但入参约束不同，第三个只在本地可见
- **THEN** 各自仅接受对应约束。互换参数不合法时整批失败，未选工具不能借相同能力进入 ready、审批或执行

### Requirement: Completed samples produce typed ready calls

Provider completed sample SHALL 将原生 native commit、normalized usage 与按模型 item 顺序排列的 ready calls 作为一个不可分割的 prepared value 交给 Runtime。每个 ready call MUST 包含合法 Provider call ID、非空 facade identity、已解析 capability 以及 `ReadInput`、`GlobInput`、`GrepInput`、`PatchInput`、`WriteInput`、`ExecInput`、`ReadArtifactInput`、`SkillInput`、`QuestionInput`、任务进度更新、前台委派或选定的 MCP 调用封闭联合中的恰好一种输入；核心导出边界 MUST NOT 接受或返回 `any`、无约束动态 map 或 input revision router。

Anthropic patch与command参数必须由完整structured JSON strict decode；OpenAI patch输入必须由完整custom freeform parser消费，command参数必须由完整structured JSON strict decode。参数delta、未闭合原生item、未在当前回合的采样快照声明的工具、重复Provider call ID、capability与typed input不匹配、未知字段、尾随JSON/patch文本、未支持操作或超限输入 MUST 使sample失败，不得产生ready call、native commit、sample usage、approval或工具I/O。

Write SHALL 只由完整 structured JSON strict decode 产生 ready call；调用不得被转换成 Patch replacement 或 shell 命令。

#### Scenario: Prepare ordered heterogeneous calls
- **WHEN** Provider sample依次完成合法的Glob、Grep、Read、Patch与Exec调用
- **THEN** prepared sample同时包含对应原生calls、normalized usage和五个匹配的typed ready calls
- **THEN** ready calls的位置与原生模型调用顺序一致

#### Scenario: Prepare an ordered Read call
- **WHEN** Provider sample完成一个参数合法的Read调用
- **THEN** prepared sample同时包含对应原生call、normalized usage和一个typed Read ready call

#### Scenario: Prepare Provider-specific patch input
- **WHEN** Anthropic完成structured Edit或OpenAI完成custom apply_patch
- **THEN** 两条wire分别产生匹配同一`fs.patch`能力的typed Patch ready call

#### Scenario: Prepare Provider-specific command input
- **WHEN** Anthropic完成structured Bash或OpenAI完成structured exec_command
- **THEN** 两条wire分别产生匹配同一`process.exec`能力的typed Exec ready call

#### Scenario: Reject partial arguments
- **WHEN** stream在任一搜索、读取、patch或command参数尚未完整时结束，或参数无法strict decode
- **THEN** sample以协议错误失败，Session不写入成功sample facts且所有executor调用次数为零

#### Scenario: Reject an unadvertised tool
- **WHEN** Provider返回当前冻结声明快照中不存在的工具名称或不匹配的 wire kind
- **THEN** sample失败且系统不按名称猜测executor或降级到通用JSON/freeform工具

#### Scenario: Reject partial Write content
- **WHEN** stream 在 Write content 尚未闭合或合法解码前结束
- **THEN** 整个 sample 失败，零候选读取、零 approval、零文件写入

#### Scenario: Decode a complete artifact call
- **WHEN** Provider 完成包含 ReadArtifact 的 sample
- **THEN** 完整参数以唯一 typed input 验证，未 ready 前不打开输出文件

SkillInput SHALL 是主文档加载与资源读取的封闭联合；skill 必填，args/resource 互斥，所有字段 strict decode。

#### Scenario: Reject an ambiguous Skill call
- **WHEN** Skill 同时提供 args 与 resource、重复键、未知字段或不完整参数
- **THEN** sample 失败且 Skill 读取次数为零

TodoWrite 与 update_plan SHALL 仅在完整 sample 通过各自 strict decoder 后产生 typed 任务调用；不得将两家字段混用、透传未知字段或以文字、Bash、用户输入代替任务调用。两家均支持至多 20 项、pending/in_progress/completed、至多一个 in_progress、完整替换与显式空数组清空；其余文本与字节约束遵循 tool/task-progress。状态回退是合法显式替换，重复标签或多个进行中不是合法更新。

#### Scenario: Decode both task facades strictly
- **WHEN** Anthropic 返回合法 TodoWrite，或 OpenAI 返回合法 update_plan
- **THEN** prepared sample 包含原生调用、usage 与同一 task.progress 能力的完整 typed ready call，顺序不变

#### Scenario: Reject a mixed or invalid task update
- **WHEN** 任务参数混用两家字段、重复标签、超过二十项、含两个 in_progress、未知字段或超出文本/编码上限
- **THEN** sample 失败，零成功 native/usage/ready facts，当前任务清单不变


任务参数解码 SHALL 按不可变 catalog 绑定的 family/profile 执行，不根据参数中出现 todos、plan 或其他字段猜测来源。工具层封闭 TaskInput 的 profile 校验与纯领域 TaskUpdate 的公共约束分别执行，非法 wire shape 使当前整个 sample 失败，不制造部分 ready、成功任务结果或新的清单。

#### Scenario: Reject mixed task arguments without profile guessing
- **WHEN** 已绑定 TodoWrite 的调用携带 plan/explanation，或已绑定 update_plan 的调用携带 activeForm/todos
- **THEN** 显式匹配的 facade decoder 拒绝整个 sample，不尝试另一 facade、不产生任何可执行 ready 或副作用

Runtime SHALL 在整个调用采样的 native commit、usage 和 ready 同批持久化前，按与声明快照相同的模式准入规则核验全部 typed ready calls。任一个调用违反 Plan Mode 的白名单时，整个采样 MUST 失败关闭。该采样 SHALL 无已提交的 native commit、usage 或 ready facts，无配对的虚构拒绝结果，无工具准备、审批、工具 Hook 或工具 I/O。此前已提交的调用和输出 SHALL 保持有效。

#### Scenario: Reject an unadvertised mutation before any member of the planning sample runs
- **WHEN** Plan Mode 中同一个 sample 同时返回合法 Read 和未声明的 Edit/apply_patch、Write 或 Bash/exec_command，即使该操作已获会话级权限或命中工具 Hook
- **THEN** 整个采样失败，所有调用均不产生已提交的 native/usage/ready facts、工具候选、审批、工具 Hook、结果或 I/O，先前采样的已提交事实仍可读取和恢复

#### Scenario: Reject a typed mutation at Runtime admission
- **WHEN** Provider 适配器向 Runtime 交付了含完整 typed Patch、Write 或 Exec 的 Plan Mode prepared sample
- **THEN** 与该回合声明相同的准入规则在持久化前拒绝整个采样，无法通过完整注册目录或既有授权绕过

### Requirement: Durable sample facts precede tool execution

Runtime MUST 在任何工具I/O前，将当前sample的Provider-native commit、sample usage与全部`tool_call_ready` facts作为同一Session batch成功`Sync`，随后执行prepared sample finalizer。每个ready fact SHALL分配全局唯一、格式可验证的EasyCode invocation ID，并保存Provider call ID、sample index、call index、capability和匹配的完整typed input；不得保存或分派capability/input revision。

patch候选准备所需的文件读取只能发生在ready batch durable与finalizer成功之后。任何patch写入还必须等待匹配candidate fingerprint的allow fact与`tool_execution_started`依次durable。batch构造、append、Sync或finalizer失败 MUST 使turn进入失败或poisoned状态，且不得调用任何executor。sample成功durable后，网络重连、UI重连和重复Runtime消费不得创建新的invocation ID、approval identity或重复执行。

Write 的目标/目录检查与候选读取 SHALL 遵循上述 Patch 的 ready durable/finalizer 边界；Write 的任何暂存文件/目录创建和发布 MUST 等待 matching allow 与 execution_started 依次 durable。

#### Scenario: Fail before executor admission
- **WHEN** 含任意调用的sample无法durable写入native commit、usage与全部ready facts
- **THEN** Runtime产生唯一失败终态且所有候选准备和executor调用次数为零

#### Scenario: Persist all calls atomically
- **WHEN** 一个sample按顺序包含Glob、Patch与Read
- **THEN** native commit、sample usage和三个ready facts在同一committed batch中获得连续seq
- **THEN** 任一记录缺失时整个batch都不能成为可恢复事实

#### Scenario: Read patch evidence only after readiness is durable
- **WHEN** patch sample的ready batch和finalizer成功
- **THEN** Runtime才可安全读取目标生成candidate与diff，但仍不得修改目标

#### Scenario: Persist before creating any directory
- **WHEN** Write 指向不存在的目录链
- **THEN** ready 前零文件读取，allow 与 started durable 前零暂存或正式目录创建

任务进度执行与其他能力一样 MUST 等待整个 ready batch 成功 Sync/finalize；只有 ready 或 started facts 不得使任务列表生效。任务执行器只计算并验证候选结果；其成功 result 在独立提交边界确定 Sync 前，宿主清单、后续请求来源与可见成功通知 MUST 仍使用旧状态。

#### Scenario: Fail a task ready batch without applying progress
- **WHEN** 含任务更新的 sample 无法成功 Sync，或 prepared sample finalize 失败
- **THEN** 任务执行器不接收调用，清单及其来源保持旧值，不发布任务更新成功

### Requirement: Tool turns use a bounded ordered multi-sample loop

一个用户turn SHALL支持最多16个Provider samples和累计最多64个tool calls。completed sample 不含 tool calls 时 SHALL 在 Stop 或最终提交前按 extension/async-hooks 判断本轮唯一一次异步上下文续轮机会。仅在已有合格上下文且预算和预检均允许时同批提交 sample、usage 与异步上下文并继续，不领取 steering、不占用 Stop 续轮额度。其余情况按原完成边界处理，无同步 Stop 时沿原路径结束，有同步 Stop 时先保存 sample/usage/plan，检查通过才完成，正常授权阻断则按 Stop 契约继续同 turn。含可执行 calls 时，Scheduler SHALL按call index把连续`parallel_read`调用组成最大8并发的批次，每个 `exclusive` Patch、Write、Exec、Question、Task 或 MCP 调用单独作为前后屏障。对于 Agent，仅允许本规格定义的相邻委派共享同一个前后屏障。Runtime SHALL在到达每个调用或批次时完成其policy；Patch候选准备和所需approval只能在其前序批次结果durable后发生，matching decision收口后才可越过该屏障。结果收集到固定call slot并按call index durable提交全部results和匹配Provider-native outputs，outputs durable后才可开始下一sample。

当前Read、Glob、Grep、ReadArtifact、Skill属于`parallel_read`，Patch、Write、Exec、Question、Task、Agent 与 MCP 属于 `exclusive`。同一屏障内的一对 Agent 仍各占一个调用位置，不占用普通 `parallel_read` 的执行位置。单个调用的普通执行错误、拒绝、冲突或无匹配结果不得取消independent sibling；`abort`、turn取消或poisoned状态按取消契约收口。同组工具完成顺序、approval 响应时间和实际执行时间不得改变工具事实的相对顺序和 Provider output 顺序。对相同准入及冻结结果，通知到达先后不得改变 preview bytes。同一已提交历史与相同请求配置对应的后续请求保持一致。并行委派的真实用量补差可改变尚未准入的采样，不要求不同执行结论产生相同预览。超过sample/call上限 SHALL以稳定英文`tool_loop_limit_exceeded`失败，并且已经durable的sample、approval、ledger和outputs不得被删除或改写。

本条的 exclusive 屏障和串行审批语义 SHALL 同样适用于 Write；不能将非 Patch 调用默认视作 parallel_read。

Patch、Write、Exec SHALL 在前序批次结果已提交且预算已结清后，按同一操作快照匹配工具 Hook。单个事件的同步与异步匹配合计最多 8 项，超出时不得截取前八项执行。包含同步控制项的超限组以 hook_match_limit 阻断本次调用。全部异步的超限组跳过并报告安全诊断，交互式调用仍按原权限流程处理。headless 继续按 tool/approval 在候选前拒绝匹配的 mutation，不因跳过后台派发而放行。单次同步门禁拒绝、普通检查错误或超限只影响原 call slot，后序独立调用仍按原序处理。取消、abort、无法确认清理或持久化、已 poisoned 等致命状态按现有规则停止后续准入。只读调用、Question、Task、Agent 和 MCP 不触发工具 Hook。无匹配时保留该回合模式的目录、调度与 facade 契约。

适用工具 Hook 的 exclusive 屏障内 SHALL 先冻结匹配的同步 PreToolUse 计划并依序完成门禁，随后冻结同步后置计划及审查信任，再按最终有效输入准备候选和判定权限。只有真实 ask 才运行 PermissionRequest，同步裁决完成后仅在仍需人审时发布普通审批。所有同步检查的计划、信任、执行和结果都不得越过前序结果或与后序工具重叠。同步 Pre、PermissionRequest 与实际选中的同步后置分支共用原调用 30 秒检查执行额度。

真实工具结果 MUST 先冻结并成功 Sync。依实际执行准入及结果，成功时选择 PostToolUse，确定 error 或 conflict 时选择 PostToolUseFailure，其他结果不选择后置执行。存在同步后置计划时，包括分支未匹配在内均须按所选路由收口。同步后置终态或调用预算票据尚未关闭时，后序工具、整组 native outputs、steering 与下一 sample MUST 继续等待。普通后置检查失败不改写原结果、不取消独立调用，可继续下一项。未开始的后缀用明确 skipped/cancelled 状态收口，不伪造超时运行。

异步观察 SHALL 只在对应事件的真实触发点派发，遵循 extension/async-hooks 的独立准入与清理。已接纳的后台任务可与后续工具或采样重叠，不延长同步屏障、不争用已冻结的调用预算。后台结果不得改写参数、权限、后置选择、已提交结果或配对 output，不得把后台进程视作新的模型工具调用。

#### Scenario: Complete a two-sample search turn
- **WHEN** 首个sample请求Glob与Grep，结果提交后第二个sample返回最终文本且不再调用工具
- **THEN** turn只产生一个开始和一个成功终态，并在两次sample之间保持合法native call/output顺序

#### Scenario: Complete a two-sample Read turn
- **WHEN** 首个sample请求Read，结果提交后第二个sample返回最终文本且不再调用工具
- **THEN** turn只产生一个开始和一个成功终态，并保持合法native call/output顺序

#### Scenario: Complete an approved patch turn
- **WHEN** 首个sample请求Patch，用户批准且结果提交后第二个sample返回最终文本
- **THEN** turn只产生一个开始和一个成功终态，并保持合法native patch call/output顺序

#### Scenario: Execute multiple calls with an exclusive barrier
- **WHEN** 同一sample依次产生Read、Grep、Patch与Read calls
- **THEN** 前两个只读调用可并行，Patch独占，最后一个Read等待Patch完成
- **THEN** results与outputs始终按原index提交

#### Scenario: Execute multiple calls sequentially
- **WHEN** 同一sample产生两个Read calls
- **THEN** 两个调用在同一parallel-read批次按call index完成durable admission，执行可以重叠但results与outputs始终按原index提交

#### Scenario: Preserve call order across parallel completion
- **WHEN** 同一只读批次的call 0执行较慢而call 1先完成
- **THEN** result facts与Provider outputs仍按call 0、call 1顺序提交
- **THEN** 并行完成时间不进入durable metadata或模型preview

#### Scenario: Bound worker concurrency
- **WHEN** 同一连续批次包含超过八个合法`parallel_read` calls
- **THEN** 任意时刻至多八个executor正在运行，全部结果仍占据其原始call slot

#### Scenario: Stop an infinite tool loop
- **WHEN** 模型持续请求工具并达到sample或call上限
- **THEN** Runtime不发起超限sample或invocation，并以`tool_loop_limit_exceeded`durable收口turn

#### Scenario: Order Write between read and Patch calls
- **WHEN** 同一 sample 依次产生 Read、Write、Patch、Grep
- **THEN** Write 与 Patch 各自独占且按 index 串行处理，所有 results/outputs 保持原顺序
- **THEN** Write 若缺少先前已提交输出的完整 Read 证据，则在自己 slot 返回错误，不冒用本 sample 的 Read

#### Scenario: Order mixed artifact reads
- **WHEN** ReadArtifact、Exec、ReadArtifact 按此顺序 ready
- **THEN** 后一个读取等待 exclusive Exec 结果，所有 result/native output 按原 call index 提交

自动追加安全点 SHALL 在整组 results 与匹配 native outputs 均 durable/finalize 后、首个整批未执行的输出同样闭合且允许纠错后，或无 calls sample 的 Stop continued 冻结决定已闭合且下一 sample 仍有余量后开放。前两者要求工具 outputs，不为后者伪造调用或结果。上述安全点均由原唯一输入 owner 尝试领取一次队首连续 auto，允许空前缀，保持 strict-next 屏障；取消、poison、无采样余量或已选择结束 turn 的最终决定后不得领取。输入提交不占用 sample、不重置 16/64 上限及工具结果预算，不改变工具执行权限与 pairing。Stop 通过或终止拒绝后未续轮的队列仍等待后续 turn；无 calls sample/plan 已保存本身不表示已选择成功终态。

#### Scenario: Consume steering after complete outputs
- **WHEN** 并行调用乱序完成且存在排队自动输入
- **THEN** 全部结果仍按原 call index 提交，outputs 成功后才可提交追加输入并开始下一 sample

#### Scenario: Leave late input for the next turn
- **WHEN** 无 calls sample 已选择提交结束 turn 的最终 terminal（含 Stop 通过或终止拒绝）后输入到达
- **THEN** 当前 turn 正常完成，输入保留 FIFO 等待新 turn

Runtime SHALL 在同一 turn owner 持有 tool/result-budget 的纯内存账本，sample 512 KiB、turn 2 MiB，按调用 index 最终分配而非 worker 完成时间。每个当前及后续允许调用保留 1 KiB 安全结果空间，已冻结实际 preview bytes 扣账。steering 不重置额度；只读 worker 返回有界执行材料，由 owner 按序 finalization、result Sync 和 native outputs 提交；exclusive 屏障前不得延迟前序 result durable。

#### Scenario: Do not replenish budget with steering
- **WHEN** 同轮用户追加输入在 outputs 安全点提交
- **THEN** 后续 sample 继续使用同一 turn 剩余额度，16/64 上限和权限不改变

#### Scenario: Stop admission when turn body budget is exhausted
- **WHEN** turn 除安全结果预留外已无正文额度
- **THEN** 不再创建新审批或准入 executor；accepted 调用仍执行并清理一次，未 accepted ready 获得 result_budget_exceeded 配对；当前 outputs 完成后以 tool_result_budget_exceeded 失败收口且不领取 steer

提问 exclusive 屏障 SHALL 仅约束调度；是否需要副作用审批必须独立判定。前序结果 durable 后才可准入提问，完整回答或跳过结果 durable 后才能准入后序调用；只有整组 matching outputs durable/finalize 后才开放 steering 和下一 sample。提问计入原有 16 samples/64 calls 上限；不新增执行循环或重置预算。

#### Scenario: Preserve a question barrier
- **WHEN** sample 按 Read、Question、Write、Question 排列
- **THEN** 两个问题逐个处理且不重叠，Write 仍需单独批准，所有结果和 outputs 保持原 index

#### Scenario: Keep a hook inside the exclusive barrier
- **WHEN** 调用组为 Read、Write、Read，Write 命中同步检查
- **THEN** 前序 Read result durable 后才可写 Hook plan；Write result durable 前后序 Read 不开始
- **THEN** Hook 阻断不会创建额外模型 tool call，普通 denied/error 不取消后序独立调用

#### Scenario: Never hook a parallel read
- **WHEN** 同一 sample 包含 Read、Glob、Grep、Skill 或 ReadArtifact
- **THEN** 它们保持原并发与来源规则，工具 Hook 计划和进程启动次数为零

#### Scenario: Hold the barrier after a successful result
- **WHEN** Read、Write、Read 依次 ready，Write 已保存 success 且同步 Post 仍运行
- **THEN** 后序 Read、native outputs 和 steering 均不开始，检查收口后仍按原 index 继续

#### Scenario: Preserve success after a failed check
- **WHEN** Write 成功后 Post 普通非零退出或输出无效
- **THEN** 只记录检查失败，原 result/status/code 不变且后序独立调用可继续

#### Scenario: Skip post processing for a declined operation
- **WHEN** 只规划同步 PostToolUse 成功分支的调用被普通审批拒绝或 executor 返回 conflict
- **THEN** 成功分支零进程，计划按 none 或未匹配的 failure 明确 skipped，再允许后序工具继续

#### Scenario: Finish a post phase without running its suffix
- **WHEN** 成功调用的同步前置检查已经消耗全部共用检查预算，已规划同步后置且没有其他必须运行的审批脚本
- **THEN** 后置零 started/finished，以 hook_execution_budget_exhausted 记录未启动后缀并关闭预算 ticket，原成功保留

#### Scenario: Publish only durable post details
- **WHEN** 同步 Post plan/started/finished/terminal 批次成功 Sync 并安装查询快照
- **THEN** 发布匹配 invocation/event/plan 和递增 detail_sequence 的进程内更新；失败 Sync 不发布，headless 校验后忽略且外部协议不扩张

#### Scenario: Count mixed matches before starting a tool
- **WHEN** 同组首个 Write 在 PreToolUse 下命中五条同步与四条异步声明，后项为独立 Read
- **THEN** Write 得到唯一 hook_match_limit 结果，该事件零派发，Write 零执行。Read 可继续，两个原生输出按原序提交

#### Scenario: Skip a group of excess observers without granting permission
- **WHEN** 同一 Exec 仅匹配九条异步 PreToolUse 声明
- **THEN** 不执行该组任何脚本。交互式宿主仍须逐次人审，headless 仍拒绝且不准备候选

#### Scenario: Allow background work past a completed barrier
- **WHEN** Write 的同步义务已全部结清，异步 Post 仍在运行，后序 Read 已就绪
- **THEN** Read 无须等待后台进程，整组完成后可提交原生输出。迟到反馈不得重开 Write 票据

#### Scenario: Preserve a sibling after a permission denial
- **WHEN** 已有合法 Patch 候选，真实 ask 上的同步 PermissionRequest 拒绝，后序仍有独立调用
- **THEN** Patch 在原 slot 同批保存拒绝与结果，零工具准入。结清适用的后置计划和预算后继续后序调用

同步 Stop 自动续轮 SHALL 先按真实阻断项检查独立续轮与下一普通 sample 余量，continued 决定只冻结最终反馈及交付义务；可选自动摘要只处理旧 committed 窗口。反馈单独或与真实用户纠正同批交付 Sync/finalize 后才可继续，首次请求前不再摘要新反馈。第 16 个 sample 的检查仍可通过；正常 model 阻断且没有下一 sample 时以 tool_loop_limit_exceeded 结束，无虚假 continued/claim/摘要。已累计 64 calls 本身不禁止剩余额度内的纯文本 sample；任何新 ready call 仍按原上限拒绝。

#### Scenario: Continue a checked answer without a fake tool
- **WHEN** 无 calls 答复命中正常 model 阻断且队列为 auto A、strict-next B、auto C
- **THEN** 原 turn 只领取 A，原子交付反馈与真实 A 后再采样；不制造工具 output，B/C 保持 FIFO，原调用/结果额度不重置

#### Scenario: Check the final allowed sample
- **WHEN** 第 16 个 sample 无 calls 且 Stop 检查通过或正常 model 阻断
- **THEN** 通过可完成；需要续轮则以 tool_loop_limit_exceeded 关闭，不保存 continued、不领取或摘要

#### Scenario: Preserve a text continuation after the call limit
- **WHEN** 64 个已配对 calls 后仍有 sample 余量和其他正常预算，Stop 请求续轮且后续 sample 只有文本
- **THEN** 文本采样可继续同 turn，但若出现新 ready call 则在调用准入前拒绝，不能重置 calls 上限

任务进度 SHALL 占据一个无需普通副作用批准的 exclusive slot。前序 results 成功 Sync 后才可准入 Task，Task 的唯一 result 确定 Sync 并关闭预算后才可准入后序工具；同一 sample 的多个 Task 按 call index 逐个完整替换，不能并行覆盖或合并。任务调用计入原有 16 samples/64 calls 及结果预算，不新增调度器、后台工作或额外循环；不运行工具 Hook、不产生 approval、候选文件或 sandbox 资源。只报告模型维护的清单状态不自动完成 turn，也不阻止模型在仍有 pending/in_progress 时返回普通最终答复。

#### Scenario: Order task updates as nonapproval exclusive barriers
- **WHEN** 同一 sample 按 Read、Task A、Write、Task B、Grep 排列
- **THEN** 每个 Task 等待前序 result durable 后逐个处理，B 成功保存后成为当前清单，Write 仍单独批准
- **THEN** Task 的批准、文件/进程/网络与工具 Hook 次数为零，所有结果/native outputs 保持原顺序

#### Scenario: Keep tasks within the existing turn limits
- **WHEN** 同轮多次更新任务并接受 steering
- **THEN** 任务调用仍累计到既有 16/64 及输出额度，不因清空列表或折叠界面重置预算或结束回合

Plan Mode 已准入的五项读取 SHALL 继续遵循既有只读批次、结果预算及输出配对规则。Question 和 Task SHALL 继续作为各自的 exclusive 屏障并保留既有交互、提交、取消与恢复边界。Stop 与 PreCompact SHALL 按各自的用户配置、信任、只读工作区和禁网沙箱执行。它们独立于模型工具目录，使用原有续轮或压缩边界，不改变回合捕获的模式。

#### Scenario: Order reads around planning questions and task updates
- **WHEN** Plan Mode 的合法采样按 Read、Question、Task、Grep 排列
- **THEN** Question 与 Task 分别作为 exclusive 屏障，调用结果及配对原生输出保持原顺序，既有任务与提问行为不改变当前模式

#### Scenario: Preserve the exclusive barrier around a service
- **WHEN** 一个 sample 依次含 Read、MCP、Glob，服务提示只读且用户拒绝 MCP
- **THEN** 先结清 Read 再询问，拒绝和结果同批提交，随后可以执行 Glob。无工具 Hook 或 RPC，三个配对输出保持原序

### Requirement: Execution ledger provides at-most-once automatic execution

自动允许调用的正常路径 SHALL 遵循`ready_durable -> execution_started_durable -> result_durable`；需要审批的调用 SHALL 遵循`ready_durable -> approval_decided_durable -> execution_started_durable -> result_durable`。进入审批的拒绝路径 SHALL 为`ready_durable -> [approval_decided(deny), result(denied)]_durable`且不得出现目标工具 started。同步 Pre 门禁拒绝或候选前匹配超限按原调用写入未执行结果，不伪造普通审批。Runtime SHALL在启动任何工具 worker 前按调度顺序为每个仍可执行调用单独append/Sync`tool_execution_started`；该append被接受的成功点是该调用的执行接收线性化点。在它之前观察到取消的调用 SHALL被分类为cancelled且不得进入executor；在它之后Runtime MUST恰好调用一次匹配executor，即使turn context已取消。

每个exclusive Patch的started只能在其前序结果durable且matching allow fact写入后出现。Runtime SHALL按调度批次执行已started调用并在固定slot收集结果；到达denied/cancelled调用时，该终态也占据原call slot，最终result facts按call index写入。若某次approval、result或started append确定失败，该调用及后续调用不得执行；更早已accepted的调用仍 MUST恰好执行一次。无法确认approval、result或started是否durable的失败 MUST poison Session；恢复阶段不得猜测、重新询问或自动执行。

同一invocation ID MUST NOT自动执行两次。恢复阶段 MUST NOT执行任何invocation：patch ready且没有approval的调用关闭为`cancelled/session_interrupted_before_approval`；已有allow但没有started的调用关闭为`cancelled/session_interrupted_before_execution`；已持久准入且有可验证完整子完成凭据的 Agent 按 session/resume 补原冻结结果。核验受阻、证据冲突或损坏时拒绝恢复。只有经确认缺少完整凭据的 Agent 和其他 started 但没有 result 的调用才关闭为`outcome_uncertain`。Read、Glob、Grep与Patch均不声明可恢复重试例外。

Write SHALL 与 Patch 使用相同的审批 ledger、accepted started、至多一次执行与三种崩溃补偿边界。恢复不得扫描目录、查询文件存在性、清理暂存项或自动重试 Write。

本条中的 execution started SHALL 专指目标工具。同步 PreToolUse 使用独立 plan/started/finished/gate 事实，完整 gate continue 后才允许准备候选、普通 approval 或工具 started。同步后置检查使用独立计划、运行与终态。同步 PermissionRequest 的实际运行使用 hook_run_started/finished，在普通审批前收口。受托一次批准仍须同一最终候选的独立 approval fact，Exec 只接受用户逐次批准。各项 started 均有独立的 writer 接收及 Sync 边界，接收前取消零对应 runner 调用，接收后等待确定提交，只有成功 Sync 才恰好调用一次对应 runner 并传入当前 context。

恢复 SHALL 先按 session/resume 的冻结证据关闭未完成的 Hook 子状态，禁止重新匹配或执行检查。同步 Pre started 缺少 finished 时记录检查不确定，尚未执行的工具获得 cancelled/hook_outcome_uncertain。未闭合的同步后置检查保留原真实结果。PermissionRequest 或异步观察的运行事实不得冒充普通审批、工具 started 或 result。未完成的独立运行仅补记未知，目标工具仍按其真实事实恢复。正常运行中无法确认 Hook cleanup 或 runner 返回错配结果时 MUST poison Runtime，停止后续副作用并保留唯一清理 owner。

已有 durable tool result 的重复消费 MUST 直接复用冻结结果，不得再次请求信任、派发同步或异步 Hook、重分配预算或执行工具。门禁失败的安全摘要进入原有结果预算且最多 1 KiB。预算已不足时不得先运行门禁再丢弃结果。同步授权上下文另按 tool/result-budget 的固定预留交付，异步交付不得改变调用账本。

#### Scenario: Replay a completed invocation
- **WHEN** Runtime再次遇到已有durable result的invocation ID
- **THEN** 系统复用已保存结果且executor调用次数不增加

#### Scenario: Cancel before execution admission
- **WHEN** ready或allow fact durable后turn context在某调用started admission前取消
- **THEN** 该调用获得原call slot的cancelled result且executor调用次数为零

#### Scenario: Recover before approval
- **WHEN** 进程在patch ready fact durable后、approval decision前退出
- **THEN** resume使用相同invocation ID追加`session_interrupted_before_approval`结果且不请求用户或调用executor

#### Scenario: Recover before execution starts
- **WHEN** 进程在allow fact durable后、execution started前退出
- **THEN** resume追加`session_interrupted_before_execution`结果且executor调用次数为零

#### Scenario: Cancellation races with executor admission
- **WHEN** ready已durable且turn context与started admission竞态
- **THEN** admission未接受则记录cancelled且不调用executor；admission已接受则恰好调用一次executor

#### Scenario: Cancellation follows accepted admission
- **WHEN** 某调用的started append已被接受后turn context取消
- **THEN** Runtime恰好调用一次匹配executor并传入已取消context
- **THEN** sibling的result最终仍按原call index durable

#### Scenario: Fail during ordered admission
- **WHEN** call 0的started已确定durable，而call 1的started append确定失败
- **THEN** call 0仍恰好执行一次，call 1及其后calls不执行
- **THEN** Session以失败或poisoned状态阻止新的Provider副作用

#### Scenario: Recover an uncertain invocation
- **WHEN** journal 包含 execution started 但没有对应 result，且该调用为普通非委派工具，或已确认对应 Agent 的子目标确实不存在或仅有合法未完成前缀
- **THEN** resume不调用任一executor，并把invocation收口为`outcome_uncertain`

#### Scenario: Do not replay a published Write after a crash
- **WHEN** Write 已 started 且可能已发布文件，但 result 缺失
- **THEN** 恢复补偿 outcome_uncertain，文件和目录 executor 调用次数均为零

#### Scenario: Cancel before hook admission
- **WHEN** 同步 PreToolUse plan 已 durable，但 Hook started 尚未被 writer 接收时取消
- **THEN** 对应 Hook runner 与目标工具 executor 调用次数为零，门禁与原 call slot 被取消收口

#### Scenario: Cancel after accepted hook admission
- **WHEN** 同步 PreToolUse started append 已接收后 context 取消，且最终 Sync 成功
- **THEN** Hook runner 恰好接收一次已取消 context，返回确定取消或清理结果；不要求强行创建 OS 进程
- **THEN** 目标工具不 started，清理完成前 owner 和 lease 不释放

#### Scenario: Reuse a hook-denied invocation
- **WHEN** 同一 invocation 已有 durable Hook 阻断 result，被重复消费
- **THEN** result bytes 与 code 不变，信任请求、Hook 和工具调用次数均不增加

#### Scenario: Recover an uncertain hook without inventing a tool start
- **WHEN** 只有同步 PreToolUse started，没有 Hook finished、tool approval 或 tool started
- **THEN** 本地补偿 Hook 不确定与工具 cancelled/hook_outcome_uncertain，零重跑，旧 turn 失败关闭

#### Scenario: Reconcile a pending approval check without executing the tool
- **WHEN** PermissionRequest 的 hook_run_started 已保存，但没有 finished、普通审批或工具 started
- **THEN** 仅补偿检查结果未知，按未审批收口目标调用，零脚本或工具重跑，不恢复委托

#### Scenario: Stop admitting effects after uncertain cleanup
- **WHEN** 后台进程清理不能确认且后序工具尚未接纳
- **THEN** Runtime 进入 poisoned 状态，保留已接纳资源的唯一清理责任，不再准入后序工具或新 Provider 请求

任务进度正常路径 SHALL 为 ready_durable -> execution_started_durable -> result_durable，不要求或允许普通 approval。started 的执行接纳只允许计算候选结果，不代表清单已生效。成功 result 请求在 writer 接收前取消时 MUST 不安装新清单，并按原 slot 保存有界取消结果；writer 接收后必须等待确定提交结果，成功 Sync 才应用完整更新，不能因随后取消把已提交结果改为失败或应用两次。未知 durability MUST poison，不能发布可用新状态。错误、取消、预算拒绝与 outcome_uncertain 都不含 applied state。

恢复 Task ready 无 started 时 SHALL 补 cancelled/session_interrupted_before_execution；started 无 result 时 SHALL 保守补 outcome_uncertain；二者都不得推测候选已经生效。唯一成功 result 已 durable 时 SHALL 仅投影它的完整规范更新，不再调用执行器，不因缺少 native outputs 回退列表，也不重复更新来源。

#### Scenario: Cancel a task result before writer acceptance
- **WHEN** Task 候选计算完成但成功 result 尚未被 writer 接收便取消
- **THEN** 新清单不生效，原 call 获得配对取消结果，旧列表及来源不变

#### Scenario: Confirm an accepted task result despite late cancellation
- **WHEN** 成功 Task result 已接收，随后取消到达且 Sync 成功
- **THEN** 完整列表恰好一次生效，返回确定成功事实，不伪造回滚或第二个 result

#### Scenario: Recover an admitted task without its result
- **WHEN** Task started 已保存但没有 result，候选是否曾在旧进程计算未知
- **THEN** 本地补 outcome_uncertain、保留此前成功清单，执行器与外部调用次数为零

### Requirement: Every durable call receives a durable Provider output

每个durable tool call最终 MUST具有一个确定result状态和一个匹配原Provider call ID及call kind的Provider-native output。成功、拒绝、验证/执行错误、冲突、取消和`outcome_uncertain` SHALL使用typed result status与稳定安全的英文code；Provider-specific codec SHALL将按call index冻结的模型preview编码为合法原生function、custom或Anthropic output。

result fact MUST 在 next sample 前 durable，保存原结果完整有界 preview bytes、适用的同步 Pre 独立段及 capability 对应的非敏感 typed metadata，不得保存或分派 result codec revision。原生 output 按原结果、合格 Pre 段和已选同步后置反馈的顺序组成，迟到的异步反馈不能写回该 output。resume MUST 从这些冻结事实重建 output，不得重新执行工具、读取/搜索文件、应用patch、生成diff或按新预算重算。若results已durable而output commit尚未durable，恢复 SHALL从已保存的完整call group按call index生成output commit；若output commit已durable，则不得重复追加。补偿完成后resume MUST以一个`turn_failed`结束旧turn，且不得自动继续Provider sample。

Write SHALL 复用以上 result/output 冻结语义。完整 Write 参数由 ready/native 调用保存，原结果保留紧凑摘要，适用的改写说明与 Pre 段遵循各自来源及预算。Read observation 不进入 result、原生 output 或恢复逻辑。

#### Scenario: Resume between results and output commit
- **WHEN** 一个异构调用组的全部results已durable但进程在Provider-native output commit前退出
- **THEN** resume使用逐字节相同的有序preview完成一个output commit，且不再次访问workspace

#### Scenario: Resume between result and output commit
- **WHEN** 单个Read或Patch result已durable但进程在Provider-native output commit前退出
- **THEN** resume使用完全相同的preview bytes和wire kind完成output commit，且不再次访问workspace

#### Scenario: Restore ordered synchronous context once
- **WHEN** 原结果、同步 Pre 段和所选 Post 反馈已保存，原生 outputs 尚未提交，另有已结束但未交付的异步检查
- **THEN** 仅用冻结工具内容按序补齐原 call 的一个 output，异步正文不拼回旧结果，恢复不重跑、不重复计费

#### Scenario: Pair a patch conflict
- **WHEN** Patch executor返回`patch_conflict`
- **THEN** Provider history得到与原call ID和custom/function kind匹配的错误output，并允许下一sample决定如何响应

#### Scenario: Pair an execution error
- **WHEN** Grep executor返回安全的typed error result
- **THEN** Provider history得到与原call ID匹配的错误output，并允许下一sample决定如何响应

#### Scenario: Cancel a committed call group
- **WHEN** turn在ready calls durable后被取消
- **THEN** 每个尚无结果的call按原index获得拒绝、取消或不确定补偿output，随后turn只产生一个失败终态

#### Scenario: Cancel a committed call
- **WHEN** turn在单个ready call durable后被取消
- **THEN** 该call获得取消或不确定补偿output，随后turn只产生一个失败终态

#### Scenario: Recover Write outputs byte for byte
- **WHEN** 有序 Write results 已 durable 而 native output 未提交
- **THEN** 恢复仅从冻结结果补齐 function/tool_result outputs，preview bytes 和原生调用顺序与不中断路径完全一致

Exec artifact 状态/引用与 ReadArtifact 页结果 SHALL 随 preview 一次冻结。恢复补偿 MUST NOT 打开 artifact、重新校验文件或按新范围重读；文件丢失不改变已提交输出。

#### Scenario: Recover artifact outputs byte for byte
- **WHEN** Exec 与 ReadArtifact results 已 durable，native output 未提交且文件已删除
- **THEN** 恢复得到与不中断路径相同的 preview、native item 顺序、canonical request 与 fingerprint，不执行 artifact I/O

预算不足、保存失败及恢复补偿 SHALL 同样获得有界 typed result 与匹配 output；预算元数据与最终 preview/保存决定在 result Sync 前冻结。已有 results 恢复时不重新分配预算或访问保存对象，补偿只为缺失 result 使用当前安全有界策略。已实现工具与 search_result 均遵守上述规则。

#### Scenario: Recover a reduced search result
- **WHEN** 搜索缩短结果与保存引用已 durable 而 native output 未提交，保存文件随后丢失
- **THEN** 恢复只使用冻结 bytes，canonical request、native item 顺序与 fingerprint 与不中断路径等价

Task success SHALL 使用最多 1 KiB 的固定格式英文计数确认 preview，并在 typed metadata 中完整保存规范更新与必要来源关联；模型调用本身已保存完整参数，preview 无需重复回显整份清单。完整更新不得被 preview 裁剪替代，失败结果不得伪含 applied state。只有 status=success/code=ok 且完整 metadata 与调用一致的 durable result 能成为当前清单来源；完成数只是模型报告，不证明工作已验证或获得授权。

#### Scenario: Rebuild a task output without re-rendering its list
- **WHEN** 任务成功 result 已 durable 而对应 native outputs 缺失
- **THEN** 恢复保留已保存规范列表并仅使用原冻结英文确认 preview 编码配对 output，canonical request 和 fingerprint 与同一事实不中断路径相等
- **THEN** 不重新执行更新、不按当前 UI 或预算重渲染确认文本

#### Scenario: Preserve task metadata independently of the compact confirmation
- **WHEN** 完整合法任务更新包含多项长文本，而成功 preview 只报告计数
- **THEN** Session 恢复仍逐字保留完整清单、顺序、activeForm 与说明，不能把计数 preview 当成唯一任务数据


原生恢复、恢复补齐输出和离线历史正文读取 SHALL 复用相同已验证 TaskInput/任务结果 evidence，确认完整规范更新与原 native 调用相等。只读读者不得从固定计数 preview、调用名或自然语言摘要独立猜测已应用清单，也不能重新规范化文字或放宽来源 profile 约束；只有成功完整结果才能显示为已应用更新。

#### Scenario: Share task evidence with the offline history reader
- **WHEN** 同一固定 Session 分别用于正常恢复、补齐缺失 native output 与离线读取任务详情
- **THEN** 三者使用相同原调用/profile/result 关联并保留完整规范内容；篡改 ready/result 或原生参数时三者均拒绝，不能一个读者显示伪造成功而另一个拒绝

### Requirement: Command execution is an exclusive durable invocation

`process.exec` SHALL作为`exclusive`屏障参与既有有序多sample循环。Runtime MUST等待前序parallel-read批次及其results durable后才准备命令候选和请求approval；用户对最终候选的单次 allow fact 与 execution started 依次 durable 后才可启动目标进程。命令 result、适用的同步后置终态与预算结清后才可准入后续调用或提交 Provider-native output。前台命令执行不得与 Patch/Write、另一 Exec 或任意后序工具调用重叠。独立异步观察不持有 Exec 屏障，也不得成为启动依据。

恢复 SHALL NOT重新批准或执行命令：ready且没有approval的Exec关闭为`cancelled/session_interrupted_before_approval`；allow fact后没有started的Exec关闭为`cancelled/session_interrupted_before_execution`；started而没有result的Exec关闭为`outcome_uncertain`。每种补偿 MUST占据原call slot并产生匹配Provider output。

仅用户明确接管的本组最后一个 Exec 允许用持久化交接回执关闭工具位置。整组原生输出提交并完成安装后 SHALL 允许后续对话、Read、Glob、Grep、ReadArtifact、Skill、Question 和 Task 按原顺序继续。每个会话只允许一条未结算的后台命令。后续 Patch、Write、Exec 或 Agent 必须在检查、准备、取得额度、审批和执行前等待前一命令结算。模型调用的 ready 及组位置可以已确认，等待期间不可越序，允许用户取消等待中的回合，完成后重新检查当前准入条件。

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

### Requirement: Provider call identities are unique across all samples of one turn

同一 turn 内，每个已接纳的 Provider 调用 ID SHALL 唯一，按已解码的标识原值精确比较，不裁剪空白、不折叠大小写、不做 Unicode 归一化。范围覆盖所有普通采样，包括工具结果已配对、追加输入、自动压缩、Stop 反馈或异步反馈之后仍属于原 turn 的采样。OpenAI 以原生 `call_id`、Anthropic 以 `tool_use.id` 为准。本地 invocation 身份、原生 item 身份、工具名、参数及调用顺序的变化均不得掩盖冲突。新 turn 重新开始此范围。

#### Scenario: Reject a mixed group before accepting any part of its sample
- **WHEN** 第一组工具输出已经提交，同轮下一采样满足既有完整性、总量和工作模式约束，先给出新 ID，随后复用第一组的 ID
- **THEN** 系统 MUST 以 `stream_protocol_error` 拒绝整次采样，不保存该次 native sample、usage 或任何 ready，不启动该组的工具检查、审批、候选准备或执行，不请求下一次采样
- **THEN** 先前的输入、调用、结果、原生输出与计量保持原样。冲突采样不计入已保存用量和成功缓存观测，不得沿用失败请求的瞬态续写资格。健康 journal 正常提交时只追加一次该 turn 的 `turn_failed`，随后可恢复

#### Scenario: Keep the existing rejection order and failure ownership
- **WHEN** 一个跨采样 ID 冲突也触发原有调用总量上限，或拒绝冲突样本后的失败终态写入无法确认
- **THEN** 触及总量上限的采样 MUST 保持既有超限拒绝语义。终态写入不确定时 MUST 停止当前实例，不得再次写入、将候选标为已保存或自动重试请求

#### Scenario: Preserve valid reuse in a later turn
- **WHEN** 已闭合回合中的 Provider 调用 ID 在新回合首次出现，并满足其余准入规则
- **THEN** 系统 SHALL 使用独立的本地 invocation 身份按原规则处理该调用，在线执行与恢复得到相同的配对和原生顺序

#### Scenario: Keep corrupt evidence distinct from a rejected candidate
- **WHEN** 已保存的同一回合在不同采样中包含重复 Provider 调用 ID
- **THEN** 恢复 MUST 保持 `session_corruption`，禁止丢弃其中一次调用、改写 ID、重放工具、补偿输出或向 Provider 发出请求

### Requirement: Confirmed execution survives a later projection failure

系统 SHALL 区分目标工具的 `tool_execution_started` 未接收、接收后等待提交、确认成功和写入失败。接收后即使发生取消也必须等到提交结论。对已验证有效输入且取得唯一合法 started 提交凭据的调用，随后本地投影失败 MUST 保留恰好一次派发和等待清理的义务，立即停止新的准入，用已取消的上下文通知尚待派发的已接纳执行器，禁止因投影失败新发交互、启动进程、修改目标文件、重试或继续采样。未获确定接纳的调用 MUST NOT 进入执行器。

#### Scenario: A started projection fails inside a read batch
- **WHEN** 前两个只读调用的 started 均已确定提交，第二个在派发前投影失败，组内仍有后续调用
- **THEN** 前两个调用各向匹配的执行器派发一次并等待清理，第三个及后续调用不再准入，报告原故障且保留可供恢复判定的日志前缀

#### Scenario: An exclusive admission has no confirmed receipt
- **WHEN** 独占调用已有允许决定，但写入 started 返回未确认的提交结果
- **THEN** 不调用执行器，不凭允许决定推断执行成功或取消，不重试写入或继续下一调用，重开时按实际日志恢复

#### Scenario: Projection fails after an exclusive call was accepted
- **WHEN** 已批准的独占调用取得确定的 started 序号，随后历史投影失败
- **THEN** 已选执行器仅收到一次带取消信号的调用并完成清理，不重新准备候选、审批或派发进度，不发布该次返回值，不补写后缀或回合终态。重开时对仅有 started 的前缀按结果不确定处理

#### Scenario: An admission failure leaves earlier accepted reads intact
- **WHEN** 一段只读调用已确认前几个 started，下一次 started 写入失败
- **THEN** 已接纳的调用各执行一次并等待退出，未接纳的调用不派发。写入状态不确定时停止追加，确定未写且先前证据仍可信时最多保存已接纳的连续前缀，不越过缺口

### Requirement: A tool group pairs only proven results in ready order

系统 SHALL 以同一已提交 sample 的全部 `tool_call_ready` 为配对范围。每个位置必须有唯一、与原始调用和已选输入相符的持久化结果，以及适用的同步门禁和后置检查收尾证据。审批与门禁拒绝 SHALL 保留各自的同批原子性。在线还须成功安装必要投影并结清该调用预算。仅凭结果数量、执行完成顺序、某次提交的序号、内存候选或其他组的证据 MUST NOT 发布原生输出、追加普通失败终态或启动后续采样。

#### Scenario: A rejection batch and an executed result share a group
- **WHEN** 一个调用在门禁或审批阶段被拒绝，另一个调用执行成功且有同步反馈
- **THEN** 拒绝调用没有 started，使用拒绝批次内实际结果序号，成功调用等待适用的同步检查闭合，最终按 ready 顺序各配对一次并只计入已提交的正文与反馈

#### Scenario: A complete result count hides an unfinished obligation
- **WHEN** 结果数与调用数相同但有重复身份、错组来源、未确认的结果或缺失的必要同步终态
- **THEN** 禁止提交整组输出和写入掩盖缺口的回合终态，保留已确认事实并按实际故障停止当前操作

#### Scenario: A rejection result is durable before its projection fails
- **WHEN** 同批拒绝与结果已确认，随后门禁、结果或历史安装失败
- **THEN** 保留拒绝与结果各自的真实序号，停止后续准入、输出和普通终态。重开按已有事实恢复，不重写拒绝批次或重复外部操作

#### Scenario: A read in this group cannot authorize an overwrite
- **WHEN** 当前组完整读取一条此前没有覆盖证据的路径，随后同组请求覆盖它
- **THEN** 不能基于本组读取批准覆盖。只有配对输出成功安装后仍有效的读取证据才可供下一组使用，期间已失效的证据不得复活

#### Scenario: The native output is durable but installation fails
- **WHEN** 工具组对应的原生输出已确定提交，随后安装或投影失败
- **THEN** 在线不再提交或继续采样，禁止以先前的不确定结果代替本次故障收尾，重开确认已配对时只补缺失的回合义务，不重复执行、扣费或追加输出

#### Scenario: Recovery fills only missing positions
- **WHEN** 合法前缀包含已冻结的结果、仅有 started 的调用或仍未执行的 ready，原生输出尚未配对
- **THEN** 按恢复计划保留现有字节，仅补缺失的结果与检查事实，按同一顺序配对一次，不重新询问、执行工具、运行 Hook 或请求模型

#### Scenario: A later fault cancels the exceptional terminal write
- **WHEN** 工具或同步检查已确认结果不确定，随后未执行后缀、同步收尾或原生输出提交失败
- **THEN** 停在已确认的前缀，不追加特殊或普通回合失败记录，只向宿主报告一次失败。重开依据实际配对状态补缺，不重新执行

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

### Requirement: Local invocation identities are unique in the admitted thread history

系统 SHALL 在同一线程可见的全部已提交工具就绪事实之间保证本地 `InvocationID` 唯一，覆盖已配对、拒绝、取消、失败、压缩前及从父线程继承的调用。新的调用批次 MUST 在提交原生采样、用量及任一就绪事实前整体检查本地身份。候选冲突不得通过重抽、改写原调用或只接纳部分调用解决。Provider 调用 ID 的唯一性仍限于同一回合。

#### Scenario: Reject a repeated local identity before the ready batch

- **WHEN** 合法工具采样中任一位置的本地 ID 与组内较早候选或任一历史就绪事实相同
- **THEN** 以既有 `turn_failed` 本地失败分类拒绝整组，保留已提交输入和先前历史，本组没有原生提交、用量记录、就绪事件、工具侧审批、检查及执行。保留真实的模型请求尝试及已产生的临时展示，不能将未提交采样计入累计用量
- **THEN** 写入健康且允许封存时只追加一次回合失败。写入不确定时禁止重试。该次采样的展示不得被解析为已提交

#### Scenario: Keep the two identity domains independent

- **WHEN** 不同回合复用同一 Provider 调用 ID 且本地 ID 不同
- **THEN** 两个合法调用分别按自己的回合、采样与位置完成配对。历史及恢复结果保持可区分
- **WHEN** 同一回合复用 Provider 调用 ID
- **THEN** 保持既有协议拒绝，在为冲突组生成本地身份前失败

#### Scenario: Discard unadmitted identities

- **WHEN** 一个候选 ID 首次出现于整组被拒绝的样本，在可继续的下一回合再次生成，且此前没有任何已提交调用占用该 ID
- **THEN** 不因上次未提交的候选而拒绝。既有已提交调用的占用状态保持不变

#### Scenario: Keep committed identities across a failed installation

- **WHEN** 合法就绪批次已经持久化，但历史安装、来源绑定或展示投影随后失败
- **THEN** 当前实例停止，不重提样本、不执行工具。重开后所有真实就绪身份均已占用。没有注册可选观察者时，冲突仍在持久化前被拒绝
- **WHEN** 原批次的持久化结果无法确认
- **THEN** 不猜测成功或失败，不重抽身份也不再次提交。经重新独占加载后仅根据验证通过的实际前缀判重

### Requirement: MCP calls use the declaration of the issuing sample

每个已声明的 MCP 输入 SHALL 在完成采样时按同一不可变目录校验。Provider 已接纳发送后、RPC 发送接纳前失效的合法调用须保留原位置，按失效阶段结算。RPC 已接纳时仍由原实例结算，不能因新目录覆盖已发调用。不能转给最新同名工具。合法 MCP 和可纠正文件问题同批时，MCP 只能是 `batch_not_executed` 同伴，沿用原生配对与同一纠错次数限制，禁止形成 ready 或调用。未声明、错误 wire、错误参数及其他不可纠正失败优先于文件纠错。

#### Scenario: Reject an entire mixed batch once
- **WHEN** 合法 MCP 与满足整批纠错条件的文件调用同时出现
- **THEN** 全部未执行，按序返回配对错误，不询问也不连接服务。只有新的合法调用可以按正常流程准入

#### Scenario: Reject a forged entry alongside a correctable file
- **WHEN** 同批包含未声明的 MCP 名字与可纠正路径错误
- **THEN** 拒绝该采样，不能把伪造入口作为合法未执行同伴持久化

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
