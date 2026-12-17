## Context

基线 `5812471`。`a492e7e` 删除了部分静态检查，`internal/architecture` 仍有依赖方向、循环、包级变量、构造生命周期与 Provider 策略检查。当前 `architecture_test.go` 的 `loadRepositorySource` 已遍历 `internal` 和 `cmd` 的生产 Go 文件，保留注释、相对路径和包内导入图。`current_contract_test.go` 已提供 `importsByName`。

当前 `internal/session/catalog/storage.go` 的 `decodeSnapshot` 用 `json.NewDecoder` 识别数组，逐条调用 `codec.UnmarshalRecord`，因此直接分帧绕开统一入口，条目严格校验仍然存在。`Open` 同时将 `io.ErrUnexpectedEOF`、`io.EOF` 和 `json.SyntaxError` 等视为可重建内容错误。仅看这些错误的类型无法区分读取源主动报错和解析截断。本方案不推断已经发生数据损坏。

## Goals / Non-Goals

**目标**　恢复有现行契约依据的静态检查。让非法代码和合法近似写法可以同时验证。让 codec 拥有 JSON 数组语法，让 Catalog 保留条目与快照生命周期。

**范围外**　不逐行恢复已删除的测试，不引入分析框架、全程序调用图、脚本、CI job 或预算豁免。不改变快照格式、排序、私有文件检查、锁与原子发布策略，不为 G01 至 G03 新增临时白名单。动态派发与实际副作用继续由定向行为测试和评审覆盖。

## Decisions

### 1. 每条规则先界定对象和可判定的违规

新增检查共用一次 `loadRepositorySource` 结果，不改变其 `testdata`、`testsupport`、`testutil` 和 `_test.go` 排除。保留异平台文件和 build tag。使用相对路径、规则和符号或导入定位，稳定排序、去重。扫描器对每个文件单独创建 `FileSet`，不把跨文件 `token.Pos` 当行号。解析失败单独报错。复用 `provider_flow_test.go` 的内存片段方式验证具体诊断。

| 规则范围 | 拒绝的形式 | 防止误报的对照 |
|---|---|---|
| `domain`、`protocol`、`tool`、`session`、`provider` 的核心导出签名、接口与 record draft | 参数、返回值、导出字段、接口方法或 `RecordDraft` 的载荷字段（含私有字段）中出现 `any`、空接口、`map[string]any`，覆盖容器、回调、匿名结构与可解析的本包类型别名。别名遍历防环 | 仅在 `TypeParams` 的约束位置使用 `any`，如 `SamplingStrategy[E any]`。`protocol.newEventWithPayload` 是私有实现，`codec.MarshalCanonical` 是通用编解码边界。仅跳过约束节点，仍检查同一签名中的动态实参和返回值 |
| 业务 JSON 入口 | codec 外引用 `encoding/json` 的 Marshal、Unmarshal、NewDecoder、NewEncoder、Valid、Compact、Indent 等操作或 Sonic 编解码入口。按真实导入路径识别别名、函数值和受管点导入 | `json.RawMessage`、错误类型与同名本地方法。不能仅按 selector 名称拦截，也不能只检查调用表达式 |
| 规范字节 | 生产代码包括 codec 读取 `sonic.ConfigDefault`、`ConfigStd`、`ConfigFastest` 或依赖可变默认值的包级编解码函数 | `internal/codec/json.go` 中显式 `sonic.Config{...}.Froze()` 和实例方法。`global_isolation_test.go` 通过隔离子进程验证 canonical、fingerprint 和 checksum |
| 单一当前契约 | 以 Session record 及 checksum、native 与 checkpoint envelope、压缩来源和 Catalog 条目为范围，核对字段名、JSON 标签及对应常量中的 `version`、`schema_version`、`payload_version`、`format_revision`、`canary` 及固定 `prompt_revision`。拒绝核心类型、构造器或 decoder 的版本与 Legacy 后缀，检测以格式字段或 revision 在同一 kind 的多个 decoder 之间直接分派的 if/switch | 外部 headless `version`、业务内容或历史 revision、缓存 fingerprint、正常 kind 分派和 Provider opaque 内容。不可扫描任意文本或把所有 revision 比较视为版本路由 |
| Provider 当前构造入口 | `NewPreparedSampleWithDiscard`、`NewPreparedToolOutputsWithDiscard` 回流，或 `NewPreparedSample`、`NewPreparedToolOutputs` 丢失任一显式完成回调 | 按当前参数位置和 `func()` 类型核对两个独立槽位，展开合并声明，保留样本末尾的 `...tool.ReadyCall`。不因任意两个函数参数就判定满足契约 |

函数引用按导入绑定判断，考虑可见的同名局部遮蔽。对受管 JSON 包拒绝点导入，空白导入不当成可调用别名。对未解析的跨包别名、动态注册、经过多层包装的路由，不宣称静态证明。保留当前生命周期与严格 decoder 测试，禁止靠降低行为要求解决误报。

### 2. 按清单核对占位声明与接入

| 位置 | 允许范围 | 阶段 |
|---|---|---|
| `internal/domain/types.go` | `ItemID`、`CallID` 类型 | P3 |
| `internal/protocol/event.go` | `Event.ItemID`、`Event.CallID` 字段 | P3 |
| `internal/extension/mcp/mcp.go` | MCP 客户端边界 | P6 |
| `internal/subagent/control.go` | 子代理控制边界 | P7 |
| `internal/telemetry/logger.go` | 诊断日志边界 | P8 |

按文件 `Comments` 找结构化 `TODO(Pn)`，核对允许位置、对应声明、阶段和后续 OpenSpec 提供真实消费者、验证与测试时启用，否则删除的退出条件。部分注释和声明间有空行，不能仅检查 `TypeSpec.Doc`。拒绝清单外新增阶段占位或已有范围脱离约束。获批启用或删除时同步收缩清单。

从 Runtime 与 App 检查到三个占位包的导入路径，含别名、空白导入及经仓内中间包的可达路径。依赖图按生产源码并集解释，保留可定位的引入边。对预留身份只检查明确的 `domain.ItemID`、`domain.CallID` 类型引用、`protocol.Event` 字面量中的预留键及可解析为该事件的字段使用。保留 `protocol/event.go` 与 `provider/provider.go` 的空值校验，`app/transcript_projection.go` 的业务 `item.CallID` 也必须通过。没有结构化标记的新语义占位及无法解析的间接字段访问仍需人工复核。

### 3. 只把流式数组分帧交给 codec

在 `internal/codec/array.go` 附近增加一个同步入口，输入为 `context.Context`、`io.Reader` 与接收单条 `json.RawMessage` 并返回错误的函数。读取者仍归调用方，codec 不打开或关闭文件，不知道 Catalog 类型。校验顶层 `[`、每个元素、`]` 和尾随空白后的 EOF。每次向调用方交付一条，不保留整份原始数组，不泄漏 decoder。保留 `CountArrayElements` 的字节输入与超限前停止语义，不强行统一不同的停止条件。

| 已观察到的事实 | codec 的职责 | Catalog 的动作 |
|---|---|---|
| 完整数组到达正常 EOF，含最后一次返回字节并伴随 EOF | 完整消费有效字节，`[]` 合法。开始前、相邻条目间、最终成功前检查取消 | 每条经 `codec.UnmarshalRecord`、`validateEntry`、ThreadID 唯一和 `compareEntry` 严格顺序检查。仅在全体成功后安装局部 entries 和 `hasSnapshot` |
| 空文件、非数组、正常 EOF 下截断、语法错误、尾随第二个值或垃圾 | 返回可辨识的分帧错误类别，供调用者按类型或谓词判断 | 与条目非法同样视为不可用快照，保留打开时获得的锁。仅后续 `Reconcile` 从 JSONL 重建，`Open` 不写盘 |
| 接收方拒绝条目 | 停止交付，保留回调错误，不转换为语法错误 | 仅本地 `errInvalidSnapshot` 表示可重建的无效条目。禁止返回已接收的部分列表 |
| 读取源返回非 EOF 错误或观察到取消 | 保留原始错误链。底层 `io.ErrUnexpectedEOF` 也属于读取失败，不能以同名解析错误吞掉 | 失败并关闭 store、释放锁，保留清理错误，不走重建 |

实现时在读取边界记录已观察的首个非 EOF 错误，处理同一次 `Read` 返回有效字节和错误的情况。检查已观察到的读取错误和取消，优先于把尾部解作内容损坏或成功。不能只依赖 `decoder.Token` 的最终错误类型，不能为寻找尚未发生的错误强行读完整个文件。取消遵循已有同步读取边界，不启动额外 goroutine 试图打断任意阻塞 Reader。`Open` 不再靠广泛匹配 `io` 或 `json` 的错误推断无效快照。原有路径、身份、权限检查失败仍直接返回。

### 4. 让同一条规则先发现现状再证明修复

先在真实源码定位 `internal/session/catalog/storage.go` 对 `json.NewDecoder` 的引用。迁移后保留同一违规片段作负例，证明规则仍生效。保持 `writeSnapshot` 和发布路径不变。优先在 `codec/array_test.go` 注入小型可控 Reader 验证来源区分，`storage_test.go` 核对条目与失败路径，`list_integration_test.go` 的 `TestCatalogRebuildsUnusableSnapshot` 验证后续协调。不要把每种 reader 错误都升级成新进程或平台矩阵。

## Risks / Trade-offs

- [范围过宽] → 用真实正例及最小反例分别核对规则、路径与符号。若暴露额外真实违规且需扩张变更范围，先修订方案。
- [门禁成本] → 架构包普通测试经 `make verify` 执行。核对实际清单、净测试行数与耗时，保持 `2P >= 3T` 和脚本预算。
- [内容与 I/O 混淆] → 用相同残缺字节分别伴随正常 EOF 与读取错误，确认只有前者允许后续重建。验证完整末段同时报错也不能发布。

## Migration Plan

规则、统一分帧入口和 Catalog 消费方同批交付，无快照迁移。出现误报时收紧匹配并保留正反例。若需撤回，联合回退关联的规则与消费方，保留现有快照，不以跳过门禁作为交付。
