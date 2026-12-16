# extension/model-request-hooks Specification

## Purpose

让用户用本地命令检查对话和摘要请求的规模、耗时或缓存表现，并能区分请求尝试、网络恢复和已确认用量。观察结果不得改变模型参数、请求内容或实际计量。

## Requirements

### Requirement: Observe logical attempts across both providers

PreModelRequest 和 PostModelRequest SHALL 分别独立匹配 `sampling`、`compaction` 或 `*`。在普通采样或摘要通过预算、策略和取消预检后，为实际准备发出的每次上层尝试分配同一对观察共用的 `request_id`、从 1 起的 `attempt_number` 和 `kind`。普通请求关联真实 turn 和 sample_index，摘要关联 compaction_id 与触发方式，手动摘要不造 turn。明确的上层重试保留请求身份并递增尝试号；底层握手、WebSocket 回退、SSE 分包和连接重试不能重复派发。预览、预算拒绝、被拦截输入与离线恢复均零触发。

Pre 在上层调用之前取得派发机会，后台项只有在本次发送前能立即获得运行槽才可派发，不延迟请求或补跑，之后必须复查取消。若已进入观察边界但取消抢先，禁止发送，按 cancelled 结算，不声称请求已发出。Post 在取得本次最终结果后至多派发一次，包含 `completed`、`failed`、`cancelled` 之一，明确是否实际发出上层调用。completed 的成功用量只有在原生 sample 或 checkpoint 提交并完成安装后才可发布。不得在流读取中等待观察，或在持久化失败后启动脚本。压缩后观察可延至 PostCompact 和 SessionStart 受保护链结束。观察命令失败不引发 Provider 重试。Post 只对已进入尝试边界的请求触发，按实际配置可仅有 Pre 或仅有 Post。入口失败、流中失败、流正常完成和取消竞争由同一请求所有者结算，不能因清理再次发布结果。取消后仍可派发的 Post(cancelled) 使用独立清理期限，禁止重开原请求。

#### Scenario: Keep a transport fallback within one attempt

- **WHEN** 一次普通请求内部从 WebSocket 回退到 HTTP 后成功
- **THEN** 只有一对相同请求身份和尝试序号的观察，计量与无 Hook 的最终请求相同

#### Scenario: Observe a manual summary separately

- **WHEN** 手动压缩已经安装 checkpoint，随后同会话开始普通采样
- **THEN** 一次摘要观察只绑定该压缩，普通采样使用独立请求身份，紧邻的压缩和激活记录保持完整

#### Scenario: Reject a false success

- **WHEN** Provider 已返回 completed 但 sample 的 Sync 失败
- **THEN** 不发布已提交的成功用量，不启动新的观察进程或推进缓存基线

### Requirement: Model observers have a minimal typed input and visible local result

系统 SHALL 仅向已预审声明提供公共事件和作用域身份、受限 cwd、Provider family、模型名、请求类型及已知的预检上下文统计。Post 可增加上层耗时、结果、固定错误分类和已确认的标准化五项 usage，各指标沿用 known、unknown、not-applicable，未知不补零。失败或取消不制造成功计量。禁止传递请求和响应正文、Tool 参数、完整路径历史、原始异常、认证数据、推理、签名或 Provider 原生项。

stdin 的 `provider`、`model` 和已知时的 `estimated_input_tokens` 来自该次预检。Post 使用 `sent`、`duration_ms` 和 `status` 表示调用结果。成功时 `usage` 包含 `input_uncached`、`cache_read`、`cache_write`、`output`、`reasoning_output` 五项。失败时 `error_type` 区分 `provider_error`、`stream_error` 和 `local_error`，其中本地校验失败不派发 StopFailure。

两事件均 SHALL 只观察，未授权或非交互直接跳过。两者分别遵循 extension/lifecycle-hooks 的共享 1 秒期限、实例内接纳和清理，不写入 Session，不能制造压缩或采样批次间的额外记录。后台执行遵循 extension/async-hooks，不等待其完成。正常 exit 0 报通过，非零报检查失败，超时单列。用户可以在运行详情将安全结论与真实请求类型、尝试序号、模型、耗时和已知用量对应。脚本输出不得更改请求、缓存、计费、完成决定或模型上下文。

#### Scenario: Report a local token threshold

- **WHEN** 已预审 Post 命令根据已知 token 数触发非零退出，另一项缓存指标为 unknown
- **THEN** 用户能看到本次命名检查失败及原始统计的未知状态，真实请求成功不变，没有新增模型消息或计量

#### Scenario: Cancel between the observer and the send
- **WHEN** Pre 已完成但在进入 Provider 前取消，随后传输或清理侧又报告取消
- **THEN** 上层调用次数为零，已配置且获准的 Post 对本次尝试最多报告一次 cancelled，标明未发出，不触发 StopFailure 或写入观察记录

#### Scenario: Observe a request without a matching pre-handler
- **WHEN** 只配置 PostModelRequest，普通请求在打开流时收到确定的 Provider 错误且已耗尽重试
- **THEN** 不依赖 Pre 的执行记录，按真实请求身份与序号发布一次失败观察。对应 StopFailure 使用同一身份，不附带原始错误或成功用量
