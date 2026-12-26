## ADDED Requirements

### Requirement: Headless validates patch drafts without disclosing them

一次性 `--print`、`--json` 及 `--json --input-format stream-json` SHALL 按当前活动会话、线程、回合、采样及草稿顺序严格校验内部 Patch 快照及事件信封，校验后消费，不产生输出。首份草稿至采样结算之间，即使只有进度或已清空内容也须保留待结算状态。内部草稿和承载的路径、片段、进度与身份 MUST NOT 由该投影进入普通回答、标准输出、标准错误、诊断或外部事件。已有正文中相同的文字仍原样交付。不得新增外部字段或空占位，不改变工具权限、命令回执、终态、退出、背压、EOF 排空与资源清理。

#### Scenario: Keep the three public surfaces unchanged
- **WHEN** 两种协议的采样含草稿、正式工具处理与最终文本，草稿中含区别于最终文本的标记
- **THEN** 文本模式仅写最终成功答复，两种 JSON 模式均只交付原有事件及相应控制回执，草稿特有标记在输出与诊断中均不可见

#### Scenario: Reject malformed events and retire cancelled drafts
- **WHEN** 收到跨采样、回退、非法结构、未知种类或终态后事件，或活动草稿尚未收齐就发生合法取消
- **THEN** 非法事件按原安全协议错误处理且不回显载荷。合法取消按已有采样结论清理，不要求额外收齐事件，也不追加第二终态

#### Scenario: Reject an invalid envelope or a missing settlement
- **WHEN** 直达的快照含压缩身份或缺少时间戳，或已收到草稿但尚无匹配采样提交就收到成功回合终态或缺失采样结论的失败终态
- **THEN** 即使完全没有推理事件，也按既有协议错误处理。不输出伪造的成功、草稿内容或额外终态，正常采样提交后的工具失败无需重复提供已结算的采样结论

#### Scenario: Consume a withdrawal before a failure
- **WHEN** 生成中收到合法等量撤下，后续原生解码失败
- **THEN** 内部消费撤下，按原生失败结束该轮，不提前报错。重复等量撤下或恢复已撤内容仍属非法

#### Scenario: Accept a commit after the last visible progress
- **WHEN** 取消抑制了向宿主转发的收齐更新，但对应采样实际提交成功
- **THEN** 在提交时清除仍处于生成中的草稿，按真实结论推进一次，后续失败不要求再次解析该采样
