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

直接命令退出或KILL后输出排空 MUST具有独立有界期限；超期由owner关闭读端、等待reader退出并冻结已捕获输出，使用`outcome_uncertain/output_cleanup_incomplete`收口，MUST NOT把关闭pipe视为writer退出。无法Wait的直接进程仍由唯一reaper持有；结果不等于cleanup done，done前不得释放writer或接受新turn。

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

### Requirement: Command output is bounded once and projected safely

stdout 与 stderr SHALL 独立计数并保留流 identity；TUI progress可按owner观察到的chunk顺序展示瞬态近期输出，但该跨流交错顺序不得持久化或影响模型preview。每个流的内存捕获硬上限 SHALL 为 512 KiB，聚合最多1 MiB；超过预算时分别采用确定性 head/tail 保留并记录 observed bytes、retained bytes、omitted bytes 和 truncated 状态。模型 preview MUST按固定stdout后stderr顺序在冻结结果时一次生成，UTF-8 bytes 不超过 256 KiB，并以稳定省略标记明确各流中间丢弃字节；resume 不得按新预算重新计算。

成功 result SHALL 区分 exit code 0 与非零退出；非零退出属于已确定命令结果而不是基础设施失败。错误和 metadata 不得包含绝对路径、完整环境、底层 cause、secret 或未授权输出。系统 SHALL 从首字节暂存各流；输出可完整内联时不长期保存，否则按 session/output-artifacts 发布有界连续前缀。模型预览 SHALL 包含保存状态、可用 artifact ID、保存长度及 partial 提示，并把这些信息计入 256 KiB 上限；内存省略不等于磁盘丢失，保存失败不改变确定的进程 exit。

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

### Requirement: Command activity supports Claude-style host presentation

Runtime SHALL 发布强类型的统一 tool ready/started/progress/terminal 活动投影。仅实际请求人审时才发布独立 approval requested/resolved 投影，Hook 审查与运行状态单独呈现。高频 progress 不得写入 JSONL Session。progress MUST 绑定合法 session/thread/turn/invocation identity，携带规范化命令摘要、相对 workdir、elapsed time、累计行/字节、truncated 状态和有界近期输出，不得携带完整环境、绝对路径、PID、Provider wire 或未截断输出。

TUI SHALL 以 Claude Code 风格显示 Shell、紧凑命令、Waiting/Running、至多三行近期输出和最终 exit/timeout/cancelled/truncated 状态；完整命令、相对工作目录、耗时与精确输出规模可在详情查看；普通视图不得显示 ledger、sandbox 内部类型或 invocation ID。无交互headless SHALL按approval契约拒绝Exec；`--print`继续只在turn durable完成后输出最终assistant文本，JSONL模式不输出命令progress或内部RuntimeEvent。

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
