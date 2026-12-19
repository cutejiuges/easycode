## ADDED Requirements

### Requirement: Ordinary native reads scale with the active window

两家 Provider 在存在已验证 checkpoint 时，普通采样、输入及续轮候选准备、工具输出预检与准备、窗口投影和规划 SHALL 各自在一次读取中取得一致的已提交范围、摘要和修订。不同操作独立取值。固定有效窗口与候选时，每次操作 MUST NOT 复制或逐条重验已归档原生条目，也不得逐次复制整个前缀身份集合。候选的预览和检查只能基于其捕获的事实及本次候选。

#### Scenario: Grow only the archived prefix
- **WHEN** 分别在相同摘要内容、有效原生后缀、候选和配置下扩大已归档前缀
- **THEN** 各日常路径复制和逐条重验的归档条目数均为零，处理的活动条目数不随前缀增长
- **THEN** 各组仍使用各自真实的来源与修订，不能为了得到相同指标而固定修订或省略必要的配对检查

#### Scenario: Read across a concurrent publication
- **WHEN** 只读投影已经捕获窗口，另一合法操作随后发布新批次或 checkpoint
- **THEN** 读取只观察到一个完整版本，原生摘要在请求中仅出现一次，语义视图将摘要与正文分离，体量和上下文修订与该版本一致
- **THEN** 改动返回的可写值不能改变已提交内容。新读取观察新版本，不能看到旧摘要搭配新条目或新修订

#### Scenario: Distinguish the covered prefix from the current revision
- **WHEN** 在已有 C 个 checkpoint、N 条普通原生提交时安装下一次 checkpoint，随后又发布 A 条普通原生提交
- **THEN** 来源修订仍为 N 和 N+C，安装后上下文修订为 N+C+1，追加后为 N+C+1+A，checkpoint 自身不占原生序号
- **THEN** 当前请求按已安装的原生摘要与 A 条后缀构造。后缀为空时不重复截断或用归档正文填充

#### Scenario: Preserve the uncompressed and historical views
- **WHEN** 尚无 checkpoint，或者显式查询完整历史、历史样本或指定原生序号后的转录
- **THEN** 按原有范围返回真实条目，既不把摘要伪造成历史条目，也不截掉请求范围内已归档的内容

### Requirement: Continuation validation spans the checkpoint boundary

Provider SHALL 在最新有效窗口上维持完整原生序列的接受和拒绝结果，包括真实会话前驱、输入位置、回合及交付唯一性、样本序号、Stop 次数、异步续轮额度、相邻初始输入义务和待配对的工具调用。原生摘要和 `session_start_context` MUST NOT 代替真实会话前驱。

#### Scenario: Resume after tool outputs with no new conversation entry
- **WHEN** 工具输出已提交后发生自动压缩，有效后缀为空或只有匹配当前 checkpoint 的 `session_start_context`
- **THEN** 下一次合法采样沿用原回合，合法后续输入按原样本位置验证，补充本身不构成再次压缩的来源

#### Scenario: A completed sample still needs a valid continuation
- **WHEN** 压缩前最后真实条目为已无待配对工具的 `sample`，之后只有摘要或匹配的压缩补充
- **THEN** 不得直接再次采样，符合条件的 Stop 反馈或异步续轮仍能引用原回合的准确样本，既有次数上限不重置

#### Scenario: Reject reused identities and stale continuations
- **WHEN** 新候选复用已归档的输入 ID、初始回合 ID 或异步回执 RunID，或使用过期样本位置、超限 Stop 或第二次异步续轮
- **THEN** 即使后缀单独看合法也必须拒绝，不发布候选、不发送该请求且不消耗下一次合法提交的资格

#### Scenario: Keep adjacent candidates isolated
- **WHEN** 激活上下文带初始输入，或压缩补充预览后续真实输入、Stop 反馈及可选 steering，或同批加入异步上下文
- **THEN** 完整候选按实际原生顺序验证，缺少必需的相邻初始输入或补充来源不匹配时失败
- **THEN** 只发布成功提交的部分，单独预览的后续条目不会提前进入历史、占用身份或重复计入修订

#### Scenario: Rebuild a discarded candidate across automatic compaction
- **WHEN** 已准备的真实输入或 Stop 续轮触发自动压缩
- **THEN** 必须先丢弃候选，摘要来源不得含待提交输入或反馈。安装后按原身份、字节和附件重新准备，并重新执行预算和编码预检
- **THEN** 预览不得消耗身份，失败不得触发第二次领取、重复摘要或丢失已确定的反馈交付义务

#### Scenario: Keep pending calls on the live side
- **WHEN** 最后一个真实样本仍有待提交工具调用
- **THEN** 可以恢复该合法前缀，但禁止压缩越过待配对调用或提前采样。单项预检只绑定对应调用，不接纳提交、不替代随后整组的独立校验
- **THEN** 整组输出仍按该样本的调用顺序、身份、协议类型和结果证据配对，缺失、重复、错序或错配均不得发布

### Requirement: Checkpoint validation state follows durable native facts

跨 checkpoint 的校验依据 SHALL 仅由同一会话已验证的原生事实派生，随对应 checkpoint 在确认持久化后一次生效。恢复 MUST 独立验证从起点开始的全部记录与来源，不依赖持久化的派生捷径，失败不得交付部分可用的会话。

#### Scenario: Resolve a checkpoint exactly once
- **WHEN** 预检后来源变化，或提交前候选被丢弃、写入结果不确定
- **THEN** 不发布新分界或校验依据，写入不确定时禁止继续并保留清理责任。原生历史不变不保证原有连接仍有增量续写资格

#### Scenario: Preserve a confirmed installation through later failure
- **WHEN** 完成记录已接纳且确认成功，随后观察到取消或安装后的处理失败
- **THEN** 迟到取消不能撤回确认结果。成功安装只进行一次，后续失败不允许改写已有完成记录、退回上一分界或再次提交
- **THEN** 若确认后内存收口无法完成，禁止继续使用未收口的会话，下一次恢复按实际持久化事实验证

#### Scenario: Validate a source without advancing the checkpoint
- **WHEN** 回放包含合法的压缩来源证据，但对应尝试失败或尚未形成完成记录
- **THEN** 在原位置核对来源，沿用最近成功安装的分界与计数。后续普通提交的身份、位置和待配对关系仍按真实序列判断

#### Scenario: Restore more than one checkpoint
- **WHEN** 同一段含多次压缩、工具结果和后续输入的合法历史分别由持续运行与恢复产生
- **THEN** 在下一输入、模型与实际上下文相同的条件下，两条路径的完整逻辑请求规范字节、原生顺序与 opaque 字段、窗口体量和估算、已确认用量、缓存指纹及采样资格一致。传输是否能使用增量和重置原因按各自的真实连接及恢复状态判定
- **THEN** 后续合法或非法候选的判断与完整重验一致

#### Scenario: Detect corruption before the latest checkpoint
- **WHEN** 最新摘要和后缀可读，但更早的原生事实、工具或任务证据、补充来源或 checkpoint 链有误
- **THEN** 恢复与离线预览按原有校验优先级失败，不能从最新摘要跳过错误或对外交付局部结果
