## Why

当前 `replay` 能按批次检查取消，但目录重建调用 `PlanMetadata(loaded)`，预览调用 `Plan(loaded)`，两处包装都改用 `context.Background()`。外层最终返回取消仍可能掩盖持有租约继续回放的问题。目录协调内部关闭日志失败也没有传到选择器的清理失败标志，可能被当作可重试的加载错误。

## What Changes

- **BREAKING** 统一 `ReplayPlanner` 对内的跨包入口，使完整回放和元数据回放都显式接收调用方 Context，清除无 Context 的旁路。同步调整方法值、调用点和测试。已传入调用者 Context 的创建、分支暂存及在线恢复保留该边界。
- 在批次切分、语义回放和最终投影中设置明确的协作取消检查。保留取消与超时错误链，不把已观察到的取消计为损坏或放行未完成计划。
- Catalog 在回放取消后关闭当前 journal 租约，停止协调且不发布部分快照。让租约关闭失败在错误链中可被宿主识别，沿用选择器已有的致命清理失败路径。
- 预览区分自行打开的仓库和由宿主借出的仓库。结束本次租约和临时所有权后才交付结果，不关闭共享根或修改 journal。独立验证语义回放和原生校验的取消。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `session/jsonl-store` 规定完整及元数据回放的显式取消输入、检查边界、空结果与错误分类。
- `session/catalog` 规定元数据回放期间取消时的租约释放、停止处理剩余线程、旧快照保留以及清理失败的可识别性。
- `session/preview` 将可验证的取消边界延伸至 Session 语义回放，明确独占租约、自有仓库与借用仓库的清理责任。

## Impact

基于 `1025697`。涉及 `internal/session` 的回放、工具投影、创建及分支暂存调用，`catalog/reconcile.go` 和 `internal/app` 的预览、目录加载、恢复装配与相关测试。补齐 `session_list.go` 到 `picker_discovery.go` 的错误传递，遵守 `tui/session-picker` 已有清理要求。保持物理读取、锁顺序、Catalog 发布、恢复写入和外部错误码不变。不会改变记录格式、引入定时器或后台任务。G05 单独负责回合状态与计划形状，本项可以基于 P1 独立验证。
