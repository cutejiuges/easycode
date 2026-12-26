## Context

本地 CLI 在 `48ebf560` 和 F07 工作树均复现了[提案](proposal.md)中的审批问题。现有[归并器](../../../../internal/provider/openai/reducer.go)解析完成元数据后保留两个标志，普通采样仍返回成功。探测单独核验两个标志，计划投影只看其中一个，摘要又解析一次响应。原有 Plan 测试甚至将矛盾终态当作可提交的普通正文，须同步改正。F07 仅消费原生成功与失败结论，仍独立于本修复。

## Goals / Non-Goals

- 全部 Responses 消费者共享[完成元数据判据](specs/provider/openai-responses-text/spec.md)，在提交前失败，保留可选字段和合法扩展行为。
- 仅处理 `response.completed.response` 的三个字段。不收紧普通消息项的 status、合法失败事件、其他协议或历史读取。已显示的增量按现有失败语义收口。用户输入及既有历史不回滚。

## Decisions

### D1 在共享归并器判定响应成功

[归并器](../../../../internal/provider/openai/reducer.go)在重复键、精确字段名、身份及已知项闭合校验后、接纳 usage 和成功标志前验证元数据。复用 `responseCompletedWire`、`completedStatus` 与原始 JSON 片段，保留缺失和显式 null 的差别，不二次物化错误对象。只返回固定英文协议错误。标准 `response.failed`、`response.incomplete` 和 `type=error` 的分支不变。

对照本地 Codex 的 `codex-rs/codex-api/src/sse/responses.rs` 和 `endpoint/responses_websocket.rs`，两传输共用事件归并。此处成功条件沿用 EasyCode [探测契约](../../../specs/provider/connectivity-probe/spec.md)。在 transport 拦截会重复解析，在工具层拦截则已太迟，且会漏过无工具回答。

### D2 消除分散判据，保留各自额外约束

- 普通请求只有合法成功才进入 [Prepare](../../../../internal/provider/openai/provider.go)。删除两个完成标志，成功 Finalize 时保留一次活动回合指针发布。[计划审阅](../../../../internal/provider/openai/history.go)仍复核活动指针和已提交的最终消息，恢复不能凭历史生成审阅。正常完成但格式不合格的计划仍可作为普通正文，矛盾响应不能供 Stop 投影。
- [探测](../../../../internal/provider/openai/probe.go)沿协议错误映射拒绝矛盾终态，保留消息项 status、正文、phase、失败原因和 HTTP 尾帧检查。
- [摘要](../../../../internal/provider/openai/compaction.go)用同一次归并识别 refusal 帧并保留拒绝工具项的规则。清掉摘要专用的重复完成帧解码，流错误映射到 `CompactionInvalidResponse`。拒绝矛盾终态时不产出可信用量和 checkpoint。合法终态后摘要正文校验失败的原有用量语义保持。

### D3 保持失败与连接的唯一清理路径

[共享采样](../../../../internal/provider/sample_stream.go)遇到归并错误后取消并排空，不向宿主交付暂存的调用。保留 HTTP 合法完成时的有限尾帧检查。WS 即使按事件名标记可复用，失败清理仍须退役连接、清空续写身份。已发送请求不重发，下一显式请求走完整输入。缓存与原生基线只由成功提交更新。无需宿主新增审批拦截器。

## Risks / Trade-offs

- 兼容服务可能发送空字符串、显式 null 状态或空错误对象。各自独立验证拒绝，另以缺失字段和合法 null 组合保护正常服务，禁止依赖错误正文猜测成功。
- 同时带多个非法字段会掩盖漏校验。在已有用例中分开测试，另以原始复现组合运行本地 CLI。用合法响应对照确认审批可达，保留调用与结果配对、缓存指纹和恢复请求字节检查。
- 响应冲突可能在已流出文本或草稿后才发现。核对工具侧零审批、零写入和日志无成功样本，避免只检查最后的文件内容。

## Migration Plan

仅改变后续请求的终态验证，无持久格式或依赖变更。若需回退，整体回退本修复及其规格，不修改已写入的会话。
