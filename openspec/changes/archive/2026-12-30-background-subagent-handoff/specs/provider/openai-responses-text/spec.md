## MODIFIED Requirements

### Requirement: Responses delegation uses a strict function and isolated continuations

Responses SHALL 对 run_agent 声明 function 和显式 `strict:true`，三字段全必填且禁止额外键。只从完整合法的 function_call 取得参数与 call_id，唯一 function_call_output 按原位置配对。用户交接时只编码原 call_id 对应的冻结交接回执，输出保留 `status=backgrounded`、`code=subagent_backgrounded` 和固定的 `content`。已交付的 subagent_result_context SHALL 使用独立的 user message 和 input_text，不携带第二个 call_id、额外 instructions 或开发者权限。子 HTTP 和 WebSocket 均用相同固定角色 instructions、字面任务、四个 `strict:false` 读取 function 和冻结推理选择。完整请求与增量派生分别按本线程判定。

#### Scenario: Keep native identity and reasoning
- **WHEN** 父响应在 reasoning、commentary 和其他调用之间包含 run_agent
- **THEN** 父工具结果使用原 call_id，输出按序配对。原始 phase、encrypted_content 和其他原生项不变。子内部调用与进度不进入父 input

#### Scenario: Start a fresh child connection
- **WHEN** 父已有可增量续写的 WebSocket 并发起委派
- **THEN** 子首请求独立 full create，禁止继承父连接、响应 ID 和增量基线。子后续仅可续写自己的已提交前缀。父恢复时按自身资格判断，父 HTTP 仍发送完整逻辑请求

#### Scenario: Derive cache identity for the actual child
- **WHEN** 同一父线程连续发起两个角色相同的委派，分别启用 thread 和 omit 策略验证
- **THEN** thread 键按各自子线程身份派生，omit 不发送该字段。角色与目录指纹不因调用 ID 改变，父连接的增量基线不由子提交推进

#### Scenario: Send the report on the parent connection once
- **WHEN** 父已提交交接回执，子任务使用自己的连接完成，原父线程下一次可交付请求选择 WebSocket 增量，恢复时选择完整请求
- **THEN** 只有匹配位置的一份 function_call_output。按实际父连接前缀展开后与 HTTP 完整请求逻辑字节相同，保留 reasoning、encrypted content 与 phase。子连接不推进父增量基线，用户层结论只出现一次

#### Scenario: Check a full create before committing a report
- **WHEN** 当前连接可走增量，含报告的增量可编码，但完整 WebSocket create 超限，基础完整请求合法
- **THEN** 不承诺该增量，不推进连接前驱或历史，按原基础请求继续。后续满足容量要求时使用原冻结报告。交付后即使切回 HTTP 或恢复，也只能从父已确认历史展开
