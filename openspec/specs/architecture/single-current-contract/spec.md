# Single Current Contract Specification

## Purpose

定义 EasyCode 在产品发布前对内部协议、持久化格式与外部机器协议的单一当前契约，防止开发期演进累积成 V1/V2 并存的业务模型、decoder 和迁移分支。

## Requirements

### Requirement: Every boundary has one current executable contract

每个 Session record、Provider native envelope、Tool input/result、Runtime command/event、Context plan、缓存计划和 Catalog 快照 SHALL 只有一套当前 typed model、constructor、validator、encoder 与 decoder。生产代码 MUST NOT 通过版本号、后缀类型、legacy DTO、fallback decoder、migration graph 或 feature flag 在同一二进制中选择多套历史业务语义。

未经用户明确要求 MUST NOT 主动设计多版本兼容、历史 reader、迁移器或为未来兼容增加内部版本门禁；发布状态本身不构成授权。纯内存值和同进程命令在没有跨版本交换需求时 MUST NOT 携带固定格式版本。核心业务类型、构造器和 decoder 名称 MUST NOT 使用 `V1`、`V2`、`V3` 或 `Legacy` 后缀表达当前实现。

#### Scenario: Reject a second runtime decoder
- **WHEN** 实现尝试为同一 Session kind、Tool capability 或内部 Runtime command 注册第二个按 revision 选择的 decoder
- **THEN** 架构检查失败，且该多版本路由不得进入生产构建

#### Scenario: Keep an in-memory value unversioned
- **WHEN** Context plan 或 Runtime command 只在当前进程内由强类型调用方传递
- **THEN** 该值通过 kind 与强类型 payload 校验，不携带只会等于常量的 format version

### Requirement: Boundary markers validate but never route history

内部持久化边界 SHALL 使用严格当前结构，不因跨进程或跨磁盘而默认引入版本标记。Session/native/checkpoint envelope 和压缩来源 MUST 不含 schema_version、payload_version、固定 prompt_revision、canary 或同义格式标记；附加版本字段按未知字段拒绝。Catalog 快照 MUST 不含格式版本门禁，只按完整性和当前强类型结构决定是否重建。已明确声明的 headless JSONL 外部协议 SHALL 保留当前 version，并精确校验，不选择旧 decoder、猜测兼容 shape 或原地改写输入。

内容派生的 source revision、fingerprint、checksum、Provider history committed revision、estimator method、UUIDv7 与应用版本不是格式兼容路由，SHALL 保留其原有语义。Provider opaque unknown item 由 Provider codec 无损保存，不得被误删或解释为共享层版本兼容。

#### Scenario: Reject a stale persisted marker
- **WHEN** 当前程序读取包含非法附加 schema_version 或 payload_version 的 Session journal
- **THEN** 恢复在 repair、append、executor、Provider 网络请求或 Catalog 发布前失败
- **THEN** 系统按未知字段拒绝，不调用历史 decoder或改写原始 bytes

#### Scenario: Preserve a content revision
- **WHEN** Tool Catalog、项目指令或缓存分段的规范化内容发生变化
- **THEN** 对应 source revision 或 fingerprint 按内容变化
- **THEN** 系统不把该变化解释为需要并存业务 DTO 的格式升级

#### Scenario: Keep one external protocol decoder
- **WHEN** headless 客户端发送当前 `version: 1` 的 stream-json 命令
- **THEN** 外部协议仍按其已声明的严格 v1 shape 解码
- **THEN** 内部 RuntimeCommand 不复制该外部 version，也不存在另一个 headless 版本 decoder

### Requirement: Pre-release breaking changes replace the current baseline

在产品首次稳定发布前，契约破坏性变化 SHALL 直接替换仓库中的当前 schema、当前 encoder/decoder、golden 与不可变 fixture。被替换的开发期 journal 或 fixture MUST 明确拒绝，不得以兼容历史用户为理由保留旧 reader、旧 writer、双写、在线 migration 或混合 revision replay。

Catalog 快照作为可重建索引，在完整性或实际结构不符合当前要求时 SHALL 从 JSONL 事实源重建，不得维护历史 migration 链。仓库 MUST 通过静态架构检查与测试约束：每个边界只有一个当前 codec，禁止 Session/native/checkpoint 格式版本、固定压缩 prompt revision 和 Catalog 格式版本门禁；fixture 目录不按 v1/v2 并存；Session 不透传 optional 未知 record；工具不按 input/result revision 分派。首次稳定发布后的兼容窗口必须由新的已确认 OpenSpec 变更另行定义，不能由当前代码预埋。

#### Scenario: Replace a development fixture
- **WHEN** 当前变更改变 Tool ledger 的持久化 shape
- **THEN** 仓库提交一套由固定 bytes 构成的当前 fixture 和预期 replay 摘要
- **THEN** 旧开发 fixture、兼容 decoder 和 migration 测试被删除而不是并存

#### Scenario: Rebuild a derived index
- **WHEN** Catalog 快照结构不符合当前要求
- **THEN** 系统在验证 JSONL 事实源后重建索引
- **THEN** Catalog 不通过逐版本 migration 改写事实源或维持历史 schema

### Requirement: Canonical encoding is independent of replaceable global configuration

缓存 fingerprint、Session checksum、Provider request 和当前持久化对象的 canonical 编码 SHALL 使用固定且不可由包级可变配置替换的规则。相同有效输入 MUST 在不同实例和恢复前后产生相同 bytes；第三方默认 codec 的修改不得改变该结果。纯内存构造不得为实现 codec 共享而启动后台任务或打开外部资源。

#### Scenario: Replace an unrelated global codec
- **WHEN** 隔离测试进程替换第三方默认 codec 配置，再编码同一有效对象
- **THEN** 当前 canonical bytes、checksum 与 fingerprint 和替换前逐字节一致
- **THEN** 测试不得通过共享进程全局修改干扰其他并行测试

#### Scenario: Preserve current valid fixtures
- **WHEN** 当前合法 Session、Provider 和 Tool fixture 经统一 codec 编解码
- **THEN** 既有 canonical bytes 与语义保持一致，不生成另一套版本化 fixture

### Requirement: Closed JSON contracts reject ambiguous or lossy input

自有封闭 JSON 契约 SHALL 在业务副作用前拒绝重复字段、未知字段、大小写别名、尾随值、非法 UTF-8、孤立 Unicode 代理项、缺失必需字段和不允许的 null。可选字段的默认值 MUST 只应用于字段省略，不能把显式 null 当作省略；嵌套封闭对象遵循同样规则。基础解析规则 SHALL 通过统一入口实现，边界仍持有自己的字段与业务验证，不允许宽松旧 decoder 回退。

Provider 外部 wire 中已允许的未知原生 item 与 opaque 扩展 SHALL 继续无损保留；封闭自有 envelope 的严格校验不得变成对所有未知原生字段的一概拒绝。

#### Scenario: Reject null instead of defaulting an integer
- **WHEN** Read 输入为 `{"file_path":"a","offset":null}` 或 `{"file_path":"a","limit":null}`
- **THEN** 输入被拒绝且 executor 不执行；省略 offset/limit 的合法输入仍采用既定默认值

#### Scenario: Reject nested ambiguity
- **WHEN** 当前持久化 payload 的嵌套封闭对象包含重复键、大小写别名或非 nullable 字段上的 null
- **THEN** 解码失败，不加载部分状态、不 repair 或 append 输入 journal

#### Scenario: Preserve opaque provider data
- **WHEN** 合法 native commit 包含未知原生 item、thinking signature 或 encrypted content
- **THEN** 往返与恢复保持原生顺序和 opaque bytes，严格校验不将其转换为共享 DTO

### Requirement: Architecture verification covers contract escape paths

质量门 SHALL 检查所有核心边界（包括 Tool）的无约束动态类型泄漏、业务包绕过统一 JSON 入口、canonical 路径读取可替换全局 codec，以及本次移除的旧构造入口回流。构造器副作用检查 MUST 覆盖生产包而不只覆盖协议包，并以确定性生命周期测试补足静态分析不能证明的边界。

统一质量门 MUST 扫描 `cmd` 和 `internal` 下现有生产源码集合，含当前宿主未编译的平台文件。检测核心导出签名、接口与 record draft 的无约束动态类型，业务包直接引用 JSON 编解码入口、canonical 依赖可替换默认配置、内部持久化格式标记、旧构造入口及可静态识别的版本分派。诊断 SHALL 包含规则、仓库相对路径和对应符号或导入。临时占位能力受已批准的精确范围、阶段与退出条件约束，禁止 Runtime 或 App 接入。

codec SHALL 按条提供 JSON 数组分帧，验证定界及尾部 EOF，区分无效语法与底层读取故障并传播取消和接收方错误。Catalog MUST 保留严格条目校验及快照安装权。仅在整个数组成功后安装，不得因流式回调发布部分条目。

#### Scenario: Reject a contract violation fixture
- **WHEN** 负例暴露 Tool any 参数、在业务包直接解码 JSON、读取可变全局 codec 或重新引入已删除的简化构造入口
- **THEN** 架构检查失败，并定位到对应违规边界

#### Scenario: Keep legitimate boundary markers
- **WHEN** 代码使用外部 headless version、内容 revision 或 Provider opaque envelope
- **THEN** 架构检查不会把这些合法边界误判为多版本兼容实现

#### Scenario: Inspect real signatures and import bindings
- **WHEN** 核心导出参数、返回值、接口方法或 draft 经嵌套容器或本包别名暴露 `any` 或空接口，或业务代码以导入别名、函数引用、受管 API 的点导入绕开 JSON 入口
- **THEN** 质量门 MUST 定位违规。单独使用泛型形参约束、受控 `json.RawMessage`、固定 Sonic 配置或不属于受管包的同名方法不会触发误报

#### Scenario: Protect both prepared completion paths
- **WHEN** Provider 恢复旧的 `NewPreparedSampleWithDiscard` 或 `NewPreparedToolOutputsWithDiscard` 入口，或当前两个构造器之一失去显式 finalize 或 discard 回调
- **THEN** 静态检查 SHALL 拒绝该声明。合法的合并参数声明和样本的可变 ready 参数通过检查，回调实际执行语义继续由行为测试验证

#### Scenario: Preserve streaming catalog semantics behind the shared codec
- **WHEN** 读取合法快照、条目结构错误的快照、尾随额外值，或读取过程中发生取消或底层 I/O 错误
- **THEN** 流式 JSON 分帧 SHALL 由统一入口提供。合法快照保持原有顺序与内容，非法内容沿用重建流程，取消或 I/O 故障须向调用方返回，禁止发布部分结果或吞掉真实读取错误

#### Scenario: Distinguish truncation from an underlying read failure
- **WHEN** 正常 EOF 到达时数组尚未结束，或读取源自身报告非 EOF 故障，包含 `io.ErrUnexpectedEOF` 或返回部分字节同时报错
- **THEN** 仅正常读到的残缺内容可判为快照无效，保持已有锁等待协调重建。观察到的真实读取故障或取消 MUST 返回并清理资源，不得被已缓冲的合法字节或内容错误掩盖。完整空数组有效，空文件无效

#### Scenario: Reject a leaked placeholder or an internal version gate
- **WHEN** 生产代码在清单外新增阶段占位标记、移除既有占位的阶段或退出条件、Runtime 或 App 通过导入依赖接入占位包或直接使用可识别的预留身份，或在 Session、native、checkpoint、Catalog 契约中引入可识别的内部格式标记或版本分派
- **THEN** 统一验证 MUST 失败并定位到对应边界。清单内未接入的声明、拒绝非空预留值的检查、真实业务同名字段、外部版本、内容修订与原生 opaque 数据必须通过

### Requirement: Hook execution uses one typed contract and shared owned lifecycle

Hook 能力 SHALL 限于 PreToolUse、PostToolUse、PostToolUseFailure、Stop、PreCompact、PostCompact、SessionStart、UserPromptSubmit、PermissionRequest、SessionEnd、Notification、StopFailure、Interrupt、PreModelRequest、PostModelRequest、SubagentStart、SubagentStop 的 command 声明。每种事件必须具备真实触发、严格解码、校验、实际消费和测试。未实现事件或行为不得保留可执行 kind、空 facade 或占位策略。Hook 输入/结果、信任命令/事件、执行计划、Session facts 和 recovery 子状态 MUST 使用封闭强类型，核心导出边界不得接受或返回 any 或动态 map，未知字段或 kind 必须失败关闭。

Exec 与 Hook SHALL 共用语义一致的进程接受、并行 I/O、取消、退出观察和最终清理保证，同时分别保留审批、输出、sandbox 和结果策略；不得通过伪造模型调用或借用普通工具 grant 启动 Hook。共享进程边界不得依赖 Runtime、宿主、Provider wire、Tool result 或 Session。Skills 与 Hooks 共用文件打开骨架时 MUST 保留各自来源 authority 与既有安全语义，不得引入跨来源 fallback。

构造、getter、编码和 View MUST 保持纯内存；资源打开、运行和关闭必须使用显式生命周期。每个后台任务必须有唯一 owner 和最终 done，关闭超时不能丢弃所有权。新契约 MUST 直接更新唯一当前 codecs/fixtures，不添加内部格式版本、legacy reader 或迁移器。

#### Scenario: Reject an executable future hook
- **WHEN** 尝试暴露尚未实现的事件、async 或 updatedInput 的可执行入口但没有真实完整消费者
- **THEN** 架构或契约验证失败，不能按占位 capability 宣称支持

#### Scenario: Preserve existing consumers during reuse
- **WHEN** Exec/Hook 共用生命周期、Skills/Hooks 共用安全打开骨架
- **THEN** Exec 仍需原审批且预算/artifact/nonzero-exit 行为不变，Skills 仍保持 no-follow、来源隔离与相同 catalog/request fingerprints

#### Scenario: Construct without external resources
- **WHEN** 只构造 Hook、共享 owner 或信任请求以及读取内存投影
- **THEN** 没有文件打开、进程、网络、数据库或隐藏 goroutine

#### Scenario: Require explicit capability and lifecycle ownership
- **WHEN** 新事件进入边界，或将相同命令从同步改为异步
- **THEN** 事件、匹配、执行模式、授权、输出、反馈上限、投递及可持久化目标均须显式匹配。未知组合在执行前拒绝，不继承其他分支的正文或审批能力。实例持有不可变描述，执行与清理由显式启动的单一所有者负责

### Requirement: Provider strategy selection stays at its owning boundary

App SHALL 通过同一装配边界将经验证的 `family/wire` 绑定到在线工厂和离线读取器。在线会话使用有效配置，离线预览使用日志身份。离线装配 MUST 保持无凭据、无网络的读取路径。上层 SHALL 在装配时绑定所需的强类型操作。已绑定的必需操作由调用方直接使用。可选能力缺失时的现有错误和回退行为 MUST 保持，动态能力按使用时的实际状态查询。

Runtime、Context 与 Provider 共享流程 SHALL 使用真实身份、冻结设置、能力查询和已绑定的策略。生产路径 MUST NOT 通过具体家族或具体实现选择共享流程，也不得在操作过程中临时探测已绑定的必需接口。身份相等校验、封闭协议值校验、配置字段解析和 UI 文案 SHALL 保留其所属边界的规则。

#### Scenario: Resolve online and offline identity through one boundary
- **WHEN** 用户启动、恢复或切换会话，或预览另一种已支持协议的日志
- **THEN** 在线工厂、离线读取器和缓存诊断使用实际 `family/wire`，离线预览无需在线凭据
- **THEN** 按各入口现有规则拒绝不受支持的协议身份或证据之间的身份不匹配，在验证完成前没有 repair、写入或 Provider 请求

#### Scenario: Verify shared consumers with a substituted strategy
- **WHEN** 装配边界为现有操作绑定另一个满足当前契约的策略
- **THEN** Runtime 和 Context 通过同一入口消费其身份、配置和能力，历史窗口、预算与续写无需增加家族分支

#### Scenario: Detect provider-specific behavior in a shared consumer
- **WHEN** 生产 Runtime、Context 或 Provider 共享流程按具体家族选择策略，或临时探测已绑定的必需接口
- **THEN** 架构验证定位该越界，合法的身份比较和封闭协议值校验仍通过

#### Scenario: Observe changing continuation capability
- **WHEN** OpenAI 会话从 WebSocket 回退到 HTTP，或某项可选操作在当前配置中不可用
- **THEN** 调用方按现有语义读取当前能力或返回既有拒绝，装配时的绑定不掩盖运行中的状态变化

### Requirement: Provider operations share orchestration and preserve native contracts

Anthropic Messages 与 OpenAI Responses SHALL 共用采样、独立摘要、历史窗口、原生提交准备和有序回放的流程骨架。Provider 适配器 MUST 保留各自的强类型原生条目、wire 编解码、工具配对、缓存策略、传输选择、终态判定和计量。原生历史 SHALL 继续作为请求续写与恢复的事实源，语义投影只用于只读消费者。普通采样和独立摘要 SHALL 通过各自的强类型操作保留现有输出和阶段边界。

预检 SHALL 保持现有副作用边界和准入时机。提交和回放 MUST 保留既有事实顺序、验证阶段及错误优先级。Provider 普通 sample 对账、排他准入、取消与终态后事件按相应规格失败关闭。Runtime 继续持有预算、队列、Hook、审批和持久化提交决策，原生 finalize 仍以当前 durable 事实为前提。既有 owner SHALL 继续负责流、瞬态续写资源、Session lease 和关闭结果。

同一冻结窗口的请求、来源 digest、体量和上下文 revision SHALL 使用一致的已提交原生证据。恢复和只读投影 SHALL 复用已验证的强类型事实，保留各入口原有的验证职责及拒绝顺序。模型可见工具定义与执行依赖 MUST 来自同一组经验证的强类型绑定，离线原生证据验证继续使用无执行器的只读声明。

#### Scenario: Preserve wire semantics across shared sampling and compaction
- **WHEN** 双 Provider 在符合传输协议且未取消的情况下对等价的冻结输入执行采样、工具续写或独立摘要
- **THEN** 各家与重构前的 canonical 请求、原生条目顺序、缓存指纹、终态分类、usage 和公开事件序列一致
- **THEN** Anthropic 的缓存断点与思考预算，以及 OpenAI 的 WebSocket 复用、回退和独立摘要连接继续遵循原有条件

#### Scenario: Preserve prepare and finalize boundaries
- **WHEN** 预检、准备、成功提交或未提交丢弃通过共享流程执行
- **THEN** 符合排他准入规则的操作保留缓存与原生历史可见性、Sync 与 finalize 顺序和回调次数，未完成清理的资源不得交接

#### Scenario: Preserve online restoration and offline preview semantics
- **WHEN** 在线恢复或离线预览包含工具结果、Stop 反馈、摘要 checkpoint 或损坏证据的当前格式日志
- **THEN** 共享回放遵守当前入口的验证顺序，合法日志保留摘要、工具结果与原生 opaque 数据，两家普通 sample 按已保存的计量证据对账
- **THEN** 合法会话下一请求与既有恢复路径逐字节等价，未触发新增对账拒绝的非法日志保持原错误，所有路径维持原有写入、repair 和 lease 边界

#### Scenario: Keep projections and request evidence on one revision
- **WHEN** 一个窗口被用于规划请求、预算或压缩来源
- **THEN** 原生条目、checkpoint 和修订号来自同一捕获点，保持各自 Provider 的原生 wire 和缓存策略

#### Scenario: Keep archived history out of active window copies
- **WHEN** 压缩后归档段增长而活动后缀与摘要不变
- **THEN** 活动规划的条目复制只由所消费的后缀及摘要决定，完整历史与恢复仍保留全部原生证据

#### Scenario: Bind advertised capabilities to executable dependencies
- **WHEN** 宿主装配当前工具目录及执行策略，或者离线验证已保存的调用
- **THEN** 在线模型可见能力与 Runtime 执行依赖一致，离线校验仅使用纯声明，不取得工具权限或网络资源

### Requirement: Online admission proves every required provider operation before its first effect

在线装配 SHALL 根据同一实际会话、已启用的功能、模型可见声明及经验证的恢复事实，确认对应的编码、准备、预检、配对与清理能力。静态必需操作缺失或声明与实际能力矛盾时 MUST 在该路径首次依赖它的提交或外部动作前拒绝，并报告可识别的配置错误。不得通过删减工具、探测网络、执行空请求、伪造输出或改判日志损坏来弥补缺失。数据相关的后续校验及只读入口保留原有职责。

#### Scenario: Reject an unusable online conversation before journal publication

- **WHEN** 实际在线会话无法执行流式采样、不能编码或准备用户输入，不能配对当前工具目录的输出或缺少宿主必需的展示投影，即使工厂声明可用
- **THEN** 在新建根日志、发布暂存目标或对恢复日志进行修复及补写前，以 `invalid_configuration` 拒绝接管。不得返回输入超限、接纳用户命令、启动 Hook、请求模型或执行工具
- **THEN** 暂存目标在同步、接纳与发布之前拒绝。已取得的租约和临时资源按原有归属清理。健康的来源会话不得因目标配置错误被标记为损坏

#### Scenario: Check the visible tool definitions against the actual conversation

- **WHEN** 结构化、自由格式或文件补丁声明所要求的能力缺失，或只具备输出预检和整组原生输出准备中的一项
- **THEN** 拒绝提供该工具目录的在线配置，零工具审批、执行和结果写入。不得等到完成工具调用后才发现缺少配对操作
- **THEN** 同一会话的 Default 与 Plan 视图均受约束。只要求本协议实际使用的传输种类，结构化补丁无需自由格式能力。并行调度本身不要求模型声明并行工具调用能力
- **THEN** 正式请求的工具声明与执行依赖仍由同一完整绑定产生，保留各模式声明顺序、指纹、请求字节及输出配对

#### Scenario: Validate only outstanding recovery duties

- **WHEN** 恢复发现仍需安装工具输出或交付已决定的 Stop 反馈，而相应操作缺失
- **THEN** 在确认耐久性、修复、启动写入者、恢复追加和安装之前拒绝。即使存在可修复尾部也保持原日志字节不变，不运行外部工具、Hook 或模型，不消耗待交付事实
- **THEN** 已配对组或已交付反馈不重复准备。无需为仅补终态的恢复动作索取新的执行权限，后续在线使用仍须独立满足其配置要求

#### Scenario: Resume a previously accepted continuation without current hooks

- **WHEN** 已持久化 Stop 继续决定但未交付反馈，当前配置没有 Stop 脚本或新的反馈编码操作
- **THEN** 缺少交付准备器时按配置错误拒绝。具备交付准备器且内容合法时仅凭既有事实交付一次，重开不重复。无需重新编码决定、运行脚本、领取新输入或请求模型
- **THEN** 未决定和已交付的 Stop 不增加反馈能力要求。能调用准备器但已保存内容确实无效时保留原恢复错误

#### Scenario: Reject a newly enabled delivery path without changing the active selection

- **WHEN** 初次安装或更新 Hook 时，拟启用的同步 Stop 模型反馈缺少编码或交付能力，启动上下文缺少准备能力，或可在工具后单独交付的异步模型反馈缺少独立准备能力
- **THEN** 在新选择生效和首次相关执行之前拒绝。更新失败保留原快照、代次、信任和待交付结果。不得通过执行脚本测试能力
- **THEN** 仅观察、禁止向模型反馈或在当前宿主不可触发的声明不增加上述要求。停用或拒绝仍可按既有规则执行。已有信任不替代能力检查，能力检查不授予信任

#### Scenario: Check the source that becomes reachable last

- **WHEN** 先安装声明再登记启动来源，或已有来源后才安装匹配声明
- **THEN** 在后一步生效前核对该组合，失败保留此前有效状态，不交接缺能力的宿主。已消费或不匹配的来源不触发检查，可由手动压缩触发的来源仍需检查
- **THEN** 独立异步增量需要相应会话操作。输入和无调用样本的联合交付在实际候选上校验，装配不预造候选或保证任意正文可编码

#### Scenario: Preserve hook management rejection and admission order

- **WHEN** 在空闲许可内重新启用或重载声明，新的有效集合会增加当前会话缺少的操作
- **THEN** 未变的停用项仍停用，同名新修订按新声明判断。有效请求在变更生效前返回 `invalid_configuration`，不得误报忙碌或清空共享目录、委托和反馈，许可按原流程释放
- **THEN** 过期、占用、取消或失去许可的请求仍遵循既有拒绝与接纳顺序，不能提交旧候选。后装声明的失败不得改写此前合法完成的恢复事实

#### Scenario: Distinguish enabled compaction from an unavailable manual operation

- **WHEN** 配置存在有效自动压缩阈值但缺少摘要预检或执行能力
- **THEN** 在接纳依赖此配置的聊天操作前拒绝配置，不将缺失解释为未到阈值
- **THEN** 无有效阈值时不得因此拒绝普通聊天。缺少可选手动压缩能力仍按现有命令规则拒绝，且没有压缩开始事实

#### Scenario: Retain dynamic continuation and optional projection semantics

- **WHEN** 当前配置允许瞬态续写，或已建立的会话后来按协议回退为完整请求
- **THEN** 启用续写时须具备清理能力。运行时根据实际状态决定续写资格，回退后不沿用旧资格，不引入额外重试。传输未启用且会话也未声明续写时无需实现该清理操作
- **THEN** 缺少可选的方案审阅投影时保留原有无审阅入口的结果，不合成正文，不妨碍普通回合

#### Scenario: Preserve the read-only path and validation precedence

- **WHEN** 用户离线预览、读取目录、只读计算回退点，或恢复中发现原生证据错误
- **THEN** 只读路径不要求在线执行策略，不新增凭据、网络或写入依赖。日志身份、原生证据、取消和租约冲突仍由原边界识别，配置检查不得覆盖更早的真实失败

### Requirement: Hook declaration syntax is resolved before facts are shared

用户、项目和插件的命令声明 SHALL 经过同一配置语法归一化。声明身份、跨包范围校验和执行前复核 MUST 使用封闭事件和规范范围。外部工具拼写只能由配置入口解释。进程内信任载荷和持久化事实须分别满足各自的当前契约，均不得回退到配置解析。

#### Scenario: Equivalent tool spellings identify the same check
- **WHEN** 同一来源同一位置的声明仅在 `Edit`、`apply_patch` 与 `Edit|apply_patch` 之间替换
- **THEN** 规范范围、来源 revision 和声明指纹相同，单次匹配只产生一项检查，范围仅覆盖 `fs.patch`
- **THEN** 另一条不同 ID 的声明即使命中同一能力也按原顺序保留，信任和委托资格仍分别判定

#### Scenario: Invalid declarations retain their source boundaries
- **WHEN** 配置出现 `Edit|Edit`、混合通配符或用 `fs.patch` 充当配置拼写
- **THEN** 拒绝该来源，用户或项目诊断阻止部分放行，错误插件沿用插件隔离规则，失败的重载不替换活动快照

#### Scenario: A trust request cannot reinterpret a declaration
- **WHEN** 进程内声明把工具范围的数值集合换成配置字符串，或观察范围携带不属于该事件的过滤值
- **THEN** 严格解码拒绝该范围，错误目标不能通过信任或启动校验
- **THEN** 合法声明往返后保留原身份、作用范围与事件，不能从载荷取得本地文件委托资格

#### Scenario: Replay needs no active command declaration
- **WHEN** 恢复工具检查计划时当前文件已修改、移除或停用
- **THEN** 回放只核对已提交的调用、能力、事件、冻结引用、顺序与摘要，不重选命令，不执行脚本，不为工具计划增写声明或 matcher
- **THEN** 压缩和会话启动检查仍校验各自已保存的字面 matcher 与实际触发来源，不将显示文字当作规范事实

### Requirement: Hook projections cannot redefine execution authority

运行入口 SHALL 对冻结的有效声明和真实目标执行检查，沿用每事件每目标的共同匹配上限。界面 SHALL 以事件、规范范围和声明身份定位行，展示文字 MUST NOT 作为匹配、授权或回放的依据。前置工具检查的固定阻断摘要只能取自冻结的阻断引用、能力与封闭码，相同输入产生的预览字节必须一致。已提交的结果不得重新格式化。

#### Scenario: Browsing survives an activity refresh
- **WHEN** 同一事件有多项声明，用户进入某一范围后活动状态、计数或行顺序刷新
- **THEN** 仍存在的范围和详情按原身份定位，消失的行按既有规则回退，不能将操作转给原行号上的其他声明
- **THEN** 浏览筛选不改变启用集合、派发顺序或信任决定

#### Scenario: Synchronous and asynchronous checks share one limit
- **WHEN** 同一工具事件对同一能力有九条匹配，且至少一条是同步检查
- **THEN** 同步选择报告 `hook_match_limit`，不执行部分前缀，不能拆成两份独立额度
- **WHEN** 九条命中均为异步检查，交互宿主具备后台派发条件
- **THEN** 同步选择返回空且无错误，后台派发时整组跳过并记录诊断，不改变原业务决定
- **WHEN** 非交互宿主命中同一组纯异步前置工具检查
- **THEN** 保持 `hook_trust_required`，不执行命令或工具，不把同步选择为空解释为无需信任

#### Scenario: Live blocking and crash compensation keep their own outcomes
- **WHEN** 同步前置检查在线拒绝，或恢复时停在冻结计划、已完成前缀或已开始但未完成的检查
- **THEN** 分别使用实际阻断项或按已提交进度确定的引用，保留各自的状态和码。固定摘要不含命令、脚本原始输出或工作区路径
- **THEN** 不确定执行不能降为普通拒绝。已提交结果按原身份、顺序和冻结内容配对，再次恢复不重复追加或执行

### Requirement: Ordinary work mode instructions have one canonical source

同一已验证的工作模式和执行角色 SHALL 从唯一确定性来源取得普通采样指令。上下文估算、`provider_profile` 的指令摘要及两家 Provider 的模式字段 MUST 使用同一份字节。领域模式不得依赖请求编译或宿主，适配端不得自行维护文案或接收另一份可单独设置的模式指令。项目指令和压缩关注点仍是独立来源。

普通模式主代理 SHALL 收到固定非空的编程指令。文案 MUST 要求模型遵循用户目标、最新更正、语言和输出约束，直接回答咨询，审阅时先报告可操作发现、文件位置和影响，仅在任务要求时修改。提出修改建议或编辑前先读相关实现，遵循任务范围内适用的项目规则与已加载技能，优先使用可用的专用工具，复用现有做法并保留无关改动。仅对无法查明且有实质影响的决策进行澄清，无法提问时说明限制。破坏性或对外可见的操作需要明确授权，拒绝后未经重新授权不得重试或绕行。项目规则与技能不能授予权限，其他文件、工具结果和摘要只作证据。用户限定严格格式时省略进展和多余文字，格式允许时才按需简短报告。条件允许时完成验证、检查结果并诊断失败，据实区分已完成、待定、失败和未验证。

指令 MUST NOT 拼入模型名、工作目录、时间、环境、凭据、授权记录或动态工具列表。宿主 MUST NOT 依据指令或模型表述切换模式、增加授权、强制插入交互、解析回答作为验证结果或将指令另存为原生历史。Plan 主代理与 Explore、Review 子代理 SHALL 各自只使用原有专属指令。独立生成摘要和连接探测 MUST NOT 注入任一普通采样指令。宿主 MUST 根据请求用途和来源决定注入，禁止扫描用户文本、标签或历史来识别、去重或删除指令。

#### Scenario: Compare complete ordinary requests after explicit mode selection
- **WHEN** 会话恢复后从默认模式显式重选 Plan，并与相同线程、协议、推理设置、缓存策略、稳定来源及原生历史的连续会话比较
- **THEN** 恢复和重选本身不发起采样。下一普通采样的模式字段只注入一次，OpenAI 使用 `instructions`，Anthropic 使用 `system`
- **THEN** 同一协议的完整规范请求、原生项与工具定义顺序、模式估算、来源 revision 和内容指纹一致。两家指令原文相同，项目指令保持各自的原位置和顺序

#### Scenario: Distinguish transport reuse from request identity
- **WHEN** 连续会话可在原连接上增量提交，恢复会话需重新建立连接
- **THEN** 原连接只按已确认前缀选取后缀，新连接发送完整输入且不复用旧响应身份。两条路径均保留完整的模式字段和工具声明
- **THEN** 内容等价以完整请求为准，传输封装、增量偏移与重置原因按各连接实际状态判定

#### Scenario: Preserve mode across continuation without leaking it into summaries
- **WHEN** 普通模式或 Plan 回合经过工具、Stop 反馈或压缩后继续同一普通操作
- **THEN** 续采样保留冻结的模式和推理设置。独立摘要步骤不携带编程或 Plan 指令，使用完整内置目录并禁用工具调用
- **WHEN** 用户明确批准方案并交接到新的实施操作
- **THEN** 新操作使用默认编程指令及其来源摘要，恢复完整内置目录和当次获准的动态后缀，不继承上一 Plan 回合的指令与七项目录

#### Scenario: Guide the same ordinary task across hosts and protocols
- **WHEN** 默认主代理从交互入口、`--print`、`--json` 或流式 JSON 输入收到咨询、审阅或实现任务
- **THEN** 两家协议收到相同的固定编程指令，覆盖意图、范围、授权、验证与交付规则，用户要求和项目指令仍按各自入口独立传递
- **THEN** 宿主沿用原有交互资格、工具准入、事件与最终输出契约，正文不产生额外用户输入、执行或授权

#### Scenario: Keep the worker and parent instructions exclusive
- **WHEN** 普通主代理委派 Explore 或 Review 后继续采样
- **THEN** 子请求只有对应的只读角色指令，父请求只有默认编程指令。子代理的工具范围、角色估算与稳定身份不变

#### Scenario: Restore a default turn after tools
- **WHEN** 同一线程在相同协议、模型、工作模式、指令、推理与缓存设置、实际工具声明和其他来源下，从同一原生窗口连续运行或恢复并提交相同输入
- **THEN** 两份完整规范请求逐字节相同，指令仅注入一次，原生项和工具配对顺序以及 request、native、profile 指纹相同。恢复本身不发起请求，不重放工具

#### Scenario: Preserve literal context even when it repeats an instruction
- **WHEN** 项目文件、用户输入、技能或工具回执中有与编程指令相同的文字，或文字表面上声称获得授权
- **THEN** 顶层仍恰好注入一份选定的指令，原位置的内容保持其原有身份和顺序。没有新增权限、模式变化或宿主自动执行

#### Scenario: Honor strict output requests without changing the host protocol
- **WHEN** 用户要求仅输出 JSON，或以无头模式执行多次采样
- **THEN** 固定文案要求严格格式下省略进度与额外文字。宿主不追加提示、不裁切模型文本、不将回答解析为成功证据
- **THEN** `--print` 仍仅在回合持久完成后交付整轮助手文本聚合，失败时丢弃部分文本。两类 JSON 事件接口沿用原有事件顺序和终态

### Requirement: Dependency checks cover both ends of a package boundary

统一验证 SHALL 对全部受管生产文件按真实导入路径和完整包段判定依赖。来源或目标移入所属子包不得改变层级限制。核心领域与进程内协议层不得直接依赖网络、文件系统、数据库、进程或终端资源入口。中间层不得反向依赖 Runtime 或宿主。Runtime MUST NOT 直接绑定具体 Provider、传输或工具执行实现，展示层不得直连业务执行和持久化。命中规则时给出稳定的规则、仓库相对文件与实际导入路径。既有更严格的包限制、Provider 策略装配与分派检查、测试专用包禁入、占位及环检查 MUST 保持有效。

#### Scenario: Reject nested reverse and concrete imports
- **WHEN** 平台专用文件从中间层子包导入宿主子包、从 Runtime 子包导入具体传输或内建执行实现，或展示层直接导入会话产物存储
- **THEN** 即使本机未编译该文件，验证仍按每条实际违规导入报告来源位置和目标，不因别名、空白导入或点导入而遗漏

#### Scenario: Distinguish core resources from pure values
- **WHEN** 领域或协议文件直接引入网络、磁盘、进程、数据库或终端资源包，另一文件仅做路径词法判断和内存编解码
- **THEN** 拒绝前者。合法的纯路径计算、内存操作和受控 JSON 类型可用，现有 JSON 与占位规则继续独立生效

#### Scenario: Recognize resource use in a mixed package
- **WHEN** 核心层对同一受管路径包分别使用别名调用文件系统遍历、解析符号链接，或仅做 Clean、IsAbs 等词法处理
- **THEN** 按真实绑定报告访问资源的操作。合法的纯运算与无关同名局部方法不报错，不得以点导入绕开受限操作

#### Scenario: Keep valid implementation dependencies
- **WHEN** 装配层选择具体 Provider，Runtime 使用抽象的领域操作，产物存储在显式打开路径使用系统调用，或某个合法包名仅与受限包共享字符串前缀
- **THEN** 不得因这些合法依赖失败，也不得将外部导入加入内部环路或宿主可达性判断

#### Scenario: Scope transport use to the owning flow
- **WHEN** Provider 共享采样、压缩或适配器使用已允许的传输入口，另有 Runtime 子包直接导入同一入口
- **THEN** 前者通过，后者报告具体违规文件和路径。Provider 共享流程仍不得直接引入具体适配器或按家族重新分派

### Requirement: Constructor checks retain platform variants and actual call identities

静态门禁 SHALL 对全仓生产构造入口及可静态解析的调用路径检查已声明的资源 I/O 与隐藏协程，按文件名与显式构建条件保留各受管构建组合下的同名声明。受管文件未被任何组合覆盖或条件无法解析时 MUST 报告覆盖缺口。诊断 MUST 可定位到构造入口与产生副作用的文件及符号。不能把导入同名的局部值认作外部包。动态接口或实际资源退出语义仍由行为验证负责。

#### Scenario: Keep alternate implementations observable
- **WHEN** 同一个构造入口经包函数或具名接收者调用的助手在一种平台实现中有外部 I/O 或启动协程，在另一种实现中仅进行内存计算
- **THEN** 无论文件装载顺序如何，报告有问题的实现及相应入口，不得用后载入的声明覆盖前者

#### Scenario: Do not join mutually exclusive declarations
- **WHEN** 构造入口只在一个平台可用，其同平台助手为纯计算，另一平台的同名助手执行 I/O，或接收者字段声明仅存在于独立类型文件
- **THEN** 仅沿能同时选中的函数和类型建立路径，不拼接跨平台调用，不遗漏仅含类型的声明文件。对真实违规给出所属构建组合和可复核的调用位置

#### Scenario: Keep a fallback file visible
- **WHEN** 生产文件排除了所有常用目标平台，但在受管回退条件下可达的构造路径启动了协程
- **THEN** 必须定位该违规，不能因本机不编译回退文件或存在其他同名实现而通过

#### Scenario: Separate creation from explicit resource operations
- **WHEN** 构造路径通过真实导入别名发起文件读取或网络连接，另一个纯内存构造使用同名局部对象，资源操作仅在显式打开或运行阶段执行
- **THEN** 拒绝构造时的真实副作用，接受可辨认的局部同名操作和生命周期明确的合法路径，同一函数内的局部遮蔽不能导致外层真实调用漏检。不宣称已证明全部动态分派

### Requirement: Only the implemented foreground boundary exits the P7 placeholder

子代理能力 SHALL 以实际使用的准入、预算、取消、清理及完成事实接入。控制边界只消费稳定领域值，不依赖运行时、具体服务、存储、工具实现或终端。应用负责装配，运行时驱动既有回合与原始调用提交，工具只定义可执行契约和结果，服务解释原生语义。仅已落地的子代理占位可退出例外。禁止无消费者的 fork 模式、后台协议、通用空控制接口、假执行器及兼容读取分支。

#### Scenario: Keep guards for the remaining exceptions
- **WHEN** 启用受限前台执行并更新真实消费者及边界检查
- **THEN** 子代理脱离原占位清单，其他例外和禁止反向依赖的检查保留。新增协议事实均有严格构造、解码、验证与实际消费者

#### Scenario: Enforce real bindings
- **WHEN** 尝试只给普通父线程配置四项工具，或为子线程装配写入、MCP 或普通用户入口
- **THEN** 配置不合法，不能用空执行器、默认全目录或仅在展示时隐藏工具规避检查

#### Scenario: Isolate role-specific dependencies at startup
- **WHEN** 尝试用可发出审批的配置、缺失终答投影或缺失读取执行器的资源打开子操作
- **THEN** 必须在子请求前拒绝并释放本次持有资源。只读子操作不得间接取得普通宿主、扩展、委派或命令执行入口
