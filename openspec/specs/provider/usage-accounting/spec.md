# provider/usage-accounting Specification

## Purpose

定义跨 Provider 的 sample 级 token usage 事实、字段状态、归一化映射和聚合代数，使持久化、恢复和宿主输出不把缺失值伪装成零，也不混淆计费用量与上下文占用。

## Requirements

### Requirement: Normalized sample usage has explicit metric states

每个成功 Provider sample SHALL 产生一个 normalized usage，固定包含 `input_uncached`、`cache_read`、`cache_write`、`output` 和 `reasoning_output` 五个指标。每个指标 MUST 显式处于 `known`、`unknown` 或 `not_applicable` 之一：`known` MUST 携带非负整数值，另外两种状态 MUST NOT 携带数值。

`known: 0` SHALL 表示 Provider 明确报告或可无损推导出的零；`unknown` SHALL 表示该 wire 能表达该指标但本次没有足够信息；`not_applicable` SHALL 仅表示该 Provider wire 对该 sample 没有这个独立概念。构造、解码和聚合 MUST 拒绝负数、非法状态、状态与数值不匹配及整数溢出，不得通过默认零修复。

#### Scenario: Preserve a reported zero

- **WHEN** Provider 明确报告某个可表达指标为零
- **THEN** normalized metric 为 `known` 且值为 `0`

#### Scenario: Preserve a missing metric

- **WHEN** Provider wire 支持某指标但本次响应没有提供推导该指标所需的数据
- **THEN** normalized metric 为 `unknown` 且不携带数值

#### Scenario: Mark an inapplicable metric

- **WHEN** Provider wire 对本次 sample 不存在可独立报告的某指标概念
- **THEN** normalized metric 为 `not_applicable` 且不携带数值

#### Scenario: Reject an invalid metric

- **WHEN** normalized metric 包含负值、未知状态，或在非 `known` 状态下携带数值
- **THEN** sample usage 校验失败且不得作为成功事实发布或持久化

### Requirement: Provider mappings preserve wire semantics

Anthropic Messages SHALL 将 `input_tokens` 映射为 `input_uncached`、`cache_read_input_tokens` 映射为 `cache_read`、`cache_creation_input_tokens` 映射为 `cache_write`、`output_tokens` 映射为 `output`；`message_delta.usage.output_tokens_details.thinking_tokens` SHALL 在明确报告时映射为 reasoning_output 的 known 值（含零），缺失时为 unknown；不得继续固定为 not_applicable，也不得从 thinking 文本长度、display、模式或预算推断已消耗 token。output 是包含 thinking 的总量，不能把两项相加。

OpenAI Responses SHALL 将 `input_tokens` 解释为包含 cached input 的总输入，将 `input_tokens_details.cached_tokens` 映射为 `cache_read`，并仅在两者均为 `known` 时计算 `input_uncached = input_tokens - cached_tokens`。`cache_write_tokens` 和 `output_tokens_details.reasoning_tokens` SHALL 在 wire 明确提供时分别映射为 `cache_write` 与 `reasoning_output`；字段缺失时必须依据“可表达但缺失”与“wire 不适用”的规则保留状态。`output_tokens` SHALL 映射为 `output`。

归一化 MUST NOT 修改或替代 Provider-native raw usage，也不得从 normalized usage 反向构造后续 Provider 请求。

同一 wire 事件的计量事实 MUST 无歧义；重复的 usage/details 对象或 token 成员不得通过后值覆盖被接受，也不得先改变已归并计量再返回错误。合法的连续事件仍按各自 Provider 观测规则归并，不能把不同事件中的更新误判为同一对象的重复成员。

#### Scenario: Normalize an Anthropic sample

- **WHEN** Anthropic 完成响应明确报告 input、cache read、cache creation 和 output token
- **THEN** normalized usage 在对应四个公共指标中保存相同数值
- **THEN** 未报告 thinking_tokens 时 `reasoning_output` 为 `unknown`，不能补零或解释为不适用

#### Scenario: Normalize an OpenAI sample

- **WHEN** OpenAI 完成响应报告总 input 为 `120`、cached input 为 `40`、output 为 `30`、reasoning output 为 `10`
- **THEN** normalized usage 的 `input_uncached=80`、`cache_read=40`、`output=30`、`reasoning_output=10` 且均为 `known`

#### Scenario: Reject impossible OpenAI cache usage

- **WHEN** OpenAI 响应报告 cached input 大于总 input
- **THEN** Provider 将该 completed response 视为协议错误，不截断为零，也不产生成功 sample

#### Scenario: Keep raw and normalized usage separate

- **WHEN** 一个 sample 同时包含 Provider-specific raw usage 和 normalized usage
- **THEN** Provider-native codec 保留 raw 字段，共享消费者只读取 normalized usage
- **THEN** 后续请求仍只从 Provider-native history 编译

#### Scenario: Normalize reported Anthropic thinking
- **WHEN** 最终 message_delta 报告 output 40、thinking_tokens 30
- **THEN** output=40、reasoning_output=30 均为 known，不能累计成 output=70；缺失其他指标仍保留各自状态

#### Scenario: Preserve a reported Anthropic thinking zero
- **WHEN** 合法最终 usage 显式报告 thinking_tokens 为零
- **THEN** reasoning_output 为 known:0；与字段缺失的 unknown 保持区别，即使 display omitted 也不改变

#### Scenario: Reject an impossible Anthropic breakdown
- **WHEN** thinking_tokens 为负数、非整数、溢出、损坏的已知字段，或最终 output 已知且 thinking_tokens 大于 output
- **THEN** Provider sample 以安全协议错误失败，不提交成功 native/usage，不夹取为 output

#### Scenario: Keep a known thinking count with an unknown total
- **WHEN** 合法最终 usage 提供 thinking_tokens 但没有总 output
- **THEN** reasoning_output 保持 known，output 保持 unknown，不制造总量或通过相减推导可见输出

#### Scenario: Reject duplicate usage before normalization
- **WHEN** 两家 wire 在同一事件重复 output_tokens_details、token 成员或总量，试图用合法后值覆盖 null、非法关系或此前计量
- **THEN** 在归并前拒绝整个事件，不能产生成功 sample、更新可信计量或默认选择其中一个值

### Requirement: Usage aggregation is deterministic and state-aware

turn usage SHALL 按 sample 顺序逐指标聚合。对于同一指标，任一 sample 为 `unknown` 时结果 MUST 为 `unknown`；否则所有 `known` 值 SHALL 以溢出检查相加，`not_applicable` 不贡献数值；全部 sample 均为 `not_applicable` 时结果 SHALL 为 `not_applicable`。聚合空 sample 集 MUST 被拒绝，聚合不得改变输入对象。

单 sample 文本 turn 的 turn usage SHALL 与该 sample normalized usage 完全相同。Tool Loop 的多 sample turn MUST 聚合从首次 sample 到最终无工具 sample 的全部 durable `sample_usage`，不得用最后一次 sample 覆盖此前用量。若 turn 在一个或多个 sample durable 后失败，既有 sample usage MUST 保留为 Session 事实且不得被删除、改写或伪造成成功 `turn_completed`；当前失败事件仍不对宿主暴露部分 turn usage。

#### Scenario: Aggregate known samples
- **WHEN** 一个 turn 的两个 sample 对同一指标分别报告 `known: 10` 和 `known: 4`
- **THEN** turn 指标为 `known: 14`

#### Scenario: Propagate unknown through aggregation
- **WHEN** 一个 turn 的任一 sample 对某指标为 `unknown`
- **THEN** turn 的该指标为 `unknown`，即使其他 sample 给出已知值

#### Scenario: Aggregate known and inapplicable samples
- **WHEN** 某指标在一个 sample 中为 `known: 7`，在另一个 sample 中为 `not_applicable`
- **THEN** turn 的该指标为 `known: 7`

#### Scenario: Keep an entirely inapplicable aggregate
- **WHEN** 一个 turn 的所有 sample 对某指标均为 `not_applicable`
- **THEN** turn 的该指标为 `not_applicable`

#### Scenario: Aggregate a complete tool turn
- **WHEN** 一个 Read turn 依次 durable 两个含工具调用的 samples 和一个最终文本 sample
- **THEN** `turn_completed` usage 按顺序聚合全部三个 sample，而不是只使用最终 sample

#### Scenario: Preserve usage before a later failure
- **WHEN** 首个 sample usage 已 durable，但 Read 或后续 Provider sample失败
- **THEN** Session 保留该 sample usage且 turn 以失败终态收口，不发布伪造的成功聚合 usage

### Requirement: Usage accounting excludes cost and context occupancy

Normalized usage SHALL 只描述 Provider 对已完成 sample 报告的 token 用量，不得包含价格、币种、成本、限额、context window 容量、压缩阈值或估算 token。Usage 数据 MUST NOT 直接驱动 compaction；需要上下文占用时必须由独立的 ContextPlanner/token estimator 能力定义。

#### Scenario: Report usage without pricing

- **WHEN** sample usage 成功归一化并发布给宿主
- **THEN** usage 不包含单价、总成本或 Provider 订阅信息

#### Scenario: Avoid treating billed usage as live context

- **WHEN** Session 恢复了历史 sample usage
- **THEN** 系统不使用这些累计值直接判定当前请求是否需要 compaction

### Requirement: Compaction usage is a separate durable operation metric

手动和自动切换窗口的压缩 usage SHALL 复用五项三态归一化口径，绑定 CompactionID 而非普通 turn/sample；成功完成时与 checkpoint 原子持久化，Provider raw usage 保留在其自有 provenance 中。获得完整合法响应但候选验证失败时，failed record SHALL 保存 observed normalized usage 和有界 Provider 计量 provenance；未获得可信终态时 SHALL 标记 unavailable，不伪造零或完整账单。usage MUST NOT 进入替换请求、fingerprint 或作为压缩后窗口估算。普通 turn 聚合语义保持不变。

#### Scenario: Account for a rejected candidate
- **WHEN** 模型返回合法完整摘要，但候选因无缩减被拒绝
- **THEN** 失败终态保留本次实际可观察 usage，不混入上一/下一 turn，旧窗口不变

#### Scenario: Preserve uncertainty on interruption
- **WHEN** 摘要 stream 在可信终态前中断
- **THEN** 操作计量为 unavailable，不估计缺失 usage，不发布虚假的普通 sample usage

#### Scenario: Restore usage independently of request content
- **WHEN** 从同一 checkpoint 恢复并读取计量
- **THEN** normalized/raw usage 状态等价且读取不改变下一请求 bytes

### Requirement: Anthropic thinking usage uses one strict current native shape

Anthropic sample 的 raw usage 当前结构 SHALL 增加必需 thinking_tokens 状态字段；known=false 时不得带 value，known=true 时必须带非负整数 value（含零）。wire 缺失只编码 unknown 状态，不省略当前结构字段；缺字段、null、非法状态/数值、重复/未知字段及超限 MUST 按当前 codec 严格拒绝。该字段同样用于 checkpoint generation 与 failed compaction provenance；设置值、display 和用户预算不得存入 raw usage 冒充计量。

计量 SHALL 与对应 native sample 一起 prepare/Sync/finalize；恢复 MUST 交叉核对 raw 与已保存的五项 normalized usage，普通 turn 聚合和独立摘要计量均沿既有规则。实现时直接替换受影响固定 current fixtures，旧四字段开发 shape 失败关闭，不加版本、历史 reader、迁移或 resume 重写。外部五指标字段/版本保持，但 Anthropic reasoning_output 的状态/值按更新契约改变；读取计量不得改变请求、内容顺序或 fingerprint。

#### Scenario: Restore known and unknown thinking facts
- **WHEN** 从固定当前 bytes 恢复已报告零、正值，或 wire 未报告而持久化为 known=false 的样本及摘要 provenance
- **THEN** raw 状态、normalized 指标和归属逐项相等，不重读网络/配置，不推断正文或重跑工具

#### Scenario: Reject the old development usage shape
- **WHEN** native sample 或摘要 provenance 仍使用没有 thinking_tokens 的旧四字段 usage shape
- **THEN** 在 repair/追加之前按当前严格验证失败，原 journal bytes 不变，不补字段重写或使用兼容 reader

#### Scenario: Reject inconsistent saved reasoning usage
- **WHEN** raw thinking_tokens 为 known:30，而关联的 normalized reasoning_output 为 0、unknown 或 not_applicable
- **THEN** 恢复事务性失败，不用其中一份覆盖另一份，不返回部分可继续会话

#### Scenario: Aggregate thinking across samples and summaries
- **WHEN** 普通 turn 包含 known thinking 与缺失 thinking 的多个 durable samples，并另有成功或候选拒绝的摘要
- **THEN** 普通 turn reasoning_output 聚合为 unknown，摘要独立归属 CompactionID，双方不重复计量，不把失败 turn 伪装成功

### Requirement: Ordinary sample usage agrees with stored native evidence

Anthropic Messages 与 OpenAI Responses 的在线恢复、继续会话和离线预览 SHALL 对每个已持久化普通 sample 核对其真实 turn 内的相邻 `sample_usage`。适配器 MUST 按当前原生 codec 解码 raw usage，并用自身既有归一规则确定五个指标的状态和值。已知零、unknown 和 not_applicable 必须分别比较。缺失、错配或不相等 MUST 拒绝会话，不用任一证据覆盖另一份。

对账 SHALL 在已完成 journal 结构、关联和身份校验之后，并在 repair、writer 接管、补偿或模型请求之前完成。预览沿用无凭据、无 Provider 请求的只读路径。独立摘要 usage 与普通 sample 分开。计量证据不得参与请求编译或缓存 fingerprint。

#### Scenario: Reject contradictory OpenAI sample accounting before repair
- **WHEN** OpenAI 日志的两份普通 sample 计量各自合法且 checksum 有效，但状态或数值不一致，文件末尾还存在半行
- **THEN** 离线预览和在线恢复均拒绝该日志，在线报告 session_corruption，journal bytes 保持原样且没有 writer、补偿或 Provider 请求

#### Scenario: Keep valid metric states and continuation stable
- **WHEN** 两家 Provider 的合法普通 sample 包含已知零和缺失的指标
- **THEN** 已知零和原生缺失分别通过 `known:0` 与 `unknown` 对账，把缺失标记为 `not_applicable` 时拒绝
- **THEN** 合法恢复与不中断路径的下一请求 canonical bytes、原生顺序和缓存 fingerprint 一致

### Requirement: 分支摘要的用量独立归属源线程

源服务为分支生成摘要时，系统 SHALL 将这次调用的计量与 `fork_summary_started` 的 CompactionID 关联。唯一 `fork_summary_finished` 保存真实终态及其计量。生成成功 `generated` 必须为 `observed` 并带有正文原始 UTF-8 字节的 SHA-256。必须在原生流归并确认完整可信的响应后，先独立提取并验证计量证据，再处理迟到的取消、可见正文及后续候选校验。失败或取消若已取得可信计量则同样保留 `observed`，否则为 `unavailable`。恢复时补记的 `interrupted` 只能为 `unavailable`。没有可信计量时不得带数值或原生证据，不能据此断言没有计费。生成终态不保存正文、推理或完整响应。

`observed` SHALL 同时保存源 Provider 的五项三态归一化用量及其仅含原始计量的有界证据。沿用现有摘要原生计量的 64 KiB 上限、严格解码与字段映射。在线恢复及离线预览须逐项核对状态、数值及来源，错配时在修复、写入或请求前拒绝整份日志。该计量独立于普通回合及手动、自动压缩的成功与失败统计。已确认的结果即使后来放弃审阅或发布失败也只归属源端一次。目标安装初始摘要、本地复用已有摘要或重新读取事实均不产生新的模型用量。计量不参与正文、体量、请求或缓存指纹。 仅允许 `provider`、`wire`、`payload`，不接受异步交付或其他普通提交字段。完整可信终态缺少可选指标时按原协议保留未知或不适用，不填零。没有完整可信终态的请求失败、超时、矛盾的完成帧及前置拒绝一律不可用。接收终态后才到达的网络期限不能把已确认的计量改成不可用，也不允许 timeout 与 observed 并存。可持久组合以 `session/jsonl-store` 为准。

#### Scenario: 有可信计量但正文不可用

- **WHEN** 归并取得完整合法终态和计量，随后发现正文全为空白、过长或在提交前发生用户取消
- **THEN** 以失败或取消终态记录一次已验证计量，不保留正文或正文哈希，不安装 checkpoint 或创建目标

#### Scenario: 生成后放弃交接
- **WHEN** 源服务已生成摘要，部分用量指标未知，成功终态已确认，用户在审阅时取消
- **THEN** 源线程保留一次独立的已观察计量，未知指标仍未知，恢复后归属不变。普通回合和切窗压缩统计均不增加，没有目标计量

#### Scenario: 区分取消和进程中断
- **WHEN** 一次操作在取得可信用量后取消，另一次仅保存开始记录便退出
- **THEN** 前者保留已观察计量，后者只补一次用量不可用的中断结论。两次均不制造 checkpoint 或普通样本

#### Scenario: 拒绝不一致的生成计量
- **WHEN** 结束记录外层校验通过，但归一化结果把原生的明确零变为未知，或将另一协议的证据关联到本次生成
- **THEN** 在线和离线均拒绝，不按其中一侧修正另一侧，不修复日志或重发摘要
