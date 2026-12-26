## Context

基线为 `628c9626`。见[提案](proposal.md)和[计划 F08](../../../../docs/roadmap/feature-development-plan.md#第三迭代--工作区审阅与模型选择)。用户用名称选择一组参数，宿主用实际目标决定能否续写。把历史交给另一个服务需要用户另行决定。

| 现有接缝 | 已经提供的保证 | 需要改变的地方 |
|---|---|---|
| `internal/config/config.go`、`inspection.go` | 安全打开一次，严格 JSON，合并环境，检查和启动同源 | 从一个文件选择一项，将凭据限定在所选目标 |
| `cmd/easycode/chat_flags.go`、`internal/app/provider_probe.go` | 子命令独立校验，探测提示成功后才发起一次生成 | 把路径与命名选择一起交付 |
| `internal/app/session_picker.go`、`picker_executor.go`、`picker_rewind.go` | 同一交接 worker 串行准备目标，当前闭包固定启动配置 | 改为读取当前激活实例和本次候选各自的目标 |
| `internal/app/session_service.go`、`continue_session.go` | 目录过滤、协议与模型匹配、连续租约内复验 | 原[恢复要求](../../../specs/session/resume/spec.md#requirement-resume-requires-compatible-provider-configuration)允许同模型换址。F08 收紧到当前线程实际服务一致 |
| `internal/session/branch_stage.go`、`thread_fork.go` | 保存精确源前缀，追加一条分支标记，独立发布 | 旧标记只有序号、摘要与标题，缺少目标服务和转移依据 |

### 两个只读参考工程

下表定位到本地只读快照。Claude Code 2.1.88 的路径相对 `restored-src/src/`，Codex `f8cc658d46` 的路径相对 `codex-rs/`。

| 参考位置 | 解决的问题 | F08 的决定 |
|---|---|---|
| Claude Code `utils/model/model.ts:55–89`、`commands/model/model.tsx:246–291` | 分开会话覆盖、启动参数、环境和保存设置，查询能解释实际使用值 | 启动选择整项。交互选择只在新实例生效，明确作用范围。查询区分正在执行和下一次的 effort |
| Claude Code `components/ModelPicker.tsx:149–178,268–307`、`commands/model/model.tsx:29–61,167–193` | 焦点预览按候选计算，提示选择会清除的覆盖，取消反馈保留项。自定义模型还可能联网验证 | 直达与列表共用确认页，提前说明重置和交接影响。未选项只展示受限声明。模型能力由本地策略校验，联网仅限显式探测和实际生成，不自动调低 effort 或保存设置 |
| Codex `config/src/loader/mod.rs:161–178,1462–1478`、`model-provider-info/src/lib.rs:540–558` | 项目层不能替用户决定凭据发送目标，专用环境引用缺失即失败 | 目录仅来自用户默认文件或显式选择的可信文件。工作区指令、扩展、恢复记录没有配置优先级。私有权限限制文件访问，无法证明内容可信 |
| Codex `tui/src/app/provider.rs:246–321`、`tui/src/app_server_session/provider_selection.rs:9–24,60–85` | 当前项、默认项和显式选择分别维护，历史选择也需确定有效目标 | 冻结一次选择并记住文件来源。返回与未进入的已保存目标各用自己的选择生成指引，禁止从当前默认项猜测 |
| Codex `tui/src/app/resume_preparation.rs:1334–1349`、`tui/src/app_server_session/rollout_history.rs:506–519` | 同名服务可更换凭据，恢复返回的实际 Provider 可能与预期不同，放行输入前复核 | 恢复先核验本地日志。交接还要核对实际装配的候选与授权时冻结的目标。保留双协议原生历史，目标拒绝时不自动换服务 |

## Goals / Non-Goals

- **目标**　每次请求的地址、密钥、原生策略与模型来自同一份选择。用户在确认页看到的目标必须与即将激活的实例一致。任何恢复都无法用同名模型、旧索引、相同逻辑 Session 或探测成功替代服务匹配。
- **边界**　交互选择只改变新实例。配置名是用户标签，服务标识代表配置的 API 前缀，二者都无法证明网关后的账户或模型身份。此次不做租户识别、通用授权中心、远端能力目录、自动重载、模型切换控制消息、跨协议迁移或历史清洗。

## Decisions

### 1. 一个文件，两种互斥的配置方式

单目标仍能用原字段或纯环境启动。命名模式只有 `profiles` 与可选的 `default_profile`。二者都使用相同的单目标字段解码和策略校验，不做多层合并。示例使用保留的示例域名，密钥由使用者的环境提供。

```json
{
  "default_profile": "daily",
  "profiles": {
    "daily": {
      "provider": "openai",
      "base_url": "https://gateway.example/team-a/v1",
      "model": "Coding-Pro",
      "api_key_env": "EASYCODE_KEY_DAILY",
      "openai_reasoning_effort": "high",
      "openai_prompt_cache_key": "thread",
      "context_window_tokens": 128000,
      "max_output_tokens": 8192,
      "reserved_output_tokens": 8192
    },
    "review": {
      "provider": "openai",
      "base_url": "https://gateway.example/team-b/v1",
      "model": "Coding-Pro",
      "api_key_env": "EASYCODE_KEY_REVIEW",
      "openai_reasoning_effort": "low"
    },
    "messages": {
      "provider": "anthropic",
      "base_url": "https://other.example/v1",
      "model": "Review-Pro",
      "api_key_env": "EASYCODE_KEY_MESSAGES",
      "anthropic_prompt_cache": "ephemeral_5m"
    }
  }
}
```

`daily` 同时启用推理和上下文窗口，按 [预算校验](../../../../internal/context/inference.go#L20) 显式指定普通输出上限，预留至少覆盖该上限。`review` 没有声明窗口，不能从 `daily` 借用预算。

| 条件 | 选定结果 |
|---|---|
| `--profile review`、环境选 `messages`、文件默认 `daily` | 只取 review 的整组值，未声明的窗口为未配置。其他项的策略和密钥均不参与 |
| 无 CLI 选择，环境选 `messages` | 使用 messages。显式 CLI 选择存在时不检查环境选择 |
| 选择变量为空或纯空白 | 回到文件默认项。非空名称不裁剪，不改大小写。无默认即报错，只有一项也不猜测 |
| 有效选择指向不存在的项，或在单目标上选 Profile | 配置错误，不尝试下一来源，不创建替代会话 |
| 旧四项环境变量存在，选择命名项 | 四项均不读取，不拼接 URL 或借用全局凭据。显式 `api_key_env` 只能引用 `EASYCODE_KEY_` 专用命名空间 |
| 单目标，未选择 Profile | 保留 `EASYCODE_PROVIDER`、`EASYCODE_BASE_URL`、`EASYCODE_API_KEY`、`EASYCODE_MODEL` 的原有非空逐字段覆盖 |
| B 激活后用 `/new`、`/branch`、`/resume` 或重启 | 同一进程用 B 已冻结的选择。重启重新按启动优先级选择，不把交互选择写成新默认 |

定义见[配置规格](specs/config/json-file/spec.md)。名称按 ASCII 限定，最多 64 项，每名 1–64 字节，保留小写 `current`。完整文件沿用 1 MiB 上限。限定规模后可按名字排序一次，TUI 按行滚动。直接对每项递归执行现在的 `decodeFile` 会让前一项的预算错误掩盖后一项的字段类型错误，且允许错误的嵌套层级，因此分开以下阶段。

1. 参数形状先行。根命令和 `resume` 复用现有参数检查，保留原 `--config` 重复选择语义。四类入口中的 `--profile` 至多一次。诊断入口共用一次解析，每项至多一次，允许 `=` 与分离写法，拒绝混用帮助或附带聊天参数。语法错正常交付时退出 2，早于 stdin 消费。未知但合法名称要读取配置，走既有配置错误和退出 1。
2. 保留 no-follow、同句柄普通文件和大小检查。用现有严格成员解码处理外层和每个命名项，拒绝重复、未知、类型错误、混用及声明缺失。先收齐结构，再按稳定名称顺序校验独立约束、名称与引用格式、默认项存在性、凭据声明互斥、窗口及输出预算。所有命名文件要求用户私有，即使只存引用也能决定密钥发送方向。文件未通过时不读取选择或密钥环境。
3. 选择成功后按现有单目标规范化规则处理各字段。先验证 provider 与地址，均通过才允许解析该项引用。内联和引用值都去首尾空白，再检查密钥、模型、推理、缓存与预算。未选项缺少环境中的密钥不阻塞启动。使用已加载的目录准备其他目标时重复的是该项的有效性检查，无第二次文件读取。引用缺失或空白不降级。内联值在解码后直接交给现有 `secret.Value`，不把原始成员保留在可打印的目录内。引用在每次显式准备该目标时读一次，交接、同配置新建和恢复不再解析。丢弃候选即释放其持有的选择，目录不缓存历次引用值。
4. 复用 `Inspection` 的已核实阶段和来源枚举，补选择阶段，区分未检查、找不到选择和已选中但凭据缺失。诊断和计费提示只说明命令行、环境、文件默认或单目标，以及凭据来源类型。报告不输出名称、引用名、URL、模型原文、摘要或路径。错误建议按配置方式区分，避免指导命名项改用无效的全局变量。命名文件权限错误只建议收紧权限。HTTP 或 WS 鉴权失败按本次冻结的凭据来源给出提示，不回读环境。工具、Hook 环境白名单不变。

```text
easycode --profile daily
easycode --profile messages --print "Review the current plan"
easycode doctor --profile review
easycode provider probe --profile review
easycode resume --profile daily
easycode --profile daily --resume <thread-id>
```

`doctor` 只做离线检查。`provider probe` 在原计费提示前冻结同一目标，继续使用原最小请求、实际上限和升级回退条件。`sessions list` 不加载配置。每个进程独立解析，相同选择规则不保证两次启动间文件未被用户修改。

### 2. 三种身份和单向数据流

| 信息 | 持有者和寿命 | 允许的消费者 |
|---|---|---|
| 配置名称、文件来源（默认或显式）、选择来源、目录内位置 | 宿主在本次启动中持有不可变目录，选择属于本次激活 | 本地命令、交接反馈和 Status。诊断仅显示来源类别 |
| 已选目标 | 配置包完成解析，宿主候选或活动资源持有完整值，含 `secret.Value`、推理、传输、缓存、窗口、压缩 | 现有 `providerBinding`、`chatPlan` 及其配置消费者。TUI 只收受限展示值 |
| 历史匹配依据 | 根的 family、wire、实际模型和本线程有效 `service_id` | Session、Catalog 和宿主恢复校验。模型命名配置不进入历史请求 |

```text
CLI options --> config (load once) --> selected target --> doctor / probe / chat
                       |                      |
                 frozen profiles        active chat resources
                       |                      |
TUI name + action --> picker owner --> candidate + one source permit
                            |                 |
                            +--> publish --> accept --> retire source --> activate
```

配置包沿用同一个加载入口，接收包含文件路径和可选选择名的小型强类型输入。把 `Load`、`Inspect`、`LoadProvider` 所需结果从同一解析结果投影，更新调用方，不为旧签名保留多条加载路径。正常的有效配置及 `ProviderSettings` 在选定处一次产出，复用 `loadChatPlan` 对当前目标装配流程。目录仅交给交互宿主，非交互与诊断不会持有未选目标。配置包装不得派生到 `context.ProviderProfile` 的稳定前缀，后者继续只接收真实模型、family 和既有生效策略。

目录、候选和错误上下文不直接交给格式化、序列化或日志。现有 `Config.String()` 仍含路径和模型，不能用于新目录的调试输出。宿主显式投影安全值。未选项中 provider 或 effort 等尚未通过有效性检查的字段只能显示已识别枚举、合法数字或固定状态，区分省略、未核实和无效。到达策略校验前不可承诺某个组合能运行。

不在 Runtime 新增切换命令，不向事件添加地址或配置名，不用全局注册表。让交接 worker 从 `pickerRun.current` 所有的 `chatResources` 读取活动目标。尚无活动实例的启动选择器使用初始选择。移除 `pickerOperations.config`、`newRewindPickerExecutor` 闭包与 TUI `PickerConfig` 对进程首次模型的永久依赖。用挂载值同时更新选择器兼容性、历史浏览、状态页和后续新建。候选存在、日志发布或用户确认都不能提前改写当前选择。

### 3. 服务身份取自最终请求的 API 前缀

以 [transport 的地址拼接](../../../../internal/provider/transport/client.go#L178) 为准。在配置解析的有效 URL 校验处用相同的 URL 字符串表示，去掉末尾所有字面斜杠。对该前缀 UTF-8 字节做 SHA-256，得到 64 位小写十六进制 `service_id`。使用已有摘要实现和强类型服务标识，领域值只验证规范表示，无 HTTP、网络或文件依赖。配置包不导入传输客户端。用同一组地址在配置和实际 HTTP 路由边界做对照，WS 在 http/https 转为 ws/wss **之前**取服务身份。保留 transport 原本的 URL 校验作为真实传输入口的约束。

| 两个选择的差异 | 判断 | 原因 |
|---|---|---|
| `https://gateway.example/a/v1///` 与 `https://gateway.example/a/v1` | 同服务 | 相对端点追加前的前缀一致 |
| `/team%2Fa/v1` 与 `/team/a/v1` | 异服务 | 保留转义路径，禁止反解、路径清洗或按主机合并 |
| http 与 https、不同显式端口、不同 API 前缀 | 异服务 | 原样保留实际路由差异，不折叠默认端口、别名或 DNS 解析结果 |
| 只改变密钥、Profile 名、effort、缓存或 HTTP/WS | 同服务 | 服务身份与连接策略、标签和凭据分开 |
| 服务一致，实际模型或协议不同 | 不能恢复或携史 | 仍要求 family、wire 和区分大小写的模型完全一致 |

仅凭配置名无法识别同名条目重定向，存原 URL 会暴露内部地址和租户路径，包含密钥的标识又会让正常轮换破坏恢复。选择服务前缀摘要后，仍有两个限制。知道候选地址的人可能比对出是否相同，同前缀后端或凭据所属账号发生变化也无法检测。该值只用于本地相等比较，不构成加密、远端身份证明或用户签名。**信任边界是该 API 前缀**。不同租户若共用 URL 且仅按密钥区分，不能据此承诺租户隔离，用户文档必须明确说明。

### 4. 选择器与独立的历史授权页

本地命令用同一个目录驱动补全、帮助和分派。列表只展示本次启动的静态声明，选中才校验目标。复用 `internal/protocol/status.go` 的受限模型标识计算，将该纯函数供已有状态和宿主展示共同使用，无需传播 Provider 或配置类型。未解析的模型不能把 URL、控制字符或超长原文送入终端。页内使用完整合法配置名辨认条目。仅本机目标确认与历史授权呈现经限制和转义的 scheme、host、显式端口及服务摘要前 12 个十六进制字符，不显示路径。来源超出安全展示边界、存在双向或不可见控制字符，或同域两不同服务短标识碰撞而无法辨认时，阻止对应确认。完整标识始终由宿主持有。

以下为交互线框，括号内容代表运行时显示值。只有 `daily` 与 `review` 满足携带历史的协议和模型条件。

```text
Select model                         Current: daily
> daily      OpenAI      Coding-Pro   Current / File default
  messages   Anthropic   Review-Pro
  review     OpenAI      Coding-Pro
  daily: high effort    Window: 128000    Transport: HTTP/SSE (default)
  Choose a new session or review a separate branch, if eligible.
  File defaults stay unchanged.
  Enter: select    PgUp/PgDn: page    Esc: back

Use review    OpenAI / Responses / Coding-Pro
Current: daily    https://gateway.example   (source tag)
Target:  review   https://gateway.example   (target tag)
Startup effort: low    Window: not configured    Transport: HTTP/SSE
Starts in Default mode. Temporary effort and approvals do not carry over.
Keep this workspace and project instructions. File defaults stay unchanged.
Start new session keeps the original and copies no conversation history.
Starting or reviewing may stop background work and record its outcome.
Cancelled work will not restart if you go back.
> Cancel
  Start new session
  Review history transfer
```

`/model review` 直接打开同一操作页，看到的生效设置、影响和选择顺序与列表一致。列表只用于浏览声明，实际默认值由选定后的操作页确认。两个肯定动作都要先能读完影响说明。名称相同只反馈当前项，换别名但实际匹配时允许新建，已有同服务分支仍由 `/branch` 创建。跨协议、跨模型始终只允许空白根。普通肯定动作使用已有 `PickerFresh`。浏览、选中和显示目标都不占用 Runtime 交接许可。进入审阅前先排除已知不合格的情况，例如目录不同、没有已提交输入或源忙。用户主动进入审阅才申请源分支许可，结清已准入的后台工作，在许可内正式复验后再显示独立授权页。取消时反馈保留的配置及已发生的结算，无法确认的结果沿用现有失败处理。

```text
Authorize a separate branch with history?
From daily    (source origin and tag)   (source thread, last seq)
To   review   (target origin and tag)   (new thread)
OpenAI / Responses / Coding-Pro
A complete committed copy will be saved locally.
Future chats and compaction may send the active history to review,
including messages, files, tool results, hook feedback,
tasks, summaries and private reasoning data.
Compaction may be the first request. The API prefix identifies the
service. Different accounts at that prefix cannot be distinguished.
The branch remains available after publication, even if you cancel
entry. Resuming, continuing or branching there keeps that destination.
The original stays on daily. Access grants do not transfer.
The destination may reject this native history.
> Cancel             Authorize and create branch
Tab: choose    Enter: confirm    Esc: cancel
```

授权页内容超长可滚动。只记录本次准备、页面和当前排版下从首屏连续展示到的最后一行。覆盖全部必要内容才开放肯定项。直接跳到末尾不能跳过未展示内容。重排使披露失效时复位至取消并要求再次查看。跨服务目的地的名称、短标识、源与目标 ThreadID 均只来自宿主。退出确认页时释放本次确认，重新进入须重做。保留用户在提交命令前的完整草稿和输入意图。对比采用 `/new --profile` 的方案，独立入口避免占用合法标题，也使 `/model` 文本在历史召回、取回或 Skill 调用时的规则可单独核验。

外层 [聊天壳](../../../../internal/tui/chat_shell.go#L454) 在非聊天阶段也会收到源的异步消息。接管接受前，若源出现需要处理的审批、提问、Hook 信任或输入返还，立即清除确认焦点并撤销未消费的准备。保留有效回执，按当前发布阶段取消并等待清理。焦点回到源后须重新发起，旧按键和回执不能越过页面。接管已接受则执行退役规则。成功挂载才反馈实际配置、模型和启动 effort。`/model current` 与 `/status` 共用当前实例的只读观测，按 [现有面板](../../../../internal/tui/session_status_view.go#L58) 区分活动捕获和下次值。

### 5. 交接 worker 持有选择、许可和唯一的发布机会

复用 `internal/app/picker_owner.go` 的串行请求、请求号、代次、候选、发布接纳与关闭路径。TUI 传递选择名、操作种类和对应的请求身份，接收有界值投影。目标 URL、密钥、真实源见证、许可及可发布对象都不离开宿主。避免让通用 `PickerBranch` 接受任意服务字段或通用的 `allow=true`，否则普通创建和历史回填都可能成为转移入口。

| 状态 | 如何进入 | 退出和取消 |
|---|---|---|
| 浏览 | 检查本地空闲条件，读取内存目录 | 不占许可，Esc 恢复原稿 |
| 目标准备 | 专属选择请求验证本次来源和目标，保存一份解析结果 | 旧请求作废即丢弃。新根确认令 worker 在源实例上取得 `HandoffFresh` |
| 转移准备 | 排除已知不合格情况后主动另选携史，按 `HandoffBranch` 保留空闲许可，复验工作目录、源健康和已提交输入，分配新 ThreadID，冻结最新切点 | 无有效许可或切点则拒绝。取消先完成许可释放。此时没有目标文件 |
| 授权待决 | 展示已冻结的授权范围，等待匹配此次准备号的一次决定 | 重复、替换、过期或取消都不得复用。释放时不重启已经取消的后台任务 |
| 构建与发布 | 只消费一次肯定决定。复核切点，暂存校验、Sync，再由 owner 在接纳点核对请求、源、许可和目标 | 接纳前可取消，接纳后等待真实发布结论。无自动重试 |
| 接管 | 已发布目标完成装配和首屏验证，接收交接。源 `SessionEnd` 与 writer 最终关闭后才激活 | 接收前取消可保留已保存结果。接收后不回滚，关闭不确定时持有两侧清理责任直到最终完成 |

具体约束如下。

1. 在 `PickerRequest` / `PickerResult` 的现有带类型分派中区分选择、审阅及确认，校验允许的字段组合。保留请求的值可比较性。已有 `BrowseID` 属于 rewind，不与新确认混用。宿主在当前 worker 中最多保存一个未决选择。继续以请求号和源实例校验取消、提前拒绝、重复确认和重新打开同一 ThreadID 的迟到回执，不单靠 ThreadID 或可见索引。[现有分派](../../../../internal/app/picker_owner.go#L424) 要求带源的请求匹配已持有的许可。模型浏览和解析先走专属只读分派，核对来源后返回准备结果，不冒用会申请许可的 `PickerOpen`，也不落入缺许可的丢弃路径。
2. 复用 [writer 的已确认快照](../../../../internal/session/historical_cut.go#L106) 和 [分支前缀复制](../../../../internal/session/writer.go#L353)。从最新提交读出源 writer 身份、SessionID、ThreadID、最后序号、字节范围和完整前缀摘要，按已激活源目标校验完整回放、原生证据、已收口输入及无待恢复工作。将已有 tip 见证提炼为适用于最新切点与历史切点的只读值，最新授权无须构造回合列表。授权待决期间只保留见证和所选目标，释放整份日志和回放正文。
3. 绑定源激活、准备请求号、目标线程、源 tip 与完整目标值。授权决定由宿主一次消费，开始创建即失效。重用现有暂存分支流程，在复制时核验同一源及授权 tip，目标 metadata 和原生恢复都通过才 Sync。[现有分支路径](../../../../internal/app/session_branch.go#L74) 以目标 restore 的通用损坏码停用源。携史流程须在校验边界保留错误归属，按类型及发生阶段判断。源已确认字节被改写（含等长替换）、源原生证据损坏时停止源写入。单纯准备过期、目标标记或目标侧恢复失败只取消本次交接，不能据此停用健康源。清理不确定时仍须持有资源。普通分支与 rewind 只能从有效切点继承服务，不能调用跨服务选择捷径。
4. `creation.admit` 继续在同一有界临界区核对请求和许可、目标 SessionID 与 ThreadID、意图和本次冻结选择，接纳一次。锁内只比较有界身份并记录状态。磁盘、等待、回调与资源关闭均在锁外。沿用 `JournalStage.Publish` 和 `TakeLease`，发布接收、交接接受、真正激活是三个不同时间点。在[候选核验](../../../../internal/app/picker_owner.go#L602)和接受交接处，核对实际资源绑定的同一份宿主私有冻结选择、已验证服务及线程身份。锁内只比较不可变选择的实例身份，不比较密钥。即使同地址同模型，装配成另一选择也必须拒绝，收回候选并保留实际发布结果。
5. 交接反馈从已保存的实际结果生成。A 到 B 成功后保留 A 的返回入口。在 B 里准备 C、发布后取消时另存 C 的恢复入口。两条指引分别取本次来源、配置名和完整 ID，不从当前默认选择拼接。

| 已知条件 | 恢复指引 |
|---|---|
| 同目录且同配置 | `/resume <ID>` |
| 需独立启动，原用默认文件 | `easycode --profile NAME --resume <ID>`。单目标省略 Profile，提示沿用原配置环境和创建目录 |
| 需独立启动，原用显式文件 | 显示需先替换的用法模板 `easycode --config <PATH> --profile NAME --resume <ID>`。单目标同样保留 `--config <PATH>`。不代入路径或提供省略该参数的快捷命令 |
| 仅有离线元数据或历史配置未知 | 提示选择兼容文件和目标，用占位符说明用法，不猜原名或默认文件 |
| 发布不确定或终端无法交付 | 前者仅分类与完整 ID。后者由宿主退出诊断交付分类和完整 ID，已保存时提醒使用兼容的原配置，禁止输出文件路径、配置名或缺失选择条件的裸恢复命令 |

### 6. 服务绑定随线程段演进

直接在原线程上改服务会让 A 的自动恢复把 B 新增的内容再发回 A。将授权记在独立分支上，让既有单 writer、连续独占租约、单条分支边界和原生回放负责隔离。只在内存授权会使进程重启后丢失依据，仅写入 Catalog 又会在重建时失效，因此选择以下唯一当前结构。

| 事实或投影 | 当前结构的变更 | 谁负责判断 |
|---|---|---|
| `session_meta` | 增加必填 `service_id` | 根创建使用已选服务，严格构造、解码及验证。原 `thread_meta` 保持不变 |
| `thread_forked` | 原 `source_seq`、`source_sha256`、`title` 加必填 `service_id`、`service_transition` | 普通和回溯分支只能为 `same_service` 且服务相等，显式换服必须为 `authorized_transfer` 且服务不同 |
| 完整与元数据回放 | 根元数据保留原值，单独携带当前有效服务 | 先验父子、批次、前缀及当前段，再逐个核对转换，全部通过才更新有效值。禁止直接读取末条跳过祖先验证 |
| Catalog 条目和最近兼容查询 | 私有条目与精确筛选均增加 `service_id` | 从本线程已验证投影产生，沿用完整性校验及重建。对选择器仅返回匹配结论。显示、搜索、离线列表和游标均不引入该值 |

```text
thread A                 root service A                  resume with A
    +-- thread B          authorized_transfer -> B        resume with B
          +-- thread C    same_service        -> B        resume with B
          +-- thread D    authorized_transfer -> A        resume with A
```

B 和 C 的 journal 都以 A 的原始记录开头。D 必须有 B 到 A 的新授权，不能沿用第一次决定。普通 `/rewind` 只列当前段内的合格回合，历史切点不能丢掉当前服务的建立事实。每次复制只对已确认连续前缀做既有线性验证，服务比较每段常数成本，禁止逐祖先打开文件。新分支使用已有默认标题算法。切点前的压缩、顺序、工具配对及使用量证据原样验证，本地复制的前缀可以比实际发送窗口更长。

`sessionService.restore` 从已加载日志的回放结果检查所属线程、适用目录、三元组和有效服务，不用根服务替代分支服务。无效结构按 `session_corruption`，合法但错配按 `session_incompatible`。失败在修复、补偿、原文维护和联网前结束。其后沿用原生与 checkpoint 验证、正式条目持久性核对、允许的尾修、writer 接管和本地结算顺序。启动选择器跨目录确认仅解释工作区。`--continue` 以五项过滤，不改变最新时间和 ThreadID 排序、被占用及未索引忙线程规则。选定后持租约重新核对真实日志，失败不再选其他线程。离线预览仍由无凭据的 StoredHistoryReader 验证，不要求与当前配置匹配。

### 7. 隔离的单位是激活实例和当前线程

| 行为 | 身份和持久内容 | 控制及授权 | 后续首个合格交互输入 |
|---|---|---|---|
| `/model` 新建、`/new`、`/clear` | 新 SessionID 和根 ThreadID。只有元数据和适用的标题，无源对话、任务或用量 | 目标启动设置、Default、独立批准和信任 | SessionStart 按 startup |
| 普通、历史、获授权的跨服务分支 | 同 SessionID、新 ThreadID，继承切点原生历史、任务和预览。累计用量只看本段 | 目标启动设置、Default。祖先读取证据、artifact 原文权限、Hook 委托不能继承 | SessionStart 按 resume |
| 启动或聊天内恢复 | 保持目标身份，按完整回放重建目标任务、本段用量与本段原文授权 | 本次已选目标的全新控制实例，旧临时权限无效 | 即使空白根也按 resume |
| 激活前取消且源健康 | 源身份和既有提交不动。目标已有的确定发布保留 | 清理确认后保留源模式、草稿、输入归还与临时 effort，不恢复已结清后台工作 | 仍按源原有状态 |

复用已验证工作区与存储描述符、冻结项目指令、Skill 与 Plugin 来源和最近成功发布的 Hook 声明。目标不复用源 Provider 连接、待投反馈、异步工作、计划审阅邀请、输入队列、缓存诊断或瞬态续写游标。新建和分支在源退役时分别使用 `clear`、`branch`，普通恢复使用 `resume`，候选未激活不触发退役观察。每个新控制实例的 effort 从自己的启动值、来源 startup、序号 0 开始，`/effort reset` 回到该值。

生成和压缩继续走相应 Provider 的已有策略。Anthropic 以目标缓存策略编译，保留 thinking、signature 与 redacted thinking。OpenAI 保留 reasoning、encrypted content 与 message phase，按目标线程派生适用的 cache key，首次 WS 使用完整窗口，不携带源 `previous_response_id`。操作者必须知道相同协议和模型名不能保证另一网关接受原生内容。拒绝时保留真实失败，不移除不透明字段、不换协议或回原服务重发。Profile 名、来源、服务摘要、授权决定和命令文本不进入请求、稳定前缀或用量。等价性只比较相同目标线程、提交点、设置、上下文、传输及已交付 Hook 结果下的即时与恢复请求，不要求两个不同线程的缓存键或远端命中相同。

目标窗口更小时，创建和恢复只做本地验证，不截短有效历史或提前联网。用户发起第一轮后按目标预算执行[原有自动压缩规则](../../../specs/context/auto-compaction/spec.md#requirement-pending-input-stays-exact-and-outside-the-summary)。第一份请求可能是摘要，包含旧已提交窗口及适用的任务信息，不含尚未提交的新输入。成功后重建候选，若失败已持久化收口且仍健康，保留旧窗口再做普通预检，仍超限则返还未保存输入。取消或持久性不确定时停止。保留同一目标在原契约允许时的 WS 升级回退，不因历史被拒而补发。

## Risks / Trade-offs

| 风险 | 处理和验证 |
|---|---|
| 服务地址或凭据串用 | 两个本机服务使用相同模型、不同凭据和不同租户路径，分开记录接收次数与鉴权匹配布尔值。环境变量未选中时不读取。配置、终端、错误、日志和样本不保留真实凭据 |
| 用户把新建理解为没有任何项目上下文 | 界面说明新根仍使用当前项目指令、工具与工作区。授权页另行说明本地完整前缀、远端有效窗口和发布后的持续归属 |
| 源在等待授权时变化，或授权消息重复 | 在保留的交接许可内绑定已确认前缀，旧见证不能重放。分别注入请求失效、发布接纳与取消竞争、目录 Sync 失败和源关闭阻塞，检查两个租约和最终清理 |
| 同名目标被文件修改、名称轮换或重启后指向不同服务 | 本进程按目录和已选值冻结，重启重新计算服务标识。返回命令提供选择提示，最终决定始终由真实日志复验 |
| 复制并校验长会话的成本 | 仅用户另选历史转移时按需取得一次源见证。列表和空白根不扫描历史，等待确认时不长期持有回放正文。记录代表性长前缀的额外读取、等待与取消耗时 |
| 固定样本失真或验证成本膨胀 | 基线有 174 份含 `session_meta` 的固定 JSONL。按原始故障类别逐份核查。测试脚本已用满 4,933 行，计划净增 0 行。优先扩充现有 Go 集成用例，复用本地 PTY 与双协议服务，不扩充默认压力循环 |

## Migration Plan

1. 此次只评审。实施时将服务标识、唯一当前记录、回放、Catalog 与全部恢复消费者一起交付，服务匹配闭合前不开放选择和跨服务入口。预先在使用说明标明显式配置方式与旧开发记录失效的影响。
2. 只离线更新仓库内 `internal/session/testdata/current` 和确实依赖它的固定样本。对有效根重新计算 checksum，按祖先顺序重算分支 `source_sha256` 和标记 checksum，保持原生 payload 不变。重建负样本时保留其原始无效条件，避免全部因同一个缺字段失败。既有假目标使用固定的非生产地址对应摘要。动态端口的端到端用例通过真实创建取得同一服务的会话，不改造固定输入迎合当前端口。
3. 已存在的缺字段用户日志按当前契约不可恢复或预览，不改写、不删除、不补服务。旧 Catalog 仅按现有损坏快照规则从合法日志重建，无法验证的日志按已有发现规则报告。无需在磁盘保存历史配置、授权清单或迁移脚本。
4. 回退需将程序和对应格式的测试资产作为整体回退，停止使用新配置并切换到匹配的独立数据目录或原有备份。保留两边的日志，旧程序不能承诺打开新日志。禁止自动降级、就地反写或双 reader。
