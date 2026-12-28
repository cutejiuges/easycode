## MODIFIED Requirements

### Requirement: Anthropic markers preserve exact native content

启用 Anthropic 缓存时，系统 SHALL 在最终请求副本上确定性选择最多四个、去重的合法断点，优先覆盖内置工具前缀（工具断点仅在最后一个内置定义，动态后缀不增加工具断点）、非空项目指令、会话尾部及长间隔历史锚点；存在可表示的前次请求边界且其已超出尾部断点的 20-block 回看范围时 SHALL 保留该边界作为独立锚点。不存在对应内容时不得制造空 system/message/block。ephemeral_5m SHALL 编码 type=ephemeral 且省略 ttl；ephemeral_1h SHALL 编码 type=ephemeral、ttl=1h；一次请求内所有显式断点使用同一冻结策略。

thinking、redacted_thinking 和未知 opaque block MUST NOT 被显式标记。除合法缓存覆盖字段外，原 block 的已知字段、未知扩展、signature、opaque data、消息边界、工具配对及顺序 MUST 无损保留；已提交原生对象与 bytes MUST 不被就地改写。缓存逻辑不得静默丢弃已有受控扩展或覆盖冲突的 cache_control；冲突输入必须在发送前失败关闭。

#### Scenario: Cache a tool continuation with reasoning
- **WHEN** 先前 assistant 包含 thinking/signature、tool_use，随后提交了有序 tool_result
- **THEN** 请求保留原生内容和配对，仅在合法工具定义或非 thinking 内容块上添加断点
- **THEN** 编译前后 native commits 的 bytes 完全相同

#### Scenario: Preserve a distant reusable boundary
- **WHEN** 当前尾部与可表示的上次请求边界相距至少 20 个 block
- **THEN** 请求保留该历史边界的断点，总数不超过四个，恢复后选择相同位置

#### Scenario: Compile both supported lifetimes
- **WHEN** 相同原生内容分别使用 ephemeral_5m 和 ephemeral_1h
- **THEN** 策略和最终请求 fingerprint 有可解释差异，内容分段 fingerprint 不变

#### Scenario: Keep the tool boundary in the builtin prefix
- **WHEN** 开启任一 TTL 后追加、重排发现或移除一组动态工具
- **THEN** 唯一工具断点仍在最后一项内置工具，去重后总计最多四个，原生历史不变。关闭缓存时两段均无标记

#### Scenario: Keep identical selected definitions byte stable
- **WHEN** 其余内容及策略相同，分别以不同顺序选中相同的两项，未选择条目的数量不同
- **THEN** Messages 的工具字节和标记相同，不能把本地选择顺序或未披露的条目纳入缓存计算

## ADDED Requirements

### Requirement: Responses reuse depends on actual dynamic request properties

Responses SHALL 将实际发送的动态工具顺序、名称、说明、参数和显式 strict 纳入完整请求属性。属性变化必须完整创建，不携带 `previous_response_id`，不得为了复用省略或替换定义。仅授权、连接身份、未选条目或本地输出约束变化而最终模型内容相同不得伪造属性变化。仍须满足全部原生前缀与传输条件。既有 thread key 策略不变。

#### Scenario: Add a tool to an otherwise appendable request
- **WHEN** 连接可继续使用，原生历史只追加，但已共享工具属性变化
- **THEN** 执行 full create，携带完整原生 input 与声明，缓存 key 仍遵循原线程策略

#### Scenario: Recheck eligibility independently from Responses reuse
- **WHEN** 输出约束发生变化，用户重新审阅，实际发给模型的属性与此前相同
- **THEN** 旧执行资格不可使用。属性比较保持一致，仍须单独核对会话、原生前缀和连接等续写条件，不能从缓存恢复授权
