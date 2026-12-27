## MODIFIED Requirements

### Requirement: OpenAI exec_command calls preserve native function semantics

OpenAI reducer SHALL从原生function-call item及arguments delta/done归并`exec_command`，仅在item完整、call ID唯一且完整arguments通过当前catalog绑定的Exec strict decoder后产生typed ready call。partial、重复call ID、未知field、超限command或facade/wire不匹配 MUST使sample失败且不得产生approval或进程I/O。

完成exec_command item及其与message、reasoning和encrypted content的顺序 MUST无损保存在OpenAI native history。每个durable Exec result SHALL编码为匹配原call ID的`function_call_output`，内容使用冻结模型preview并准确表达成功、非零退出、拒绝、取消、交接、timeout或`outcome_uncertain`；approval与progress不得成为native item。

已交接的命令 SHALL 在原位置仅提交一个 `function_call_output`，与原 `call_id` 配对，输出保留 `status=backgrounded`、`code=user_backgrounded` 和冻结的 `content`，保留原生 message phase、reasoning 与 encrypted content。预检、在线提交及恢复必须采用相同冻结回执。实际结算不得再提交原生输出或改写先前历史，命令定义和稳定前缀不变。

#### Scenario: Complete a streamed exec_command call
- **WHEN** function arguments跨多个delta到达并以合法command完成
- **THEN** reducer保留原生function call并产生一个匹配`process.exec`的typed ready call

#### Scenario: Restore an exec_command call and output
- **WHEN** Session恢复包含exec_command call与匹配function output的native envelope
- **THEN** 下一Responses请求逐字节等价回放原生顺序且不重新执行命令

#### Scenario: Restore the original handoff exactly once
- **WHEN** 用户接管本组最后一项，原生组输出提交前发生中断，或配对后才收到进程退出
- **THEN** 相同后续输入与配置下，恢复和不中断请求的 canonical bytes、原生顺序、配对身份及缓存指纹一致。只有一份交接回执，实际退出码和迟到输出均不进入本次调用的模型历史
