# 新建会话验收

2026-12-16 在 macOS 27.2.1 arm64、Go 1.24.13 上验收 `add-fresh-session`。保留单一当前记录格式和原有依赖。新根只写 `session_meta`、`thread_meta` 和可选的 `session_title_updated`。

## 用户路径

- 在隔离临时工作区通过 macOS PTY 运行本地构建，以合成提示词访问 DeepSeek `deepseek-flash` 的 Anthropic Messages 和 OpenAI Responses 兼容端点。每种协议分别完成原会话一轮、带标题新建后一轮、按完整 ID 返回原会话再一轮。核对三条独立根日志、标题、原日志字节、输入隔离、超长标题拒绝与更正、无色窄屏 Ctrl+G 详情、Esc 及退出码和终端属性恢复。最后一次 Messages 7.46 秒，Responses 8.10 秒。
- 本地另验跨目录 `--resume` 后连续两次创建命名空根。首个返回提示只将原路径显示在详情中，第二个使用聊天内 `/resume`。工作目录未改变，两个标题各自独立。输入召回与返还回归覆盖冲突技能、原意图、接受前取消以及保留待处理输入时查看两条恢复命令。
- 真实服务验证限上述兼容端点。未使用 Anthropic 或 OpenAI 官方托管模型，未验收 Linux 和 Windows 原生终端。故障注入、请求逐字节对照和 WebSocket 游标检查使用本地可控服务。崩溃恢复按正式路径、私有暂存与可修复尾部的残留状态验证，未进行物理断电试验。

## 关键证据

耗时来自本次 `make verify` 普通阶段，列出完整用例耗时。

| 风险 | 主要回归 | 秒 |
| --- | --- | ---: |
| 可见半成品、标题和起始序号错误 | `TestFreshRootPublishesOnlyCompleteBatches` | 0.17 |
| 坏候选吞掉已保存的 ID | `TestFreshPublicationSurvivesMismatchedCandidate` | 0.09 |
| 接受与退出争用退役原因，首次输入错用恢复 Hook | `TestFreshAcceptanceAndExitChooseOneRetirement`、`TestSessionStartBranchUsesDeferredResumeContext` | 0.46、1.41 |
| 取消、关闭或终端输出失败丢失结果或提前释放租约 | `TestBranchTerminalCancellationPreservesAdmittedOutcome`、`TestTerminalOutputFailureDuringHandoffWaitsForOwnedLeases` | 0.40、0.16 |
| 新会话沿用旧读证据、写入授权或工具输出访问权 | `TestFreshSessionDropsSourceAuthority` | 0.90 |
| 双协议初态、原生项、请求、缓存、任务或用量串用，空根无法被 `--continue` 发现 | `TestFreshSessionFirstRequestAndRecovery` | 1.22 |
| 新线程沿用旧连接游标或缺少独立缓存键 | `TestSessionBranchStartsOpenAIWebSocketWithoutSourceCursor` | 0.40 |
| 两种非交互输入误分派同名技能 | `TestHeadlessResumeNameStillInvokesSkill` | 0.66 |

## 质量门

- `make branch-check`、`make verify` 和 `make smoke` 依次通过。verify 用时 67.851 秒，普通测试通过 745 项，审计范围内的 race 通过 70 项，按顶层用例统计。原生 smoke 通过 61 项，用时 35.833 秒。
- 沿用既有交接许可与发布取消的 race 清单。另行以 `go test -race` 验证双协议首轮恢复、接管与退出、候选身份错误、输出失败与租约清理，4 项通过，包耗时 3.490 秒。
- Go 业务 95,444 行、测试 62,132 行，比例 1.5361:1。测试脚本 4,933/4,933 行，未增加脚本预算、依赖或固定样本。
- `openspec validate add-fresh-session --strict`、`openspec validate --all --strict` 和 `git diff --check` 通过。

## 2026-12-17 交付前复核

- `TestPickerStopReleasesOwnerWhenTerminalStopsReading` 在结果队列已满时停止消费，确认清理完成且错误可追溯。普通阶段耗时低于 0.01 秒。扩充的 `TestFreshPublicationSurvivesMismatchedCandidate` 验证迟到的取消不会占用下一次请求，耗时 0.12 秒。窄屏致命退出、连续失败、历史快照隔离和控制实例复用沿用现有用例。
- macOS 本地微基准用 4,096 条不同输入恢复最近 100 条。单次累计分配从 10,911,685 字节降至 197,242 字节，用时从 2.59 毫秒降至 0.29 毫秒。此测量仅覆盖输入召回。
- 本地可控服务对照 Messages 和 Responses 首轮请求、原生历史、缓存与恢复。另在两种配置下用 macOS PTY 运行实际 CLI，完成带标题 `/clear`、按 ID 恢复、拒绝超长标题并更正为无标题 `/new`、32 列 5 行查看详情和退出。三份日志分别为 2、3、2 条，原日志未变，命令未连接模型，退出码为 0 且终端属性恢复。本次复核未重跑外部服务。
- `make branch-check`、`make verify`、`make smoke` 依次通过。普通测试 746 项、审计 race 70 项，用时 61.658 秒。原生终端 61 项，用时 34.540 秒。另行定向 race 6 项通过，包耗时 4.753 秒。Go 业务与测试行数比为 1.5362:1，测试脚本预算未变。
