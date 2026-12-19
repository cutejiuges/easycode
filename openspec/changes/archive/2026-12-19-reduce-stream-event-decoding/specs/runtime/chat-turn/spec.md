## ADDED Requirements

### Requirement: Assistant text reuse is bound to the current payload

标准强类型构造器从非空合法 UTF-8 正文产生的 `assistant_text_delta`，在种类和编码字节未变时，系统 SHALL 从构造开始到任一实际宿主取得正文为止，最多进行一次进程内文本载荷的完整严格 JSON 解码。复用 MUST 只对与合法强类型值完全对应的当前种类和编码有效。无此依据时按唯一当前契约严格解析，不能凭身份、共享地址、内容长度或曾通过验证来放行。

#### Scenario: Forward one unchanged delta
- **WHEN** 同一条合法文本增量经过 Provider 发布、Runtime 绑定身份、控制项传递和 TUI 或 headless 消费
- **THEN** 各层可独立验证并读取正文，结果与对相同字节执行独立严格解码一致。重复读取、合法的身份绑定与按值交接不增加该载荷的完整解码次数
- **THEN** Provider 外部协议解析及 headless 外部编码仍在各自边界独立完成

#### Scenario: Preserve the exact value of typed text
- **WHEN** 文本含多字节字符、引号、反斜线、换行、需要转义的字符或只有合法空白
- **THEN** 当前构造器的编码和各层取得的完整正文保持原样，不裁剪、不规范化、不改变转义层级。空正文仍按原契约拒绝
- **THEN** 不合法的 UTF-8 输入绝不能作为可复用强类型结果，外部 wire 解析和错误处理边界不变

#### Scenario: Replace or mutate payload bytes
- **WHEN** 调用方在取得过合法文本后原地修改字节、替换相同长度的内容或更换事件种类
- **THEN** 仍为合法文本时读取当前正文，内容非法或种类不匹配时文本读取失败，绝不返回旧值
- **THEN** 即使正文相同，含额外字段或重复键的载荷也不能沿用旧的成功结果

#### Scenario: Strictly decode an independently supplied event
- **WHEN** 独立构造的事件没有可复用结果
- **THEN** 合法的当前文本载荷仍可读取，包括语义等价但转义形式不同的合法字节。缺字段、大小写错误、空正文、null、错误类型、未知字段、重复键、非法 Unicode 或尾随数据均按原契约拒绝

### Requirement: Text publication isolates writable values and preserves scope checks

Provider 语义事件和关联回合控制项 SHALL 各自持有稳定的文本内容。构造完成后，修改传入值或单次读取返回的可写字节 MUST NOT 改变已接纳内容或后续读取。可复用的正文不证明信封、控制归属或流状态合法。

#### Scenario: Mutate the producer or a returned copy
- **WHEN** 提交文本后依次改动生产者持有的字节、一次语义事件读取结果或一次控制项读取结果
- **THEN** 已接纳值的再次读取和其他消费者观察的文本仍与接纳时一致，各自修改的副本按自身现状验证。这对标准构造和独立提供的合法正文均成立

#### Scenario: Reject an invalid envelope despite valid text
- **WHEN** 载荷未变但出现零时间、保留身份、无关压缩标识、不完整的回合身份、无效请求 ID 或错误关联
- **THEN** 负责该约束的原边界仍拒绝或隔离该事件，不能用已解析的正文绕过校验或把正文交给其他请求
- **THEN** 合法 Provider 文本进入已有会话时仍由 Runtime 决定会话、线程和回合身份

#### Scenario: Revalidate the receiving scope
- **WHEN** 一条合法正文经过身份绑定后被交给不同的活动请求、已结束的回合或错误的会话
- **THEN** TUI 按原有规则隔离过期控制项并保持唯一订阅，headless 按原投影规则处理身份或顺序错误。不得把正文复用当作接收授权
- **THEN** 普通文本的合法身份组合不扩展到推理事件，终态也不能因文本已验证而携带多余语义载荷

### Requirement: Reusing text preserves streaming and host observability

进程内文本处理 SHALL 保持既有增量边界、发布顺序、背压、唯一终态与取消清理语义，不增加历史规划、缓存计算或持久化次数。文本复用 MUST NOT 改变推理展示范围、非文本载荷校验、转录提交边界或外部输出契约。

#### Scenario: Project identical fragments to each host
- **WHEN** 相同分包的回复包含多字节文本、转义字符、推理及工具续轮
- **THEN** TUI 按原范围与顺序呈现。固定身份的流式输出保持请求关联、对外事件序列和 JSONL v1 字节。单次 JSON 仍逐项输出，纯文本仍只在确认成功且流关闭后交付正文
- **THEN** 不合并或拆分原来的文本增量，私有推理与 Provider 原始内容不因复用而暴露

#### Scenario: Cancel a blocked semantic publication
- **WHEN** 宿主暂停消费，Provider 非终态发布额度已满，调用方在流终态接纳前取消
- **THEN** 生产者仍能停止新的非终态发布、排空传输、完成清理并发布唯一取消终态。消费恢复后按原顺序读完已发布项并迭代至结束
- **THEN** 不增加展示队列或挤占终态通路，取消后 Runtime 按原规则抑制正文及推理增量，处理必要的推理边界

#### Scenario: Keep failure and durable outcomes independent
- **WHEN** 出现非法事件、缺少终态、重复终态、终态后正文，或在已接纳持久化后观察到取消或输出断开
- **THEN** 协议失败仍由原所有者取消并排空，不能转成成功。已接纳的写入等待真实结果，断开不能抹掉已提交内容或把结果不确定误报为未保存
- **THEN** 回合只结算一次。已断开的宿主无需收到终态，后续请求不继承残留文本

#### Scenario: Vary only the fragmentation
- **WHEN** 固定历史、工具与提交边界，把同一段合法正文改用更多增量发送
- **THEN** 请求数、窗口投影与规划次数、已提交修订及缓存观察不随分包数增加，不引入额外输出队列或逐条后台任务
