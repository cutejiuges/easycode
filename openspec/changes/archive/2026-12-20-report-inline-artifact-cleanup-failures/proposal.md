## Why

[G35](../../../../docs/roadmap/architecture-governance.md#g35g36-治理计划) 是恢复功能开发前建议完成的 P2 高优先级修复。[主线 CLI 对照](../../../../docs/roadmap/pitfall-log.md#内联暂存清理失败)已证明搜索可以正确内联，但暂存删除失败被丢弃，当次错误地退出 0，后续恢复才暴露故障。

## What Changes

- 对 Exec 的 stdout、stderr 和 Glob/Grep 的 search_result，区分无需保存与暂存清理是否完成。只在已取得捕获器、生产者退出且本流确认结束后，按既有保存决策丢弃原件。删除之前用未关闭的句柄核对存储根、线程、调用、锁定的预留和暂存。无法核实或删除时保留安全失败，其他流及剩余资源照常结算。
- 保持已确定的 `not_needed`、工具执行结果、预览、额度与原生配对。未取得捕获器时沿用原有失败分类。另一流独立核对调用归属、原始对象与发布结果。仅清理失败不影响可确认的保存，归属失效时不得产生候选描述符。读取仍须结果持久化并按线程授权。未清除的暂存无读取授权，预留释放后按可验证实占计量，仅由后续持有本线程租约且已验证日志的维护方处置。
- 验收首次命令和跨进程恢复。按[既有单次输出契约](../../../specs/headless/text-output/spec.md#requirement-exit-status-and-public-errors-are-stable)，成功结果交付后清理失败应退出 1，保留已交付内容，诊断仅用可用的独立 stderr。清理失败只随所属 Store 归还，沿用交互切换及流式宿主各自的退出规则。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `session/output-artifacts` 明确内联与空流丢弃失败的独立结算，补齐小输出场景的故障分支，保持其他流的保存与读取授权约束。

## Impact

- 主要影响 [Capture](../../../../internal/session/artifact/capture_unix.go)、[搜索捕获](../../../../internal/session/artifact/text_capture_unix.go)共用的流结算及现有测试。沿用 G25 宿主关闭结果、G27 对账与有权维护、G20 单次命令终态，验证 Runtime 与 App 的实际交接。
- 不新增对外协议、依赖、日志字段、兼容 reader、恢复队列或自动重试。无需变更 Headless、Provider 或 Session 记录格式。G35 使用已经交接的 Store，复用现有目录归属检查，不负责打开或重建共享根，不要求先部署 G36。G29 另管扫描成本。
