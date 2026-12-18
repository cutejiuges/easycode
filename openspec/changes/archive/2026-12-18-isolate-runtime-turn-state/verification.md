# G06 验收记录

## 基线

在 `1cd420e`（G01、G03、G05 已归档）上先完成 G10 的 17 项任务。全树生产 96036、测试 63956 行，`2P - 3T = 204`。`Runtime` 有 207 个方法，分布在 50 个业务文件，`runtime.go` 1325 行，`runTurn` 约 248 行。除控制侧尚缺 Runtime 级独占，手动压缩、恢复与回合只争用 `active`。

按设计 D1 复核，worker 安装和清空发布函数，手动压缩和回合分别写入并复位 profile。回合还需清除事件出口、展示、技能、预算与票据，另在下一次启动或关闭时重置工具表。缓存观测依赖后一次请求重新覆盖冻结来源。复用 `stop_fault_test.go`、`TestProviderCallIDScopeAcrossSamplesAndTurns`、技能与读取授权、审批和异步用例，保留有效跨轮读取、线程计量和会话策略。

## 原因复现

`TestStopDecisionProjectionFailure` 只在确认决定后拒绝必要投影。修复前 passed 持久到序号 10（决定为 9），continued 到 9。均只有一次初始输入、请求和 Hook，均向宿主发送 **零** 终态。未决定前缀的恢复写入一次后吞掉投影错误。已承诺反馈使用原会话的原生证据，交付后投影失败能报告错误。空原生历史的准备失败属于内容错误。收紧九个已有取消与写入故障窗口为恰好一次终态后均通过。

## 首轮结构与契约复核

| 检查项 | 结果 |
|---|---|
| 接管与恢复 | `Runtime` 从 56 个字段、207 个方法分布在 50 个文件变为 51 个字段、120 个方法分布在 33 个文件。新增控制权与短期 `active` 分开。启动前准备与恢复排他，退出后不再接管 |
| 操作与回合 | `runTurn` 从 248 行变为 29 行。D1 的七处会话临时槽全部移除。`operation` 取得不可变设置和出口，`turnRun` 负责本轮推进，`toolTurnState` 保存本轮调用与预算，恢复另建证据。无当前回合反查、复制 Runtime 或额外并发执行者 |
| 单次请求 | `sampleOnce` 48 行。异常流排空后移交唯一候选，普通与联合安装共用 `sampleBatch.install`，展示序号先于安装。独立摘要持有自己的来源。必要投影成功后才发布整轮计量，失败保留已安装样本 |
| Stop | 放行与续轮投影故障均收到一次失败，无额外请求或相反终态。未决定恢复的投影故障向上传递。用同一 continued 证据验证缺操作、空历史、已交付后投影失败和再次打开只补中断终态 |
| 命令与领取 | `handleCommand` 从 211 行变为 83 行。启动前复制输入，按有序身份和控制实例核销额度。承载请求留到 worker 退出。取消与排空分开，控制循环不持有 Context |

逐项核对 `runtime/chat-turn` 增量与现行主规格、`runtime/input-control`、`runtime/conversational-input`。保留外部事件、队列接纳点、双协议原生提交顺序与 G03 有条件的失败收尾。原有 G10 绑定和任务独立保留。

## 首轮回归成本

G06 净增业务 261 行、测试 227 行，全树 96297/64183，`2P - 3T = 45`。新增场景只覆盖投影失败、接管竞争和原用例未区分的解决结果。相邻轮次复用调用 ID，实际技能执行看到 1、0 份显式选择，线程保留两份计量。输入接纳后取消同时验证用户事件与持久化游标。九项交接、取消和投影定向 race 共 2.777 秒。脚本、固定样本、默认 race 和 smoke 清单未增加。

## 首轮全局自检

`git diff --check`、`make branch-check`、OpenSpec 严格校验 84/84、`make verify` 通过。763 项普通测试、70 项清单 race，64.800 秒。原生 macOS arm64 `make smoke` 61/61，35.082 秒，56 项 PTY 均记录终端恢复，另有五项插件场景。使用本地服务，未验证其他原生平台或托管服务。

## 联合回归

首轮在两项独立自检后同时运行 Runtime 与 App 的 17 项定向 `go test -race -count=1`，全部通过，94 个子用例，无跳过。Runtime 1.931 秒，App 26.131 秒。

- `TestOnlineBindingRequiresEnabledOperations`、`TestHookBindingRejectsUnusableSelection` 和 `TestRuntimeControlCoversRecoveryIdleAndRetirement` 覆盖错误装配、热重载拒绝和控制权交接。
- `TestStopDecisionProjectionFailure`、`TestStopBothProvidersRealRunnerSameTurnAndRestore`、`TestRestoreAsyncContinuationAfterTools` 与提示检查、Hook 恢复用例对照未决定、待交付和已交付的日志前缀。未重跑工具或脚本，恢复后原生上下文和请求保持一致。
- `TestProviderCallIDScopeAcrossSamplesAndTurns`、`TestRuntimeEffortDualProviderToolsRecoveryAndRestart`、`TestToolLoopCrashPointsReconcileLocallyForBothProviders`、`TestCachedProvidersSameThreadLiveAndRestoredCanonicalRequests` 核对 Responses 和 Messages 的跨轮 ID、请求字节、原生顺序、缓存指纹和计量。联合写入、输入取消、技能授权和投影故障均保持各自的结算边界。

## 实现复核

复核后 Runtime 保持 51 个字段，122 个方法分布在 34 个业务文件。新增的接管和交付方法集中处理已有边界，仍由单一控制循环推进。

- **接管**　恢复与启动先竞争控制权，再检查日志和会话健康。失败的宿主曾在真实 owner 存活时仍准备输入、登记退出原因。现在预处理和管理命令都要求当前循环就绪且存活。恢复写入失败后不再对同一实例报告就绪。
- **取消**　宿主可以在前缀编码期间取消。领取与前缀选择分开，在启动、同轮领取与压缩预检后复查信号。明确发生在 writer 接纳前的回合取消只有一次宿主失败，不能把会话标记成写入损坏。插件关闭回归先取得交互控制权，提前返回与进入读取都可观察。
- **Stop**　在线与恢复共用 `installStopDelivery`。只安装 Stop 历史观察者并让其拒绝反馈投影，原路径绕过它并写入两批。修复后只写入原生交付，观察一次，返回错误并停止接管。再次打开仅补中断终态。
- **工具证据**　移除工具组重复的事件出口和调用映射。历史投影与结果展示共用已验证的输入选择证据，续轮、重写和恢复保留各自的生命周期。组内调度与账本拆分归 G07。

七个临时故障用例在复核前均能重现偏差。定向 race 通过 39 项，含上述七项，Runtime 3.629 秒、headless 2.031 秒。仓库内扩充接管、Stop 投影、装配与授权用例，新增 `TestHostCancellationDuringPrefixSelection` 以准备回调内取消确定性验证队列只结算一次，定向 race 约 0.01 秒。修正插件测试后单项 race 用例约 0.12 秒。与首轮联合验收相比，业务增加 45 行，测试增加 42 行。最终 96342/64225，`2P - 3T = 9`。脚本、样本预算及默认 race 清单不变。


## 真实服务端到端验收

在 macOS arm64 用最终 CLI 连接 DeepSeek 的 `deepseek-flash`，分别使用 Responses 与 Messages 兼容端点。两个协议各跑以下三组，均通过。每组独立 HOME 和合成工作区，只发送测试指令与随机校验码。检查输出和测试文件未发现凭据原值。真实请求未启用思考，未连接 OpenAI 或 Anthropic 官方托管服务。

| 路径 | 两个协议分别观察到的结果 |
|---|---|
| stream-json 文件读取、排队与冷启动 | 随机校验码由 Read 获得。删除源文件后恢复，3 轮 4 次采样、仅一次读取，结果和下一轮后缀正确。会话身份、稳定指纹与日志前缀不变，最近回合用量与终态一致 |
| 首个增量后中断 | 只产生一个取消终态，下一轮独立成功。旧 TurnID 被拒为 `turn_mismatch`。仅新一轮产生用量记录，重开未写入 |
| 交互终端 Stop 纠正 | 真实审批与命令 Hook 两次检查，两次采样只完成一个回合，第二次输出含反馈码。退出后按仓库冒烟口径比较终端属性，仅 macOS 的 `PENDIN` 标记有差异 |

另外分别复制两段截至完整批次末尾的日志到隔离目录，模拟中断。分别截在 `tool_call_result` 后和决定续轮的 `turn_stop_hook_decided` 后，后者移除本轮 Hook 配置。每次重开只追加 `provider_native_commit` 与 `turn_failed`，原生 payload 和正常路径相同。再次打开日志逐字节不变。下一次真实请求能复述对应校验码，工具或 Hook 没有重跑。请求 canonical bytes 与完整原生顺序由本地可控服务和 golden 另行核对。


## 复核后的全局自检与联合回归

`make branch-check`、`git diff --check` 和 OpenSpec 全量严格校验 84/84 通过。`make verify` 61.328 秒，普通测试 764 项，重点 race 70 项。macOS arm64 `make smoke` 61/61，35.247 秒，56 个终端场景全部恢复，另有 5 个插件场景。`make test-race-full` 98.334 秒，34 个包、764 项及 1328 个子用例全部通过。Linux 与 Windows amd64 CLI 仅交叉编译通过。

随后重跑 Runtime 和 App 的 `go test -race -count=1`，24/24 项和 107 个子用例全部通过，无跳过。Runtime 2.439 秒，App 26.572 秒。在首轮 17 项上增加宿主取消、源会话退役、缺投影禁止发布、部分领取拒绝、Stop 取消与 Sync、工具输入重写安装失败及插件准备期间关闭七个交界场景。

## 归档

2026-12-18 完成 17/17 项任务并归档。[runtime/chat-turn](../../../specs/runtime/chat-turn/spec.md) 新增 2 条要求和 11 个场景，覆盖回合交接、样本结算及宿主终态。核对全部增量与原有要求，归档后严格校验 82/82 通过，活动变更为 0。
