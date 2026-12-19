## Context

基线 `f8e66ef8`。见[提案](proposal.md)、[连接要求](specs/provider/openai-websocket/spec.md)和[输出要求](specs/session/output-artifacts/spec.md)。复审定位了两类关闭错误无人接收的路径，无证据表明每次调用都泄漏资源。

| 现有路径 | 已有保证 | 缺口 |
|---|---|---|
| [WSConnection](../../../../internal/provider/transport/websocket.go) | 先登记再 dial，socketOnce 关闭物理连接，finishOnce 摘除并通知，WSClient.Close 等待活动快照 | 已退役对象从 entries 消失。客户端按快照聚合，无法观察早于该快照的关闭错误 |
| [普通与摘要请求](../../../../internal/provider/openai/websocket.go) | 普通连接可延续，摘要独立，连接失效会清除响应 ID | 重置、摘要清理、构造或启动错误都可能忽略返回值。失败还可发生在没有任何连接返回给调用方的阶段 |
| [搜索批次](../../../../internal/runtime/readonly_batch.go)与[进程](../../../../internal/tool/builtin/process_execution.go) | Read worker 和进程 reader 退出后才释放，保存失败不阻塞排空 | 两处 defer 忽略 Close。现有 [finishStream](../../../../internal/session/artifact/capture_unix.go) 在发布后才由外层关闭需要保存的数据文件，已来不及决定是否给出引用 |
| [Store.start](../../../../internal/session/artifact/store_unix.go) | 达到配额或接纳前取消不新建调用目录。预留锁保护活跃对象 | 中途失败直接关闭目录、预留、部分流，错误没有最终接收者。尚未交给调用方时也需要清理 |

## Goals / Non-Goals

让直接管理资源的实例保存可观察的最终结果。让保存失败在返回引用前生效。维持 G09 的请求边界、G11 的清理顺序、G20 的单次终态与诊断。排除通用 Close 管理器、持久化清理队列、重试系统、全仓文件句柄改造、额外后台任务和新的错误协议。

## Decisions

### D1　退役结果由 WSClient 收取一次

1. 继续使用登记在先的 Open，closed 后拒绝登记。在 opening、活动交换、空闲复用、空闲关闭四种状态中，只有原来的 dial 或 exchange 持有者，或确认没有活动者的 stop 可以完成退役。取消后才到达的实际连接也必须先物理关闭再退役。
2. 物理关闭使用既有 socketOnce。把真实失败立即投影为固定的安全信号。单个客户端只需一个单调失败位和完成时的稳定结果，不能保留地址、帧、底层错误链或已退役连接。无连接的握手失败不虚构清理失败。保留 closeSocket 在读取 raw 为空时直接退出、不消耗 socketOnce 的行为。显式重置与被动断开通过同一完成点。
3. finishOnce 确认原请求已经退出、需要的关闭均已完成，先在 client 的登记锁下归并失败，再于锁外通知 conn.done，随后在同一登记锁保护下摘除。此间若 Close 取得仍在表内的连接，等待已关闭信号即可，不能再归并一次。若已摘除，则结果和完成信号已就绪。完成信号之后只允许表项清理。禁止先删表再公布结果，禁止嵌套持有连接锁和客户端锁。
4. WSClient.Close 首个调用者封闭登记并取快照，释放锁后先取消所有条目，再统一等待。完成后只从已归并的实例结果发布最终错误，再通知 client.done。并发和重复关闭者读取同一结果。删除现有遍历每个快照错误再 Join 的路径。锁内不执行拨号、取消回调、物理关闭和阻塞等待。
5. 保留 `WSConnection.Close() error`、WSClient.Close 和 [Provider.Close](../../../../internal/provider/openai/provider.go)。单连接返回自己的安全错误，实例最终报告该实例全部已登记连接的汇总。无需新增 Retire、失败列表、回调总线或再向对话层转存错误。关闭旧连接时不能因结果已被上层观察而清除累计状态，后续健康连接不能继承单连接错误。

**先区分已正常关闭和真实失败。** [锁定依赖](../../../../go.mod) 中 coder/websocket v1.8.14 的 read.go 收到对端 Close 帧时可能已经进入 closing。close.go 的 CloseNow 在此前已经进入关闭且等待完成时会返回带包装的 net.ErrClosed。现有 closeSocket 将任何非空错误转成通用失败，直接扩大到客户端会让正常退役污染下一次切换。仅在该底层调用返回处、转安全错误之前，识别单纯的已关闭结果。不能按错误文本忽略，不得把等待失败、独立清理错误或包含其他原因的组合错误一起吞掉。无论如何仍要清掉失效续写资格，流本身缺少合法终态时继续按原规则失败。此处只能报告底层接口实际返回的错误。

### D2　继续请求和资源清理各有结论

- Conversation 清除普通 socket 与 wsResponseID 时必须解除旧资格。覆盖 [PreparedSample 的清理和丢弃](../../../../internal/provider/openai/provider.go)、[摘要](../../../../internal/provider/openai/compaction.go)、显式 ResetContinuation 以及 [Runtime 外层取消](../../../../internal/runtime/runtime.go)。忙碌时的操作所有权拒绝仍是原错误，不强行接管其他请求。
- 创建请求体或启动 Stream 前失败由发起者退役未移交连接。摘要成功启动后只移交给该次清理闭包，普通请求保留原复用规则。退役不覆盖原请求或取消错误，无须给无返回值的采样清理闭包增加传错链。下一次显式请求仍遵守 full 与 incremental 的既有条件。
- 仅原有握手及明确连接不可用的情形可在发送生成请求前降级。关闭失败不产生 fallback、第二次 create、额外采样或新的缓存失效原因。摘要永远不成为普通续写基线。Provider 的 WebSocket 与 HTTP 关闭都执行，最终返回安全汇总。

归并点必须覆盖从未交给 Conversation 的连接。仅修改 closeWebsocket 或给 ResetContinuation 新增传错通道都无法覆盖 dial 成功后取消和 exchange 自行退役。处理普通或摘要早期错误时先明确闭包是否已移交，关闭动作不能依赖后续收到终态。关闭错误不应使 ResetContinuation 的忙碌判据改变。

### D3　把数据文件关闭放在发布决定之前

[命令双流](../../../../internal/session/artifact/capture_unix.go)与[搜索单流](../../../../internal/session/artifact/text_capture_unix.go)共用现有 finishStream。保留各流独立写入者、观察字节、实际保存前缀、UTF-8 截断和所需额度。先等待原持有者退出，再用最终预算、EOF 与可保存前缀决定是否发布。每个文件在取走句柄时即清空归属，即使底层 Close 失败也不再次关闭该描述符。

| 边界 | 结果归属 | 后续 |
|---|---|---|
| 确定不需要保存或空流正常结束 | 沿用 `not_needed`。临时文件关闭失败由 Store 最终报告 | 保留原有临时文件清理，不能因此授予引用 |
| 无有效前缀、无法保存或数据 Sync 失败 | 原有 `storage_unavailable` 或 `sync_failed`。其余必要关闭失败另计入 Store | 已有失败不能被后续清理覆盖。仍结算另一条流 |
| 存在有效前缀且 Sync 成功 | 先关闭数据文件。失败时仅该流按 `ArtifactUnavailable` 与 `storage_unavailable` 结算一次，不再按相同原因重复上报宿主 | 不发布、不构造描述符。保留实际命令退出、排空、搜索统计、预览和执行不确定性。不能经已失败的句柄再走一次归还上报 |
| 数据关闭成功 | 通过原有目录描述符和不覆盖发布，再执行目录 Sync。两者失败维持 `publish_failed` 或 `sync_failed` | 仅全部成功后据已保存字节、摘要及 EOF 决定 complete 或 partial，沿用合法的部分保存原因。禁止将已丢失的前缀标记完整 |
| 发布后目录、预留或无须发布的资源归还失败 | Store 的独立清理结果 | 不撤回持久化事实，不重写工具输出，不重新发布或删除存在提交可能的对象。由既有维护逻辑按可验证的引用清理 |

**先前写入失败的两种情形要分别处理。** 有可靠非空前缀时 write_failed 或 stream_limit 只是 partial 的候选原因，不能跳过 Sync、Close 和发布。数据关闭失败时改为 unavailable，不保留 partial 描述符。若 Sync 已经失败或者本来就不需要保存，保存决定已结束，剩余句柄的关闭错误才属于宿主。处理双流时即使第一条故障也要处理第二条。搜索无效材料未调用 Finish 时直接清理，不发布内容。不得把保存降级传给 process 的 reader，避免让 G23 将普通命令误判为 `process_cleanup_uncertain`。

沿用 [Darwin](../../../../internal/session/artifact/publish_darwin.go) 和 [Linux](../../../../internal/session/artifact/publish_linux.go) 的目录相对排他发布。保留实际打开对象的类型、权限、来源和回读完整性校验。发布仅产生候选描述符，结果提交并通过当前线程引用授权后才允许读取。G22 的跨分支调用身份不扩展该授权。

### D4　捕获归还责任与最终宿主

- 保留 [两个捕获接口](../../../../internal/tool/artifact_execution.go) 的 `Close() error` 与 [App 适配](../../../../internal/app/artifact_boundary.go)。Close 同步消耗资源，返回本捕获器的安全清理结果。成功移交的具体捕获器从 Store.start 获得所属 Store 的实例级失败记录位置，[TextCapture](../../../../internal/session/artifact/text_capture_unix.go) 委托同一 storage。清理错误在 Close 返回前已经由持有者接收，重复关闭读取稳定结果，不重复累计。保留 Finish 作为唯一保存决定点。无返回值的 Release 会丢掉单次关闭结果，还要改动所有替身。保留原接口，不增加通用 reporter 接口、反向包依赖或测试专用导出方法。
- 必须在这个接口的文档明确生产实现的归还保证。Exec 和搜索只负责在所有退出路径调用一次 Close，不把返回值并入执行结果或调度错误。不能用删除返回值、改名或忽略直接返回值充当治理。验收必须证明即使业务调用方不转发错误，最终 App 持有的同一 Store 仍报告失败。核对 [不支持平台](../../../../internal/session/artifact/store_unsupported.go) 的失败行为和现有替身，不给无实现的平台新增占位捕获器。
- 取得调用资源之前的 accounting guard 及之后的部分创建由创建方处理。锁获取途中失败由 lockAccounting 在退回错误前结算已经取得的句柄，成功交回的 guard 由 start 负责。包括目录已开但预留失败、预留锁定或同步失败、第二条流打开失败。所有已取得对象仍要释放，归还次序保持数据流、目录、预留最后。首个失败不短路后续动作。未成功移交不能要求上层关闭。保留原始配额和接纳错误分类。
- 核对 [主规格](../../../specs/session/output-artifacts/spec.md#requirement-quotas-are-enforced-across-processes) 目前要求把 capture 所有权交给 worker，与 [实际调度](../../../../internal/runtime/readonly_batch.go) 和 [工具设计](../../../../docs/architecture/tool-system.md) 不一致。本项在增量中完整修订原配额条款，保留配额和所有原场景。Exec 在拿到非空捕获器后立即登记唯一延迟归还，覆盖进程构造失败、启动失败、取消、超时和正常排空。搜索在 started 已持久化且启动投影未失败时由只读批次提交者按调用顺序预留。已准入但启动投影失败的位置沿用 G23 的取消派发，不为它补开捕获器。worker 只借用写入，原提交者等待并按序结算再逐一归还。未到 Finish 的提前退出不伪造保存结果。与 [G23](../2026-12-20-centralize-runtime-failure-decisions/design.md) 共用已有退出动作，清理失败不能赋予或撤销工具记账许可。
- Store 可由不同捕获任务报告，使用实例私有、并发安全的单向失败位，不保留原始错误、路径或逐调用列表。保留 Store.Close 仅在所有使用者退出后调用的前提，关闭 thread 和 root 即使之一失败也继续，合并成固定安全结果并保存供重复调用。不能让 Store.Close 主动抢关运行中的捕获器或在锁内等待。
- 本项覆盖实际登记连接、捕获申请持有的资源、捕获数据及其所属 Store 的最终关闭。既有只读遍历、读取窗口和恢复期孤儿维护属于不同操作，不能把其结果写进本次工具保存状态或把 CleanupReport 当成关闭错误。

### D5　分开装配、正式运行和交接的关闭出口

| 出口 | 责任与判定 |
|---|---|
| [装配失败](../../../../internal/app/chat_assembly.go) | 只在资源移交前使用 resourceCleanup，已注册资源反向清理。[withCleanup](../../../../internal/app/chat_cleanup.go) 保留原错误和清理证据。G24 的 recoveryAttempt.cleanup 独立于已确认写入与维护报告 |
| [正式运行](../../../../internal/app/chat_shutdown.go) | cleanup.release 后由 claimShutdown 选出唯一所有者。finish 先停止接纳并等待命令、输入、投影等用户退出，再关闭 Store、Provider、writer 与对应根。若超时升级已调用 closeProvider，必须保留 earlier，不能二次关闭或丢失第一次失败。closeDone 之后所有等待者收到相同结果 |
| [单次与流式宿主](../../../../internal/app/chat_headless.go) | 已成功交付的单次文本或 JSON，清理失败按 G20 退出 1，只有可用的独立诊断流允许报告。业务已经失败时保持原 Failure 与 ReportComplete、ReportPending 或 ReportOutputUnavailable，清理失败保留在真实 shutdown 结果，禁止多发终态。正常排空的 stream-json 保持既有报告协议 |
| [交接](../../../../internal/app/picker_owner.go) | 接收前未激活目标不产生在线采样或捕获，使用实际候选资源关闭故障验证回源条件。接收后已激活的来源可能有先前的退役失败，activate 必须等待源关闭，失败时不挂载目标，双方最终退出。已发布分支的提示仍按真实 publication 处理 |

上述路径可复用现有报告机制。App 层不得向日志、会话、模型或用户输出传递底层路径、原始帧和错误链。不能从等待超时推断数据发布失败，不能因为发生资源错误而更改 G23 的已安装工具结论。

### D6　最小故障注入

复用 [连接测试](../../../../internal/provider/transport/websocket_test.go)的真实建连及阻塞场景，优先沿用 blockedUpgrade 和 upgradeRoundTrip 的现有实例替身，在底层 Close 解除原阻塞后返回指定故障并计次，无需生产测试开关。另以对端已发送 Close 帧作为健康对照。分别让退役早于、重叠于客户端关闭，控制原 owner 放行。检查错误可见、重复等待一致、敏感哨兵不外泄、健康客户端隔离。复用 [OpenAI](../../../../internal/provider/openai/websocket_test.go) 与 [Runtime](../../../../internal/runtime/cache_websocket_test.go) 的摘要、取消、请求计数和重置对照。

复用 [captureFile](../../../../internal/session/artifact/store_unix_test.go) 与[发布失败](../../../../internal/session/artifact/text_capture_unix_test.go)验证单流失败、另一流可读及搜索前缀。用实例内可控的释放点证明部分初始化、未完成归还和发布后失败只有一次最终结果，并检查剩余资源仍释放。沿用[搜索等待](../../../../internal/runtime/search_owner_test.go)、[真实 lease](../../../../internal/app/artifact_shutdown_darwin_test.go)及[终态诊断](../../../../cmd/easycode/main_test.go)。不要凭真实文件系统偶发失败或 sleep 判定。

## Risks / Trade-offs

- [错误重复或丢失] 用一个专属持有者接收每个失败 → 以实际返回位置验证，不能把全部 Close 错误 Join 到业务返回值。
- [清理过晚] 资源性失败在宿主退出才报告 → 每次归还同步完成并记录，终态保持稳定，宿主关闭一定能观察。数据可靠性在 Finish 当场决定。
- [并发] 重置和关闭可能撞在同一连接 → 保留原有单次物理关闭和完成信号，不为等待新建 goroutine。额外检查客户端活跃快照为空的情况。

## Migration Plan

承接 G20 和 G11，先验收连接退役，再验收捕获发布与归还，最后联测宿主。若需改只读批次出口，先对齐 G23 的派发与等待位置。无需为接口改名改动同一文件。G24 和本项均可独立验证已有宿主行为，最后完成的一项补一次实际来源关闭失败联测。两条内部路径可独立回退，发布判据与其归还规则必须成组撤回。无文件格式迁移，不清空存储，不为回滚改写已提交结果。
