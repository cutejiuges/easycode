## MODIFIED Requirements

### Requirement: Messages delegation preserves native ordering and child boundaries

Messages SHALL 将 Agent 编译为带完整严格对象参数的 structured tool。完成的 tool_use 按原 ID 产生一个位置及一个 tool_result。用户交接时该位置只编码冻结交接回执，不标注工具错误。已确认交付的 subagent_result_context SHALL 在自己的原生位置使用独立 user 消息的 text 块，保持原工具配对及实际文本顺序，不增设 system 内容或缓存断点。子请求须以固定角色 system 和独立项目指令、字面任务及四个真实读取定义开始，只续写子原生内容。不得透传父历史或改变原生 thinking、signature、redacted thinking 的内容与顺序。

#### Scenario: Assemble a fragmented call
- **WHEN** 含签名的助手消息把 Agent 参数拆在多个事件中，前后还有读取工具
- **THEN** 完整消息和整批参数合法前无启动。按原 ID 和位置返回匹配的成功正文或错误 tool_result，父续写不包含子内部工具消息

#### Scenario: Compile a private prefix
- **WHEN** 子请求分别启用关闭、5m 或 1h 缓存策略
- **THEN** 固定 system 与四项工具在各副本一致，marker 只按真实目录和既有策略放置。项目指令只出现在独立上下文中。父普通、Plan、探测与摘要各自规则保持

#### Scenario: Apply the same child settings to preview and send
- **WHEN** 父启用显式 thinking，子最大输出受限
- **THEN** 子预检与实际 Messages 的有效输出、thinking、角色和四工具完全相同。设置不合法则不发请求，禁止通过删除 thinking 或切换模型放行

#### Scenario: Deliver a later report without another tool result
- **WHEN** 父响应含 thinking、signature、redacted thinking 及 Agent 的 tool_use，用户转后台后子任务超时
- **THEN** 仅一个匹配 tool_use_id 的 tool_result 携带交接回执。超时在后续低权限文本中表达。缓存关闭及两种 TTL 下原生顺序一致，子状态不改变工具定义或稳定前缀

#### Scenario: Keep a report distinct from adjacent user content
- **WHEN** 交接后的同轮普通采样前，父已有包含交接回执的工具结果、异步反馈或真实追加输入，结论也已能交付
- **THEN** 原工具结果仍与其工具调用匹配。报告使用后置独立 user 文本消息，保留原简述、引用和完整规范正文。不合并进真实用户输入、不改变既有断点策略或让报告取得额外权限
