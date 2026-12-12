# runtime/session-status Specification

## Purpose

让交互宿主在空闲或任务运行中一次读取可信的线程状态和累计用量。明确当前线程的归属、压缩的独立计量、缺失证据和恢复边界，使观察操作不改变会话行为。

## Requirements

### Requirement: A status query returns one coherent local snapshot

当前交互宿主 SHALL 能在空闲、普通回合、工具等待及手动或自动压缩期间，通过一个带合法请求身份的内部 `query_status` 获取当前线程的已发布快照。该命令只接受请求身份，以专用构造器和准入校验限制输入。不得增设 JSON 命令入口。其他宿主、直接向通用循环提交及已关闭的宿主 MUST NOT 获得快照。查询沿用接收顺序、取消、去重和关闭边界，持有会话交接许可时仍可纯读，不消费许可或待审阅方案。

成功时 SHALL 依次交付一次 `status=accepted, disposition=queried` 接纳结果及一个同请求的 `status_snapshot`，拒绝或调用失败不发布快照。事件仅有会话和线程作用域，必须强类型构造、严格解码并校验。原始载荷和稳定编码的整个事件各自不得超过 32 KiB。请求身份由关联控制项携带。

状态 SHALL 给出当前线程身份、存在时的直接父线程、Provider、受限模型标识、普通请求工作模式、活动阶段、已捕获与后续选定的 effort、已提交普通上下文估算及窗口约束，以及本线程用量。活动与 effort 以 `runtime/effort-control` 为准。活动时窗口对应已捕获设置，空闲时对应当前选择。窗口与用量 MUST 取自同一已发布视图，缓存单独更新和流式展示不能制造跨次组合。窗口观测失败时仅该部分不可用，不得沿用旧估算或丢弃已发布用量。未配置窗口与估算未知分别表达。排队输入、生成中的输出和暂存摘要不属于已提交事实。

#### Scenario: Inspect pending settings during automatic compaction
- **WHEN** high 回合进入自动压缩，后续 effort 已选为 low，新的输入仍在排队
- **THEN** 一次查询显示当前回合正在压缩、捕获 high 及后续 low，普通请求窗口仍对应已捕获设置，压缩与队列的控制流程不变

#### Scenario: Read without consuming a handoff or review
- **WHEN** 当前交互宿主持有交接许可或有有效的 Plan 审阅邀请并发起查询
- **THEN** 仍能取到原线程的一份快照，许可和邀请保持原有效性。其他实例、直接通用提交或关闭后发起的查询均无快照

#### Scenario: Check the session lifetime at admission
- **WHEN** 查询已经送交控制循环，在接纳检查时宿主停止信号或循环的父上下文已关闭
- **THEN** 即使循环先选中了命令，仍按会话关闭处理，既不接纳查询也不发布快照

#### Scenario: Keep the previous pair until publication
- **WHEN** 工具采样已经保存，已有单独的缓存通知，控制循环尚未接收本次窗口与统计的共同发布
- **THEN** 查询仍返回上一份完整视图，接收后才同时看到新窗口和新增采样。文本增量不推进视图

#### Scenario: Isolate unavailable window metrics
- **WHEN** 切换设置后窗口观测失败，已有合法的普通采样
- **THEN** 快照给出有效模型、设置和已保存用量，窗口标为不可用，不复用旧估算，也不触发重试

#### Scenario: Refuse an ambiguous query or reply
- **WHEN** 查询带有正文、使用仍被占用的请求身份，或事件带无关目标、重复键、未知字段、null、缺失必需字段、矛盾的计量状态或超限编码
- **THEN** 无效命令被拒绝且不会发布快照，无效事件不能作为有效结果使用

### Requirement: Ordinary usage follows each committed sample exactly once

普通采样 SHALL 按当前线程的每条 `sample_usage` 计一次，包含工具调用、最终回答和 Stop 检查前提交的采样。在线成功 Sync 并完成原生 finalize 后方可发布。后续失败、阻止、取消或压缩 MUST 保留已提交的用量。不得根据流式增量、工具结果、回合成功汇总或历史显示再次增加，不能以失败回合中未提交的请求估算额外 token。

#### Scenario: Count a multi-sample turn and a later failure
- **WHEN** 一轮工具调用和最终回答分别保存 output 10 和 20，下一轮已保存 output 7 后发生断流
- **THEN** 普通采样数为 3，output 为 37，最后一次未提交请求不计入，普通失败终态保持原样

#### Scenario: Follow a Stop continuation
- **WHEN** 首份回答进入 Stop 检查，检查要求续轮，随后另一份回答成功保存并完成
- **THEN** 两份回答共计两次采样，检查本身、反馈交付和回合完成不增加计数

#### Scenario: Keep provisional usage invisible
- **WHEN** Provider 已返回用量但响应中断，或者完整结果的保存未确认或 Sync 失败
- **THEN** 查询不提前展示该次计量，写入无法确认时沿用原有停止接纳及恢复校验规则

### Requirement: Compaction accounting distinguishes results from missing evidence

压缩 SHALL 对手动和自动处理使用同一口径，独立展示成功安装的压缩、有可信观测的失败压缩两组次数及用量，以及无计量证据的失败次数。成功组依据 `compaction_completed` 的 Sync 和安装，失败组仅依据已保存的 `compaction_failed` 及其 `observed` 或 `unavailable` 状态。每个压缩身份最多计入一组一次。无证据次数 MUST NOT 当作零用量、已发出请求数或计费次数。压缩相关 Hook 和活动通知不得重复计入。

#### Scenario: Distinguish a rejected summary from an interrupted operation
- **WHEN** 手动压缩成功后，自动压缩因未缩减窗口失败且已有可信用量，另一次压缩在得到响应前终止并保存失败
- **THEN** 三类次数各为 1，成功与有观测失败的 token 分别显示，第三次只有不可用计数，普通采样数及用量保持原值

#### Scenario: Avoid double counting an installed checkpoint
- **WHEN** 完成记录已保存并安装，在 PostCompact 审查期间以及成功终态之后分别查询
- **THEN** 两次观测均只有同一份新增压缩用量，后置检查失败不移动或重复累计这个成功结果

#### Scenario: Keep the new window independent of reported zeros
- **WHEN** 已有普通采样，成功压缩明确报告五项均为 0，安装后的普通窗口仍有非零估算，随后恢复并完成一次新采样
- **THEN** 压缩后和恢复时均显示新窗口估算、原普通用量和一次成功压缩，压缩各项为已知零且无缓存比例。续写仅增加一个普通采样

#### Scenario: Exclude an unsuccessful attempt without a durable record
- **WHEN** 压缩在预检阶段被拒绝、开始记录落盘前取消，或失败通知虽有 observed 用量但未确认持久化
- **THEN** 三个压缩组的次数和数值都不变

### Requirement: Thread aggregation keeps uncertainty and bounded cost

每个非空计量组 SHALL 复用 `provider/usage-accounting` 的五项归一化指标与聚合代数。逐项 unknown 优先于任何已知值和溢出，已知零必须保留，仅有不适用项时维持不适用。没有观测与有观测但字段缺失 MUST 可区分。无 unknown 可遮蔽的整数溢出 SHALL 显式标识受影响组无法给出合计，不回绕、截断、伪造零或令合法会话无法继续。其他组及次数保持可读。

比例 SHALL 仅在组内累计的 cache_read 已知、适用输入项均已知且分母可安全相加并大于零时计算，使用累计 cache_read 除以累计 input_uncached、cache_read 和适用 cache_write 之和。不得平均逐次百分比。reasoning_output 属于 output 的细分，不能再次相加。累计值不能推断当前窗口、价格、配额或服务端总账。运行时保留的统计空间和查询成本 MUST 与历史长度无关。

两家 Provider 的缺失数字 SHALL 沿用归一化结果 unknown，不得转成零或 not_applicable。五项全未知但已核验的用量仍为一次观测。OpenAI 的 input 含 cached 分量，归一化后不得再次扣除缓存。Anthropic 写入计入适用输入分母。

#### Scenario: Distinguish missing cache writes from explicit zero
- **WHEN** 两份独立的 OpenAI 观测都报告 input 5,000、cached 3,800、output 500、reasoning 120，一份缺少写入，另一份明确写入 0
- **THEN** 各自的未缓存输入均为 1,200、输出均为 500。前者写入未知且比例不可用，后者写入为 0 且比例为 76.0%。同组合并两次后写入仍未知，比例不可用

#### Scenario: Include Anthropic cache writes
- **WHEN** Anthropic 的普通采样报告未缓存输入 20、缓存读取 60、缓存写入 20
- **THEN** 三项分别保留，缓存读取比例为 60.0%

#### Scenario: Distinguish unknown metrics from an unobserved failure
- **WHEN** 两次失败压缩分别保存已核验但五项全未知的 observed 用量与 unavailable
- **THEN** 有观测组为 1 次，五项均未知，无观测计数也为 1，任何一项均不推断为零

#### Scenario: Retain metric distinctions
- **WHEN** 两个普通采样均报告零缓存读取、写入均不适用，未缓存输入已知且总和为正，其中一次缺少推理明细
- **THEN** 读取为 0、比例为 0%、写入不适用、推理未知，总输出独立求和，未发生压缩的组显示无观测

#### Scenario: Compute a weighted cache ratio
- **WHEN** 可计输入分别为 100 和 900，缓存读取分别为 80 和 90
- **THEN** 组比例为 17%，适用输入缺失、分母为零或相加溢出时不显示确定百分比

#### Scenario: Keep a valid session on overflow
- **WHEN** 跨轮已知值合计超出 uint64，之后该指标出现 unknown
- **THEN** 溢出期间该组无虚假合计，之后按完整集合的 unknown 优先规则重新给出可得指标，在线与恢复结果一致，原始事实不变

### Requirement: Resume and branch preserve ownership without side effects

恢复 SHALL 仅在既有日志关联、所属 Provider 原生证据及压缩计量校验通过后使用已验证事实初始化统计。根线程覆盖全部本地事实，分支只累计最后一次有效 `thread_forked` 后本线程的事实。所有祖先仍须通过完整校验。切换、重启和重建不得重复累计，压缩前用量不因窗口替换丢失。中断压缩的恢复补偿只有在失败记录 Sync 成功后才计一次无观测。

若普通采样或压缩完成记录已 Sync，但本进程无法 finalize，MUST 沿用现有不可继续状态，不提前发布成功视图，不把本地失败通知计为已保存的失败。再次恢复按实际通过校验的持久化记录归类。

查询 SHALL 只读内存，禁止读取日志、工作区和配置、重新规划窗口、生成输入、推进修订、调用 Provider、工具或 Hook。除已有受控会话标识和设置外，快照不得携带提示词、原生正文、原始计量、密钥、地址、请求头或文件路径。模型标识仅可为受限名称或不可逆摘要。相同条件下检查前后及恢复续写的原生顺序、请求 canonical bytes 和相关 fingerprint MUST 等价。已有进程级 `/cache`、普通回合用量、持久化格式、外部 headless 输出和命令集保持不变。

#### Scenario: Recover a durable completion despite local installation failure
- **WHEN** `compaction_completed` 成功 Sync 后安装失败，本进程仅发出未持久化的失败通知，下次恢复通过完整校验
- **THEN** 恢复后该操作仅计一次成功压缩，失败组均无新增。已 Sync 但未完成 finalize 的普通采样同样由成功恢复的 `sample_usage` 计一次

#### Scenario: Restrict the displayed model before transport
- **WHEN** 模型为普通 `org/model:tag`，或含 URL、查询串、路径跳转、终端控制字符、双向控制字符或超过 512 字节
- **THEN** 常用名称可读，其余输入只产生固定长度摘要。解码拒绝直接夹带上述受限原文的快照，实际请求模型不变

#### Scenario: Switch between a root and nested branches
- **WHEN** A 已有采样和压缩，B 从 A 派生并新增一次采样，C 通过历史切点从 B 派生，然后分别恢复
- **THEN** C 初始用量为空且标明父为 B，B 只含它新增的采样，A 保留原值。继承历史仍用于上下文，查询不打开祖先日志

#### Scenario: Recover an interrupted compaction twice
- **WHEN** 第一次恢复成功补写中断压缩的失败记录，第二次再次打开同一线程
- **THEN** 两次都只计一次不可用，既无再次补写也无模型请求

#### Scenario: Resume without changing continuation
- **WHEN** 两家 Provider 各自从相同已提交历史以相同设置和输入续写，其中一路中途查询和恢复
- **THEN** 查询前后日志字节不变，续写请求满足等价要求，缓存诊断仍保留原进程作用域和恢复基线
