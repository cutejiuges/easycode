## ADDED Requirements

### Requirement: Historical MCP calls are proven without consulting a live service

两家 Provider SHALL 以原生 sample 和同批有序调用证据交叉核验历史中的工具名、wire、调用位置、唯一 call ID、有效定义、参数与冻结结果。对应的输出按原生规则严格配对。进度、共享草稿、未选目录、RPC 标识及活动连接资格不得作为原生证据。动态名称与实际约束必须来自该次调用的证据，不能假设所有 mcp.call 共享参数结构，禁止查在线目录、解析名称猜来源或从展示事件复原请求。混合整批纠错只以原生参数和不可执行同伴证据核对，不得发放执行资格。证据缺失、错序、越界或无法对应时必须拒绝恢复。

#### Scenario: Restore a conversation after the service disappears
- **WHEN** 原服务已删除或以同名不同定义重装，两家分别恢复具有 MCP 结果的原生会话
- **THEN** 不启动服务，原调用和结果仍按原证据核验。换用新同名 Schema 不能使损坏的历史合法

#### Scenario: Compare equivalent uninterrupted and restored requests
- **WHEN** 固定有效原生历史、实际目录、模型策略与下一输入，分别比较撤销后无目录及重新审阅相同目录的路径
- **THEN** 每组连续与恢复请求的 canonical bytes、item 或 block 顺序和内容指纹相同，opaque reasoning、signature、redacted thinking、encrypted content 与 phase 无损。传输连接状态不从历史恢复

#### Scenario: Preserve a rejected peer without a runnable invocation
- **WHEN** 有序原生 sample 中含合法动态调用和可纠正的文件调用且已整批拒绝
- **THEN** 恢复核对每个未执行输出，不生成待批准调用，不能以服务缺席为由跳过校验

#### Scenario: Restore two invocations of the same capability independently
- **WHEN** 同一批两个 MCP 调用分别绑定不同原名与约束，其中一个在接纳前失效，另一个在发出后取得结果
- **THEN** 按原生位置、各自调用 ID、已存约束及对应冻结结果核验。交叉调换任一对证据必须失败，不能套用当前目录或重新获取共享权限
