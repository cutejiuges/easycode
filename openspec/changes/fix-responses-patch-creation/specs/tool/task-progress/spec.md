## MODIFIED Requirements

### Requirement: Task progress has two strict facade profiles and one current semantic contract

系统 SHALL 暴露唯一能力 `task.progress`。Anthropic structured facade SHALL 为 `TodoWrite`，唯一输入为 `todos` 数组，条目必需且只允许 `content`、`activeForm`、`status`；OpenAI function facade SHALL 为 `update_plan`，唯一输入为必需 `plan` 数组和可选 `explanation`，条目必需且只允许 `step`、`status`。两个 facade SHALL 分别使用当前严格 decoder，在工具层构造带必需语义来源 profile 的封闭 TaskInput，并持有同一纯规范领域 TaskUpdate；不得使用版本字段、通用字典或同时接受两种 facade shape 的兼容 decoder。领域 TaskUpdate 只保存规范任务标签、active_form、status 和 explanation，active_form 允许为空，不认识 Provider、facade 名称或 wire DTO。TaskProgressState、checkpoint 的 task_progress 与 tasks.snapshot 只携带纯规范更新和成功来源，不重复 profile；profile 与 Provider 输入约束留在工具输入、Session 工具事实及对应 Provider facade 的校验边界。

每个输入对象及条目 MUST 拒绝 null、重复键、未知字段、非法 UTF-8、尾随 JSON value、缺失必需字段及另一 facade 的字段。Anthropic 的 `content` 和 OpenAI 的 `step` SHALL 成为共享任务标签，原始合法文字逐字保留；Anthropic 的 `activeForm` 必需且逐字保留，OpenAI 对应语义字段必须归一化为空且不得在 wire 输入携带它。`explanation` 只属于 OpenAI，缺省表达无说明，不通过空值或 Anthropic 附加字段绕过来源约束。唯一当前工具输入 decoder SHALL 显式接收 Provider family 与 facade profile，校验两者、允许字段及领域规范更新的一致性，不根据 JSON 字段猜测 facade、不先试一种 decoder 再退回另一种。原生恢复和离线只读正文查询 SHALL 复用相同已验证工具输入/result evidence；领域值不替工具层解释 activeForm 必需性或 explanation 归属，不将 profile 作为历史格式或版本分派。

#### Scenario: Normalize each native facade
- **WHEN** 两家分别返回合法 TodoWrite.todos 与 update_plan.plan 完整输入
- **THEN** 两者产生 `task.progress` ready call，各自保留对应来源、完整条目及原生 facade/call identity，OpenAI 的 activeForm 为空而 Anthropic 的原文字不丢失

#### Scenario: Reject fields from the other facade
- **WHEN** TodoWrite 输入包含 plan/explanation，或 update_plan 条目包含 content/activeForm，或任一输入含 null、重复键、未知字段及尾随 value
- **THEN** 匹配 facade 的 strict decoder 拒绝，Provider sample 不产生可执行任务 ready call，也不更新已提交清单

#### Scenario: Reject an inconsistent semantic source
- **WHEN** 工具层 TaskInput 的显式 OpenAI profile 携带非空 active_form，或显式 Anthropic profile 携带 explanation 或缺少 activeForm
- **THEN** 工具 typed 构造、严格解码和 validator 拒绝该值，不让领域值识别 Provider，也不尝试另一种历史 reader


OpenAI update_plan SHALL 在实际请求中显式发送服务端 schema `strict:false`，以保持 explanation 可省略且 null 被本地拒绝的当前输入契约；false 不得因零值省略而交给服务端默认推断。本地严格 decoder/validator 的所有拒绝规则保持不变，不把服务端非严格生成模式解释为接受未知或非法输入。其他 OpenAI function facade 按 tool/invocation-loop 的统一服务端声明规则确定 strict 值。custom apply_patch 仍省略不适用的 strict 字段，Anthropic 不携带 OpenAI 的服务端 strict 字段。每 facade 的服务端 schema 模式 SHALL 为工具/Provider 边界的强类型固定策略，参与目录 canonical definition、source revision、fingerprint 与实际请求属性证据；不得存入领域任务值、按动态任务内容切换或用遗漏字段代替显式 false。

模型实际可见的稳定工具 description SHALL 披露：最多 20 项；每个模型提供的标签/activeForm 最多 512 UTF-8 bytes、非空、无外围空白和控制字符；OpenAI 可选 explanation 最多 2 KiB，控制字符只允许 LF/Tab；总文字最多 16 KiB、raw input 与 canonical snapshot 分别最多 64 KiB；标签精确唯一、至多一个 in_progress 且允许零个；每次完整替换、空数组明确清除、状态跨用户回合保留，以及 completed 只是模型报告而非验证证据。它 SHALL 说明适用于多步骤任务，成功后无需复述完整清单，只有下一次显式完整更新才替换当前清单。JSON Schema 的 maxLength 表示字符数，MUST NOT 被宣称或使用为 UTF-8 bytes 的唯一执行检查；实际字节约束仍由本地 validator 强制。静态说明不得混入当前任务、预算余额、来源 identity 或 UI 状态。

#### Scenario: Compile the optional explanation without server strict rejection
- **WHEN** OpenAI 首个实际请求声明 update_plan，schema 的 explanation 可省略且未声明 nullable
- **THEN** 实际 JSON 明确包含该 facade 的 strict:false；合法省略 explanation 的工具输入可解码，explanation:null 仍被本地拒绝，其他 function 依各自完整参数约束声明模式，custom 无 strict 字段

#### Scenario: Bind the server schema mode to stable request evidence
- **WHEN** 仅在固定测试目录中改变一个 facade 的服务端 schema 模式，或以不同注册顺序创建相同最终目录
- **THEN** 前者使目录 canonical/source revision/fingerprint 和实际请求属性证据可解释变化，后者保持完全相同；动态任务更新不改变这些静态值

#### Scenario: Describe the real byte boundaries in the first request
- **WHEN** 两家真实 CLI 将含任务 facade 的第一个请求发送给本地验证服务
- **THEN** 服务在返回 SSE 前核验实际稳定 description、schema、服务端模式和必需字段，并明确拒绝不符合协议的定义；golden 覆盖完整限制及两家字段差异，不以无条件返回固定 tool call 代替请求验收

#### Scenario: Decode only the explicitly selected facade
- **WHEN** 相同或混合 JSON 字段被交给显式选择的 family/profile，或来源 profile 与 native facade 错配
- **THEN** 工具边界按该单一 profile 拒绝非法组合，不猜测字段、不修改领域类型、不通过另一个 decoder 接受输入
