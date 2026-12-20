## Why

[PR #75 的 Ubuntu 验证](https://github.com/cutejiuges/easycode/actions/runs/50605520316/job/156149847084)通过，同树[主线作业](https://github.com/cutejiuges/easycode/actions/runs/50605887247/job/156150984178)却在等待压缩终态时耗尽测试共享的 10 秒期限，未进入 race。[现有失败证据](../../../../docs/roadmap/pitfall-log.md#压缩回退用例的共享超时)只证明至少一次压缩获接纳后，等待者选中了超时分支。相邻分片同时变慢，无法确定当次操作序号、是否到达握手或具体阻塞点。直接加时会掩盖停滞和退化。

## What Changes

- 只处理 [G34 优先子项](../../../../docs/roadmap/architecture-governance.md#最后一轮集中治理)。准备和两次操作分别限时，保留原整段 10 秒作为对照。分离会话生命期、超时停止投递和最终清理，首因与清理结果分别可见。
- 在现有 App 集成用例中证明首轮拒绝不追加请求、再次允许后仅一次 426 握手和一次完整 HTTP/SSE 摘要。逐次核对请求顺序、内容、Hook、终态和空闲。用可控交接及真实停滞的反例检验时限，不增加常驻慢测。
- 复用压缩用例附近已有的成功准备与错误检查，抵消必要的诊断开销。保留全量普通、选定 race 和原生烟测。区分定向诊断、PR 检查和实际主线的通过证据。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `engineering/test-execution` — 补充手动压缩握手回退集成验证的分阶段时限、失败证据和业务断言保护。

## Impact

- 范围为 [App 压缩集成用例](../../../../internal/app/compaction_e2e_test.go)、少量同类测试准备和[测试说明](../../../../docs/testing.md)。不扩大到 G34 全仓精简或通用测试框架，不改变生产期限、协议、Hook、Session、测试调度器、默认清单、CI 工作流或远端保护。
- 沿用 G21 的测试契约，G28 负责实际交付检查。G37 独立修复产物回读。两项共享全仓预算，G37 还复用部分 App 测试辅助函数。本项不变更公共等待语义，不预支 G37 行数。若证据指向生产故障，保留失败证据、停止扩大本项，先按 OpenSpec 确认修复范围。
