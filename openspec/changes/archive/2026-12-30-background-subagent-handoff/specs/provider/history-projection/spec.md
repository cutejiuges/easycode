## ADDED Requirements

### Requirement: Semantic history distinguishes a report from a tool receipt

只读语义投影 SHALL 在实际交付的回合、采样点和顺序上区分原工具回执与有来源的独立委派上下文。后者仅来自已提交 `subagent_result_context`。保留真实来源关联和包含原任务短描述的规范模型文本，禁止成为真实用户输入、用户召回、助手终答、Hook 反馈、任务更新、分支标题或授权。完整历史和活动窗口分别保持正确覆盖范围。令牌估算、有效窗口和缓存来源仅按已提交的实际模型内容计量。报告即使紧邻真实用户文本，也须保持各自语义类型和顺序。不得从语义文本反推请求。

#### Scenario: Separate local evidence from sent context
- **WHEN** 同一成功结论依次出现在独立结算、后续原生交付和覆盖该交付的 checkpoint
- **THEN** 第一阶段没有结论正文的语义增量，第二阶段在真实位置只计一次规范包装，第三阶段仅完整历史保留原位置，活动窗口按已安装摘要核算。原交接回执始终按原调用位置处理

#### Scenario: Keep child credentials and reasoning private
- **WHEN** 对两家分别投影含后台委派的完整父历史，子线程有私有推理、工具读取和保存输出
- **THEN** 只见原调用及实际交付的冻结报告。子原生内容、读取资格、私有产物及用量不成为父的历史或授权

#### Scenario: Avoid treating a report as another human prompt
- **WHEN** 真实输入、简述及结果包含相同文本，投递后同一采样在发送前被取消并恢复
- **THEN** 真实用户输入只出现于自己的输入位置，完整报告只出现于实际投递位置。两者分别按原有角色计量，不按相同文本去重，不以缺失的助手样本删除报告
