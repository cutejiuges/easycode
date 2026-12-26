# F02 主动探测验收

2026-12-25 至 26 日，macOS arm64，Go 1.24.13，`feat/provider-probe`。本机模拟与经授权的 DeepSeek 端到端验证分开记录。未访问 Anthropic 或 OpenAI 官方托管模型，未执行 Linux、Windows 原生终端或手动全量 race。

## DeepSeek 端到端验证

2026-12-26，模型配置为 `deepseek-flash`。每行独立启动一次 CLI，采用隔离 HOME、未关闭的 stdin 及系统代理，端到端 TLS 校验通过。仅向对应子进程提供凭据。使用临时 Go 构建覆盖，在 HTTP 写入完成回调和 WebSocket 写入点独立计数，并用本机服务校准。只记录安全分类和计数，未将凭据或原始报文写入文件。三次运行均先提示可能计费，工作区和配置文件未变，无新增会话。

| 协议及输出上限 | 升级 GET | WS create | 生成 POST | 响应与诊断 | 退出码 |
| --- | ---: | ---: | ---: | --- | ---: |
| Messages，原 16 | 0 | 0 | 1 | HTTP/2 200，仅有推理块，`max_tokens` 后收到 `message_stop`，报告达到上限 | 1 |
| Responses，64 | 1 | 0 | 1 | 升级 405，回退 HTTP/2 SSE 200，取得最终助手文本及 `response.completed`，保留回退警告 | 0 |
| Messages，调整后 64 | 0 | 0 | 1 | HTTP/2 200，推理块与正文块均闭合，`end_turn` 后收到 `message_stop`，报告完成 | 0 |

初次 Messages 的输出计量为 16，另经用户确认调整上限后单独运行的一次为 10。默认推理开销会变化，不能由单次结果保证成功率。总计一次升级 GET、三次生成 POST，各进程没有观察到生成重放。计数限于客户端，服务端内部转发与计费次数未知。真实 Responses 只验证了回退路径，未验证真实 WebSocket 生成。

调整后用无观测代码的正式构建验证 8 个本机场景，包括正常 Messages、WS 直接成功、405 后成功或被拒、握手 400、403 和无效升级。新增 CLI 回归验证只有推理时输出限额提示区分固定上限和较低显式配置，握手失败时不建议更改尚未发送的模型参数。

## 本机联合验证

- 对实际构建的 CLI 验证 21 个本机场景，握手收尾调整后复验其中 7 个。隔离 HOME、未结束的 stdin、项目与存储哨兵下，两家只发送最小请求。提示先于网络，输出不含配置原值、服务私有内容或 Resty 警告。原文件未变，无新增会话。合并输出有序，断管不补发，受阻管道响应 SIGINT 和 SIGTERM，原标志恢复。
- 分别计数升级、create、POST 和跳转。升级 401 时零生成，426 后成功和 405 后 403 时各一次 POST。426 响应体关闭时注入取消，零 POST 且未标记回退。500 毫秒父期限下回退后持续心跳仍按时结束。写后断开、无响应头和重定向均未重放。404、407、429、证书不受信、无开始和中断各有对应提示。
- 本机 HTTP/2 服务在收完正文后返回 `REFUSED_STREAM`，普通对照收到两份正文，探测只收到一份。407 与停滞的 gzip 正文保留拒绝状态。损坏的 gzip 终态被拒绝，提前退役的原始关闭错误仍可见。被拒的升级连接未跨客户端复用。定向 race 发现的完成通知早于注销问题已修正，阻塞写入和最终退役复验通过。

## 实施后复查

- 对照 Claude Code 的模型检查、分块归并、迟到的停止原因和取消清理，以及 Codex 的 Responses 事件、升级证据和写入阶段。两个参考工程仅只读查看。探测不复用会话预热、重试或已有连接。
- 修复前在本机复现了路径中 `%2F` 被解码、异常 Location 遮蔽 307、迟到 101 仍被移交、受阻写入取消时关闭错误丢失、HTTPS 连到纯 HTTP 未分类，以及大小写相近的扩展覆盖失败字段、空阶段和非法开始用量误报成功。修复后以定向故障注入和 race 复验。写入失败晚于取消到达时，排空仍能保留写入阶段。并发关闭在锁外执行，底层只关一次，等待者收到同一结果。
- 独立构建后验证 17 个 CLI 场景，关闭协调调整后复验其中 7 个。两种协议与两条传输路径保留编码前缀，状态冲突和停止原因不可被扩展改写。401 和 307 没有生成，426 后无论成功还是 403 都只有一个 POST。WS 写后断开不补发，HTTP 和 WS 分别响应 SIGTERM 和 SIGINT，服务端确认连接释放。隔离目录无变化，输出未见合成私密标记。HTTP/2 拒流复验仍为探测一份、普通对照两份。

## 规格对应

以下路径均相对仓库根目录。已新增两份主规格、更新六份既有主规格。八份主规格均已与相应增量规格逐项核对。

| 变更规格 | 实现与主要回归 |
| --- | --- |
| `cli/provider-probe`（新增）、`cli/command-discovery`、`cli/configuration-doctor` | `cmd/easycode/{provider_probe,main,chat_flags,doctor}.go`，`main_test.go`、`single_pipes_unix_test.go` |
| `provider/connectivity-probe`（新增） | `internal/config/config.go`、`internal/app/provider_probe.go`、`internal/provider/probe.go`、`internal/codec/json.go` 及对应测试。覆盖首次选择、交付门槛、事件与数据限额、取消和排空 |
| `provider/http-stream-transport`、`provider/openai-websocket` | `internal/provider/transport` 下的 `client_test.go`、`close_test.go`、`websocket_test.go`，覆盖委托、解压、握手、读写与退役 |
| `provider/openai-responses-text`、`provider/anthropic-messages-text` | 两家适配器的 `probe.go` 与 `integration_test.go`、`openai/websocket_test.go`。固定最小请求字节，复用普通生成、推理、摘要、缓存及恢复回归，原生顺序、请求字节和指纹保持一致 |

## 质量门

- `make branch-check`、`git diff --check` 与 `make verify` 通过。最终 verify 用时 72.723 秒，含 gofmt、vet、Staticcheck、架构检查、848 项普通测试及原清单 73 项 race 测试。另对本轮探测、握手、读写、关闭与续写执行定向 race。
- F02 业务 Go 净增 1,147 行，测试 Go 净增 732 行。全仓 102,582 / 69,063，比例 1.4853:1。探测、升级、退役和扩展的增量续写用例在普通阶段报告的耗时合计约 0.11 秒。新增 `TestProbeReasoningAtOutputLimit` 的耗时按测试报告精度为 0.00 秒。无效 101 用例改为显式关闭模拟响应，去除 3 秒正文等待。复用现有写入阻塞用例检查注销，附加的迟到握手、取消关闭失败与协议冲突覆盖未增加默认脚本或扩大 race 清单。脚本 4,933 行、固定样本 324 个，预算与样本均未增加。
- 最终 `make smoke` 用时 35.903 秒，20 组共 61/61 个原生场景通过。56 个 PTY 回执均确认终端恢复，另 5 个为非交互插件 CLI 场景。
- 同步前，`openspec validate add-provider-probe --strict` 通过，`openspec validate --all --strict` 通过 86/86。同步后的 `openspec validate --specs` 和归档后的 `openspec validate --all --strict` 均通过 87/87。仓库内仅保留方案、规格、任务和结论，联合验收的临时程序及输出均不纳入变更。
