# G05 回放与恢复决策验收

2026-12-18，macOS arm64、Go 1.24.13。

## 首轮实施

以 G08 验收后的 95663/63744 行为基线。核对 Session 的 EOF、回放及前缀测试，App 的 `sessionService.restore`、`resume`、`assembledSession`、Runtime 装配、预览、分支与回退。装配和分派原来各深拷贝一次工具及 Stop 计划，现已改为只读传值并移除这两个计划的 `Clone`。同步迁移 App 恢复测试、`exec_interactive_darwin_test.go`、`session_start_e2e_darwin_test.go` 和 Runtime 的 `hook_input_rewrite_recovery_test.go`。独立的 `runtime.Config.InterruptedTail` 保持原义。

同一前缀的两种回放通过合法、损坏与残批对照。9 项定向 race 包括 G08 的 8 项回归和双协议异步续轮，Session、Catalog、App 分别耗时 1.530、1.480、3.186 秒。另跑 17 项跨层回归，Session、App、Runtime 分别耗时 0.360、4.709、0.397 秒。复用本地双协议服务实际比较原生顺序、下一请求字节、指纹、用量和跨回合调用 ID。App 在追加接口注入写失败，Session 在 writer 注入 Sync 失败。另对 G03 的 `TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary` 定向跑 race，耗时 1.944 秒。未重建原评审的一次性探针。

2026-12-18，首轮实施结果通过 `make branch-check`、`git diff --check`、`make verify`（70.402 秒，普通 758、重点 race 70，架构包 5.105 秒）和原生 macOS `make smoke`（34.643 秒，61/61，56 个终端场景均恢复）。OpenSpec 严格校验 84/84，已核对 `session/resume` 新增要求、原预览场景及链接。Linux 和 Windows amd64 的 Session、Catalog、App、Runtime 仅交叉编译了测试二进制。未执行其他平台原生验收、全量 race 或真实外部模型验证。

## 实现复查

- `TestSessionStartActivationFixtureRetainsOnlyCompleteDelivery` 复现了只剩一条已重算校验和的关闭行时，错误计划摘要被两种回放接受。`TestPromptSubmitReplayBindsSessionStartAndStopInput` 复现了纠正输入正确、同批反馈属于另一回合时的漏检。修复后拒绝这些前缀。合法残批仍保留激活或 Stop 义务。
- `TestAsyncContextRejectsReplayAndRepairsOnlyUncommittedPrefix` 验证四行交付只落盘异步首行时，现有同步候选必须已经可以交付。另用临时 Go overlay 验证带异步前缀的激活关闭行使用错误 Provider 时不能进入修复。
- `TestReplayPlannerReportsToolRecoveryStates` 复现了 16 个工具样本都配对后仍接受第 17 个无调用成功样本。现在保留末组义务，拒绝超额样本。临时对照验证 64 个调用已配对后不能接纳新的工具后输入，剩余额度内的纯文本样本仍然可以完成回合。
- 用临时 Go overlay 逐行截断现有样本。从 130 份可完整回放的独立日志中去重得到 502 个完整批次边界和 227 个残批边界。元数据与完整回放的身份、标题、分支、已提交输入和元数据一致。每个残批的完整计划等同于仅回放其已提交前缀。临时检查耗时 1.49 秒，没有增加固定样本或默认测试矩阵。

## 联合自检

17 项定向 race 通过，Session、Catalog、App 分别耗时 2.423、1.547、3.500 秒。两个变更及全仓 OpenSpec 严格校验均通过（84/84），已核对增量场景和本地链接。全局检查通过，包括 `make branch-check`、`git diff --check`、`make verify`（64.284 秒，普通 758、重点 race 70，架构包 4.331 秒）和原生 macOS `make smoke`（35.739 秒，61/61，56 个终端场景均恢复）。另为 Linux 与 Windows amd64 交叉编译了 Session、Catalog、Runtime 和 App 的测试二进制。使用仓库样本和本地测试服务，未跑全量 race、其他平台原生终端及外部模型。

本次复查相对首轮结果业务 Go 净增 21 行，测试 Go 净增 16 行。第一阶段相对 `1025697` 合计净增 239 和 479 行，当前 95860/63903，比例 1.5001∶1。在业务代码行数不变时还可增加 3 行测试。脚本 4933/4933，固定样本仍为 324 个、5177412 字节。未扩大默认 race 清单和冒烟场景。

## 归档

2026-12-18 完成 15/15 项任务并归档。已将唯一主回合恢复结论和 7 个场景同步到 [session/resume](../../../specs/session/resume/spec.md)，并核对与 G08 的取消边界。未修改既有 JSONL 格式或写入顺序。
