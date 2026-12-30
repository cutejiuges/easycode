# EasyCode 总体架构设计

当前能力及平台证据见[当前能力清单](../roadmap/capability-status.md)。本文中的“后续目标”不代表已经暴露的 schema、事件或命令；当前行为契约以 [OpenSpec 主规格](../../openspec/specs/) 和代码为准。

## 当前契约与生命周期基线

WebSocket 由实例在连接退役前接收固定的关闭错误，公布单连接完成后才摘除。客户端关闭先封闭登记并取消所有条目，再关连接、等待原持有者退出。正常的对端关闭不掩盖缺少终态的流错误，也不污染后续会话。输出存储在发布前先确认数据文件同步和关闭，剩余资源的归还故障由同一 Store 在宿主关闭时报告。两者都不重试生成、重写工具结果或补发已交付的终态。接受会话交接后，来源关闭失败时退出并清理两侧，目标不会激活。

完整回放仅由 `ReplayPlan.HasRecoveryWork()` 汇总主回合和独立义务。预览另计尾修，历史选择另查切点及来源安全。App 在绑定 Stop 证据和修复尾部后接管 writer，按压缩、PostCompact、SessionStart、PromptSubmit、同步运行、普通中断的顺序处理适用项。工具或 Stop 交给 Runtime，异步终态最后逐项提交。接管前取消不启动工具补偿，接管后等到已接纳段退出再检查取消。恢复意图、已提交、持久化不明、维护及最终清理分别报告，拒绝目标时仍显示已保留的修改。初次启动在孤儿维护已改变目标目录后失败，即使目录同步尚未确认，也不再自动尝试其他目标。会话内交接在接受前仍可归还健康来源的许可，前提是候选清理已确认。打开输出存储失败时，宿主保留原业务分类并单独接收未移交资源的关闭失败。

`Runtime.blockExecution` 单向禁止新执行，writer 独立报告写入健康。工具组内部阶段控制唯一提交，交给回合的动作只可能是保留前缀、封存不确定、普通失败或继续。原生输出安装与通知成功后才算配对。已确认的不确定优先于迟到取消或预算耗尽，专用终态失败不再转普通失败重试。后台、权限或观察失败不能授权工具组补写。

控制循环在接纳输入、改名、压缩和设置变更前检查运行资格，保留查询、取消和退出路径。工具启动回执、宿主投影和执行器派发是不同步骤。已经接纳但交接时失去资格的工具仍派发一次并携带取消信号。同步 Hook 在启动事实及通知后复核资格，禁止启动时保留实际前缀。检查返回不确定时，先封锁新执行，再由原提交者依据该位置的证据处理收尾。

完整回放向 App 交付只读的 `InvocationHistory`。恢复及分支首次激活使用目标日志的实际前缀，独立 fresh 从空集合开始。Runtime 在该只读集合上叠加成功提交的调用身份。压缩和恢复收尾均不释放历史身份，重复调用的补偿不会再次申请身份。

`session.replay` 校验完整批次和可修复尾部后，按当前回合仍需完成的工作分流。未闭合的 Stop 优先。待配对调用或刚配对的工具输出交给工具恢复，工具后独立的异步上下文或追加输入保留该边界。已提交无调用样本、用量与异步续轮的三条记录后，若无新工具或 Stop 则按普通中断处理。`hadToolSample` 只用于压缩前置条件。

`ToolRecoveryPlan` 的未配对状态只携带尚待结算的调用。配对时先归纳本组全部工具结果和同步 Pre、Post 的不确定事实，再释放调用。已配对的计划只记录确定或不确定，不再允许编码输出。独立审批与异步运行不参与归因。下一批新样本重置本组结论，已有终态不重写。

目录只用元数据核对，离线预览另验证原生历史且不改日志。在线恢复在连续租约下先验证再修复。完成前置检查及同步审批结算后，App 为普通中断补一次 `session_interrupted`，Runtime 负责工具或 Stop 补偿。独立异步运行最后结算，已有回合终态不得因后续记录再次打开。

当前十一项内置工具包括 Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question、TaskProgress 和 Agent。结构化问题和回答的不可变值位于 `protocol/question_values.go`，tool 使用类型别名组合 Invocation/Result，避免 protocol 反向依赖 tool。Provider 只处理各自原生 wire；Runtime 拥有等待与回答接收；TUI 仅编辑草稿和提交 typed 控制命令。恢复时 app 按原生提交 seq 把已验证的 ready/result 绑定为纯内存 RestoreRecord 事实，两家在安装历史前核对完整题目及冻结输出一致，防止两套事实各自合法却彼此不同。

`Exclusive()` 是有序调度屏障，`RequiresApproval()` 只对 Patch/Write/Exec 为真。Question 在 started Sync 后发布 `user_question_requested`；回答通过 `resolve_user_question` 接收前验证完整 Session/Provider 编码和预算，result Sync 后才发布 `user_question_resolved`。不可变 `ToolOutputPreflight` 只持有单项原生调用快照，不在控制 owner 上访问活动 Conversation。取消接收后的回答义务由既有 turn worker 完成，关闭仍等待同一个 owner。

命令输出存储位于 `internal/session/artifact`；Runtime 在 durable result 后授权引用并更新工具事实投影，app 装配 typed 宿主查询，TUI 不读文件。ReadArtifact 的命令预览与保存前缀分离；保存文件缺失不影响 Provider 原生恢复。预算、目录隔离和 owner 细节见 [ADR-0005](adr/0005-private-command-output-and-host-queries.md) 与 [Tool 输出存储](tool-system.md#命令输出存储与查询)。

Session/native/checkpoint envelope 均不含格式版本字段；headless JSONL 独立使用外部 v1，不得类推到内部持久化。prepared sample/tool outputs 仅提供显式 finalize/discard 构造器，回调完成后才能报告 finalized。

`internal/codec` 从固定 Sonic 配置值编码，不读取可替换的第三方默认 codec。封闭 JSON 对象拒绝重复键、大小写别名、未知字段、尾随内容和有损 Unicode。工具缺省参数保留默认值，显式 null 失败；持久化 record 按 json 标签要求非 omitempty 字段存在，标量与对象不接受 null，当前 nil 集合仍允许编码为 null。自定义联合 decoder 负责分支字段；Provider opaque 原生项保留独立扩展规则和原始字节。

TUI 调用 `ChatSession.StartInteractive` 注册交互宿主，再与一次性 headless 共用 `ChatSession.Start` 启动 AgentLoop。stream-json 由 StreamRunner 启动同一 AgentLoop 内核，在返回前完成 join。宿主退出先停止投递、排空控制输出并等待 worker、loop、dispatcher，应用随后关闭 Provider 的活动及空闲连接，再释放 writer、workspace、repository。等待超时保留错误，transport 取消登记的活动请求，由 SSE owner 关闭实际 body。lease 保留至最终清理完成。重复资源关闭等待同一个完成信号并保留最终错误。

Runtime 的有序调度、实例审批状态和独占执行骨架分别位于 `tool_scheduler.go`、`approval.go`、`exclusive.go`。骨架持有强类型策略，统一 started 接收、结果关联验证与 durable 收口；各工具保留候选、安全和展示规则。架构守卫覆盖 tool 核心 API、codec 越界及构造器可解析调用链；动态接口与第三方实现另由边界生命周期测试验证。

> 状态：持续演进
> 更新时间：2026-12-16
> 适用范围：EasyCode CLI、Agent Runtime、Provider、工具、扩展系统、会话存储和 TUI

## 1. 背景与目标

EasyCode 是一个本地优先的 coding agent。产品体验主要参考 Claude Code，同时保留 OpenAI/Codex 模式下的原生能力。

首要使用方式是由用户提供 `base_url`、`api_key` 和模型名称。项目不实现 Claude Code 或 Codex 的账号登录、OAuth、订阅校验等鉴权体系。

本设计的核心目标如下：

1. 同时完整支持 Anthropic Messages 和 OpenAI Responses 两种协议家族。
2. 保持 provider 原生语义，不能为了统一接口丢失 thinking signature、encrypted reasoning、message phase 或工具流式信息。
3. 将 prompt cache 命中率作为一级架构目标，保证请求前缀稳定、缓存失效可解释、可观测、可回归测试。
4. 产品交互尽量对齐 Claude Code，包括 REPL、流式输出、工具展示、权限确认、diff、session、skills、plugins、hooks 和 subagent。
5. 内核采用清晰的模块边界，避免上帝类、上帝包、循环依赖和 provider 逻辑泄漏。
6. 支持 headless、TUI 及未来 IDE/app-server 等不同宿主，而不复制 Agent 核心逻辑。

## 2. 参考实现与使用原则

### 2.1 Claude Code

参考目录：`../claude-code-sourcemap`

- 当前快照由 `@anthropic-ai/claude-code@2.1.88` sourcemap 还原，并非官方完整源码。
- 主要用于参考产品能力、交互行为、Anthropic Messages 处理、hooks/plugins/skills、session 和 TUI 体验。
- 不应假设还原后的文件组织、重复代码或内部实验功能都是应当照搬的架构。

### 2.2 Codex

参考目录：`../codex`

- 交互帮助调研核对的本地快照为 `48056df0e4609ead93c7224c0a0d15f8aa107ecb`，此前命令/Skill 补全调研使用 `6f8bf683cee83ed4d580a2e106b587d8451db936`。
- 主要用于参考 Rust workspace、Responses API、事件协议、工具执行、权限与 sandbox、session rollout、subagent control、Ratatui 和可观测性设计。
- Codex 当前只支持 Responses wire，不能直接作为 Anthropic provider 抽象。

### 2.3 取舍原则

- 产品体验优先参考 Claude Code。
- 内核分层、协议边界和安全执行优先吸收 Codex 的设计。
- 不复制任何一方的账号登录体系。
- 不为“代码统一”牺牲 provider 原生能力或缓存稳定性。
- 参考工程默认只读，EasyCode 不依赖其源码参与构建。

## 3. 架构原则

### 3.1 模板化生命周期，差异化 Provider Kernel

Runtime 负责 turn 生命周期、工具调度、权限、Hooks、Session 提交和 UI 事件。Provider 共享请求准备、采样、摘要、原生历史窗口与回放流程，具体适配器负责 wire 编解码、原生归并、推理数据、工具配对和缓存策略。

不使用“统一扁平 Message + 薄 Adapter”作为核心模型。薄 adapter 无法正确承载：

- Anthropic `thinking`、`signature`、`redacted_thinking`。
- OpenAI reasoning summary、raw reasoning、`encrypted_content`。
- OpenAI `commentary` / `final_answer` phase。
- Anthropic JSON tool input 与 OpenAI freeform/custom tool input 的流式差异。
- Anthropic 显式 cache breakpoint 与 OpenAI prompt cache/incremental response 的差异。

### 3.2 原生数据与共享语义双轨并存

- Provider-native item 用于精确续写、恢复、缓存和协议回放。
- Runtime semantic event 用于 TUI、headless 输出、日志和外部宿主。
- UI 不直接依赖 provider SDK 类型。
- 下一次模型请求不能通过 UI event 反向重建。

### 3.3 缓存优先

所有可能进入请求前缀的内容都必须具有稳定顺序、稳定序列化和明确失效规则。缓存是 ContextPlanner、ToolCatalog、SkillCatalog、插件来源快照和 Provider Kernel 的共同约束。

### 3.4 事件驱动，副作用集中

- Agent Runtime 通过显式 command 接收输入，通过 RuntimeEvent 输出状态。
- [普通正文](../../internal/protocol/payload.go)只在标准构造成功且输入为合法 UTF-8 时携带私有值。解码时核对种类和全部编码字节，独立构造或改写后按当前字节严格读取。Provider 语义事件和[回合控制项](../../internal/protocol/control.go)接纳与交付正文时通过 [Event.Clone](../../internal/protocol/event.go) 隔离可写载荷，副本只保留与当前种类和字节匹配的私有值。每层继续验证身份、时序和归属，推理、终态、原生提交与外部 JSONL 保持独立。
- 文件、进程、网络、session、日志等副作用由边界模块执行。
- Context 规划、权限判断、事件归并和缓存指纹计算尽量保持纯函数。

### 3.5 依赖单向流动

底层 domain/protocol 不依赖 provider、TUI、存储或具体工具。上层可以组合下层，禁止反向引用和循环依赖。

### 3.6 安全默认值

- API key 默认从环境变量读取，日志必须脱敏。
- 用户、项目和原生插件的命令均逐项信任。工具审批、用户级文件代批委托与命令信任独立。插件只能贡献声明和静态技能。
- 有副作用工具必须经过权限策略和 sandbox capability。P3 只要求 capability flag 和当前开发平台的最小实现，其他平台可以安全降级并明确报告；完整跨平台 sandbox 放到 P8 发布强化。
- 网络流重试不得导致工具重复执行。

## 4. 总体架构

```text
                     CLI / app lifecycle
                              |
                       SessionService
                              |
               ChatSession / AgentLoop / TurnRuntime
                     /        |          \
                    /         |           \
       Anthropic Kernel   RuntimeEvent   OpenAI Kernel
       Messages/native        |          Responses/native
                              |
                    +---------+----------+
                    |                    |
              TUI Projection      Headless Projection
                    |                    |
            Bubble Tea views      text / JSONL v1

TurnRuntime -- durable records --> append-only Session JSONL
TurnRuntime -- durable tool loop --> ToolScheduler / Policy / Executor
```

应用在取得启动工作目录后、打开 Session/Catalog/Provider 资源前，通过 `context/projectinstructions` 执行一次 descriptor-bound 发现。Loader 以最近 `.git` 为边界，从项目根到启动目录逐层选择 `AGENTS.md`，仅在同层主文件不存在时回退 `CLAUDE.md`，并生成只含项目根相对来源的有界不可变快照。应用默认模型可见预算为 32 KiB，构造器硬上限为 4 MiB；零值、负值和超限配置均在文件读取与预分配前拒绝。活动进程不热更新；resume/continue 使用新进程当前启动目录重新发现的快照，不读取 Session `creation_cwd` 中的旧规则。

Runtime 构造时深拷贝该快照，并在每轮把同一值分别交给 ContextPlanner 与 Provider RequestCompiler。两家 Provider 都在全部 committed native history 和当前真实用户输入之前生成一个临时 user context item/message；它不进入 `PreparedSample`、native history、`SemanticHistoryView`、RuntimeEvent 或 Session JSONL。

### 4.1 建议的 Go Module 结构

下列结构同时包含当前实现与目标边界。默认工具目录包括十一项能力。子代理支持前台只读执行和单项手动转后台。telemetry 仍保留 P8 的结构化 TODO。

```text
cmd/
  easycode/                 可执行程序入口
internal/
  app/                      依赖装配和应用生命周期
  codec/                    无内部依赖的统一 JSON/canonical 编解码基础设施
  headless/                 prompt 解析、一次性/流式 JSONL v1 投影与 stream transport
  domain/                   核心 ID、值对象、错误和领域语义
  protocol/                 进程内 Command 与 RuntimeEvent
  runtime/                  session、turn loop、队列、取消和恢复协调
  provider/                 ProviderKernel 契约和能力模型
    transport/              Resty HTTP/SSE 与可选 WebSocket 公共传输
    anthropic/              Anthropic Messages 实现
    openai/                 OpenAI Responses 实现
  tool/                     当前强类型输入、Facade、Executor、Policy 与 ResultCodec
    builtin/                文件、搜索和命令执行边界
  context/                  上下文分层、token budget、compact、cache plan
  session/                  JSONL、artifact、根线程和分支的创建与恢复
    catalog/                可重建 Catalog 快照 与前台 reconciliation
  executor/process/         Exec/Hook 共用进程生命周期
  extension/                本地 Skills、显式 Plugin 贡献、17 种命令 Hook、macOS 本地 stdio MCP
  subagent/                 委派名额、交接与单项取消仲裁、两层 token 预算
  tui/                      Bubble Tea、输入、消息 view、overlay 和 diff
  telemetry/                P8 目标：slog、redaction、metrics 和 diagnostics
pkg/                        仅放需要对外稳定复用的 API，默认保持为空
```

实际初始化时可以合并尚未形成独立边界的小 package，但不得创建长期承载所有杂项的 `common`、`utils` 或超级 `core` 包。Go 的 `internal/` 用来强制实现边界；只有确认需要供外部程序复用的稳定 API 才能进入 `pkg/`。

### 4.2 依赖方向

```text
domain <- protocol
domain <- provider <- provider/anthropic
                   <- provider/openai
domain <- tool <- tool/builtin
domain <- context <- provider （普通采样的模式指令）
domain <- session
domain <- extension
domain <- subagent

runtime  -> protocol + providers + tools + context + session + extensions + subagents
tui      -> protocol + ChatSession interface
headless -> domain + fault + protocol + ChatSession interface
app      -> runtime + tui + headless
cmd      -> app
```

当前依赖方向为 `domain/protocol <- provider|tool|context|session|extension|subagent <- runtime <- app/tui/headless/cmd`。Skill/Hook 已有真实消费者，宿主显式 Load 后注入 Runtime；共享 `executor/process` 与 `extension/localfile` 不依赖业务层。app 将插件的技能与命令声明分别装配给 Skill 和 Hook，Runtime/Provider/Session 不依赖插件 loader；telemetry 尚未接入。TUI/headless 通过宿主接口通信，不直接导入 Runtime 实现。

禁止：

- provider 依赖 TUI。
- ToolExecutor 依赖 Bubble Tea model/view。
- session 存储反向调用 runtime。
- domain 引入 HTTP、数据库或终端库。
- 通过全局单例绕过依赖边界。

### 4.3 技术选型基线

首版采用单一 Go 技术栈，避免为了拆分 TUI/内核过早引入跨进程协议：

| 领域 | 首选方案 | 选择原因 |
|---|---|---|
| 语言与运行时 | Go 1.24+、goroutine、channel、context | 单二进制、并发模型直接、跨平台工具链成熟 |
| HTTP/SSE | `resty.dev/v3` + 内部 SSE frame parser | Resty 负责 HTTP 与 raw body，内部 parser 固定 frame 上限、chunk、取消和 idle 语义 |
| 序列化 | `github.com/bytedance/sonic` | 高性能 JSON，统一 request、wire、JSONL 和 canonical 编码入口 |
| Schema | 强类型 ToolSchema + 稳定 canonicalizer | 控制工具 schema 顺序和缓存字节，避免反射输出漂移 |
| CLI | 标准库 `flag` 起步，复杂子命令出现后再评估 Cobra | 首版减少依赖和空壳命令层 |
| TUI | `github.com/charmbracelet/bubbletea` | Elm 风格状态更新适合 RuntimeEvent projection 和可测试交互 |
| 日志 | 标准库 `log/slog` | 结构化字段、分组、handler 和敏感字段过滤 |
| ID | UUID v7 实现 | 全局唯一且大致按时间有序 |
| Secret | 自定义不可打印值对象 | 防止 String/GoString/日志意外泄漏 |
| 文件监听 | 后续选择，当前未引入 | Skills 和插件绑定在启动时冻结。命令声明支持显式重载，未监听文件变化 |
| Golden/Snapshot | 标准库 testing + `testdata` golden files | 避免测试依赖过重，便于审阅 wire 差异 |

Resty v3 当前使用 `resty.dev/v3` 导入路径；在项目初始化时最新可用版本为 `v3.0.0-rc.4`，升级到稳定版前必须重新运行 provider/SSE 契约测试。Streaming 请求使用 Resty raw body，不使用 RC `SSESource` 作为工程契约；`internal/provider/transport` 自行处理 LF/CRLF、任意 chunk、UTF-8 边界、4 MiB 默认 event 上限、取消和 idle watchdog。Sonic 与 Resty 的自动 JSON 行为不得混用：只有无内部依赖的 `internal/codec` 可以直接导入 Sonic，并由其统一提供 map key 排序、字符串校验、严格解码与 canonical JSON；domain/protocol 可依赖该基础设施包，Provider 与 Session 通过它生成确定字节后再交给 Resty 或存储边界。

Sonic 在 amd64/arm64 之外会使用 fallback 实现。单二进制发布仍以兼容性矩阵和跨平台 golden/test 为准，不得假设所有架构都拥有相同的 SIMD 性能；P8 发布强化必须记录该差异及基准结果。

Provider HTTP 层不直接依赖官方模型 SDK。原因是 EasyCode 需要支持任意兼容 `base_url`、自定义 header、精确 SSE 状态机、opaque 字段保留和请求字节稳定性。若未来使用官方 SDK，只能将其封装在 provider 边界内，并通过同一套 golden/cache 测试证明行为等价。

首版 CLI、TUI 和 runtime 在同一进程内通过 channel/接口通信。只有 IDE、远程工作区或多客户端需求实际出现后，才引入 app-server/JSON-RPC，届时复用现有 protocol，而不是重新定义业务模型。

## 5. Provider Kernel

### 5.1 模板方法边界

共享 Runtime 的当前采样流程：

1. AgentLoop 按 FIFO/strict-next 领取用户输入，冻结独立 InputID。
2. 先对已领取输入完成适用的 UserPromptSubmit，仅用通过项准备输入候选、上下文预算及阈值摘要。摘要请求前完成 PreCompact 门禁，新窗口成功保存后依序收口 PostCompact 和适用的 SessionStart，再提交待处理输入。输入 batch 成功 Sync 后 finalize。
3. 由当前 ContextPlan 和 Provider 策略编译原生请求及缓存证据。
4. Provider 在私有 reducer 中归并原生条目。Runtime 消费语义事件和唯一终态，验证完整 PreparedSample。
5. 原子提交 native sample、usage 与 ready calls、适用的 Stop 计划或最终 terminal，成功后 finalize。
6. 工具按只读批次/exclusive 屏障执行；三项 mutation 先过适用 PreToolUse 门禁和 PostToolUse 独立信任，再候选/普通批准；Question 单独等待回答。
7. 按 call index 冻结并 Sync results，提交各 Provider 匹配的原生 outputs。
8. outputs 完整后开放同轮输入安全点，对新领取的真实输入执行适用的 UserPromptSubmit，继续下一 sample 或结束 turn。
9. 发布已提交的 usage、context/cache 与 transcript 投影；关闭仍等待唯一 owner。

适用的 Stop 检查在无工具调用的答复已保存之后、回合收口之前执行。Stop 续轮中，UserPromptSubmit 检查新领取的真实纠正，冻结反馈按已有续轮交付契约处理。

同一 Conversation 的采样、摘要、原生提交准备和连接重置共用一个准入边界。活动流及未收口的准备提交分别持有所有权。新操作只有在两者都完成时才能接纳。普通请求、摘要预检与来源证据各从一次捕获的已提交窗口派生。摘要真正打开 transport 前再次核对来源，过期预检立即拒绝。

Provider Kernel 不是单个庞大 interface，而是以下策略的组合：

```text
ProviderKernel
  RequestCompiler
  StreamReducer
  NativeHistory
  ToolWireCodec
  ReasoningPolicy
  CachePlanner
  CompactionCodec
  UsageParser
  HistoryProjector
```

App 在同一装配边界按已验证的 family/wire 选择在线工厂和离线读取器。在线工厂用显式 ThreadID 创建或恢复会话，各会话独占可变历史及续写状态。离线预览使用 journal 身份和相同协议的只读策略，无需在线凭据。

App 先核对实际会话与工厂、日志的协议身份，再把同一会话及其缓存、自动压缩策略交给 [BindConversation](../../internal/runtime/provider_operations.go)。`Runtime` 只接收完成的绑定。缓存策略必须匹配实际会话的协议族。流式、输入编码及准备、完整目录的 wire 能力、输出预检与提交必须齐备。策略不匹配或缺少已启用路径需要的操作时返回 `invalid_configuration`。有效的自动阈值要求压缩内核，响应续写要求能清理续写状态。工具需求与真实 Facade 共用能力枚举和传输映射，保留手动压缩拒绝和可选的方案投影。

宿主还需要同一会话的展示投影。检查位于建根前、暂存目标同步和发布前，以及恢复完成原生校验与义务判定后、修复和接管前。只有已决定且待交付的 Stop 反馈额外要求交付操作。新 Hook 在恢复后独立检查，按交互、可用性、有效声明和未消费来源判断模型反馈需要的操作。重载和启用在空闲许可内预检，控制循环复核后发布。拒绝保留当前代次、授权及待交付项。

OpenAI 回退后的增量能力按实际会话状态查询。缓存诊断使用实际 wire，Context 从当前推理设置读取输出预算。

`internal/provider` 按 Go 组合式 Template Method 共享原生历史窗口、准备与一次性提交或丢弃、有序回放。两个适配器以各自的强类型条目接入，并负责原生编码、reducer、工具配对、计量、缓存和 transport 策略。未知扩展使用受控 opaque 数据。两家的普通采样和独立摘要分别共用流驱动，两类操作复用排空清理，各自保留终态、事件和提交边界。Runtime 负责业务预算、队列、审批、Hooks 和 durable 提交，App 与 Session 负责验证、lease 和 writer 接管。[Provider 共享职责规格](../../openspec/specs/architecture/single-current-contract/spec.md)

### 5.2 Provider 能力模型

不能仅凭 `family = "openai"` 假设服务商具备所有能力。每个 provider profile 需要声明或探测：

- streaming
- reasoning summary/raw/encrypted
- thinking signature
- function tools
- custom/freeform tools
- parallel tool calls
- strict schema
- prompt cache control
- prompt cache key
- previous response incremental
- image/audio input
- server tools
- remote compaction
- usage/cached token reporting

能力只声明当前已完成且本实例启用的路径，不推断任意 endpoint 支持；显式推理参数被拒绝时返回安全错误，不自动删字段、降低强度或重发。当前两个 Provider reducer 已把完成响应的原始 usage 保存在各自 native payload 中，并投影为共享的 `input_uncached`、`cache_read`、`cache_write`、`output`、`reasoning_output` 五项三态指标；缺失字段保持 unknown，Provider 不存在的独立概念才使用 not-applicable。

### 5.2.1 启动约束与操作捕获的推理控制

`internal/domain/inference_settings.go` 提供私有字段的不可变 thinking 联合和双 Provider InferenceSettings。config 在单目标或各命名项的 JSON 边界严格解码推理字段，确定有效 family 后验证，再由 app 将同一值装配给 Provider、profile 和 TUI；没有配置热读、额外 goroutine 或可执行空策略。普通输出上限与窗口预留、独立摘要上限分别校验。Anthropic 原先的独立输出配置已替换，不保留双真源。

Anthropic 编译 thinking/type/budget/display 及独立 output_config.effort，display 仅支持 adaptive/enabled 的 summarized/omitted；OpenAI 编译独立可省略的 reasoning.effort/summary。默认不发送推理字段；普通 Anthropic 缺省上限 4096，OpenAI 缺省不发上限。ReasoningSummary 只在显式 OpenAI summary 的本地完整路径启用时为 true，Anthropic 和 RawReasoning 仍为 false，不代表已探测 endpoint。

预检和执行复用请求来源选取及编译流程，原生计划产生 body、非输入 properties、输入 fingerprint 和 receipt。Anthropic 逻辑输入 hash 排除 cache marker，两家逻辑输入均包含临时项目/Skill 及摘要指导。窗口来源 digest 与逻辑输入 hash 分开，WebSocket 的 full/incremental 为完整逻辑 body 的传输派生，receipt 使用完整逻辑请求。执行前核对摘要预检来源，失败不安装普通 baseline，完成 Sync 后才建立 compacted boundary。

手动和自动摘要保留操作捕获的 thinking/display/effort/summary，只改 tool choice none、独立输出额度及摘要指导。manual budget 必须严格小于摘要上限，否则 Provider CompactionBudgetExceeded 映射既有 Runtime compaction_budget_exceeded，在 started/网络前拒绝。自动路径使用既有来源抑制/预算收口；工具结果 durable 不构成远端 assistant turn 结束或切换推理模式的许可。

profile 的 request_policy 只记录实际非默认普通 wire 设置；默认 canonical bytes/revision 不变，显式 Anthropic 4096 与缺省等价，显式 disabled 与省略不同。非默认 source revision 内容派生；UI 来源标签、配置路径、usage 与动态 identity 不进入指纹。所有模式、省略行为和输出边界见 [配置规格](../../openspec/specs/config/json-file/spec.md)和 [Provider 推理控制规格](../../openspec/specs/provider/reasoning-control/spec.md)。

`internal/domain/effort.go` 的 reset/auto/value 仅派生 effort，`internal/context/inference.go` 共享启动及运行中组合校验并保留输出额度原始来源。现有 AgentLoop owner 持有最新选择与 uint64 进程序号，接收前完成候选、结果和有界观测编码校验，交换后 context 观测失败独立处理；不增加设置 writer 或控制 goroutine。每个 turn 在 worker 启动前捕获完整 ProviderProfile，独立摘要在预检接纳时捕获。所有候选、工具、Stop 续轮和自动摘要都使用本次 `operation.profile`。活动查询只读取已发布数值，空闲时按最新选择规划。

`provider.NewSamplingInput` 必须携带有效 InferenceSettings，双 Kernel 的 body/properties/evidence/receipt 全部读取输入，不回读启动配置作为请求 fallback。仅实际 wire 属性改变才改变 profile 和请求身份；source/selection_revision 不进入 Provider、Session 或缓存。WebSocket 按既有属性比较选择 full/incremental，失败、取消、独立摘要和重连保留既有 reset 生命周期，不实现 configuration_update/pin 路径。

`protocol.EffortSnapshotPayload` 描述所选与捕获，active 仅允许 turn_starting/request_id、durable turn/turn_id 或 manual_compaction/compaction_id，各自具有 phase、cancel_requested 和捕获序号；turn_starting 不能表示自动摘要，同一选择序号的捕获值必须与所选值相同。terminal 到达后直到 join 仍保留 finishing。内部 ContextSnapshotPayload 组合 ContextMetricsPayload 与必需 effort，headless 只向既有 context.snapshot 投影数值；新 effort.snapshot 使用显式安全 DTO。TUI 只缓存所选值、来源和选择序号三项权威水位，用 request/generation/操作世代隔离草稿及反馈，不缓存活动身份和窗口数值；短通知不拥有 overlay 焦点。重启新 owner 和新 UI 从序号 0 重新建立观察，native/checkpoint/current journal 结构均不变。

普通 turn 和独立摘要共用 worker 的失败/取消收口；已接纳的摘要即使在 started 的首次 Sync 前取消，也必须先清除旧 continuation，再完成 worker join。操作 profile 在资源清理后恢复启动基础值，最新选择始终由控制 owner 独立持有。跨宿主的裸 slash 保留名由 `domain.IsReservedSkillSlashName` 同时供 Skill 解析和 TUI 使用。`$effort`、`/skills` 选中同名项仍通过真实 Skill 路径。聊天布局由 `internal/tui/chat_space.go` 统一预算状态、队列、通知与 composer 行数；队列只裁剪展示并保持 FIFO 头可见，输入区优先，最终宽度和高度受物理窗口约束。

Anthropic 从最终 message_delta 的 output_tokens_details.thinking_tokens 归并计量：明确零/正值为 known，缺失为 unknown，不从 display/正文/预算推断；已观测值不被缺失擦除。总 output 已包含 thinking，双方 known 时验证 thinking<=output，只有 thinking 时保留独立 known 与 output unknown。raw usage 当前结构必须含 thinking_tokens 的 known/value 状态，sample、checkpoint generation 和失败 provenance 使用同一严格 codec；恢复在 repair 前交叉核对 normalized sample usage，不提供旧四字段 reader、版本标记或迁移。outer Session/checkpoint、Catalog 元数据、OpenAI native 和 headless 外部字段保持。

两家 reducer 在任何事件归并或终态接纳前复用固定 `codec.ValidateJSON` 校验完整帧，拒绝任意对象层级的重复成员、尾随内容和有损 Unicode；不能让后值覆盖非法 usage、总量关系或响应 ID。类型解码与原有受控未知扩展处理随后执行，合法扩展保持可用；不同合法 delta 的明确零可更新旧 thinking 正值，缺失不擦除。修复不增加 owner、goroutine、公共接口或 native 格式。当前关键回归为两家 `usage_validation_regression_test.go`、`reasoning_restore_test.go` 与 `internal/app/reasoning_usage_restore_test.go`，验证计量拒绝、固定 bytes 恢复及请求等价；已精简的历史 CLI/异常流矩阵结论见[全面回归](../../openspec/changes/archive/2026-11-11-add-provider-reasoning-controls/regression-2026-11-11.md)。

`/context` 从应用装配的冻结值显示 thinking/display/summary/输出额度的 explicit/default/未发送来源，effort 则使用 owner 的当前及后续选择；面板以本地有界滚动呈现，动态窗口仍取 committed snapshot。内部 ContextSnapshotPayload 必须包含 effort，既有外部 context.snapshot 仍只投影数值，真实正文与 usage 继续使用现有观测。阅读、缩放、Ctrl+O 和查询不发起采样或改变策略。Darwin PTY 入口为 `scripts/reasoning-controls-smoke.py` 和 `scripts/effort-smoke.py`，其他平台的真实终端矩阵不由此推定。

### 5.3 Wire 范围

首版完整支持，且 P1 实现顺序优先 OpenAI Responses：

- `family = "anthropic", wire = "messages"`
- `family = "openai", wire = "responses"`

首版不支持 `wire = "chat_completions"`。因此，只有 Chat Completions 的国产生态、本地模型和第三方兼容网关在 v1 中不可用；`base_url + api_key` 只表示连接方式，不代表 endpoint 支持任意 OpenAI wire。未来增加 Chat Completions 时必须拥有独立 RequestCompiler、StreamReducer、NativeHistory、ToolWireCodec、UsageParser、HistoryProjector 和 fixture，不得由 Responses adapter 隐式降级。详见 [ADR-0004](adr/0004-openai-responses-first-wire-scope.md)。

### 5.4 命名配置与恢复边界

[配置加载](../../internal/config/config.go)只打开选定的文件。单目标按原有四项环境变量逐字段覆盖。命名文件先验证全目录结构、独立约束和文件权限，再按 `--profile`、`EASYCODE_PROFILE`、`default_profile` 的顺序选中完整声明。选定项无效即失败。协议和地址通过后才解析本项的专用凭据引用。启动、离线诊断和显式探测复用该流程，探测提示与实际请求共享本次结果。

[目录](../../internal/config/profiles.go)保留在宿主。TUI 接收受限展示行，按名称请求准备。交接 worker 为每个候选冻结一份目标配置，Provider、上下文窗口、推理、缓存和传输从同一目标装配。只有激活才替换当前目标。后续新建、恢复、普通分支、回溯及 effort 重置使用该实例的设置。配置名和来源仅进入本地界面，不加入原生历史或缓存前缀。

[服务标识](../../internal/config/config.go)取实际 HTTP API 前缀去除字面尾斜杠后的 SHA-256，保留端口和转义路径，在 WebSocket 协议转换前计算。该摘要允许同址改名或轮换密钥，无法区分共用前缀的账号或租户。恢复还要求 family、wire、模型和当前线程段的服务标识精确匹配。选择其他命名配置始终可以新建空白会话。同协议、同模型换址可另行授权复制原生历史。Responses 与 Messages 之间只提供[跨协议摘要分支](#跨协议摘要分支)，即使共用 API 前缀也须授权。相同协议下更换模型不能携带历史。

### 5.5 HistoryProjector 与语义视图

双轨历史需要一个明确的共享接缝，但不能退回统一消息模型。每个 Provider 实现自己的 `HistoryProjector`，将 native history 单向投影为只读的 `SemanticHistoryView`：

```text
Provider-native history
          |
   HistoryProjector
          |
  SemanticHistoryView
   |      |      |      |
 token  resume  hooks  subagent
 estimate render text   result
```

投影视图可以表达用户/assistant 文本、可展示的 reasoning summary、工具调用与结果摘要、phase 和完成状态；不得包含可用于伪造续写的 signature、encrypted content 或 Provider wire 请求字段。以下共享消费者必须使用它：

- token 预算和估算器；
- resume/history UI 回放；
- Stop hook 所需的最后 assistant 文本；
- Subagent completion envelope 的正文抽取。

RequestCompiler、NativeHistory、Session 事实源和 Provider resume 使用 native history。各家按原生规则提供单向投影，共享层复用同义的窗口遍历和采样定位。Golden fixture 核对 live stream 与 replay 的可见语义。[ADR-0002](adr/0002-provider-native-history-and-semantic-projection.md)

### 5.6 Durable native commit 接缝

当前文本会话使用两阶段提交。Provider 在成功终态生成同时携带 opaque `NativeCommitEnvelope` 与 normalized `SampleUsage` 的 `PreparedSample`，不立即修改 committed native history。Runtime 重新验证两者，将 `[provider_native_commit(sample), sample_usage, turn_completed]` 作为同一 JSONL batch 写入并执行 `Sync`，随后调用一次性 finalizer，最后才发布携带聚合 turn usage 的成功终态。持久化失败会 poison 当前 Runtime，未 finalize 的 staging 不得进入下一请求。

OpenAI 当前 native payload 保存用户 Responses item、有序 output items 和原始 usage。Anthropic 当前 native payload 保存 user/assistant message、最终 metadata 和原始 usage。两者都显式保留 known/unknown 状态，归一化结果由独立 `sample_usage` 保存。在线恢复和离线预览均在校验 Session 关联与 Provider 身份后，将相邻的普通 sample 计量交给绑定的原生 reader 对账。五项指标的状态和值必须一致，任一矛盾都在 repair、writer 接管与本地补偿之前拒绝。独立摘要按其来源证据校验。共享回放按原顺序把 commit 交给对应原生 decoder，通过增量历史时序状态复用已验证前缀，在现有检查点报告首错。恢复整体通过后才安装历史，包括 checkpoint 覆盖的旧提交。

每次恢复或预览按 checkpoint 复用已校验的原生证据。回放安装替换条目，计量与摘要详情复用同一份结果。Session 按成功工具结果的真实序号归约任务状态，在摘要开始处捕获来源，在线与离线各自保持原有错误阶段。调用方的取消信号贯通原生记录和计量校验，在记录之间停止恢复并释放 lease。

跨协议时，[Responses](../../internal/provider/openai/compaction.go) 和 [Messages](../../internal/provider/anthropic/compaction.go) 各自从可信终态或已核验包装的原生生成中选文。Responses 要求创建和完成的响应身份一致、输出项闭合且完成元数据无矛盾。排除 reasoning、commentary 和 partial_answer 后，只接受一条 final_answer 或唯一一条无 phase 的助手消息，按序拼接其 output_text。Messages 要求 end_turn，只按序拼接 text。两者都保留原始空白。目标用[独立摘要编解码器](../../internal/provider/imported_summary.go)创建一条 `WrapContextSummary` 历史参考，校验时逐字节核对规范包装及正文 SHA-256，继续使用原存储对象。源的任务包装、自动续写指示和私有推理均留在源线程。

### 5.7 独立文本探测

只有显式 `easycode provider probe` 进入[专用 App 入口](../../internal/app/provider_probe.go)。`config.LoadProvider` 一次取得有效目标与脱敏检查结论，`bindProvider` 在装配点绑定原有工厂和探测操作。提示只使用已验证的协议、来源和纯计算的有效上限。App 和两家适配器基于相同的推理设置调用 `provider.ProbeLimit`，将用户显式上限与 64 取较小值。提示、原生请求和限额诊断使用相同的值。CLI 交付计费提示后，App 才启动一次 60 秒网络期限，服从更早的调用方期限。App 回收专用实例后交付生成结论与独立的清理结果。

[共享消费](../../internal/provider/probe.go)同步复用收帧、封帧后的有限检查和取消排空。最多归并 1,024 个数据事件及累计 4 MiB 解码数据。两个适配器复用各自的用户项、鉴权、传输和原生归并器，分别编译固定输入和封闭字段集。原生事件按确切字段名解码，未知扩展不能替代已知字段。[Responses](../../internal/provider/openai/probe.go) 检查响应身份、助手完成项、阶段和完成元数据，显式 WebSocket 使用独立连接及一次完整 create。[Messages](../../internal/provider/anthropic/probe.go) 仅采信已闭合文本块的增量，等待最终停止原因。探测不装配运行时、工具、扩展、工作区或会话，不能产生原生提交、缓存基线、续写资格或后续准入结论。

[HTTP 委托层](../../internal/provider/transport/probe_http.go)只对带探测标记的请求撤销正文重建能力，在解压前检查状态及响应头，隔离第三方日志，保留解压器与原始流关闭失败。[WebSocket](../../internal/provider/transport/websocket.go) 将升级证据、允许回退的原因与交换阶段分开。两种传输共用已转义路径的拼接与底层关闭观测。握手到期后不得移交连接，取消排空时保留写入失败阶段。仅在未写入且允许回退时尝试 HTTP，实际进入发送委托才登记回退。普通采样和摘要保留原策略。

升级握手使用实例私有传输，失败的 HTTP 连接不会进入共享池。已升级的连接仍由原 owner 持有。连接退役先合并结果并注销，再发布完成信号。客户端停止接纳并取消活动操作，在锁外等所有已接纳连接完成通知。

## 6. 缓存架构

### 6.1 目标

缓存设计需要同时优化正确性、命中率和可解释性：

1. 相同稳定上下文必须得到完全相同的序列化前缀和指纹。
2. turn 级动态状态只能影响尾部，不得污染稳定前缀。
3. 新增动态 MCP 工具时，不应无条件破坏所有内置工具的缓存前缀。
4. 缓存失效必须能够定位到具体 segment 和原因。
5. 缓存优化不得复用已经过期的权限、工具或 instruction。

### 6.2 上下文分段

当前已实现不可变、强类型且可验证的 `CachePlan`、stable-prefix fingerprint 和 ContextPlanner。计划依次输出 `provider_profile`、`tool_catalog`、可选 `mcp_catalog`、可选 `project_instructions`、可选 `skill_catalog`、`committed_history`、`current_input`；当前操作所选工具的稳定 facade/schema 进入 catalog segment、估算与 fingerprint，实际 command、workdir、approval 和宿主环境不得污染稳定前缀。项目快照非空时以 `replace + project-stable` 进入稳定前缀，history 为 turn-stable，当前输入为 volatile。当前分段如下：

```text
provider_profile       replace / stable
tool_catalog           replace / stable
[mcp_catalog]          replace / session-stable
[project_instructions] replace / project-stable
[skill_catalog]        replace / project-stable
committed_history      append / turn-stable
current_input          replace / volatile
```

来源和 segment 使用强类型身份、lifecycle/stability、内容 revision、canonical bytes 与 fingerprint；`CacheSources` 单独提供内容/稳定 fingerprint 和失效解释。Provider 的最终 marker/key/增量收据独立于共享分段，不把服务商缓存命中视为本地可保证结果。Skill 正文进入显式输入或工具结果的历史尾部；Hook 配置和 trust 不进入 prompt。本地 Plugin 技能 metadata 并入同一 skill_catalog；独立 Plugin 动态来源、cwd/git/env/world-state diff 及自动 rehydrate 尚未形成可执行来源。

### 6.3 稳定序列化

- 工具、skills、plugins、MCP servers 必须按明确的稳定键排序。
- 禁止依赖 HashMap 的非确定迭代顺序。
- JSON schema 使用 canonical serialization；可选字段和默认值的输出规则固定。
- 不把时间戳、随机 ID、绝对临时路径、实时 git 状态写入稳定前缀。
- 工具描述、system prompt 和 catalog 的变更必须显式提高 revision 或改变 fingerprint。
- Provider request golden test 应覆盖最终 wire JSON，而不仅是中间领域对象。

[执行指令](../../internal/context/work_mode.go)由上下文规划与两家请求编译器共用。`ReadSamplingSources` 先按 `RequestPurpose` 区分采样与独立摘要。采样时优先选择 Explore 或 Review 自己的只读指令，主代理按工作模式选择编程或规划指令。Messages 写入顶层 `system`，Responses 写入 `instructions`。项目规则、技能目录、附件和工具结果各自保留原生位置。指令不进入原生历史、Session 或权限判定。

每次规划只构造一次 profile 和内置工具的稳定分段，预算来源与缓存计划共用其修订号。请求编译器只读已冻结的项目、技能和独立原生窗口快照，按项目规则、技能目录、原生历史的顺序构造新的外层数组。Messages 从实际追加的前缀条数和最近一次采样位置选择缓存断点，TTL 标记只写入发送副本。

Default 主代理的固定正文为 1,024 字节，按 `byte_heuristic_v1` 估算 256 token，每个普通窗口只计一次。Plan、Explore、Review 分别估算 316、112、128 token。工具、追加输入、Stop 和压缩后继续采样沿用当前操作的指令。动态工具声明可以收缩，发送前按实际目录重算 `mcp_catalog` 和组合指纹。批准方案后新开的实施操作使用 Default，仍需按实际工具调用审批。恢复本身不采样。

手动、自动及分支摘要只使用专用提示，保留完整内置目录并禁用工具选择。子角色或带 MCP 后缀的目录不能用作摘要来源。摘要与连接探测均省略顶层执行指令。摘要生成按实际编码独立核算预算，替换窗口和导入目标按各自的普通指令重新检查。只有成功提交的普通采样推进普通缓存基线。

`provider_profile` 包含 family、model、既有固定 schema revision、可选的非默认 `request_policy` 身份与 `planning_instructions_digest`。后者为实际指令原文的 SHA-256，来源 revision 为规范 profile 字节的 SHA-256。该段不包含 API key、base URL、预算、cwd、Session identity 或其他动态状态。`project_instructions` 使用结构化快照的内容派生 revision 和 canonical bytes，不包含绝对项目根、mtime、inode 或 Session identity；正文或项目根相对来源变化才改变该 segment。`committed_history` 的 source revision 来自 Provider committed native revision，而不是语义 turn 数；Provider footprint 与语义历史估算是包含关系，使用 `max(semantic_visible, provider_native)` 合并，禁止相加造成可见文本重复计数。

ContextPlanner 的语义视图、原生体量和 revision 从一次已提交窗口捕获派生。摘要预检冻结同一窗口，先验证请求预算，再读取该窗口的语义投影。各适配器复用自身原生条目的遍历来编译请求、估算体量及核对摘要来源。OpenAI 从同一冻结计划生成完整 HTTP 请求与 WebSocket 后缀，传输选择和收据共用一次 canonical 前缀比较。Anthropic 在编译期取得 marker 的位置及计数，沿用自己的 TTL 和 scope 规则。

token 估算当前使用版本化本地 `byte_heuristic_v1`，明确标记 `estimated` 或 `unknown`。显式 JSON 配置可以提供 context window、输出预留和安全余量；未配置窗口或估算 unknown 时不执行硬拒绝，也不根据模型名猜测窗口。明确超限只在 durable `turn_started` 后、Provider stream 前以既有 `turn_failed` 收口，计划本身不写 Session、不新增 RuntimeEvent。

### 6.4 Anthropic 缓存策略

已实现 disabled、ephemeral_5m 与 ephemeral_1h。策略在构造时冻结；5m 省略 ttl，1h 显式 ttl=1h。最终请求副本选择最多四个断点：最后内置工具、非空项目指令、满足至少 20 blocks 距离的先前普通输入边界、最新合法可复用内容。只标记 text/tool_use/tool_result，不标记 thinking、redacted、未知 block 或一次性摘要后缀；Raw 包装保留未知字段且拒绝冲突标记。普通、候选预检与手动/自动摘要共享最终编译入口，marker 不进入原生持久化；推理 usage 的当前结构独立遵守下述契约。已共享的本地 MCP 工具追加到内置目录之后，保持最后一项内置工具的断点。插件贡献工具尚未实现。

### 6.5 OpenAI 缓存与瞬态连接

已实现 omit/thread 的稳定 prompt_cache_key；key 只由命名空间与合法 ThreadID 派生。HTTP/SSE 默认且继续由 Resty 提供；可选 websocket_auto 通过 transport 封装 coder/websocket v1.8.14，保持 store=false，不转用服务端持久化。

完整逻辑请求总是可独立编译。WebSocket 的 response.create 省略 stream，只有同一连接上已经 durable finalize 的响应、完全相同的非 input 属性和精确原生前缀才可使用 previous_response_id + suffix。首次、恢复、失败、外层取消、换连接与压缩后发送 full；摘要独立 full 连接，不成为普通基线。写生成请求前仅对明确不可用或握手 404/405/426 固定回退 HTTP；写入后失败不自动重发。thinking/encrypted/phase 与未知字段参与字节比较。

[输入预检](../../internal/provider/openai/user_input.go)在候选提交前编码完整逻辑请求。`websocket_auto` 尚未固定回退时，同时按无游标完整 `response.create` 校验 16 MiB 上限，保证连接失效后可以重建这份候选。纯 HTTP 和已固定回退的会话只校验 HTTP。预检不拨号、不更新游标或触发回退。增量帧只裁剪 `input`，仍带相同的 `instructions`。实际发送时仍检查最终帧，后续工具输出和游标可能改变大小。

每个连接一个活动读写 owner；空闲无 reader，实例登记持有唯一完成信号。握手/写期限 30 秒、事件 4 MiB、请求 16 MiB、读空闲复用既有配置。常规关闭先等控制退出，再关闭 Provider 和 writer。等待控制超时可提前关闭 Provider，随后仍须等控制退出和 writer 最终清理，保持独占租约。详见 [ADR-0009](adr/0009-provider-cache-and-transient-continuation.md)。

### 6.6 缓存失效矩阵

| 变更 | 当前失效范围 |
| --- | --- |
| Provider/model/profile 内容变化 | 从 `provider_profile` 开始 |
| 内置工具 schema/描述变化 | 从 `tool_catalog` 开始 |
| 本次采样共享的 MCP 工具增删或声明变化 | 从可选 `mcp_catalog` 开始 |
| 项目指令内容/相对来源变化 | 从可选 `project_instructions` 开始 |
| Skill metadata catalog 变化 | 从可选 `skill_catalog` 开始 |
| 新增已提交对话 item、Skill 正文或工具输出 | `committed_history` 尾部变化 |
| 当前采样标记变化 | `current_input`；不改变稳定前缀 |
| cwd/git/status、Hook 声明和审查、未交付反馈、UI 尺寸或日志级别 | 不进入模型稳定前缀。只有已提交的上下文、模型反馈或工具结果改变对应历史段 |

共享工具按服务和原名排列，独立的 `mcp_catalog` 位于 `tool_catalog` 后。未共享时保持原六项及编码。`/cache` 仅比较成功提交的采样，按种类对齐，能区分增删和定义变化。连接、进度、制品或授权的本地身份不加入内容指纹。独立 Plugin 目录与 world-state 仍待实现。

### 6.7 缓存可观测性

当前 `/cache` 与 stream-json `cache.query` 提供 process 级已提交快照：provider/wire/model、显式策略与独立策略 fingerprint、按来源顺序记录的 revision/content fingerprint、stable-prefix fingerprint、首个来源变化、原生 digest/关系、完整逻辑请求 fingerprint、最近实际 transport/full/incremental/reset/fallback，以及最近成功 sample/turn/摘要的 normalized usage。正文、真实缓存 key、URL、路径、凭据和原生 reasoning 不进入诊断。没有 cache plan 版本或原始 usage 日志。

Runtime 在实际采样前冻结同一 ContextPlan 的有界元数据，收据在 append 前验证，Sync/finalize 后发布给单 owner。候选预检与查询不推进观测；摘要独立计量，失败后保留已提交 sample，不伪造成功 turn。恢复显示 restored_baseline，不重建进程外历史统计。状态保留六个固定来源与最近三项观测，编码上限 64 KiB。交互聊天有共享工具时另含 `mcp_catalog`。stream-json 的 `cache.query` 保持六个来源。

Anthropic input_tokens 是 uncached 输入；OpenAI total 包含 cached 子集，只有二者 known 才相减。使用统一 input_uncached/cache_read/cache_write/output/reasoning_output 的 known、unknown、not_applicable。所有适用输入分量已知、和无溢出且大于零才计算 cache_read_ratio；N/A 不贡献数值，unknown 不作零。cache_read>0 才表示观察到读取；相同指纹不证明命中。无已解释客户端变化的读取降低只显示 unexplained_cache_read_drop，不确定推断 TTL 或驱逐。费用、累计遥测和实际远端收益未验证。

独立生成使用源协议的摘要缓存策略。Responses 会结束现有瞬态续写，摘要走独立完整请求，后续普通请求重新发送完整窗口。两家都保留源普通采样和已安装摘要的成功观测。本地复用不重置连接。目标首次请求按自身策略选择缓存断点、TTL 或线程缓存键，后续增量只引用目标已确认的响应。

#### 当前线程用量

`/usage` 使用 [ThreadUsage](../../internal/domain/usage.go) 按组累计五项归一化指标。普通回答、工具调用、Stop 和异步 Hook 续轮共用[采样批次与计量逻辑](../../internal/runtime/sample_commit.go)，在原生历史安装成功后更新线程用量与缓存观测。累计用量、`/cache` 的近期观测和 `/context` 的当前窗口估算各自独立。计量证据以 [Session 记录](../../internal/session/types.go)为准，Catalog 不保存统计。

| 已保存的记录 | 运行时计入时点 | 归属 |
| --- | --- | --- |
| `sample_usage` | 与原生采样同批 Sync 并完成 finalize | 普通采样，包括工具调用、Stop 和异步 Hook 续轮。后续失败或取消保留已提交部分，`turn_completed` 不重复计量 |
| `compaction_completed` | checkpoint 同步并安装新窗口 | 成功压缩。手动和自动压缩共用该组，普通采样累计值保留 |
| `compaction_failed` | 失败记录确认写入 | 有用量时计入失败压缩组，即使所有指标未知。无用量时只增加无观测次数 |
| `fork_summary_finished` | 独立生成终态确认写入 | 只计入源线程的 Fork summaries。无可信计量时只增加无观测次数。取消审阅或放弃创建保留已确认计量 |

[异步 Hook 续轮](../../internal/runtime/async_delivery.go)将采样、用量和异步上下文同批写入。写入接纳前取消不计量，接纳并同步成功后即使收到取消，也要安装联合候选并计入这次采样。工具输出后单独交付的异步上下文本身不增加采样次数。

各组以固定空间累计。某项指标只要出现过未知值，累计结果即为未知，即使已知部分溢出。所有记录中均不适用的指标仍标为不适用。溢出只影响所在组。缓存读取比例由组内累计值计算。例如未缓存输入 400、缓存读取 1,600、缓存写入 0 时为 80.0%，写入量未知时比例不可用。推理输出已计入输出。

恢复时逐条核验[采样](../../internal/app/sample_usage_restore.go)与[压缩](../../internal/app/compaction_restore.go)的原生证据，包括继承的历史。核验期间只在局部变量中累计已确认的本线程用量，完整回放通过后才交给运行时。预览只做核验。根线程和独立摘要起点从本地首批开始累计。存在原生分支记录时，只计最后一次 [`thread_forked`](../../internal/session/thread_fork.go) 的 `source_seq` 之后的采样、压缩及分支摘要终态。`thread_summary_forked` 的父线程序号仅用于核验来源。本地复用和导入不产生用量。补偿终态确认写入后才计数。Sync 成功但本地安装失败时，当前实例停止写入，恢复按已验证记录计入一次。

### 6.8 缓存测试门槛

- 同一输入重复编译，canonical request 和稳定 segment fingerprint 必须完全一致。
- 只修改 cwd/git 状态时，Segment 0-5 fingerprint 不变。
- 只增加动态 MCP 工具时，内置工具 segment fingerprint 不变。
- 插件发现顺序、文件系统枚举顺序变化不能改变最终 catalog 顺序。
- Anthropic cache marker 数量和位置有 golden test。
- OpenAI prompt cache key、item 顺序和 incremental fallback 有 golden test。
- 每次修改 system prompt、tool schema、skill/plugin catalog 或 context planner，必须运行 cache regression suite。

## 7. RuntimeEvent 与流式归并

### 7.1 RuntimeEvent 当前范围

当前已消费的进程内事件包括：

- `turn_started`、`assistant_text_delta`、`assistant_reasoning`、`patch_draft_updated`、`turn_completed`、`turn_failed`、`user_input_committed`。
- `tool_approval_requested/resolved`、`tool_ready/started/progress/terminal`、`transcript_committed`。
- `user_question_requested/resolved`、`hook_trust_requested/resolved`、`hook_activity`。 后台与观察项的最近状态由宿主读取内存快照，不向 headless 广播。
- `context_snapshot`、`cache_snapshot`、`compaction_started/completed/failed`。
- `compaction_summarizing`、`post_compact_installed`、`post_compact_closed` 供本地宿主展示检查、安装和收口。

这些事件有 typed 构造、validator 和实际消费者。工具 running、结果/回答收口及 Hook activity 分别受对应 durable 边界约束，事件本身不替代 Session/native facts。普通 usage、摘要 usage 与来源证据在成功 Sync/finalize 后才可投影；`assistant_reasoning` 已通过 `started/delta/completed` 三阶段消费被动推理展示。`patch_draft_updated` 交付可整体替换的临时快照，不广播原始参数增量。独立实时 usage 事件尚未实现。外部 headless DTO 的词汇独立于本枚举，不自动公开所有内部事件。

内部 `transcript_committed.origin` 使用 `input/sample`，sample 分支携带 `sample_index/item_count/bindings`；内部 `turn_failed.sample_resolution.disposition` 使用 `not_committed/durable/uncertain`。这些展示/提交解析不增加 Session record kind 或 Session `turn_failed` 字段，也不扩展外部 headless JSONL 词汇。

### 7.2 Headless JSONL v1

`internal/headless` 与 TUI 平级。一次性模式只依赖最小 `ChatSession` 接口；流式模式只依赖最小 `StreamControlLoop` 接口。两者都不会直接序列化 RuntimeEvent，而是严格校验 version、身份、顺序和 typed payload 后，单向投影为各自 sealed wire DTO。一次性 v1 保持 `thread.started`、`turn.started`、`assistant.text.delta`、`turn.completed`、`turn.failed` 与 stream-level `error`；`--json --input-format stream-json` 另行增加 `control.response`、携带 `input_id` 的 turn 事件和 `input.discarded`。外部 `turn.completed` v1 的 `usage` 为 required，使用 headless 自有强类型 DTO，不泄露 Provider raw 字段。stdout 由单 writer 顺序写入，每行一个完整 JSON object；日志和人类诊断不得进入 JSON stdout。

`--print` 在内存中聚合文本，仅在 Runtime 确认持久化 `turn_completed` 且事件流正常闭合后输出最终值。`--json` 可实时输出 delta，成功同样要求收到真实终态并确认事件流正常闭合。首帧写失败不提交新输入。活动中交付失败会幂等中断并排空 Runtime。已完成回合的输出失败只改变进程交付状态，保留 Session 终态与用量。

[单次 CLI](../../cmd/easycode/single_command.go) 在模式分派后管理输入、应用输出和最终报告。[macOS 和 Linux 的标准流适配](../../cmd/easycode/single_pipes_unix.go)为管道读写和套接字输出借入私有描述符，检查方向并按需设置非阻塞位。双向套接字可同时用作输入和诊断，读完提示词后才切换写端标志。串行读写者同时等待数据和取消通知。唤醒端就绪直接结束等待，空就绪不会触发忙重试。[macOS](../../cmd/easycode/single_wait_darwin.go) 用 select 感知命名 FIFO 对端关闭，准备阶段检查数据副本及唤醒读端是否在描述符集合范围内。[Linux](../../cmd/easycode/single_wait_linux.go) 用 poll，挂断后以实际读写判定剩余数据、EOF 和断管。根取消只关闭唤醒写端。读取放弃未完成输入，写入仍可交付立即可写的后缀，再次需要等待即判输出不可用。stdout 与 stderr 指向同一管道、套接字端点或普通文件时抑制诊断，用法错误仍返回 2。独立诊断端借入或交付失败时，用法错误返回 1，无需诊断的成功路径不受影响。等待者退出并确认回调结束后，命令复原标志并关闭副本，最后归还诊断端。套接字输入、普通文件、TTY、其他平台和流式入口保持原有 I/O 路径。

当 App 检出单次成功结果已交付而清理失败，[报告状态](../../internal/app/outcome.go)为 `ReportDiagnosticOnly`，进程以 `1` 退出，只向可用的独立 stderr 报告。已报告失败、已损坏输出、端点归还错误均不会重开机器流。流式正常 EOF 可能尚未报告清理失败，仍可走原有 `ReportPending` 路径。

一次性 headless prompt 在应用装配前解析：无位置参数或显式 `-` 时读取 stdin；显式 prompt 与非终端 stdin 同时存在时使用稳定 `<stdin>` 边界追加；组合内容必须是合法 UTF-8、非空且不超过 4 MiB。流式模式只由 `--json --input-format stream-json` 显式启用，要求可关闭的非终端 stdin/stdout transport，以不超过 32 MiB 的单行 NDJSON 接收严格 `input.submit`、自动 `input.append`、按 InputID 原子 `input.retract`、定向 `turn.stop`/`turn.interrupt` 、`cache.query`、`effort.query`、`effort.set`、`tasks.query`、`context.query/compact/cancel` 和 `session.shutdown`。`--continue` 按当前工作目录、Provider family、wire、模型和有效服务标识恢复最近匹配的线程，候选包含根线程和分支，并与 `--resume` 互斥。当前仍不支持独立 usage 更新或 reasoning/tool 事件。

流式命令的外部 v1 名称和内部类型由同一份映射绑定。编码 control.response 前核对该命令允许的 disposition、关联身份和稳定错误文案。已解码输入的可预期准备失败沿同一 owner 返回关联的 `rejected/invalid_input`，后续命令仍可处理。坏帧与 transport 读取失败按各自的流终态收口。流式 transport owner 保持到末帧写入结束。macOS/Linux 的 CLI 用可取消的描述符承接继承的管道，取消时解除阻塞写入，等待 Runtime、journal writer 和 lease 清理。一次输出失败停止重试终态。EOF drain、显式 shutdown 和一次性 JSON 继续遵循既有顺序。

[会话装配](../../internal/app/chat_assembly.go)先读取指令与配置快照，取得或借用已校验的根，选择目标，由会话服务持有租约直到移交 writer。独占期内维护 artifact，绑定工具、历史查询与 Runtime，再按日志计划恢复并收尾异步 Hook。文件输入启动和扩展安装通过后同时核对准备操作与会话生命周期，二者仍有效才交付资源和发布扩展。失败按获得顺序逆序回滚，共用独立等待期限。交付前已确认的日志和维护事实继续有效。首次浏览只持有临时资源，终端共享的工作区和插件源等最后一位借用者退出后才释放。

[无终端宿主](../../internal/app/chat_headless.go)为单次输出启动 ChatSession，流式输出只启动一个 AgentLoop。流式输入准备与控制循环各自可取消。故障先停止准备和控制，再通知输入和输出各自的关闭者。即使输入关闭阻塞，父取消仍能解除末帧的写入阻塞。运行器排空并等确定回执，等两侧关闭者退出后，独立报告描述符清理失败。单次中断、父取消、流式停止或已接纳的整会话关闭，从首次观察起共享五秒等待。普通 EOF、单轮中断与压缩取消不会启动会话退役。控制已退出而输出尚未交付时，继续等待运行器。

[最终清理](../../internal/app/chat_shutdown.go)由唯一持有者执行。超时仍有控制在运行时提前关闭一次 Provider，保留超时及最终错误，继续等原控制和运行器。输入与私有插件使用者退出后停查询、关存储、收回尚未关闭的 Provider，最后结束 writer 并释放私有根。交互切换先确认候选再退役源。列表或预览取消不影响恢复。创建操作的发布结论、SessionID 和 ThreadID 绑定原请求，撤销接管或候选不匹配时仍保留。未接受时先关候选并核对源与许可，接受后不回切。已报告的机器流失败及损坏输出保持原交付状态。

### 7.3 AgentLoop 输入控制

[Runtime 接管](../../internal/runtime/runtime_ownership.go)串行化启动前安装和恢复。启动和恢复先取得独占权，再核对日志与会话是否可继续。恢复失败导致写入或投影状态不可信时，后续启动不能发布就绪。控制循环在空闲期间仍持有独占权，完成 Hook、文件证据和授权清理后永久退出。另一循环接管失败只关闭自己的输出和完成信号，不能准备输入、管理 Hook 或登记退出原因。同一循环重复运行直接返回错误。

[操作与回合](../../internal/runtime/turn.go)按以下生存期分配写入权。

| 范围 | 状态与退出条件 |
|---|---|
| 会话 | 保留 G10 绑定、基准设置、原生历史、已提交任务与用量、缓存基线、有效读取证据、授权及就绪的异步反馈 |
| [控制循环](../../internal/runtime/agent_loop.go) | 单一事件循环管理命令、去重、输入额度和已发布快照。首请求即便被提示检查拒绝，也保持关联至 worker 退出 |
| [操作](../../internal/runtime/agent_loop_worker.go) | 在接纳时捕获本次 profile 与事件、快照出口。手动压缩独立捕获，自动压缩沿用当前回合。高频展示不重算窗口 |
| 普通回合 | 持有身份、输入控制、显式技能、两组调用身份、预算和计量。工具证据及票据由本轮持有，恢复按计划另建证据表。回合退出结清待激活读取，保留有效的已激活读取 |
| [普通样本](../../internal/runtime/sample_commit.go) | 单次请求独占流排空、观察、展示与冻结缓存来源。普通或联合写入确认后先绑定真实序号，再由选中的候选安装并计量一次。独立摘要使用单独的来源 |

普通完成与 Stop 放行都在必要历史投影成功后发布整轮合计。在线与恢复共用 Stop 原生反馈安装步骤，按已提交的原生序号更新 Stop 历史。决定或交付已保存但必要投影失败时，在线保留日志并发送一次失败，恢复返回实际错误。已提交的样本只结算一次。宿主终态、事件通道关闭和 worker 退出分别处理，只有最后一项解除活动身份。

`runtime.AgentLoop` 驱动单 turn Runtime，是 Session 实例级的唯一 admission owner。空闲 submit 得到 `starting`，活动期间的 submit 进入同时受条数和 UTF-8 字节约束的 FIFO，并得到 `queued`；strict-next 输入独立形成 durable turn，自动输入可在完整工具 outputs 后进入同轮后续 sample；两者均不注入正在运行的 Provider stream。command result 只确认进程内 obligation，只有关联的 `turn.started` 表示 `turn_started` 已成功 `Sync`。外部 request identity、queue 状态与 control metadata 都不写 Session，也不进入 Provider request/cache fingerprint。

queue 是有界、非 durable 的进程内状态。stdin EOF 只停止新 admission，并按 FIFO 排空已经接受的输入；显式 shutdown 则停止 admission、取消活动 turn、为所有尚未开始的输入发布 `session_shutdown` discard，并等待 Runtime durable terminal 与 worker cleanup。interrupt 必须携带当前活动 `turn_id`，过期目标不得误取消下一 turn。普通 Provider failure 后 loop 可以继续；journal poisoned 或 durable 结果不确定时停止所有后续 Provider 副作用。

选择队列前缀和预检手动压缩都可能跨越宿主取消点，领取输入或启动 worker 前需再次观察宿主信号。同轮安全点也遵循此限制。writer 接收前明确取消的回合不产生开始记录，也不污染写入健康状态。普通 turn 与手动摘要的 worker 由同一生命周期负责启动、定向取消、顺序发布和最终退出。各操作仍持有自己的业务处理和接纳规则。Exec 与 Hook 直接使用进程边界的 Handle、Clock 和 Timer，分别实施各自的 sandbox、信任、输出采集及收尾。

该控制器同时处理严格跨 turn follow-up 与自动同轮输入。自动输入只在完整 durable tool outputs 后、下一 sample 前领取，strict-next 保持 FIFO 屏障。TUI 通过 ChatSession 的长期控制流接入同一 AgentLoop；一次性 headless 保留严格提交接口，二者共享唯一执行 owner。

### 7.4 Provider StreamReducer

Anthropic reducer 负责处理：

- `message_start/delta/stop`
- `content_block_start/delta/stop`
- text/thinking/signature/input_json delta
- stop reason、usage、异常 block 顺序和中断恢复

OpenAI reducer 处理 `response.created`、文本 delta、function call item/arguments delta/done、完成的输出项和响应终态。Anthropic reducer 相应归并 `tool_use` 与 `input_json_delta`。两家都只在参数完整、严格解码且调用身份一致后产生有序的 typed ready calls。每条 stream 使用独立状态机，校验成功起始、已知输出身份和唯一终态。推理通过 Started、Delta、Completed 语义事件提供有界宿主投影。

Responses 的 HTTP SSE 和 WebSocket 使用[同一归并器](../../internal/provider/openai/reducer.go)。接纳 `response.completed` 前须核对活动响应身份、已知输出项完整性和响应元数据。`status` 可省略，提供时必须是字符串 `completed`。`error` 与 `incomplete_details` 各自只能省略或为 JSON null。通过后才接纳严格校验的用量，保留原始与归一化两层表示。矛盾完成帧按协议错误处理，沿用既有取消优先级，不能提交样本、审批工具、形成摘要或取得连接续写资格。匹配身份的 `response.failed` 和 `response.incomplete` 保持原有失败语义。`type:"error"` 可在 created 前报告 Provider 失败。

HTTP SSE 从接纳到交给读取方共用五分钟建立期限，覆盖发送、等待响应头及 gzip 初始化。客户端私有持有 Resty，HTTP 只尝试一次，拒绝自动重定向。接纳、发送和响应交接直接观察调用者的取消信号，派生请求负责中止网络操作。到期取消实际请求，向上报告建立失败。交接后撤销建立计时，仅保留调用方期限及活动空闲计时。关闭时先封闭接纳和交接，再发出取消。OpenAI 在等待 WebSocket 前已封闭 HTTP。每个请求由建立方或读取方唯一收回，先取消网络再关闭响应体。读取退出、末次发送及注销完成后关闭单流输出，客户端等所有输出关闭后释放空闲连接池和 Resty。关闭期间可见的响应体关闭错误只汇总安全摘要。

共享 `provider.StreamEvent` 使用私有字段和 semantic、completed、failed、cancelled 四类 typed constructor。零值、冲突 payload、nil terminal error 与失效 prepared sample 均不能进入正常路径。两家 Provider 在私有 reducer 内保留原生条目，经 prepared sample 与 durable commit 保持条目顺序和 opaque 内容。`StreamEvents` 按序迭代语义事件并归还队列容量，生产者专用槽位保证停读时仍能发布唯一终态。生产者排空 transport 并完成清理后发布终态，释放 active 所有权并关闭内部队列。迭代结束表示生产者已清理，业务提交结果由独立的 durable 流程决定。

Runtime 为每次 Provider stream 创建派生 context，逐项验证事件、记录唯一 terminal 并读取到迭代结束。非法事件、重复 terminal 或 terminal 后事件会保留首个 protocol error，立即取消派生 context，停止向宿主转发并由同一 owner 同步排空。生产者退出后才收口 durable 失败或允许 AgentLoop 启动下一 turn。应用 shutdown 超时继续由既有 Provider transport 强制关闭路径解除阻塞。OpenAI 普通 HTTP SSE 在候选完成帧时停止进一步读取，在接受成功前按序校验缓冲区中已完整分隔的尾帧。

- response/item created/added/done/completed
- output text delta
- reasoning summary/raw delta 和 section break
- function/custom tool input delta
- message phase、usage、end_turn 和 server response id

当前等待完整 sample 的 native commit、usage 与 ready calls 成功 Sync 后执行工具；流内已完整的单个 block 也不会提前产生副作用。

### 7.5 背压与渲染节流

- 原始网络 delta 可以高频进入 reducer。
- 当前 TUI 按有序事件增量更新 Markdown projection，并复用解析/布局缓存；没有独立的 16–33 ms 刷新调度承诺。
- 工具边界、权限请求、错误和 item 完成事件不得被合并丢失。
- 高频 delta 不进入 session writer；成功终态和副作用边界必须等待 durable batch，不能为降低延迟而越过 `Sync` 确认。

## 8. Tool 系统

完整设计、参考工程取舍、恢复语义和分 change 推进顺序见 [Tool 系统架构设计](tool-system.md)。本章只保留总体架构必须遵守的边界。

本章同时描述已实现的 P3 基线与长期目标。当前 `internal/tool` 与 `internal/tool/builtin` 已由 Runtime/app 真实消费，提供 Read、Glob、Grep、需批准的单文件 Patch/Write、Darwin 和 Linux amd64/arm64 前台 Exec、ReadArtifact、Skill、Question 与 Task；未在能力分期中明确标记已实现的其他内容仍是目标，不得由接口或文档描述推断为可用。

### 8.1 分层

```text
ToolCapability    共享能力标识，例如 fs.read、fs.patch、process.exec
ToolFacade        provider/model 可见的名称、描述和 schema
CatalogSnapshot   单次 sampling 使用的不可变、有序 schema 与路由快照
InputDecoder      归并 provider-native delta，完整后产生 typed input
ToolExecutor      实际执行，不感知 UI 和 provider
ToolPolicy        权限、sandbox、路径和网络规则
ToolScheduler     并发、独占、取消和有序结果
ToolPresenter     TUI 对 RuntimeEvent/typed metadata 的展示
ToolResultCodec   编码为 Anthropic/OpenAI 原生结果
```

禁止把 schema、执行、权限、终端渲染和 provider result mapping 全部塞入一个 Tool 类。

每次成功安装的工具样本只生成一个 [toolGroup](../../internal/runtime/input_selection.go)。`turnRun` 持有跨样本唯一身份、调用总量、显式技能和回合预算。组只保存本次采样的有序调用、执行接纳、结果票据及待生效的读取观察。组的输出安装成功后，由回合决定是否继续采样。恢复只消费 `ToolRecoveryPlan`，按原序补足缺口并使用相同的输出提交路径。

[完整结果行](../../internal/session/tool_result_payload.go)只验证行内字段、冻结文本与引用归属。回放以实际 ready 和门禁决定关联原始或改写后的调用，在线执行器结果也走 [ValidateResultInput](../../internal/tool/input_rewrite_output.go)。损坏的完整行阻止读取，已提交的关联冲突阻止回放和修尾。

[Tool 的静态预览上限](../../internal/tool/result_budget.go)约束初始结果、动态分配、最终冻结和行内校验。在线调用须有回合账本，同一时刻只允许当前位置持有活动票据。正文和同步反馈按已确认的实际字节分别记账。回放按原顺序核对费用，缺失结果按已存计划或安全额度补偿，不能重新分配已冻结的预览。详见[结果预算](tool-system.md#统一记录与结果预算)。

### 8.2 Provider 差异工具

[工具声明与实际操作](tool-system.md#工具入口与实际操作)分别约束服务端传输和本地授权。两家 Provider 共用本地严格分类。不可恢复的输入错误只展示安全摘要。可纠正的文件参数错误必须等整份响应验证完成，再由唯一的 prepared sample 持有原生采样及全部未执行反馈。Runtime 同批写入采样、用量、`tool_batch_rejected` 与配对输出，成功后一次安装。失败时没有任何同伴进入执行队列。

一次纠错机会由当前 turn 持有，正常工具、steering、异步输入及 Stop 续轮都不刷新它。纠错请求必须保留原生配对。当前摘要会替换整个窗口，因此仅在这次续写前保留原窗口并做正常请求预算预检，不能容纳时停止。后续采样照常参与自动压缩。会话恢复和离线预览都重新校验拒绝证据，不触发额外采样或本地工具。

同一能力允许有不同 facade。例如：

```text
fs.patch
  Anthropic: Edit / structured JSON
  OpenAI:    apply_patch / custom freeform
  Executor:  shared PatchExecutor
```

两家 Provider 各自归并完整参数，并通过各自 Tool WireCodec 解析 structured Edit 或 freeform apply_patch，根据完整内容生成已有文件的 Patch 或只创建的 Write。原生入口和 wire 保留到结果配对及恢复。普通采样还会观察已声明 Patch 的输入，沿用语义事件通路交付 [`patch_draft_updated`](../../internal/protocol/patch_draft.go)。探测、摘要和 Plan 无此展示。观察过程不改变请求、原生历史、缓存或用量。完整候选 diff 仍由工具准备边界根据前置 Hook 后的有效输入生成。

[Runtime](../../internal/runtime/sample_stream.go) 绑定回合和采样，校验采样内的连续编号、目标与收齐顺序。临时快照跳过上下文规划和宿主快照安装。[headless](../../internal/headless/projector.go) 校验后不输出。[TUI](../../internal/tui/patch_draft.go) 复用现有控制订阅和采样游标，仅保留最近一份安全展示。高度变化只调整主线可见范围保护，不触发正文补读。停止先撤下可见内容，采样提交时随 `transcript_committed` 的 sample 分支统一清理，失败沿用当前采样结论。输入提交和单项收齐均不能结束采样。异常闭流清理界面并拒绝迟到更新。

只有参数完整、strict decode 和语义验证全部通过后才能形成 `ToolCallReady`；副作用还必须等待整个 sample 的 durable batch、Hook gate、普通批准与执行开始事实。

### 8.3 Durable 边界、调度与幂等

- 当前 Provider sample 的 native commit、usage 和 ready calls 必须先作为一个 durable batch 成功 `Sync`，之后才能开始副作用。
- 并发安全的只读工具可并行。
- 非并发安全或写工具获得独占门。
- 结果按模型调用顺序提交，避免破坏 tool call/result pairing。
- 每次调用以唯一 invocation ID 建立 execution ledger，并保留 Provider call ID 用于原生配对。
- ledger 保证 EasyCode 自动执行至多一次，不宣称任意外部副作用 exactly-once；已 durable 开始但结果未知的调用恢复为 `outcome_uncertain`，默认不得自动重试。
- 每个 call 最终都必须得到成功、拒绝、取消、失败或恢复补偿 output，不能留下悬空 Provider 配对。
- 取消必须以 durable `execution_started` append是否被接受为线性化点：接受前直接记录cancelled且零工具I/O，接受后恰好调用一次executor并传入取消context。
- resume 只做本地配对补偿：普通 ready 调用关闭为 `session_interrupted_before_execution`，尚未批准的 mutation 为 `session_interrupted_before_approval`，started-without-result 为 `outcome_uncertain`；Question 与 Hook 按专用中断事实收口。已有 result 复用持久化 preview；恢复阶段禁止 executor 和 Provider 网络调用，以唯一 `turn_failed` 结束旧 turn。

### 8.4 权限与结果

- Approval 只表达用户意图，SandboxPlan 负责实际强制边界；批准不能自动放开 workspace、网络、环境变量或平台不支持能力。
- 文件 containment、类型、权限和 symlink 判断必须绑定实际打开的 handle，不能依赖字符串前缀或 `Lstat` 后再次按路径打开。
- 完整结果、模型预览、artifact 和 UI 摘要是四种表示；模型实际收到的预览字节必须持久化，resume 时不得按新配置重新截断。
- Presenter 只消费 RuntimeEvent 与受控 metadata，Executor 不依赖 Provider wire、Session 或 TUI。

[已批准的 Shell 可由用户转入后台](tool-system.md#用户交接已批准的命令)。交互宿主通过 `watch_commands` 订阅 `command_update`，交接与停止分别用 `background_exec` 和 `stop_background_exec`。它们绑定当前挂载、会话、线程、回合、调用及准入序号，独立于用户输入队列和 headless 协议。进度可合并。宿主按已安装结算序号分页补取通知，详情用结算序号区分旧回执与新结论，和 Ctrl+O、回合审阅共享四页缓存。关闭会话等待原进程清理和唯一写入者完成，超时保留所有权。

### 8.5 能力分期

P3 当前已实现 Read、Glob、Grep、Anthropic structured Edit/OpenAI custom freeform apply_patch、Anthropic Bash/OpenAI exec_command、双 Provider structured Write、durable approval/ledger、最多 8 路只读并发、Patch/Write/Exec 独占屏障、有序结果提交和本地恢复补偿。Patch 限于一个已有 UTF-8 工作区常规文件，在 Unix 使用 descriptor-relative 重验与同目录原子替换；其他平台失败关闭。Write 的 structured facade 支持原子创建/整文件覆盖：覆盖要求先前已回传的完整 Read，新目录链通过私有树和 no-replace 发布；审批展示区分 create/overwrite，独立 Write grant 不在 resume 恢复。详见 [Tool 已实现边界](tool-system.md#101-write-已实现边界)。Darwin 和 Linux amd64/arm64 的前台 Exec 使用 non-login `/bin/sh`，逐次批准，最小环境，工作区可写，禁止网络。Darwin 监督原进程组，脱离组的后代仍继承隔离。Linux 由独立 PID 空间首进程管理后代，宿主以 pidfd 持有身份。无适配构建返回 `unsupported_platform`，隔离条件不足返回 `sandbox_unavailable`。输出或回收无法确认时封闭 Runtime。详细预算与测试边界见 [Tool 系统架构](tool-system.md#93-进程工具)。write_stdin、PTY 和跨会话进程接管、全工具 artifact、跨能力通用 sandbox 和跨平台等价执行仍按独立 change 增加。

已接入本地 Skill、本地 Plugin 技能与原生 Hook 声明、17 种命令 Hook。macOS 已接入本地 stdio MCP，远程传输属于 P6 后续范围，只读子代理、单项交接和配对 Hook 已接入，完整跨平台 sandbox 矩阵属于 P8。尚未交付的能力不暴露 schema、event kind、facade 或 capability flag。

## 9. Context 与 Compaction

ContextPlanner 结合工具目录、项目指令、Skill 目录、有效历史与 Provider 原生体量做本地估算及预算预检。两家 Provider 都支持手动和阈值自动压缩、持久 checkpoint、跨协议摘要分支以及各自的缓存策略。已共享的本地 MCP 工具进入普通模式的窗口估算。独立摘要只保留内置目录并禁止工具选择。

### 9.1 上下文来源

当前已接入 Runtime 的来源只有：

- `provider_profile`：family、model、schema revision、非默认 request_policy，`replace + stable`。
- `tool_catalog`：默认十一项、Plan 七项、子任务四项的确定性 schema，`replace + stable`。
- `project_instructions`：启动时发现的有界结构化快照，存在文档时为 `replace + project-stable`，空快照省略。
- `skill_catalog`：冻结的本地与插件 Skill metadata，非空时为 `replace + project-stable`；正文不进入此来源。
- `committed_history`：`ActiveContextView` 中的独立摘要与增量历史，结合不含 opaque 正文的 Provider footprint，`append + turn-stable`。
- `current_input`：采样标记，`replace + volatile`；正文已进入有效原生历史，排队和 staging 输入不重复计量。

后续候选来源包括独立动态 Plugin metadata、动态 cwd/git/env/world-state 与自动文件 rehydrate，必须在存在真实消费者、验证和测试时另行接入。静态 Plugin 技能 metadata 已并入 skill_catalog；Skill 正文已通过显式输入或工具结果进入原生历史，不是独立来源；排队/草稿不计入已提交上下文。

ContextPlanner 必须明确每一项的来源、优先级、稳定性、token 估算和生命周期；来源生命周期与 cache stability 是两个正交强类型概念，不能复用一个字符串表达。

#### 项目指令来源查看

[聊天环境](../../internal/app/chat_environment.go)在首次正式装配成功读取指令时冻结快照。启动选择器浏览和预览不触发加载。已加载的空快照也可复用，装配后续步骤失败不会解除冻结。新进程按自己的启动目录重新发现，旧会话的创建目录只作元数据。

[指令发现](../../internal/context/projectinstructions/secure_unix.go)沿已打开的目录向上定位实际项目根。首次需要标注子目录时解析启动路径，用各父目录下不跟随链接的条目与已打开的子目录核对身份，再从根到叶生成相对来源。无法核实时拒绝加载。启动路径中的祖先别名不参与来源和指纹计算。Hook、插件与工作区保留各自的安全边界。

交互式 `/context` 在当前挂载接纳查询并收到匹配、有效的窗口快照后，才调用 [ChatSession.ProjectInstructionSources](../../internal/runtime/session.go)。该方法从普通请求使用的同一快照按序取出保留文档的相对路径副本与整体截断位。完整文档边界已入选时，正文为空也保留来源。零份入选时继续省略窗口估算中的 `project_instructions` 分类，面板独立区分无候选与预算截断。

[面板查询](../../internal/tui/panel_query.go)区分接纳与展示。后续输入提交、模式变更等操作需要独占取消键时，旧查询不再打开面板，仍允许有效的推理设置观测。审批或会话选择器可暂时遮挡当前挂载。[上下文面板](../../internal/tui/context_panel.go)安装时转义路径，宽度变化时重排，关闭后丢弃。滚动和重绘只读本次布局。

来源投影不经过 RuntimeEvent、Session、Catalog、日志或 headless `context.snapshot`，不引入网络计量或逐文件 token 估算。模型自行生成的回答和推理仍遵循原生历史契约，其中可能包含来源或指令片段。

### 9.2 历史不变量

- tool call 必须有对应 output。
- orphan output 在发送前被拒绝或修复，并留下诊断。
- 不能丢失 thinking signature、encrypted reasoning 或 provider item 顺序。
- 大工具结果按能力预算冻结模型预览；当前仅命令/搜索原文按策略保存 artifact，不能承诺所有工具保存完整内容。
- 当前用户与工具闭环为文本；图像、音频等输入须随真实 capability 另行实现，不能由 opaque 原生保留推定可用。

### 9.3 手动 Compaction

Provider 同时保留完整原生历史和有效请求窗口。checkpoint 安装后，普通请求只发送 Provider 保存的摘要包装及新增原生条目；完整 transcript、thinking/signature/encrypted content、工具位置和冻结预览保持不变。独立摘要不伪造 UserInput、TurnID 或 native ordinal。

AgentLoop 只允许空闲且队列为空时接收手动压缩。预检通过才生成 CompactionID，成功保存 `compaction_started` 后由同一 worker 完成 PreCompact 门禁，再准入一次最长 120 秒的独立网络请求。双 Provider 保留工具目录与项目指令，禁用 tool choice，并再次拒绝流中的工具调用。输出上限由 JSON-only `compaction_output_tokens` 控制，默认 4096，范围 1..65536。只接受完整、非空、合法 UTF-8、至多 256 KiB 的摘要，并要求新窗口估算严格缩减且满足配置预算。

候选沿用 prepared resolution：`compaction_completed` 成功 Sync 后才 finalize；取消发生在 writer admission 后仍以确定提交结果为准。失败保留旧窗口，无法确认持久化时 poison 并关闭；`compaction_failed` 单独记录 observed/unavailable usage，压缩费用不混入普通 turn。操作和队列状态不写入请求指纹。

恢复按 seq 验证全部原生记录、来源 digest、模型、前驱与 checkpoint 包装，再修复物理尾部。未完成的压缩仅追加本地 interrupted 终态。恢复保持已有检查事实，不联网、不重跑脚本或工具，也不读取旧 artifact 内容。摘要不恢复审批 grant、文件观察或 artifact 授权。新进程重新发现当前项目指令。详见 [ADR-0008](adr/0008-durable-context-checkpoints.md)。

TUI 提供 `/context`、`/compact [instructions]`、定向取消及 Ctrl+O 完整历史；headless stream v1 提供 `context.query/compact/cancel`。如匹配 PostCompact，同一 worker 会在新窗口保存后等待检查关闭，再发布公共成功终态。完成后等待显式输入，已有队列则清理完成后继续；压缩失败返还 auto，保留 strict-next。远程 MCP 与自动文件 rehydrate 仍是后续能力。

## 10. Session 与存储

### 10.0 术语

- `session`：一个逻辑会话和持久化命名空间，拥有一棵线程树，不等同于单条消息历史。
- `root thread`：Session 创建时的根线程，承载默认用户交互历史。
- `thread`：Session 内一条线性的 turn/native history；原生分支和摘要分支都在同一 Session 创建子线程。只读子代理使用独立私有日志。手动与自动压缩始终留在原 thread。
- `turn`：Thread 内一次用户输入到模型停止/工具循环结束的完整生命周期。

`session_id` 用于定位逻辑会话，`thread_id` 用于定位具体执行链；EventEnvelope 同时携带二者，不能只用其中一个替代另一个。线程树决策见 [ADR-0003](adr/0003-session-thread-tree.md)。

### 10.1 当前默认目录

```text
~/.config/easycode/config.json       主配置（或 --config PATH）
~/.config/easycode/hooks.json        用户 Hook 来源
~/.config/easycode/skills/           一种用户 Skill 根
~/.easycode/
  sessions/YYYY/MM/DD/<thread-id>.jsonl
  sessions/artifacts/<thread-id>/... 私有已保存输出
  catalog.json                      可重建元数据快照
  catalog.json.lock                 跨进程 Catalog 锁
<workspace>/.easycode/hooks.json     项目 Hook 来源
```

其他 Skill 来源和项目指令按各自发现规则加载，见 README 与能力清单。当前没有 TOML 主配置、默认诊断日志文件、plugin 安装器或 watcher；设计中的日志/插件目录不是已创建资源。

### 10.2 JSONL 事实源

```text
EventEnvelope
  seq
  timestamp
  session_id
  thread_id
  parent_thread_id
  turn_id
  event_kind
  batch_id
  batch_index
  batch_size
  payload
  checksum
```

当前记录词汇按用途列出。每条路径只要求适用的记录。

- 会话元数据与标题使用 `session_meta`、`thread_meta` 和 `session_title_updated`，复制原生前缀时使用 `thread_forked`，跨协议的独立首批使用 `thread_summary_forked`。
- Turn 使用 `turn_started`、`turn_inputs_committed`、`turn_completed` 和 `turn_failed`。每条 `turn_started` 必须带 `activation_id`，用于核对后台任务所属的激活实例。
- Provider 原生提交与用量使用 `provider_native_commit` 和 `sample_usage`。
- 工具调用使用 `tool_call_ready`、`tool_approval_decided`、`tool_execution_started` 和 `tool_call_result`。后台命令和委派独立结算为 `background_exec_finished` 与 `background_subagent_finished`。子私有日志使用 `subagent_created`、`subagent_finished`。
- 压缩使用 `compaction_started`、`compaction_completed` 和 `compaction_failed`。
- 分支摘要生成使用 `fork_summary_started` 和 `fork_summary_finished`，与安装压缩共用 PreCompact 检查记录。
- 工具与回合 Hook 使用 `tool_hook_gate_planned`、`tool_hook_gate_decided`、`tool_post_hook_planned`、`tool_post_hook_completed`、`turn_stop_hook_planned`、`turn_stop_hook_decided`、`hook_execution_started` 和 `hook_execution_finished`。
- 压缩前 Hook 使用 `pre_compact_hook_started`、`pre_compact_hook_finished` 和 `pre_compact_hook_decided`。
- 压缩后计划保存在 `compaction_completed.post_compact`。后置执行使用 `post_compact_hook_started`、`post_compact_hook_finished` 和 `post_compact_hook_closed`。
- 激活与提示词使用 `session_start_hook_planned`、`session_start_hook_started`、`session_start_hook_finished`、`session_start_hook_closed` 和 `user_prompt_submit_hook_planned`、`user_prompt_submit_hook_decided`、`user_prompt_submit_hook_closed`。提示词运行复用 `hook_execution_started` 和 `hook_execution_finished`。
- 同步 PermissionRequest 与九种有持久化路径的后台执行使用 `hook_run_started`、`hook_run_finished`。审批仍写 `tool_approval_decided`。后台上下文在 `provider_native_commit` 中以 `async_hook_context` 原生角色交付，`async_delivery` 记录对应的交付位置和消费凭据。八种纯观察事件只维护实例内状态。

Session envelope 只使用唯一当前字段结构，不包含 schema_version、payload_version、canary 或同义版本标记。decoder 只按 event_kind 选择唯一 strict decoder，字段/类型、checksum 和 replay 状态机共同校验恢复事实；未知 kind、未知字段与损坏在 repair、Provider 恢复和 append 前失败关闭。

Session 回放生成有序的工具、Hook、artifact 与结果事实，经校验后供投影复用。Catalog 的元数据入口使用同一 grammar 与 artifact 核验。JournalWriter 在首次文件 Write 前遇到编码或批大小拒绝时保留原序号和可写状态。Write、短写或 Sync 无法确认时仍使 writer poison，Runtime 按已接纳的工具执行和其他提交事实判断后续操作。

Provider native commit 只记录 Provider 已验证的原生增量和 raw usage；紧邻的 `sample_usage` 记录共享五项三态指标。没有同步 Stop 且未选中异步续轮的成功无调用 sample 仍以 native commit、usage 与 terminal 原子提交；带调用的 sample 则把有序 ready facts 放入同一 durable batch，随后按需要 durable 批准决定，再提交 started、result 和 Provider 原生 tool outputs。当前 approval fact 保存 decision source、candidate fingerprint 与安全展示 metadata；Exec 不持久化 PID、宿主环境、输出 chunk 或底层 cause。缺失 usage、错序、遗漏配对或重复调用身份一律 fail closed。恢复只使用已冻结的记录与原生证据，不能将 RuntimeEvent 或 UI transcript 当作 native history。

Session、Provider native/checkpoint 和压缩来源不承担格式版本管理。Catalog 按当前快照结构与完整性重建派生索引。当前没有存量用户或业务数据，直接修改唯一当前格式与 current fixture。未经用户明确指示，禁止引入多版本兼容、历史 reader、迁移器或以 canary/revision 为同义替代的版本门禁；即使未来发布也不能推定获得授权。headless JSONL 是独立外部协议。

Headless JSONL v1 是 stdout 外部协议，不是 Session record：不得写入 journal，也不得在 resume 时回放。headless resume 只复用连续 lease 下恢复出的 Provider-native history，并只发布本次新 turn；`SemanticHistoryView` 仍只供 TUI 等只读消费者使用。

默认不持久化每个文本 delta、spinner 或窗口状态；在 item 完成时持久化最终值。需要崩溃恢复时，可以增加有节制的 checkpoint，而不是把所有 UI delta 写入日志。

### 10.3 Catalog 快照

`internal/session/catalog` 是 JSONL 事实源之上的可重建投影边界。当前快照是按已提交记录时间和 thread ID 双降序排列的强类型 JSON 数组。条目保存根线程或分支的 session/thread identity、journal 相对定位、创建 cwd、Provider family/wire、model、有效服务标识 `service_id`、标题及分支的父线程身份，以及最后一条已提交记录的 timestamp/seq/checksum。prompt、response、native payload、tag、worktree 和全文搜索内容均在投影范围之外。

Catalog 在 `--continue` 路径按以下顺序工作：

```text
Open Catalog lock
  -> descriptor-safe enumerate journals
  -> 对每个候选依次取得一个 Repository lease
  -> Loader / ReplayPlanner / Projector
  -> 释放该 lease
  -> 按需原子发布完整元数据快照
  -> 按工作目录、family、wire、模型和服务标识选择最近的匹配线程
  -> Close Catalog
  -> 使用选中的 thread ID 进入既有 sessionService.resume
```

Catalog 条目投影最后一个线程段的 `service_id`。缺字段的快照从合法 journal 重建。选择器只接收服务是否匹配的结论，不匹配项仍可离线查看。取得目标独占租约后，[恢复入口](../../internal/app/session_service.go)再次核对实录与本次目标，错配时不修尾、不补偿、不联网，也不回退到其他线程。缺少必需服务字段的旧开发日志拒绝恢复，不原地改写。

全部 journal 文件 I/O 在快照发布前完成；协调过程不启动后台 goroutine，也不会同时持有多个 journal lease。busy 的已索引行保持原值，未索引 busy thread 会阻止自动选择，避免静默跳到更旧会话。真正缺失或无效 journal 的旧行会删除；Catalog 不修复尾部；resume 完整验证 replay、Provider 兼容及原生内容后，才在同一 exclusive lease 下显式 Repair、truncate 并 `Sync`。

`catalog.json.lock` 为读取、重建和发布提供跨进程唯一 owner。Unix 适配器通过已持有的私有目录句柄打开快照、锁和暂存文件，在实际句柄上校验归属、普通文件和 `0600` 权限。缺失或损坏快照由已验证的 JSONL 重新投影。发布时在同一目录写入并同步暂存文件，校验目录项身份，原子替换后同步目录。安全或 I/O 检查失败直接返回。无法提供等价语义的平台失败关闭。

`ReplayPlanner.Plan(ctx, loaded)` 和 `PlanMetadata(ctx, loaded)` 使用调用方 Context，共用同一套语义验证。入口、切批、每个语义批次、尾部校验、工具历史各样本和成功交付前检查取消。失败返回空结果。取消和超时保留错误链，分支暂存和回退不能因只读回放取消停用源 writer。上述检查不改变已接纳的持久化请求。列表和预览在内层资源及仓库清理结束后才交付。读取成功时仍检查清理期间的取消，关闭失败单独上报，已返回的校验错误不被迟到的取消覆盖。

完整切批先于顺序回放。`replayCursor` 按线程段校验身份，处理独立运行、受保护的提示检查和压缩前缀，再将前导异步投递后的余段交给启动检查和回合处理。`replayAccumulator` 统一记录原生修订、已提交输入与运行凭据。只有完整回放收集历史、任务和切点。采样分配的调用槽由同组后续结果填充，组间不复用。元数据路径同样验证调用、输出选择、关联、残批和末尾的恢复资格。

`replay_tail.go` 核对尾批中已读到的输入及其前导事实。激活关闭与完整批次共用计划摘要、执行前缀及 Provider 归属校验。复合 Stop 交付中的反馈和纠正输入必须属于同一活动回合。合法残批不消费异步凭据、不推进回合位置，也不安装可见历史。

`activeReplayTurn` 按完整批次替换当前位置。跨采样的调用 ID、预算、异步续轮次数与已占用输入位置各自维护。工具后的输入准备与自动压缩受采样和调用余量约束。第 16 个样本仍可配对或收口，不能再为下一样本准备输入或接纳第 17 个成功样本。只有回放成功后才可读取 `ReplayPlan.TurnRecovery()`，返回值互斥。取出的 `Calls()` 和 `State()` 均与原计划及展示历史隔离。

| 日志末尾 | 主回合结论 | 在线恢复行为 |
|---|---|---|
| 没有活动回合 | `nil` | 仍须结算未关闭的独立运行或手动压缩后的激活检查 |
| 等待初始输入或普通待采样 | `InterruptedTail` | 保留原回合 ID 和开始序号，补一次失败终态。完整无调用异步续轮进入此位置 |
| 工具组等待配对 | `ToolRecoveryPlan`，带原序调用 | 只补未完成的检查、结果和原生输出。结果齐备也须核实原生配对 |
| 工具组已配对 | `ToolRecoveryPlan`，无调用 | 只补对应原因的终态。工具后反馈或纠正输入不重新打开原组 |
| Stop 检查、待反馈或已交付 | `StopRecoveryPlan` | 按已提交前缀补缺失事实。已交付不重送，直到新样本或终态取代当前位置 |

目录协调在投影前核对取消，释放当次租约后才分类。取消中止协调，不计入损坏，不发布本轮候选。`catalog.JournalCloseError` 保留租约关闭失败，宿主按清理失败处理，即使同时取消也不能降级为可重试的刷新失败。预览和列表自行打开的仓库由操作关闭。借用宿主根时只结束本次使用，源 writer 仍由宿主持有。预览先完成全部临时资源清理，失败清空标题和正文。

Catalog 关闭后，app 按所选 thread ID 重新取得 journal lease。`sessionService.resume` 先执行 load、ReplayPlanner、配置兼容性与 Provider-native 校验，随后才可 repair 和转移 writer 所有权。目标已被占用、记录损坏、线程身份或配置不符，或创建目录与该入口要求不符时拒绝恢复。仅标题或更新时间变化不阻止同一线程通过复核。worktree/project catalog、tag、全文搜索、实时索引和 thread graph 仍属后续能力。

`cmd/easycode/sessions.go` 将独立列表路由到 `app.ListSessions`，无需聊天配置、项目指令、Provider 或 Runtime。离线查询、选择器首次打开和显式刷新复用 `loadSessionCatalog`。每次完整协调后，Catalog 通过 `Snapshot` 提供私有有序切片的只读视图。新协调另建工作切片。App 在本次 Catalog 和自有仓库成功关闭后才交付视图与全存储报告，借用仓库仍归宿主。即使协调被取消，也要独立处理关闭失败。

`DiscoverySnapshot.Match` 精确匹配规范化创建目录或覆盖全部目录，先排除聊天源线程，再对显式标题和其他元数据分别做忽略大小写的字面子串匹配。其他元数据依次为 ThreadID、Provider family、wire、模型和创建目录，按单个空格连接。标题不参与拼接。结果保留范围数、匹配数、命中位置与偏好 ThreadID 的全局下标。根线程和分支沿用最后已提交记录的 UTC 时间、canonical ThreadID 双降序。墙钟回拨不影响有效性。`Matches.Page` 只复制指定区间。查询不依赖 Provider 选择条件，`LatestCompatible` 精确匹配创建目录、family、wire、模型和有效服务标识。

离线列表默认每页 20 条，上限 200。续页重新协调后，以规范查询和有序匹配投影的流式摘要复核上页末行的纳秒时间与完整线程 ID。只有相同结果且存在后继时才从下一行输出。游标不携带原始筛选词、目录、标题或正文，不保存进程状态。stderr 的 busy/invalid 统计覆盖全部存储，列表不做修复或补偿。

### 10.4 写入与权限

- JSONL append-only；每个活动 thread 通过绑定 journal handle 的跨进程 exclusive lease 保证只有一个 writer。新建 metadata 或对既有 journal 执行 load/repair 前必须先取得 lease，并连续保持到 writer 完成最终 `Sync` 和关闭 handle；每个 durable batch 连续编号。
- macOS/Linux 从已打开数据根使用 no-follow、descriptor-relative walker 逐级创建/打开日期目录与 journal，并从实际 handle 校验类型和权限；lease、Loader、repair 与 writer transfer 复用最终 journal handle。Windows 等尚未提供等价语义的平台当前明确失败关闭，跨平台实现与真实平台验证留在 P8。
- 文件使用用户私有权限，Unix 下目标为文件 `0600`、目录 `0700`。
- Loader 严格校验 canonical UUIDv7、UTC 时间、checksum、ID 归属、序号和 batch 完整性；只读返回完整 committed 前缀及待修复凭据。显式 Repair 绑定 lease、原始大小与 digest，只允许在完整语义/Provider 校验后截去 EOF 尾部半行或未完成尾批次；截断接收后必须等待 Sync 确定结果，失败 poison lease，不允许跳过中段损坏。
- `sessionService.restore` 只验证并还原数据。预览和分支不取得补偿权限，回退还须检查独立运行、压缩、激活及切点。正式恢复重读事实，先确认主结论，再按条件确认持久性、修复和接管 writer。
- `sessionService.resume` 先补齐必要的压缩或独立摘要终态，再按实际前缀结算后置检查、SessionStart、PromptSubmit 和独立同步审批。普通中断在这里追加 `turn_failed`。只有工具或 Stop 交给已装配的 Runtime 分派一次，成功后刷新历史。独立异步运行的草稿最后逐条提交。任一必需提交失败立即停止，重开按实际持久化前缀继续，不自动采样或重跑工具、Hook。
- 当前 `--resume <thread-id>` 通过日期编码的 UUIDv7 定位文件，恢复 native history 和只读语义视图；不恢复旧 API key、base URL、cwd 或其他动态 world state。
- 仓库已建立不可变的当前文本与 Tool Loop fixture，用于验证 Loader/ReplayPlanner 的读取、续写 prefix 不变、账本顺序和双 Provider 恢复等价性；项目没有线上历史格式，因此开发期旧 fixture 与旧 reader 已删除。未经用户明确要求和新 OpenSpec，不引入历史 reader、迁移器或兼容窗口；不得在 resume 原地改写既有 records。
- exclusive lease 是协作进程间的 advisory lock，不能阻止旧版 EasyCode 或非协作进程绕过锁直接写文件；混合版本运行前必须确保目标 thread 没有其他 owner，绕过锁产生的损坏继续由 checksum、seq 和完整回放校验发现。
- Catalog 快照、`--continue`、离线 `sessions list` 与启动 `resume` picker 已实现；worktree/project catalog、tag、全文搜索、实时索引和全工具 artifact 尚未实现。内部格式继续保持唯一当前契约，不预设未来兼容授权。
- 手动与阈值自动压缩追加独立 checkpoint，保留原始 JSONL。跨协议摘要分支只在目标保存经过授权的历史参考，摘要不构成新的用户输入或授权。
- artifact 文件路径必须防止目录穿越。

### 会话标题事实

`/rename` 经 ChatSession 的 typed `rename_session` 交给 AgentLoop。owner 确认交互会话处于空闲且没有会话交接许可，并检查请求取消、关门和运行 context 信号后接纳，复用同一 lease 和 writer 追加 `session_title_updated`。单条 batch 的 `title` 为规范非空值，`turn_id` 和 `parent_thread_id` 缺省。完整行先验证成员和 batch 结构，Replay 只在活动操作已闭合的边界接受。相同标题为无写入成功。追加 Sync 确认后才更新界面，关闭仍等待最终 Sync/Close。

Catalog 从最后合法标题事实投影快照条目的 `title`，空字符串代表未命名。排序时间继续取最新已提交记录。Catalog 在分页前独立匹配标题，预览从 journal 重新验证并使用独立展示字段。标题没有 Provider 原生 item、普通输入或缓存来源。在线恢复先收口本地补偿，再装配互动标题控制。验收见 [add-session-titles](../../openspec/changes/archive/2026-11-19-add-session-titles/verification.md)。

### 新建根会话

`/clear`、`/new` 和 `/model` 的空白会话选择通过聊天宿主的同一条交接路径创建独立根。TUI 只提交意图和可选标题。源控制循环收口已接纳的后台工作，持有空闲许可时阻止输入、改名及其他交接。宿主绑定请求、源实例和新生成的 SessionID、ThreadID。首次发布前再核对许可、工作区与目录身份。会话服务复用普通启动的 `session_meta` 与根 `thread_meta`，可选的 `session_title_updated` 单独成批。两批在同一个私有文件内回放校验，共用分支的独占租约和排他发布。可写恢复识别相同形态的初始根，修复尾部之前先重验文件和目录持久性。

宿主分别保存发布结果与候选。已保存的根即使未接管，也能在租约释放后通过索引重建发现。发布不确定时保留目标 ID，不激活或自动重试。接受前复核源和候选仍有效，且新根身份、标题与空首屏匹配。接受时一并登记源 `SessionEnd` 原因 `clear`，源成功关闭后才激活目标。目标借用宿主冻结的配置、工作区、项目指令、技能与插件来源，使用最近成功发布的 Hook 声明。会话状态、工具授权、连接和缓存诊断从新实例开始。直接进入时首次真实对话触发 `SessionStart` 的 `startup`，单独重开则为 `resume`。[新会话规格](../../openspec/specs/session/fresh-session/spec.md)

### 会话分支

`/branch` 与 `/fork` 从最新提交建立分支。`/rewind` 复用同一个交接 owner，从浏览到确认持有源的空闲许可。源 writer 通过租约所持描述符提供由 Sync 确认的字节范围。回放以当前线程段已收口回合的 `TurnID` 和首条已提交初始输入的 `InputID` 绑定候选。切点位于该轮 `turn_started` 前的完整批次边界，保留前缀须已有真实输入，并保留确立源归属的分支标记。确认复核浏览身份、源和整个已同步范围的 SHA-256，包括目标会舍弃的后缀。 [回合切点](../../internal/session/historical_cut.go) · [宿主浏览](../../internal/app/picker_rewind.go)

[原生历史转移](../../internal/app/picker_models.go)分成只读准备、独立审阅和发布。浏览和准备不占用交接许可。仅同工作目录、同协议和模型、不同服务的当前会话可进入审阅。取得分支许可后，后台工作已经结清。worker 重新验证完整源记录，只保留 writer、字节边界、序号和摘要等见证，绑定本次请求、源实例、冻结目标和新线程。取消释放许可，已结清的工作不会重启。确认仅消费一次，复制前缀时再次核验见证。活动源重读与其已核实的服务绑定冲突时停写。目标恢复失败不能据此停用健康的源。

[确认页输出](../../internal/tui/model_presentation.go)使用当前终端实例内的递增页号。状态更新为新选择、视口或排版分配页号，渲染只读取。写入边界剥离内部标记，将整帧成功写入终端后才登记页号。只有当前页已送达才允许继续滚动或选择肯定项。这样连续按键不能把多页披露合并成一次确认。

原生分支的目标 journal 原样保留到切点的字节，以单条 `thread_forked` 绑定父子身份、切点序号、前缀 SHA-256、服务转换和标题。起点 `session_meta` 或 `thread_summary_forked` 中的 `service_id` 保持原值。完整与元数据回放按段验证 `service_id` 与 `service_transition`。普通分支和回溯必须用 `same_service` 继承有效服务，授权分支以 `authorized_transfer` 绑定不同服务。Loader 按实际行验证血缘，在最终写入归属与文件名相符后才允许生成修复凭据。

私有暂存通过完整回放和原生验证、文件 Sync、排他发布、目录 Sync 与规范路径复核后确认创建。目标 lease 从暂存持续到活动 writer 关闭。接受交接后，等待源所有者实际关闭才激活分支。发布状态和目标 ID 独立于界面结果保存，终端退出时由既有 CLI 输出安全诊断。复制前缀的分支继续使用该切点的有效原生窗口和任务状态，权限与连接状态由新实例建立。 [分支规格](../../openspec/specs/session/branch/spec.md)

### 跨协议摘要分支

交互式 `/model` 在当前目录匹配、源线程已有真实提交输入时提供 `Continue with a summary`。[宿主](../../internal/app/picker_summary.go)在分支交接许可内结清原有后台工作并复核源日志，冻结当前激活实例、提交范围及完整目标。浏览目录不取得许可。只允许从当前最新切点创建，不能从历史回合、离线预览或 headless 发起。

1. **选择来源**。[回放](../../internal/session/fork_summary.go)确认最近一次已安装 checkpoint 是否覆盖所有对话增量。仅有切窗补充时仍可本地复用，界面明确补充留在源端。正文歧义会停止本次转移。没有覆盖时，用户先确认源端请求、可能的计费和检查。
2. **按需生成**。[源端 worker](../../internal/runtime/fork_summary.go)在许可内复用手动摘要的预算预检、PreCompact 门禁和禁用工具的请求流程。独立操作由 CompactionID 绑定，网络阶段最多 120 秒。接收帧时判定期限，可信终态先冻结计量再校验正文。后续排空期间到期不改写结论。终态和必要的异步结算完成后才交付候选。该路径不要求缩减，不建立 checkpoint，不触发 PostCompact 或 SessionStart(compact)。源端只保存检查、操作和计量事实，`generated` 另存正文摘要值。`failed` 或 `cancelled` 按实际证据记账，恢复补记的 `interrupted` 只能是 `unavailable`。
3. **预检和审阅**。正文必须是至多 256 KiB 的非空白 UTF-8。目标按首批大小、实际配置、工具与扩展目录、工作区指令和普通输出预留预检。仅在内存中编译带最短输入 `x` 的完整请求并计算原生体量，不生成输入身份。配置了窗口时须确认容量足够，未配置时提示容量未知。经[审阅页](../../internal/tui/model_summary.go)展示双方配置、服务、保存影响和完整正文，逐页确认终端已输出后才能授权。取消后释放正文，保留已发生的源端结算。
4. **保存和接管**。授权限本次源提交范围、操作、正文与目标。复核源后，[私有暂存](../../internal/session/summary_stage.go)只写一条 [`thread_summary_forked`](../../internal/session/summary_origin.go)，批次和序号从 1 开始。记录绑定原 Session 和根、直接父、新线程、工作目录、目标服务与模型、父前缀见证、操作来源和正文摘要值。`native_summary` 只存一份目标原生包装。授权字节与暂存回读一致且完整回放通过后才可同步并排他发布。已保存和已接管分别确认，接管取消后仍可按目标 ID 恢复。

目标从默认模式和独立状态开始，标题初始为 `Summary branch`。任务、授权、草稿、检查信任、缓存和计量不从父线程复制。`Ctrl+O` 通过独立的 `imported_summary` 条目查看摘要，引用首批序号，不占回合、输入或原生序号。只有初始摘要时不能采样、再次压缩或派生。首次真实输入沿用目标的 resume 上下文及普通预算。准备、保存、接管与恢复均不请求目标服务。

显式恢复、离线预览和后续派生验证目标自己的起点与后续事实，无需父日志或父服务配置。预览只展示真实消息。`--continue` 的目录协调仍受其他日志的占用与索引状态影响。回放在修复前验证所有摘要来源、计量和包装。未改变的窗口只计算一次实际来源，逐个比对每次声明，普通增量或成功安装使该次回放中的缓存失效。

### 10.5 自动压缩与活动回合

两家适配器的[活动窗口](../../internal/provider/native_window.go)在同一次读取中取得最近一次已确认的摘要、修订和原生后缀。普通采样、输入与续轮、单项工具预检和整组提交各自从真实前驱继续检查。归档内的输入、回合与异步交付身份只读共享，本次候选单独记账。摘要在交给请求编译器时复制，补充上下文不替代真实前驱。原生序号只计普通提交。上下文修订为 `N+C+I`，分别计入普通提交、已安装的 checkpoint 和唯一的初始导入。首个本地 checkpoint 覆盖初始摘要后，`I` 仍计为 1。来源前驱在空白起点使用 `root: true`，摘要起点使用 `root: false` 和 `imported_sha256`，安装后使用 `root: false` 和最近的 `checkpoint_id`。投影与序列校验共用分界规则。压缩预检可以投影保留绝对偏移的完整窗口，活动序列只接收相对偏移为零的后缀。

[压缩预检和实际运行](../../internal/provider/compaction_workflow.go)仍分别重验完整序列，仅实际运行保留校验结果，完成记录确认后与对应摘要一次发布。[恢复](../../internal/provider/native_replay.go)从起点按原顺序核对来源、配对及任务证据，只在成功 checkpoint 处合入新身份。回放使用私有状态，末尾时序及取消检查通过后才一次发布条目、修订、摘要和分界。校验状态不持久化，完整历史、历史样本和转录查询保留原范围。

`internal/context/auto_compaction.go` 是纯值策略，`internal/runtime/auto_compaction.go` 在既有 turn worker 内协调输入候选、一次摘要尝试与普通请求重新预检；不存在并行摘要 owner。策略只使用显式窗口及 byte_heuristic_v1，不猜服务商容量，未配置、禁用、小窗口和 unknown 明确呈现。失败来源与连续三次熔断状态由 Runtime 实例持有，不写 Session。

手动入口取得 Runtime.active，自动路径复用已持有 owner 的摘要骨架。初始输入提交前或完整工具 outputs 后，冻结已领取输入，候选必须 Discard 后才允许 Kernel 摘要，成功后重新准备相同正文和 InputID。同一目标 sample 共用一次尝试额度；sample/call/result 预算不重置。compaction usage 不混入普通 sample usage。

Session 的 compaction_started/completed/failed 具有强类型 scope（manual，或 auto + turn_id + sample_index），checkpoint 保存同一 scope 并验证确定性接续包装。Replay 校验目标采样、工具闭合、同一 sample 不重复压缩，以及摘要和后置检查期间的记录顺序。恢复先收口悬空摘要或后置检查，再处理待交付的 Stop 反馈及活动 turn。成功 checkpoint 恢复新窗口。取消与 completed Sync 竞争时已确定提交优先，后置检查的确定错误会保留任务的续写资格，取消和不确定结果终止后续采样。

自动事件通过 turn worker 的 publication 通道交给唯一 AgentLoop，使用关联原 submit 的 context item；查询观察 coherent committed snapshot，活动阶段显示 compacting，TUI 的摘要完成不代表 turn 完成。可恢复摘要失败只有在确定收口且普通请求重新预检通过时才继续；内部生命周期与 durability 错误停止工作。任务失败后返还 queued auto，strict-next 保持原顺序。TUI/stream-json 使用真实边界，一次性输出过滤摘要控制帧。

## 11. Subagent

### 11.1 已交付的前台委派

普通父回合通过 `agent.run` 委派 Explore 或 Review。用户工作模式独立于内部执行角色。同一采样的相邻两项可组成前台批次，普通读取与其他独占工具仍是屏障。[父调度器](../../internal/runtime/agent_batch.go)复用原调用表，在一到两项按序完成准入后才派发。App 为每次调用装配同服务的独立连接、原生会话、产物存储与四项读取工具。子回合复用输入提交、采样、原生安装和配对，不接管输入队列、通用 Hook、自动压缩或父可变状态。角色指令、项目指令与四工具目录参与稳定指纹，动态任务只进入首输入。

[执行树](../../internal/subagent/control.go)在保留时确定期限，待确认和已确认准入合计至多四次。首轮估算只排除已知放不下的组合。两项都确认才固定平分父剩余 token，余数归前项，未用份额不在批内调剂。每次采样在进入前原子预留，提交后按已知归一化用量独立补足个人和父账，补差先后可能影响后续准入。父侧始终单独结算结果字节。

[单项停止](../../internal/runtime/agent_control.go)只对当前交互宿主开放。父 `tool_execution_started` 已同步并安装历史、保留已确认并登记取消权后才发启动事件。[Ctrl+O 确认](../../internal/tui/agent_confirmation.go)依据终端已写完的目标和选择发起 `stop_foreground_subagent`。序号只用于显示。控制循环核对宿主、会话、直接父线程和活动回合，执行树在同一把锁下核对本地调用 ID、子线程、期限和撤销信号。仅可取走一次本项的取消函数，在锁外调用后按序回复 `stopping`。子终态经核验或已确定未启动时撤销资格。每项在自身清理完成后立即释放期限计时器，名额由父调度器在整批清理结束后统一归还。

前台停止回执不写入历史，不触发父中断，不替代工具结果。首输入前确定取消可在父调用处交付无凭据的 `subagent_cancelled`，实际启动后按私有完成凭据结算。恢复只核验缺失的结果，不能从停止回执或单独的子终态重建凭据和控制权。

父中断传播到两项，独立超时只结束本项。子终答与工具候选以写入方接收为取消边界。执行者负责关闭私有资源，取消和正常收尾共用一个连接关闭者。发布、写入或清理失去确认时，知情方先撤销父结果提交资格并中断同伴，再等待清理。父结果写入只响应这类封锁，已接收的仍等真实回执。父侧排空完成值并等全部执行者退出才释放名额。

每项进度可丢弃，终态可靠投递。后项先结束时，父侧用真实完成序号报告 `awaiting_delivery`，进程内共用一个定时器，按项限频重试。只展示统计，不提前公开结论。详见[使用限制](../usage.md#委派只读调查和审阅)。

### 11.2 私有持久化与交付

父 `tool_execution_started` 绑定子 ID、角色、输入和配置摘要与结果额度。回放时，根、分支和私有线程在同一份历史内共用身份空间，跨回合仍检查重复。`subagents/YYYY/MM/DD/` 下的日志复用同一安全根、暂存发布、独占 lease 和当前批次格式，以 `subagent_created` 起始。真实启动的单回合结束后，`subagent_finished` 绑定终态、最后采样、读取统计和一次冻结的结论。终答从原生采样选择，Responses 排除过程消息，Messages 排除显式非正常停止。父结果不嵌入私有历史，子用量不并入父采样。

共享日期路径按实际目录句柄核验，并发建成和已有目录都要自行确认父目录项已同步。正式目标仍独占发布。父侧只提交已完成的连续前缀，再一次提交整组原生 outputs。回放按已有序号识别一对，拒绝前项已交付、后项未结清时又启动第三项。

当已启动调用缺父结果时，先持父租约，再按调用顺序持有并核验至多两份私有日志，全部通过后才修复父尾或补写。冲突、占用或损坏时保留原状并逆序释放。缺失或合法未完成前缀按 `outcome_uncertain` 补偿，同伴的完整凭据仍按原额度补交。已交付项不再读取私有内容。配对后若再次中断，离线恢复只补缺失的失败终态。普通分支、Catalog、搜索和继续入口只处理用户线程。多轮跟进和继承父任务上下文留给后续设计。

### 11.3 单项只读委派转后台

仅当普通交互聊天的一组调用只有一个委派时，[执行树](../../internal/subagent/control.go)才可能授予一次交接。`watch_background_subagent` 观察当前激活，`background_subagent_update` 提供带修订号的快照。子首输入确认满两秒后，运行时须先发布可交接快照。用户在空稿中按下 Ctrl+B 时，界面核对提示已写到终端且仍指向当前调用，才发送 `background_subagent`。停止、交接与终态撤权在同一把树锁内裁决。[执行者](../../internal/runtime/agent_handoff.go)继续持有原连接、子日志、超时和额度，父回合交出等待责任，名额保留至结算。控制回执不能证明落盘。

| 父日志事实 | 对执行和显示的影响 |
| --- | --- |
| `tool_call_result`，`backgrounded` 与 `subagent_backgrounded` | 原调用唯一的结果是交接回执，含 `A<父 started 序号>`。按实际字节扣原调用预算。回执同步成功后由父会话负责等候子执行者清理。 |
| `provider_native_commit`，`tool_outputs` | 回执配对并安装后才放行父采样，仍有停止权时可用 `stop_background_subagent`。仅中断活动的来源回合会传播到该子任务。 |
| `background_subagent_finished` | 子资源关闭后由[父提交者](../../internal/runtime/agent_settlement.go)独立结算。原行可查看冻结结论，解除修改、命令、MCP 和新委派的等待。[通知](../../internal/tui/background_panel.go)首次完整写出后，离开可见区域或到期即消费。未写出的通知保留，恢复时从已有结算上界开始。 |
| `provider_native_commit`，`subagent_result_context` | [报告](../../internal/runtime/agent_delivery.go)通过 `subagent_delivery` 绑定来源线程、回执、结算、调用、子身份、消费样本和摘要。安装后释放本线程唯一的交接位置。 |

运行时只在普通首输入或工具配对后的可用采样点尝试交付。压缩和适用的 Hook 反馈在前，冻结缓存和请求观察在后。先编译基础请求，再以相同参数预览含报告的请求。仅报告导致容量不足时撤回候选，保留结算和真实输入。报告只带编号、原短描述、角色、状态、结果码、预览和截断标记。两家 Provider 分别追加独立原生上下文，原工具结果始终只配对一次。安装后断流也不重投。空闲、Plan、专用续轮、探测与摘要不能消费报告。

[恢复](../../internal/session/background_agent.go)先验证整条链，缺结算时先核验私有完成凭据，再补缺失的配对及结算。结算后不依赖子日志。已交接且未结算的切点不能建分支。分支可回看切点前已结算的结果，未交付报告仍只属于原线程。已安装的报告按原生窗口参与恢复和压缩。

## 12. Hooks、Skills、Plugins 与 MCP

本地 Skills、原生插件的技能和 Hook 声明、17 种本地命令 Hook 已接入 Runtime/app。已有八种同步路径、独立审批和八种纯观察。`SessionEnd` 只同步执行，其余事件支持显式后台观察。macOS 交互聊天另提供本地 MCP。配置和操作示例见 [Hooks 指南](../hooks.md)。

### 12.1 当前 PreToolUse 命令 Hook

`extension/hook.Loader.Capture` 按用户、项目、显式插件依次捕获有界严格 JSON。`extension/localfile` 与 Skills 共享逐段 no-follow 和打开后的 FD 校验，保留各自的来源权限规则。每份来源最多 64 KiB、32 项，合计最多 64 项。每个事件在同一目标上同步与异步合计最多 8 项。`domain.HookEvents` 固定十七项事件的顺序。[声明入口](../../internal/extension/hook/matcher.go)将配置别名合并到 Patch、Write、Exec 的能力位。领域层校验事件、范围和目标。同步与异步混合超额时拒绝整组。纯异步超额在派发时跳过并诊断，非交互宿主仍按命中状态执行信任门禁。来源 revision 包含规范配置，声明身份还绑定来源、插件 ID、执行模式、模型披露、命令与沙箱策略。授权状态和宿主路径不参与来源身份。

进程内信任请求携带规范声明与目标，不传递本地委托资格。观察事件与异步声明不进入交互信任请求。TUI 按事件、`HookScope` 值和声明引用定位，标签只供展示。刷新时按原引用保留仍存在的详情。若声明消失，先撤销其待确认操作，再退回列表。工具检查计划只冻结调用身份、事件、能力、引用和计划摘要。Runtime 依冻结的阻断项和结果码生成模型预览，补偿未决计划时按已完成前缀或未完成检查的序号定位。已提交的结果沿用原字节。压缩检查与会话启动仍各自核对触发范围和启动来源。

同步门禁在 exclusive 屏障内、候选准备前冻结计划并 Sync。AgentLoop 接受真实触发时的信任响应。用户、项目和原生插件均默认拒绝，授权只在本 Runtime 的 Session 和工作区内生效，按来源 revision 与声明指纹隔离。headless 匹配同步 Pre 时以 `hook_trust_required` 关闭，无匹配不增添门禁记录。

Linux 首次使用有两个[独立命令](../../cmd/easycode/setup.go)。`install --user` 经 app 调用 [linuxinstall](../../internal/executor/linuxinstall/install_linux.go)，仅从当前映像向用户目录进行无覆盖发布。匿名文件写入、逐字节摘要校验和同步后才接纳发布，链接后等待目录同步、写端关闭及身份复核。`sandbox check` 经 [app](../../internal/app/sandbox_check.go) 设置三秒工作期限，在[原有启动器](../../internal/tool/builtin/sandbox_launch_linux.go)执行固定命令，再根据启动、等待和清理证据归类。两者复用 [linuxfs](../../internal/executor/linuxfs/mount_linux.go) 的挂载和文件身份判定，不加载聊天配置或创建会话。检查不承担正式工具审批，程序位置与检查结果不进入模型请求、历史或缓存。

Exec 与 Hook 共用 `executor/process.Owner`，由窄 launcher/handle/clock 注入平台策略，保持独立业务结果、输出与 artifact 策略。Darwin Hook adapter 复用目录 FD、内部 helper、kqueue 注册后放行的启动屏障，采用工作区只读、禁网及最小环境；不存在未受限 fallback。Owner 同时持有 stdin writer、双流 reader、退出观察、原组清理和直接 Wait，Done 只在 owned 清理结束后关闭。Linux 的[原生隔离与发行版 Bubblewrap](tool-system.md#linux-前台命令隔离)共用该 Owner。进程适配层核实辅助进程的身份与回收，Owner 串行裁决命令放行、取消和超时。Hook 进程和宿主 Git 审阅仍限 Darwin。

Session 当前词汇增加 `tool_hook_gate_planned`、`hook_execution_started`、`hook_execution_finished`、`tool_hook_gate_decided`。计划与 started 各自单批；最后成功 finished/gate 同批，终止 finished/gate/result 同批，信任拒绝 gate/result 同批。计划没有 command，结果没有 stdout/stderr/reason、PID 或环境。恢复先消费冻结计划：未开始/成功前缀补取消；started 无 finished 补 Hook 不确定和目标工具 cancelled；不把 Hook started 当作目标工具 started。恢复从 frozen results 补齐原生 outputs，最后关闭旧 turn，不加载配置、询问信任或执行脚本；当前快照随后只服务未来调用。

TUI `/hooks` 从实例快照浏览与滚动审查。`resolve_hook_trust` 处理真实触发，`manage_hooks` 处理空闲操作。瞬态 `hook_trust_requested`、`hook_trust_resolved`、`hook_activity` 分别投影审查、确认和检查统计。`HookHistoryObserver` 与 `HookHistoryEntry` 在成功 Sync 后提供历史详情。浏览、渲染与预审均不运行脚本，不提供原始输出 artifact。

信任审查携带完整声明时，hook_trust_requested 的有界编码预算按 8 KiB 原始 command 的最坏 JSON 转义及封闭元数据计算，不能把合法大命令误作无效事件。只有该请求需要完整命令预算；响应、reset、统计活动、原始长度及精确信任 validator 保持各自限制。

单项 `timeout` 最大 30 秒，一般默认 5 秒，SessionEnd 默认 1 秒。每次纯观察事件的所有匹配项共享 1 秒期限，SessionEnd 共享 1.5 秒期限。工具调用的同步 Pre、PermissionRequest 与 Post 共用 30 秒执行预算，信任等待可取消且不计入。stdin 最大 512 KiB，双输出各 16 KiB，门禁失败的安全摘要最多 1 KiB。同步 Pre 接受退出 0 的空输出、空对象或严格 `hookSpecificOutput`。`permissionDecision` 的 `allow` 是建议，`ask` 强制人工审批，`deny` 只与非空 `permissionDecisionReason` 配对。退出 2 同样拒绝。通过时可给出完整 `updatedInput` 与显式授权的 `additionalContext`。非法组合整体失败。

当前参数改写使用 `domain.HookRewriteContext`/`HookInputEffect` 的封闭 profile 与严格完整对象；`extension/hook` 不依赖 tool 或 Provider。`tool` 提供 O/C/E 纯适配、`InputSelection` 与 `InputResultEvidence`，绑定真实 Session/thread/turn/sample/call，保留原 invocation/call ID、capability 和 wire。Runtime 的 turn owner 持有十能力原调用来源和冻结结果；只有三项 mutation 进入 Pre，后项只能读取已 Sync 的 C，全通过后 E 才进入候选、policy、普通审批、执行及 Post。完成重入只取同一冻结结果，跨 turn/Close 退役。

唯一当前 Pre `hook_execution_finished` 必需 `input_effect`，unchanged 保存相等前后摘要，replaced 另保存至多 16 KiB 的完整规范输入；其他事件禁止 effect。最后成功 finished 与 continue 保持原子，即使返回后取消也不能改写真实 Hook 结果。Session 在 repair 前验证摘要链、来源 profile、门禁/批准/准入、结果 metadata 和说明；两家 Provider 另将原始 ready 与 native 参数逐一对照，使用同一执行证明验证 stored output。前置反馈标明当时所检查的参数与最终选中参数是否一致。异步 Pre 始终只读取 O，反馈单独标明这一点。

`tool_execution_started` Sync 后、executor 前登记唯一真实 `ExecutionAdmission`，Post 与模型说明共享该值，不能以 Post 是否存在推断执行。说明格式与冻结属于 tool 的纯策略，沿同一 base/feedback ticket 核算；候选前预检完整说明与安全终态额度，正常准入结果包含 E，未准入/恢复只含有界状态说明，无变化保持原 bytes。原始 artifact 与 Post typed stdin 使用原结果元数据，不包含说明。

宿主 `PreHooksCommitted` 返回错误并接收不可变计划/前缀/选择，原 ready 只读。成功安装后才发送既有 HookActivity，Pre 分支封闭为 none/candidate/selected/rejected，canonical 块 4 KiB、整体 16 KiB、摘要 160 rune。真实 sequence 使 Ctrl+O 的 `pre_hooks` 页失效，沿用异步 generation 与四页缓存；完整参数只经内存分页和审批自身完整展示提供。宿主安装失败 poison 并停止后续普通副作用，不回滚或重跑已提交检查。理由见 [ADR-0010](adr/0010-pre-tool-use-input-selection.md)。

#### 12.1.1 当前 PostToolUse 与显式反馈

成功后的检查复用同一 Loader/localfile/进程 owner，不增加调度器或模型工具。domain 中事件与 none/model 策略进入声明、信任、计划和运行身份。Post 计划包含有序引用及冻结预算，整体 digest 同时绑定二者；工具候选/普通批准之前完成全部后置信任，headless 仍先返回 hook_trust_required。同步 Pre、PermissionRequest 与 Post 每调用合计 30 秒执行预算，信任等待不计时。

exclusive owner 先 Sync 唯一真实 result，再运行 Post；原 status/code 不受检查失败影响。`tool_post_hook_planned` 和 `tool_post_hook_completed` 独立于 Pre gate，复用的 started/finished 显式关联事件/plan/ordinal。finished 分开保存无正文统计与 content/code/empty 冻结选择；terminal 保存前缀计数、未运行后缀、安全 suffix_feedback、预算终值、规范反馈内容摘要及自身摘要。中间 finished 单批，最后 finished/terminal 同批；未启动后缀不生成运行统计。恢复区分下一项未 started 的 cancelled terminal 与已 started 的 recovery uncertain finished/terminal，保留原成功和已有反馈，不补发后缀提示。

Post stdin 仅投影当前三种工具的真实成功元数据，禁止透传含 artifact 提示的 preview。默认 none 丢弃正文；model 仅接收严格 additionalContext，单项 4 KiB，最终段含来源/包装 16 KiB。ResultBudget ticket 以 reserve/base/feedback/close 分段核算，只在 Sync 后计费；反馈以 durable sequence 去重，close 恰好退休一次调用。Session 从此前事实重算计划 A/R，交叉核验原 result、冻结内容、预算增量与 terminal feedback_digest。

`tool.ModelOutput` 组合冻结真实结果与反馈，Provider 当前唯一 Preparer/Preflight 接口均使用该值。RestoreRecord 的 tool_outputs 必须带经回放校验的输出证据；两家在纯内存中重编码并核对原生输出，保持 kind、call ID、status/is_error、opaque 数据和顺序。反馈只改变历史尾部，不改变工具目录、Skill 元数据或稳定缓存前缀；model 空反馈不扩展已因预留缩短的预览。

`post_hook_committed` 在每个后置批次 Sync、宿主快照安装后发布一次，headless 校验后忽略。HookActivity 的 Post completed/skipped 是聚合投影，不能充当 execution finished；工具主线保留真实终态；列表携带受控 PostHook 摘要，原生提交刷新与恢复不丢失检查状态，迟到的 Pre 活动不能覆盖工具后的检查。详情使用 post_hooks source 与 detail_sequence，旧修订返回 transcript_changed，TUI 失效对应旧页、推进 generation、从该 source 首屏重载并保留工具锚点，仍最多四页且每页 64 KiB。完整设计见[归档变更](../../openspec/changes/archive/2026-11-08-add-post-tool-use-command-hooks/design.md)。

#### 12.1.2 失败诊断与调用级分支计划

`tool.SelectPostHookRoute` 是只读取同调用 `ExecutionAdmission` 和原结果的纯选择。exclusive owner 在 `tool_execution_started` 成功 Sync 后显式返回准入，并随重复编排缓存保留；replay 从已校验 sequence 重建。准入不证明进程已启动。已准入 success 选择 success，error/conflict 选择 failure；无准入或原 denied/cancelled/outcome_uncertain 选择 none。当前取消、配置、期限和恢复模式只控制启动/终态，不能改写选择。普通非零 Exec exit 仍为 success。

`PostHookPlan` 保存 invocation_id、capability、branches、allowance、reservation、digest 以及适用时的 `pre_slots`。分支包含 event、hooks、delivery，按成功、失败排序。同步前置模型反馈与两个可能的后置分支共享一次预留 R，冻结原结果额度 A−R。先保障前置槽，再计算后置提示槽。结算用 `pre_actual` 区分前置实耗，未用余额只释放一次。没有后置分支时也能独立交付前置反馈。后置 terminal 使用 route=success/failure/none，未匹配的后置分支为 skipped/hook_event_unmatched，不生成虚假运行。

失败 stdin 使用独立 typed constructor/strict decoder：公共八字段加 error/is_interrupt=false，无 tool_response；错误摘要仅安全 code，不透传 preview/cause/artifact。输出只能使用自己的 additionalContext。ModelOutput 的后置构造器验证原结果、调用归属、准入、所选分支、引用、ordinal、digest 与冻结预算；普通构造器不接收反馈。两家原生 status/is_error、配对及 opaque history 不变。

`post_hook_committed` 当前只有 invocation_id/plan_digest/detail_sequence/phase。计划未知结果时仅中性投影；实际事件来自已提交检查或 terminal 快照。恢复不读取旧配置、脚本、artifact，不重新授权或执行；已保存 failure/cancelled 终态原样复用，未启动项不制造执行统计或新反馈。Sync 无法确认后 poisoned 门禁也阻止缓存调用重入。实现验收见[失败 Hook 记录](../../openspec/changes/archive/2026-11-11-add-post-tool-use-failure-hooks/verification.md)。

### 12.1.3 Stop 完成门禁与独立交付

`HookTarget` 为封闭的 `tool_call`、`turn_stop`、`compaction`、`session_start`、`user_prompt_submit`、`observation` 联合。运行身份绑定真实目标、事件、计划摘要和序位。Stop 声明使用回合 scope，禁止 matcher，不占工具 invocation 或伪造 InputID。成功无 calls 的 sample 以 `[provider_native_commit(sample), sample_usage, turn_stop_hook_planned]` 保存并 finalize 后，由 HistoryProjector 按真实 turn/sample 精确读取可见正文；没有同步 Stop 和异步续轮时保留原完成原子批次。

StopPlan 只有 checks/unavailable；StopDecision 的 disposition 为 passed/continued/blocked/error/cancelled/outcome_uncertain，来源封闭为 plan/hook。started 独立 Sync，中间成功 finished 独立保存；最后 finished 与决定原子提交，非 continued 决定同时提交唯一 terminal。仅正常 exit0/model 的实际阻断项可生成冻结反馈；通过不保存 reason。取消不改写实际运行结果，同回合最多两次续轮、累计执行 30 秒，样本/调用预算继续累加。 同一回合只有实际接受一次 Stop 续轮后，后续 `stop_hook_active` 才为 true。无调用的答复先检查一次异步续轮资格。若选中，原子提交 sample、usage 和后台上下文，继续采样，再对下一次准备收尾的答复检查 Stop。异步续轮不会消耗或清空 Stop 计数，二者共用每轮 16 次采样和 64 次工具限额。

continued 决定只保存最终反馈字节和来源、bytes/digest，尚未推进 native revision。唯一 input owner 此时领取一次 FIFO auto 前缀，严格保留 strict-next 和附件。`PreparedStopContinuation` 用一个 pending owner/resolution 准备 FeedbackOnly 或 WithSteering；若需摘要，先 discard，再摘要旧完整 committed 窗口，重建同一候选。交付为 `[native(hook_feedback)]` 或 `[native(hook_feedback), turn_inputs_committed(steering), native(user_inputs)]`，成功 Sync 后一次 finalize；native revision 分别 +1/+2，checkpoint 另计。用户候选超限只返还 claim，再检查反馈单独候选，不再摘要；单独反馈请求超限仍履行本地交付，然后失败，零下一普通请求。交付后首次目标采样前禁止再压缩。

两家 Provider 都将 hook_feedback 编译为 user-level 数据包装，保留独立元数据并与 prior 决定逐字节核对。SemanticHistoryView/TranscriptView 使用独立 Hook 来源，只有实际 native 交付才有 cursor；原有 opaque、原生顺序和完整历史不丢失。完整窗口 footprint、压缩来源 digest 与 checkpoint 覆盖已消费反馈。Provider 请求仍只从原生历史编译。

`StopRecoveryPlan` 与工具恢复互斥。所有完整事实、原生来源和 checkpoint 校验早于 repair，lease 连续持有。先关闭 interrupted compaction，再对未开始/成功前缀补计划级中断；started 补实际 ordinal 的 outcome_uncertain。continued 尚未交付时纯编码原字节 FeedbackOnly，保存后关闭旧回合；已交付只补 terminal。重复崩溃不重新执行、不丢反馈、不重计 usage。写入无法确认则 poison，禁止重试或释放 owner。

`stop_hook_committed` 与只读 stop_hooks 详情按 target/plan/detail sequence/phase 绑定，宿主安装快照后通知。TUI 复用异步查询 owner、generation 和全局四页缓存；独立 Hook 条目不进入 recall。headless 校验后忽略内部通知，仍使用现有外部 v1 事件。测试入口为 `internal/runtime/stop*_test.go`、`internal/session/hook_fixture_test.go`、双 Provider `stop_projection_test.go`/`stop_hook_cache_test.go`、`internal/app/stop_hook*_test.go` 与 `internal/tui/stop*_test.go`；[验收记录](../../openspec/changes/archive/2026-11-13-add-stop-command-hooks/verification.md)单独列出平台实测。

#### 12.1.4 压缩前的 PreCompact

手动与自动压缩共用 `runCompactionOwned`。只读基础预检先于计划保存。`compaction_started.pre_compact` 使用 `none`、`invalid`、`planned` 的必需封闭联合，按 CompactionID、scope、来源与匹配指纹关联后续检查。全部声明通过审查后，逐项 Sync 准入、串行运行并保存结果。通过决定在组合重点的最终预算预检后 Sync，网络准入前再次观察取消。清理或写入不确定时停止接纳。

分支摘要的 `fork_summary_started.pre_compact` 复用同一计划，匹配手动范围。这里只使用源端已有的信任决定，缺少授权时停止并引导回源会话审阅。生成前后的请求观察按源端实际调用与已确认终态收口。

检查原文与合并重点不进入检查记录。Session 在完整行解码时检查单记录 batch，回放验证匹配、连续序位、授权披露长度及终态配对。恢复仅补压缩终态，再处理原有 Stop 待交付反馈或 turn 收口。TUI 只接收绑定当前压缩的本地信任和阶段通知，外部 v1 沿用压缩终态。两家 Provider 继续从同一冻结输入编译摘要请求，正常的 OpenAI 握手回退沿用原检查决定。

#### 12.1.5 压缩后的 PostCompact

`runCompactionOwned` 根据冻结来源完成触发匹配，将 `none`、`skipped` 或 `planned` 写入唯一成功记录的 `post_compact` 字段。计划摘要绑定 CompactionID、scope、完整 checkpoint 摘要与有序声明引用。Session 验证当前单记录 shape，Provider checkpoint envelope 沿用现有结构。非交互匹配按 `hook_trust_required` 跳过，继续使用原有 v1 压缩帧。

成功记录 Sync 且新窗口、摘要历史、Context/Cache 投影安装后，本地宿主接收 `post_compact_installed`。运行时完成平台、输入和所有声明的信任检查后，逐项 Sync 准入并由同一进程 owner 串行执行。脚本 stdin 包含真实压缩身份与已安装的语义摘要，退出状态提供安全结果，输出正文随进程收口丢弃。最终的 `post_compact_closed` 单独显示固定分类与完成数。公共压缩终态仍以成功 checkpoint 为准。

回放在实际成功序号恢复 checkpoint，并检查随后有序的后置事实。未关闭前缀由恢复 owner 在同一 lease 下只追加一次关闭，再按既有顺序处理 Stop 待交付或中断 turn。自动续写在检查关闭后使用已安装窗口，按既有预算、取消及 Session 健康状态决定是否开始下一 sample。 [运行时实现](../../internal/runtime/post_compact_hooks.go) · [回放实现](../../internal/session/post_compact_replay.go)

#### 12.1.6 SessionStart 上下文交付

首轮由原回合 owner 在自动摘要及真实输入预检后消费实例的来源。新建根线程使用 `startup`，创建并进入分支或恢复根线程及分支使用 `resume`。`compact` 由同一压缩 owner 在 PostCompact 收口后消费已安装 checkpoint。逐条独立信任完成后串行运行，只采纳显式授权、结构校验及预算通过的完整模型包装。共享 runner 负责真实进程和双流的清理。

Session 使用 `session_start_hook_planned`、`session_start_hook_started`、`session_start_hook_finished` 和 `session_start_hook_closed`。只有 applied 关闭携带 Provider 原生 `session_start_context`。激活上下文和真实 initial 输入在同一批次 Sync，compact 闭合是检查点后的独立记录。手动压缩锚定真实 CompactionID，自动压缩沿用真实作用域。两家 Provider 通过逻辑前驱保持原有采样与工具配对，完整请求维护已提交上下文的原生顺序。宿主根据关闭真实序号增加只读详情，当前窗口更新独立于最近联网请求的计量。恢复先校验批次与原生证据，再在同一 lease 下本地结算未关闭前缀。 [设计](../../openspec/changes/archive/2026-11-24-add-session-start-context/design.md)

#### 12.1.7 UserPromptSubmit 输入门禁

首轮、工具后追加及 Stop 待交付纠正使用同一个 turn worker。冻结配置按事件选出声明。逐项审核后，命令以受限 stdin 获取当前输入原文，运行时间每回合合计 30 秒。首条输入如果全部被拦截，直接结束回合，下一次合格输入仍可触发待处理激活。现有 claim owner 按原有序列返回拒绝项，继续持有通过项的身份和额度。已接纳的 Stop 反馈可单独交付。

`user_prompt_submit_hook_planned`、`user_prompt_submit_hook_decided`、`user_prompt_submit_hook_closed` 以及该事件的 `hook_execution_started` 和 `hook_execution_finished` 都是单记录批次。显式启用模型反馈时，只有通过项的受检上下文才能绑定原 InputID 进入原生输入。被拒项、退回项和用户历史取回均不夹带检查文本。通过项随后使用普通、SessionStart 或 Stop 的原生交付路径。完整和 metadata-only 回放共用受检 ID 与输入关联校验。恢复在同一 lease 下本地补齐检查收口，再处理 Stop 和回合尾部。外部 v1 继续用既有 `turn.failed` 和 `input.status`。 [运行时](../../internal/runtime/prompt_submit_hooks.go) · [回放](../../internal/session/prompt_submit_replay.go)

#### 12.1.8 PermissionRequest 与最终候选

`runtime.decideApproval` 先看策略和既存文件授权。同步 Pre 的 `ask` 将可直接放行的候选交由用户确认，也会阻止沿用 session grant 与本次代批。策略拒绝仍然有效。只有交互式审批确实待决时才派发 PermissionRequest。输入绑定同一请求、最终候选和指纹，异步只观察。同步返回空值或空对象则沿用普通审批。`hookSpecificOutput` 中 `hookEventName` 必须匹配，`decision.behavior` 可为 `deny` 或 `allow`。拒绝、信任失败和运行错误都不能放行。所有同步检查均通过后才考虑最早的有效委托。

仅用户级同步且范围只含文件的声明可申请单独委托。必须从实际打开的 FD 验证当前用户归属、单链接与无其他来源别名。受托命令运行在只读系统资源和 stdin 的更窄环境中，无法读取工作区、用户或插件脚本，也不能联网。一次批准只绑定本次 Patch 或 Write 最终候选，不能安装会话授权。其他来源的允许仅供参考。Exec 每次由人决定。审批事实以 `decision_source=hook` 和计划、序位、代码证据指向同一请求。未完成的运行只做本地补偿，恢复不重新询问或执行。

#### 12.1.9 后台运行与模型交付

`async` 默认为 false。SessionEnd 禁止声明该字段。其他事件可在已预审后进入实例的后台执行队列。命令收到准入时冻结的输入，实际读取的工作区可能随后改变。后台不能改参、拒绝、续写 Stop 决定或代批。最多 4 个运行、32 个等待，PreCompact、PreModelRequest 和 Notification 要求立即获得槽位。异步 PreCompact 只在压缩已决定且尚未发起摘要请求的窗口准入。无槽或过期跳过，不补跑，也不伪造 started。异步 PostCompact 和 SessionStart 等连续检查点、同步计划与关闭链结束后再派发。

八种原有事件及 PermissionRequest 的异步执行、同步 PermissionRequest 使用独立 `hook_run_started` 和 `hook_run_finished`。进程只向 owner 回报结果，写入、预算和结果接纳由当前回合、压缩或空闲循环串行处理。取消、交接和关停保留清理责任直到运行实际结束。恢复只补齐必要的中断事实，不恢复旧实例的待交付队列，不重跑命令。

只有 PreToolUse、PostToolUse、PostToolUseFailure、UserPromptSubmit、SessionStart 的后台模式能显式选择 `feedback=model`。正常退出 0 且严格匹配事件的 `additionalContext` 才可能入队。单项最多 4 KiB，待交付最多 32 项、64 KiB，单批最多 16 KiB。按准入次序选择就绪项，双 Provider 在初始、工具后或单次续轮的合法位置预检原生提交、窗口和请求预算。只有实际进入原生历史后才记录 delivered，这不代表 Provider 已收到。仅有后台反馈不会启动空闲请求。待交付状态、配置 revision、命令和授权不进入稳定前缀，已交付正文只改变关联历史和请求内容指纹。

#### 12.1.10 观察事件

Notification、SessionEnd、Interrupt、StopFailure、PreModelRequest、PostModelRequest、SubagentStart、SubagentStop 属于纯观察。无论同步或异步都只接受提前审查的授权，结果只留在实例内，不写运行记录、不送模、不恢复。Notification 对仍在等待的审批、问题和回合后空闲状态计时，真实交互重置或抑制提醒，重绘不算用户活动。SessionEnd 只对真正活动的交互实例退役一次，区分 exit、shutdown、resume、branch、clear，使用有界同步清理。Interrupt 依据实际接受的父回合中断或整轮停止，StopFailure 区分提供方和流错误。模型请求事件按采样或压缩的逻辑请求成对观察，不按 SSE 片段或握手回退重复发送。

#### 12.1.11 宿主管理与配置发布

`chatEnvironment` 持有 `runtime.HookCatalog`，`InstallHookCatalog` 给每个新实例独立的内存授权。`/hooks` 按事件、匹配范围、声明、详情与最近状态逐级查询，单条可直接进入详情。现场审查默认拒绝，空闲预审默认取消，Esc 不写入决定。预审、委托、重置、停用、恢复和重载经空闲许可与输入、运行、压缩和交接互斥。请求校验当前版本和声明身份，过期回包不能改变新选择。

重载重新读取用户和项目文件，插件仅复核启动时的源根、清单摘要和已绑定路径。全部成功才对宿主和后续实例发布一个新快照，任何失败保留旧快照。变更来源撤销原授权、拒绝、停用和委托。仅用户文件委托资格失效时撤销委托。停用清除决定，恢复必须重新审查。重置、撤销及来源变化使受影响项尚未交付的反馈失效，已经提交的原生历史保持原样。

#### 12.1.12 尚未开放的十三项事件

下列事件需要另行补齐真实生产者、消费者、失败处理与验收，当前均不接受配置。

| 尚未开放的事件 | 必须先建立的真实触发源和验收条件 |
| --- | --- |
| Elicitation、ElicitationResult | MCP 会话、请求 ID 与用户响应、拒绝或取消配对。问卷无法提供 MCP 生命周期 |
| PermissionDenied | 独立策略拒绝及可安全披露的原因，区分人工拒绝、Hook 拒绝与执行错误 |
| TaskCreated、TaskCompleted、TeammateIdle | 任务稳定身份、增量转移和协作成员生命周期。现有 TodoWrite 和 update_plan 只替换整表 |
| WorktreeCreate、WorktreeRemove | 实际拥有工作树的创建、回滚和释放，验证归属。会话分支只复制历史 |
| CwdChanged、FileChanged | 目录切换或文件监听服务，覆盖外部变更与去重。单次工具写入不代表所有文件变化 |
| ConfigChange、InstructionsLoaded、Setup | 配置事务、可追踪指令装载或明确安装入口。仅手动重载 Hook 不产生这些事件 |

### 12.2 当前本地 Skills

固定 user/project 根提供严格静态 frontmatter、稳定 metadata catalog、`/skills`、显式附件与按需 Skill/同来源资源读取。附件和工具结果保持双 Provider 原生恢复；技能不授权命令。显式 plugin 来源已并入同一 Skill 入口；system 来源、path activation、allowed-tools、model、context=fork 和隐式资源激活仍为后续目标。来源读取与 Hooks 共用 `extension/localfile`，正文加载、authority 和 catalog 生命周期仍由 Skill 自己持有。

### 12.3 本地插件的技能和命令声明

`plugin.Sources.Load` 只消费用户本次明确提供的最多 32 个目录，逐段 no-follow 打开并持有实际根 FD。首个存在的 `.easycode-plugin/plugin.json`、根 Agent Plugins plugin.json、`.codex-plugin/plugin.json`、`.claude-plugin/plugin.json` 阻断其后格式；不合并、不猜名、不联网。受限 importer 共用严格 metadata 校验，外部声明归一化为 `extension.Contribution`（逻辑来源、贡献 revision、规范 roots 与窄 opener），原生 Hook 另用受限的 `extension.PluginHook` 绑定。`extension/skill` 消费边界且不导入 plugin。

本地与插件在旧 turn reconciliation 后发现，`Runtime.InstallInputSources` 在开始工作前恰好一次安装 catalog/preparer。app 在最终策略、冲突及目录纳入结束后组合 `PluginListEntry`；模型、`/plugins`、`/skills` 与补全共享一次发布。所有 New/getter/render 无 I/O。来源 owner 最多 16 个在途借用，受控 handle 持有本次同一 Skill 目录与所有文件，实际身份、类型、manifest/主文档/副文件摘要和私有存储祖先关系均绑定 FD；插件根不能扩大为任意资源根。

主文档和副文件共用 16 MiB 启动读取额度；受控结果将实际读取量与可用正文分开，一致性失败或读取后取消仍保留计费依据，不返回被拒绝的正文。原始枚举和候选另有分层额度，无效条目不能绕过总预算。

首次显式 Close 关闭接收门并启动唯一 cleanup worker，取消并强制关闭在途常规文件，等读取栈和全部已启动关闭完成，再关闭原根并发出固定 Done。每个文件与 handle 通过有界内存状态选唯一关闭者，锁外执行回调、I/O 和等待；不在 sync.Once 回调中隐藏阻塞关闭。Load 取消同步回滚临时资源，不启动 worker。app 先停止宿主/Runtime，再等待来源 Done，最后释放 artifact.Layout；覆盖尚未进入 admission 的 PrepareInput。

EasyCode/Claude 使用实际目录调用名；Codex/Agent Plugins 保留合法 frontmatter 引用名。Agent Plugins 只扫描默认 skills 的直接子目录；其他格式支持集合或单技能根，均不递归。本地裸名优先级不变，插件只有一层 `plugin:leaf`。Codex 副文件 `agents/openai.yaml` 的 allow_implicit_invocation=false 与主文档禁止取或；interface 注解不执行，依赖/产品策略拒绝。副文件存在性与原始 digest 参与新读取校验及复合附件 revision，不能覆盖冻结有效 metadata。

原始 manifest/main/sidecar digest 只用于来源校验；目录相对绑定和有效策略构成附件 revision；模型目录仍只包含实际发送的 Skill metadata。正文未调用前不污染前缀，只有真实 Content 或有效 metadata 变化才改变相应请求指纹；仅私有 revision 变化保持模型 bytes 与历史内容指纹。恢复只消费冻结附件/result，不加载旧来源，不新增 schema、工具、事件或安装 record。详细字段、额度与可运行示例见 README；回归见 `internal/extension/skill/plugin*_test.go`、两家 `plugin_restore_test.go`、`internal/app/plugins_test.go` 和 `scripts/plugins-smoke.py`。

原生 `.easycode-plugin/plugin.json` 可选 `"hooks":"./hooks/hooks.json"`，相对插件根绑定一份受限的严格 JSON。启动时隔离文件非法的整个插件。外部 manifest 只导入静态技能。插件无自动信任、代批、路径展开或额外沙箱读权限。`/plugins` 显示贡献与错误，按 `h` 可进入该来源的 `/hooks`。只有技能行可填入调用。

marketplace、安装更新、插件脚本执行、插件贡献 MCP、Agent、commands 贡献、自动热加载和整插件启停仍待独立设计。手动重载只替换 Hook 声明，不重新扫描技能。[技能包首次交付记录](../../openspec/changes/archive/2026-11-13-add-local-plugin-skills/archive.md)

### 12.4 MCP

[本地服务](../usage.md#连接本地-mcp-服务)按聊天激活实例持有。App 只在 macOS 交互实例装配 [Owner](../../internal/extension/mcp/owner_darwin.go)。浏览和管理分开，`manage_mcp` 走现有空闲许可。确认绑定当前激活、操作、来源、模型目标与候选代次。管理操作在锁外准备，回到会话循环一次发布。App 关闭时先取消并等待操作，再收回连接和挂载。会话切换与恢复不继承授权。

包名由声明解析器识别。受信宿主经用户单独批准后访问公共源。npm 的 Arborist 只经匿名管道查询已登记元数据，uv 只使用本地只读 wheel 集合。安装与运行分别使用[专用启动器](../../internal/executor/stdio)，进程禁网。已核验的依赖锁及安装树留在私有缓存，连接只使用已审阅的实际程序和只读快照。刷新工具撤销旧选择，更新资料须重新连接。

服务发现与工具调用由[同一个连接](../../internal/extension/mcp/rpc_peer.go)处理。Runtime 在接纳操作时捕获权限上界，每次采样复核后只收缩。模型只接收共享的后缀。Anthropic 保留最后内置工具的断点，Responses 请求属性变化时发起完整创建。工具执行与记录见[工具系统](tool-system.md#本地-mcp-工具)。

## 13. TUI 与 REPL

### 13.1 技术方案

Bubble Tea 根循环消费有序的 `ControlItem`。模型只保存操作身份和撤销能力。宿主 [chatOperations](../../internal/app/chat_operations.go) 在 `tea.Cmd` 真正运行时交接会话寿命，操作返回即归还。准备取消、控制器接纳、输入取回、指定回合停止和手动压缩取消分别结算。查询接纳不等于快照已到。Hook 管理继续使用直接回执。历史展示通过宿主有界查询读取，不反向构造 Provider 请求。

每个交互宿主只有一个寿命交接循环，不为每条命令启动额外工作者。切换接受时先封闭来源，不再向来源派发窗口消息。关闭时停止操作入口，取消会话并排空控制器，等待已登记借用结束后按原有顺序释放资源。首屏预载使用候选的准备期限。控制流订阅、文件索引和本地计时不计入短操作。

[根模型](../../internal/tui/model.go)负责唯一的控制订阅、挂载身份、[焦点优先级](../../internal/tui/chat_focus.go)和停止目标。[有序控制](../../internal/tui/chat_control.go)先验证请求、会话和回合。尚未开始的失败可以结算对应请求，已开始的回合只接受自身终态。压缩按专属身份处理。丢弃过期控制项仍须续订一次，普通回调不能另起订阅。[外壳](../../internal/tui/chat_shell.go)负责候选发布和挂载代次，聊天侧验证首屏、查询线程和新建根。退役期间仅外壳更新尺寸。

[接纳回执](../../internal/tui/chat_control.go)中的 `starting` 已占用请求身份，只有 `queued` 输入可取回。回合标识尚未发布时先保留停止意图，等同一请求开始后定向中断一次。自动压缩与所属回合共用[停止句柄](../../internal/tui/operation.go)，手动压缩独立。终态撤销未执行的停止命令，交付失败撤下等待提示并保留已确认的阶段。等待停止期间，迟到的阻塞交互不能再提交决定。

- [聊天布局](../../internal/tui/chat_space.go)一次分配正文、阅读提示、输入、候选、工作状态与操作提示。编辑器以字素和终端列宽计算插入点。[终端帧](../../internal/tui/terminal_frame.go)把估排、实测几何和实际写出分开。只有整帧成功写出且范围仍匹配时才允许命中控件。渲染器下次写出前先恢复绘制位置。模式切换由外壳串行交接，普通输入、粘贴及终端报告共用一个可撤销输入通道。
- [主线导航](../../internal/tui/transcript_navigation.go)在当前挂载内维护最多 50 项，邻页按 25 项查询。按仍在屏内的来源决定能移走多少项，剩余项最多借用一个可回收的查询页。宿主维护过滤后的有序索引和同轮问题引用，支持直接读首段。活动输入按 InputID、调用按 invocation、文字按本次采样实际发布的字节区间接到正式游标。无法核实时保留提示。定位不参与 Session、外部 JSONL 或请求编译。
- [长正文](../../internal/tui/transcript_range.go)按来源与真实字节偏移读取，每页至多 64 KiB。主线读取用户输入走独立来源，不能复用带附件的详情正文。读取、反向和直达共享一个可撤销目标，旧回执不得接管当前阅读位置。
- [转录](../../internal/tui/transcript_state.go)管理实时增量、已提交窗口、推理交接、详情与阅读位置。[四页预算](../../internal/tui/transcript_pages.go)覆盖主线、列表、正文、已保存输出和预取。发起补读前仅探测，返回时重新核对当前保护页。跟随底部时，只有主线需要补读的助手回答按完整游标享有较新正文优先权。交接期间按新主线判断，交接后按可见回答判断。阅读锚点独立于正文缓存。退出详情后，用户消息、推理和分页分片可回收。主线在当前窗口内保留已确认的分页状态，避免重复自动补读。优先回收离屏页，满载时只有完整的新回答可以替换最早的可让出可见正文。回看时优先保护锚点及可见范围内可直接展示的完整助手正文。命令结果按完整页键关联输入和首个可读流，只预取缺页。主页面先安装，附加页按余量保留。首个主线页迟到时优先回收可选输出流。命令结果首页加载和安装时都按调用及输入来源保护已展示的原输入。补读与在途结果争用最后一页时，退出审阅后再恢复可见回答。对应页成功入缓存后清除预取失败，随后逐出按预算提示折叠。[审阅详情](../../internal/tui/turn_review_detail.go)以当前列表为准，确认结果后才读取正文及预取。审阅与 Ctrl+O 均按调用和已安装的来源序号识别迟到通知，保留未变的在途读取与位置。主线按计划和提交序号独立推进后置检查，保留工具终态。App 从同一份冻结结果向列表、结果正文和授权读取的保存输出提供适用的模型缩减、搜索范围和历史摘要提示。结果预览仅用于结果首页。输入查询与缓存键区分首次前置检查前后的表示，App 按快照核对 `OriginalInput`，错配返回 `transcript_changed`。工具详情、用户消息和工具活动的阅读锚点不占用 Markdown 文档名额。返回主线时恢复排版，只补读缺失的可见单页。跟随底部时优先排版最新完整回答，回看时优先锚点所在的完整回答。进度增量无需查询。
- [详情浏览](../../internal/tui/transcript_browser.go)首次打开按完整游标匹配主线阅读锚点，范围外的位置通过排他上界精确加载。没有目标时初始详情查询保留最新范围，主线首项只描述已筛选的主线页。显式提交、新检查点和 SessionStart 关闭序号推进详情范围。切换到显式上界时，范围须覆盖本次挂载已安装的最新详情，主线仍独立确认提交。向上翻页的有效空回复只确认当前上界已到顶。列表失效时沿用原查询方向与游标刷新，按条目身份恢复选择，保留向下边界。首次定位或刷新时，已选项离开当前页且仍在查询上界内，可以该项为首行补查一页。实时推理按提交绑定的完整游标定位。当前页已有对应的正式行时移除临时行，保留正式顺序和选择。页外绑定仍按原选择刷新，定位失败明确提示，主动翻页不恢复旧选择。同一范围刷新后仍然到顶，上界推进后允许再次向上查询。工具或检查更新会淘汰过期列表页，若游标能证明该调用在查询范围外，则保留在途翻页。新提交推进列表上界，正在阅读的已提交正文保留到退出，返回列表时按原选中游标刷新。压缩后的最新页可能包含后续记录，已安装的检查点与页面上界分别保存，旧提交不能回滚压缩窗口。
- [主线开合](../../internal/tui/chat_folds.go)把工具调用和结果绑定到同一 invocation，连续成功的读操作以组首为键。已提交的可读思考按同一原生样本的真实游标附着给一个主线节点，活动块依照提交绑定交接。宿主在查询锁外生成有界副本，最多 4 KiB。思考不额外占用主线的 50 条记录。详情、变更审阅和原生历史独立于开合状态。
- [底部审批](../../internal/tui/approval_view.go)与编辑器共用聊天主线。审阅正文与固定选项使用同一份行预算，历史滚动锚点和草稿独立保存。终端以实际输出确认选择、滚动与焦点的显示代次。开合只响应同一有效布局的标题点击，审批滚轮只移动正文。
- [编辑器](../../internal/tui/composer.go)维护草稿、召回和两种候选。[提交分派](../../internal/tui/chat_composer.go)在执行本地命令前确定返回稿。[输入队列](../../internal/tui/input.go)按 EntryID 结算接纳、认领、返还与取回。任务面板借用阅读锚点，退出时保留期间新增的历史和输入。缩放只重算布局，不发起文件检索和历史补读。
- [回合审阅](../../internal/tui/turn_review.go)从 Session 回放取得最近开始的本地回合，分支不继承审阅目标。运行时以已确认的回合开始切换显示范围，首条输入提交后才读新轮。[转录投影](../../internal/app/transcript_projection.go)遍历主线时，由[单轮索引](../../internal/app/turn_changes.go)登记本地工具位置。App 从同一快照生成整轮统计和当前页，协议校验页内身份、文件摘要与统计关系。通知触发合并刷新，TUI 按当前调用的检查序号核对正文。审阅和 Ctrl+O 各自提供标题和状态，共用[详情布局](../../internal/tui/transcript_browser_view.go)与四页预算。短屏保留标题、模型缩减和搜索范围提示。输入或保存流加载或失败时利用空出的正文行显示读取状态。成功后按可用行列合并保存状态与分页说明，列宽不足时优先保留完整状态。查询不扫描 journal，不改写原生历史。
- 审批、问卷与 Hook 信任独立管理编辑和匹配回执。根按进入时的焦点交付一次按键。帮助、目录、状态和任务等面板只维护各自选择与快照。任务进度可以更新已打开的任务面板，不能改写冻结的转录，也不能重绑聊天身份。

#### Hook 浏览和聊天切换

[Hook 浏览器](../../internal/tui/hook_browser.go)持有当前浏览期的选择、确认、滚动、忙碌快照和返回目标。普通入口与插件入口共用一次打开流程。管理宿主只取一次 `HookView`，按当前 epoch 续订 250 ms 刷新，静态来源只展示声明。退出后旧 tick 失效，保留[声明和统计](../../internal/tui/hook_declarations.go)。重定位按完整 Reference，拒绝其他激活或更早代次的快照。同一版本仍能更新忙闲和运行状态。声明失效时撤销确认，优先返回仍存在的事件。插件仅接收按事件汇总的计数，自行按事件定位返回行。摘要清空时不再提示入口，也不会把原选择转成技能操作。信任结果只改变匹配声明的显示。

[管理动作](../../internal/tui/hook_review.go)以提交时的版本构造命令。整份重载无须选中行，单项操作须带声明引用。[根模型](../../internal/tui/hook_management.go)通过原有命令范围交付。请求期间暂停安装轮询快照，撤销后仍等待真实结果。面板按请求 ID 和提交时的 Expected 接收回执，再读取一次最新视图。宿主退役可结束本地等待，外壳按挂载代次丢弃旧聊天消息。

通用控制只受真实在途操作和输入变更等条件约束。Hook 管理额外检查本次浏览的 Busy、管理能力、尺寸和待领取或已领取输入。[会话切换](../../internal/tui/chat_resume.go)还需排除所有未处理输入、标题写入和待投影的推理设置。已退回的输入仍阻止切换，但用户可以查看来源。[推理设置](../../internal/tui/effort.go)按请求分别跟踪写入。编辑草稿或查询只替换当前反馈，写入在交付失败、拒绝、已接纳后收到匹配快照或宿主退役时结束。新建根会话在接收前复核一次。未指定标题的新根允许标题为空，仍须核对独立身份、空历史、查询绑定和请求标题。分支必须有合法标题。[Runtime](../../internal/runtime/resume_permit.go)决定是否发放许可，接管后来源退役失败也不能重新接受输入。

### 13.2 当前视图与剩余目标

当前提供只读帮助与快捷键速查、用户/assistant 流式 Markdown、代码/表格/原文阅读、思考与工具原位开合、前台 Shell 进度、输入区 Patch/Write/Exec 批准、结构化问卷、Hook 浏览/信任、上下文与缓存面板、会话状态与用量面板、压缩边界、Ctrl+O 分页详情、会话命名、启动和聊天内恢复选择器、历史回合分支，以及命名配置之间的原生历史转移和跨协议摘要分支。视图保持无 I/O，按需查询由宿主处理并用身份/generation 拒绝迟到响应。

启动 thinking/display/summary 与普通输出配置已经实现，effort 由 thread owner 为每次操作捕获，`/context` 展示来源与当前捕获；其余运行中推理切换、自动后台派发、MCP elicitation、子代理与任务清单联动、跨祖先段或回合内切点尚未实现。测试中使用真实 PTY 验收界面，不表示模型命令工具支持 PTY。

### 13.3 REPL 行为

交互 `Plan Mode` 由 AgentLoop 接纳显式目标。`ChatSession` 串行化模式设置、输入准备和会话交接，worker 完全收口且队列为空才可切换。工作模式与 effort 各自选值，启动普通操作时组合为同一冻结策略。工具声明、上下文估算、Provider reducer 和 Runtime 的样本准入使用同一允许集合。两家普通 Plan 请求分别在 `system` 或 `instructions` 发送固定规则，原生历史沿用当前结构。摘要保持专用请求并按实际请求独立预算，前后窗口比较使用该操作的普通 Plan 策略。[Runtime 规格](../../openspec/specs/runtime/plan-mode/spec.md)

方案审阅从当前已提交的终结采样单向投影。适配器核对各自的完结证据，AgentLoop 在成功终态和 worker 清理后才发布会话内通知。确认请求只携带方案身份，AgentLoop 原子消费候选、选择 Default 并通过普通输入路径启动实施。获批原文进入该回合的唯一初始输入，排在自动摘要窗口之外。确认的 context 只参与接纳判定，实施 worker 继续使用会话 context。TUI 通过同一控制流确认模式，并在普通输入提交成功后显示历史条目和加入召回。 [终端规格](../../openspec/specs/tui/plan-mode/spec.md)

当前多行输入由 `internal/tui/composer.go`、`composer_input.go`、`composer_layout.go` 和 `composer_history.go` 组合实现。composer 拥有 UTF-8 正文与字素边界光标；同一不可变布局供视觉行移动、视口和无色光标渲染复用，普通移动与重复 View 不重建布局。历史以写时复制保留至多 100 条/8 MiB，直接消费 SemanticHistoryView，不执行 Session I/O。编辑和输入校验共享 `replace`，没有通用 editor registry 或新的宿主接口。

Model 的渲染、按键与补全共用焦点判定。问卷、Hook 信任及审批优先于只读面板，保留被覆盖面板的位置与草稿。composer 先处理显式换行和反斜杠续行，再处理补全或 slash 提交。内部 Runtime 控制消息只执行一次补全、Markdown 与查询后处理。普通活动 turn 期间可编辑并 Enter 自动追加。ChatSession 的交互模式只有一个长期 Outputs 消费者，Append 接收强类型 InputDraft，返回不是正式 transcript 事实。pending 快照冻结到 admission response：拒绝保留正文/光标/历史，接受后记入 recall 并清空草稿；只有 UserInputCommitted 才将对应 InputID 的正文移入 transcript。Up（空草稿首行）/普通 Esc 原子取回 queued 项，Ctrl+C 或无 queued 的 Esc 按界面已显示的 turn 身份定向停止。活动回合中，即使只读面板打开，Ctrl+C 仍提交一次停止。有 returned 时，Ctrl+R 每次只取回队首一项，Ctrl+D 每次只丢弃队首一项，均不自动执行。状态副本与 returned 共用 64 条/16 MiB 本地保留额度，uncertain 不允许取回重试。布局与用户 transcript 的控制字符只在显示副本转义，实际输入除 TUI 的 CRLF/CR → LF 外保真；headless 保留原换行。

#### 当前线程的输入搜索

[查询编辑](../../internal/tui/search_query.go)与 F04 选择器共用单行校验和字素删除。[编辑器搜索状态](../../internal/tui/prompt_search.go)借用打开时的不可变召回切片，首次非空查询按完整原文去重并折叠 ASCII。后续查询只更新命中位置。导航只改变选择，显示围绕命中截取至多 2 KiB 的片段。关闭或退役释放索引和快照引用，不需要额外的 Session 读取或后台任务。

[按键分派](../../internal/tui/prompt_search_keys.go)与[速查](../../internal/tui/help_view.go)共用 `promptShortcut`。聊天编辑器没有返还项且允许搜索时，Ctrl+R 才打开搜索。搜索独占按键，审批、问卷及 Hook 信任可暂时覆盖它。搜索沿 `chatKey.local` 处理，撤销文件候选并保留在途操作的有效事实。[布局](../../internal/tui/prompt_search_view.go)同时决定行数、插入点和可接受性。[终端帧](../../internal/tui/terminal_frame.go)将选择代次纳入已有几何判定，整帧写完后才允许回填，编辑框重新显示前消费连续的确认键。审批结束后的连续回车由[原有审批保护](../../internal/tui/command_input.go)处理，搜索显示 `Release Enter`。

[召回窗口](../../internal/tui/composer_history.go)区分本地命令、已接纳对话和已提交的实施输入。默认对话仅在首词需要区分技能与正文时关联 `EntryID`。当前回合的 [`EventUserInputCommitted`](../../internal/protocol/input.go)（`user_input_committed`）按 `InputID` 确认意图。迟到的意图确认和 Plan 实施正文通过写时复制同步到[待恢复的草稿](../../internal/tui/input.go)，已打开的搜索仍使用原快照。切换线程时 `clearInputHistory` 一并清空编辑器和待恢复草稿中的召回窗口。没有宿主身份时，解绑转录即清空旧窗口。

回填先核对同文草稿的原样确认与首词保护，再与历史分支共用 [`restoreHistoricalInput`](../../internal/tui/rewind_draft.go)，通过一次 `composer.replace` 还原完整输入并使旧文件候选失效。技能和文件仍由用户再次提交时的原路径准备。选择器、历史分支和 Provider 原生历史各自保持原有边界。

#### 工作区 Git 差异审阅

交互 App 通过 [chatRoots](../../internal/app/chat_environment.go) 按需创建一个 [WorkspaceGitDiff](../../internal/tool/builtin/git_review.go)。同一宿主切换聊天时共享准入位置，最多运行一项、保留一个最新等待者。TUI 只依赖 [列表与详情接口](../../internal/tui/workspace_diff.go)和 [domain 值](../../internal/domain/workspace_diff.go)。查询沿用聊天操作的撤销、关闭与等待，列表和详情各自从调度起计时 5 秒。取消后仍由原进程 owner 负责终止、排空与最终回收。无法确认清理时停止接纳后续审阅。错误随工作区关闭汇总，旧面板关闭不丢失清理结论。

[Darwin 仓库绑定](../../internal/tool/builtin/git_repository_darwin.go)从实际工作区描述符验证最近标记、私有存储隔离、管理目录和祖先规则。关联工作树须验证公共目录与反向关联。刷新和详情在运行 Git 前核对原观察的仓库身份。[直启路径](../../internal/tool/builtin/git_process_darwin.go)复用 Exec 的准入与进程组控制，独立运行系统 Git，不使用 Shell 就绪协议。沙箱仅为进入目录开放文件系统根和工作树根目录本身的数据权限，可能枚举根目录项名称。中间祖先只开放元数据及必要规则文件，不授权兄弟文件正文。配置重定向、外部程序、网络和写入不在授权内。缺少可信程序或隔离条件时拒绝执行。

[状态解析](../../internal/tool/builtin/git_status.go)保存最多 2 MiB 的 NUL 分隔记录和来源偏移。每页最多 50 项，使用原始路径字节定位，取消刷新保留原列表。安装新列表或退出时撤销旧选择。仓库不可用、授权失效或无法确认进程清理时立即清空旧列表与详情。索引中的 [Gitlink](../../internal/tool/builtin/git_submodule_darwin.go) 单独验证指向，外部管理目录无授权时保留受限状态。未跟踪的嵌套工作树折叠为单个目录。[详情查询](../../internal/tool/builtin/git_detail.go)按来源核对状态、对象和属性。对实际 blob 校验内容身份，对 [规则来源](../../internal/tool/builtin/git_detail_rules.go) 区分规则未设置与对象缺失。磁盘侧复用稳定读取并重新打开路径验证，预览与 Patch 共用[行比较和变更块](../../internal/tool/builtin/line_diff.go)。只有审阅允许有标记的截断，审批仍要求完整候选。

面板拥有独立的请求身份、选择和[阅读窗口](../../internal/tui/workspace_diff_preview.go)。它不占用常驻状态查询及转录页缓存，阻塞决策优先。浏览不会轮询或生成工具、Hook、RuntimeEvent、Session、Provider 和缓存事实。`/changes` 仍从已提交工具调用审阅本轮。详见[工作区审阅使用说明](../usage.md#查看工作区-git-差异)。

#### 会话状态与用量面板

沿用 Claude Code 的双入口页签交互，借鉴 Codex 对窗口和累计用量的区分。每次打开由当前交互宿主通过 [ChatSession.QueryStatus](../../internal/runtime/status.go) 提交一次 `query_status`。AgentLoop 读取同一次发布的窗口与线程用量，补入普通请求的工作模式、当前操作捕获的 effort 和后续选择值，依序发出接纳回执和同一 RequestID 的 `status_snapshot`。窗口观测失败时仍可查看累计用量。查询不重算请求、不读取文件、不访问 Provider，也不进入外部 stream-json v1。

[协议](../../internal/protocol/status.go)规定载荷和完整事件均不得超过 32 KiB。常规模型标识可读，超长或格式不符的值只保留 SHA-256 摘要。状态、任务、方案审阅和转录使用[聊天宿主身份](../../internal/tui/chat_scope.go)。状态、上下文和缓存共用[面板查询](../../internal/tui/panel_query.go)的请求编号与失效规则，压缩命令独立提交。

版本和已确认标题由 [TUI](../../internal/tui/session_status.go) 在打开时冻结。完整命令打开后清空，改选不同首词时按可见高亮分派，保留原稿和光标。切页、滚动和缩放共用一份快照。审批、问卷和 Hook 审查结束后回到原页。Esc 只关闭，Ctrl+C 按当前活动身份请求取消。

#### 输入区常驻状态

[正式挂载](../../internal/tui/chat_shell.go)后，聊天的 `Init` 在启动唯一的控制流读取链时，通过宿主短操作调用 [ChatSession.WatchStatus](../../internal/runtime/status.go)。交互宿主只接纳一次 `watch_status`，先交付 `watching` 回执和同一请求的首份 `status_updated`，再合并后续变化。观察身份在存续期间占用，不占输入队列，不消费审阅邀请，不阻止会话交接。登记调用返回后，观察随宿主存续，由控制循环在退役、脱离或关闭时释放。

仅持有交接许可时，来源仍可登记观察。交接取消后沿用同一观察。接管确认后，许可关闭一次性信号，唤醒原控制循环撤销观察和待发项，来源在实际关闭之前也会拒绝迟到的登记。目标挂载后独立登记。

[AgentLoop](../../internal/runtime/agent_loop.go) 复用单次查询的设置与普通窗口投影，省去父线程与累计用量。操作、模式、选择或已安装窗口变化后，在完整状态转换及队列调度结束时比较值。唯一待发项通过原有输出通道按需交付，必达回执、审批和终态继续走原路径。文本分片不触发状态构造，观察不增加历史遍历或预算规划，不写入 Session、缓存、诊断或外部协议。

[TUI](../../internal/tui/status_line.go) 用挂载代次、会话、线程和登记请求隔离观察。模式由模式或审阅确认推进，捕获按输入请求、回合或手动压缩身份关联。自动压缩保留所属回合的捕获。确认新操作时移除失配值，终态后只读保留匹配捕获至实际清理更新，取消仍按实时目标处理。观察不结算命令反馈、不触发正文补读，也不修改面板快照。

[状态行](../../internal/tui/status_line_view.go) 复用模式行的高度，按终端列宽给可执行动作、警告、effort、任务补位与模型分配完整片段。它与 Status、Context 共用[有效输入上限和已用比例](../../internal/tui/context_display.go)。上限等于普通窗口扣除输出预留和安全余量，先按整数比较是否到达上限，再计算已用比例。自动压缩阈值沿用策略实际结果。

#### 同轮输入与持久化边界

AgentLoop 单 owner 管理 auto/strict-next 共用 FIFO；strict-next 每条独立 turn，自动前缀可共享初始 turn。完整工具输出持久化并安装后，可在下一次采样前领取自动前缀。Stop 的 `continued` 决定提交后也可领取一次自动前缀，作为随反馈交付的用户纠正。两条路径都不重置 16 次采样和 64 次工具调用的上限。每条独立 InputID，RequestID 只用于控制响应，实际 turn 身份由 claim 决定。

宿主先经组合 InputPreparer 冻结 Skill/文件；输入再经 UserInputPreparer 纯内存候选历史、Context 预算和 Provider 请求编码预检，并在 writer 接纳前冻结、验证强制提交事件及有界摘要，再提交相邻 `turn_inputs_committed` + `provider_native_commit` batch；Sync 成功后 finalize 并发出 UserInputCommitted 与 committed 状态。可预判超限返还输入且不改变历史；网络失败保留已保存输入；无法确认 durability 则 uncertain/poison，不自动重试。single writer 的接收线性化、lease 与 cleanup owner 继续生效。

Provider 当前 native kind 封闭为 `user_inputs`/`sample`/`tool_outputs`/`hook_feedback`/`session_start_context`/`async_hook_context`，sample 不再携带用户输入。原生 user_inputs 保存有序独立消息及 turn/placement/target_sample_index/input_ids、可选的 `skills` 以及必需的 `files` 和 `prompt_contexts` 数组。两个数组都可以为空。Session 输入事实只保存关联，无正文和 RequestID。SemanticHistoryView 按真实 TurnID 投影有序强类型消息，InputID 不进入请求 bytes/token fingerprint。PreparedUserInputs 和 PreparedToolOutputs 仅共享私有 resolution 生命周期骨架；Provider 编译始终读取原生历史，不反向使用投影。

input-only 崩溃尾部先在本地 durable 收口；工具安全点的 steering 尾部复用现有工具补偿路径，不重跑工具或自动联网。内存队列与 returned tray 不持久化，重启不猜测未保存输入。外部 headless JSONL 仍为 v1，自动 admission 增加 entry_id，input.status 不含正文；一次性 text/JSON 过滤新增内部输入事件。


已实现多行、字素编辑、显式粘贴与有界历史。粘贴识别以 Bubble Tea 解码后的事件为准。原始终端缓冲和 RuneError 的限制见[踩坑记录](../roadmap/pitfall-log.md)。当前本地命令为 `/help`、`/changes`、`/diff`、`/model [current|名称]`、`/status`、`/usage`、`/cache`、`/context`、`/compact [instructions]`、`/effort [level|auto|reset]`、`/skills`、`/hooks`、`/plugins`、`/mcp`、`/tasks`、`/rename [标题]`、`/resume [thread-id]`、`/clear [标题]`、`/new [标题]`、`/branch [标题]`、`/fork [标题]`、`/rewind`、`/plan [off|review]`，显式 Skill 使用 `/<name>` / `$name`。已支持命令和显式 Skill 的首词补全。`/mcp` 仅在 macOS 提供本地服务管理，其他平台显示限制。支持命令控制的 macOS 和 Linux amd64、arm64 交互宿主另提供 `/ps`。尚无 `/provider`、`/permissions`、`/agents`、`/cost`、`/doctor`。`easycode resume` 是独立 CLI 入口。

`/rewind` 只向终端投影有界摘要和回合编号。确认先创建分支，源 owner 完成关闭并激活目标后，才将原始用户正文作为临时草稿放入编辑框。未编辑时普通提交键只打开默认返回的发送确认。实际编辑或主动选择原样发送后，强类型输入草稿依据原首词是否保留，选择普通分派、正文或显式 Skill 解释。新输入按当前工作区和权限准备附件，冷恢复使用普通空编辑框。 [终端选择器](../../internal/tui/rewind_picker.go) · [草稿回填](../../internal/tui/rewind_draft.go) · [输入契约](../../internal/domain/file_mentions.go)

## 14. 配置与密钥

当前首个可用配置格式为用户级 JSON，默认路径为 `~/.config/easycode/config.json`，也可通过 `--config` 指定其他路径：

```json
{
  "provider": "openai",
  "base_url": "https://example.com/v1",
  "api_key": "...",
  "model": "..."
}
```

- JSON 提供基础值，非空 `EASYCODE_*` 环境变量逐字段覆盖；默认文件不存在时允许纯环境变量启动。
- 包含明文 API key 的 Unix 配置文件必须使用用户私有权限，例如 `0600`；读取后立即包装为 secret type，并在 String/GoString/slog/JSON diagnostic 中脱敏。
- macOS/Linux 以 no-follow 和非阻塞方式打开配置文件，避免等待 FIFO 写端。普通文件类型、大小、内容与权限均基于同一实际描述符。Windows 等缺少等价安全打开能力的平台明确失败关闭。
- `easycode doctor` 复用[配置加载](../../internal/config/config.go)的单次检查。配置包决定检查顺序，通过[只读结论](../../internal/config/inspection.go)提供允许展示的字段来源、检查进度及已确认策略，[App](../../internal/app/doctor.go)补充各适配器编译支持，CLI 输出报告。帮助、用法与报告复用命令行的管道借入、取消和归还逻辑。该路径不初始化聊天、存储、扩展或网络服务。
- 配置文件路径、JSON 正文和 key 不进入 Provider 请求错误或 TUI snapshot；显式配置文件缺失时不得静默回退。
- 配置包对合并后的 `base_url` 统一拒绝用户信息、查询与片段，包括空查询和空片段。当前不提供自定义 header/query 配置面。错误不回显地址中的敏感内容。
- 不实现账号登录、设备码、OAuth 或订阅系统。

## 15. 日志与可观测性

必须区分：

1. Session transcript：可恢复的业务事实。
2. Diagnostic log：调试 runtime/provider/tool 问题。
3. Telemetry：可选 metrics/traces，不参与恢复。

P8 目标是使用 `log/slog` 建立结构化日志上下文，并在需要跨进程 trace 时从 telemetry 边界接入 OpenTelemetry。当前 telemetry logger 仅为经批准的 TODO 占位，尚未接入生产运行路径：

```text
session -> turn -> sampling attempt -> provider request
                         -> tool call -> permission -> execution
                         -> hook run
                         -> compact
```

日志要求：

- Authorization、API key、cookie、敏感 header 永不输出。
- 请求正文默认不记录，仅在显式安全诊断模式写入脱敏副本。
- tool output 和文件内容按大小限制与敏感规则处理。
- 日志轮转，不能产生无限增长的单文件。

## 16. 测试策略

### 16.1 单元测试

- StreamReducer 状态转换。
- request canonicalization 和 cache fingerprint。
- context ordering、token budget、tool pairing。
- permission policy、path validation、result truncation。
- plugin/skill/hook parser。

### 16.2 Golden/契约测试

- Anthropic 和 OpenAI request JSON。
- SSE 任意 chunk 边界拆分。
- thinking signature/encrypted reasoning 的无损 round-trip。
- tool call/result 顺序。
- cache marker/key 和 prefix fingerprint。
- 唯一当前 Session 结构、固定 bytes 与损坏恢复；仅在用户另行要求并批准兼容设计后增加迁移测试。

### 16.3 集成测试

- mock provider 下完整 turn -> tool -> continuation。
- stream 断开、重试、取消、超时。
- 权限拒绝不产生副作用。
- JSONL 写入、崩溃尾部修复、resume/fork/compact。
- hooks、skills、plugins、MCP 生命周期。
- subagent 并发、限制和取消传播。

以上条目按对应 Roadmap 阶段启用。当前已落地双 Provider 文本 stream、Session/restore/headless、可重建 Catalog 快照 与 `--continue`、descriptor-bound 配置与 journal 安全、不可变当前 fixture，以及架构静态门禁；不得把未来条目视作现有测试覆盖。

### 16.4 TUI 测试

- 固定终端尺寸的 snapshot。
- reasoning/tool/diff/permission/session picker。
- 按键路由、粘贴、多行输入和中断。

### 16.5 完成门槛

逻辑变更必须补充匹配层级的测试；bug 修复必须包含回归测试。实现完成后至少执行：

```text
make verify
```

涉及 provider、context 或缓存时还必须执行对应 golden/cache regression suite。

质量门由 `scripts/test_suite.py` 统一计时和管理测试进程，全量普通与经审计的必要 race 顺序执行，所选测试强制运行一次。各阶段通过 Go 枚举并保留当前构建模式的二进制，以标准 `test2json` 执行分片；保持包目录、TestMain、参数和失败退出语义，阶段结束或失败后清理临时二进制，避免重复链接。app 按当前平台自动发现的顶层入口分片，保留 TestMain、子测试与环境隔离；其他包共享同一有界调度；高 RSS 的两个 Provider、Runtime、Session、Tool、TUI 包另有限额并提前交错执行，构建与测试分别限制 CPU 并行度。同设备以硬链接保留二进制，跨设备或不支持时复制。普通完成清单必须与全部 Test/Example/Fuzz seed 清单一致；默认 race 仅编译关键清单涉及的包，并执行 `scripts/race_policy.json` 精确列出的关键并发入口；新增普通测试不自动参加，清单失效、重复或当前平台为空时报错。复杂数据矩阵的 race 代表场景复用原 helper 与实质断言，全量 race 可通过 `make test-race-full` 执行。失败、取消与超时停止派发并由唯一 owner 终止和等待进程；调度器的真实子进程回归位于 `scripts/test_suite_test.py`。完整流程默认无总耗时限制，正值 `TEST_BUDGET` 仅供诊断；保留单进程超时与业务 deadline，报告全部阶段的实际时间，不能用结果缓存或缺失平台证明通过。

严格 JSON 在 `internal/codec/scan.go` 中先完成标准语法及无损校验，再按需要索引调用局部的字段范围。基础验证不物化数组值，字段枚举只保留一层；typed record 校验复用嵌套索引，最后仍使用固定 Sonic 配置解码。索引不跨调用缓存，公开字段结果独立复制，canonical 编码和所有权契约保持。`scan_test.go` 使用独立 token 参考实现做差异 fuzz，`benchmark_test.go` 观测小对象、嵌套记录和大文本的普通/race 成本。

Session record 写入复用 checksum envelope 的 Sonic 字节，追加固定 checksum 字段后仍检查完整大小。HookToolInput 在同一次调用中复用已校验的 Sonic 编码计算规范 digest；能力为封闭常量，摘要 envelope 只补齐固定字段结构。HookInputEffect 和 HookFinished 的嵌套编码使用局部 RawMessage，避免反复调用子对象编码；不跨调用缓存，不修改 Sonic/race 检测。Hook 编码差异 fuzz 位于 `internal/domain/hook_encoding_test.go`；固定 current fixture 与双 Provider 恢复/cache 等价继续由完整质量门覆盖，Session 旧编码路径的独立对照矩阵已在测试精简中移除。

## 17. 设计模式使用边界

推荐模式：

- Template Method：共享 turn lifecycle；Go 中只允许“骨架持有策略接口”的组合形态，禁止依赖 struct embed 后覆写方法模拟动态分派。Go 的方法 shadow 不会让基类方法内的 self-call 分派到外层类型，编译通过但运行时可能静默失效。
- Strategy：provider request、stream、cache、compaction 策略。
- State：SSE reducer 和 turn 状态机。
- Command：runtime command 和 tool invocation。
- Observer/Event Bus：RuntimeEvent 到 TUI/session/telemetry。
- Repository：session store 和 index。
- Decorator/Pipeline：hooks、telemetry、policy 包裹工具执行。
- Adapter：Claude/Codex plugin manifest 导入。

设计模式用于明确变化边界，不得为了模式而增加空壳接口、单实现层或无意义的工厂链。

## 18. 架构不变量

以下规则属于硬约束：

1. Provider 原生 item 不通过通用扁平消息反向重建。
2. UI 不依赖 Anthropic/OpenAI wire 类型。
3. HistoryProjector 是 native history 到 SemanticHistoryView 的单向只读投影，不能反向构建请求。
4. ToolExecutor 不包含 UI 渲染代码。
5. 缓存相关集合必须稳定排序、稳定序列化。
6. 工具调用必须有唯一 call ID 和幂等 ledger。
7. JSONL 是 session 事实源，Catalog 快照可重建。
8. API key 和敏感 header 不得进入日志、错误或 session。
9. domain/protocol 层不包含网络、数据库和终端副作用。
10. 禁止上帝类、上帝包、循环依赖和跨层捷径。
11. 每次逻辑变更都需要测试、自检并保持全量测试通过。
12. Provider request canonical bytes 由 Provider compiler 唯一生成，transport 只发送不可变快照。
13. Session 当前 draft/decoder 强类型且按 kind 与当前字段结构校验，不通过 `any` 或反射 registry 传播核心 payload。
14. 配置与 Session 的类型、权限和 symlink 安全判断绑定实际打开句柄；无法提供等价语义的平台必须失败关闭。
15. 生产包级 `var` 只允许私有 sentinel error 和编译期接口断言；依赖方向、核心动态类型与占位 reachability 由 `internal/architecture` 的 AST/import graph 回归守卫。
16. 项目指令在正式装配聊天时从进程启动目录安全发现，首次成功加载后冻结。快照供 ContextPlan 和 Provider 临时请求使用。快照与来源投影不得直接写入 native commit、Session、RuntimeEvent 或语义历史。模型自行复述的内容仍按原生历史契约保存。

## 19. 架构决策和踩坑记录

需求、契约和实施工作统一由 OpenSpec change 管理；任何契约变更必须先完成 `explore -> propose -> review/confirm -> apply -> verify -> archive`。ADR 不承担任务管理，只记录已经接受且需要长期保留理由的重要架构选择，至少包含：

```text
背景
约束
候选方案
最终决策
代价与风险
缓存影响
迁移/回滚方式
验证和回归测试
```

ADR 存放在 `docs/architecture/adr/`，模板见该目录的 `README.md`，并与产生该决策的 OpenSpec change 双向引用。实际开发中遇到的 provider 兼容、缓存失效、流式边界、工具幂等、终端渲染和 session 恢复问题，统一记录到 `docs/roadmap/pitfall-log.md`，并关联 OpenSpec change、修复提交、测试和 ADR。


### 交互式会话选择与离线投影

启动选择器和普通聊天经 `runInteractiveProgram` 进入 `tui.StartupModel`，在同一个 Bubble Tea Program 中组合选择器与 Chat Model。配置与 cwd 在启动时冻结。项目指令在首次创建或正式恢复会话时加载。`assembleChatModel` 由普通聊天和选择器共用，工具、审批、上下文、缓存与 transcript 消费逻辑保持单一实现。

`pickerOwner` 串行持有当前聊天、至多一个候选、最新意图和最终完成信号。聊天内恢复从 AgentLoop 取得空闲许可，覆盖附件准备、待处理队列、turn/compaction worker 和直接变更控制入口。目标持连续 lease 恢复，并准备控制实例和已验证的首屏。唯一接管点后先等源 writer 实际关闭并释放 lease，再显示目标和启用输入。子模型命令以激活代次隔离，旧消息和退出意图无法驱动新实例。

`chatEnvironment` 持有启动配置的指令和扩展快照，以及经过实际描述符身份校验的 workspace 与私有数据根。宿主在候选和活动实例结束之后释放这些根。授权、Hook 信任、effort 覆盖和短期缓存观测按每次激活初始化。`recoveryAttempt` 独立记录此前持久化结果与最终关闭结果。接管前，候选清理确认成功且源仍健康时可恢复源输入，已完成目标修复和维护继续保留。接管后，关闭超时仍由原 owner 等最终完成。

一次浏览的 `pickerRun` 独占已协调视图和当前匹配位置。串行 worker 在锁外生成候选，通过来源、代次和取消检查后才安装。成功协调和匹配的请求号分别标识快照和结果。协调期间编辑合并到最终筛选，刷新失败后须在原快照上重新匹配。TUI 只保留当前页与最多一张相邻页，每页 50 条。预取可提升为前台定位，按可见行数累计位移。预取、改词和换范围均不读盘。回源、交接与退出释放本次浏览状态。

列表操作先按快照、匹配、全局位置及完整 ThreadID 核对行。启动恢复在目标租约下用已选行的创建目录复核，目录变化时在修复前拒绝。聊天内继续限定启动目录，`/resume` 传完整 ID 时直接定位。正文不入 Catalog。`previewSession` 在 descriptor-bound lease 下 Load/Replay、恢复顺序及压缩用量校验，关闭句柄后才发布预览；不用 resume、writer、Repair、artifact 或 Runtime。`provider.StoredHistoryReader` 是有实际消费者的单向离线接口，两家独立 reader 与正式恢复共享私有 native 校验和压缩来源计算，无连接、凭据或新增 capability。

选择理由、参考工程版本、预算和验证方案见 [启动选择器设计](../../openspec/changes/archive/2026-11-04-add-interactive-session-picker/design.md)、[聊天内恢复设计](../../openspec/changes/archive/2026-11-19-add-in-chat-session-resume/design.md)和[元数据检索与分页设计](../../openspec/changes/archive/2026-12-26-search-and-page-session-metadata/design.md)。这是一块恢复入口的完整切片，不代表 P5 整体完成；Markdown 已由独立切片交付，被动推理阅读和命令/Skill 补全和当前会话分支已由独立切片交付。

选择器接收以 owner 锁内对操作/父取消 done channel 的非阻塞检查为线性化点；此前已取消的结果不能进入 Chat。资源仍由同一 worker 持有到最终关闭，不在锁内调用 context 实现或执行关闭。预览的原文预算和安全展示预算分别裁剪，任何省略都保留可见标记；展示不会持有被截掉的大字符串 backing storage。短屏确认允许滚动目录，选项不可辨时撤销继续选择，短屏预览允许滚过状态头部。


### 本地 Skills 当前边界

`extension/skill.Local.Load` 显式建立有界来源快照，使用 no-follow 描述符逐段打开、实际句柄类型校验和全文摘要检测文件变化。`domain.SkillCatalog` 只持有元数据；`skill_catalog` 是 project-stable 来源，正文通过用户附件或 `skill.read` 工具进入历史尾部。

宿主在 AgentLoop admission 前调用共享准备服务；队列保存原文与单份 `SkillAttachment`，预算同时计费。两家 Provider 保存独立文本块与 `input_metadata.skills` 关联，不从展示投影重建请求。Skill 的工具事实复用 `tool_call_ready`、`tool_execution_started`、`tool_call_result` 和原生 outputs；当前结果字段为 `skill_input` / `skill_metadata`。附件/结果在 Sync 后可见，恢复不访问来源文件。Runtime 从当前 turn 已提交输入派生短期资源资格，不写独立授权 record，结束 turn 即清除。

### 助手正文的流式 Markdown 投影

已提交的助手正文在只读 transcript 上携带 `AssistantPresentation`。Responses 逐项把 `commentary` 和 `final_answer` 映射为过程说明与答复，其他合法阶段、缺省阶段、Messages 文本和未提交增量都保持中性。主线和详情从同一个列表对象取分类。正文页按 cursor 关联，语义历史、会话选择预览、事件、存储和请求不增加字段。阶段前缀、标题等级与工具缩进先扣列宽，再按原文定位。终端样式逐行闭合，C/C++ 与现有围栏共用扫描预算和实例缓存。

TUI 在 Update 中按消息身份准备布局。未提交文字按本地身份追加，持久化正文按 transcript cursor 读取。两种来源按已提交序号交接，查询等待期间保留可见行。阅读位置使用原文 UTF-8 偏移，缩放终端和切换原文时按新行宽定位。推理详情按扣除状态提示后的可见行数限制滚动。同一推理块提交时交接可见首行的位置，切换条目时从头显示。主线和详情直接使用排版行携带的原文偏移，排版预算不足时显示的节选也保留这些偏移。

Goldmark 的块起点与围栏闭合事件决定稳定前缀。未闭合围栏先展示代码，收口后由实例词法扫描器着色。扫描器和语法树共享 32768 个节点预算，布局、映射和高亮容量共享 2 MiB。主线、历史列表、正文与命令附页共享四个查询缓存位置。超出单页的持久化正文通过原文字节范围查询浏览。

展示状态由 TUI 实例拥有。继续采样时由 Provider 自身的 native history 还原请求。交互与缓存契约见 [Markdown transcript 规格](../../openspec/specs/tui/markdown-transcript/spec.md)。


### 命令与 Skill 输入补全

`internal/tui/completion.go`、`completion_state.go` 和 `completion_view.go` 分别负责不可变候选/范围/匹配、实例焦点状态及安全有界布局。`WithSkills` 使用冻结展示条目，过滤不可显式调用及非获胜来源，保留 manual-only Skill；模型 SkillCatalog 不承担手动补全目录职责。

Model 在 Update 中先准备补全占用，再准备 Markdown 与 hydration；主线高度扣除实际候选行数。composer 的内存编辑 revision 和字节光标标识解析缓存，不持有旧完整草稿。恢复草稿统一经 `restoreComposer` 按当前终端尺寸准备布局并失效解析缓存，不能把不同快照的相同编辑序号当作相同正文。Esc、paste 与 modal 返回有短 token 抑制，流式增量和 resize 不清除抑制。命令/Skill 状态与发布后不可变切片随 Model 值复制；文件来源的单 worker 与 typed 查询端口由“工作区文件引用与来源 owner”一节单独说明，没有全局 registry。

名称替换使用既有 `composer.replace`。Enter 接受内置候选时执行对应命令，接受 Skill 时只填入，Tab 不提交。进入 Skills/Hooks 浏览时保留打开前草稿，返回不被尾部补全空格改写。只有正式提交才进入原有 Prepare/admission/Sync 链。UI 的候选、选择和布局不进入 Provider 请求、Session 或稳定缓存前缀。验证依据见 [补全设计](../../openspec/changes/archive/2026-11-06-add-command-and-skill-completion/design.md) 与同 change 的验收记录。

### 交互帮助与快捷键速查

TUI 的 `isHostSlashName` 统一保留 `help`、`changes`、`diff`、`status` 和 `usage` 等命令名，不改变非交互输入的 Skill 解析。Commands 和 Skills 按当前宿主挂载后的补全目录展示，不重扫来源或读技能正文。帮助和 `/skills` 共用调用拼写，同名技能分别显示 `$help`、`$changes`、`$diff`、`$status`、`$usage`，插件限定名仍可用 `/qa:help`。目录不可用时两页明示状态，手输 `/help` 仍可查看 General。[目录与展示](../../internal/tui/help_view.go)

聊天编辑器统一处理 Enter。显式换行和回填草稿的首词保护优先。普通 Enter 按当前可见高亮分派。无论完整输入 `/help` 还是从前缀选中帮助，成功打开后都清空命令并结束输入历史浏览，不记入输入历史。参数错误或等待方案实施启动时，保留接受候选前的原稿、光标与历史位置。[按键分派](../../internal/tui/chat_keys.go) · [帮助控制](../../internal/tui/help.go)

关闭、完整帮助和速查是三种互斥状态。问卷、Hook 信任和工具审批可临时覆盖完整帮助，返回时保留各页的浏览项。方案就绪不抢占焦点。速查复用 General 的快捷键说明，焦点留在聊天编辑器。输入框可编辑且为空时，单按半角 `?` 切换速查，Alt 组合键和粘贴不触发。等待方案实施启动或取消清理时禁用速查。Esc 只收起当前帮助界面。Ctrl+C 按活动回合或手动压缩的身份定向停止，空闲时在完整帮助中只关闭该页，在速查中退出程序。

每帧聊天视图共用一份[布局预算](../../internal/tui/chat_space.go)。输入区、固定状态与可见队列优先，速查至少需要 24 列及两个剩余行，最多占六行。失去焦点或空间不足时收起。队列只提示当前可操作的输入，补全或速查占用 Esc 时不提示用它取回队列。[转录视口](../../internal/tui/transcript_viewport.go)统一确定显示、翻页、交接与正文补读的可见范围。帮助独占的按键不触发补读，在途结果与后续输入仍按原流程处理。

### 工作区文件引用与来源 owner

`domain/file_reference.go`、`file_mentions.go`、`file_attachment.go`、`file_search.go`、`file_summary.go` 分别持有引用/选择、共享 lexer/草稿、冻结正文、元数据查询和展示摘要的封闭值。构造/decoder/validator 纯内存。原文、Skill、文件独立，正文仅由显式交互草稿解析。文件候选识别同时考虑 domain 保留名与交互宿主命令，`/help @src`、`/status @src` 和 `/usage @src` 不启动发现。对应的美元前缀调用沿用显式 Skill 的引用规则。TUI 的 `file_completion.go` 复用 composer.replace、安全展示与视区预算，在 Update 交换元数据请求；最多一个结果等待路径，workspace/session/composer/目标/request/index revision 全部相容才可接受，按完整路径保持选择。新请求先撤销旧行资格，接受只编辑且把光标移出完整引用。

`app.workspaceInputSource` 用纯内存构造和显式 Start/BeginClose/Close 拥有一个搜索 worker、最新查询槽和一个内容准备 gate。同锚点保留至多 50000 项/16 MiB 渐进索引、一个 2 秒发现 deadline 和每查询 16000000 状态；50 项/128 KiB 返回值与五条可见候选分别有界。候选关闭即取消会话，再开重扫；不持有 watcher。`tool/builtin.file_discovery` 使用逐层 FD、256 名称批次、完整目录排序发布和有界 Gitignore 样式规则；200000 原始条目、64 层、单目录 4096 项/1 MiB、8 MiB 在途名称栈、规则 64/512 KiB 与 32000000 状态分别计费。省略子树/预算用 typed report 显示不完整，不把部分覆盖报告为完整。

内容准备先核对全部引用，再按路径分组只读一次。Workspace 的小型有限读取机制与 Read 共享，实际打开 FD 校验类型/权限和读前后 dev/inode/mode/size/mtime/ctime；任一失败整条拒绝，不制造 ReadObservation 或副作用资格。16 MiB 单源/64 MiB 总真实读取包含失败消耗，原换行保真，whole/lines 分别 200/2000 行且包装 64/512 KiB。包级没有来源 registry，构造/getter/render 不读盘。

TUI 草稿在构造时解析并冻结引用。工作区准备复用该列表，先完成静态校验，再按路径读取并按原次序关联附件。Runtime 接纳独立核对原文与冻结引用。候选裁剪与快照校验共用文件搜索结果的字节预算。

native user_inputs 的必需 files 保存 input_id/attachments，文件元数据与确切原生文本块共同验证；不引入外层 record、版本、迁移器、Catalog 或外部 JSONL 字段。提交事件先按完整冻结输入派生 total/items/omitted 摘要（整个 JSON 至多 4 KiB），再进入 writer admission；成功 Sync 后只发布已经验证的事件。SemanticMessage/TranscriptItem 保存独立集合，committed_history 的 file_attachment 只计实际包装一次，与 native footprint 取覆盖；digest、身份、来源根和查询状态不进入稳定前缀。主线/picker 只显示摘要，Ctrl+O 由已有 transcript owner 提供全部冻结内容及范围/部分行语义，共用四页缓存。

queued/工具安全点/Stop discard-rebuild 不重读文件；恢复和离线预览在 repair 前严格核验，来源删除仍可恢复。冻结内容与捕获模型设置相互独立。严格下一轮输入启动时使用最新 effort，同轮工具、Stop 和自动摘要沿用本轮设置。手动压缩在接纳时单独捕获。source.BeginClose 先关门并取消所有 pre-admission 借用，真实 Done 之后才关闭 Workspace/writer/lease；超时不放弃所有权。验证映射与跨平台范围见 [verification.md](../../openspec/changes/archive/2026-11-17-add-workspace-file-mentions/verification.md)。

## 双 Provider 被动推理展示

`internal/domain/reasoning.go` 保存不可变白名单 parts 与虚拟范围；Anthropic 只投影 Thinking，OpenAI 只投影非零字节 summary_text，段间两个 LF，空白保持原样。签名、redacted、encrypted、raw、Provider ID/phase 和未知字段仍只属于 native history；SemanticHistoryView 不含推理。Provider 请求策略和 ReasoningSummary/RawReasoning 能力位不因展示改变。

两家 reducer 产生最多两个纯内存逻辑 draft，`internal/provider/reasoning.go` 沿既有 stream owner 惰性分片为最多 16 KiB 的 Delta 和最多 64 KiB 的 Completed 尾快照。每 sample source/scratch 各有 16 MiB 上限，item/block 与 part 合计 4096、元数据 1 MiB；OpenAI 在完整数组解码前预检节点，累计字段在写入 staging 前检查。serialized 推理/提交/失败解析 payload 上限 512 KiB；绑定在提交 admission 前预检。Provider 与 AgentLoop 输出各 16 项，ChatSession 适配通道直接背压，不叠加第三份排队容量；处理路径最多八份有界 payload 副本另占最多 4 MiB。没有新增后台 owner 或 per-delta goroutine。

PreparedSample 持有 `domain.SamplePresentation`，将展示 block 绑定到完成时的 native item ordinal，不进入 envelope 或 Session。Runtime 为每次真实采样绑定 sample_index，核对全部块完成和映射后进入既有 WithoutCancel 提交；成功 Sync/finalize/宿主投影后发 sample 来源的 `transcript_committed`，输入来源单独发布。失败可带当前 sample 的 not_committed/durable/uncertain 解析，Session turn_failed record 不增加该字段。取消抑制 Delta，仍验证和转发生命周期边界，completed 胜出时不遗留活动块。

`protocol.IsTransientPresentation` 同时用于 publication 生产和 AgentLoop 消费，Started/Delta/Completed 都沿用 committed context/cache。app 的 main 查询先过滤推理和保存的上下文再分页，detail 包含全部真实 cursor。两个模式必填并分别缓存。TUI 的活动组件共享 64 KiB/50 项，使用 typed 临时键，提交时立刻升级准确 cursor，慢查询期间保留有界画面和源偏移。正式推理命中缓存与异步返回共用交接逻辑，仅同一块传递阅读模式和源锚点，按正式正文重新排版。活动正文与浏览器共享字符串，已提交正文、工具页和列表共用四页缓存；构造、View/resize 不执行 I/O。headless 三模式共用严格 projector，消费内部状态但保持外部词汇不变。

启动和恢复时，宿主全量校验 native 提交与 ready facts。实时发布只读取已 finalize 的原生后缀。不显示的 outputs 仍推进 ordinal，复合 Stop 的原生反馈及用户输入在一次更新中可见。工具快照使用调用索引更新，独立摘要保留 terminal seq。主线只索引可见条目，详情页按同一 cursor 定位。恢复前缀和实时追加块独立保留，避免实时追加复制既有条目。

证据为 `internal/provider/{anthropic,openai}/reasoning_stream_test.go`、固定 `testdata/reasoning_restore.current.jsonl`、`reasoning_restore_test.go`、`internal/runtime/reasoning_test.go`、`internal/tui/reasoning_test.go`、`internal/app/reasoning_e2e_test.go` 与 Darwin `scripts/reasoning-smoke.py`；历史执行记录见 [实施验收](../../openspec/changes/archive/2026-11-08-add-reasoning-transcript/verification.md)。

## 任务进度切片

当前第十项模型能力为 `task.progress`，两家 facade 保持原生输入（Anthropic TodoWrite/OpenAI update_plan），通过 tool 输入 profile 归一为不可变 domain.TaskUpdate。领域值不含 Provider DTO、UI 状态或 facade profile。无普通权限批准、无 mutation Tool Hook，沿现有独占骨架和有序提交；成功 result Sync 后使用真实 result record sequence 更新 Runtime 实例投影，查询/getter/render 均无 I/O。

Session 仍只使用现有 ready/started/result records，无任务/UI 专用记录或格式版本。app 按有序成功结果恢复 none/clear/snapshot，并在 repair 前核验两家原生调用与结果。checkpoint 的必需 task_progress 精确对应 compaction_started 前缀；Provider 同时验证来源、完整规范值和 deterministic wrapper，真实 generation 保持独立语义。离线 picker 复用同一核验。

任务内容 SHA-256 stamp 只加入 committed_history metadata，排除来源/profile/显示身份，不新增来源、token 估算或普通 TurnInput 附件。TUI 当前清单、只读 /tasks 与 Ctrl+O 冻结详情各自有界；首次 hydration 为 pending/failed/ready，不能把尚未加载显示成业务 none。线程、实际结果序号及 UI generation 隔离迟到回复，同序号必须完整相等才幂等。composer/高优先交互和活动补全先占布局预算，任务区域可降为一行或隐藏。

Runtime 任务快照 payload 与 headless v1 整帧各有独立的 96 KiB 上限。Runtime 计量 payload 本身，外部帧另计 envelope 和换行。

stream-json 通过 tasks.query 返回 correlated control.response/tasks.snapshot，外部 v1 与内部无版本格式独立；宿主 durable 更新通知被一次性输出显式验证并过滤。Plan Mode、Subagent、后台任务与依赖协作不属于此切片。实现与验证入口见[任务进度验收](../../openspec/changes/archive/2026-11-18-add-task-progress/verification.md)。
