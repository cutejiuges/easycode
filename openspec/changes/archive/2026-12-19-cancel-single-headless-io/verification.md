# G20 验收

## 首轮交付顺序与自检

先在 `9985f2f2` 复现 R01。隔离首版会超出测试比例门 6 行，保留关键回归，先独立验收 [G21](../2026-12-19-reduce-redundant-test-cost/verification.md)。本项从 P=97,960、T=65,210 开始，Provider 测试差异与 G21 完全一致。首轮 ΔP=+344、ΔT=+316，脚本及固定样本未变。

- macOS arm64、Go 1.24.13，沿用 G21 并发配置。分支、差异、比例、严格 OpenSpec 84/84 和 `make verify` 通过。普通 788、重点 race 73，耗时 39.618 / 18.344 秒，总计 58.138 秒。原生 `make smoke` 61/61，37.051 秒，56 项终端恢复、5 项非 PTY 插件场景。
- [信号与租约](../../../../cmd/easycode/single_pipes_unix_test.go)新增 1 个普通入口、3 个子场景，合计 0.31 秒。另 2 个普通入口验证管道归还与成功后的清理诊断。仅归还入口加入 darwin/linux 重点 race，覆盖停止注册及回调接管，所在命令 1.195 秒。其余两个入口不重复运行子进程或串行渲染。Linux、Windows amd64 完成 CLI 与测试交叉编译，未原生运行。未执行手动全量 race。

## 真实管道与故障注入

本地 Responses 服务配合真实 CLI、隔离 HOME 和持续开放的管道。旧版在信号后观察 1.8 秒，三条路径仍在等待，输出两例均占用 lease。修复后不靠 EOF、排空或杀进程即可返回 1。观察时长不构成退出期限。

| 场景 | 修复后结果 |
|---|---|
| 输入标记已读走，写端不关闭，SIGINT | `input_read_failed`，stdout 空，无会话或请求。完整输入交接前取消为 `user_cancelled`。附加输入、显式 `-`、UTF-8、组合 4 MiB 上限与用法优先级通过 |
| JSON 增量受阻，SIGTERM | 首两帧完整，随后只有增量前缀。一次请求，唯一 `turn_failed` |
| 最终文本受阻，SIGTERM | 只交付原文前缀。一次请求，唯一 `turn_completed`，保留 5 个输出 token。无取消的慢读对照完整交付一次并退出 0 |
| 成功交付后注入 App 清理失败 | 旧版在 `turn.completed` 后追加 `error`。现退出 1，独立 stderr 仅一次诊断。联合复查又检出普通文件合并时多一行诊断，修复后同一文件和同一管道均只含原四帧 |

两条受阻输出在发信号前均满足 `IsJournalBusy`。子进程在 `run` 返回后等待，父进程已可独占打开，连续两次重开字节一致，回放无需补偿。Host 原有测试核实最终清理前仍持有租约。

仓外 overlay 与预填管道核对首帧失败、首帧后接纳前取消均无新回合和请求。启动错误、末帧、合并与独立诊断受阻均能取消。另核对挂断剩余数据、同时就绪、短进度、断管、初始阻塞位、部分准备和释放失败。保留首个故障，坏流不重试。流式 EOF 关闭失败、普通回合失败和已报告错误沿用原分类。

## 实现复审

- 真实 CLI 将 stdout 指向只读管道，复审前 `--print` 已经完成一次请求并写入 `turn_completed`，`--json` 也创建了会话。修复后两者均在进入 App 前报告 `output_failed`，零请求、零日志文件。输入方向同样在借入时检查。
- macOS 命名 FIFO 输入读走正文后再关写端、输出写满后再关读端，原实现仍等待。改用 [select](../../../../cmd/easycode/single_wait_darwin.go) 后均能自行结束。另测满管道取消及正常慢读，阻塞位复原，已完成回合保留且租约释放。数据副本或唤醒读端超出集合容量的两处准备失败均在 App 之前收尾。[Linux](../../../../cmd/easycode/single_wait_linux.go) 继续使用 poll。
- 复查真实 SIGINT / SIGTERM、首帧、接纳、受阻诊断、挂断与部分初始化。子进程返回后继续停留，连续两次开日志均无待修复尾部，回放结果正确且字节不变。注入成功后清理失败，JSON 仍仅有四帧，独立诊断一次，退出 1。
- [新增 FIFO 用例](../../../../cmd/easycode/single_pipes_unix_test.go) 在写端关闭前确认读返回 EAGAIN，检测遗漏的 EOF 通知及错误方向。普通测试报告 0.00 秒，不重复进入 race。信号与租约三项共 0.44 秒，重点 race 的管道归还命令 1.210 秒。Linux 和 Windows amd64 的 CLI 与测试、macOS amd64 的 CLI 均通过交叉编译，仅 macOS arm64 原生验证。

## 联合回归

- 复审后 `make verify` 共 60.240 秒。普通 789 个入口用时 40.240 秒，重点 race 73 个入口用时 19.824 秒。原生 `make smoke` 61/61，36.318 秒，56 项终端恢复、5 项非 PTY 插件场景。未执行手动全量 race。
- 按包、阶段、完整名称和结果核对，保留 [G21 独立验收](../2026-12-19-reduce-redundant-test-cost/verification.md#实现复审) 2,279 条，新增普通 7 条、重点 race 1 条，合计 2,287 条通过，其中普通 2,149、重点 race 138。CLI 在 race 中发现 10 个入口，选 1 个，其余 9 个明确排除。37 个默认 seed 均保留。
- 两家采样、显式设置、插件、默认与 Plan、摘要取消、Exec、ReadArtifact、Pre、Post、Steering 及压缩续轮通过。逐一核对 [Headless](../../../../internal/app/headless_e2e_test.go)、[缓存及规范请求](../../../../internal/app/cache_e2e_test.go)、[工具崩溃恢复](../../../../internal/app/tool_loop_e2e_test.go) 的两家实际通过记录，见 [G21 D4](../2026-12-19-reduce-redundant-test-cost/design.md)。
- 真实 DeepSeek `deepseek-flash` 兼容端点分别验证 Responses 与 Messages。最终 CLI 以 `--json -` 合并重定向到普通文件，随后新进程 `--print --resume` 回答首轮随机标记。各 14 条连续记录、两轮成功，原日志前缀不变，无工具调用。输出和临时文件未发现所用密钥，临时会话已清理。官方托管服务未测试，故障路径由本地可控服务验证。
- 复审后的 G20 从 P=97,960、T=65,173 开始，ΔP=+388、ΔT=+359。全树 P=98,348、T=65,532，`2P−3T = 92 + 3×103 + 2×388 − 3×359 = 100`。脚本 4,933/4,933，固定样本 324 个、5,177,412 字节。

## 归档

2026-12-19 已完成 18/18 项任务并归档。[单次 Headless 输出](../../../specs/headless/text-output/spec.md)新增 1 条需求、修订 4 条，保留 35 个原有场景并新增 13 个。

## Linux 联合复验

[PR #70 首轮 CI](https://github.com/cutejiuges/easycode/actions/runs/50504190131) 对提交 `e95cc9fc` 在 Linux amd64、Go 1.24.13 上执行 `make verify`，普通 760、重点 race 72 个入口通过。逐条核对[真实子进程回归](../../../../cmd/easycode/single_pipes_unix_test.go)，确认 stdin、JSON 增量、最终文本在对端保持打开时均可被信号中止。两条输出路径均在进程退出前释放租约。FIFO 方向与 EOF、清理诊断、管道归还及其 race 检查通过。

同次运行也通过双 Provider 压缩取消、Post 恢复、Headless 续写、缓存请求与工具崩溃恢复。Linux 验证使用本地服务和 CLI 测试子进程。独立 CLI 与真实兼容端点、原生终端冒烟仅在 macOS 执行，Windows 仅做交叉编译。
