# 阶段验收

2026-12-17 在 macOS arm64、Go 1.24.13 上验证。

- 故障注入先复现无 Post 漏失败终态、有冻结 Post 漏配对和已配对恢复丢失原因。复用 `TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary` 覆盖同步 Pre、Post、异常结果、迟到取消和写入、安装失败，确认首个未确认点后不追加。持久化 `outcome_uncertain` 与唯一宿主 `session_write_failed` 分开验证。
- `TestToolLoopCrashPointsReconcileLocallyForBothProviders` 在实际补偿输出后再次截断，重开保留原因且不重复执行。与 G02 的独立反馈、续轮和 Stop 用例联合通过，原生请求、指纹及计量可对照，无 JSONL 或外部协议变更。
- 临时 Go overlay 补查实际 AgentLoop 拒绝后续输入、首项不确定末项取消、结果与输出两侧重放和非法计划组合，未增加常驻矩阵。

- 当前 change 及全量 OpenSpec 严格校验通过。`make verify` 通过，普通 739 项、重点 race 70 项，测试报告耗时 66.624 秒。
- `make smoke` 原生 macOS 61 个场景通过，包含终端恢复，耗时 36.483 秒。
- 本阶段测试 Go 净增 79 行。全仓业务与测试行数比 1.5349:1，脚本 4933 行，预算未变。无新增默认 race 或 smoke 场景。

采用本地测试服务和故障注入，未验证真实外部模型服务或其他平台的原生终端。

## 实现复查（2026-12-17）

同步 Pre 检查已提交不确定决定和目标取消，但活动视图仍显示 `running`。已将结果确认、活动结算和失败返回分开。复用 `TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary` 检查 Pre 与 Post 的最终状态和错误码，修复前 Pre 断言失败，修复后定向 race 通过。额外以临时回放验证输出提交前后各一次中断、AgentLoop 拒绝新回合和未执行项取消。
