## Why

同一条 `assistant_text_delta` 在 Provider 封装、Runtime 消费、控制项构造和宿主投影时多次严格解码。双协议本地应用用例已确认该重复，且当前回合控制项仍共享 `Event.Payload` 的可写字节，直接记住“已验证”会让旧结果掩盖后续改写。

## What Changes

- 分别追踪两家 Provider 到 TUI、流式 headless 与单次 headless 的真实链路。固定文本和分包，区分外部 wire 解析、内部载荷编解码、信封验证和外部 JSONL 编码。
- 复用标准构造器已有的合法强类型正文和与其精确绑定的编码，避免在构造时回读自身 JSON。独立构造或更改后的原始字节继续经过现有严格解码。隔离语义事件和控制项接纳及读取时的可写字节。
- 保留各层承担的 kind、身份、请求关联、时序、取消、排空和提交校验。不得合并增量、增加队列、绕过推理展示策略或改变 headless 输出。
- 把载荷解析次数、控制交接复制、真实宿主分配和排队内存分别核算。若优化不值得保留，撤回加速方案，仍须独立处理并记录已确认的控制项别名问题。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `runtime/chat-turn` — 规定同一文本增量在进程内传递时的解码复用条件、值隔离及各层独立校验义务。

## Impact

- 主要涉及 [Event](../../../../internal/protocol/event.go)、[文本载荷](../../../../internal/protocol/payload.go) 和[控制项](../../../../internal/protocol/control.go)。沿 [Provider](../../../../internal/provider/provider.go)、[Runtime](../../../../internal/runtime/sample_stream.go)、TUI 和 headless 验证所有权及输出，保留现有公开构造器和解码入口。
- 不新增运行时依赖、事件种类、内部版本、跨事件缓存或协议转换层。Provider wire、推理与工具事件、Session 持久化、外部 JSONL v1 和交互行为不变。
- 对应[第六阶段 G17](../../../../docs/roadmap/architecture-governance.md#第六阶段历史与事件成本)。沿用已归档 G04、G06、G14 的门禁、回合所有权和单订阅。独立于 G12，固定历史实现与提交边界，不调整原生窗口和规划。
