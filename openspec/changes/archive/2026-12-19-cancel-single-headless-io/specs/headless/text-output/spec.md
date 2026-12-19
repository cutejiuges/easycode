## ADDED Requirements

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

## MODIFIED Requirements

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

headless SHALL 在 turn durable 成功、所需输出完整交付且最终清理成功时返回退出码 `0`，在配置、Session、Provider、stream protocol、回合取消、序列化、输出或清理失败时返回退出码 `1`，在 CLI 参数或 prompt 结构无效时返回退出码 `2`。单次 JSON 运行错误在机器流尚未结束且可写时 SHALL 通过声明的机器事件报告。进入应用前的输入错误、文本模式和 CLI 用法错误 SHALL 通过可用的独立 stderr 报告。

单次成功结果已交付后出现独立清理失败，MUST 保留已交付结果，以退出码 `1` 和可用的独立 stderr 报告清理失败。已有失败时保留原始原因、已报告状态和独立清理结果，不重复报告。结构错误保持退出码 `2`。诊断不可写时 MUST NOT 改用 stdout。

所有对外错误 MUST 只使用稳定英文 code 和安全英文 message。底层 cause、API key、Authorization、Cookie、敏感 Header、base URL 凭据、完整 prompt、stdin、Provider 正文和 Session opaque payload 不得进入 stdout、stderr、fixture 或 snapshot。

#### Scenario: Return success only after output delivery

- **WHEN** turn durable 完成，所选模式的输出全部写入成功且清理成功
- **THEN** 进程退出码为 `0`

#### Scenario: Classify a usage error

- **WHEN** 用户提供冲突模式、多个 prompt 参数或缺失必需输入
- **THEN** 进程退出码为 `2`，且不创建或修改 Session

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
