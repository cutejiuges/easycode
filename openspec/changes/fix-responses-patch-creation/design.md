## Context

### 故障与证据边界

用户先查目录、再读已有 C++ 文件，随后要求新建另一个源文件。前两轮成功。第三轮的本地记录只有开始、已提交用户输入及对应原生条目，随后为 `turn_failed(stream_protocol_error)`。没有 ready、审批或执行事实。失败输入未保存，**仅凭截图不能把第三轮定性为 Add File**。

| 对照 | 观察 | 能说明什么 |
| --- | --- | --- |
| 真实 DeepSeek，Responses，脱敏合成上下文，使用当前工具声明 | 两次普通新建和指定 Write 均选择 Write。指定用 apply_patch 新建时，返回完整 Add File，增量、完成值和原生项一致 | 同一模型也会选不同工具。收到完整响应不保证参数在本地可执行 |
| 已安装 EasyCode，真实 macOS PTY，本地 Responses SSE | 先 Glob、Read，再发单文件添加或带 `@@ int demo` 的更新，两者都得到 `Responses custom ready call is invalid` | 两个不同输入被折叠为同一错误。前者描述创建，后者带定位语义 |
| 同一安装版，本地 Messages SSE | 显式空旧串创建得到 `Anthropic ready call is invalid` | 同类缺口跨协议存在。此项是本地协议复现，没有据此推断线上 Anthropic 的行为 |
| 两套本地对照 | 使用 Write 可进入默认拒绝的创建审批，明确批准一次后写入一次。已有文件的精确更新拒绝后无执行 | 写入和授权链路已有真实消费者，可复用。当前可临时明确要求只用 Write 新建 |

PTY 使用隔离的工作目录和临时配置，未改动用户示例文件。真实服务只观察生成，未把本地用户会话、密钥或原始响应写入变更。以上均为**修订前**证据。

`internal/provider/openai/tool_call_stream.go` 的 `completeToolCall` 先核对流身份与完整输入，再调用 `CatalogSnapshot.DecodeReadyCall`。`internal/tool/catalog.go` 的声明和 `patch_decode.go` 的解析器只接收单文件 Update 与精确 `@@`。Messages 在 `internal/provider/anthropic/reducer.go` 收束工具块，旧串为空时直接落到 replacement 校验。两端把大部分文件参数错误当作流错误终止。先前的 `fix-exec-root-workdir` 只调整命令工作目录与命令诊断，未覆盖这里。

### 对照两个参考工程

以下路径相对只读的本地检出。用入口和行为做对照，不依赖两个工程构建或运行。

| 关注点 | Codex · `f8cc658d46`，相对 `codex-rs/` | Claude Code · `a8a678cb62`，相对 `restored-src/src/` | EasyCode 取舍 |
| --- | --- | --- | --- |
| 如何表达意图 | `core/assets/tools/apply_patch.lark:5–16` 和 `apply-patch/src/parser.rs` 区分添加、更新、删除与移动。`apply-patch/src/streaming_parser.rs` 按行收取添加内容 | `tools/FileEditTool/FileEditTool.ts:148,225,249` 区分无变化、空旧串和已有目标。`tools/FileWriteTool/FileWriteTool.ts` 单独处理整文件写入 | 在原生入口识别操作，复用实际能力。保留 Write，添加只支持单文件 |
| 定位和覆盖 | `apply-patch/src/file_update.rs:69` 使用标题定位。`apply-patch/src/lib.rs:473` 的添加路径会记录被覆盖内容并可写入已有文件 | 空旧串在部分已有空白文件上也可继续。`tools/FileEditTool/UI.tsx:122` 为创建展示内容，Write 有独立的读取和变化检查 | 不丢弃标题去猜位置。新建先展示完整候选，包括空白文件在内的已有目标一律不覆盖 |
| 错误如何返回 | `core/src/tools/handlers/apply_patch.rs:367,483,594,622` 通过 `RespondToModel` 反馈解析或验证问题，改写后再次验证。`core/src/tools/context.rs` 保持 custom 输出 | `services/tools/toolExecution.ts:615–725` 在 schema 和工具输入校验失败时用原 tool_use_id 返回错误结果 | 借鉴原生配对。一次纠错、整批零执行、固定安全反馈是本项目的限制，两工程并不承诺相同批次或次数语义 |

## Goals / Non-Goals

- 让同一个文件操作在不同工具入口有可预测的执行、安全和恢复行为。入口声明限制模型生成，运行时仍独立验证实际输入。
- 保持两个独立维度。原生身份决定怎样回复和恢复，操作语义决定权限、审批和副作用。纠错只针对完整且能证明安全的输入错误。
- 继续支持现有 Responses HTTP、WebSocket 与 Messages。不给未知工具取别名，不以模型名、域名、提示词、文件扩展名或错误字符串选路。不把兼容端等同于已实现所有上游能力。
- 这次不增加协议、自动探测、Chat Completions、多文件事务、模糊补丁、删除或移动。不把未知格式转换为命令，不在失败后擅自换服务、改参数或重放传输。普通 Write 的覆盖权限及现有更新语义不扩大。

## Decisions

### 1. 把声明、输入与执行错误分开检查

这次从十项能力的真实请求开始审阅。入口包括 `internal/tool/binding.go` 的全部注册、`catalog.go` 的定义与分派、各自 decoder、两家 reducer、Runtime 准入、结果 codec 和原生回放。发现三处共性问题。

1. `internal/tool/task_catalog.go` 的 `serverSchemaMode` 只给 update_plan 关闭服务端严格模式。`internal/provider/openai/request.go` 如实发送这个值，目录当前只检查模式存在。根据 [OpenAI 函数调用严格模式](https://developers.openai.com/api/docs/guides/function-calling/#strict-mode)，严格对象需关闭额外属性且全部属性必需。省略与 null 在本地有不同含义。当前声明可能在生成前就遭服务拒绝。这个结论来自对线上规则和本地真实请求的比对，没有把本地模拟当成官方服务报错。
2. `DecodeExecInput` 已支持 `workdir="."`。`DecodeGlobInput`、`DecodeGrepInput` 对语义相同的目录字段直接使用规范路径验证器，根目录点号因此被拒绝。`validateSearchPath` 还被其他能力复用，在这里全面放宽会改变补丁与内部参数边界。
3. 两家流归并器都只专门解释命令错误。`internal/app/task_progress_cli_test.go` 的服务检查只看任务入口，`internal/provider/openai/task_progress_test.go` 又期望除此之外的所有函数都严格，golden 可能把错误组合固定下来。仅修改单个模型描述、单个解析器或更新快照都无法防止同类回归。

**安装版追加复验。** 用隔离目录、临时 HOME 和本地回环服务在真实 PTY 检查实际请求。默认模式有六项、Plan 有五项同时声明严格与可省略参数，具体清单如下。两家在省略目录时 Glob 和 Grep 均成功找到同一文件。两家分别输入 Glob 根目录点号、Grep 根目录点号、Skill 同时提交 args 和 resource、Grep 非法正则，共八次均以各自通用 ready 错误终止，均为一次请求、零 ready、零启动。终端恢复正常。未运行用户目录中的代码。

**声明对照实验。** 对现有 37 份含工具的 Responses 请求 golden 做独立只读检查。36 份完整目录各有六个不一致，另一份规划目录有五个。仅在内存按下表调整模式后，所有样本通过对象关闭和必需字段集合检查。再模拟遗漏嵌套选项的必需字段或丢失 Grep 的显式 false，检查均能发现。实验只验证上述 schema 约束，未修改 golden，不能替代实际服务或修复后验收。

| 实际入口 | 发生错误或需防回归的边界 | Responses 服务端模式与安全指引 |
| --- | --- | --- |
| Read | offset 和 limit 可省略。按行从 1 起，绝对路径仍由已有工作区执行边界判定 | false。区分路径格式、起始行、上限 |
| Glob | path 和 limit 可省略，目录与匹配式语义不同 | false。分别解释根目录、glob 段和条数 |
| Grep | 除 pattern 外其余字段均可省略 | false。分开解释 RE2、glob、目录、输出模式及范围 |
| ReadArtifact | offset 和 limit 可省略，offset 从 0 字节起 | false。指引使用已返回的 ID 和字节范围，不披露 ID |
| Skill | args 与 resource 可同时省略，但不能同时出现 | false。分别说明引用、参数互斥和资源相对路径 |
| exec_command / Bash | workdir 和 timeout_ms 可省略 | false。保留既有命令尺寸、结构、命令、目录、超时顺序及固定摘要 |
| update_plan / TodoWrite | 仅前者可省略 explanation，两个 profile 各自严格 | false。识别所属入口的结构、清单和状态边界 |
| request_user_input / AskUserQuestion | 对象及选项数组成员字段都必填，ID、数量、唯一性和 UTF-8 上限仍由本地检查 | true。说明问题、选项及身份约束，不回显文字 |
| Write | 两字段必需，内容可为空 | true。区分对象、路径、内容和尺寸 |
| apply_patch / Edit | 自定义补丁与结构化编辑保留各自语法 | 不适用。分开解释无效操作、缺失终止、增删行、更新块及 Edit 结构 |

**三条统一约束。**

- `strict` 是 Responses 函数的服务端生成设置。Messages 和 custom 永不添加该字段。参考 Codex 的 `core/src/tools/handlers/shell_spec.rs:103,142,187` 与 `plan_spec.rs:49`，按工具定义显式选择。将现有 `ServerSchemaMode` 放回工具声明边界，与各入口的参数定义一起注册。默认完整目录为七个显式 false、两个显式 true、一个 custom。Plan 移除写入、补丁、命令，得到六个 false 和一个 true。仅调整表中前六个入口的服务端布尔值。不能把所有工具都关掉严格模式，不能强加默认字段、改成接受 null 或让传输层猜模式。`Skill` 若把全部字段改为必填，会和参数互斥直接冲突。
- 在冻结目录的纯内存构造阶段或等价的定义验证边界检查**全部**入口的模式和声明一致性。用现有受控 JSON 能力按当前 schema 子集递归检查对象及数组成员。对象声明明确 `additionalProperties:false`，必需项不重复、不指向不存在的属性。具有可省略属性的当前定义不能声明 strict true，全必填入口也要按批准模式防止误降级。未知模式或未来无法核对的新定义需显式补充规则才能发布。只在声明验证时做，禁止运行期按请求修补、自动重试或引入通用 JSON Schema 引擎。普通、Plan、携带目录的摘要、HTTP 和 WebSocket 共用固定定义，探测仍不携带工具。缓存证据随目录更新，当前任务、路径或模型选择不参与模式判定。
- 参考 Claude Code 的 `tools/GlobTool/GlobTool.ts:29,94` 与 `tools/GrepTool/GrepTool.ts:201` 区分可选目录与搜索表达式。在原生 DTO 解码后只对三个**目录字段**复用单个点号到规范根值的纯转换。Exec 保持已有契约，Glob/Grep 新增同义表示。原始数据仍原样续写，ready 和路径授权使用规范值。不得改宽 `validateSearchPath`、模式字符串、文件路径或 Hook 改写输入。`./src`、穿越、绝对搜索路径和无效过滤表达式不归一化。合法 `.cache` 不受影响。

**统一安全摘要。** 在工具边界由已验证的入口、不可伪造的原因类别和已知字段生成固定指引。原有 typed 命令原因纳入同一映射。复用已有校验位置返回类型化原因，禁止匹配 err.Error() 文本。先核对流、身份、模式和 wire。参数整体大小、封闭 JSON 结构、各工具字段值按既有次序判定。无法证明是字段错误时给入口格式提示。两家 reducer 只负责将安全摘要映射到原错误通道。例句为 `Invalid Grep pattern. Use a valid RE2 expression.` 与 `Invalid Skill input. Provide either args or resource, or omit both.` 不在未知工具、截断或错误 wire 时泄漏原始名称及参数。请求阶段的 HTTP 拒绝沿用原响应错误分类，不冒充本地参数错误。上表中只有写入和编辑的封闭语义错误允许触发第 4 节的一次纠错，其他入口不产生额外费用或调用。

### 2. 同一份工具目录描述入口和可达操作

只改提示词无法阻止合法意图换一种表达。直接把所有添加改名为 Write 会丢失工具身份，恢复时还可能被误认为有覆盖权限。因此选择在工具目录完成严格的语义判定。Provider 只组装、校验各自的原生传输并按实际类型回送结果。

| 真实调用 | 输入成立条件 | 执行能力和限制 | 必须匹配的原生输出 |
| --- | --- | --- | --- |
| Responses function `Write` | 完整路径、完整内容 | `fs.write`，原有创建或具备完整 Read 证据的覆盖 | `function_call_output` |
| Responses custom `apply_patch` | 单个 `Add File` | `fs.write`，只创建，强制人审 | `custom_tool_call_output` |
| Responses custom `apply_patch` | 单个 `Update File`，精确更新块 | `fs.patch`，仅更新已有目标 | `custom_tool_call_output` |
| Messages `Write` | 完整路径、完整内容 | `fs.write`，普通写入 | `tool_result` |
| Messages `Edit` | 明确空旧串、非空新串，未要求全部替换 | `fs.write`，只创建，强制人审 | `tool_result`，对应原 Edit |
| Messages `Edit` | 非空旧串，合法替换 | `fs.patch`，原匹配规则 | `tool_result`，对应原 Edit |

- `internal/tool/catalog.go`、`binding.go` 保持声明顺序与静态入口标识。编辑入口继续由 `fs.patch` 注册，只有同一冻结模式实际声明 `fs.write` 且闭环完整，才允许创建语义。当前 Plan 不开放这些写入。缺失真实消费者时拒绝不完整组合，不能靠解码绕过模式。恢复从原始调用校验事实，不能用当下的权限给历史追加能力。
- 统一修改工具说明、参数约束、示例及 Lark。说明首选 Write 提供整文件，已有目标使用精确替换。语法只声明可执行子集，添加和更新互斥，空行通过可选非空行体表达，避免空匹配词法单元。精确更新保留现有终止规则。声明变化进入工具定义、source revision、缓存指纹和受影响 golden。动态数据和审批状态不进稳定前缀。
- 用一个强类型判定替换只有 `ReadyCall/error` 的二选一。单项结果为已验证输入、封闭可纠正原因或硬错误。单项纯内存校验不代表获准执行。整个 sample 核对成功后才对外交付可执行组或未执行组。目录和工具包持有各自的静态映射及纯解析逻辑，两家 reducer、原生证据与 restore 共用相同规则。无需增加通用插件框架或向下层传 Provider 客户端。

### 3. 完整消费，保留字节和定位语义

- Responses 先核对 item、output index、call ID、输入 delta、done 和真实完成值。HTTP 继续核对已接收尾帧，WebSocket 继续核对响应归属。Messages 等待每个 block 闭合、全部字段及合法 message_stop。两个协议保留当前终态、用量和取消判据，识别到可纠正项也要验证其余成员。只要还有更强错误就不能返回一组“可纠正”结果。
- `patch_decode.go` 先识别单个操作头，完整消费直到合法结束。添加要求一个或多个 `+` 行，精确去一个加号，每行产生一个 LF。`+` 表示一个换行，`++x ` 保留第二个加号和行末空格，`+*** End Patch` 是数据。只有未加前缀的合法末行关闭添加，末后允许零或一个 LF。空文件和无末尾换行文本建议直接用 Write。禁止 CR、NUL、外层包装、隐式去空格、猜测缺失标记和第二个操作。
- Messages 严格区分字段缺失、null、空串和 false。空旧串创建保留解码后精确新串，包括换行形式和末尾状态。旧串非空、新串为空仍是删除匹配文本的现有更新。`replace_all` 不扩大为“清空文件后写入”。普通 Write 仍可明确写空文件。
- 原生输入与规范化后的参数分别遵守 1 MiB 上限。只创建复用 `write_input.go` 的规范路径、4096 字节、64 组件及规范编码大小检查。更新仍校验块数、重复替换和展开后的总量。任何纠错资格也要验证全量字节与其他限制。预览和最终审批预算另算。

### 4. 给文件参数错误一个可证明的边界

模型没有权限判定“可以继续”。按下列优先级收口。取消和持久化不确定仍服从现有唯一收口规则。

1. **拒绝整个响应。** 未声明或模式越权、身份或 wire 冲突、同轮重复 ID、缺字段、未知或重复字段、类型错误、非法编码、缺必要数据行、缺终态、冲突尾帧、非法用量、超限、危险路径、未支持操作或多文件都在此类。不得提交本 sample、用量、ready 或配对输出，不询问模型，不把已发送请求换传输重发。保留既有错误码及上游协议诊断优先级。对确定属于已声明文件入口的语法错误按原因提供静态英文摘要，例如 `Incomplete apply_patch input. Include the final End Patch marker.` 不回显解析器原错。未识别的工具名不出现在提示中。
2. **接受完整响应，整批未执行。** 仅允许下表穷举的语义错误。必须消费整项，复核同一调用的其他字段、其他块以及全体同伴。例如一个可识别标题后接第二个文件仍属于第一类。每项同时命中多条时按表顺序选首个，不能用首个错误短路其他检查。所有同伴均不产生前置读取、提问、命令、任务变化、候选、工具 Hook、审批或执行。一次响应只请求一次纠正。
3. **普通工具流程。** 全部输入可执行才建立 ready。目标不存在、已存在、证据变化、内容不匹配、权限拒绝、预览超额和不确定结果仍使用真实工具结果。不能利用工具参数纠错把这些结果改成自动重试，也不让一项普通执行失败撤销已提交的同伴。

| 反馈原因（按优先级） | 严格识别条件 | 模型收到的固定英文指引示例 |
| --- | --- | --- |
| `file_path_prefix` | Write、Edit 或 apply_patch 仅多一个前导 `./`。原始长度合规，余下已经是对应操作合法路径，无控制字符或跨平台绝对路径 | `Use a workspace-relative path without a leading ./ prefix.` |
| `patch_context_header` | 完整单文件更新使用 `@@ ` 加非空且不全为空白的定位文本，其余语法和预算均可验证 | `Use a bare @@ header and include exact existing lines as context.` |
| `patch_missing_base` | 完整非空更新块只有加行，没有旧行或上下文 | `Include existing lines for an update. Use Add File or Write for a new file.` |
| `edit_replace_all_create` | Edit 显式空旧串同时要求全局替换 | `Omit replace_all when creating a file with Edit.` |
| `file_no_change` | Edit 两串完全相同，含两空串，或 Update 有明确修改行且展开前后字节相同 | `Provide a real change or omit this edit.` |
| `batch_not_executed` | 该项本身完全合法，同批存在以上问题 | `Another input was invalid. No tools ran. Resubmit only what is needed.` |

有问题的项也以固定前缀说明全组未执行。只说明合法写法，不返回未经验证的路径、正文、标题、ID 或远端消息。无前缀的正文、零个数据行的添加、空更新块、只有上下文的块、`./../` 和第二个 `./` 不满足表中任一条件。禁止删标题、清理路径后直接执行、把全加行更新猜成创建或把解析失败兜底成 Write。

### 5. 创建来源为不可变约束，权限由实际操作决定

**保存来源。** 在 `internal/tool` 的写入输入和调用中用封闭的来源表达普通 Write、Responses 添加、Messages 空旧串创建。来源由已验证的入口和操作唯一决定，不能由模型或 Hook 自报。沿用同一个 `WriteInvocation`、`WriteCandidate`、审批、执行器与结果。更新 `tool.go`、`input_rewrite.go`、`result.go`、`write_result.go` 中克隆、等价、构造、校验和失败补偿路径，禁止丢掉来源或把所有写入固定为 `WireStructured`。普通 Write 仍走 `write_input`，两种只创建走互斥的 `create_input`，含必需来源和完整路径、内容。操作受限的写入绝不能构造 overwrite 候选或成功结果。准备失败仍可按现有不可确定操作元数据收口。

**路由与改写。** `internal/runtime/write.go` 不能从路径内容重新构造普通 Write 后再送 Policy。沿用有效调用。创建按 `fs.write` 触发规范 Write 的 Pre、PermissionRequest、Post 或 Failure 检查和 `*`，同一声明只匹配一次。`internal/extension/hook/matcher.go` 的 Edit/apply_patch 别名保持指向已有文件更新。现有只匹配更新的规则不会替代写入规则，用户说明须强调创建由 Write 匹配。改写只接受完整规范 `file_path/content`，沿用尺寸和信任门禁，原生原始输入独立保留。改写后重新检查有效目标，禁止改变只创建、审批义务或调用来源。拒绝优先，授权建议不能绕过人审。

**准备与发布。** `internal/tool/builtin/write.go` 当前在 `inspect` 中可能读出已有文件正文。只创建应在句柄绑定的目录遍历及目标检查处识别现有对象，禁止先读取正文再决定覆盖。已有普通文件（包括空文件、空白文件、已完整 Read）按 `write_conflict` 收口。目录、symlink、特殊文件和不可安全检查的目标沿用安全拒绝。不可把任意打开失败解释为缺失。禁止仅做 `Lstat` 后另开路径。复用现有上限 16 层的待建目录清单、私有同文件系统暂存、文件及目录 Sync，以及发布前对祖先与首个缺失组件的重验。发布以原子 no-replace 为最终裁决。审批后发生抢占不合并目录、不覆盖、不另取文件名。不能提供原子能力的平台拒绝。线性化后无法确定结果沿用 `outcome_uncertain`，不重做写入。

**授权。** 指纹绑定实际能力、只创建限制、有效路径、完整字节、祖先及目录计划。原始来源另外随不可变调用身份核对，不把临时 ID、终端状态或 Provider 传输字段写入候选指纹。`runtime/approval.go`、`exclusive.go` 将只创建与 Pre 强制人审合并为不可降低的限制，先服从 deny，仍须运行适用的同步检查。grant、委托或直接 allow 均不得替代人审。仅在合法且完整展示时提供 `[allow_once, deny]`，默认 deny，不授予或使用会话许可。无交互沿用拒绝。批准事实 Sync 后才可进行执行接收，拒绝与结果同批，旧请求或重复响应不生效。普通 Write 与更新、命令审批仍按各自原规则。

### 6. 整批未执行以一次提交闭合

直接把非法参数填进 ready 会使恢复程序误以为存在副作用。只发一条新用户消息又会留下未配对的调用。为此在 `internal/provider/provider.go` 的 prepared sample 使用互斥情况，并在 Runtime 明确分派，不能再用 `len(ready)==0` 推断最后一次回答。

```text
完成响应 + 所有成员和调用身份均已核验
  ├─ 无调用              → 原有回答、异步或 Stop 流程
  ├─ 全体可执行          → sample + usage + ready… → 正常工具与结果
  └─ 有封闭可纠正项      → 共同准备以下四条记录
       provider_native_commit(sample)
       sample_usage
       tool_batch_rejected
       provider_native_commit(tool_outputs)
                          → 一次 AppendBatch + Sync → 一次确认
                          → 首次且可继续时进入原工具续写点
                          → 第二次或无余量时明确失败
```

- 模型输出仍为原生 sample。保持真实文本、推理、签名、原生工具参数和原始用量的既有私有存储约束。仅在可按现有规则安全持久化时接纳。反馈为原生 tool outputs，使用上表类型与原始 ID 逐项对应。Messages 同一 user 消息中的每个 tool_result 都标 `is_error=true`，不创建用户 InputID。Responses 在原生 output 字符串中沿用 `functionOutputPayload` 的 `status=error`、受控 code、content，外层 item 只保留协议支持的字段。Messages 的 content 使用固定原因及指引。两家的 `tool_result.go` 均按相同依据验证整批，包括未执行的提问或任务，不能把错误文本当作回答。精确模板和原因由工具层生成，Provider 负责编码与配对。
- 新增一个必需的 `tool_batch_rejected` 事实，记录 sample index 与有序成员的 call index、Provider call ID、实际 facade、wire、解析能力、原因、冻结预览及字节数。至少一项符合纠错条件，合法同伴只能是 `batch_not_executed`。不存参数副本、虚构 invocation ID、工具 started/result、Hook 或审批。新增强类型构造、严格解码、深拷贝和验证。既有两类原生条目无需新 native kind。
- 两家原生准备各自构造相邻 sample 和 outputs，并在内存先验证两个 envelope、配对、用量、回执和展示。借鉴 `provider/async_context.go` 的共同所有权处理，沿用一次 resolution 及明确 discard，禁止分开执行两个可独立失败的历史安装。`runtime/sample_commit.go` 在一次持久化成功后共同安装，再发布一次 sample 用量、缓存观测和展示。只有请求实际发送过的前缀能成为 WebSocket 增量基线，本地新输出须在后续请求发送一次。
- `session/types.go`、`draft.go`、`payload_codec.go`、`replay_batch.go`、`replay_tool.go` 校验精确位置、同一 turn、连续序号、容量、调用 ID 和相斥分支。保留记录和批次上限。接纳前取消不提交，接纳后返回确定结果。Sync 不确定或 durable 后安装失败阻止继续，未提交部分不发布，已提交事实不倒退。只按既有合法尾部规则修复，不将半组当成成功，也不因发现完整记录语义损坏而截断。

### 7. 续写、成本与恢复

**最小授权。** `internal/runtime/turn.go` 的 `sampleOnce`、`runSamples` 新增未执行分支。原用户 turn 持有一次机会，按整组消耗，不按错误数消耗。在不触碰磁盘的前提下核对同伴的静态准入，任何已知模式或明确策略拒绝优先于纠错。所有成员进入 `TurnCallIDs` 的同轮唯一性和 64 次总额。先检查整组能否接纳，再统一登记，不生成 invocation 或 ledger 执行槽。未执行反馈按调用顺序占用当前 512 KiB 样本与 2 MiB 总预算，每项实际内容不超过 1 KiB，保留其余调用的保底额度，不使用 artifact。一个 sample 仍只计一次真实用量。

**一次新请求。** 第一次未执行组完整安装后，复用 `canContinue`、`afterTools` 和原有请求预检，在同一 turn 进入下一个 sample。当前样本计入 16 次上限，调用总量达到 64 时按现有工具续写限制结束。适用时接入真实 steering、异步上下文与压缩规则。它们、普通工具轮及 Stop 续轮均不能刷新纠错额度。不得丢失本次反馈后只把同一用户输入重发。若续写预检无法保留本组及配对并满足预算，则明确停止。新请求可能产生额外计费。它既可以正常结束，也可以提出新调用，随后仍走正常工具、审批和结果链。新请求使用新的调用 ID，不能继承同组已拒的任何许可或自动运行同伴。

**第二次与失败。** 本轮再次出现可纠正组，在所有校验和配额通过时同样提交完整四条事实，以 `turn_failed` 和 `file_correction_exhausted` 结束，无第三次机会。协议冲突和超出调用总量在本次提交前失败。预算不足按 `tool_loop_limit_exceeded` 或真实上下文错误停止。取消、传输失败、写入不确定或新请求尚未发出即失败时不隐式重试，不凭空生成用量。已确定的事实照常保留。

**原生核验。** `tool/native_input_evidence.go` 当前从 capability 反推名称和 wire，`provider/native_tool_evidence.go` 部分路径按名称查 capability。改成由真实原生入口和完整参数重获操作，核对原始调用、来源、ID、wire、有效改写和结果。两家的 `commit.go`、`ready_restore.go`、`tool_output_preflight.go` 及输出编码同样使用该判定。整批未执行只按未执行证据验证，不能伪造普通 result 过检。特别是两个 `commit.go` 当前会对 Write 或 custom 输入再次执行只允许成功的校验。应由同一个完整分类结果区分可执行和未执行，单独的原生项不得绕过整组证据。保留真实顺序、私有推理和原始参数，不从展示或错误文本重建 native。

**恢复与压缩。** `provider/native_sequence.go`、`native_replay.go`、`restore.go` 和 Session 共同校验每一个原生位置及其必需旁证。计数和 ID 跨检查点仍来自已验证的同轮前缀。正常输出、未执行输出不混组。恢复进入前完整校验包括被检查点覆盖的组，不为每次翻页重复解码全部历史。四条记录完整时没有待补工具，末尾若缺终态，只在本地闭合中断，不重发纠错或冒充正常成功。只创建的普通工具路径沿用现有 ready、批准、started、result 缺口补偿，已接收但结果未知时不探盘、不再创建。用实际 wire 补齐原冻结结果。针对恢复、分支及全量与增量请求分别比较有效原生序列、canonical bytes、指纹、用量和可见历史。

### 8. 交互只陈述已经发生的事实

- `openai/patch_draft.go` 仅在完整添加头和有前缀的已收齐行上预览。`anthropic/edit_draft.go` 不从字段先后猜创建。字段矛盾、后续第二操作、尾帧失败、被拒或终结立即撤回相应内容。临时草稿不进历史，不触发磁盘和权限。
- `tool/write_approval.go` 与 `protocol/payload.go` 通过类型和来源校验允许的决定列表。`tui/command_decision.go` 的选中索引、`approval.go` 的下界与上界和 `approval_view.go` 的三个固定选项必须同步调整。按实际 decisions 定位 deny，不能靠删除一行选项实现。保留拒绝反馈、Esc 与 Ctrl+C 规则，拒绝旧响应和重复提交，命令审批不变。
- 示例标题 `Create file · apply_patch · Never overwrite`。在同一可滚动区域展示完整目标、待建目录、改写说明、转义后全部内容、空行和文件末尾换行状态。现有固定路径行可能被截断，必须能读到真实末端。按终端显示列宽换行，缩放后保持可达。展示超过 256 KiB 按 `write_preview_too_large` 在审批前拒绝。小到无法辨认目标或操作时暂停批准，仍可中断。展示不得解释 ANSI 或改变写入字节。
- 持久化证据驱动 `Not run` 及固定原因，同伴单独说明因同组错误未运行。`internal/domain/transcript.go`、Provider 投影、`runtime/tool_history.go` 和 `app/transcript_queries.go` 以原生位置与未执行证据生成独立项，不关联虚构的普通工具锚点。保持主线、详情、回翻、恢复、无色终端的顺序与安全摘要。保留已确认文本，未执行组不触发最终答案、读文件计数或任务应用。
- 只有实际发起新的请求后才显示短暂的 `Asking model to correct input…`，未确认发出时只显示已知事实。用有界强类型的 Runtime 展示状态，关联 turn 和 sample，结束、取消、切换线程时清除，不新增持久 UI 记录。第二次失败提示 `File input correction limit reached. No tools ran in this batch.` 纯文本不注入状态，机器输出保持当前结构和已定义错误分类，不输出未经处理的模型参数。

## Risks / Trade-offs

- **生成差异** → 新接入模型即使支持同一协议也可能返回未声明工具或不支持的语法。固定入口、有限反馈和明确诊断提供可预测行为，无法保证所有第三方实现均兼容。
- **多一次请求和延迟** → 每轮至多一次纠错，保留调用、字节、上下文限制及真实用量。正常创建、硬错误和用户拒绝不消耗纠错机会。合法同伴需由模型重新提出，以免发生部分执行。
- **数据与误操作** → 原始内容只按现有私有 native 和合法工具事实准入。错误、日志和未执行投影只使用封闭字段。禁止保存敏感 Header、密钥或未经验证的失败请求。无法安全归档或构造配对时放弃纠错。即使编辑入口改写，也始终受只创建限制。
- **恢复复杂度** → 选择一种新事实和一次提交，避免伪造执行轨迹。用固定当前 fixture 和确定性故障注入验证尾部、抢占、取消、Sync、跨检查点身份与错误来源。
- **缓存与性能** → 目录内容变化会改变稳定前缀。核对受影响的工具 golden 和缓存回归，避免每帧重解析历史、每个工具建立获批状态或每个供应商新增独立调度器。

## Migration Plan

1. 先在当前实现上保留可检出真实问题的最小断言，复用现有测试和隔离终端。按 [任务](tasks.md) 在一个变更内接通声明、解码、执行、配对、恢复和展示，全链路完成前不单独发布声明。
2. 只维护唯一当前内部契约。保留原来合法的普通 Write 与更新事实。新增分支、严格校验及必要的固定样本同时落地，不引入版本字段、双 reader、历史修补或格式猜测。既有已失败的轮次不会被自动重跑。
3. 按场景核对安装前候选构建。更新架构、用法、踩坑和能力状态，区分模拟、真实服务与未覆盖场景。评审通过前不宣称修复生效。回滚时整体回退声明与实现，旧二进制无法读取含新事实的线程，应保留原日志并使用支持这些事实的构建恢复，不删除或改写历史。
