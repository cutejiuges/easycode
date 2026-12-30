# provider/prompt-caching Specification

## Purpose

定义双 Provider 的显式请求缓存策略，使 Anthropic 断点与 TTL、OpenAI 稳定路由 key 各自遵守原生 wire，同时保持内容指纹、持久化原生历史和恢复请求的可验证边界，避免缓存优化改变真实会话语义。

## Requirements

### Requirement: Cache policies are explicit immutable conversation inputs

系统 SHALL 按已校验配置为每个 Conversation 冻结独立缓存策略，并显式绑定合法 ThreadID；创建与恢复 SHALL 使用同一当前构造契约。构造、预检、getter 和策略选择 MUST 为纯内存操作，不得探测远端能力、读取环境或启动 goroutine。禁用策略时请求 SHALL 完全省略相应缓存字段，禁止发送 null。普通采样的执行指令 MUST 独立于缓存策略，启停缓存不得改写指令、改变既有断点选择规则或将指令摘要加入 thread key。内容身份与请求策略的变化 SHALL 分开归因。模式选择、预检和失败不得把未成功提交的指令身份写成普通成功基线。模型名或 Provider family 不得被用于猜测服务端缓存支持、最小长度或命中结果。

#### Scenario: Keep the default request unchanged
- **WHEN** 用户未配置缓存字段，其余请求输入与当前相应执行指令的默认样本一致
- **THEN** Anthropic 请求没有 cache_control，OpenAI 请求没有 prompt_cache_key。两者均保留当次执行指令，与同一指令和输入下的 HTTP 默认 golden bytes 一致

#### Scenario: Reject a missing conversation identity
- **WHEN** 调用方使用非法或空 ThreadID 创建或恢复 Conversation
- **THEN** 在网络、journal 创建和后台任务前返回安全英文错误

#### Scenario: Distinguish a selected context from a committed baseline
- **WHEN** 已有普通成功样本，切换至 Plan 后仅查询上下文、预检或遇到请求失败
- **THEN** 所选上下文可反映 Plan 估算，普通成功基线仍对应上一次实际提交。安装摘要只推进独立摘要观测，分支摘要生成不覆盖两类基线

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

### Requirement: OpenAI keys have a stable non-secret scope

OpenAI thread 策略 SHALL 从固定应用命名空间与合法 ThreadID 确定性派生一个有界 key；同一 thread 的 turn、工具 sample、摘要和同配置恢复使用相同 key，不同 thread 使用不同 key。key MUST NOT 从 secret、路径、URL、用户正文、时间、随机重建值或调用/审批身份派生，也不得加入工具或项目指令的内容 fingerprint。omit 模式 SHALL 完全省略字段。系统 MUST NOT 声称 key 能保证命中、节省固定比例费用或适用于所有模型的路由优化。

#### Scenario: Restore a stable key
- **WHEN** 相同 thread、配置和原生历史被重新加载
- **THEN** 完整请求 key、canonical bytes 和 fingerprint 与不中断路径一致

#### Scenario: Separate routing identity from content
- **WHEN** 两个 thread 使用完全相同内容并启用 thread key
- **THEN** key 和完整请求 fingerprint 不同，稳定内容分段 fingerprint 仍一致

### Requirement: Summary requests use the same cache compiler without contaminating history

普通采样、输入候选预检、手动或自动压缩及分支摘要生成 SHALL 复用同一策略与最终请求编译规则。摘要请求断点 SHALL 覆盖可复用原生上下文，但不得落在仅本次摘要使用的指导后缀；摘要生成 provenance、初始摘要、checkpoint、原生历史和 Session envelope 不得加入缓存标记、key 或连接续写字段。成功压缩只替换有效窗口，不改变工具与项目指令的稳定内容 fingerprint；失败摘要不得推进普通 sample 的缓存基线。分支摘要请求使用源线程的实际冻结设置、目录、原生窗口及缓存策略。无论是否生成成功或最终发布分支，均不推进源端普通采样或已安装摘要的成功基线。发送摘要时仍按 WebSocket 摘要规则重置瞬态续写，不能因源端没有切换窗口而复用旧连接身份。

#### Scenario: Compile a guided summary
- **WHEN** 摘要请求追加独有保留重点
- **THEN** 最终请求仅在可复用前缀上标记，无重复或过期断点，指导不进入下一普通窗口

#### Scenario: Continue after a failed summary
- **WHEN** 摘要失败而旧窗口仍合法
- **THEN** 旧原生窗口、普通缓存成功基线和工具授权事实保持，下一请求重新按旧窗口编译

#### Scenario: 生成后回到源对话
- **WHEN** 源 Responses 线程原有增量续写资格，已发出分支摘要请求后用户放弃交接
- **THEN** 摘要和下一次源普通请求均使用 full，沿用原线程的 key 策略，无 previous_response_id。源已提交窗口、稳定内容及最近两类成功基线未被生成替换

#### Scenario: 复用已验证摘要
- **WHEN** 宿主本地取出可复用的摘要，用户审阅后取消
- **THEN** 没有摘要请求或新的缓存观测，单纯读取不改变源连接续写资格

### Requirement: 摘要分支使用独立的目标缓存策略

目标 SHALL 仅按新 ThreadID、目标配置和自身原生窗口建立缓存与传输状态。创建、接管和恢复均不预热或采样。不得带入源连接、增量资格、路由 key、缓存标记、成功观测、计量基线或对话请求收据。来源见证和授权身份不进入模型内容或稳定前缀。目标恢复按当前配置独立编译，首次实际生成前等待用户的新输入。

#### Scenario: 在 Responses 目标上开始和恢复
- **WHEN** 从 Messages 授权创建摘要分支，分别在接管后和重启恢复后提交相同输入，目标配置与实际上下文一致
- **THEN** thread 策略仅按新线程派生稳定 key，omit 省略该字段。首个 WebSocket 请求完整发送，无 previous_response_id。两路径的完整逻辑请求字节、原生顺序和指纹一致

#### Scenario: 在 Messages 目标上开始和恢复
- **WHEN** 从 Responses 创建摘要分支，在相同目标设置和有效历史下分别即时续写与恢复续写
- **THEN** 断点只选目标请求上的合法位置，禁用、5 分钟和 1 小时策略各自的断点、TTL、原生顺序、规范字节与指纹在对应两条路径一致，已保存的初始摘要字节不变

### Requirement: Responses reuse depends on actual dynamic request properties

Responses SHALL 将实际发送的动态工具顺序、名称、说明、参数和显式 strict 纳入完整请求属性。属性变化必须完整创建，不携带 `previous_response_id`，不得为了复用省略或替换定义。仅授权、连接身份、未选条目或本地输出约束变化而最终模型内容相同不得伪造属性变化。仍须满足全部原生前缀与传输条件。既有 thread key 策略不变。

#### Scenario: Add a tool to an otherwise appendable request
- **WHEN** 连接可继续使用，原生历史只追加，但已共享工具属性变化
- **THEN** 执行 full create，携带完整原生 input 与声明，缓存 key 仍遵循原线程策略

#### Scenario: Recheck eligibility independently from Responses reuse
- **WHEN** 输出约束发生变化，用户重新审阅，实际发给模型的属性与此前相同
- **THEN** 旧执行资格不可使用。属性比较保持一致，仍须单独核对会话、原生前缀和连接等续写条件，不能从缓存恢复授权
