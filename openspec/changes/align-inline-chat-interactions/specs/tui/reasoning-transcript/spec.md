## MODIFIED Requirements

### Requirement: Active reasoning is compact and completed reasoning stays in detail history

主线 SHALL 显示真实当前推理的紧凑 Thinking/Reasoning 提示，有可读内容才允许原位展开，块结束未提交可显示一次等待保存。sample 保存后撤下活动提示，在同一原生样本的可见项旁提供一个可开合的已保存思考摘要。摘要初始折叠，不占用主线 50 项名额，超长或更多分块可进入 Ctrl+O。工具、审批、问卷和取消状态优先于推理提示，迟到更新不能覆盖它们。没有推理项不得伪造活动。

Ctrl+O SHALL 使用现有统一记录入口，详情包含全部可翻页推理及保留的活动临时项。上下选择、Enter 阅读、Esc 从正文到列表再返回、Ctrl+O 关闭。unavailable 无正文不可读。完整正文支持弱化 Markdown 与 r 安全原文，缺上下文片段固定原文。标签由来源和事实决定，不分析 Markdown 标题推测状态。

真实推理提示与详情标签 SHALL 使用独立的文字和位置，在支持样式时以弱化斜体区别于助手过程说明、普通正文和工具。无色或无斜体仍保留明确来源、可读性及保存状态。助手文字即使自称正在思考，也 MUST NOT 触发推理提示、转入推理区或从主线消失。

#### Scenario: Inspect reasoning without crowding the main transcript
- **WHEN** 多个 sample 的推理已完成并保存
- **THEN** 主线按样本提供有界可展开摘要，Ctrl+O 仍可翻页阅读对应推理，普通回答/工具的主线窗口不被隐藏项挤占

#### Scenario: Keep active reasoning subordinate to a modal
- **WHEN** 推理期间问卷、Hook 信任或普通审批获得焦点
- **THEN** 提示不冒充工具正在执行或抢占 modal，Enter/r/Tab/paste 不修改背后草稿或阅读状态

#### Scenario: Keep assistant progress separate from reasoning
- **WHEN** 只有助手过程说明、工具和答复，没有任何真实推理项
- **THEN** 主线保留完整说明与答复，不出现虚构的 Thinking 活动或推理详情

#### Scenario: Distinguish authorized reasoning in plain and styled views
- **WHEN** 真实 thinking 或 summary 与普通可见助手文字交替，用户在有色或无色下查看详情
- **THEN** 活动提示和详情能区分推理来源与助手说明，已保存思考不与活动提示重复，unavailable 不泄露文字或提供正文入口
- **THEN** 保存失败和保存结果未知各有明确可见提示，不得显示为已保存或正式答复

#### Scenario: Expand a public summary in place
- **WHEN** 真实可读思考在流式阶段、成功提交或恢复时可用
- **THEN** 可以在主线展开并收起安全展示副本，来源与保存状态明确，不能泄露签名、密文或不可读项，也不能移走普通说明和答案
