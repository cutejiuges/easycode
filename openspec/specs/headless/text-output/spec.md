# headless/text-output Specification

## Purpose

定义 EasyCode 单 turn headless 宿主的命令行输入、最终文本和版本化 JSONL 输出契约，使脚本与 CI 能在不依赖 TUI、Provider wire 或 Session 内部记录的前提下可靠运行、取消并恢复文本会话。

## Requirements

### Requirement: CLI selects one explicit headless output mode

CLI SHALL 提供 `--print` 文本模式和 `--json` JSONL 模式；未指定 `--input-format stream-json` 时，任一模式都 SHALL 在提交恰好一个新 turn 并收口资源后退出。两个输出模式 MUST 互斥，并 SHALL 与现有 `--config <path>`、`--resume <thread-id>` 或 `--continue` 组合使用。`--resume` 与 `--continue` MUST 互斥。`--json --input-format stream-json` SHALL 切换到独立的长期流式控制契约，而 `--print` MUST NOT 与 stream-json 输入组合。根命令未选择子命令、帮助、版本或任一 headless 输出模式时，只有无剩余位置参数的合法输入 SHALL 启动 TUI。TUI 同样可以显式使用 `--resume` 或 `--continue`。

仅凭参数即可判定的结构错误（含显式空配置路径或空恢复目标）、同时指定两个 headless 输出模式、同时指定 `--resume` 与 `--continue`、在普通交互模式提供任何位置参数、在一次性模式提供超过一个位置参数，或违反流式输入模式的组合约束 SHALL 作为用法错误在读取 stdin、加载配置、创建或读取 Session、打开 Catalog 或调用 Provider 前失败，正常诊断或按隔离规则抑制时退出码为 `2`。需要读取 stdin 才能判定的 prompt 错误按一次性输入规则处理。`--version` SHALL 继续不要求 Provider 配置、Catalog 或 prompt。

单次模式的参数诊断 SHALL 沿用输出隔离。只依据解析器在出错前已经选中的 `--json` 或 `--print`，不重新扫描参数值、位置参数或 `--` 后的内容。显式帮助沿用原通道。

#### Scenario: Isolate early and prompt diagnostics

- **WHEN** `--json --config= X`、`--json --no-such-opt X`、`--print --resume= X`、多个一次性参数或空白 stdin 触发用法错误，stdout 和 stderr 指向同一管道、同一普通文件或同一套接字端点
- **THEN** 返回 2，不写人类诊断或机器帧。独立 stderr 仍显示安全用法，无法确认诊断独立时放弃该诊断

#### Scenario: Run text headless mode

- **WHEN** 用户执行 `easycode --print "hello"`
- **THEN** 应用提交一次文本 turn、输出其文本结果并退出

#### Scenario: Run JSONL headless mode

- **WHEN** 用户执行 `easycode --json "hello"`
- **THEN** 应用提交一次文本 turn并只向 stdout 输出既有一次性 JSONL 协议事件

#### Scenario: Run streaming JSONL headless mode

- **WHEN** 用户执行 `easycode --json --input-format stream-json` 且 stdin 不是终端
- **THEN** CLI 使用 `headless/stream-control` 契约持续接收命令，而不尝试把完整 stdin 解析成一个 prompt

#### Scenario: Continue in headless mode

- **WHEN** 用户执行 `easycode --print --continue "hello"` 或 `easycode --json --continue "hello"`
- **THEN** CLI 允许该组合，并在 Session 自动选择和恢复成功后提交恰好一个新 turn

#### Scenario: Reject conflicting modes

- **WHEN** 用户同时指定 `--print` 和 `--json`，诊断正常交付或按隔离规则抑制
- **THEN** CLI 在加载 Provider、创建 Session 或发起网络请求前以退出码 `2` 失败
- **THEN** 有独立诊断通道时错误写入 stderr，stdout 保持为空

#### Scenario: Reject stream input with text output

- **WHEN** 用户同时指定 `--print` 和 `--input-format stream-json`，诊断正常交付或按隔离规则抑制
- **THEN** CLI 在读取 Session、Catalog 或 Provider 配置前以退出码 `2` 失败
- **THEN** stdout 保持为空

#### Scenario: Reject conflicting Session selectors

- **WHEN** 用户同时指定 `--resume <thread-id>` 和 `--continue`，诊断正常交付或按隔离规则抑制
- **THEN** CLI 在打开 Catalog、读取 journal、加载 Provider 配置或创建 Session 前以退出码 `2` 失败
- **THEN** 有独立诊断通道时错误写入 stderr，stdout 保持为空

#### Scenario: Preserve interactive default

- **WHEN** 用户以合法聊天选项启动根命令，未选择帮助或版本，未指定 `--print` 或 `--json` 且无剩余位置参数
- **THEN** CLI 按现有行为启动 TUI，且不把 stdin 解释为 headless prompt 或流式控制协议

#### Scenario: Reject leftover arguments in interactive mode

- **WHEN** 用户输入 `easycode hello`、`easycode -- hello` 或 `easycode --continue hello`
- **THEN** 返回 2，提示用法，stdout 为空，不消费 stdin 或打开配置、会话、网络

#### Scenario: Preserve explicit headless prompt separation

- **WHEN** 用户输入 `easycode --print -- --help` 或 `easycode --json -- resume`
- **THEN** 唯一位置参数按原有一次性 prompt 规则处理，不显示帮助或启动选择器，原有 stdin 拼接及退出规则保持不变

#### Scenario: Distinguish input content from a read failure

- **WHEN** 用户指定 `--print -` 或 `--json -`，stdin 内容仅含空白、不是合法 UTF-8 或超过 4 MiB，或者底层读取发生错误
- **THEN** 有界读取后，内容错误在诊断正常交付或按隔离规则抑制时返回 2，读取错误返回 1。两者均在配置加载前结束，stdout 为空，不生成 JSONL 事件，不回显输入，保留原有管道取消、诊断隔离及清理规则

### Requirement: Headless prompt resolution is deterministic and bounded

Headless SHALL 接受一个可选位置参数作为 prompt。位置参数缺失或恰好为 `-` 时，应用 MUST 从 stdin 读取 prompt；位置参数缺失且 stdin 是终端时 MUST 作为用法错误失败。存在普通位置参数且 stdin 不是终端时，非空 stdin SHALL 作为附加上下文，以 `prompt + "\n\n<stdin>\n" + stdin + optional-newline + "</stdin>"` 的确定形状组成最终输入；stdin 为空时 SHALL 只使用位置参数。

组合后的输入 MUST 是合法 UTF-8、去除外围空白后非空，且 UTF-8 编码总长度不得超过 4 MiB。stdin 读取 MUST 有界，不能先无界分配后再检查。空输入、非法 UTF-8 或超限输入 SHALL 在创建或修改 Session、生成 turn ID、发起 Provider 请求前失败；输入结构错误在诊断正常交付或按隔离规则抑制时返回 `2`，独立诊断交付失败或底层 stdin 读取错误均返回 `1`。错误不得回显完整 prompt 或 stdin 内容。

#### Scenario: Read the prompt from piped stdin

- **WHEN** 用户未提供位置参数且通过非终端 stdin 输入 `hello`
- **THEN** Provider 收到的当前 turn 文本为 `hello`

#### Scenario: Force stdin with a dash

- **WHEN** 用户以 `-` 作为位置参数并提供 stdin
- **THEN** 应用读取 stdin 作为完整 prompt，即使入口将 stdin 标记为终端

#### Scenario: Append piped context to an explicit prompt

- **WHEN** 位置参数为 `summarize` 且非终端 stdin 为不带尾部换行的 `content`
- **THEN** Provider 收到 `summarize\n\n<stdin>\ncontent\n</stdin>`

#### Scenario: Reject missing terminal input

- **WHEN** 用户未提供位置参数且 stdin 是终端，诊断正常交付或按隔离规则抑制
- **THEN** CLI 以退出码 `2` 失败，不创建 Session 或调用 Provider

#### Scenario: Reject invalid or oversized input without side effects

- **WHEN** 组合输入不是合法 UTF-8、仅含空白或超过 4 MiB，独立 stderr 可用
- **THEN** CLI 返回安全英文用法错误且不创建 journal、不分配 turn、不调用 Provider

### Requirement: Text mode publishes only a durably completed final answer

`--print` SHALL 按事件顺序聚合本次 turn 的 `assistant_text_delta`，但 MUST 仅在收到对应的 durable `turn_completed` 后将聚合结果写入 stdout。输出 MUST 不包含 prompt、既有 transcript、Session ID、状态文本、日志或事件 envelope；结果若没有尾部换行 SHALL 追加一个换行，已有尾部换行不得重复追加，空成功结果 SHALL 输出一个换行。

turn 失败、取消、事件协议错误或在成功终态前关闭时，文本模式 MUST 丢弃已聚合的部分文本，stdout 保持为空，安全英文摘要写入 stderr，并以退出码 `1` 退出。最终 stdout 写入失败同样 SHALL 返回退出码 `1`，但若 Runtime 已 durable 完成，应用 MUST NOT 伪造失败记录、回滚或重放已提交 turn。

#### Scenario: Print a completed answer

- **WHEN** Runtime 依次产生文本 `hel`、`lo` 和 durable `turn_completed`
- **THEN** stdout 恰好输出 `hello\n`，进程退出码为 `0`

#### Scenario: Preserve an existing trailing newline

- **WHEN** 成功聚合文本已经以换行结束
- **THEN** 文本模式不再追加第二个换行

#### Scenario: Hide partial text on failure

- **WHEN** Runtime 在产生部分文本后产生 `turn_failed`
- **THEN** stdout 保持为空，stderr 只包含安全错误摘要，进程退出码为 `1`

#### Scenario: Fail delivery after durable completion

- **WHEN** Runtime 已 durable 完成 turn，但写入最终 stdout 失败
- **THEN** 进程以退出码 `1` 退出且 Session 保留已完成事实
- **THEN** 应用不追加 `turn_failed` 或再次提交相同输入

### Requirement: JSON mode exposes a separate versioned event protocol

`--json` SHALL 将内部 RuntimeEvent 单向投影为 headless JSONL v1，不得直接序列化内部事件、timestamp、opaque payload、Provider wire 或 Session record。每个输出对象 SHALL 包含整数 `version: 1` 和字符串 `type`。v1 的事件集合封闭。

- `thread.started`：包含 `session_id`、`thread_id` 和布尔 `resumed`。
- `turn.started`：包含相同 `session_id`、`thread_id` 和本次 `turn_id`。
- `assistant.text.delta`：包含相同三种身份和非空 `text`。
- `turn.completed`：包含相同三种身份和 normalized `usage`。usage 必须完整包含五个公共指标及其显式状态，不得包含 Provider raw usage、成本或上下文占用。
- `turn.failed`：包含相同三种身份和 `error`。`error` 必须包含稳定英文 `code`、安全英文 `message` 和布尔 `cancelled`。
- `error`：表示 turn 建立前的启动错误或无法继续投影的本地基础设施错误，只包含安全 `error` 对象且结束当前机器流。

输出正常且事件流合法时，每次已建立的 turn MUST 先输出一次 `turn.started`，随后输出零个或多个 delta，并最终输出恰好一次 `turn.completed` 或 `turn.failed`。stdout 可用时，`thread.started` MUST 在资源创建或恢复成功后、当前 turn 事件前输出一次。进入应用后的启动失败在 stdout 可用时 MUST 只输出一个 `error`，不得伪造 thread/turn 身份或成功事件。完整交付单次 `turn.completed`、`turn.failed` 或 `error` 后，本次机器流 MUST 结束。输出不可用时按交付失败收口，不能补发缺失的事件。

JSONL v1 SHALL 支持字段级加法演进。生产者只能在已知事件中增加有文档、可选读取的字段，不得在冻结后删除、重命名或改变既有字段类型与语义。消费者 MUST 忽略已知事件中不认识的字段，但仍 MUST 拒绝未知事件类型。当前 v1 的每个 `turn.completed` MUST 包含 `usage`，即使所有可表达指标状态为 unknown。缺少 usage 的开发期旧 shape 不属于当前 v1 契约。

#### Scenario: Emit a successful new-thread sequence

- **WHEN** 新 Session 的 Runtime 产生两个文本 delta 后以 normalized turn usage 成功完成
- **THEN** JSONL 依次包含 `thread.started(resumed=false)`、`turn.started`、两个 `assistant.text.delta` 和一个 `turn.completed`
- **THEN** 全部 turn 事件携带一致且有效的 session/thread/turn ID，完成事件携带相同的 durable turn usage

#### Scenario: Emit a failed turn sequence

- **WHEN** Runtime 在 turn 建立后产生安全的 Provider 失败终态
- **THEN** JSONL 以包含对应稳定 code、message 和 `cancelled=false` 的 `turn.failed` 结束
- **THEN** 流中不出现 `turn.completed` 或伪造 usage

#### Scenario: Emit a startup error

- **WHEN** JSON 模式因配置无效而无法创建或恢复 thread，stdout 可写
- **THEN** stdout 只包含一个版本化 `error` 对象，进程退出码为 `1`
- **THEN** 对象不包含虚构 ID、配置 secret、路径或底层 cause

#### Scenario: Read a historical v1 completion without usage

- **WHEN** v1 completion schema 校验一个不含 `usage` 的 `turn.completed`
- **THEN** 该对象被拒绝为不完整的当前 v1 completion，且不得补造全零 usage

#### Scenario: Ignore an additive field on a known v1 event

- **WHEN** v1 消费者读取已知事件类型且对象中存在其不认识的新增字段
- **THEN** 消费者忽略该字段并继续处理既有字段和事件顺序

#### Scenario: Do not expose unsupported event kinds

- **WHEN** 当前实现没有完整支持 reasoning、tool 或其他未来 RuntimeEvent kind
- **THEN** JSONL v1 不声明、不输出空占位，也不把内部 payload 透传为未知机器事件

### Requirement: JSONL stdout remains machine-parseable

JSON 模式的 stdout 正常交付时 MUST 只包含 UTF-8 JSON object，每个对象占一行并以 `\n` 结束。事件 SHALL 由一个顺序 writer 写入，保持 RuntimeEvent 顺序并对下游写入施加背压。字符串中的换行、U+2028、U+2029 和其他控制字符 MUST 被编码为不会破坏逐行解析的 JSON 表示。人类诊断、日志、配置摘要、旧 transcript 和 stdout guard 标记 MUST 写入 stderr 或不产生。

因序列化、短写、断管或取消而无法完成交付时，MUST NOT 开始后续对象或回退为纯文本 stdout。此前交付的完整行仍须有效。系统已接收的当前帧前缀可能停在 UTF-8 字符或换行之前，不构成已交付事件，MUST NOT 重发、补行或追加诊断。若写失败发生在活动 turn 期间，宿主 SHALL 请求取消并继续拥有清理责任直到 Runtime 退出。进程最终返回退出码 `1`。若 stdout 已不可写，只能向可用且独立的 stderr 报告。单次命令的 stdout、stderr 指向同一管道、同一普通文件或无法确认诊断管道独立时，MUST 放弃人类诊断。

#### Scenario: Keep every output line valid JSON

- **WHEN** assistant delta 包含换行、U+2028、U+2029、引号和反斜杠
- **THEN** 消费者仍能逐行解析全部 stdout，且解码后的 `text` 与原始 delta 相同

#### Scenario: Keep diagnostics out of stdout

- **WHEN** headless 正常交付且有可报告诊断，stderr 可用且独立
- **THEN** stdout 的每个非空行都能解码为一个已声明的 JSONL v1 event
- **THEN** 诊断只出现在 stderr 且不包含 secret 或请求正文

#### Scenario: Cancel after a broken pipe

- **WHEN** 活动 turn 的 JSON writer 遭遇短写或断管
- **THEN** 宿主请求取消、等待 Runtime 清理并以退出码 `1` 结束
- **THEN** Session 不把取消前的部分 assistant 输出提交为成功历史

#### Scenario: Keep a merged diagnostic pipe free of human text

- **WHEN** 单次 JSON 以两份描述符写向同一管道，当前帧交付失败，随后出现待报告诊断
- **THEN** 即使此时管道恢复可写，也没有重发、额外换行、其他帧或人类文本，退出码为 `1`

### Requirement: Headless cancellation and stream closure have one outcome

当进程上下文在活动 turn 期间取消时，headless 宿主 SHALL 将根取消传递到该回合。仍需主动中断时由唯一控制方请求一次中断，并继续消费或等待 Runtime 清理直到获得唯一终态或事件 channel 关闭。Runtime 的 durable terminal SHALL 决定回合成功或失败。取消与 completed 竞态不得让 headless 同时报告成功和失败。已交付的成功或失败终态 MUST NOT 因迟到取消而被改写。

事件 channel 在唯一终态前关闭、事件身份与当前 turn 不一致、payload 无法严格解码或出现首版不支持的 RuntimeEvent kind SHALL 被视为 `stream_protocol_error`，以退出码 `1` 结束且不得输出成功。JSON writer 仍可用时 SHALL 输出一个终止性的 `error`。文本模式 SHALL 保持 stdout 为空并只向可用的独立 stderr 输出安全摘要。

单次命令的输出不可用时 MUST 停止该流的全部后续交付，沿用输出失败和退出码 `1`。即使首帧、最后一帧或错误帧没有交付，宿主也 MUST 保留已接纳写入的确定结果，等待原运行器、控制循环和最终资源清理。输出解除阻塞不能替代最终 Sync 和关闭。已有业务终态的日志 MUST NOT 因交付失败追加另一终态、重新提交输入或重跑工具。

#### Scenario: Cancel an active JSON turn

- **WHEN** 根 context 在 JSON 模式的活动 turn 中取消且 Runtime 发布取消失败终态，stdout 可写
- **THEN** JSONL 以 `turn.failed` 结束，其 code 为 `user_cancelled` 且 `cancelled=true`
- **THEN** 进程在清理完成后以退出码 `1` 退出

#### Scenario: Completion wins a cancellation race

- **WHEN** Runtime 已 durable 发布 `turn.completed` 后根 context 才被取消，所需输出完整交付且清理成功
- **THEN** headless 只报告成功终态并以退出码 `0` 结束

#### Scenario: Detect a stream closed before terminal

- **WHEN** RuntimeEvent channel 在没有 `turn.completed` 或 `turn.failed` 时关闭
- **THEN** headless 不输出成功，并以安全 `stream_protocol_error` 和退出码 `1` 结束

#### Scenario: Cancel with a blocked active delta

- **WHEN** 单次 JSON 回合仍在采样，正文增量已写入部分字节，下游保持连接但不消费，此时根取消，采样尚未完成且取消胜出
- **THEN** 写入停止，活动回合按原取消流程收口，会话写入健康时仅有一次 `turn_failed`，不可用 stdout 不追加任何事件
- **THEN** 保留清理责任直到最终关闭，进程以退出码 `1` 结束，另一进程可重新取得同一租约，重复恢复不产生重复调用或终态

#### Scenario: Delivery stalls after durable completion

- **WHEN** 已提交 `turn_completed`，单次文本最终答复或 JSON 成功终态因管道已满无法交付，此时根取消
- **THEN** 按输出失败以退出码 `1` 结束，日志保持原成功终态及用量，不补写失败，不重发已交付前缀
- **THEN** 最终清理后同一线程可再次独占打开，恢复保留原成功回合

### Requirement: Exit status and public errors are stable

headless SHALL 在 turn durable 成功、所需输出完整交付且最终清理成功时返回退出码 `0`，在配置、Session、Provider、stream protocol、回合取消、序列化、输出或清理失败时返回退出码 `1`，在 CLI 参数或 prompt 结构无效且未发生诊断交付失败时返回退出码 `2`。单次 JSON 运行错误在机器流尚未结束且可写时 SHALL 通过声明的机器事件报告。进入应用前的输入错误、文本模式和 CLI 用法错误 SHALL 通过可用的独立 stderr 报告。

单次成功结果已交付后出现独立清理失败，MUST 保留已交付结果，以退出码 `1` 和可用的独立 stderr 报告清理失败。已有失败时保留原始原因、已报告状态和独立清理结果，不重复报告。一次性用法错误在诊断正常交付、与 stdout 同目标或无法确认独立而主动抑制时 SHALL 返回 `2`。已确认独立的诊断通道准备失败、短写、断管或因取消无法交付时 SHALL 返回 `1`。无需诊断的成功路径不因该通道不可用而失败。诊断不可写时 MUST NOT 改用 stdout。

所有对外错误 MUST 只使用稳定英文 code 和安全英文 message。底层 cause、API key、Authorization、Cookie、敏感 Header、base URL 凭据、完整 prompt、stdin、Provider 正文和 Session opaque payload 不得进入 stdout、stderr、fixture 或 snapshot。

#### Scenario: Return success only after output delivery

- **WHEN** turn durable 完成，所选模式的输出全部写入成功且清理成功
- **THEN** 进程退出码为 `0`

#### Scenario: Classify a usage error

- **WHEN** 用户提供冲突模式、多个 prompt 参数或缺失必需输入，且诊断正常交付或按隔离规则抑制
- **THEN** 进程退出码为 `2`，且不创建或修改 Session

#### Scenario: Fail consistently on an unusable independent diagnostic pipe

- **WHEN** 已确认独立的 stderr 管道不能借作写端，用户分别提供显式空配置路径、多个一次性参数或空白 stdin
- **THEN** 三种用法错误均 SHALL 返回 1，stdout 为空，不加载配置或创建会话，不重试或改道

#### Scenario: Handle interrupted socket output

- **WHEN** 在 macOS 或 Linux 上，单次命令写入独立诊断套接字或 stdout 套接字时对端已关闭，或写入阻塞期间收到 SIGINT 或 SIGTERM
- **THEN** 交付失败 SHALL 退出 1，不能因 SIGPIPE 终止或等待对端恢复。撤销等待、复原原描述符标志并关闭副本，诊断不改投 stdout。用法错误在诊断正常交付或同目标抑制时仍返回 2

#### Scenario: Cancel a borrowed diagnostic socket under backpressure

- **WHEN** 独立诊断套接字已满且对端不再读取，确认真实子进程已借入写端且该端不可写后发送 SIGTERM
- **THEN** 命令 SHALL 在对端仍不读取时返回 1，stdout 保持为空，归还时原阻塞标志已复原。借入和不可写只能证明存在背压，不能证明已经执行写等待

#### Scenario: Wake a socket write wait on cancellation

- **WHEN** 借入的套接字写入实际返回 EAGAIN，对端保持打开且不读取，取消发生在写等待前后
- **THEN** 写端 SHALL 进入阻塞等待，由取消唤醒端的就绪事件独立解除并报告取消。不得持续重试不可写的套接字。验证须经过实际 Write 路径，核对取消结果、清理结果和原标志。该行为验证只证明写端依赖唤醒端就绪，不据此断言等待期间的 CPU 使用或排除所有轮询实现

#### Scenario: Release the failed borrowed socket before reuse

- **WHEN** 借入套接字的写入因取消失败，经本地用法输出的普通清理路径归还，或按单次命令的顺序最后归还独立诊断端
- **THEN** 两条路径均 SHALL 恢复原标志并关闭各自的私有副本，不重复报告错误。每条路径均须在同一进程内、复用端点前独立核对副本已释放且原端点仍可用。编号已被其他资源复用时不得误报，不能以进程退出或仅复原标志证明副本已关闭

#### Scenario: Redact a nested failure cause

- **WHEN** 底层错误链包含 API key、请求正文或敏感 URL
- **THEN** headless 对外输出只包含映射后的稳定 code 和安全 message

#### Scenario: Preserve success delivery when final cleanup fails

- **WHEN** 单次 `turn.completed` 或成功文本已完整交付，随后应用或命令行资源清理失败
- **THEN** 退出码为 `1`，仅在独立且可用的 stderr 发出安全诊断。成功终态、用量和已交付内容不变，不追加 `error` 或 `turn.failed`
- **THEN** 如果 stdout 和 stderr 合并到同一普通文件，文件中只保留已交付的结果，不追加诊断

#### Scenario: Keep the original failure across cleanup

- **WHEN** 单次 JSON 已交付 `turn.failed` 或 `error`，或 stdout 已发生交付失败，清理又失败
- **THEN** 仍以退出码 `1` 结束，保留主因及清理结果，已报告的错误不重复报告，损坏的流没有新内容
### Requirement: Headless validates internal reasoning without publishing it

一次性 print、json 及 stream-json SHALL 严格校验内部推理 scope/stage、提交来源/绑定和失败 sample resolution，再消费而不生成新的外部输出。正常成功 sample 不允许未关闭块；失败/取消允许活动块由真实 sample resolution 一次闭合。input commit 不能冒充 sample commit，提交不确定或已保存后的失败不能被解码为新的外部成功事件。

推理文字、unavailable、范围、映射、内部身份和保存状态 MUST NOT 混入最终回答、stderr 或外部 JSONL；既有外部词汇、字段、响应顺序、退出、背压、EOF drain 和 cleanup owner 保持不变。未知内部事件、非法字段/状态、错配身份及 terminal 后事件仍按安全 stream_protocol_error 失败；不能用忽略全部未知事件实现。Provider 边界已消费的合法迟到 done 不应再作为内部事件到达。

#### Scenario: Preserve all three output modes
- **WHEN** 两家 Provider 分别返回推理、工具和普通回答，在三种模式运行
- **THEN** stdout 只含既有回答/机器事件，推理正文、占位提示和新增内部解析均不出现

#### Scenario: Close incomplete reasoning on a genuine failure
- **WHEN** 若干推理块只有 Started/Delta，随后收到合法 not_committed 或 uncertain sample failure resolution
- **THEN** 校验状态收口一次，外部沿既有失败 code/message 结束，不因缺块 Completed 再报第二个错误

#### Scenario: Reject malformed internal reasoning
- **WHEN** 内部推理/提交/失败解析含重复字段、null、错配 sample、非法绑定或终态后事件
- **THEN** 按既有安全协议错误收口且保留 owner 清理，不伪造成功，不泄漏载荷

### Requirement: Single-turn CLI pipes can be interrupted without peer progress

macOS 和 Linux 的单次 `--print`、`--json` 命令完成模式分派后，根取消 SHALL 解除对标准管道输入、输出和相关诊断的等待，覆盖 SIGINT 和 SIGTERM。即使对端仍打开且不再读写，退出也 MUST NOT 依赖对端发送 EOF、恢复消费或主动断管。未取消时 SHALL 保留原有输入上限、顺序、背压和输出格式，不给健康的慢读写添加超时。

取消后仍可立即交付的内容 SHALL 由唯一写入者按序处理。若继续交付需要等待对端，宿主 MUST 停止写入并按输出不可用处理。输出失效对本次命令不可逆。安全诊断只发往可用的独立 stderr，不能在取消时再等另一个塞满的管道。宿主 MUST 保留借入端点的所有权归属，正常、取消及部分准备失败路径均须恢复本次改动的阻塞标志并释放自有资源。恢复或释放失败按清理失败处理。

#### Scenario: Cancel incomplete piped input before application startup

- **WHEN** 无位置参数、显式 `-` 或普通参数附加 stdin 的单次命令仍在等管道输入，已有部分正文但尚未 EOF，此时根取消
- **THEN** 命令无需关闭写端即以退出码 `1` 退出，stdout 为空，只向可用的独立 stderr 报告 `input_read_failed`，不回显输入，不把部分正文或已有参数当成完整输入
- **THEN** 不加载配置、查询 Catalog、创建或修改会话、接纳回合或调用 Provider

#### Scenario: Preserve backpressure while the command remains live

- **WHEN** 下游暂时停止读取且根上下文有效，随后恢复读取
- **THEN** 全部文本或每条完整 JSONL 事件按既有顺序交付一次，无丢弃、虚假成功或仅因等待过久而取消

#### Scenario: Cancel while the thread announcement cannot be written

- **WHEN** 会话已创建或恢复，`thread.started` 尚未完整交付，stdout 已满并且根取消
- **THEN** 不提交本次新输入，不为其发送模型请求，不追加错误帧，保留已完成的会话事实并在清理后以退出码 `1` 结束

#### Scenario: Cancel a blocked diagnostic or terminal frame

- **WHEN** 单次 JSON 的启动错误、流级错误或最后一条回合事件在有效连接上写不下，此时根取消
- **THEN** 命令无需读端推进即结束写入，以退出码 `1` 退出，不重试帧、不切换回原 stdout，也不生成新的业务终态
- **THEN** 即使诊断管道同样阻塞也能完成退出，未向输出添加正文、凭据或底层错误

#### Scenario: Cancel after reading the prompt but before admission

- **WHEN** 已取得合法完整输入，命令在进入应用前观察到根取消
- **THEN** 不进入应用，退出码为 `1`，stdout 为空。可用的独立 stderr 报告 `user_cancelled`，不将有效输入误报为格式错误

#### Scenario: Cancel after announcing a thread but before submitting

- **WHEN** 会话已装配，`thread.started` 已交付，新输入提交前观察到取消
- **THEN** 不创建本轮，机器流仍可写时只报告一次启动阶段的 `error`，不会出现虚构的回合终态

#### Scenario: Return borrowed pipes after partial setup

- **WHEN** 单次命令取得部分管道资源后，发现必需端点读写方向错误、无法加入等待集合或其他必要准备失败
- **THEN** 不进入应用，不退回可能阻塞的原端点，按对应 I/O 失败退出。已取得资源被释放，借入文件未被关闭，初始非阻塞标志未被清除
- **THEN** 即使只读 stdout 可以复制并设置非阻塞位，仍在加载配置、创建会话或发出请求前按 `output_failed` 退出

#### Scenario: Observe FIFO peer closure without a cancellation signal

- **WHEN** 命名 FIFO 已经触发一次读写等待，随后最后一个写端或读端关闭，根上下文仍有效
- **THEN** 输入读完剩余数据后得到 EOF。已无法交付的输出按断管失败，已完成的业务终态不变。两种情况均无需额外信号即可结束等待

### Requirement: Headless validates patch drafts without disclosing them

一次性 `--print`、`--json` 及 `--json --input-format stream-json` SHALL 按当前活动会话、线程、回合、采样及草稿顺序严格校验内部 Patch 快照及事件信封，校验后消费，不产生输出。首份草稿至采样结算之间，即使只有进度或已清空内容也须保留待结算状态。内部草稿和承载的路径、片段、进度与身份 MUST NOT 由该投影进入普通回答、标准输出、标准错误、诊断或外部事件。已有正文中相同的文字仍原样交付。不得新增外部字段或空占位，不改变工具权限、命令回执、终态、退出、背压、EOF 排空与资源清理。

#### Scenario: Keep the three public surfaces unchanged
- **WHEN** 两种协议的采样含草稿、正式工具处理与最终文本，草稿中含区别于最终文本的标记
- **THEN** 文本模式仅写最终成功答复，两种 JSON 模式均只交付原有事件及相应控制回执，草稿特有标记在输出与诊断中均不可见

#### Scenario: Reject malformed events and retire cancelled drafts
- **WHEN** 收到跨采样、回退、非法结构、未知种类或终态后事件，或活动草稿尚未收齐就发生合法取消
- **THEN** 非法事件按原安全协议错误处理且不回显载荷。合法取消按已有采样结论清理，不要求额外收齐事件，也不追加第二终态

#### Scenario: Reject an invalid envelope or a missing settlement
- **WHEN** 直达的快照含压缩身份或缺少时间戳，或已收到草稿但尚无匹配采样提交就收到成功回合终态或缺失采样结论的失败终态
- **THEN** 即使完全没有推理事件，也按既有协议错误处理。不输出伪造的成功、草稿内容或额外终态，正常采样提交后的工具失败无需重复提供已结算的采样结论

#### Scenario: Consume a withdrawal before a failure
- **WHEN** 生成中收到合法等量撤下，后续原生解码失败
- **THEN** 内部消费撤下，按原生失败结束该轮，不提前报错。重复等量撤下或恢复已撤内容仍属非法

#### Scenario: Accept a commit after the last visible progress
- **WHEN** 取消抑制了向宿主转发的收齐更新，但对应采样实际提交成功
- **THEN** 在提交时清除仍处于生成中的草稿，按真实结论推进一次，后续失败不要求再次解析该采样

### Requirement: Foreground delegation keeps the parent output contract

一次性 headless 和 stream-json SHALL 允许普通父模型调用前台子任务，保持外部 v1 既定结构、父级事件顺序、最终答案、用量口径、退出码与中断语义。不得对外发布私有进度、子事件、子答复流、子历史、Hook 输入或诊断正文。子用量独立归属，非交互宿主不运行两种子观察命令。

#### Scenario: Complete one delegated request
- **WHEN** 子进行多次读取，父依据结论完成回答
- **THEN** 一次性输出只出现既定父回答。stream-json 仅含既有公开父级信息，不引入子线程事件或重复统计父 usage

#### Scenario: Cancel while waiting
- **WHEN** 非交互宿主在子流活动时收到中断
- **THEN** 停止子操作并按原退出和关闭约定交还资源。不得打印半截子回答或伪造父成功

#### Scenario: Keep private worker traffic internal
- **WHEN** 子流输出与父回答使用不同的可识别测试文字，且子执行期间产生独立的采样、工具进度和结束信号
- **THEN** 两类非交互输出均不能泄露子内部事件、子用量或子流文字。不因丢弃内部进度而误判父已结束。父正常引用其取得的委派结论仍按父回答处理
