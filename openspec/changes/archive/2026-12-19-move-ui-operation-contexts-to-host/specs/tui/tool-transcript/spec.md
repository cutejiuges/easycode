## ADDED Requirements

### Requirement: Transcript reads retire independently when their source is replaced

宿主 SHALL 控制读取的实际执行期。UI SHALL 分别关联主线、详情与可见正文的请求。替换、重绑、关闭或撤销时 MUST 立即使受影响的请求失效并请求取消，独立读取保持有效。迟到的成功、错误、补读和预取页不得改变内容、缓存、等待状态或阅读位置。最新页查询与指定提交边界的查询必须按各自请求验证。候选首屏受本次交接操作控制。

#### Scenario: A candidate cannot load its first page

- **WHEN** 显式加载候选首屏时上下文缺失、已经取消或在读取期间被取消
- **THEN** 无效调用不得开始读取，在途读取收到取消，取消先于候选交付时不得提供可接管的半成品。仍处于交接前且可用的来源保持可用

#### Scenario: A commit overtakes the initial read

- **WHEN** 启动读取未结束时收到新的有效提交，旧查询在刷新之后返回
- **THEN** 只展示新边界的主线结果，旧响应不会解除新查询的等待或覆盖其错误，已提交与临时展示不会重复

#### Scenario: Compaction replaces a page during hydration

- **WHEN** 主线正文补读尚在进行时压缩完成触发刷新，旧页迟到或取消
- **THEN** 旧补读与被替代的主线读取退出，新主线能继续加载符合条件的可见正文，无需用户滚动或重开详情

#### Scenario: The latest compaction page is newer than a previous sample

- **WHEN** 上一次普通提交已有确定序号，压缩完成后最新页包含更晚的压缩边界
- **THEN** 不以旧提交上限拒绝该页，详情能够读取已确认的新边界。迟到的旧提交不能使边界回退，下一次有效提交仍可正常交接

#### Scenario: A refresh fails during display handoff

- **WHEN** 已确认提交而新主线查询失败，或先前可见正文交接中又发生刷新失败
- **THEN** 结束本次等待并明确提示历史刷新失败，保留尚可展示的有界内容和随后到达的增量。不得将旧页当作新提交、永久遮蔽新内容或自动重复请求。下一次有效刷新可恢复正常展示

#### Scenario: Detail navigation changes during prefetch

- **WHEN** 详情读取中切页、退出或重新绑定同一线程，旧正文、命令输出或附加页随后到达
- **THEN** 旧读取不再启动后续补查，已有迟到结果全部丢弃，新选择和独立的主线刷新不受影响
