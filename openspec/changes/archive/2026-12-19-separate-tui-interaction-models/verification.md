# G14 独立验收与第五阶段联合回归

2026-12-19，macOS arm64，Go 1.24.13。以 [G13 独立验收](../2026-12-19-move-ui-operation-contexts-to-host/verification.md)为实施基线。两项均未修改 Runtime、Provider、Session 记录、缓存策略或 headless 入口。

## 职责复核

- 按实现复核后的生产代码统计具名字段和 Go 接收者，根 `Model` 从 83 个字段、269 个方法降至 50 个字段、205 个方法。声明根方法的文件从 50 个增至 51 个，保留了将局部结果交给根模型处置的适配方法。相对阶段起点，`model.go` 从 1,455 行减至 467 行，`transcript_browser.go` 从 817 行减至 609 行。
- [四页缓存](../../../../internal/tui/transcript_pages.go)由转录浏览器统一安装和失效。复核时发现同一锚点的所有正文分片都被固定，导致显式选择无法替换离屏分片。[回归](../../../../internal/tui/transcript_browser_test.go)先失败，改为只固定主线需要的正向正文首页后通过。还核对了反向翻页后的选中项、同游标旧列表、首次前置检查、补读期间换页及推理从实时到已提交的切换。
- [候选接受](../../../../internal/tui/file_completion.go)、[审批反馈](../../../../internal/tui/approval.go)和[状态浏览](../../../../internal/tui/session_status.go)分别由局部状态处理。根模型保留焦点、草稿结算、停止目标和交接决策。`Init` 首次订阅，`Update` 处理一个有序控制项后续订一次，流关闭后结束。没有新增控制消费者、跨包依赖或复制协议。
- **G17 交接**　[控制项](../../../../internal/tui/chat_control.go)仍需 `ControlItem.Validate` 和按类型取值，[事件投影](../../../../internal/tui/chat_events.go)仍按种类读取载荷。后续先测量校验与投影中的重复解码，保留严格入口和当前协议。

## 首轮独立检查

- 首次静态检查发现两处多余的 `return`，删除后通过。收窄锚点保护后重新执行 `make branch-check`、`make verify`（69.51 秒，普通 778、重点 race 72）、`make smoke`（35.25 秒，61 个场景，56 个 PTY 全部恢复、5 个非 PTY）和严格 OpenSpec（84/84），均通过。
- Go 生产/测试行 97,680/64,809，`2P - 3T = 933`。测试脚本 4,933 行，预算和 race 清单均未调整。新增的控制流身份与单订阅、显式阅读优先、前置检查失效、补读重新检查保护页、已提交推理替换五项测试，普通阶段单项均报告 0.00 秒。

## 首轮联合回归

- `internal/tui` 与 `internal/app` 选取 23 项交叉场景执行 `go test -race -count=1`，7.36 秒，全部通过且无跳过。覆盖接纳屏障与停止、审批抢占、旧快照、压缩补读、同游标更新、同线程重挂、切换失败、交接中退出和批准后的工具闭环。`TestInChatResumePreservesCanonicalProviderContinuation` 和 `TestCachedProvidersSameThreadLiveAndRestoredCanonicalRequests` 对 OpenAI 与 Anthropic 均通过，核对续写请求规范字节、原生顺序和缓存指纹。
- 在隔离的 macOS 终端连接 DeepSeek 的 Responses 和 Messages 兼容端点。两种协议均完成浏览帮助、缓存、上下文、状态与转录，缩放，退出后 `--resume` 续写，以及运行中从 `/status` 停止、`/clear` 新建、`/resume` 切回原会话并验证记忆。通过新写入的 `provider_native_commit` 和终端输出核对续写，已有记录前缀未变，序号单调，6 次启动均恢复终端。
- 两轮合计 10 条 `turn_started`，8 条 `turn_completed`，2 条预期的 `turn_failed`（`cancelled=true`），无 `tool_call_ready` 或 `tool_execution_started`。外部服务未执行真实工具，工具副作用由本地双协议用例验证。真实测试后收窄的离屏分片保护由本地全仓检查与联合 race 复核。全量 race 在下述实现复核中执行。

## 实现复核与联合验收

- [停止与问卷](../../../../internal/tui/user_questions_test.go)交错时，已发出停止意图的回合不再接受迟到的问卷、审批或信任决定。[过期面板回执](../../../../internal/tui/transcript_markdown_test.go)只续订控制流，不能引起缩放后搁置的补读。
- [转录阅读](../../../../internal/tui/transcript_state_test.go)保留游标和已提交正文，返回列表时追上新的可读范围。[压缩](../../../../internal/tui/compaction_presentation_test.go)按已安装检查点过滤更早的提交，避免回滚窗口。更新检查结果会清除对应的[离屏偏移](../../../../internal/tui/stop_hook_history_test.go)，[已保存输出](../../../../internal/tui/transcript_browser_test.go)跨标签复用同一内容身份。
- `make branch-check`、`make verify`（69.42 秒，普通 782、重点 race 72）、`make smoke`（35.88 秒，61 个场景，56 个 PTY 全部恢复）、严格 OpenSpec（84/84）通过。因停止句柄跨命令和挂载生命周期，另执行 `make test-race-full`（90.70 秒，782 项通过），从中核对 33 项联合用例，含两种协议的请求等价、工具闭环和恢复子场景，均通过。四项新增回归分别覆盖接纳后停止、终态撤销、停止先于问卷、跨回合阅读，普通阶段单项均报告 0.00 秒。业务与测试 Go 为 97,730/64,962 行，`2P - 3T = 574`，脚本 4,933 行，未增加默认 race 清单。
- 用复核后的二进制再测 DeepSeek 两种兼容端点。跨进程续写时打开转录，切换场景先停止、再新建并切回，均从新写入的 `provider_native_commit` 核对随机标记、旧日志前缀与连续序号。首次 Responses 切回后，依据日志完成和正文回显立即按 Ctrl+C，退出超时，该次不计通过。日志无法证明界面已消费终态。改为用 `/status` 确认空闲后退出，两种协议的切换场景均通过。完整通过的场景共 6 次终端恢复、8 次完成、2 次预期取消，未执行真实工具。未测原生 Linux / Windows 或 OpenAI、Anthropic 官方托管端点。

## 归档

2026-12-19 完成 29/29 项任务，已同步主规格并归档。[聊天](../../../specs/tui/basic-chat/spec.md)新增 2 条要求、14 个场景，[转录](../../../specs/tui/tool-transcript/spec.md)新增 2 条要求、10 个场景。两份主规格保留 G13 的全部要求。
