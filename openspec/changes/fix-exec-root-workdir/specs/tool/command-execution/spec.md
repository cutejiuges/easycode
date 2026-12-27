## MODIFIED Requirements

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

## ADDED Requirements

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
