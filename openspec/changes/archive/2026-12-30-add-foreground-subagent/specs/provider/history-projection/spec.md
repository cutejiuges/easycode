## ADDED Requirements

### Requirement: A child completion selects exactly one committed answer

终答投影 SHALL 只接受指定子线程、回合和末次已提交完整无调用采样的引用。选取可见正文时保留顺序及原文，不解释 Plan 标签。禁止回退到先前采样、通用对话拼接、流式片段、工具结果、推理、签名或加密内容。投影只读且不参与构造 Provider 请求。

#### Scenario: Select a Messages answer
- **WHEN** Messages 完整结束且原因缺省或 end_turn，可见文本与思考块交错
- **THEN** 只按原顺序取可见 text。显式截断、调用、非正常停止或仅空白均无可交付正文

#### Scenario: Separate commentary from a Responses conclusion
- **WHEN** 完成的 Responses 采样同时有 commentary、一条非空 final_answer 和 reasoning
- **THEN** 只取该 final_answer 的助手 output_text。保留原生 phase，普通 transcript 仍可展示过程

#### Scenario: Avoid guessing an answer
- **WHEN** Responses 没有明确终答，或存在多终答、未知 phase、未完成、拒答、工具调用或失效引用
- **THEN** 引用和原生记录有效、采样完整无调用且未拒答时，才允许将唯一一条未设置 phase 的可见助手消息的非空正文作为缺省终答。引用失效或事实无法核验时报告校验错误，禁止当作普通无终答或用之前的文本兜底

#### Scenario: Exclude an earlier partial report
- **WHEN** 子前一采样有可见文字，最后一次仍请求工具、被中断、超限或只有推理
- **THEN** 没有可交付成功正文。按真实回合失败或无可用终答处理，禁止用最近一段过程文本填充成功结果
