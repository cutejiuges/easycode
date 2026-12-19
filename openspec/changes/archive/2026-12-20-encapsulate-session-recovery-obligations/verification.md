# G24 验收记录

起点 P 98,483、T 65,600。沿用 G23 检查过的双协议工具和 Hook 切点、PreCompact、PostCompact、PromptSubmit 恢复测试。主回合结论与 G22 的长期身份分开，新增覆盖集中在独立激活、交接及取消。

在真实手动压缩后截到 `session_start_hook_started`。完整和元数据回放合法，无尾修及其他义务，预览不改原字节但遗漏 Incomplete。另复现无效候选取消后本地提示覆盖已保留修改的说明。

定向复验通过。手动压缩前缀预览保持字节且显示未完成，收尾后显示完成，第二次重开不重做。接管前取消没有修改意图及写入，接管后取消保留确定终态。已核对 PickerOpen 直接目标与 PickerResume 选择器的共同取消出口、创建公告及过期回执。

双协议恢复、预览与候选回归通过。接收前清理与接收后退役责任已分开。[G25 联测](../2026-12-20-complete-resource-close-reporting/verification.md#联合复审)已补验来源捕获器归还失败与候选关闭失败。

整树 P 98566（净变化 83），T 65663（净变化 63），2P−3T = 143。脚本与 fixture 无变化。OpenSpec 严格校验、分支和差异检查通过。make verify 通过，普通 791 项、选定 race 73 项，共 74.958 秒。原生 macOS arm64 make smoke 通过 61 项，耗时 34.527 秒，56 项报告终端恢复，另有 5 项插件场景。未运行其他原生平台及全量 race。

## 实现复审

2026-12-20 复审发现，只变更了孤儿目录的初次启动失败仍可能允许继续选择。现在按 CleanupReport.Changed 判断是否发生维护，涵盖目录已改变但同步尚未确认的情形。不会将维护结果记作 journal 提交、写入不明或资源关闭失败。

复用 TestCancelledCandidateRetainsTargetArtifactMaintenanceAndSource 真实回收目标孤儿，同时验证初次启动失败的保守判据，以及在线候选取消后保留目标变更、归还健康来源许可的行为。完整用例 0.09 秒。临时故障注入验证 G25 打开存储失败并伴随回滚关闭失败时，候选停止交接，清理错误独立可见。接收前候选关闭失败和接收后来源退役失败均未激活目标，未发起模型请求，两侧租约均可重新取得。见[联合结果](../2026-12-20-complete-resource-close-reporting/verification.md#实现复审)。
