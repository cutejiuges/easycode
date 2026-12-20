## Context

基线 `main@5cda2afd`。问题来源见[提案](proposal.md)，约束分别落在[架构增量](specs/architecture/single-current-contract/spec.md)和[交付增量](specs/engineering/branch-governance/spec.md)。

| 入口 | 已有保障与缺口 |
|---|---|
| [loadRepositorySource / forbiddenDependencyReason](../../../../internal/architecture/architecture_test.go) | 逐文件 AST 尚在，但依赖判定只拿包的去重导入集合，丢失了来源文件。内部图只收集 `easycode/` 导入，多处用精确根路径比较。当前三个目标平台均有 29 个可达生产包和 114 条直接内部依赖，未见实际违规，检查能力仍有缺口 |
| [checkImports](../../../../internal/architecture/contract_boundaries_test.go) | 原始文件导入可用，已有 JSON、占位及声明规则。现有内部图无法证明外部资源入口受到约束 |
| [constructorViolations](../../../../internal/architecture/current_contract_test.go) | 已追踪静态调用、部分接收者及 go 语句。函数表按单个限定名覆盖写入，同名平台候选可能受 map 遍历顺序影响，字段只在有函数的文件中查找，局部同名绑定可能误判。这是门禁风险，未据此认定现有构造器执行了 I/O |
| [本地钩子](../../../../.githooks/pre-commit)、[CI](../../../../.github/workflows/verify.yml)、[PR 模板](../../../../.github/pull_request_template.md) | 现行命名与测试入口有效。相同 head 的其他 PR 或另一目标也可能有绿色记录，合并标记未证明主线含有预期版本。#73 检查成功，复核时默认分支保护仍未要求两项检查 |

## Goals / Non-Goals

**目标**　对已有边界提供可复现的负例和可通过的正例。交付者能据最终目标、提交和实际差异区分“可预合并”“已合入某分支”“主线已验实”和“平台已强制”。

**范围外**　不改变 Go 生产依赖、Provider 选择、G27 的文件或锁策略，不引入通用静态分析框架、自动合并、自动调权服务、强制联网的本地检查、第三个 CI 验收作业或新的默认 smoke。保持五处占位的原范围与退出条件，不把治理例外移入白名单。

## Decisions

### D1　按包段核对来源和目标，保留现有图

在现有 `internal` 和 `cmd` 生产文件范围复用 AST。由 `dependencyViolations` 遍历每份 `file.Imports`，解出未改名的导入路径并调用统一的内部边判定，产生规则、源文件和目标。`checkImports` 负责 D2 的外部资源与原合同检查。包关系仅认本身或紧跟 `/` 的后代，`runtime` 与 `runtimex` 不等价。导入别名、点导入和空白导入不能绕过。模块内去重边仍供环检测及占位可达性使用，不加入外部路径，也不按当前平台过滤掉直接依赖。

| 来源（含子包） | 约束与合法对照 |
|---|---|
| domain、protocol | 继承已有内部精确白名单，domain 可用 codec，protocol 可用 domain、codec。来源扩展到子包，不把可用目标自动扩大到任意后代。外部资源见 D2 |
| provider、session、context、tool、extension、subagent | 不回指 runtime、app、tui、headless 及 cmd 的根与后代。catalog 及其子包仍只能依赖内部的 session、domain、codec 三个指定入口。executor/process 与 extension/localfile 的内部依赖禁令优先 |
| runtime | 禁止宿主、`provider` 下的具体包（含 transport）、`tool/builtin`、`session/artifact`、`session/catalog` 及其后代。允许当前 provider、tool、session、context 抽象入口和实际协议依赖 |
| tui、headless | 禁止直接触达 provider、session、runtime、对方宿主、app、cmd 和具体工具执行包，包括它们的子包。合法的 domain、protocol、fault 和受控的宿主编码仍可用 |
| app 与 cmd | app 装配具体实现。保留 `cmd/easycode` 现有的 app、catalog、builtin 等入口，不把 CLI 特权扩给任意下层或同前缀包。下层不得反向连 app 或 cmd 子包。保留全仓测试专用包禁入和环检查 |

[Provider 流程](../../../../internal/architecture/provider_flow_test.go)里“具体适配器导入”与上表只保留一处判定。Runtime 和 Context 的共享流程均不能导入具体适配器，Runtime 对 transport 的禁止优先。保留 Provider 根包对具体子包的限制和精确的 `provider/transport` 例外，[采样](../../../../internal/provider/sample_stream.go)、[压缩](../../../../internal/provider/compaction_workflow.go)和具体适配器均真实使用该包。不得把共享流程的限制递归套到适配器自身。既有家族分派、类型断言与 `isProviderBinding` 检查留在原处，装配例外不扩大到同名函数。

只闭合已声明的依赖方向。以真实 `session/artifact → domain、tool` 和显式打开 FD 作正例，以 Runtime 或 TUI 直接取具体存储作反例。禁止把 G27 的预留文件名、锁顺序、源码符号或特定测试名硬编码为架构规则。

### D2　分开判断核心层导入和构造路径上的动作

- **核心层导入**　仅针对 domain、protocol 及子包。以 [go.mod](../../../../go.mod) 与标准库的实际路径为准，首批直接限制 `os`、`os/exec`、`net`、`net/http`、`database/sql`、`syscall`、`golang.org/x/sys/{unix,windows}`、`resty.dev/v3`、`github.com/coder/websocket`、`github.com/charmbracelet/{bubbletea,x/term}`。花括号表示逐个展开的路径，用完整包名，不用 `net*` 前缀拒绝 `net/url`。新增外部资源入口随引入它的 change 核对规则。
- **混合包**　复用 [checkImports](../../../../internal/architecture/contract_boundaries_test.go) 对选择器真实导入的判断。禁用 `path/filepath` 的 EvalSymlinks、Walk、WalkDir、Glob 和可能取工作目录的 Abs；保留 [Clean、IsAbs](../../../../internal/domain/user_prompt_submit.go)、io 内存接口、时间值、随机 ID 与受管 JSON 类型。受限导入与受限操作分开报，保留原 JSON 与占位诊断。
- **构造路径**　全仓 `New*` 沿用 `constructorIOCall` 及隐藏 goroutine 检查。保留已有 `os/exec.Cmd.Run`，补 `os.OpenRoot`、有明确类型的 `net/http.Client.Do` 及上述实际磁盘访问。允许 [NewClient](../../../../internal/provider/transport/client.go) 仅创建内存客户端和设置重定向策略，允许存储、执行器和传输在显式生命周期方法内使用资源。
- **绑定范围**　先判断当前使用处的声明，再查导入和接收者。导入路径按原值匹配，显式别名优先，默认包名不能把 `resty.dev/v3` 误作 `v3`。局部遮蔽与其外的同名导入分别判定，不能让整函数最后一次同名赋值改变早先绑定。受管点导入使受限符号不可辨时明确报导入违规。仅追踪可辨认的静态调用，不猜外部工厂返回值、动态分派或回调执行时机。构造器中仅保存的延迟操作与立即执行的路径须区分，实际生命周期仍靠行为回归。

### D3　同一构建条件下解析构造路径

单个同名键会覆盖声明，把全部同名函数拼到一起又会制造互斥的调用路径。这里采用有限文件集合，复用原有查找，不建立跨平台候选组合或另写构建条件求解器。

1. 复用一次解析的生产 AST，在独立的 `go/build.Context` 副本中以 `MatchFile` 同时考虑原文件名和构建条件，固定目标和构建参数，不改全局。覆盖 darwin/arm64、linux/amd64、windows/amd64，再取 freebsd/amd64 作为纯静态回退样本。前三者遗漏的 [journal_lock_unsupported.go](../../../../internal/session/journal_lock_unsupported.go) 只在三者之外生效。额外集合不代表新增支持平台或增加构建任务。条件解析失败、受管文件未进入任何集合时按文件报告覆盖缺口，不能假定检查通过。
2. 每个集合单独按包、具名接收者和函数索引声明，字段从该集合的全部类型声明取，包含仅定义结构体的文件。复用已能解析的指针、泛型调用、字段和首个返回值，不把互斥平台的类型或助手混在一起。相同集合内有歧义的有效目标不得按装载顺序覆盖。每个入口独立去重访问，递归可终止。
3. 用仅靠文件名区分的 [Darwin](../../../../internal/session/branch_publish_darwin.go) 与 [Linux](../../../../internal/session/branch_publish_linux.go) 实现、显式构建条件的 [Store](../../../../internal/session/artifact/store_unsupported.go) 作现实对照。合并相同证据并排序，报告适用目标、根入口、实际违规文件和符号。不新增三平台整仓构建、运行时反射或外部分析服务。

直接导入、JSON、占位与环检测保留全生产文件视图，只有构造可达性需要区分同一构建集合。例证优先复用现有 AST 解析与最小内存输入，验证命中具体诊断及不应命中的路径。

**成本对照**　本次复审的 Darwin/arm64 `make verify` 中，TestAllConstructorsHaveExplicitLifecycle 约 3.7 秒，TestDependencyDirections 约 0.12 秒，仅作定位参考。当前 `constructorExpressionType` 每次查字段都遍历函数及所在文件，不能将这段逻辑原样运行四次。每个文件只解析一次导入，按集合建立具名类型到声明的直接查找，字段查询不再遍历函数表。对照同机同入口的构造检查、整个架构包和默认验证耗时。若出现随平台数成倍的回退，先消除重复查找再验收，不增加默认并发、超时或跳过回退文件。

| 复用点 | 必须检出的故障 | 必须通过的对照 |
|---|---|---|
| [依赖检查](../../../../internal/architecture/architecture_test.go) | 中间层子包指向宿主子包、TUI 导入 artifact 子包、Runtime 导入 transport 或 builtin 子包 | Provider 合法使用 transport、CLI 装配、中间层协作、相似包名与测试支持排除 |
| [合同示例](../../../../internal/architecture/contract_examples_test.go) | 非当前平台文件中的资源导入，含改名、空白或点导入；允许包内的已知磁盘访问 | 词法路径计算、受管类型、合法的外部资源边界 |
| [构造检查](../../../../internal/architecture/current_contract_test.go) | 同名助手一份纯计算、一份有 I/O 或 go 语句，改变文件载入次序仍指向同一入口和违规文件。覆盖纯类型文件中的具名字段 | 局部遮蔽、显式 Open、仅在互斥组合下才可能出现的调用及纯内存构造 |

### D4　交付按真实目标验收

沿用 [分支策略](../../../specs/engineering/branch-governance/spec.md) 和 [测试执行](../../../specs/engineering/test-execution/spec.md)。在 [docs/testing.md](../../../../docs/testing.md) 放核验步骤和失败处理，PR 模板只保留可在当前时点填写的字段及合入后提示。无需新增脚本、写 API 权限或额外 CI 作业。

1. **开 PR 前**　记录最终仓库和目标、实际 base 分支及 SHA、head SHA、预期变更路径和相关 change。默认直达 `main`。确需串联时标明前置 PR、暂用目标及最终目标。使用与当前 PR 相同的合并基线核对实际差异，检查是否夹带其他交付或遗漏主规格。
2. **等待合并**　记录 PR 编号、base/head 仓库与分支、两端 SHA。由 PR 的检查详情链接追到具体 job 与 run，核对工作流路径、事件 `pull_request`、来源、运行尝试、版本和两个作业 `branch-governance` / `verify` 的成功结果。再以当前 PR 的集成候选核对父提交与预合并内容。运行的 head、测试合并提交和最终合并提交各有用途，不能强求三个 SHA 相等。按可获得的候选引用或 checkout 证据确认受测基线，不能仅以当前候选推出历史运行测过同一棵树。
   - 同 head 的旧目标、主线 push、手动诊断、跳过或旧尝试均不能替代。运行关联 PR 列表为空时，结合 PR 检查详情、来源分支、运行与候选记录交叉核验。只有提交级结果或无法绑定目标与基线时，标明缺失项，保持待核验。
   - 目标、基线或 head 变化必须重算差异。现有 [工作流](../../../../.github/workflows/verify.yml) 未显式配置改目标事件，不假定改目标或重跑旧事件就验证了新基线。核对新运行实际上下文，缺失时按现有流程取得对应检查，不额外扩充触发器。
3. **串联交接**　前置项完成后先读实际 base。若后续仍打开且未转向最终目标，先调整到正确目标、重算差异并等待当前检查。若已合至旧分支，核实缺失的最小范围，经单独授权的补交 PR 带回现有成果。不得重复归档、强推主线或假设重定向发生。
4. **合入后**　由交付者回读 PR 的合并目标、实际集成提交及远端目标引用。确认集成结果可在目标定位，逐项核对目标中的实现、测试、主规格、归档与文档。相同基线可比整树；压缩、变基或其他提交并行时比对实际集成范围及文件内容，包含删除、重命名和文件模式。分开核对集成时点与当前目标，记录后续合法修改，无法解释的缺失不予通过。只在查证后更新交付状态。不能要求在待合并 PR 中预先勾选“已进入主线”。 归档前验证仓内改造及历史案例，本项未来 PR 的结果由交付者在实际合入后记录于交付说明或下一次自然文档更新。若提交回写改变 head，必须重新校验。

按 [#71](https://github.com/cutejiuges/easycode/pull/71) 的 `0c6424f0` 与 [#72](https://github.com/cutejiuges/easycode/pull/72) 的 `82518f4f` 重放两个已合并 PR 仍漏项的反例。[#73](https://github.com/cutejiuges/easycode/pull/73) 的 `5cda2afd` 与 `96f716ac` 同树，核对 35 个路径的主线结果。额外对照同一 `d2acc17d` 在[原分支](https://github.com/cutejiuges/easycode/actions/runs/50520883753)与[补交分支](https://github.com/cutejiuges/easycode/actions/runs/50588263942)的两次成功运行，二者的 `pull_requests` 列表均为空。不能互借结果，也不能因数组为空推翻已经单独核实的主线内容。只读核验，无需创建试验 PR 或重跑历史 CI。

### D5　托管保护单独核验

仓内门禁由开发者实施，远端保护由获授权的仓库维护者管理。读取默认分支、实际保护和适用 ruleset，逐项记录 required checks 的名称和来源、直接推送限制、审批数量、可用审批人、管理员及其他绕过主体。读取失败、权限不足或无法确定覆盖时标记未知。2026-12-20 复核 `main` 时审批数为 1，必需检查为空，管理员未强制执行，适用规则列表为空。两项 CI 成功不能抹去该缺口。

目标为主线经 PR、强制两项检查、阻止未经验证的直接更新。单人维护时不推定作者可以完成所需他人审批，也不能把日常管理员绕过当成合规路径。变更前需另行明确授权，保存可恢复原配置，确认可用的合法审批路径和应急管理权限。若需要改变审批数量或豁免，先说明选项和影响，由用户决定。只在授权范围内变更后回读验证。不得为测试保护向主线试推或制造失败合并。

验收分别记录仓内规则、对应 PR 检查、实际主线内容和托管强制状态。无授权时可独立完成仓内任务及只读核验。缺失的强制检查仍是主规格 `Main branch requires the governance checks` 的未满足项，记录责任人、待授权动作与复查条件。归档、G27 业务通过和解除功能暂停都是独立决定。

## Risks / Trade-offs

- **误判与分析边界** → 支持可解释的包段和静态调用，先用正反例固定诊断。若暴露真实生产违规，先确认归属和影响，必要时另提变更，不通过扩大例外使门禁变绿。
- **测试成本** → 架构 Go 全计入 T。基线 `2P−3T=129`，业务不变时最多净增 43 行测试，脚本 4,933/4,933 行。先测 `forbiddenDependencyReason`、Provider 重复导入判断与示例准备的可合并空间，保留所有有效断言。按实际余量核算新规则与样例，若不足先修订同范围精简方案，不预支 G27、不压行、不移入生产、不放宽预算或转给 G34。
- **远端状态变化** → 记录检查所对应的目标、版本和观察时间，无法核实时保留待查原因，禁止将凭据、原始响应或运行日志写入归档。

## Migration Plan

建议 G27 后验证，也可在相同基线独立做。先以现有测试入口固定例证，再落实规则、文档和模板，复核当前目标与外部状态。失败时按独立提交回退相关规则与示例，原有 G04 和 G21 约束必须保留。外部配置单独按获准的原值恢复并回读，回退代码不会恢复托管设置。无需更改 [G27](../../../../docs/roadmap/architecture-governance.md#g27g34-治理计划) 的产品实现或规格。
