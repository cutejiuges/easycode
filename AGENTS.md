# EasyCode Agent 工程约束

本文件适用于整个仓库，只保留每次开发都必须加载的硬约束。详细设计按需阅读：

- 总体架构：`docs/architecture/overall-architecture.md`
- 阶段计划：`docs/roadmap/product-roadmap.md`
- 踩坑记录：`docs/roadmap/pitfall-log.md`
- 架构决策：`docs/architecture/adr/`

## 1. 项目基线

- EasyCode 是 Go 1.24+ 实现的本地 coding agent，产品体验主要对齐 Claude Code，同时保留 OpenAI/Codex 原生能力。
- 用户通过 `base_url`、`api_key` 和模型配置连接服务；不实现登录、OAuth、设备码或订阅鉴权。
- 首版支持 Anthropic Messages 和 OpenAI Responses，优先实现 Responses；首版不隐式兼容 Chat Completions。
- HTTP/SSE 使用 `resty.dev/v3`，JSON 使用 Sonic，TUI 使用 Bubble Tea。
- `../claude-code-sourcemap` 与 `../codex` 仅供只读参考，不得修改、构建依赖或大段照搬。产品行为冲突时优先对齐 Claude Code；内核边界优先选择可测试、可维护且能支持双 Provider 的方案。

## 2. OpenSpec 变更流程

需求、契约和实现变更统一使用：

```text
explore -> propose -> review/confirm -> apply -> verify -> archive
```

- Explore：检查现有 changes/specs、配置、源码和文档，只读澄清问题；写 artifact 前确认范围。
- Propose：使用 `$openspec-propose <change>` 通过 CLI 创建 proposal/spec/design/tasks，禁止手工创建 change 目录；本阶段不实现代码。
- Apply：必须由后续明确请求触发 `$openspec-apply-change <change>`；读取全部 artifacts，按 tasks 实现并更新完成状态。
- 发现设计不成立或范围扩大时暂停实现，先更新 OpenSpec artifacts，不得静默降级、延期或扩张范围。
- 验收完成后同步需要沉淀的 specs，再归档 change。

以下契约变更必须先走 OpenSpec：Provider wire/capability/native item、HistoryProjector、RuntimeCommand/Event、Tool schema/result、Session/JSONL/Catalog 快照结构、缓存 fingerprint/usage 口径、权限与 sandbox、hooks/plugins/skills/MCP manifest、Subagent thread/completion envelope、跨包公共接口或依赖方向。

纯错别字、注释、测试数据或不改变行为的内部重命名可以不创建 change，但仍须通过质量门。ADR 只保存长期架构决策的理由，不替代 OpenSpec 的需求与任务管理。

## 3. 架构硬约束

- 禁止上帝类型、上帝包、循环依赖、全局可变状态、跨层捷径和无意义抽象。
- 生产代码的包级 `var` 只允许不可导出的 sentinel error 和编译期接口断言；registry、配置、codec、map、slice 与缓存必须由实例持有，或使用常量、switch、值拷贝实现。
- 禁止用 `core/common/utils/manager` 承载无明确边界的杂项。
- `domain/protocol` 不依赖 HTTP、数据库、文件系统、终端、具体 Provider 或 TUI；副作用集中在 transport/store/executor/terminal 边界。
- 依赖方向保持 `domain/protocol <- provider|tool|context|session|extension|subagent <- runtime <- app/tui/cmd`，下层不得反向依赖。
- 核心协议使用强类型；未知扩展只允许受控的 `json.RawMessage`/opaque envelope，禁止无约束传播 `map[string]any`。
- 核心协议的导出构造器、接口和 record draft 禁止接受或返回 `any`；每个当前 kind 必须具有 typed constructor、strict decoder 和 validator。
- 产品稳定发布前，进程内协议、Tool 和 Session 只允许一个当前契约；旧开发 shape 直接失败关闭，禁止 V1/V2/Legacy 类型、双 reader、optional record 或无退出条件的兼容分支。未经用户明确要求，禁止自行引入多版本兼容、历史 reader、迁移器、兼容窗口或为未来兼容预留内部格式版本门禁；即使未来发布也不得推定获得兼容设计授权。用户明确要求后，仍须先经 OpenSpec 批准具体范围和退出条件。
- 构造、getter、序列化和 UI render 中不得执行网络、磁盘、进程或数据库操作。
- 所有 `New*` 必须是纯内存构造，不得打开、创建、修复外部资源或启动隐藏 goroutine；对应行为使用 `Open`、`Load`、`Create`、`Start`、`Run` 等显式生命周期动词。
- 接口保持小而稳定，优先组合与依赖倒置；只有语义和生命周期一致的逻辑才能共享。
- Go 的 Template Method 只能使用“骨架持有策略接口”，禁止用 struct embed + 方法 shadow 模拟动态分派。
- 未实现能力不得提前暴露可执行 schema、event kind、空 facade 或占位策略；新增能力必须在同一 change 中具备真实消费者、验证和测试。
- 不得保留无用代码、注释掉的实现、失效 feature flag、永久兼容分支或无删除条件的临时代码。
- 实现保持克制，只为明确的业务契约、真实输入边界和已知故障处理错误；禁止为假想场景堆叠防御分支、重复校验、兜底兼容或无消费者的抽象。已有上游不变量在其所属边界验证，不逐层重复防御。

以下是经 OpenSpec `harden-architecture-contract-compliance` 批准的唯一临时占位 allowlist；文件必须保留带 Roadmap 阶段和退出条件的结构化 TODO，不得接入 Runtime/app。新增或扩大例外必须先更新 OpenSpec：

- `internal/protocol/event.go` 中未来的 `ItemID`/`CallID` 字段
- `internal/domain/types.go` 中未来的 `ItemID`/`CallID`
- `internal/extension/mcp/mcp.go`
- `internal/subagent/control.go`
- `internal/telemetry/logger.go`

## 4. Provider 与缓存

- Provider-native history 是请求续写、resume 和 Session 恢复的事实依据；不得先压成统一扁平 Message 再反向构造请求。
- Anthropic thinking/signature/redacted thinking 与 OpenAI reasoning/encrypted content/message phase 必须无损保存。
- Provider Kernel 由 RequestCompiler、StreamReducer、NativeHistory、ToolWireCodec、ReasoningPolicy、CachePlanner、CompactionCodec、UsageParser、HistoryProjector 等小策略组合。
- Capabilities 是已完成能力声明；只有对应 request 编译、stream 归并、native persistence/restore 和 golden 全部存在时才能置为 true。尚未实现的能力不得用空策略占位。
- HistoryProjector 只生成单向、只读、允许有损的 SemanticHistoryView，供 token 估算、历史渲染、Hook 和 Subagent 使用；禁止反向构造 Provider 请求。
- RuntimeEvent 只用于 UI、日志和宿主投影，不能替代 native history。
- 跨 Provider 继续会话必须创建 compacted fork，禁止伪造或转换 opaque reasoning 数据。
- UsageParser 归一化为 `input_uncached/cache_read/cache_write`，并区分 known、unknown、not-applicable；指标不得直接混用两家原始字段。
- 稳定 prompt 内容、Tool Schema 和扩展目录必须显式排序、确定性序列化并产生可回归 fingerprint；时间戳、随机 ID、git/env/cwd 等动态状态不得污染稳定前缀。
- canonical JSON、cache fingerprint 与 checksum 使用的 codec 不得通过可变全局替换。
- Anthropic cache marker/TTL 与 OpenAI prompt cache key/incremental request 分开实现；缓存失效必须能定位到 source revision、segment 和原因。
- 修改 Provider、上下文、工具描述、skills/plugins/MCP 或缓存逻辑时，必须补充 golden/cache regression test。
- 修改 Provider/native/Session 提交或恢复边界时，必须验证 uninterrupted 与 restored request 的 canonical bytes、原生 item 顺序和 fingerprint 等价。

## 5. Tool、Session 与安全

- ToolCapability、Facade、Executor、Policy、Scheduler、Presenter、ResultCodec 分离；Executor 不依赖 Provider wire 或 TUI。
- 工具参数完整并进入 ToolCallReady 后才能产生副作用；每次调用具有唯一 call ID 和幂等 ledger。
- 并发执行结果仍按模型调用顺序提交，保持 tool call/output pairing；文件、命令和网络操作必须经过权限、路径和 sandbox capability。
- 大输出必须截断，完整内容按策略保存为 artifact。
- JSONL 是 Session 事实源，Catalog 快照只是可重建索引；Session/native/checkpoint envelope 只保留唯一当前结构，不含 schema_version、payload_version、canary 或同义版本标记，headless 外部 JSONL 独立版本化，二者不得混为一套协议。压缩来源不得保存固定 prompt revision；Catalog 只验证唯一当前快照结构与完整性，不使用格式版本门禁。
- 当前没有存量用户或业务数据，格式调整直接修改唯一当前结构并替换 `testdata/current` fixture，不递增版本，不保留兼容 reader。只有用户明确要求多版本兼容后，才另经 OpenSpec 定义历史 fixture、迁移与退出条件；禁止在 resume 时原地重写既有 append-only records。
- 每个活动 thread 的单 writer 指跨 goroutine、跨 Repository 实例和跨进程独占；exclusive lease 必须先于 load/repair 获得并保持到 writer 完成 Sync 和关闭，禁止 load/reopen 无锁窗口。
- Session 写入保持 append-only、单调 seq，并能修复尾部半行；flush 不代表 durable success，恢复或副作用前置事实只有在成功 Sync 后才能确认。
- durable 操作必须定义取消线性化点：接收前取消不得产生副作用；接收后必须返回确定提交结果，无法确认时进入 poisoned 状态。
- Shutdown 超时不得放弃资源所有权；后台任务、进程和 stream 必须支持取消，并具有唯一 cleanup owner、最终完成信号和明确的强制取消或升级路径。
- Transcript、diagnostic log 和 telemetry 严格分离；请求/响应正文默认不写诊断日志。
- API key、Authorization、Cookie、敏感 Header 和用户机密不得进入日志、错误、Session、snapshot 或 fixture。
- 文件操作必须防目录穿越并正确处理 symlink 和平台差异。
- 文件类型、权限和 symlink 检查必须绑定到实际打开的文件描述符；单独执行 `Lstat` 后再 `Open` 不构成完整的安全校验。

## 6. Go 与代码整洁

- 所有代码注释、文档注释和 TODO/FIXME 说明使用中文；导出标识符名称可以保留英文，但解释正文必须是中文。
- 对外错误码、错误消息和机器可读错误字段必须使用英文。
- 执行 Git commit 或 PR 操作时，commit 标题与说明、PR 标题与描述以及其中的每个列表条目都必须同时提供语义一致的英文和中文版本，并严格使用 `English // 中文翻译` 格式；除非用户或项目另有明确说明，不得使用单语标题、说明或条目。
- 命名表达业务意图，函数保持单一抽象层级；禁止用字符串匹配驱动核心控制流。
- `context.Context` 是可取消/超时操作的第一个参数，不保存到长期结构体。
- 每个 goroutine 必须有 owner、退出条件和等待/清理路径；channel 由创建者关闭。
- 后台 owner 必须具有唯一启动点、幂等关闭、退出条件、最终结果和可测试的清理完成信号。
- 不得为给 `WaitGroup.Wait` 增加 context 而在每次等待时创建 helper goroutine；应使用 owner 持有的 `done` channel 或单一 reaper。
- 可恢复错误必须返回，不用 panic 驱动正常流程。
- 锁内禁止执行网络、磁盘、用户回调或其他不可控耗时操作。
- 锁内禁止阻塞 channel send/receive、等待 goroutine、Sync、Close 或其他时长不可控的操作；锁内只允许有界内存状态转换。

## 7. 测试与完成标准

- 全仓对新增测试代码保持克制。只有关键业务链路、必要的契约节点、真实故障或并发与资源所有权边界存在覆盖缺口时，才新增测试代码。优先扩充现有用例，Bug 修复只补能检出问题的最小回归。不以覆盖率或用例数量为目标，不逐函数配测试。
- 全仓业务 Go 与测试 Go 的物理行数必须保持 **至少 1.2:1（6:5）**，使用整数条件 `5P >= 6T` 硬校验，不设逐包或逐 PR 配额。`make test-ratio` 与 `make verify` 共用 `scripts/test_size_policy.json`，后者在编译和测试发现前检查。本地 pre-commit 与 CI 使用同一基础质量门。仅为有独立风险的覆盖缺口补充必要测试，为后续功能保留余量。
- 统计完整工作树中所有平台、build tag 及未忽略新文件；T 包含全部 `_test.go` 和测试专属 Go 支持，P 只含业务 Go，排除固定 fixture、第三方和生成产物。测试 Python/Shell、smoke、runner 及支持代码另受同一策略文件的总行数预算约束，fixture 数量和字节单列。禁止通过压行、改名、搬迁、扩大排除或增加无业务价值代码达标；检查不得自动刷新预算。必要脚本增长须在对应 OpenSpec 中说明独立风险、净成本与耗时，比例变更须经用户明确批准。
- 优先用少量代表性集成测试验证完整业务断言，复用已有 fixture 和辅助函数；已有用例能检出同一风险时直接扩充或复用，不另建重复矩阵。删除显而易见的 getter/构造器/字段透传断言、实现镜像、冗余快照及穷举排列；测试辅助设施不得比业务问题更复杂。
- 按变更风险选择验证手段：Provider 原生请求/恢复与缓存使用必要 golden；SSE 选代表性分包、UTF-8、取消或断线；TUI 只保留关键交互的固定尺寸 snapshot；Session 保留当前格式和损坏恢复；Tool 保留副作用相关的拒绝、取消、重放或幂等。避免每个功能重复整套矩阵；只有用户明确要求迁移时才增加迁移测试。
- Session lease 的关键集成回归使用真实子进程，在少量场景中验证竞争、崩溃释放、占用期间禁止 repair、续写 seq 单调和失败时 journal bytes 不变，不为相同风险重复启动进程。
- Session 当前 fixture 必须逐字节固定且不得在测试运行时由当前 encoder 生成；用户明确要求并批准 migration fixture 后，同样必须使用仓库内不可变历史 bytes。
- symlink/TOCTOU、Sync 失败、阻塞 stream 和 shutdown timeout 必须使用确定性故障注入，禁止依赖 sleep 或概率竞态证明正确性。
- 禁止通过删除、跳过、弱化测试或编写无业务断言的测试掩盖失败；单测不得使用真实 API key 或默认访问外网。
- 完成前必须执行 `make verify`，其范围不得弱于 gofmt、go vet、Staticcheck、架构边界测试、全量普通测试和经审计的必要 race test。本地 pre-commit 必须依次执行分支检查、`make verify`、`make smoke`，任一步失败立即停止并阻止提交；不保留重复 pre-push。远端交付检查仅保留 `branch-governance` 与 `verify`，不保留 smoke job。仅通过语言工具和单测不能替代 AGENTS/OpenSpec 契约检查。
- 每次本地提交必须通过统一 `make smoke` 的原生 macOS 代表场景，不缓存成功、不按变更文件跳过；其他本地平台明确失败并阻止提交，不以跳过计作通过。必须取得实际场景完成与终端恢复证据，不能用普通测试中的未启用 PTY helper 代替。复用构建与既有场景，不为每个功能重复 Provider、色彩和尺寸的全排列。
- 默认 race 只执行 `scripts/race_policy.json` 正向列出的关键并发、提交取消、stream、writer、lease 和资源关闭路径。大型矩阵选代表场景，新增普通测试不自动进入 race；清单重复或失效必须报错。`make test-race-full` 保留手动全量入口。普通阶段执行精简后现存的全部测试，单进程超时及失败/取消清理仍生效。
- 控制默认质量门的运行时间。新增或扩展耗时测试前，先核对现有覆盖与耗时，优先缩减场景矩阵、进程启动和等待成本。只有必要的关键风险验证可以增加默认开销，交付时说明该测试独立检出的风险和实测耗时。禁止无依据地重复运行相同用例、扩大 fuzz 预算或增加并发压力循环，完成必要验证后即停止。
- OpenSpec 归档前必须核对 specs、架构、Roadmap、pitfall、测试文件路径和实际 record vocabulary；不得把延期能力写成已实现，也不得保留失效文档引用。
- OpenSpec 只保留方案、规格、决策和简短验收结论；原始 JSON/JSONL、日志、profile、源码快照和中间报告放到忽略的本地输出或 CI artifact，不提交进归档。保留 `.openspec.yaml` 与当前测试实际消费的固定 fixture；删除产物时同步清理链接。
- 无法执行的检查必须在交付说明中列出原因和风险，不能声称全部通过。

交付前必须确认：职责和依赖边界清晰；Provider 原生语义与缓存稳定性未破坏；无重复副作用、secret 泄漏、dead code 或无用依赖；测试充分且本地 pre-commit 的 `make verify` 与 `make smoke` 通过；相关 OpenSpec、架构、Roadmap 或踩坑文档已同步。
