# extension/model-request-hooks Specification

## Purpose

让用户用本地命令检查对话和摘要请求的规模、耗时或缓存表现，并能区分请求尝试、网络恢复和已确认用量。观察结果不得改变模型参数、请求内容或实际计量。

## Requirements

### Requirement: Observe logical attempts across both providers

PreModelRequest 和 PostModelRequest SHALL 分别独立匹配 `sampling`、`compaction` 或 `*`。在普通采样或摘要通过预算、策略和取消预检后，为实际准备发出的每次上层尝试分配同一对观察共用的 `request_id`、从 1 起的 `attempt_number` 和 `kind`。普通请求关联真实 turn 和 sample_index，摘要关联 compaction_id 与触发方式，手动摘要不造 turn。明确的上层重试保留请求身份并递增尝试号；底层握手、WebSocket 回退、SSE 分包和连接重试不能重复派发。预览、预算拒绝、被拦截输入与离线恢复均零触发。

Pre 在上层调用之前取得派发机会，后台项只有在本次发送前能立即获得运行槽才可派发，不延迟请求或补跑，之后必须复查取消。若已进入观察边界但取消抢先，禁止发送，按 cancelled 结算，不声称请求已发出。Post 在取得本次最终结果后至多派发一次，包含 `completed`、`failed`、`cancelled` 之一，明确是否实际发出上层调用。普通采样和切窗压缩的 completed 成功用量只有在原生 sample 或 checkpoint 提交并完成安装后才可发布。不得在流读取中等待观察，或在持久化失败后启动脚本。压缩后观察可延至 PostCompact 和 SessionStart 受保护链结束。观察命令失败不引发 Provider 重试。Post 只对已进入尝试边界的请求触发，按实际配置可仅有 Pre 或仅有 Post。入口失败、流中失败、流正常完成和取消竞争由同一请求所有者结算，不能因清理再次发布结果。取消后仍可派发的 Post(cancelled) 使用独立清理期限，禁止重开原请求。

源端独立生成分支摘要 SHALL 按 `compaction` 与 `*` 匹配，使用源 Provider、源模型、本次 CompactionID 与 `manual` 触发方式。前置门禁允许且最终预检通过后才可进入请求观察。先执行 Pre 再复核取消和源健康，只有通过上层调用准入才将 `sent` 置为 true，不以此证明远端已收到。分支请求的任何 Post 均不得早于匹配终态 Sync。仅 `fork_summary_finished` 的 `generated` 结果成功 Sync 后才可报告 `completed` 及已确认用量，不要求安装 checkpoint。生成校验失败、以 `cancelled` 收口或提交结果不确定时均不得报告成功。生成终态已确认后，用户取消审阅、创建或进入分支不改变该请求结果，也不重复观察。生成失败或取消不触发 StopFailure 或 Interrupt。仅用户取消且已进入尝试边界，取消终态已确认、尚未开始停止后台准入时，可在独立清理期限内给予一次 Post(cancelled) 收尾机会。关闭、持久化失信或已停止准入后不再启动脚本。不得新开 Pre、重发请求或为了等待空槽而延迟关闭。

本地复用已验证摘要、打开或滚动审阅、发布、接管、恢复均 MUST NOT 引起请求观察。目标实际请求沿用目标实例自己的观察身份与授权，不能沿用源端的检查决定。

#### Scenario: Keep a transport fallback within one attempt

- **WHEN** 一次普通请求内部从 WebSocket 回退到 HTTP 后成功
- **THEN** 只有一对相同请求身份和尝试序号的观察，计量与无 Hook 的最终请求相同

#### Scenario: Observe a manual summary separately

- **WHEN** 手动压缩已经安装 checkpoint，随后同会话开始普通采样
- **THEN** 一次摘要观察只绑定该压缩，普通采样使用独立请求身份，紧邻的压缩和激活记录保持完整

#### Scenario: Reject a false success

- **WHEN** Provider 已返回 completed 但 sample 的 Sync 失败
- **THEN** 不发布已提交的成功用量，不启动新的观察进程或推进缓存基线

#### Scenario: 生成成功后放弃转移

- **WHEN** 源模型请求在发送前经历一次传输回退，成功生成的终态已保存，用户在全文审阅时退出
- **THEN** 已预审的匹配观察只关联同一次源端尝试，成功用量仅在终态 Sync 后发布。源端无 checkpoint 安装，目标无请求观察，取消审阅不再追加 cancelled

#### Scenario: 生成响应已到达但终态写入不确定

- **WHEN** 生成已收到完整响应，但 `fork_summary_finished` 的 Sync 失败
- **THEN** 不发布成功用量，不启动新观察，不补发请求或进入审阅

### Requirement: Model observers have a minimal typed input and visible local result

系统 SHALL 仅向已预审声明提供公共事件和作用域身份、受限 cwd、Provider family、模型名、请求类型及已知的预检上下文统计。Post 可增加上层耗时、结果、固定错误分类和已确认的标准化五项 usage，各指标沿用 known、unknown、not-applicable，未知不补零。失败或取消不制造成功计量。禁止传递请求和响应正文、Tool 参数、完整路径历史、原始异常、认证数据、推理、签名或 Provider 原生项。

stdin 的 `provider`、`model` 和已知时的 `estimated_input_tokens` 来自该次预检。Post 使用 `sent`、`duration_ms` 和 `status` 表示调用结果。成功时 `usage` 包含 `input_uncached`、`cache_read`、`cache_write`、`output`、`reasoning_output` 五项。失败时 `error_type` 区分 `provider_error`、`stream_error` 和 `local_error`，其中本地校验失败不派发 StopFailure。

两事件均 SHALL 只观察，未授权或非交互直接跳过。两者分别遵循 extension/lifecycle-hooks 的共享 1 秒期限、实例内接纳和清理，不写入 Session，不能制造压缩或采样批次间的额外记录。后台执行遵循 extension/async-hooks，模型请求和终态提交不等待后台观察完成。分支交接许可内只允许本次生成对应的请求观察和 PreCompact 检查，不向观察项提供目标信息、待审正文或摘要值。进入审阅或释放许可前 SHALL 停止新增观察，取消并等待本次仍未结束的观察清理，不放宽原观察期限。正常 exit 0 报通过，非零报检查失败，超时单列。用户可以在运行详情将安全结论与真实请求类型、尝试序号、模型、耗时和已知用量对应。脚本输出不得更改请求、缓存、计费、完成决定或模型上下文。 必须区分命令非零退出与清理无法确认。后者禁止新的副作用和候选交付，已确认的生成与计量仍有效。

#### Scenario: Report a local token threshold

- **WHEN** 已预审 Post 命令根据已知 token 数触发非零退出，另一项缓存指标为 unknown
- **THEN** 用户能看到本次命名检查失败及原始统计的未知状态，真实请求成功不变，没有新增模型消息或计量

#### Scenario: Cancel between the observer and the send
- **WHEN** Pre 已完成但在进入 Provider 前取消，随后传输或清理侧又报告取消
- **THEN** 上层调用次数为零，已配置且获准的 Post 对本次尝试最多报告一次 cancelled，标明未发出，不触发 StopFailure 或写入观察记录

#### Scenario: Observe a request without a matching pre-handler
- **WHEN** 只配置 PostModelRequest，普通请求在打开流时收到确定的 Provider 错误且已耗尽重试
- **THEN** 不依赖 Pre 的执行记录，按真实请求身份与序号发布一次失败观察。对应 StopFailure 使用同一身份，不附带原始错误或成功用量

#### Scenario: 分支摘要观察未完成时取消

- **WHEN** 源端分支摘要取消后匹配已预审的 PostModelRequest，进程收到取消但尚未确认清理
- **THEN** 观察只含已允许的源端尝试信息和取消结果，不含目标信息、生成正文或成功用量。交接许可保持至清理确定，不写观察运行记录

#### Scenario: Cancel after Pre without prematurely observing a result

- **WHEN** Pre 已运行，取消先于请求准入，取消终态的 Sync 被阻塞
- **THEN** 零上层调用，未确认前零 Post。确认后只有仍获准收尾时才可观察一次 cancelled 且 sent 为 false。若 Sync 结果未知则不派发

#### Scenario: An observer cannot release an unhealthy source

- **WHEN** 成功终态已确认，最后一个观察运行报告资源清理无法确认，后台队列已空
- **THEN** 保留已发生用量和成功事实，停止接纳，禁止交付审阅、发布或重新开放源输入，所有者继续负责清理
