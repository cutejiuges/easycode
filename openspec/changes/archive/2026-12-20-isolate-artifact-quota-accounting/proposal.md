## Why

[G27](../../../../docs/roadmap/architecture-governance.md) 处理真实的跨会话保存故障。复用 [配额子进程](../../../../internal/session/artifact/quota_process_test.go) 在隔离根构造 A 创建调用目录后、写预留前中断的状态，B 申请搜索保存返回 `unavailable`，合法已释放预留对照成功；原对账逻辑可能将不同时间的大小与锁状态组合。实施时已通过[故障对照](verification.md#故障对照)复现少计，修复见[配额计量](../../../../internal/session/artifact/quota_unix.go)。

## What Changes

- 在同一根对账锁内分开取消检查、调用目录独占创建、预留发布与捕获器移交。区分空目录、未发布准备项、活跃整笔额度、静止实占和不可判定状态。
- 持锁探测在前，实际长度在后。活跃捕获的合法改名和内联丢弃不能导致漏计或误拒。容量不足、存储不可用和清理失败各按原渠道报告。
- 区分全根只读计量和本线程有权维护。缺少预留且存在暂存时拒绝新保存；持有租约且日志校验通过的本线程仍能按原规则移除已确认无引用的安全孤儿。引用对应的正文缺失不得阻断恢复或改变已提交预览。
- 用相差一字节的配额对照区分少计、正确拒绝与误拒，复用现有跨进程检查，核对清理部分成功、再次恢复及其他线程原件不变。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `session/output-artifacts` 补充跨进程预留的发布与稳定计费、可忽略的空状态及有权清理时的中断安全约束。

## Impact

- 主要涉及 [Store](../../../../internal/session/artifact/store_unix.go)、[预留定义](../../../../internal/session/artifact/reservation.go)、[清理](../../../../internal/session/artifact/cleanup_unix.go)及其现有测试，沿用 Darwin、Linux 的无覆盖发布。新增的预留临时文件只用于准备期，无新持久化记录或兼容分支。
- Runtime 的批次顺序、Exec 排空、App 的 lease 与维护报告、Session 的持久引用、Provider 和工具协议均保持原契约。同步[工具架构](../../../../docs/architecture/tool-system.md)和路线图。
- 与 [G28](../../../../docs/roadmap/architecture-governance.md#g27g34-治理计划) 无编译和交付前置。G27 独占存储语义及故障验收，给联合复核提供实际依赖和可追溯的结果。扫描性能、索引和系统性取消优化归 G29。
