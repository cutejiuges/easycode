## MODIFIED Requirements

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
