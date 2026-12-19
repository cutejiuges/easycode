## 1. 明确现有失败语义

- [x] 1.1 核对 [G22](../2026-12-20-enforce-thread-invocation-identity/design.md) 已验收的四个样本停止点。用 `make test-ratio` 和既有故障用例记录基线、可复用断言及新增成本。确认本地 ID 拒绝仍停在工具组生成之前。
- [x] 1.2 按 [D1](design.md) 分类所有生产封锁读写点及 confirmedToolUncertainty 的直接消费者。区分同步 Pre/Post、PermissionRequest、后台运行和纯观察。核对新执行、已接纳等待和写权限，禁止从相同状态名推导跨来源授权。
- [x] 1.3 用 TestWriteUncertainStopsSiblingsButPersistsFrozenOutput、TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary 和 TestHookEveryDurableBoundaryStopsAfterUnconfirmedSync 固定成功收尾与失败停止点，记录 kind、序号、执行和终态次数。

## 2. 收敛禁止新执行和调用结算

- [x] 2.1 建立单向封锁入口，迁移回合、控制、移交与异步工作。静态核对原子写入口唯一，writer 仍由自身判定健康。用 TestUncertainHookCleanupClosesAdmission 验证不新增工作且原 owner 正常退出。
- [x] 2.2 迁移样本、输入、Stop 和安装失败路径。逐处核对普通预检、未接纳取消、未确认提交及提交后观察失败，保留真实 durable 序号、原错误分类及唯一展示结算。
- [x] 2.3 在 executeExclusiveCall 退出并清除 running 后，由唯一入口解释私有直接错误。复用 TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary 的 pre-uncertain、post-uncertain 和目标不确定场景。按同一位置的实际证据判断，Pre 拒绝仍关联原调用，不能要求存在可执行输入。附加错误或不符合当前阶段的票据不得取得许可。
- [x] 2.4 将目标不确定时冻结 Post 的跳过判断绑定到实际路由和无启动事实。用 TestPostEverySyncFailurePreservesRealResultAndStops 与 TestPreAndPostShareOneReservationAcrossActualRoute 验证跳过前票据仍在，跳过成功后才检查完整性。失败不处理兄弟，已开始的检查不得跳过或重跑。
- [x] 2.5 保留已接纳任务退场、取消兄弟和结果顺序。用 TestStartedAppendFailureWaitsAcceptedCallsAndStopsLaterCalls 与 [Task 边界](../../../../internal/runtime/task_boundary_test.go) 区分无有效回执和已安装 admission 后投影失败。核对各位置的派发次数、等待、票据结算与接收前取消。给 G25 留下唯一捕获归还点。

## 3. 分离组内进度与回合动作

- [x] 3.1 让调度和 run 传递局部处置，不再重新解释错误。验证未启动兄弟的取消结果追加或观察失败会立即停止，不能凭复合错误中的原不确定原因继续提交。
- [x] 3.2 将组内 phase 与返回结论分开。按 [D3](design.md) 的四种动作核对所有调用槽、检查、票据、有序原生输出和观察。注入配对 Sync 成功后安装失败，确认不重复配对或越过故障写终态。
- [x] 3.3 turnRun 仅消费组结论。验证不确定优先于预算与取消，普通失败仍按原有顺序。专用终态失败后不再尝试普通终态。核对 durable 失败原因、宿主错误分类及唯一通知。
- [x] 3.4 复核恢复仅按 Session 的真实材料决定补缺。通过 [双协议恢复](../../../../internal/app/tool_loop_e2e_test.go) 验证未配对、待 Post、已配对待封存、已终结四类前缀，分别检查普通中断与不确定的持久化归因，再次重开无重复外部调用或补偿。

## 4. 验收与交接

- [x] 4.1 对照 1.2 清单检查无分散授权、错误字符串控制、隐式第二提交者或锁内等待。更新[总体架构](../../../../docs/architecture/overall-architecture.md)、[工具设计](../../../../docs/architecture/tool-system.md)及[路线图](../../../../docs/roadmap/architecture-governance.md)，向 G24 交付四类前缀及实际停止点。
- [x] 4.2 核对测试行数、脚本与 fixture 成本、必要 race 选择和任务状态。运行 `openspec validate --all --strict`、`make verify` 与原生 macOS `make smoke`，记录实际耗时、终端恢复和未覆盖风险，回写简短验收。
