## ADDED Requirements

### Requirement: A single progress summary can occupy unused status columns

普通聊天 SHALL 优先保留已有输入区任务清单及折叠摘要。任务区本次布局实际可见时，常驻行 MUST NOT 再显示任务统计。仅当任务区因布局没有可见行、当前焦点允许且已有状态行仍能放下完整统计时，才可使用同一任务投影补位。必须明确数量为模型报告，不表示验收通过。禁止额外查询、建立任务观察、从常驻状态推断任务，或改变折叠选择、候选身份、正文锚点和输入高度。

补位 SHALL 保留已有任务加载、失败及已验证内容的区别。加载或失败不能显示为零项，已有快照刷新失败时不可省略不可用标识后展示旧计数。无更新或明确清空都不显示活动统计。空间不足时整体让位，原有 /tasks 和 Ctrl+T 行为保持。

#### Scenario: Avoid duplicate progress across layout changes
- **WHEN** 当前已验证进度为 2/5，用户按 Ctrl+T 折叠，随后高度下降使任务区完全不可见，状态行仍有足够空间，最后恢复高度
- **THEN** 折叠时只有原任务区一份统计，任务区消失后可见一份带 model report 的 2/5，恢复后回到原折叠展示，没有重新查询或改变清单

#### Scenario: Keep pending and failed recovery distinct
- **WHEN** 任务区没有空间，恢复中的首次查询仍在等待、刷新失败或最新成功结果是清空
- **THEN** 补位只显示可容纳的真实加载或不可用语义，清空后不再显示旧统计，迟到的旧结果不能恢复计数

#### Scenario: Yield to the current candidate
- **WHEN** 多行输入、队列、已确认的模式标签和补全同时出现，用户移动选择或收到更新
- **THEN** 任务区和常驻行合计最多一份统计，能放下时在已有空位内展示，放不下就隐藏，不影响光标、队首与候选
