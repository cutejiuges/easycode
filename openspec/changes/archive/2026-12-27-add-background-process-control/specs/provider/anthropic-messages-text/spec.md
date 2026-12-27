## MODIFIED Requirements

### Requirement: Anthropic Bash calls preserve native tool semantics

Anthropic reducer SHALL按既有indexed content-block状态机归并`Bash`的`tool_use`与`input_json_delta`，仅在block完整、call ID唯一且完整输入通过当前catalog绑定的Exec strict decoder后产生typed ready call。partial、重复index/call ID、未知field、超限command或facade不匹配 MUST使sample失败且不得产生approval或进程I/O。

完成Bash原生block及其与text/thinking/signature/redacted-thinking的顺序 MUST无损保存在Anthropic native history。每个durable Exec result SHALL编码为匹配原tool-use ID的user `tool_result`，内容使用冻结模型preview并准确表达成功、非零退出、拒绝、取消、交接、timeout或`outcome_uncertain`；approval与progress不得成为native block。

已交接的命令 SHALL 在原位置仅提交一个 `tool_result`，与原 `tool_use` ID 配对，省略 `is_error`，保留 text、thinking、signature 和 redacted thinking 的原生顺序。预检、在线提交及恢复必须采用相同冻结回执。实际结算不得再提交原生输出或改写先前历史，命令定义和稳定前缀不变。

#### Scenario: Complete a streamed Bash call
- **WHEN** Bash参数跨多个input JSON delta到达并以合法command完成
- **THEN** reducer保留原生tool_use并产生一个匹配`process.exec`的typed ready call

#### Scenario: Restore a Bash call and result
- **WHEN** Session恢复包含Bash tool_use与匹配tool_result的native envelope
- **THEN** 下一Messages请求逐字节等价回放原生顺序且不重新执行命令

#### Scenario: Restore the original handoff exactly once
- **WHEN** 用户接管本组最后一项，原生组输出提交前发生中断，或配对后才收到进程退出
- **THEN** 相同后续输入与配置下，恢复和不中断请求的 canonical bytes、原生顺序、配对身份及缓存指纹一致。只有一份交接回执，实际退出码和迟到输出均不进入本次调用的模型历史
