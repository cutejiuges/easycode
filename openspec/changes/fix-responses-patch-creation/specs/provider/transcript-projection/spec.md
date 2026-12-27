## ADDED Requirements

### Requirement: Nonexecuted inputs have their own ordered transcript evidence

两家 Provider 的只读投影 SHALL 保留整批未执行 sample 中文本、推理和每个被阻止的原生项的顺序。每个未执行项只能按实际 thread、sample、原生位置、调用索引和原生身份对应一条已验证的未执行证据。它独立于须匹配 ready 的执行锚点，不得伪造 invocation 或把配对输出再显示一次。仅可展示安全名称、固定原因、同组状态及适用指引，不展示被拒参数或私有内容。

实时、回翻、详情、恢复和只读浏览 MUST 保持相同顺序、游标语义和分页上限。新建项以原生来源及实际操作投影，执行状态来自真实事实。无记录支持时不得把草稿、后续文本或未执行组显示为真实阅读、文件变更、拒绝审批或任务更新。

#### Scenario: Page across the failed sample and correction
- **WHEN** 某组包含回答前的进度文本、一个错误输入和两个合法但未执行的调用，下一采样纠正后成功
- **THEN** 每个未执行项在原位置出现一次，后续成功是不同调用。切换详情、跨页和恢复后没有重复文本、误合并的阅读统计或丢失的结果
