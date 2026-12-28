## MODIFIED Requirements

### Requirement: Invalidation explanations are bounded evidence rather than server claims

内容差异 SHALL 使用固定来源顺序及封闭原因 first_request、history_appended、source_content_changed、source_revision_changed、source_added、source_removed、native_context_changed、context_compacted、restored_baseline、unchanged；策略和 transport 原因独立呈现。相同 fingerprint MUST NOT 被解释为实际 cache hit，服务端 cache_read 明确大于零才可表示观察到读取；明确零与 usage 缺失必须区分。无客户端变化的读取降低只能标识 unexplained_cache_read_drop；TTL 或路由只能作为可能原因，不能宣称确定驱逐。状态 SHALL 按 Conversation 实例持有，快照编码不超过 64 KiB，内部来源包含原有六个固定位置及一个可选的 `mcp_catalog`，按规划顺序比较，动态来源缺席时保留原六位置的编码和内容身份，不保存正文闭包或全局历史；内存占用不得随 turn 数无限增长。

#### Scenario: Preserve an unexplained miss
- **WHEN** 内容及策略相同且服务端明确报告 cache_read 从正值降为零
- **THEN** 记录观察结果与未知原因，不编造 TTL 到期或客户端内容变化

#### Scenario: Bound a long conversation
- **WHEN** 同一会话完成大量 samples 或另一会话并行运行
- **THEN** 诊断只保存固定数量的最近值，状态相互隔离，无无限列表或全局 map

`/cache` SHALL 只从已经持久确认的成功采样推进比较基线。先验证来源唯一性和顺序，再按种类对齐两个快照，按规划次序报告首个差异。禁止直接按不同长度快照的数组下标比较，不能因动态分段插入或移除把项目、Skill 或历史误认成发生变化。既有首轮、压缩、恢复优先级保持。`/context` 反映实际计划。headless 对外协议固定六位置，不能声明动态入口或静默投影含动态来源的快照。

#### Scenario: Compare the first difference by source identity
- **WHEN** 相同内容下先连接浏览，再共享并完成采样，随后撤销并完成下一采样
- **THEN** 浏览不推进基线，增加和移除分别在 `mcp_catalog` 标记 `source_added` 和 `source_removed`。没有虚构的项目变化或服务端命中

#### Scenario: Reconnect to an equivalent service
- **WHEN** 独立重新共享相同模型声明，其他内容及原生关系不变
- **THEN** 连接代次不导致内容失效，诊断不得包含命令行、资料根、工具说明或参数

#### Scenario: Keep stable neighbors when the selection changes
- **WHEN** 项目、Skill 和历史一致时，从六位置增加动态来源，再更换一项同名不同模型说明的已选工具，最后移除全部动态项
- **THEN** 仅在 mcp_catalog 依次报告增加、内容变化和移除，不错位或越界。未提交的选择草稿和查看刷新差异不修改诊断基线
