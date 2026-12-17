## Why

精简测试后，现行规格要求的部分架构约束缺少可执行检查，Catalog 已在业务包直接使用 `json.NewDecoder` 拆分数组。条目仍经严格解码，未发现已有损坏条目因此通过校验。另一个风险在 `Catalog.Open`，它仅凭解码错误类型认定内容损坏，无法区分解析器报告的截断与读取源自身返回的同名错误。

## What Changes

- 在现有架构测试和 `make verify` 中恢复可定位的静态检查。限定可判定的导出签名、JSON 与 canonical 入口、当前契约、旧构造入口、结构化占位声明及其接入点。明确需要行为测试或人工复核的部分。
- 将快照数组的流式分帧与语法错误识别归入 codec。Catalog 继续拥有条目校验、快照安装、重建及资源清理。保留取消和真实 I/O 错误，拒绝把它们按损坏重建。
- 用少量成对的合法及违规源码样例保护检查自身，保留现有生命周期及依赖测试。不引入独立 CI 任务、默认全量 race 或预算豁免。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `architecture/single-current-contract` 明确需要自动拒绝的具体边界、合法例外、占位退出约束和流式 JSON 的所有权。

## Impact

涉及 `internal/architecture`、`internal/codec` 和 `internal/session/catalog`。新增内部流式入口与唯一真实消费者同批交付。保持 `session/catalog` 的快照字节、锁、取消、私有文件和原子发布契约。与三项运行时修复独立，可并行评审和交付。
