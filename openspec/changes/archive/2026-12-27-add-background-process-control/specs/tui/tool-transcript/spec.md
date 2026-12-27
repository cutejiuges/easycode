## ADDED Requirements

### Requirement: A command has one activity and separately inspectable outcome

同一调用 SHALL 在主线、Ctrl+O、`/ps` 与回合审阅中共享详情来源，标清模型收到的交接回执与实际结论。交接不得显示零耗时、零退出、无输出或保存成功。长回执详情使用完整冻结文本，禁止以活动摘要或实时尾部替代。进程结束后只按来源显式读取本地预览与获准保存内容，共享原四页上限。

#### Scenario: Keep the original invocation after completion
- **WHEN** 命令转后台并在后续回合完成，用户展开原行
- **THEN** 仅一次工具调用，交接说明不变，可区分实际双流统计、退出、截断和各流保存状态。只有本线程可用的输出才展示可供用户主动提供给模型的 artifact ID。真值缺失时显示未知。

#### Scenario: Ignore late responses across selections
- **WHEN** 用户切换命令、结束项替代运行视图或更换会话后收到迟到页面
- **THEN** 当前选择和分页游标不被替换。不从祖先线程读取文件，不新增独立预取预算或在渲染中执行 I/O
