## Why

[第二迭代 F04](../../../../docs/roadmap/feature-development-plan.md#第二迭代--服务接入与长会话) 要解决长时间使用后的会话查找问题。提案时，Catalog 已协调全部可验证的线程，选择器只在每个范围的前 200 条中匹配，离线列表没有下一页，即使记得第 201 条的准确标题也可能找不到它。

## What Changes

- 启动 `easycode resume`、聊天内 `/resume` 与离线 `easycode sessions list` 共用已验证元数据的查询规则。先确定目录、排除源线程、匹配关键词，再按已提交更新时间和 ThreadID 双降序分页。根线程和同名分支各自可选。
- 选择器打开和显式刷新时各协调一次，按最终输入在内存中筛选。显示当前位置、匹配总数及全存储不完整提示。跨页、清空和刷新后按 ThreadID 找回仍匹配的选择。空范围、无匹配、查询中、沿用旧快照和读取失败各有明确反馈。
- 离线列表增加 `--search TEXT`、`--cursor TOKEN`，默认每页 20 条，允许在 1–200 条内变更页大小。每次合法调用独立协调，续页校验相同范围、等效搜索词与有序匹配元数据。无关变动不打断翻页。
- 输入文本只用于检索。仅就绪且可辨认的选中行允许操作。预览和恢复绑定实际所选 ThreadID，启动跨目录确认绑定已展示的目录，正式恢复重新校验。保留聊天内接管、直接 ID 恢复和取消边界。分别测量存储协调、输入筛选和翻页，确认浏览期间无需重扫日志。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `session/catalog` 规定无存储句柄的查询视图、筛选顺序、可搜索字段、稳定分页和跨页身份定位。
- `session/list-command` 规定离线参数、续页一致性、结果范围、空状态、错误与安全输出。
- `tui/session-picker` 规定连续导航、搜索与选择、刷新并发、过期结果隔离和发现快照释放。

## Impact

拟调整 `internal/session/catalog` 内存查询及清理失败分类、`internal/app` 发现、列表编排及选择目标核对、`internal/tui` 选择器请求和渲染、`cmd/easycode` 列表参数与帮助。删除最近 200 条的搜索限制和相应旧提示，沿用既有命令入口、条目字段和恢复指引。与 F02 仅需在集成时核对公共帮助和文档，探测与聊天配置均不参与离线发现。

不增加依赖、常驻索引、正文搜索或工作树聚合。不改变 JSONL、Catalog 文件、Provider 和缓存、工具、Runtime 协议、headless、`--continue` 或 `/rewind`。实施与复核见[任务清单](tasks.md)和[验收记录](verification.md)。
