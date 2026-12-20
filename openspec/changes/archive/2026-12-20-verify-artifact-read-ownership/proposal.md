## Why

[G37](../../../../docs/roadmap/architecture-governance.md#最后一轮集中治理) 复核发现，`main@36d97391` 在私有产物根放宽权限或被移走后，当前进程仍能通过长期持有的线程句柄读到预览外正文。移走根并建立同名空目录后，重启再发起同一读取却得到 `unavailable`。[故障对照](../../../../docs/roadmap/pitfall-log.md#持有目录句柄与当前产物归属)说明新增读取缺少当前归属证据。

## What Changes

- 已提交引用继续界定可请求的对象。对于新的读取，模型和宿主在同一存储入口验证从当前 Session 存储根到实际文件的私有归属，读取后交付前再次确认。无法确认时不返回新正文。
- 保留同一 FD 的长度和完整 digest 校验。区分取消、元数据或归属不可确认、原件内容损坏和范围错误。失败时存储入口返回零值窗口。补齐读取所取得句柄的独立关闭报告，沿用现有 Store 和宿主收尾。
- 复用真实文件夹具，隔离旧根失权与读完后同名换件。新读取不修复目录、不追踪旧路径、不重放工具。已交付窗口、TUI 缓存和回放使用既有内存或冻结结果。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `session/output-artifacts` — 细化 `Storage is private and verified on opened handles` 对新增读取的约束，明确持有旧句柄不足以交付正文。沿用 `tool/read-artifact` 的授权、范围和恢复契约。

## Impact

- 主要涉及 [Store.ReadWindow](../../../../internal/session/artifact/read_unix.go)、[目录项校验](../../../../internal/session/artifact/reservation_unix.go)和已有 Darwin/Linux 回归。复核 [模型入口](../../../../internal/app/artifact_boundary.go)与[宿主查询](../../../../internal/app/transcript_owner.go)共同消费该判定。
- 复用 G25 的关闭结果通路、G27/G35 的原件判据和 G36 的根身份。只调整读取路径，不改变 Provider、公开接口、持久化结构、配额、发布、维护或不支持平台的语义。不引入锁、重试或新依赖。
- G34 优先子项不经过本次新增读取路径。两项共享全仓预算及部分 App 测试准备，分别验收。优先独立交付 G37，确有缺口才按路线图使用先行交付的实测净节余。保持 `2P ≥ 3T`，不扩大脚本、fixture 或默认 race。
