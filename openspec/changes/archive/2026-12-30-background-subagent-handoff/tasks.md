## 1. 实施前核对与工具回执

- [x] 1.1 按[设计 D1 至 D8](design.md)复核工作树、主规格与并行变更，运行 `make branch-check` 和 `make test-ratio`。记录既有质量门报告中的相关耗时、Go 比例、脚本及 fixture 预算。确认没有重复实现，先标出可复用的回归入口。
- [x] 1.2 依[交接规格](specs/tool/foreground-subagent/spec.md)更新 `internal/tool/agent.go` 的双协议说明和固定英文回执。检查两家目录及受影响的 golden，三字段参数不变、未暴露后台开关、无独立工作时允许先说明进度。
- [x] 1.3 在 `internal/tool/result.go`、`agent_result.go`、`input_rewrite_output.go` 与 `internal/protocol/tool_activity.go` 按能力校验结果。用现有工具与命令回归验证原启动序号、原额度与回执实际字节，拒绝伪造输入、Shell 混用、错误来源、统计或重复扣账。

实施前基线（macOS arm64，fbcb8cea）已通过分支与比例检查。Go 136008 / 84544，1.6087:1。脚本 4930 / 4933 行，fixture 327 份、5567017 字节。最近一次全量验证测试合计 73.081 秒，冒烟 61 项共 38.732 秒。复用以下各节所列回放、双协议和终端入口。现有并行变更没有委派交接实现。

## 2. 父日志和原生报告

- [x] 2.1 用 1.3 的结果证据在 `internal/session/agent.go`、`replay_tool.go` 关联 H 与 P。复用 `TestReplayAgentPairs` 和 `TestBackgroundExecSettlementRequiresPairedReceipt`，核对整组唯一、真实 started、单份配对及两类后台回执互斥。
- [x] 2.2 按[结算规格](specs/session/jsonl-store/spec.md)实现 F 的强类型草稿、严格解码和来源校验。复用子凭据核验。用固定当前 fixture 区分执行与确认缺证，拒绝启动失败、缺凭据成功、错误统计、重复结算和伪造交接序号。
- [x] 2.3 用原调用及 F 构造[规范报告](specs/provider/native-history-persistence/spec.md)和投递来源。检查 256 字节短描述、相同内容不同关联、转义、多字节截断与失败正文。逐字节核对完整模型文本及摘要，无 prompt、私有句柄、子推理或权限。
- [x] 2.4 在 `internal/session/types.go`、`draft.go`、`payload_codec.go` 和各原生入口实现 D 的互斥字段与单记录限制。扩展残批回归，确认完整非法行先于尾修拒绝，输入、样本、工具输出、Stop、SessionStart、分支摘要和子日志均拒绝夹带。
- [x] 2.5 在 `replay_batch.go`、`replay_turn.go`、`async_context.go` 与 `independent_recovery.go` 跟踪 H、P、F、D 和直接采样前驱。复用 `internal/session/replay_test.go` 的完整与元数据双路径。验证可写位置、同轮与跨轮、未结算跨激活、纠错、只能收尾和重复消费，确认仅待 D 无恢复写入。
- [x] 2.6 复用 `internal/provider/async_context.go` 的单增量准备与裁决骨架，接入 [Messages](specs/provider/anthropic-messages-text/spec.md) 与 [Responses](specs/provider/openai-responses-text/spec.md) 的独立原生编码、严格恢复和真实消费者。验证一份工具输出、一份可辨来源的报告，候选放弃不改变任何已安装身份。
- [x] 2.7 接入 `internal/provider/native_sequence.go`、`native_window.go` 及 App 的原生恢复证据。验证 D 不推进目标样本、不能追加同点输入，压缩前后均拒绝重复和伪造来源。事务恢复失败无部分会话，opaque 内容与前驱保留。
- [x] 2.8 完成只读语义与转录投影、token 估算和缓存来源。沿用 `TestAsyncContextRestoreKeepsNativeCursorsOutsideUserRecall` 的断言方式核对 F 无原生修订，D 仅按真实位置计量一次，压缩后退出活动窗口，无用户召回、标题、任务变更或错误的工具锚点。

## 3. 执行所有权、控制与结算

- [x] 3.1 在 `internal/subagent/control.go`、`internal/runtime/agent_batch.go` 和 `turn.go` 分离单项完成值、取消资格、进度出口和来源账本。验证无交接时双项原序收集不变，保留、扣费、用量补差、取消和名额归还各一次。
- [x] 3.2 从 `agent_run.go` 的首输入批次确认起计时，接入单项可撤销提示与树内仲裁。使用可控时钟和确定性屏障核验静默满两秒、双项剩一项、已过期、停止先到、终态撤权先到、交接与完成同时可读。
- [x] 3.3 依[控制规格](specs/runtime/input-control/spec.md)实现三条进程内命令和观察事件的构造、严格解码、校验及 AgentLoop 消费。核对有序首帧、宿主与请求撤销、去重、控制后旧帧、外部 stream-json 拒绝。观察失败仍可前台运行。
- [x] 3.4 对接 2.1 与 3.2。在 `input_selection.go`、`tool_scheduler.go` 与 `tool_output.go` 分别处理 H 等待责任和 P 后放行。分别阻塞 H、P，确认子先结束不会二次回传、提前开放停止或释放父屏障，丢失安装确认仍有唯一清理者。
- [x] 3.5 在 `agent_loop_command.go`、`agent_loop_worker.go` 与执行树中区分定向停止、来源中断、正常退场、后续回合中断和超时。扩充 `TestAgentStopThenInterrupt` 等现有回归，覆盖交接中断、父终态已确定、子终答写入已接收、原启停观察和确定结局。
- [x] 3.6 在 `runtime_ownership.go` 和父写入接收边界接入后台故障撤销。注入子 Sync 失败、阻塞 Close、控制输出拥塞与在途父写入，验证封锁先于接收则无新增提交，反序仅安装确定事实。阻塞父请求和等待中的交互能退出，不能派发下一项。
- [x] 3.7 在活动 worker 和 `agent_loop.go` 空闲路径共用 2.2 的 F 结算与原行安装。复用 `TestIdleLoopSettlesBackgroundWithoutSampling` 的确定性方法，验证受保护前缀、空闲保存、唤醒早于 P、交替接管和取消等待，结算高位晚于结果安装。
- [x] 3.8 在调度和回放两处共用工作区冲突判定。用[调用顺序](specs/tool/invocation-loop/spec.md)验证 Read、Write、Grep，问卷期间不插入结算，中断从当前未准入位置收口，子读取不授予覆盖证据。核对会话切换、模式与扩展变更在 F 前忙拒绝、仅待 D 时不受此限制。
- [x] 3.9 接通宿主停止、关闭与强制中断。复用 `TestAgentCancelRetainsCloseAndDropsProgress` 和既有关闭回归，验证超时重等、子资源及 Hook 所有者退出、父租约保持和关闭错误保留。只为独立新增并发风险调整 race 正向清单。

## 4. 采样、恢复和分支

- [x] 4.1 按 D5 在 `turn.go` 与 `sample_stream.go` 传递直接采样原因，接入 2.6 的真实请求预检和 3.7 的待交付位置。验证同一目录下基础可发送、新增内容超限时不丢 F，基础错误或非容量错误不降级。超限后允许前台工作，继续限制再次交接。
- [x] 4.2 完成交付的写入、安装和采样观察次序。注入写入前取消、接收后取消、安装失去确认、断流与目录收窄，核对只安装一次 D、实际请求计划和缓存来源一致、不重试旧样本或新增请求。
- [x] 4.3 复用输入、压缩、SessionStart、Stop 与异步反馈回归。核对 D5 表中首输入、工具后仅反馈与有真实追加输入的顺序。专用续轮不能领，随后正常工具配对能领。Plan、摘要、探测和子请求不领，显式无头恢复只在普通采样前领取。
- [x] 4.4 在 `internal/app/session_service.go` 与 `agent_recovery.go` 独立核验缺 F 的交接。验证父无活动回合或另有恢复计划时仍先取证。忙、损坏、关联冲突或未核验不能修改日志，清理失败不误报可重试忙。
- [x] 4.5 在 `internal/app/chat_assembly.go` 的 `recoverChatRuntime` 按 D7 结清必要回合与独立义务，安装已有或补写的待交付项。沿用 `TestForegroundAgent` 的日志切点核对 H 前、缺 P、缺 F、缺 D、D 后未发送及重复中断。确认父已有 F 时不访问子文件、不重放通知。
- [x] 4.6 复用 `TestHistoricalBranchKeepsExactCutAndFullSourceWitness` 和已有分支回归，验证未结算不可切、F 后仅供回看、D 后可继承。多级分支与跨协议摘要不携带原线程的待交付义务，原线程恢复仍可交付一次。

## 5. 交互终端

- [x] 5.1 依 D1、D3 在 `internal/tui/chat_keys.go` 和 `terminal_frame.go` 绑定原行、可见区域、模式和已写完的画面。独立装配 Agent 观察，更新帮助。验证无 Shell 平台仍可交接，空格稿、选区、失焦、粘贴、过期帧和 Shell 交替不误触发。
- [x] 5.2 在 `internal/app/transcript_owner.go`、`transcript_queries.go` 与 Ctrl+O 列表按来源定位原行，接入 H、F、D 分开读取。验证原行已滚离、同名、过期分页、原生分支只读和压缩后可核对，页面及阅读窗口不超限。
- [x] 5.3 在 `internal/tui/agent_confirmation.go` 分开判断前台与后台目标，复用停止确认画面。扩充 `TestForegroundStopPaintAndDelivery`，验证空闲及后续回合仍可停止，默认继续、旧确认、未显示选择、已结束或不明回执不误停。
- [x] 5.4 接通冲突等待、待交付与容量提示，按实际写出的结算通知推进游标。参考 `TestCommandNoticesCrossRecentWindow` 验证两次结算合并、F 与 D 同时可见、通知被遮挡和恢复不重播。确认不抢焦点、不增加 /ps 或 /tasks 项。

## 6. 实现后联合验收与交付

- [x] 6.1 依 D8 用 `internal/app/agent_test.go` 的本地双协议服务阻塞唯一子请求，服务收到父侧携带交接回执的请求后才释放子请求。记录父子请求顺序与数量、真实结算、跨回合投递及单停结果，证明没有自动唤醒或重启子请求。
- [x] 6.2 复用 `internal/app/cache_e2e_test.go` 和 `TestForegroundAgentWebSocketCursors`。核对 H 已压缩、F 待交付、已安装 D 后断流的代表路径。比较两家未中断与恢复请求的规范字节、原生顺序、指纹和私有推理。验证 Messages 缓存及 Responses HTTP、完整 WebSocket 帧和增量展开等价。
- [x] 6.3 在原生 macOS PTY 用隔离 HOME 和本地服务实测 Ctrl+B、继续输入、Ctrl+O 跨回合查看与停止、通知、恢复、退出和终端还原。保留可见画面、请求数、退出及 termios 证据，区分本地模拟与真实远端服务。
- [x] 6.4 同步使用指南、架构、能力清单、产品路线图、近期计划和有实证的踩坑记录。检查相对链接、命令、实际 record 词汇、测试路径与未交付范围，保留精简验收结论。
- [x] 6.5 执行 `openspec validate --all --strict --no-interactive`、`make branch-check`、`make verify` 和原生 macOS `make smoke`。记录整树比例、脚本预算、关键 race、增量耗时与未验证平台。确认没有原始日志、凭据、测试输出或参考工程改动。
