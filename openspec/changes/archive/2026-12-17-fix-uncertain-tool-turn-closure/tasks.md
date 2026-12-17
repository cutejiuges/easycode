## 1. 确认基础分类与故障

- [x] 1.1 在包含 `fix-async-continuation-recovery` 的基线上核对 Stop、已配对工具组、独立反馈与无调用续轮的分流。记录 `toolOutputsCommitted` 的全部读写点及计划构造方。
- [x] 1.2 扩展 `internal/runtime/exec_fault_test.go` 的完整回合，复用 `write_test.go` 的未准入项及 `post_hooks_test.go` 的计划。分别验证无 Post、有冻结 Post 两条路径的输出与终态缺口，同时检查不匹配结果的归一化。再从输出后前缀复现恢复归因丢失。若静态判断不成立，先修订方案。

## 2. 限制在线收尾权限

- [x] 2.1 在独占执行、同步 Pre 决定和同步 Post 终态的确认出口区分业务不确定与提交失败。只向当前组传递已确认结论。验证禁止新副作用，已接纳任务由原 owner 清理，目标结果与检查状态不互相替换。
- [x] 2.2 在 `executeApproved` 提前返回前，复用同步 Post 的 `none` 路径处理同调用未启动计划。断言唯一跳过终态、正确预算结算、零脚本及异步派发。无计划、已有终态及结算失败不得补造记录或重复关闭。
- [x] 2.3 串联调度器有序取消、输出 Sync、Finalize 及必要观察。在预算和取消分支之前仅为完整且已确认的当组写一次失败。核对 journal 的 `outcome_uncertain`、宿主唯一 `session_write_failed`、worker 返回错误及 AgentLoop 拒绝下一轮，确定结果和普通取消不变。
- [x] 2.4 利用已有故障点区分结果已记住但观察失败、Post 无法闭合、输出安装失败、writer poisoned 和终态提交未确认。验证从首个未确认点起无后续提交或原地重试。重开后以实际前缀判断终态存在与缺失。

## 3. 保留恢复原因

- [x] 3.1 在 `acceptToolOutputs` 释放调用前归纳所有位置的不确定证据。替换原配对布尔语义，同步调整 `ToolRecoveryPlan` 的唯一构造、校验、复制与直接构造计划的测试。拒绝非法状态、已配对还保留 calls、未配对缺 calls 等组合。
- [x] 3.2 核对 G02 的边界及每个配对谓词。保留工具后输入和独立反馈位置的结论，新 ready、无调用续轮与终态不继承旧结论。复查压缩、提示提交与 Stop 条件不变。
- [x] 3.3 接入 App 交接和 `ReconcileToolTurn`，复用 `hook_recovery_test.go` 对照工具不确定、仅同步检查不确定、全确定三类事实。核对首个调用不确定且末项取消、独立审批或异步运行不参与归因。
- [x] 3.4 在 `internal/app/tool_loop_e2e_test.go` 的现有恢复链路核对结果后、输出后和补偿再次中断三个前缀。比较两家 Provider 的有序输出、等价前缀的下一规范请求、fingerprint 与使用量。确认重开不重复写结果、输出或终态，不询问审批、不重跑工具或 Hook、不自动采样。

## 4. 验收与交付

- [x] 4.1 同步工具系统、总体架构、踩坑记录和治理路线图，说明不可写边界、持久化原因与宿主错误投影。联合验证两份 `session/resume` 增量，核对未改变 JSONL 或外部协议。
- [x] 4.2 在实现分支运行 `openspec validate fix-uncertain-tool-turn-closure --strict`、`make verify` 和原生 macOS `make smoke`，核对执行集合、耗时、测试规模及终端恢复。将简短验收结论和未覆盖风险写入 change，原始输出留在忽略目录。
