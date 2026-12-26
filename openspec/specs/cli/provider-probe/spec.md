# cli/provider-probe Specification

## Purpose

让使用自定义模型服务的用户在正式聊天之前，主动选择一次可能计费的最小生成，了解配置目标的基本文本生成结果、实际传输和故障位置，并取得能够安全分享的诊断建议。

## Requirements

### Requirement: Only an explicit probe can start an online check

CLI SHALL 只在原始首两个参数依次为 `provider`、`probe` 时解析在线检查。接受各至多一次的 `--config PATH` 与 `--profile NAME`，可分离或用 `=` 连接，顺序不限。路径非空且非纯空白，名称须符合 `config/json-file`，分离值不得以 `-` 开头。组和子命令各自接受单独的 `-h` 或 `--help`，向 stdout 说明用法、默认路径、命名选择优先级及单目标环境覆盖、可能计费、两种协议的输出上限与更低显式限额优先、验证范围及退出码并退出 0。帮助和用法错误 MUST 在读取配置、stdin 或访问任何服务和会话之前完成。探测无须 TTY，只允许选择已有配置，不接收自定义提示词、单独的服务或模型覆盖、凭据参数或聊天选项。

#### Scenario: Discover the command without credentials

- **WHEN** HOME 未设置且 stdin 为未关闭的管道，分别执行 `provider --help` 和 `provider probe -h`
- **THEN** 命令立即成功，stdout 指明实际请求将发给所选模型并可能计费，stderr 为空，管道未被消费

#### Scenario: Reject ambiguous input before startup

- **WHEN** 缺少子命令、子命令拼错、混用帮助和配置、重复或缺失路径、路径为空，或传入 `--json`、`--plugin-dir`、`--resume`、额外参数或未知选项
- **THEN** 只向 stderr 给出固定英文用法，正常交付时退出 2，不回显输入，不加载配置或创建会话

#### Scenario: Keep prompt routing independent

- **WHEN** 用户执行 `easycode --print "provider probe"` 或 `easycode --config file provider probe`
- **THEN** 前者仍作为单次聊天输入处理，后者按根命令用法拒绝，两者均不触发探测

#### Scenario: Require an unambiguous selection

- **WHEN** 在 `provider probe` 后传入重复的 `--profile`、非法名称或同时传入帮助和选择选项
- **THEN** 正常交付时退出 2，仅显示固定用法，零配置读取与网络动作

### Requirement: Warn before any billable action

命令 SHALL 先按 `config/json-file` 加载一次配置并校验完整启动策略。失败时只给出首个安全英文配置错误并建议以相同文件和目标选择运行离线检查，退出 1。有效配置下，首次网络动作前 SHALL 向 stderr 完整交付固定英文提示，说明已选协议、配置选择（默认文件、显式文件或默认文件缺失）、最多一次最小生成、实际输出上限及可能计费。单目标若由环境提供或覆盖服务、地址、凭据或模型，须按此顺序用固定字段名区分两类来源。命名项 SHALL 标明选择来源、文件凭据或专用环境引用、单目标覆盖不适用。提示和实际请求须使用同一次冻结的选择。所有输出 MUST NOT 披露配置名、引用变量名、模型名、地址、密钥、摘要或其他原值。命令本身即为显式触发，不再等待交互确认。提示失败或此时已取消 MUST 阻止包括升级握手在内的所有网络动作。

#### Scenario: Stop on configuration failure

- **WHEN** 配置文件权限或合并后的 Provider 策略无效
- **THEN** stdout 为空，stderr 报告与普通启动一致的首个 `invalid_configuration` 并提示离线检查，零请求且不输出正在探测的提示

#### Scenario: Explain the effective selection before the first connection

- **WHEN** 显式文件指定服务与模型、未指定密钥，非空环境变量提供密钥并替换模型，显式输出上限是 8
- **THEN** 首次连接前可见显式文件、所选协议、密钥来自环境、模型被环境覆盖及 8 token 限额。提示与请求一致，两个通道均不披露文件名、密钥、地址或模型名

#### Scenario: Require notice delivery

- **WHEN** 计费提示短写、管道断开、写入受阻时取消或提示结束时已取消
- **THEN** 退出 1，零握手、零生成，既不重发提示也不切换通道

#### Scenario: Run without input

- **WHEN** 合法配置下通过非终端运行，stdin 始终没有数据
- **THEN** 在服务收到第一次连接前 stderr 已收到提示，命令无需读 stdin 即可完成，无输入等待、动画或终端控制序列

#### Scenario: Freeze a named selection through notice delivery

- **WHEN** 选中项和文件默认项模型同名、服务前缀不同，选中项引用专用密钥，提示交付时文件和环境发生变化
- **THEN** 连接前先显示选择来源、凭据来源和实际限额，仅使用已确认的前缀、模型、鉴权、传输及限额执行最小探测，未选服务收不到请求

#### Scenario: Fail before announcing an unresolved target

- **WHEN** 配置名未命中或所选项缺少引用的凭据，即使另有可用默认项和全局密钥
- **THEN** 退出 1，stdout 为空，stderr 报告与离线检查一致的首个配置错误，不交付计费提示、不握手、不重试

### Requirement: Report only observed facts and an actionable next step

提示交付后且输出仍可用时，命令 SHALL 在探测和清理结束后向 stdout 输出一份有界英文文本报告，说明配置的 Provider 与 wire、传输策略、升级结果、生成尝试、可确认的响应阶段、回退原因、生成结论和清理异常。直连 HTTP 时可省略不适用的升级行。握手或 HTTP 头不能单独证明服务已开始原生生成。只有取得证据才报告状态码，握手状态和生成请求状态 SHALL 分开。成功只确认本次最小文本生成，明示未验证工具、推理及缓存。安全回退成功须有警告，正常交付且清理成功时仍退出 0。探测失败或清理失败时 SHALL 返回 1，并在可交付时向 stderr 给出一个与证据匹配的修复方向。生成和清理同时失败时，优先指导排查生成失败，报告中保留清理失败。

报告、提示和错误 MUST 只包含固定文案、已验证的有限枚举及安全数字。不得输出实际 URL、主机、路径、模型原文、配置或环境原值、密钥及其衍生信息、请求或响应内容、Header 原文、关闭原因原文、底层错误、控制序列或服务返回的任意字符串。库直接写出的日志也受同一约束。不承诺密钥普遍有效、模型身份真实、服务端计费结果或其他聊天能力。

若握手或 HTTP 生成返回 401，命令 SHALL 依据本次计费提示使用的冻结凭据来源给出建议。命名项分别提示检查所选项的内联凭据或专用环境引用，不建议设置单目标覆盖。只传递受限来源类别，不重新解析环境和文件，不披露名称，不尝试其他凭据、配置或服务。

#### Scenario: Diagnose the credential that actually went on the wire

- **WHEN** 命名目标使用专用引用且 WS 升级返回 401，或使用内联凭据且直连 HTTP 返回 401，同时存在全局密钥
- **THEN** 按实际阶段和该次使用的来源提示，均退出 1。前者零生成，后者不补发。报告不引用全局覆盖，不包含引用名或密钥

#### Scenario: Show the actual transport after fallback

- **WHEN** 配置 `websocket_auto`，升级返回 426，随后 HTTP/SSE 上的生成成功
- **THEN** 报告区分配置、升级被拒和实际采用的 HTTP/SSE，标明回退原因及未验证项，退出 0，不将本次成功描述为 WebSocket 可用

#### Scenario: Explain a rejected upgrade or generation

- **WHEN** 升级返回 401，或升级返回 405 后 HTTP 请求返回 403
- **THEN** 前者标明握手阶段鉴权被拒、未发起生成，后者同时保留升级证据和 HTTP 访问受限。分别建议检查凭据来源或服务权限，均退出 1

#### Scenario: Diagnose an upgrade before model parameters were sent

- **WHEN** WebSocket 握手收到 400 或 403，尚未写入生成请求
- **THEN** 建议检查升级支持或权限，不提示修改模型或生成参数，不补发 HTTP 请求

#### Scenario: Keep proxy, route and model advice distinct

- **WHEN** HTTP 生成请求返回 407、404 或 429
- **THEN** 分别提示检查代理认证、API 前缀与模型选择、服务限制与额度。不指导用户用更换模型密钥来解决 407，不断言模型不存在或余额耗尽

#### Scenario: Identify the last confirmed stage

- **WHEN** HTTP 已收到响应头却没有原生开始事件、已有开始事件但随后断流，或 WebSocket 已升级而写入结果不明
- **THEN** 报告分别说明没有收到原生开始、开始后缺失终态、已升级但生成送达不明。均退出 1，不以配置或升级成功代替生成响应

#### Scenario: Share a safe failure diagnosis

- **WHEN** 错误正文、响应文本、重定向位置或关闭原因含私有数据和控制字符，或只有部分事件便断流
- **THEN** 两个通道均不含该数据。断流报告说明未收到合法终态并建议检查网关流式转发和超时，发送结果无法确认时不声称未计费

#### Scenario: Explain why a finished exchange did not prove text generation

- **WHEN** 终态明确输出额度耗尽、内容受限或仅有推理内容
- **THEN** 分别说明本次输出上限、服务限制或缺少最终文本。命中限额时给出本次有效值，区分较低的显式配置和固定的 64 token 上限。无明确原因时不推测额度或过滤策略，不建议自动重发

#### Scenario: Keep cleanup separate from generation

- **WHEN** 生成已经完成或已有明确失败，客户端最终关闭同时报告失败
- **THEN** 保留生成结论，单独报告清理失败并退出 1，不再次请求

### Requirement: Output and cancellation finish without replay

帮助、用法、提示、报告或诊断任一通道无法准备、短写、写入或归还失败时，命令 MUST 退出 1，不重发、不改道。macOS 和 Linux 上，本地管道或套接字的阻塞读端不得阻止 SIGINT 或 SIGTERM 取消写入并归还所借资源及原有标志。同一管道合并 stdout 与 stderr 时仍按计费提示、报告、必要建议的顺序各写至多一次。报告交付失败即停止，不再尝试建议。取消后不得为补打报告重新阻塞。网络操作遵循 `provider/connectivity-probe` 的唯一清理责任。

#### Scenario: Lose stdout after sending

- **WHEN** 已完成生成，结果写入短写，或向已满管道写报告时收到终止信号
- **THEN** 命令退出 1，恢复描述符状态，服务仅观察到一次生成，没有向 stderr 补发报告

#### Scenario: Interrupt a pending response

- **WHEN** 发送后用户取消，或网络预算耗尽
- **THEN** 等待原操作资源退出后返回 1。输出仍可交付时区分取消和超时，已取消的输出不强求交付
