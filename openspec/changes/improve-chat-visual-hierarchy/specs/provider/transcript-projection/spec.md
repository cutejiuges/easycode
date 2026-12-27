## MODIFIED Requirements

### Requirement: Transcript projection excludes private data and has no effects

投影 SHALL 是独立、纯内存快照。只有明确允许的 thinking/summary 文字可进入独立推理值。signature、redacted data、encrypted content、raw reasoning/content、原始 phase、Provider ID、原始 JSON 和未知扩展 MUST NOT 暴露。unavailable 禁止正文。SemanticHistoryView 完全排除推理，文本估算/Hook 等消费者不获得新内容。投影不得改写 native、Session、请求或工具授权，返回集合的修改不得影响其他视图或会话。

助手展示分类 SHALL 仅允许与 Provider 无关的中性、过程说明和答复三种值。仅已提交助手正文可以携带非中性分类。该分类只进入只读 transcript 及其内部查询结果，MUST NOT 进入语义视图、摘要、Hook、原生历史、持久化记录、外部事件、日志、请求或 fingerprint。会话选择预览仍不携带分类或原始阶段。

#### Scenario: Preserve native continuation
- **WHEN** 相同历史被反复投影、阅读或修改返回副本
- **THEN** 后续请求 canonical bytes、native 顺序和 fingerprint 不变，展示仅含白名单值

#### Scenario: Keep semantic consumers private
- **WHEN** 同一历史分别生成 transcript 与文本语义视图
- **THEN** 只有 transcript 含允许推理，语义历史和摘要请求不被展示派生值扩充

#### Scenario: Expose only the permitted display category
- **WHEN** 原生助手项含可识别阶段、Provider 标识、推理相关私有字段或其他扩展
- **THEN** 展示端只得到该类型允许的可见内容和封闭分类，不能获得原始阶段、私有数据或任意扩展值
- **THEN** 语义消费者、外部事件、会话字节与模型续写均不携带展示分类

## ADDED Requirements

### Requirement: Assistant presentation follows explicit committed message evidence

Responses 的合法助手消息 SHALL 仅在原生 `commentary` 时投影为过程说明，`final_answer` 时投影为答复。缺失阶段、其他已被原生契约接受的阶段，以及 Anthropic 可见助手文本 SHALL 为中性。不得扩大原生接受范围，不能按文案、顺序、工具相邻关系、是否末条或停止状态补造阶段。分类不表示轮成功、推理来源或最终检查结论。

列表和详情 SHALL 对相同来源返回同一分类，保留原文空白、范围、顺序、cursor 和既有 sample 定位。投影及查询边界 MUST 拒绝未知展示值、非法空值或为非助手项设置非中性分类。流式增量不引入新阶段字段，提交后按已验证的来源交接。恢复和不中断路径的已提交分类及位置必须相同。

#### Scenario: Distinguish identical text by its actual item
- **WHEN** 已提交的过程说明、调用和答复按原生位置交错，过程说明与答复正文完全相同
- **THEN** 两段正文分别得到过程和答复分类，工具仍在原位置，主线和详情不合并或按文本搜索配对

#### Scenario: Keep unclassified text neutral
- **WHEN** Responses 的可见消息没有已知阶段，或 Anthropic 文本与工具或 thinking 交错
- **THEN** 对应可见正文保持中性，真实推理保留独立项，末条也不推断为答复
- **THEN** 原生契约拒绝的输入仍被拒绝，不能以中性降级绕过验证

#### Scenario: Reject invalid internal display values
- **WHEN** 查询对象携带未知展示枚举、显式 null、原生阶段字段或给用户、工具和推理项设置非中性分类
- **THEN** 边界拒绝该对象，不能把非法分类渲染为可信助手内容

#### Scenario: Preserve live and restored equivalence
- **WHEN** 同一成功采样以不同分块流入，提交后分别在实时主线、详情、翻页和恢复后读取
- **THEN** 已提交项目分类、字节位置及顺序一致，未获保存证明的文本不被冒充为已提交答复
- **THEN** 原生 item 顺序、canonical request bytes 及 fingerprint 与相同历史未经过展示的结果相同
