## Context

基线 `62df5c9`。`internal/session/loader.go` 的 `loadJournalRange` 对每条带换行的完整记录调用 `DecodeRecord`，随后才决定批次是否齐全。`codec.go` 的严格解码会进入 `DecodeToolCallResultPayload`。`payload_codec.go` 的 `validateToolCallResultPayload` 和 `task_progress.go` 的 `validateTaskResultPayload` 依靠 `validationInvocation` 拼接 `payload-validation`、虚构命令、路径、模式、空文件内容或占位替换，再调用依赖 ready 的解码。Question 已有独立 `ValidateQuestionResultShape`。`draft.go` 的真实结果编码、预检和 Runtime 计算结果摘要也要经过这段路径。

`replay_tool.go` 取得 `call.ResultInvocation()` 后调用 `payload.Domain(effective)`，再按已有事实生成 `InputResultEvidence`。此处能证明真实关联。当前 `decodeGrepResult` 用载荷自身的 mode 构造匹配项，`NewGrepInvocationResult` 只取身份，`ValidateResultInput` 尚未比对请求模式。相反，Write 成功字节和行数在 `Domain` 及 `ValidateResultInput` 重复比较。前者是待复现的关联缺口，后者是明确的重复职责。

## Goals / Non-Goals

- 对给定字段明确回答能否只凭一条完整行判定，若不能，列明需要的真实证据。非法完整行仍先于残批修复被拒绝。合法但尚无 ready 的独立载荷不获得执行或恢复资格。
- 维持唯一当前格式、记录词汇、序列化顺序、checksum、冻结文本和公开的严格解码行为。不改 Session 的读写、租约和 G05 的回放状态机，不把 Tool 绑定到 Session 类型。
- 在线调用由 G07 提供，磁盘关联由 G05 提供。共用 Tool 的比较规则，Session 不依赖 Runtime。G15 不生成执行或授权事实，不修改三种写入批次与 G03 收尾。G16 决定上限和分配依据，G15 不新建常量、票据或账本。

## Decisions

### 1. 将判定放在证据首次完整的边界

| 边界 | 输入与职责 | 成功后允许的操作 |
|---|---|---|
| 完整行或待编码载荷 | Session 严格解码当前字段，核对唯一 metadata 分支及其 wire，Tool 校验单条结果的领域事实。带 envelope 时额外核对描述符的 thread | 只得到 `ToolCallResultPayload`，不伪造 Provider 调用 ID、不推断授权或更新投影 |
| 真实调用 | `Domain` 使用真实 invocation 形成 `InvocationResult`。`tool.ValidateResultInput` 核对身份、能力、wire 及可比较的输入字段。在线冻结沿用同一关联校验 | 可交给实际门禁和执行证据核对，尚不能据此推定已持久化 |
| 已选输入、准入及回放次序 | 结合 `InputResultEvidence`、审批与 started 次序、同步检查和预算证据。在线使用 G07 的提交边界，回放使用 `replay_tool.go` | 拒绝冲突结果后不得授权或安装。回放的临时累计值只用于验证后续事实，整段失败不发布部分状态、不执行修尾 |

保留 `DecodeRecord` 对每条完整行的验证，包含被中断批次中已有的完整行。一条缺少关联事实的残批只能按 G05 的批次规则处理，不能把残批的记录当已提交调用尝试执行。已提交前缀的关联损坏必须阻断修复。若将全部校验移到回放，损坏的完整行可能随残批一起被截断。

按 `internal/app/session_service.go` 的现有顺序，`Load` 只读扫描并可能给出修复凭据，`Plan` 和恢复校验成功后才实际 `Repair`。不要在 Loader 引入第二套 ready 表，不能把“存在修复凭据”视作“已允许截断”。完整和元数据回放都在 `acceptResult` 核对关联，只有完整回放需要收集完整投影。测试分别命中非法完整行、合法残批和已提交前缀关联错误。

### 2. Session 只解释持久化形状，Tool 只解释结果语义

1. 在 `payload_codec.go` 的结果边界集中检查十个类型化 metadata 指针中恰有一个非空且与 capability 匹配。显式列出允许的 wire。保留既有 strict decoder 对未知、缺失、禁止的 null、非法枚举及数值的拒绝，不引入反射、无类型 map 或第二套 JSON 定义。`PreFeedback` 为独立的受限字段，不能充当结果分支。
2. 复用 `ToolCallResultPayload`。收窄 Read、Glob、Grep、Write、Exec 的转换到各自的类型化 metadata。Read 的 `NewReadResultMetadata` 当前要求 `ReadInput`，可增加只收实际区间与结果字段的纯构造器，现有构造转用它。由 `ReadResultMetadata.Validate` 保留正 offset、合法 limit、返回区间和路径检查。禁止用占位路径满足签名。
3. 从 `InvocationResult.Validate` 分离不依赖 Provider ID 的公共校验，复用 `ModelPreview`、`ResultBudgetMetadata` 及原有 code 规则。唯一对外的真实结果仍要求合法 Provider ID。以 `ValidateQuestionResultShape` 为先例，只为 Task、Exec 等确需跨字段判断且已有两处消费者的规则提供窄的类型化入口。已有 metadata 构造器和 `Validate` 足够时直接调用，不为十种能力逐个建立校验接口、策略注册表或完整的影子结果。
4. 将 `ValidateFrozenResult` 的搜索可见性规则与保存描述符约束拆出供两端调用。`WithPreFeedback` 对能力、状态和段内结构的约束也要能独立判断。是否必须出现、槽位和具体反馈来源交给真实检查计划。不要创建第二个包含十份字段的领域联合体或用空 invocation 走完整构造。
5. `NewToolCallResultDraft` 继续检查真实冻结结果和编码映射。单行解码与 `Domain` 都是可直接调用的入口，后者不能依赖调用者先运行解码。二者共享字段选择和转换函数，各自一次调用内每个分支只解析一次。回放取得真实调用后优先使用已知的类型化转换，禁止在同一路径内调用 `validateToolCallResultPayload` 再完整调用 `decodeBaseResult` 重做同一次转换。不同可信入口的独立校验保留，不在可变 payload 上保存可信标记。
6. `internal/runtime/input_selection.go` 的 `rememberToolResult`、`cachedResult` 通过 draft 字节维护证据摘要。保留重入时根据当前结果重新验证与比对摘要的能力，禁止只信任缓存字段。不要为节省一次校验引入跨阶段可变缓存。

### 3. 逐能力迁移隐含校验

| 能力 | 完整行需要证明 | 取得真实调用后需要证明 |
|---|---|---|
| Read | 结构化 wire、相对路径字段、请求区间范围、返回区间与截断元数据 | `RequestedOffset`、`RequestedLimit` 等于真实输入。错误占位和规范化相对路径不与原始路径做字符串硬比较 |
| Glob | 匹配项、跳过及省略计数、截断、可见正文与搜索保存描述符一致 | 身份与能力匹配。不从结果反推 pattern 或重新遍历目录 |
| Grep | 模式合法，`content`、`files_with_matches`、`count` 使用各自的匹配字段，统计与保存规则同搜索约束，空匹配也须检查模式 | `GrepMetadata().Mode()` 等于 `Input().OutputMode()`。不重新执行正则或根据文本猜模式 |
| ReadArtifact | 记录携带的 ID、offset、limit 有效，成功页面范围与预览一致，失败不得带成功页面 | 请求与真实输入一致。另由现有引用表验证来源、保存长度、完整性和可访问性 |
| Skill | 行内输入合法，成功附件的名称、参数、内容和预览一致，失败无附件 | 输入与真实 Skill 请求一致，不重读磁盘或重新展开技能 |
| Patch | 仅该能力允许 `structured` 与 `custom_freeform`。路径、替换数量、增删行用 `PatchResultMetadata.Validate` | 本次 wire 必须与 ready 一致，按选中输入核对路径和替换数，不虚构 old/new 或重算 diff |
| Write | 结构化 wire、路径规则、操作类型、成功与不可用状态、字节和行数范围 | 比对有效路径。仅成功时核对实际内容的字节数与 `WriteLineCount`，删除 `Domain` 的重复判断 |
| Exec | 工作目录、双流统计、截断和保存由元数据约束。保留启动失败、未知退出、超时、取消、拒绝与不确定状态的组合限制，成功不能被简化为退出码等于零 | 比对有效工作目录与真实候选，不根据结果构造命令、推测用户超时值或重读输出 |
| Question | 复用 `question_result.go` 的形状检查，覆盖摘要格式、计数、完整回答、标签结构和失败无回答 | 核对真实问题指纹、题序、选项、标签与规范回答。不重问、不裁剪已接收答案 |
| Task | 保留 `task.go` 对行内输入、完整更新和英文计数确认的校验。成功必须匹配行内输入，非成功无已应用状态 | 用 `TaskInput.Equal` 比较 facade profile 和完整更新。状态来源仍是已提交的成功结果序号 |

逐项核对假构造曾间接触发的规则。`PatchResultMetadata.Validate` 和 `ExecResultMetadata.Validate` 已使用 `validateSearchPath`，`WriteResultMetadata.Validate` 已使用 `validateWritePath`，避免再解析一遍真实或伪造的请求。`NewTaskReadyCall`、`NewSkillReadyCall` 与 `NewReadArtifactReadyCall` 过去取自行内实际字段，移除时要保留这些字段自身的合法性判断。命令正文、文件内容、查询正则和未记录的替换文本不属于单行证据。

还要核对字段转换是否在检查前丢失信息。`GrepMatchPayload` 记录 `Count`，`decodeGrepResult` 的 content 分支调用 `NewGrepContentMatch` 时没有传入此字段。`internal/tool/search_result.go` 中 `validateFor` 虽要求该模式的 count 为零，此时看到的已是构造后的零值。先以非零 count 的完整行验证这条静态发现，要求转换前拒绝。该例只需要行内证据，和合法模式与真实输入错配分开断言。

实施时按任务 3.3 检索发现，`approval_metadata.go` 同样借用空 Write 内容、占位命令和固定替换数检查审批目标。把已有路径与超时规则直接放在 Tool 的纯校验入口，审批载荷只传实际能力、相对目标及超时。保留相同的拒绝条件，不修改授权、审批次序、记录形状或重放决定。

### 4. 只从已确认事实取得关联

- 结果行没有独立的 Provider 调用 ID。按本地 invocation 定位唯一 ready，取得真实 Provider ID，核对记录中的实际字段。带输入改写时沿用 `ResultInvocation` 的选择。拒绝时以原调用和未执行状态为准，放行后按有效输入核对。不能用结果字段反向构建 ready 或拿改参说明代替选择证据。
- `ValidateResultInput` 负责真实输入可证明的字段。在线返回的 Read 区间、Grep 模式、Skill 输入、ReadArtifact 输入、Question 输入与指纹均须来自本次真实调用。已有 Task、Patch、Write、Exec 比较继续复用。还原时先比较载荷携带的输入，再调用会把真实输入写入结果的构造器，防止冲突被覆盖。`InputResultEvidence.ValidateResult` 保留门禁、执行与恢复来源、改参说明和反馈义务。G07 的成功候选比较仍须核验已批准的具体修改，不能仅凭路径和计数通过。
- `DecodeToolCallResultPayload` 继续核对当前记录的 thread。搜索和 Exec 的描述符还须与调用及流类型匹配。行内描述符合法不代表该引用已提交或允许读取。禁止在解码、预检和摘要计算中打开 artifact 或检查当前文件系统。
- 删除 `validationInvocation` 及 Task 分支中的回流。保留 `PreflightTaskResult`、`PreflightQuestionResult` 的真实编码上界检查。不得将二者与磁盘提交合并，不改合法 draft 的稳定编码与摘要。

### 5. 区分在线候选失配与日志损坏

| 首次发现冲突的位置 | 处理及禁止事项 |
|---|---|
| `readonly_batch.go` | 真实位置确定时按 `invalid_tool_result` 生成该调用的有界错误，丢弃无效观察及错误来源的 descriptor。`ReadonlyMaterial` 里可能只有搜索候选或范围窗口，先核对可见的身份和实际输入，再决定 `TextOutputCapture.Finish` 是否发布。已被判为无效的材料只关闭资源。最终预览生成后才验证冻结行可见性，不能用最终正文约束尚未渲染的搜索材料 |
| `exclusive.go` | 保留 `executeExclusive` 对不可信返回值的 `ResultOutcomeUncertain` 处理，原效果不得改写为未执行。Patch、Write 候选特有的 `Matches` 保留。仅对依赖真实输入的公共判定去重。Question 的回答、Task 的预检拒绝仍按其原有可判定失败语义处理 |
| 在线提交前缺失可信来源、回执或已选输入 | 停止该组并保留已确认前缀，不能构造另一条结果替代，更不能因数据不一致重做执行 |
| 完整行、已提交回放或已冻结结果重入 | 一律拒绝相应证据，不能使用在线执行器失败替代、补偿、删除尾部或重新询问使其通过。恢复只为合法计划中真正没有结果的位置写补偿 |

若需要在保存前查看材料，优先把已有的真实输入比较复用到 Tool 内部的材料构造或校验处，向 Runtime 只返回匹配结论。`ValidateFrozenResult` 继续在冻结边界核对搜索可见文本，禁止从磁盘重新取全文或把整个内部材料暴露给 Runtime。

## Risks / Trade-offs

- 移除假输入可能扩大可接受集合。分别用独立行损坏与真实输入错配定位拒绝步骤。合法行不带 ready 的单独解码作为正例。不能通过要求所有单行都有 ready 来规避拆分。
- Grep 模式错配先用两种合法模式、相同空匹配和正确 checksum 构造最小对照。单行应通过，已提交错配结果必须在关联层失败。若已有其他规则能拒绝，定位实际边界后复用，不叠加镜像检查。
- 还原时可能无意更改排序、预览或截断。使用 `testdata/current` 固定字节、改参崩溃切点与双 Provider 原生序列对照，不刷新 fixture 迁就新输出。既有非法记录失败关闭，不提供兼容读取或就地改写。

## Migration Plan

1. G05、G07 验收后，先固定完整行、残批、真实关联及正常恢复的边界。按公共字段与 metadata、专用结果、真实输入的顺序迁移，迁完一个分支即删除原假构造与重复判断。
2. 如果 G16 先完成，公共标量检查直接使用其 Tool 上限。否则继续沿用既有常量并将限额调用点交给 G16。共享文件 `internal/tool/result.go` 仅分别调整验证分层与限额来源，不新增互相依赖的接口。
3. 以严格规格、全仓验证、原生冒烟、完整与元数据回放以及双 Provider 恢复等价为退出条件。回退本项时保留 G07 的交接和 G16 已有的静态规则，已证实的关联修复单独保留。无需数据转换。
