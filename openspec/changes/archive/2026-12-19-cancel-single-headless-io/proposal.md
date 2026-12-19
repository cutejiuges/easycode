## Why

[第八阶段 R01](../../../../docs/roadmap/architecture-governance.md#第八阶段复审结论) 已复现单次命令等待 stdin、交付 JSON 增量或成功文本时，SIGTERM 无法解除管道阻塞，输出路径还会持续占用会话租约。另据源码，单次 JSON 成功终态交付后若 App 清理失败，CLI 仍可能把错误当成待发送的机器帧。

## What Changes

- 在 macOS 和 Linux 上使单次 `--print`、`--json` 解析模式后的标准管道读写响应根取消。范围包括追加 stdin、首帧、增量、终态、启动失败、待报告错误和相关诊断。保留正常背压，慢消费者没有新增超时。
- 未完成输入不得进入应用。已接纳的回合按原提交规则收口。取消后仍能即时交付时保持原顺序，写不下时停止追加并等原运行器和资源持有者清理。保留真实业务终态。
- 收紧单次命令的结束语义。成功终态已经交付后，独立清理失败以退出码 `1` 和可用的独立 stderr 报告，不再在成功后追加 `error`。已交付失败或已损坏的流也不重报。该规则与单次命令的输出介质无关。
- 以真实管道、受控本地服务及故障注入分别证明受阻、取消、主动释放和再次恢复。覆盖完整可写、部分进度、下游断开及两路输出合并。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `headless/text-output` 明确单次管道取消、成功与失败终态的交付边界、已接收前缀和清理失败的诊断出口。JSONL v1 的事件和字段不变。

## Impact

- [CLI](../../../../cmd/easycode/main.go) 负责单次管道适配、退出码和最终报告。[App](../../../../internal/app/chat_headless.go) 将单次交付结果与清理结果合并，通过[现有报告分类](../../../../internal/app/outcome.go)补充仅需诊断的状态。[Headless](../../../../internal/headless/runner.go) 保持唯一串行交付者。沿用 G11 的升级与等待规则，不改变 Runtime 接纳、Session、Provider、stream-json、TUI 或其他平台的管道能力。无新增依赖。
- [G21](../2026-12-19-reduce-redundant-test-cost/proposal.md) 仅处理 Provider 测试准备。G20 自行承担真实管道与报告回归的成本，只有实际交付并验证的节省可用于后续变更。
