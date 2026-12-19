# G13 独立验收

2026-12-19，macOS arm64，Go 1.24.13。以 `3261c7c` 为起点。对照[操作清单](design.md)实施，未变更 Runtime、Provider、Session 记录和 headless 入口。

- [提交前撤销](../../../../internal/tui/skills_test.go)和[压缩完成时仍有旧补读](../../../../internal/tui/compaction_presentation_test.go)先在原代码上失败，修复后通过。提交屏障区分未调用、交付后拒绝、接纳成功但尚未消费。接纳与快照之间按 Esc 不重开缓存面板。交接接受前可继续操作，接受后旧入口拒绝延迟命令。
- 首轮全仓检查发现双协议工具用例在控制关闭后查询历史。将完整命令与冻结结果的检查移到会话存活期间，增加控制结束后拒绝调用的断言。重跑通过，普通阶段该用例 1.66 秒。
- `make branch-check`、`make verify`（64.64 秒，普通 773，重点 race 72）、`make smoke`（35.55 秒，61 个场景，56 个 PTY 恢复，5 个非 PTY）与严格 OpenSpec（84/84）通过。原 race 清单的关闭升级与提交屏障分别用时 0.05、0.01 秒，覆盖在途等待和句柄撤销。Go 生产/测试行从 96,763/64,455 变为 97,076/64,579，测试脚本 4,933 行不变。
- G14 复用 `RunOperation`、候选接受时的封闭、主线替换与各自代次。界面负责选择与内容失效，清理权留在宿主。独立门未连接真实服务，原生 Linux 和 Windows 未测。联合结论见 [G14](../2026-12-19-separate-tui-interaction-models/verification.md)。

## 实现复核

- [接纳与开始之间的停止](../../../../internal/tui/model_test.go)和[终态先于延迟命令](../../../../internal/tui/context_test.go)均先复现再修复。`starting` 先绑定请求，仅 `queued` 可取回。停止请求等匹配的回合 ID，自动压缩共享回合的撤销句柄，手动压缩单独撤销。终态之后执行早先生成的停止命令，宿主调用次数为零。停止交付被拒时撤下等待提示。
- 复核了候选接受、关闭升级和控制流排空，宿主仍独占登记、取消及等待职责。新增两项测试在普通阶段分别报告 0.00 秒。全仓与真实双协议结果见 [G14 复核](../2026-12-19-separate-tui-interaction-models/verification.md#实现复核与联合验收)。

## 归档

2026-12-19 完成 24/24 项任务，已同步主规格并归档。[聊天](../../../specs/tui/basic-chat/spec.md)新增 3 条要求、15 个场景，[转录](../../../specs/tui/tool-transcript/spec.md)新增 1 条要求、6 个场景。
