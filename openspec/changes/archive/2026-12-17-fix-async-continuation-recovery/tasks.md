## 1. 构造确切的中断前缀

- [x] 1.1 复用 `internal/session/session_start_test.go` 与 `replay_test.go` 的现有构造，组合已配对工具组和完整异步续轮。在修复前确认完整及元数据回放均误判。已有纯异步 fixture 仅作对照，不由当前 encoder 在测试运行时重制。
- [x] 1.2 复用 `internal/app/prompt_submit_recovery_test.go` 和工具组前缀辅助函数，用明确的批次提交信号或下一请求作为中断点。核对连续序号、已配对输出、同批两个原生增量及一份 usage，不靠 sleep 或概率调度。

## 2. 按未完成义务选择计划

- [x] 2.1 收敛 `internal/session/replay.go` 的 EOF 分类，验证组合前缀只得到 `InterruptedTail`，纯工具输出边界仍得到已提交输出的 `ToolRecovery`，未配对组仍保留有序调用。核对独立 AsyncAfterTools 和带 steering 的输入边界不多计 usage，非法计划不会降级为普通中断。
- [x] 2.2 检查异步续轮之后的新工具组与开放 Stop 分支，验证两者均不会被历史异步标志遮蔽。核对已交付 Stop 但未提交下一样本时仍由 Stop 收尾。保留 `ToolRecoveryPlan.Validate`、压缩前置条件、残批校验和独立 Hook 收尾次序。
- [x] 2.3 复用重复交付、过期凭据和错误采样位置的负例，验证损坏前缀拒绝且不补偿，合法残批按前一完整边界分流，只有在线恢复在原生校验后能 repair。

## 3. 验证读取与在线恢复一致性

- [x] 3.1 核对 Catalog 接受合法条目、离线预览显示未完成且 journal 字节不变。核对配置或原生验证失败不 repair、不补偿，不让元数据回放承担原生还原。两家 Provider 正常完结对照均保留成功终态。
- [x] 3.2 在线恢复及再次恢复核对只追加一次原 turn 的 `session_interrupted`，原调用、Hook、异步投递和模型请求次数不增加。沿用已有失败注入确认终态 Sync 失败不能开放新会话。
- [x] 3.3 令另一独立异步运行仍开放，在原 turn 失败记录已保存、该运行尚未结算处再次中断。核对重开只补该运行的 `hook_run_finished`，下次重开零重复，首个反馈来源不被二次消费。
- [x] 3.4 对比相同提交前缀及下一输入的规范请求 bytes、原生条目顺序、指纹和真实 usage，确认续轮反馈只出现一次且不进入用户输入历史。

## 4. 验收与交付

- [x] 4.1 更新总体架构、踩坑记录和治理路线图，列清各恢复路径与实际回归入口，核实 `fix-uncertain-tool-turn-closure` 仍能使用已配对输出分支。
- [x] 4.2 在实现分支运行 `openspec validate fix-async-continuation-recovery --strict`、`make verify` 和原生 macOS `make smoke`，核对执行集合、耗时、测试规模及终端恢复。将简短验收结论和未覆盖风险写入 change，原始输出留在忽略目录。
