# tool/command-execution Specification

## Purpose

定义双 Provider 共用的前台命令执行能力，使模型能够在明确批准和强制 sandbox 边界内运行构建、测试与诊断命令，并获得可取消、可恢复、输出有界且适合 Claude Code 风格交互展示的确定结果。

## Requirements

### Requirement: Command execution has Provider-native deterministic facades

当前 Tool Catalog SHALL 增加唯一共享 capability `process.exec`。Anthropic facade MUST 名为 structured `Bash`，OpenAI facade MUST 名为 structured `exec_command`。两者 SHALL 路由到同一强类型命令输入、policy、sandbox planner、executor 与结果语义，但各自 request compiler、stream reducer、native persistence/restore 和 result codec MUST 保留 Provider 原生 call/output。

输入 SHALL 包含必需的非空 `command`，以及可选的 workspace 相对 `workdir` 和 `timeout_ms`。`command` UTF-8 bytes MUST 不超过 64 KiB。`workdir` MUST 经过规范化且不能为绝对路径、包含 `..`、NUL 或逃逸 workspace。timeout 默认 120,000 ms，合法范围为 1,000 至 600,000 ms。未知字段、重复字段、尾随 JSON、非法 UTF-8、空命令和超限值 MUST 在 approval、进程或文件系统 I/O 前失败。

仅在两个命令 facade 的原生参数中，整个 `workdir` 字符串解码后恰为 `.` 时 SHALL 与省略或空字符串同义。三种输入产生相同的根目录执行值、审批目标和相同策略下的候选指纹。原生历史 MUST 保留实际提交的参数，恢复时重新解释出相同的候选。其他目录仍逐段严格校验，MUST NOT 修剪、清理或展开路径来接受非法输入。此规则不扩大其他工具、内部已验证输入或权限的接受范围。

Facade description、schema canonical bytes、排序和 fingerprint MUST 确定稳定，不得包含 cwd 绝对路径、shell 路径、环境变量、sandbox 临时状态、approval/invocation identity 或时间。只有双 Provider 全链路、policy、sandbox、executor、result codec、presenter 和测试全部存在时才可暴露该能力。

#### Scenario: Expose Provider-specific command facades
- **WHEN** 分别读取 Anthropic 与 OpenAI catalog view
- **THEN** 两者都路由到 `process.exec`，Anthropic 名为 `Bash`，OpenAI 名为 `exec_command`
- **THEN** 两个 facade 都使用严格 structured JSON 且具有稳定 canonical definition 和 fingerprint

#### Scenario: Reject invalid command input before side effects
- **WHEN** 命令输入为空、含未知字段、使用绝对 workdir、目录穿越或超限 timeout
- **THEN** sample 以安全英文验证错误失败，且系统不创建 approval、不打开目录、不启动进程

#### Scenario: Hide an incomplete command implementation
- **WHEN** 任一 Provider 缺少 request、reducer、native restore、result codec 或真实 executor
- **THEN** 当前 catalog 构造失败且模型看不到对应命令 facade

#### Scenario: Request the workspace root without bypassing approval
- **WHEN** 两家命令工具以同一合法命令分别省略 `workdir`、提交空字符串或提交 `"."`，包括等价 JSON 字符转义
- **THEN** 三者都进入相同的工作区根策略判断和逐次审批，拒绝时无命令启动，批准后仅在原工作区根句柄下执行一次
- **THEN** 相同目录、命令、超时和策略的候选身份一致，工具声明与稳定前缀不变

#### Scenario: Reject noncanonical path segments
- **WHEN** 输入为 `./`、`./src`、`src/.`、`a//b`、`..`、`a/../b`、绝对路径、反斜杠或含 NUL 的路径
- **THEN** 在产生 ready 事实和审批之前拒绝，不借由路径折叠把它们转换为合法目录
- **THEN** 合法相对目录如 `.cache` 保持原值，其他工具的目录接受范围不变

#### Scenario: Restore native dot arguments with the same execution evidence
- **WHEN** 包含根目录点号的已提交历史从磁盘恢复并继续发起请求
- **THEN** 保留原生点号及调用与结果的配对，执行证据中的目录为规范根值，恢复不重跑命令
- **THEN** 对同一份历史，连续运行和恢复后的请求 canonical bytes、原生项次序与 fingerprint 一致，证据与原生参数实质不符时拒绝恢复

### Requirement: Every command is approved as an immutable candidate

合法 ready call durable 后，系统 SHALL 形成包含 capability、规范化 command、workspace 相对 workdir、冻结 timeout、shell profile identity、environment policy revision、sandbox profile、内存/模型预算、保存策略 identity 与每流/调用/thread/root 保存上限的不可变候选。candidate fingerprint MUST 由这些稳定字段的 canonical bytes 派生，不得包含绝对 workspace、实际环境值、随机 identity、时间或 UI 状态。

每个合法 `process.exec` 候选 SHALL 返回 `ask`。执行必须由用户逐次批准，禁止 Hook 代批、自动允许、session grant、持久 allowlist 或按命令字符串推断只读的例外。同步 PermissionRequest 拒绝或失败时不得弹出放行选项，其余有效建议均不得替代人审。approval request MUST 只允许 `allow_once`、`deny` 和 `abort`，并提供完整命令、相对 workdir、timeout、私有输出保存与配额摘要及安全能力摘要；用户不能原地修改命令。批准只证明用户同意候选意图，MUST NOT 扩大 sandbox、环境、网络或路径能力。

#### Scenario: Ask before running a command
- **WHEN** 交互式调用的命令 ready 已 durable，最终候选合法且同步权限检查未拒绝或失败
- **THEN** Runtime 发布绑定 invocation、candidate fingerprint 和完整命令展示的 approval request
- **THEN** approval decision 与 execution started durable 前不得启动目标命令进程

#### Scenario: Keep command approval human after a hook allows
- **WHEN** PreToolUse 改写命令并建议 allow，受信 PermissionRequest 也返回 allow
- **THEN** 用户仍须审查完整的最终命令与冻结执行范围，拒绝或取消时目标进程零启动

#### Scenario: Reject a stale command approval
- **WHEN** response 的 request、invocation 或 candidate fingerprint 与活动命令不匹配
- **THEN** Runtime 在写 approval fact 或启动进程前拒绝 response，活动候选保持不变

#### Scenario: Do not treat approval as sandbox bypass
- **WHEN** 用户批准命令但当前平台不能满足候选声明的 sandbox profile
- **THEN** 命令以 `sandbox_unavailable` 失败且没有 unsandboxed fallback

#### Scenario: Bind output saving to approval
- **WHEN** 审批后保存策略或任一预算改变
- **THEN** 原 candidate fingerprint 不再匹配，系统 MUST 拒绝用旧批准执行新候选

Exec 独占候选 SHALL 在审批前取得本次实际 allowance，将其纳入模型预算与 fingerprint；审批后不可因其他调用预算重新分配而修改。预算不再允许新准入时 MUST 不创建审批或子进程。

### Requirement: Execution freezes shell, environment, workspace and sandbox

执行准入前 SHALL 冻结非交互 shell profile、workspace 句柄、规范化相对 workdir、最小环境、timeout、输出预算和 sandbox plan。模型不得指定 shell 路径、login shell、任意环境变量、网络权限、sandbox override 或宿主绝对 cwd。子进程环境 MUST 默认排除 API key、Authorization、Cookie、Provider/base URL 凭据、Session 路径及 EasyCode 内部控制变量，并设置确定性的 non-interactive/no-color/pager-disabled 值。

workdir 的 workspace containment、目录类型和 symlink/reparse point 判断 MUST 绑定实际打开的目录句柄；单独字符串规范化或 `Lstat` 后再按路径 `Open` 不构成最终安全检查。首个实现只可在具有确定性进程组终止和已验证 sandbox adapter 的平台执行；其他平台 SHALL 返回 `unsupported_platform`。

#### Scenario: Start with a minimal environment
- **WHEN** 已批准命令通过 sandbox 与 workdir 验证
- **THEN** 子进程只收到策略允许的最小环境且不继承 Provider secret 或 Session 内部路径

#### Scenario: Reject a workdir symlink escape
- **WHEN** 测试在 workdir 检查与进程启动之间把路径组件替换为 workspace 外 symlink
- **THEN** 系统失败或继续使用先前取得的安全目录句柄，子进程不能在外部目录启动

#### Scenario: Fail closed without an enforceable sandbox
- **WHEN** 当前平台或配置无法兑现候选所需的文件、进程或网络限制
- **THEN** executor 不启动命令并返回稳定安全的 typed error

### Requirement: One owner controls process acceptance, output and cleanup

命令 SHALL 使用 `exclusive` 调度。只有 matching approval fact 和 `tool_execution_started` 依次 durable 后，唯一 process owner 才可恰好一次接受并启动命令。owner MUST 同时排空 stdout 与 stderr、等待进程退出、观察 timeout/cancellation、终止整个受控进程组并等待输出 reader 与 cleanup 完成；不得在锁内启动、等待、终止进程或阻塞 channel。

started 被接受前的取消 MUST 产生 cancelled result 且零进程副作用；started 被接受后，即使 context 已取消，owner MUST 调用 executor 恰好一次并返回确定结果。取消或 timeout SHALL 先请求温和终止，再沿有界升级路径强制终止原进程组；正常终态前 MUST 确认直接子进程Wait、原组退出、stdout/stderr reader和owned cleanup完成。正常退出也必须清理原组残留。无法确认终止或 durable result 时 SHALL 返回 `outcome_uncertain` 并 poison 当前 Session，不得宣称失败后可安全重试。

Darwin的进程组与Seatbelt SHALL NOT被声明为任意子孙进程的强制容器。主动setsid/setpgid脱离、double-fork和daemon化不属于支持模式，审批摘要 MUST说明脱离进程可能继续运行；关闭输出且脱离的进程无法可靠检测，正常结果仅代表直接命令与受控资源结束。MUST NOT用PID/PPID扫描或shell文本匹配宣称完整进程树清理。脱离不扩大继承的文件/网络sandbox权限。

直接命令退出或KILL后输出排空 MUST具有独立有界期限；超期由owner关闭读端、等待reader退出并冻结已捕获输出，使用`outcome_uncertain/output_cleanup_incomplete`收口，MUST NOT把关闭pipe视为writer退出。无法 Wait 的直接进程仍由唯一 reaper 持有。结果不能代替 cleanup done。此类清理未完成时不得释放 writer 或接受新 turn。健康执行在交接配对后才可与后续回合重叠。

交互用户只可在操作者已明确批准且受限 Shell 确认启动后，请求同一执行转后台。MUST 保持原进程、清理责任、剩余期限和输出捕获，不得再启动、重新放行、切换为无监督运行或根据 PID 恢复。交接只结束工具位置的等待，必须主动唤醒等待者，禁止依赖下一次输出、轮询或用户输入。真实进程及读写资源仍须满足完整清理契约。

#### Scenario: Detached writer keeps an output pipe open
- **WHEN** 子进程setsid脱离后保留输出句柄，直接命令退出且输出排空期限到达
- **THEN** owner关闭自身读端并等待reader完成，返回outcome_uncertain且Session失败关闭
- **THEN** 不宣称脱离进程已终止，测试通过独立控制通道回收夹具

#### Scenario: Preserve process identity until group signaling ends
- **WHEN** leader退出但owner尚需探测或终止原进程组
- **THEN** owner只观察退出而不回收leader，直到所有组信号和探测结束后才执行唯一Wait
- **THEN** Wait之后禁止按旧PID/PGID探测或发信号，即使编号立即复用也不会影响无关进程

#### Scenario: Register exit observation before command release
- **WHEN** Darwin adapter启动一个可能立即退出的命令
- **THEN** 内部helper在启动屏障等待，退出观察器注册成功后才允许执行sandbox命令
- **THEN** 注册或放行失败不得执行用户命令，并由唯一owner清理helper和资源

#### Scenario: Detached process closes its output
- **WHEN** 测试子进程setsid并关闭继承输出后仍存活
- **THEN** 测试记录该进程不在原组清理保证内，审批说明与正常结果不得宣称任意子孙退出
- **THEN** 夹具验证继承sandbox限制且自行回收，不将夹具清理当作executor能力

#### Scenario: Complete a foreground command
- **WHEN** 已准入命令正常退出且两个输出流关闭
- **THEN** owner 返回一次包含 exit code、duration、stdout/stderr 统计和终态的 typed result
- **THEN** Runtime durable result 后才把匹配 output 提交给下一 Provider sample

#### Scenario: Cancel before process acceptance
- **WHEN** turn 在 execution started 被接受前取消
- **THEN** invocation 获得 cancelled result且 executor 与 OS process 启动次数均为零

#### Scenario: Kill a timed-out process group
- **WHEN** 命令及其子进程超过冻结 timeout
- **THEN** owner 终止整个受控进程组、排空已产生输出、等待所有 owned cleanup 后返回 `timed_out`

#### Scenario: Fail closed when termination cannot be confirmed
- **WHEN** timeout 或取消后无法确认进程组退出
- **THEN** result 为 `outcome_uncertain`，Session 禁止新的 Provider 或工具副作用且命令不自动重试

输出保存 SHALL 属于同一 cleanup owner；磁盘写入失败不得阻断管道排空。阻塞写入未结束时即使 shutdown 超时，也 MUST 保留文件、配额 reservation、thread lease 与最终 done 的所有权，不接受新 turn。

#### Scenario: Retain ownership during blocked saving
- **WHEN** 注入确定性阻塞磁盘写入并取消命令、触发 shutdown 超时
- **THEN** 系统终止受控进程但不伪造 cleanup 完成；释放阻塞后 owner 恰好一次清理全部资源

#### Scenario: Observe launch independently of approval and output
- **WHEN** Darwin 的受限启动确认或 Linux 的 Shell 启动确认尚未到达，只有准入、辅助进程就绪、放行或输出文本
- **THEN** 不提供转后台能力。启动失败、退出、取消或超时先取得控制时仍按原前台路径收口

#### Scenario: Keep the remaining deadline and cleanup ownership
- **WHEN** 已使用部分时限的命令被转入后台，随后超时且子进程仍在写入
- **THEN** 从原起点计算到期，继续排空和升级终止，只有原所有者等待退出和释放资源。独立结算记录实际超时或不确定结论

### Requirement: Command output is bounded once and projected safely

stdout 与 stderr SHALL 独立计数并保留流 identity；TUI progress可按owner观察到的chunk顺序展示瞬态近期输出，但该跨流交错顺序不得持久化或影响模型preview。每个流的内存捕获硬上限 SHALL 为 512 KiB，聚合最多1 MiB；超过预算时分别采用确定性 head/tail 保留并记录 observed bytes、retained bytes、omitted bytes 和 truncated 状态。模型 preview MUST按固定stdout后stderr顺序在冻结结果时一次生成，UTF-8 bytes 不超过 256 KiB，并以稳定省略标记明确各流中间丢弃字节；resume 不得按新预算重新计算。

成功 result SHALL 区分 exit code 0 与非零退出；非零退出属于已确定命令结果而不是基础设施失败。错误和 metadata 不得包含绝对路径、完整环境、底层 cause、secret 或未授权输出。系统 SHALL 从首字节暂存各流；输出可完整内联时不长期保存，否则按 session/output-artifacts 发布有界连续前缀。模型预览 SHALL 包含保存状态、可用 artifact ID、保存长度及 partial 提示，并把这些信息计入 256 KiB 上限；内存省略不等于磁盘丢失，保存失败不改变确定的进程 exit。

转入后台的命令 SHALL 保留原捕获和保存判定，以下有关终态模型预览的内容、顺序及预算约束适用于其最终本地预览。给模型的交接回执不包含运行中或终态的输出与保存说明。

#### Scenario: Preserve the start and end of large output
- **WHEN** stdout/stderr 聚合输出超过 1 MiB
- **THEN** result 确定性保留稳定头尾、报告 omitted bytes，内存和模型 preview 均不超过各自预算

#### Scenario: Distinguish a non-zero exit from executor failure
- **WHEN** sandbox 中的命令正常退出且 exit code 为 2
- **THEN** result 表示已完成的非零退出并保留有界输出，而不伪造 `process_start_failed`

#### Scenario: Restore frozen preview bytes
- **WHEN** 命令 result 已 durable 但 Provider-native output commit 前进程退出
- **THEN** resume 从 Session 中逐字节恢复相同 preview 与非敏感 metadata，不重新执行命令或读取 workspace

#### Scenario: Report independently bounded output
- **WHEN** 一条命令输出超过内存预算但未超过磁盘预算
- **THEN** 预览省略中间内容且引用 complete artifact；ReadArtifact 可读取内存已省略的内容

#### Scenario: Keep process outcome on disk failure
- **WHEN** 输出写入达到上限或发生磁盘错误而命令 exit 为 0
- **THEN** 结果保留 exit 0，单独报告 partial 或 unavailable，继续排空且预览不超限

256 KiB SHALL 仅是单调用硬上限，最终渲染使用候选中冻结的实际 allowance，头尾、省略说明和 artifact 引用一并计入。capture needed SHALL 按该实际额度决定，不得先以硬上限判定 not_needed 并删除输出，再因 sample/turn 聚合预算丢失内容。

#### Scenario: Save output reduced by aggregate budget
- **WHEN** 命令输出 32 KiB 而候选实际 allowance 为 8 KiB
- **THEN** 最终 preview 不超 8 KiB，省略内容按保存策略发布，不因低于 256 KiB 宣称 not_needed

#### Scenario: Reassemble text without mixing output streams
- **WHEN** 同一个中文或四字节字符被拆到交接前后的 stdout，中间插入 stderr，随后出现无效字节或未完整的末尾字符
- **THEN** 每流独立保留至多 3 个未完字符字节。同流合法文字不丢失、不重复，无效内容安全替换。合并尾部按字符边界限制在 4096 字节，原始流、计数及保存内容不受显示转换影响

#### Scenario: Drain output already queued when exit is observed
- **WHEN** 用户查看前已有输出，命令退出和两流末块、关闭通知临近到达
- **THEN** 首次查看包含可用尾部，实际结算包含两路全部已捕获数据及真实省略量。进度丢弃不改变最终结论，排空超时不得声称完整

#### Scenario: Continue the same output capture
- **WHEN** 转入后台前后各有 stdout 与 stderr 输出且超过内存额度
- **THEN** 两段共同计数，完整性按原 EOF 与额度判定，本地详情沿用同一流的首尾与前缀，模型只收到交接说明

### Requirement: Command activity supports Claude-style host presentation

Runtime SHALL 发布强类型的统一 tool ready/started/progress/terminal 活动投影。仅实际请求人审时才发布独立 approval requested/resolved 投影，Hook 审查与运行状态单独呈现。高频 progress 不得写入 JSONL Session。progress MUST 绑定合法 session/thread/turn/invocation identity，携带规范化命令摘要、相对 workdir、elapsed time、累计行/字节、truncated 状态和有界近期输出，不得携带完整环境、绝对路径、PID、Provider wire 或未截断输出。

TUI SHALL 以 Claude Code 风格显示 Shell、紧凑命令、Waiting/Running、至多三行近期输出和最终 exit/timeout/cancelled/truncated 状态；完整命令、相对工作目录、耗时与精确输出规模可在详情查看；普通视图不得显示 ledger、sandbox 内部类型或 invocation ID。无交互headless SHALL按approval契约拒绝Exec；`--print`继续只在turn durable完成后输出最终assistant文本，JSONL模式不输出命令progress或内部RuntimeEvent。

当用户成功接管时，工具活动终态 SHALL 标明交接，后台观察在原命令行持续展示实际进程状态。交接不得宣称进程已退出，后续真实结算不再产生新的工具活动。

#### Scenario: Render an active command
- **WHEN** 已批准命令正在输出内容
- **THEN** TUI 主线显示命令摘要、Running 和有界近期输出，详情展示相对 workdir、elapsed time 与精确规模
- **THEN** composer 不允许开始并发 turn但定向取消仍可用

#### Scenario: Keep print output clean
- **WHEN** `--print` turn 拒绝一个命令后得到最终 assistant 回答
- **THEN** stdout 只包含 durable 完成的最终回答，不包含 approval、progress、命令输出或内部事件

#### Scenario: Do not persist progress frames
- **WHEN** 长命令产生多个 progress 更新
- **THEN** Session 保存既有 ready、approval、started、最终 result 和适用的 Hook 事实，不保存 spinner、elapsed tick 或输出 delta

terminal SHALL 携带冻结的各流保存状态和授权 descriptor，不携带磁盘路径；用户可通过宿主只读查询获取详情。headless 外部 JSONL v1 MUST 保持原输出边界。

#### Scenario: Omit a prompt for a blocked command
- **WHEN** 同步 PermissionRequest 在命令批准前拒绝该候选
- **THEN** 宿主显示实际拒绝，不出现命令批准弹窗、孤立的 resolved 或虚假 Running

#### Scenario: Present saving separately
- **WHEN** 命令完成且 stdout 仅保存前段
- **THEN** 主线明确显示部分保存，详情展示保存长度；不把保存失败显示为命令执行失败

progress SHALL 是仅对 Exec 合法的有界变体；ready/started/terminal 以对应 durable 事实为依据。显示名 Shell 不随 Provider facade 改变。完整 transcript 快捷键与已实现工具主线遵守 tui/tool-transcript，不维护旧命令浏览入口。

#### Scenario: Show a handoff without inventing a process exit
- **WHEN** 用户将仍运行的命令转入后台
- **THEN** 原行标明 Background，不显示零退出或已保存。实际结算后才展示相应进程结论

### Requirement: Completed command input failures have safe actionable summaries

工具调用 SHALL 先通过流完整性、调用身份、已声明工具及实际协议类型的核对，再解释参数。只有完整且与当前结构化命令工具匹配的调用才能使用命令专属摘要。协议或身份与参数同时出错时，协议或身份错误优先。两家均保持 `stream_protocol_error`，按以下顺序给出固定英文工具名与安全原因。

1. 已交付命令解码的整个参数对象超出 80 KiB 时，单独说明总字节上限，大小按原始参数的 UTF-8 字节计算，含键名、转义和空白。更早被流层拒绝的输入沿用原错误。
2. 空载荷、缺少必填键、非法 JSON 结构、字段类型或存在性错误说明参数格式。
3. 对合法结构依次识别 `command`、`workdir`、`timeout_ms`。命令的 64 KiB 按解码后字节计算。目录错误 MUST 同时给出根目录 `.` 和合法子目录 `src` 示例，并指出应省去 `./` 前缀。

所有摘要 MUST NOT 公开参数值、原始 JSON、未知字段名、动态标识、绝对路径、底层错误或请求信息。已有流结构、未知工具、其他工具和恢复错误契约保持不变。

#### Scenario: Explain a rejected field across providers
- **WHEN** 已识别的 `exec_command` 或 `Bash` 收到结构正确但目录越界、命令为空或显式超时为零的完整输入
- **THEN** 对应英文摘要指明正确的 facade、失败字段与可接受形式，不含输入内容
- **THEN** TUI 和已有对外错误通道使用同一安全摘要，不向仅承载最终答复的输出写入错误

#### Scenario: Fail closed without leaking the rejected object
- **WHEN** 完整命令对象含未知键、重复字段、错误类型或 null，且对象中夹带敏感标记
- **THEN** 返回固定参数格式错误，公开诊断、日志和失败事实均不包含该标记
- **THEN** 整个无效 sample 不发布可执行调用，不请求审批、不执行、不自动改写重发

#### Scenario: Keep stream errors distinct
- **WHEN** 缺失结束事件、调用身份冲突或无法确定工具名
- **THEN** 仍按原流或调用错误处理，不猜测命令输入字段

#### Scenario: Reject a wire mismatch before interpreting command arguments
- **WHEN** OpenAI 以自定义自由文本调用类型提交已声明为结构化工具的 `exec_command`，参数同时含非法目录或无法解析
- **THEN** 首先报告协议类型错误，不出现字段或格式建议，不产生 ready、审批、工具执行或自动重试

#### Scenario: Distinguish object size from decoded command size
- **WHEN** 有效命令用合法空白填充到恰好 80 KiB 和多一字节，另一个对象未超 80 KiB 但解码后的命令超过 64 KiB
- **THEN** 边界值通过尺寸校验，多一字节的对象只提示总尺寸，最后一个对象只提示命令上限，均不回显内容

#### Scenario: Explain canonical workspace alternatives
- **WHEN** 目录 `./src` 作为完整结构化参数进入命令工具
- **THEN** 提示使用 `.` 表示根目录、`src` 表示子目录并省去 `./`，不自动替用户修复或执行

### Requirement: Linux foreground execution preserves the shared approval contract

在具备所需隔离能力的 Linux amd64 和 arm64 上，系统 SHALL 允许普通非特权用户通过现有 `process.exec` 执行一次性、非交互的前台命令。Anthropic 的 `Bash` 和 OpenAI 的 `exec_command` 继续使用各自原生输入与结果。两者 MUST 共享相同的权限、工作目录、时间、输出和恢复语义。同一执行模式下，平台与实际可用性不得改变工具名称、参数、顺序、描述、稳定前缀或缓存指纹。

Linux 执行候选 MUST 绑定实际使用的 Linux 隔离策略和环境策略。相同有效参数、策略与预算产生相同审批指纹。不同平台策略的批准不可互用。系统 MUST 继续逐次人审，只有关联批准和执行开始分别持久化成功，才可为该调用启动执行辅助进程。审批只对该调用有效。命令支持不得放开 Linux Hook、Git 审阅子进程或无交互执行。

#### Scenario: Approve the same foreground task through either provider

- **WHEN** 在具备所需能力的 Linux 主机上，两家协议分别请求在工作区子目录执行同一条合法测试命令，用户各批准一次
- **THEN** 每次均按最终命令、相对目录、超时、权限和已冻结输出额度审批，分别只执行一次，各自收到与原生调用身份匹配的唯一结果
- **THEN** 更换工作区绝对路径不改变等价候选指纹，改用另一平台的隔离策略会改变指纹，旧响应无法授权执行

#### Scenario: Keep denied or uncommitted actions free of process effects

- **WHEN** 用户在审批期间拒绝或中断、无交互调用缺少批准、审批响应过期，或批准与执行开始中任一项未确认提交
- **THEN** 不启动本次命令的辅助进程和用户进程，旧响应不得替换活动决定，未确认提交遵守原有失败关闭规则
- **THEN** 无匹配 Hook 的无交互调用仍以 `approval_required` 拒绝，没有交互提示或新授权入口

#### Scenario: Keep independent launchers unavailable

- **WHEN** Linux 上普通前台命令可运行，但调用命中必须执行的同步命令 Hook，或宿主请求工作区 Git 审阅
- **THEN** 仍按各自平台与信任规则拒绝不受支持的执行，不能改由前台命令启动该脚本或 Git 子进程，不能略过阻断性检查

#### Scenario: Preserve read-only mode and the separate execution gate

- **WHEN** 处于只读 Plan 模式，或普通模式已批准但在执行开始接纳之前确认取消
- **THEN** 前者不向模型提供命令入口，后者保留批准事实并返回 `cancelled_before_execution`。两者均无进程副作用
- **THEN** 若执行开始已接纳，只在提交确认后按现有契约派发一次。此时已取消的调用不得放行用户命令

### Requirement: Linux commands run in an isolated offline workspace

系统 SHALL 为每次获准的 Linux 命令和全部后代提供独立的文件系统、进程和网络视图。命令 MUST 使用固定非登录 `/bin/sh`、最小环境、无交互输入及独立的标准输出和错误流。系统授予的持久写入范围限于本次授权的工作区。系统目录和程序文件仅授予明确选定的只读集合，临时目录及用户主目录私有且不跨调用复用。不得将宿主终端、宿主进程视图、配置凭据、会话与输出存储或控制句柄提供给用户命令。

系统 MUST 在放行前同时验证实际授予的来源、最终可见路径与目录对象，工作目录必须仍属于授权工作区并与审阅的相对位置一致。不得带入额外子挂载、揭开其遮盖内容或以替换目录继续执行。必须阻止连接外部网络、宿主回环和宿主套接字。命令及后代 MUST NOT 取得更高权限、挂载、卸载、重新挂载、改变传播关系或放宽隔离。无法满足条件时 MUST 在执行用户命令前拒绝，不得修改宿主策略、改换目录、重试其他后端或放宽限制。

原生路径 SHALL 保持私有传播。发行版工具路径 SHALL 接受私有或仅接收宿主事件的挂载，MUST NOT 将沙箱的挂载变化传播至宿主。放行前按最终复核时的布局判断。此后宿主独立发起的挂载或卸载可以改变已绑定目录内的可见内容和实际访问权限，系统不承诺冻结宿主挂载树。每次新调用仍须重新核对当时的布局。

#### Scenario: Constrain persistent writes and process inputs

- **WHEN** 已批准命令从指定子目录读取工程文件、运行离线测试、创建工作区和临时文件并检查环境与可用输入
- **THEN** 工程读写成功，输入立即结束，无法取得控制终端。只能看到固定环境与运行所需的描述符。授予的系统目录和程序文件只读，宿主家目录、代理、加载器与 Shell 初始化变量均不继承
- **THEN** 下次调用可读取工程产物，读不到上次私有临时文件或主目录内容。命令改变当前目录不改变后续调用的默认目录

#### Scenario: Hold the execution directory across a replacement

- **WHEN** 工作目录为链接，或在打开和放行之间，工作区、工作目录组件或系统来源被替换、重命名或指向其他位置
- **THEN** 不能同时证明原对象身份、相对路径和边界时拒绝执行。不得切换到替代目录、已移出工作区的对象、工作区根或宿主当前目录
- **THEN** 合法命令中经链接指向视图外文件的读写不能触及宿主目标，原目标内容不变

#### Scenario: Reject nested mounts and unverified aliases

- **WHEN** 放行前检查发现来源或目标下已有额外子挂载、被遮盖内容或替换对象，或挂载别名、系统路径链与受保护目录之间的关系无法核实
- **THEN** 拒绝执行。目标命令既不能读取子挂载，也不能读取被遮盖的原内容。拒绝不改变宿主挂载或创建工程占位文件

#### Scenario: Recheck private storage against actual Linux roots

- **WHEN** 私有会话或输出目录与实际来源重叠，选中的 EasyCode 配置文件或 Catalog 将被暴露，或执行前已确认的私有布局失效
- **THEN** 以 `unsafe_storage_layout` 失败，目标命令零启动，不通过关闭保存功能继续。启动期已有的布局拒绝仍在原边界生效
- **THEN** 在配置和存储正常、仅命令隔离能力不可用时，普通聊天和原有文件工具仍可工作

#### Scenario: Reject communication from the shell and descendants

- **WHEN** 已实际运行的程序及其后代尝试访问受控主机回环、其他网络和工作区可见的宿主 Unix 套接字，或试图放宽执行权限
- **THEN** 程序能观察到限制生效，宿主没有收到连接或消息。即使保留的文件描述符可用于通信，也不得交给用户程序
- **THEN** 用户程序报告限制并主动返回非零码时按真实结果交付，不能改报沙箱启动失败

#### Scenario: Decline execution when isolation cannot be established

- **WHEN** 构建缺少适配、受支持的构建在特权身份或受限系统上不能建立隔离，或调用绕过正常入口直接请求内部启动
- **THEN** 缺少适配返回 `unsupported_platform`。在确认未运行且隔离条件不成立时返回 `sandbox_unavailable`。直接请求内部启动无有效授权，不能执行命令或改变宿主挂载
- **THEN** 不附带辅助进程退出码、底层诊断、环境值或自动重试

### Requirement: Linux process identity and outcome remain verifiable through cleanup

系统 MUST 在放行前建立可持续观察和终止的受控进程身份。创建辅助进程、隔离就绪、放行、Shell 实际启动与退出须能分别判定。隔离准备与运行 SHALL 共用从受控进程交接开始的一份超时，不能等待就绪后才开始计时或在 Shell 启动时重置。审批等待不消耗命令时限。停止先被接纳或放行时已观察到取消或时限耗尽，MUST 禁止启动。放行先被接纳，后续停止必须完成回收，失去回执不得重发许可。

系统 SHALL 在正常退出时清理剩余受控进程，取消和超时先请求终止再有界升级。宿主消失时，本次执行不能脱离宿主继续作为后台任务运行。不得从辅助进程退出码、输出文本、单一信号发送成功或管道关闭推断 Shell 结局或回收完成。释放身份后不得对旧编号操作。无法确认命令结局或进程与读端清理时 MUST 按已有不确定结果契约关闭。关闭超时不能放弃资源、释放线程租约或允许新一轮。

#### Scenario: Observe a fast exit and distinguish an infrastructure failure

- **WHEN** 一次隔离准备失败，另一次 Shell 已成功启动并立即返回相同的非零码，退出和最后一条证据同时到达
- **THEN** 第一次没有用户退出码和辅助输出。第二次保留真实双流、确定退出码与 `success/ok`。真实退出和停止相遇时只确认一个终态

#### Scenario: Cancel at the launch boundary

- **WHEN** 取用资源时已取消、隔离已就绪但尚未放行时取消，或放行后用户命令已输出就绪标记才收到中断
- **THEN** 放行前取消的两种调用都不能执行用户命令，也不误报目录违规或启动失败。放行后中断停止本次命令和受控后代。确认清理后均只交付一次取消结果

#### Scenario: Apply the timeout to setup and execution together

- **WHEN** 隔离准备迟迟不就绪，或耗用部分时限才开始运行 Shell
- **THEN** 到期即停止，第一种情况始终没有用户命令副作用，第二种情况只得到剩余时限。确认停止后按 `timed_out` 交付，不能迟到放行或再启动一次

#### Scenario: Finish or terminate a command with remaining children

- **WHEN** Shell 先退出而后代更换进程组或保留输出管道，或命令超时且后代忽略温和终止
- **THEN** 正常路径保留 Shell 的真实退出结果，超时路径有界升级。受控进程已结束、回收和双流处理已确认时，强停可保留 `timed_out` 或 `cancelled`，缺少真实退出码时保持未知，不将监控进程的信号当作用户退出码
- **THEN** 宿主在准备或运行时消失也不得留下可继续执行的受控进程。恢复不接管或重开旧进程

#### Scenario: Lose confirmation after release

- **WHEN** 放行后启动或退出证据缺失、矛盾且没有可信停止结论，监控进程意外消失，或受控进程终止和读端排空无法确认
- **THEN** 以 `outcome_uncertain` 阻止后续副作用，排空超期使用 `output_cleanup_incomplete`。禁止宣称未运行、伪造退出码或自动重试。仍在进行的清理由原所有者负责
- **THEN** 日志健康时按模型调用顺序配对剩余取消结果和原生输出，只关闭本轮一次。提交无法确认时遵守已有持久化失败规则，不宣称已提交

### Requirement: Linux capture and recovery preserve the original command evidence

辅助进程的诊断、启动协议和宿主路径 MUST NOT 混入进度、预览、保存文件、Session 或 Provider 请求。系统 SHALL 依照现有双流预算、保存授权和恢复规则结算，包括启动中止、部分输出、提交中断和退出码未知的调用。独立的保存、丢弃或归还失败 MUST NOT 推翻已确认的进程结局。

#### Scenario: Settle captured resources on refusal and interruption

- **WHEN** 已预留保存资源后隔离被拒绝，或已产生输出后取消、超时或失去执行结论
- **THEN** 确认结束且为空的流不发布，未进入结算或未确认结束时不推测删除。读写者退出后各自结算并最终归还一次，预留保持到归还完成
- **THEN** 已观察的用户输出仍受原预算和完整性约束。保存不可用时继续排空，独立清理失败对宿主可见。没有结果确认和当前线程授权的文件不可读

#### Scenario: Preserve output and native continuation after restart

- **WHEN** 两家协议各自的 Linux 命令产生超过实际预览额度的双流输出，分别从同一份已确认历史连续执行和恢复
- **THEN** 按原次序和额度保留预览、各流统计、截断说明及授权前缀。每家原生项顺序、调用配对、后续请求规范字节和缓存指纹均与其连续路径一致
- **THEN** 恢复不依赖当前环境能否建立沙箱，不重询批准、不创建进程、不重算预览

#### Scenario: Recover on each side of the durable execution boundary

- **WHEN** 分别在仅有就绪、已有批准缺少开始、已有开始缺少结果、已有结果缺少原生输出时中断
- **THEN** 前两种分别按 `session_interrupted_before_approval`、`session_interrupted_before_execution` 关闭，第三种按 `outcome_uncertain` 关闭，第四种复用冻结结果。每种都只补充原协议需要的配对，禁止重做命令

### Requirement: A foreground command has exactly one eligible handoff

只有交互用户明确触发且受限 Shell 就绪满 2 秒、仍在原时限内、收到有效观察且未进入停止或清理、本次调用是工具组最后一项、会话没有其他未结算命令时，系统才 SHALL 允许交接。冻结的调用若有匹配的同步或异步 PostToolUse 或 PostToolUseFailure 检查，或需随本次结果交付同步前置模型反馈，MUST 保持前台。以冻结声明是否有同步前置模型反馈义务为准，即便反馈正文尚空。必须能完整交付按原输入选择生成的回执和说明。保留改参、人审和权限检查。禁止根据时间自动交接、开放模型后台参数、提供终端输入或扩大网络、文件权限。

#### Scenario: Keep required checks in the foreground
- **WHEN** 命令后仍有同组调用、存在任一适用后置检查或尚需同步向模型交付前置反馈
- **THEN** 命令留在前台，照常完成全部检查与反馈，不得用交接提前宣布完成

#### Scenario: Use the effective command
- **WHEN** 合法前置改参后已逐次批准最终命令，不存在待交付反馈，仅文件工具有后置观察
- **THEN** 允许交接实际执行的已批准候选，保留相对目录、指纹和改写证据。无关声明不阻止操作

#### Scenario: Reject model control of background work
- **WHEN** 任一 Provider 在命令参数添加 `run_in_background` 或 `yield_time_ms`，或无交互宿主尝试启动
- **THEN** 未知字段在批准或执行前被拒绝，无交互执行仍按原权限契约关闭

### Requirement: Select one system sandbox for an approved Linux command

具备发行版受限 Bubblewrap 部署条件的 Linux 主机 SHALL 遵守批准的离线范围，使用系统工具准备一次命令。选择必须先于本次首个辅助进程，且不得由模型、工程、搜索路径、配置或审批选项指定。普通启动、安装、帮助、构建能力检查和恢复不得试运行命令。独立的 `cli/sandbox-check` SHALL 仅在用户显式请求时复用同一执行链，不能被用来运行调用者选择的命令。系统 MUST NOT 修改宿主保护、安装或配置共享组件、要求管理员权限、借用 CLI 专用授权或在失败后换路。不得把本次授权、命令、项目或凭据转交另一副本、受管执行器或外部环境。每次只依据当次固定来源和执行证据选择和验证，不根据安装方式、发行版版本、上次实测、已有审批或错误输出决定是否放行。

#### Scenario: Use the daily CLI on a protected Ubuntu installation

- **WHEN** 普通用户在具备发行版工具及默认保护的 Ubuntu 26.04 上，分别通过两家 Provider 请求从工作区子目录运行离线命令
- **THEN** 仍展示同样的命令、相对目录和逐次审批，默认 No。批准与执行开始均确认持久化后才启动一次准备，命令仅执行一次
- **THEN** 保留工具目录和原生调用配对，审批绑定涵盖程序单文件范围与挂载传播方向的当前策略。旧批准不得覆盖改变后的范围。拒绝、过期响应或执行接纳前取消均不启动辅助进程

#### Scenario: Decline an unavailable or untrusted system tool

- **WHEN** 安装形态不明、已选工具消失、可由普通用户替换、带额外特权、准备被拒绝或无法确认隔离，且已确认用户命令未运行、资源已收回
- **THEN** 按 `sandbox_unavailable` 结束，现有命令详情给出简短提示。不得显示 Shell 退出码、泄露底层诊断、询问扩大权限或自动重试
- **THEN** 普通聊天和独立文件工具仍按原权限可用，已提交的修改不回滚，失败不代表项目验证成功。可执行文件存在、系统版本或以往成功均不能批准下一次执行

#### Scenario: Preserve independent native execution

- **WHEN** 首次选择前已确认缺少完整的发行版部署
- **THEN** 原生隔离能独立满足条件时只按原生路径执行，无新增依赖或程序挂载。仅有规则文件不会禁用已可用的原生隔离。两条路径都不得在尝试失败后改用另一条，不放开 Hook、Git 审阅或无交互执行
- **THEN** 缺少工具且原生隔离也不成立时拒绝执行，不能通过新增或借用授权继续

#### Scenario: Keep a single release decision after a diagnostic

- **WHEN** 早先显式实测成功，但本次审批被拒绝、实际工作区不安全或已选组件发生变化
- **THEN** 拒绝时零启动。批准后仍须在开始事实持久化后独立核验，本次运行条件不满足时不放行命令、不切换后端、不发起诊断。诊断不读写正式调用的审批、执行和输出事实

#### Scenario: Select once from the actual distribution deployment

- **WHEN** 主机只有附加包的备用规则、固定部署明确缺项，或查询固定来源时发生权限拒绝
- **THEN** 仅明确缺项时保留原生路径的独立准入。不能按备用文件选路或将访问失败当作缺项。已选发行版后，即使原生在其他环境曾成功，本次失败也不得再启动另一条路径
- **THEN** 检查及正式调用使用同一选择逻辑。安装位置、规则文件及版本变化不产生可复用的放行结论。如未选定任何路径或准备失败，不自动运行另一项检查、修复系统、改用内置工具或脱离隔离执行

### Requirement: Verify the final workspace produced by the system tool

系统工具准备的初始视图 MUST 与审批的离线工作区一致。系统 SHALL 在放行前确认实际来源、最终可见范围、工作目录身份、只读边界、挂载传播方向、隔离权限和内层监督程序身份。系统 SHALL 复用当前运行映像，不为每次调用复制整份程序，也不保留跨调用副本。准备权限、控制通道和用于验证来源的文件描述符不得交给用户命令或后代。

发行版路径 SHALL 额外允许经验证的当前用户标准安装单文件。用户批准前须知该可执行文件可能在隔离中可读、可执行。Linux 候选身份必须绑定新范围，不能复用旧范围的审批，也不得把真实路径、诊断、账号、安装类别或本机状态注入稳定工具定义及 Provider 请求。

#### Scenario: Expose only the approved executable

- **WHEN** 系统工具准备的当前程序已经属于本次核准可读范围，或属于明确批准的公开系统 CLI 单文件
- **THEN** 在本次私有根内仅增加该程序的只读可执行绑定。后者必须由系统持有、普通用户不可替换或修改。两者均不得附带额外特权
- **THEN** 命令可以看到这个文件，不因此获得安装目录、相邻文件或宿主进程视图。再次执行该文件不会获得原控制通道、执行许可或额外权限。清理后不留副本

#### Scenario: Reject a mismatched executable before sending the command

- **WHEN** 读根外的私有安装不满足本次允许的单文件条件，或程序在交接期间发生删除、替换、重定向，或实际运行对象与固定来源不能确认为同一文件
- **THEN** 不向未核准的进程传递命令正文，不启动用户命令。不改用安装路径、目录映射、临时复制或开放宿主进程视图继续执行

#### Scenario: Use only the approved view

- **WHEN** 普通工程通过准备，Shell 从审阅的目录执行读取、写入和离线测试
- **THEN** 初始视图仅授予工作区持久写入，临时目录与 HOME 每次独立，系统目录按原清单只读。命令无宿主终端、凭据、私有存储或额外可用句柄
- **THEN** 后代仍受同一过滤和权限限制，不能访问宿主回环、外网或宿主套接字，也不能操作挂载或取得更高权限

#### Scenario: Allow inbound mount events from the host

- **WHEN** 放行前检查已确认授权对象、权限和可见内容符合要求，工作区或系统目录只接收宿主的挂载事件
- **THEN** 允许执行本次获批命令。仅有上游传播关系不等于已经带入子挂载，不要求宿主修改共享设置
- **THEN** 放行后宿主独立在工作区空子目录挂入只读临时文件系统再卸载，运行中的命令可看到对应变化并正常结束。宿主不出现沙箱私有挂载，命令和后代始终不能自行挂卸载或提权

#### Scenario: Preserve only the approved devices

- **WHEN** 发行版工具向沙箱逐项映射核准的 null、zero、random、urandom 四个字符设备
- **THEN** 实际对象、设备号和用途符合授权时允许正常使用，不因设备挂载可写而拒绝。目标替换、额外设备或暴露宿主设备目录均须在放行前拒绝
- **THEN** 设备权限不得扩大到系统目录、普通文件或绑定的 CLI

#### Scenario: Reject a change between approval and release

- **WHEN** 放行前检查发现来源或目录被替换、移出工程，最终视图包含额外子挂载或遮盖内容，存在向宿主传播挂载的路径，或无法验证实际边界
- **THEN** 目标命令零启动，不换目录、不修改宿主挂载、不在工程中建占位文件。私有存储冲突仍返回 `unsafe_storage_layout`
- **THEN** 仅凭根目录身份相同或准备前检查成功不得放行。直接调用内层入口或交接身份不符也不能运行命令

#### Scenario: Prove the active confinement before handing off a command

- **WHEN** 主机已有发行版受限部署且当次选定系统工具，用户逐次批准一条命令或显式运行固定检查
- **THEN** 仍须从实际外层和内层进程核验既有强制策略、内核凭据与 pidfd、受限身份和命名空间。核对内层执行对象与当前程序一致，再允许交接命令。放行前复核来源、最终视图和进程存活
- **THEN** 策略未生效、身份不可判定、映像不符或真实视图未通过时，禁止放行。不得仅以规则已安装、辅助启动、父进程退出或程序名称匹配替代上述核验。清理不确定时保留不确定结论

#### Scenario: Bind only the running user installation

- **WHEN** 当前程序位于本账号受保护的 `.local/bin/easycode`，不在已核准读根内，发行版隔离已选定
- **THEN** 仅当从实际运行映像与无链接目录链独立确认普通文件、调用者属主、单链接、无额外特权、无其他主体可写、挂载与对象身份一致且私有存储安全，才可将该对象只读绑定到既有固定位置
- **THEN** 不从 PATH、启动参数、环境或相同文件名选择程序，不暴露安装目录、其他文件或新的写入范围。放行前还须确认最终视图、实际内层程序和目录身份。原生隔离不新增此绑定

#### Scenario: Refuse stale private images and conflicting storage

- **WHEN** 安装位于不受信任的目录链、链接或别名下，或准备期间文件或目录被替换、删除或移出受信范围
- **THEN** 已确认未放行且清理完成时按 `sandbox_unavailable` 拒绝。若私有布局检查确认冲突则保留 `unsafe_storage_layout`。停止或清理不确定仍按原优先级结算，不能按路径另找程序
- **THEN** 更新后仍运行的旧进程不得借新文件启动，新启动的 CLI 须重新核验。既有完成记录的原生输出、顺序和请求指纹按原契约恢复，不从当前安装推断历史

#### Scenario: Preserve distinct approval and provider identities

- **WHEN** 两个安装位置在同一平台新策略下收到完全相同的命令和预算，或调用方提交此前可见范围的批准
- **THEN** 前两者候选指纹一致，旧范围批准无效。仍需匹配调用身份及本次单次批准。两家工具目录、缓存前缀、调用配对与无交互拒绝行为不因安装变化而改变

### Requirement: Retain command ownership across the system tool

外层进程、内层监督和 Shell 的状态 MUST 分别确认。准备和运行 SHALL 共用从受控进程交接开始的期限、唯一放行决定和同一清理责任。不得将系统工具的启动、输出、退出或管道关闭作为用户命令结局。

#### Scenario: Cancel before the inner process is identified

- **WHEN** 只有外层进程启动，内层身份仍未送达、被截断、重复或与当前调用不符，期间发生取消或强停
- **THEN** 不允许启动 Shell，身份通知不等于隔离就绪。迟到的身份和未接管的句柄必须收回。不能确认内层已结束时不得仅凭外层退出报告清理成功

#### Scenario: Stop during preparation or after release

- **WHEN** 仅有子进程创建通知、准备尚未完成，或就绪与停止请求同时到达，或停止在放行后到达
- **THEN** 停止先接纳或放行时已取消、已到期，Shell 零启动。放行先接纳则只停止和收回本次执行，不重发许可，不重置时限
- **THEN** 只有真实 Shell 启动才能开始计算后台提示时间。转后台只交接等待，同一进程和输出继续受管，回执和最终结算各至多一次

#### Scenario: Distinguish a real exit from supervisor failure

- **WHEN** 一次准备失败，另一次 Shell 启动后迅速以相同非零码退出，并在退出前写入两路输出
- **THEN** 前者没有用户退出码或辅助输出，后者保留真实退出码和两路用户输出。退出与最后回执同时到达仍只结算一次
- **THEN** 恢复继续使用原生记录和已保存的输出证据，即使系统工具已不可用也不重新执行

#### Scenario: Lose a supervisor or the host

- **WHEN** 宿主或外层工具在准备或运行阶段消失，或后代在 Shell 退出后仍持有输出管道
- **THEN** 未放行的命令不能启动，已运行的命令与后代不得脱离监督继续执行。宿主仍在时须由原所有者分别确认内外层结束和双流收尾。并发调用的进程、通道和结果不得串用
- **THEN** 放行后结局无法确认或清理不明时按 `outcome_uncertain` 阻止后续副作用。关闭超时不放弃清理，不使用已释放的进程编号
