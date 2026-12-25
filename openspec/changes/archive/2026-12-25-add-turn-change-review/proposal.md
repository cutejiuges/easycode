## Why

审批可以核对候选，Ctrl+O 可以查看单次调用，用户仍要逐项翻找才能确认这一轮实际改了哪些文件、命令是否成功。长回合中需要边执行边审阅，恢复后也要能查到相同结果。

## What Changes

- 在交互聊天加入无参 `/changes`、补全和帮助。**BREAKING** 交互内同名裸 Skill 改用 `$changes`，限定名与 headless 语义保留。
- 运行中持续展示当前轮已提交的变化，连续更新期间可见中间结果，结束时核对最后一次提交。空闲或恢复后查看本线程最近开始的一轮，包含失败、取消和无工具回合，分支排除祖先操作。
- 按调用顺序展示 Patch、Write、Exec 的待定、检查、准入和结果。只统计确认成功的文件操作，翻页后保持整轮统计一致。实时审批由现有界面独占，不提供历史审批审计。
- 复用现有详情、输出授权和共享页预算。阅读详情或被审批打断时保持调用选择。检查更新后按来源刷新，窄屏保留失败与改写，关闭审阅恢复主线补读。仅导航可读输出，拒绝页内自相矛盾的统计。浏览不触发模型、工具或写入，不提供 Git 差异、回滚、历史 diff 或命令副作用推断。

## Capabilities

### New Capabilities

- `tui/turn-change-review` 定义回合选择、修改统计、命令结论、持续刷新、焦点和详情导航。

### Modified Capabilities

- `tui/input-completion` 将 `/changes` 纳入交互专属命令和参数隔离范围，约束同名 Skill 与提交意图。
- `tui/tool-transcript` 增加基于已提交工具锚点的有界回合查询。Ctrl+O 与审阅共用详情的检查序号、正文来源、预取与缓存恢复规则，保留各自的列表范围和刷新方式。

## Impact

可独立于 F01a、F01b 交付。`internal/session` 从既有回放提供最近本地回合的内存结果，`internal/app` 维护单轮位置并复用转录查询的生命周期，`internal/protocol` 定义只读查询值，`internal/tui` 负责局部交互和刷新。现有 `TranscriptQueries` 方法集、Runtime 观察和事件、工具执行、Provider 协议、JSONL、Catalog 与 headless 输出均不变。
