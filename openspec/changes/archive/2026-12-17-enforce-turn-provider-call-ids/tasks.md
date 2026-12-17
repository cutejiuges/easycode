## 1. 固化跨采样故障

- [x] 1.1 扩展 `internal/app/tool_loop_e2e_test.go` 中的双 Provider 本地服务与 journal 检查，让同一 turn 的两次采样分别更换 OpenAI 响应及 item ID、Anthropic 消息 ID，只复用各自的 `call_id` 或 `tool_use.id`。修复前确认第二次执行和随后恢复损坏，换用不同 ID 的对照可恢复。
- [x] 1.2 让一例失败采样在冲突项之前包含新 ID，验证整个失败组没有 ready、审批、执行、输出及 sample usage，保留首组成功事实。仅使用受控的只读工具。

## 2. 统一回合身份判定

- [x] 2.1 在 `internal/tool` 提供最小的回合内 Provider ID 登记与计数规则，替代在线独立总数和回放原集合。以现有上限及异步交付用例核对恰好 64 次与超限的区别，验证不同大小写的合法 ID 不被合并。
- [x] 2.2 接入 `runTurn` 和 `commitCallSample`，在总量与模式门禁之后、本地 ID 生成与草稿之前检查整组。失败立即退出本轮。验证失败样本只 discard 一次，返回 `stream_protocol_error`、唯一失败终态、无下一次采样，本地 InvocationID 和 Plan Mode 的独立检查仍生效。
- [x] 2.3 在 `acceptSampleBatch`、`async_context.go` 和续轮限额判定中使用同一身份规则和数量。通过既有回放用例证明非法持久化前缀仍报损坏，元数据回放同样拒绝且不改写原日志。

## 3. 验证恢复与缓存边界

- [x] 3.1 用双 Provider 现有服务验证失败后重开可用，新 turn 可使用相同 Provider 调用 ID，前一组结果不重复，局部新 ID 不被误当成旧调用。用既有 writer 故障注入确认失败终态 Sync 不确定时既不重复写入也不进入 G03 的特许收尾。
- [x] 3.2 复用 `internal/app/cache_e2e_test.go` 的规范请求对照，核对相同前缀下原生顺序、下一请求 bytes、fingerprint 和 usage，失败候选没有成功缓存观测。复用 OpenAI 失败续写用例核实不自动重发，下一次显式输入不引用失败响应。

## 4. 验收与交付

- [x] 4.1 在 `docs/architecture/tool-system.md` 说明两类身份作用域，在踩坑记录和治理路线图记录故障与实际修复状态，核对术语与代码路径。
- [x] 4.2 在实现分支运行 `openspec validate enforce-turn-provider-call-ids --strict`、`make verify` 和原生 macOS `make smoke`，核对执行集合、耗时、测试规模及终端恢复。将简短验收结论和未覆盖风险写入 change，原始输出留在忽略目录。
