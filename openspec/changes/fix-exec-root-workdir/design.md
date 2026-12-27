## Context

[提案](proposal.md) 的用户可见契约见 [命令执行规格](specs/tool/command-execution/spec.md)。排查基线为 EasyCode `3e8dd660`。在工作区运行同一客户端，以本地 Responses 流构造只差一个字段的对照。

| 完整调用参数 | 当前观察 | 预期 |
| --- | --- | --- |
| `{"command":"pwd"}` | 进入审批，显示 `Workdir: .` | 保持 |
| `{"command":"pwd","workdir":"."}` | `stream_protocol_error`，仅提示 `Responses ready call is invalid` | 同一根目录审批 |
| 合法 Write 请求 | 进入文件创建审批 | 保持独立路径 |

真实服务对相同编程意图既可能先发 Write，也可能先发带点号的命令。原故障轮只留下输入与失败事实，未保存被拒的原始参数。对照实验证明这条故障路径可以稳定复现，无法据此认定每次相同摘要都由点号引起。验收以确定性输入为准。

两条调用路径在 `internal/tool/catalog.go` 的 `CatalogSnapshot.DecodeReadyCall → decodeFacadeInput` 汇合。OpenAI 在 `internal/provider/openai/tool_call_stream.go` 的 `completeToolCall` 核对已闭合参数和身份，Anthropic 在 `internal/provider/anthropic/reducer.go` 的 `reduceBlockStop` 收齐工具块。随后 `DecodeExecInput → ExecInput.Validate → validateExecTarget → validateSearchPath` 按段拒绝点号。OpenAI 包装通用摘要，Anthropic 返回通用协议错误，`internal/fault/public.go` 只投影公开码和消息，所以用户看不到失败字段。

## Goals / Non-Goals

**目标**

- 两家命令工具共享一次解释规则，在线归并、持久化证据核验、执行候选和审批对象一致。
- 用户能从安全消息判断修正方向，失败保持原来的终止语义。

**范围外**

- 不修改服务商配置、请求协议、命令说明、schema、权限、Hook 改写规则、会话格式或其他路径解析器。无隐式切换协议、自动修参数重发或自动批准。
- 不新增诊断记录、原始帧采集、完整请求日志或跨工具的通用错误框架。

## Decisions

### D1 在结构校验之后解释完整的点号

在 `internal/tool/exec_input.go` 的 `DecodeExecInput` 保留 80 KiB 对象上限、超时默认值和 `codec.DecodeObject` 的严格字段检查。对象成功解码后，在局部 wire 值上仅做一次完全相等判断，把 `"."` 映射为空串。随后沿用当前强类型值校验顺序。同步修正 `Workdir()` 的注释，明确下游观察到工作区相对目录，空串代表根。

| 输入 | 解释或失败点 |
| --- | --- |
| 缺省、`""`、`"."`、JSON `"\u002e"` | 执行目录 `""`，审批显示 `.` |
| `"src"`、`".cache"`、`"a/b"` | 原值进入现有路径和目录句柄检查 |
| `" ."`、`". "` | 不修剪，不当作根，仍逐段验证并按真实目录解析 |
| `"./"`、`"./src"`、`"src/."`、`"a//b"`、`".."`、`"a/../b"`、绝对路径、反斜杠、NUL | 目录校验失败 |
| 缺少必填键、类型错误、null、重复键、未知键、尾随对象 | 结构校验失败，不使用部分解码结果 |
| 空白命令、超出 64 KiB 的命令、显式超时 0 或超界 | 按命令、目录、超时的现有次序失败，省略超时仍为 120000 ms |

不在共享 `validateSearchPath` 放宽单个路径段，避免改变 Glob、Grep 等语义。`filepath.Clean` 会折叠非法路径，依赖操作系统的解析也会把机器环境引入纯解码。`NewExecInput` 同时服务 Session 解码和 `internal/tool/input_rewrite.go`，并会把 0 视作默认超时，因此保持其严格目录契约，不能用它替换 wire 输入校验。

### D2 在参数解释前核对调用类型

现有 `completeToolCall` 在 `DecodeReadyCall` 成功之后才比较 `ready.WireKind()`。如果 `custom_tool_call` 借用了 `exec_command` 名称，同时输入无法解码，直接增强现有错误消息会先报命令格式错误。该调用从未符合命令工具的协议，用户也就无法通过改变目录解决问题。

按以下顺序处理。每阶段失败立即终止，不继续分析其他字段。

1. 保持 reducer 的分片上限、完整性、同一 item 的累计内容、结束状态、顺序、调用身份和重复 ID 检查。流层已有的 1 MiB 结构化输入限制与错误语义独立。Anthropic 工具块在参数解码前已经判定的不完整 JSON 仍由该层报告。
2. 在 `CatalogSnapshot.DecodeReadyCall` 的单一当前签名加入实际 `ProviderWireKind`。OpenAI 传 `nativeToolCallInput` 得出的 wire，Anthropic 的 `tool_use` 传 `WireStructured`。复用 `advertisedFacade` 一次查找，先校验当前 family、工作模式下的名称和声明 wire，匹配才进入 `decodeFacadeInput`。类型不符使用工具包内可判别的固定错误，归并器沿用协议类型摘要。移走 OpenAI 事后同义检查，不建双签名，不影响 Patch 自定义输入、未知名称与非 Exec 正常调用。
3. 只有此处通过的 `CapabilityExec` 才能产生下表的原因。`ValidateNativeCallInput` 已在原生证据边界核对 wire，继续共用纯解码，恢复失败不能套用面向实时调用的建议。同步调整两家 `post_output_helpers_test.go` 的调用点，验证原有结构化工具和自定义 Patch 的正反例。

### D3 只向归并器提供封闭的安全原因

在 `internal/tool` 产生可判别的命令输入错误。使用私有错误类型及固定原因常量，在已知失败点标记分类。结构错误只在 `DecodeExecInput` 边界归类，不携带解码器原始错误。字段分类来自已有校验分支，避免第二遍解析、取错误字符串或从用户参数猜字段。保持其他调用者的错误契约。

给两家归并器提供一个窄的工具包查询函数，形如 `ExecInputSummary(family domain.ProviderFamily, err error) (string, bool)`。用类型判断提取分类，按已注册 family 的固定 facade 名和下表的常量生成摘要。只在 Exec 解码错误上返回真。未知分类、无效 family 或其他错误沿用调用方当前分支。不导出可变表，不在 TUI 重做分类。下表用 OpenAI 名称举例，Anthropic 只将工具名替换为 `Bash`。

| 分类 | 安全消息 |
| --- | --- |
| 完整参数总尺寸超限 | `Invalid exec_command arguments. The JSON object exceeds 80 KiB.` |
| 输入结构 | `Invalid exec_command arguments. Check required fields and JSON types.` |
| 命令 | `Invalid exec_command command. Use non-empty UTF-8 without NUL, up to 64 KiB.` |
| 工作目录 | `Invalid exec_command workdir. Use "." for root or "src" for a subdirectory. Omit the "./" prefix.` |
| 超时 | `Invalid exec_command timeout_ms. Use 1000 to 600000 ms.` |

总尺寸比较原始参数字节数，80 KiB 等于 81920 字节。零字节在能到达解码边界时归入结构错误。总尺寸合格后再判断结构，最后按命令、工作目录、超时排序。64 KiB 命令上限只统计解码后字符串。比如包含大量合法空白或 Unicode 转义的参数，即使命令短也可能超过总上限。不能把原始对象重新编码后计数。

流分片未完成、错误 call ID、未注册工具、wire 类型冲突及 Anthropic 在工具解码前已判为不完整的 JSON 继续使用原协议错误。两家 reducer 只在已识别且参数完整的命令解码失败时使用新摘要，保持 `fault.CodeStreamProtocol`。无效 sample 整体失败，先前已解析的同批调用也不能进入执行。既有 `fault.Project`、失败事实和对外错误通道复用安全文本。`--print` 的正常答案输出不得混入诊断。拒绝把底层 cause 拼入错误、事件或日志，避免泄露未知字段名和命令参数。

### D4 原生证据与执行值分工

1. OpenAI 保留原有 `function_call.arguments` 字符串，Anthropic 保留 `tool_use.input` 的原生语义，严禁用规范化后的工具输入反写。ID、原生 item 位置、后续 output 与推理项保持原样。
2. 规范目录进入 `ReadyCall`、原始 invocation、现有 PreToolUse 流程和执行候选。`internal/session/draft.go` 写入唯一规范根值，`internal/session/payload_codec.go` 沿用现有构造。Hook 如实际改写，仍按原始与有效两份证据核验，审批展示真实有效目标。
3. 两家 `ready_restore.go` 及 `internal/tool/native_input_evidence.go` 复用 `decodeFacadeInput` 核对原始 invocation。原生点号与已存空目录匹配，原生点号与已存子目录拒绝。无新 reader，不重写日志，不重跑命令。
4. `internal/tool/exec.go` 使用规范目录、命令、超时与既有策略输入构造候选。审批延续 `internal/tui/command_approval.go` 的根目录展示。macOS 沿用已打开的工作区目录句柄及沙箱。相同语义的候选指纹相等，不合并不同调用的 ID、ledger 或授权。

将点号写入通用路径值会扩大下游接受范围。只在请求编译端提示模型省略字段会改变稳定前缀，且无法校验恢复时已有的原生项。两种做法均舍弃。

### D5 证据和验收边界

| 风险 | 最小可检验的证据 |
| --- | --- |
| 错误优先级 | 自定义 wire 搭配命令名与无效入参，先报类型错误。合法结构化 wire 搭配 `./src` 给出根和子目录示例。验证当前目录未暴露 Exec 时没有命令字段诊断 |
| 两个独立字节上限 | 用合法短命令加空白精确构造 81920、81921 字节，另用 65536、65537 字节的 ASCII 命令且总尺寸合规。跨越分片边界也必须给出相同判定 |
| 分片归并与样本原子性 | 在双 Provider `TestExecSSEChunkingAndRejectedSamples` 现有样例中加入点号及一个合法调用后接非法命令，核对完整输入才 ready，失败无任何执行 |
| 错误泄密或误导 | 以合成标记覆盖结构和字段失败，检查公开摘要、失败记录和常规诊断，保留非命令与不完整流对照 |
| 原生恢复与缓存漂移 | 扩展 `TestExecNativeResultsRestoreExactly` 与 `internal/provider/testsupport/tool_restore.go`，保留 `src` 的既有 golden，增加根值的固定期望及不匹配拒绝。逐家比较同一原生历史连续与恢复的请求 bytes、顺序和 fingerprint |
| 候选与执行偏离 | 复用 `internal/app/exec_interactive_darwin_test.go` 的双 Provider 批准链和现有拒绝路径，对照根目录审批、逐次授权、取消无启动、允许仅一次。复用 `internal/tool/builtin/exec_darwin_test.go` 的目录句柄与沙箱回归 |

比较分两个层次。三种写法的执行候选、工具声明与稳定前缀可直接比较。带点号和省略字段的原生历史本来不同，完整后续请求只在各自相同历史的连续与恢复路径之间做逐字节等价检查。

## Risks / Trade-offs

- [同一通用错误可能另有原因] → 分类限定在已证实的解码点，其他协议错误保留，验证时不用模型是否恰好调用命令判定成败。
- [默认值掩盖非法输入] → 保留原字段存在性和显式 0 拒绝，根目录别名只作用于一个已解码字段。
- [用户误以为目录解析即授权] → 真实根目标照常进入权限与沙箱判断，不可用平台继续失败关闭。

## Migration Plan

经评审后先落实调用类型前置判断，再实现共享解码、恢复证据、安全摘要与终端验收。使用合成流、标准质量门和 macOS smoke，无需真实服务凭据。确认工具声明及旧 golden 无变动，再同步规格和相关说明。

无数据迁移。若需回退，应先停止新轮次。旧程序可能拒绝新产生的含原生点号的历史，保留日志并用修复后的版本重新打开，禁止改写历史或重放命令。若仅文案异常，可独立撤回摘要映射。
