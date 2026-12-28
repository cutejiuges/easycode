# tool/mcp-call Specification

## Purpose

让本地服务提供的每个工具都能以可辨认且稳定的名字进入两种模型协议。用户看到的工具身份、参数限制、实际调用和历史证据须一致，外部说明不得扩大权限，无法安全交付的结果要说明原因。

## Requirements

### Requirement: Published tools keep their original identities and deterministic model names

一个已共享工具 SHALL 同时绑定来源、服务、原始工具名、模型名、有效定义、服务实例、发现与选择代次。原名限 1 至 128 个 ASCII 字母、数字、点、短横线或下划线，区分大小写。模型名为 `mcp__<server>__<tool>`。含点或超过 64 字节时点替换为下划线，保留至多前 46 字节，拼接双下划线及原始二元组规范 JSON 数组 SHA-256 的前 16 个小写十六进制字符。不得反拆模型名路由。模型名、原始身份或入口冲突时 MUST 拒绝新增共享。

单条声明至多 16 KiB，说明至多 2048 字节，缺省说明只使用固定模板和安全原名。按各服务确认的非空工具子集合并，每家跨全部服务的动态声明合计最多 64 项且至多 256 KiB，内置与动态组合仍不超过 1 MiB。替换某服务只核算最终集合，任一家超额时不截断、不驱逐、不部分发布。未选工具不进入路由与冲突表。服务指令、私有元数据或只读提示不进入系统指令，也不得作为权限凭证。

#### Scenario: Distinguish ambiguous tool names
- **WHEN** 两个服务各声明 search，另有带点、双下划线或很长原名的工具
- **THEN** 模型名唯一且在相反发现顺序下保持一致，调用使用冻结的原服务及完整原名

#### Scenario: Refuse an oversized or conflicting addition
- **WHEN** 所选工具加入后会超过任一 Provider 声明限制或占用已有模型名
- **THEN** 整次新增共享被拒绝，原先已共享集合和顺序保持

#### Scenario: Replace one selection without counting it twice
- **WHEN** 已共享 64 项，其中同一服务有两项。用户改选其中一项与本服务另一项，字节额度充足
- **THEN** 按替换后的 64 项核验并一次生效，移出项不再可调用，不按 66 项拒绝或重选其他服务

### Requirement: Only enforceable definitions are offered to the model

输入 MUST 为有界的 JSON Schema 2020-12 对象根。仅接纳 object、array、string、integer、boolean，允许 properties、required、禁止额外键、单一 items、字符串枚举与长度、整数上下界、数组长度、title 与 description。缺省额外键规则的输入显式收紧为禁止并在详情中标明。属性和 required 稳定排序。深度最多 8，共 128 个属性，每个枚举至多 64 个不同的字符串。整数范围限定在 ±(2⁵³−1)。未知约束、引用、组合、开放输入、未声明的必需项、非法范围、强制任务和需额外能力的工具不得对模型开放。

提供输出约束时 SHALL 独立验证对象根及同一可检查子集，保留缺省允许额外输出字段的含义。无法执行任一约束时隔离该项并显示原因，不得剥除约束后共享。两家模型披露一致的可用能力与实际参数边界。

根方言 SHALL 缺省或显式为 `https://json-schema.org/draft/2020-12/schema`，只检查本地标识，不取远端内容。输入对象省略 `properties` 或 `required` 时按空属性表或空必需列表规范化，配合闭合约束，禁止把可省略参数改成必填、空值或默认值。字符串长度按 Unicode 码点，字节上限独立检查。可选任务只允许同步调用，禁止提交或接管任务。

#### Scenario: Review a mixed set
- **WHEN** 一个工具有合法的可选字段且省略额外键设置，另一个依赖远端引用
- **THEN** 前者展示实际收紧的输入限制且保留省略语义，后者不可共享，不访问引用地址

#### Scenario: Normalize a no-argument tool
- **WHEN** 一项只声明对象类型，另一项限定字符串长度为一个码点
- **THEN** 前者只允许空对象，后者按码点接受单个多字节字符。两家均执行原始和规范字节上限，绝不截断参数

### Requirement: Only complete validated arguments can enter a call

原参数与规范值 SHALL 各不超过 64 KiB 和 4096 个值。原文必须是完整合法的单个 JSON 对象，按原采样冻结的工具、协议和约束校验。非法文本、重复键、错类型、缺必需、额外成员、越界或敏感输入在持久化与审批前整批失败。先判协议、身份、声明和大小，再判结构与值域。只报告稳定英文错误和安全纠正指引，禁止回显原值或伪造服务身份。未声明入口、错误 wire 或参数无效均不授予文件纠错资格。

#### Scenario: Reject malformed calls before any effect
- **WHEN** 合法读取与一个重复键或超限的 MCP 调用同批返回
- **THEN** 不提交该 sample 的可执行输入，不进入准备、批准或 RPC，也不先执行读取

#### Scenario: Keep an omitted argument absent
- **WHEN** 合法请求省略可选属性并通过批准
- **THEN** 实际参数与审阅时一致，不注入默认值、空值、路径或额外键

### Requirement: Tool results distinguish confirmed failure from unknown execution

结果 SHALL 按以下顺序唯一裁决，不能从一条失败分支降级到另一种可交付表示。服务已响应时不得据此宣称外部操作没有发生或自动重试。

1. 可能已发送却无可信关联终态时只报 `outcome_uncertain`。传输帧过长、错误 ID、矛盾的 result/error 或工具 result 缺少 `content` 数组、`isError` 非布尔、`structuredContent` 存在却不是对象均不能确认工具结局。
2. 合法关联的 JSON-RPC error 具有整数 code 与字符串 message，无 result，不要求 content，结算为 `mcp_rpc_error`。形态合法且 `isError:true` 的工具失败为 `mcp_tool_error`，不套用成功输出约束和内容选择，不展示原始错误。
3. 对成功结果（`isError` 缺省或 false）检查全部表示，命中敏感规则即 `mcp_result_withheld`。图像、音视频、资源或混合不支持项为 `mcp_content_unsupported`，不取链接、不解释二进制、不保留部分成功。
4. 有 `outputSchema` 时须存在匹配的结构化对象。成功但约束不符、无法无损规范化或规范正文超过 1 MiB 时为 `mcp_result_withheld`，不回退到文本。
5. 其余成功优先选 `structuredContent` 的规范 JSON 对象，保留原数值精度与数组顺序。无结构化对象时按原序以 LF 连接文本。空文本结果给出固定说明。只交付一种表示，结果摘要、模型输出、保存与回放保持一致。

服务或工具名、声明、参数、正文与反馈在披露、展示、原生提交、保存前 MUST 检查已知凭据、认证头、Cookie、私钥和敏感字段。拒绝的内容、原始错误及命令行不得进入模型、日志、Session、快照或 artifact。不得用错误正文作重试指令。

#### Scenario: Avoid duplicate structured and text results
- **WHEN** 同一成功响应同时提供合法结构化结果和冗余文本
- **THEN** 仅规范结构化表示进入模型结果和适用的保存路径，用户可看到所用表示

#### Scenario: Decide tool failure before validating success data
- **WHEN** 声明了输出约束的调用返回合法 content、isError 为 true 且没有结构化内容，另一次仅有结构化字段而缺少 content
- **THEN** 前者为明确的 mcp_tool_error，后者无法确认终态，均不得重发或泄漏错误内容

#### Scenario: Check even the representation that will not be selected
- **WHEN** 合法结构化结果同时附带含凭据的文本，另一次附带非敏感资源链接
- **THEN** 前者整体扣留，后者返回内容不支持，两者无正文、制品或资源读取

#### Scenario: Withhold a sensitive result without a second call
- **WHEN** 已匹配的成功响应含凭据，或缺失强制输出结构
- **THEN** 只报告已响应但无法交付的安全错误，无敏感保存或重试

#### Scenario: Distinguish unsupported content from a transport failure
- **WHEN** 一次完整响应同时含文字与资源，另一次在收到半帧时进程退出
- **THEN** 前次报告内容不支持且不取资源，后次保留不确定性
