## 1. 固定作用域与失败位置

- [x] 1.1 用 `make test-ratio` 记录实施前 P、T、脚本与 fixture。核对 [G01 的现有对照](../../../../internal/app/tool_loop_e2e_test.go) 和 [D1–D3](design.md) 的身份范围，记录能复用的用例及预期净增成本。
- [x] 1.2 在现有 Runtime 回合用例用 GenerateInvocationID 依次控制成功组、后一个位置重复的跨轮组和可复用的未接纳 ID。取得修复前的重复 Ready 前缀或过晚失败证据，核对真实批次与调用次数，不依赖随机碰撞。

## 2. 贯通完整前缀

- [x] 2.1 将完整 ReplayPlan 的成功结果与只读身份集合绑定。用既有有效和损坏前缀验证空根、已配对、仅 Ready、重复、截尾及取消，完整与元数据回放的合法性一致，后者不交付索引。
- [x] 2.2 在 sessionService.restore 成功构造 assembledSession 时传出只读值，经 `chatPlan.runtimeConfig` 和 `chatRuntime.New` 送至 Runtime。分别观察 resume 和 createStaged 丢弃第二返回值后的实际配置，验证 Reconcile 前已有身份，fresh 与独立根不继承。
- [x] 2.3 用实际普通与历史分支对照首次激活和重开，验证压缩前父段占用、未复制后缀可用、撤销不污染来源。复用 TestBranchArtifactHistoryKeepsOutputAuthorityWithItsProducer，核对无全表复制或授权扩张。

## 3. 调整在线接纳

- [x] 3.1 以运行实例已提交增量及组内临时判断替换 turnRun.invocations。保留整组 Provider 检查和逐项策略顺序。用同批、跨样本、跨轮冲突验证生成次数、错误分类与未重抽。
- [x] 3.2 仅在 commitSampleBatch 安装成功后、publishCacheSnapshot 之前登记整组。核对 Sync 不确定、Finalize 失败与安装后投影失败时均不继续，重开以实际日志为准。
- [x] 3.3 回跑 1.2，至少一条路径不注册 ToolHistory。核对真实请求次数与临时展示结算，确认拒绝组没有原生提交、用量记录、Ready、工具活动、审批及执行，允许时只落一个失败终态。后续合法组可复用未提交候选，先前已提交身份仍受保护。
- [x] 3.4 以 [工具恢复](../../../../internal/runtime/runtime_test.go) 的 TestReconcileToolTurnClosesCrashPointsWithoutExternalCalls 验证补偿只消费旧身份。再注入同一 ID，拒绝发生在新 Ready 前，第二次重开无重复结果。

## 4. 联合回归与交接

- [x] 4.1 复用 TestProviderCallIDScopeAcrossSamplesAndTurns 与 TestToolLoopCrashPointsReconcileLocallyForBothProviders。两家协议均保留同轮拒绝、跨轮可用，并核对连续与恢复的原生顺序、规范请求字节及 fingerprint。
- [x] 4.2 更新[工具设计](../../../../docs/architecture/tool-system.md)、[总体架构](../../../../docs/architecture/overall-architecture.md)及[路线图](../../../../docs/roadmap/architecture-governance.md)。在简短验收中向 G23 交付前置拒绝、Sync 未确认、Finalize 失败及后置观察失败四个观察点，说明 G24 不重置身份。
- [x] 4.3 检查变更差异与每项状态，记录净成本和测试耗时。执行 `openspec validate --all --strict`、`make verify` 和原生 macOS `make smoke`，核对终端恢复证据。列明未覆盖项，未验收不标完成。
