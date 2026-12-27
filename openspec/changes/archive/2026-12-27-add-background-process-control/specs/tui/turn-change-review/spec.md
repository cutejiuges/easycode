## MODIFIED Requirements

### Requirement: Only confirmed outcomes advance review totals

审阅 SHALL 根据已提交事实区分待处理候选、检查中、已准入未完成和已提交结果。只有当前有效的交互审批界面可显示待用户决定并接收操作。审阅 MUST NOT 从候选、准入、结果或未出现交互提示推断审批来源、决定或历史审批过程。`denied`、`conflict`、`error`、`cancelled` 和 `outcome_uncertain` MUST 各自可辨，均不计入成功。回合结束仍没有已确认结果时 SHALL 标明结果未确认，不继续宣称正在执行，不合成任何工具终态。Shell SHALL 区分工具结果和进程退出，展示可用的生效命令摘要、已知耗时及退出码。未知值不得填零。

交接回执 SHALL 只表示交接，既不增加成功数也不代表进程结论。仅当前激活的匹配观察可标注仍在运行。实际退出后按最新观察标明排空或待保存。迟到的旧回执与旧快照不得覆盖已确认的结论。实际结算仅更新来源回合的同一 Shell 项，禁止增加调用计数、推断文件变化或改变当前审阅回合。

#### Scenario: Observe a write across approval and cancellation

- **WHEN** 用户批准 Write，执行已准入但尚无结果，稍后成功结果已提交，回合再被取消
- **THEN** 批准和准入均不增加文件数。结果确认后只增加一次，回合取消不抹除这次成功

#### Scenario: Preserve the distinction between a grant and execution

- **WHEN** 文件操作沿用会话授权而没有弹出审批，或审批通过后在执行准入前取消
- **THEN** 不补造一次交互审批，未准入的操作不得显示已执行，只有确认成功才累计。恢复后的结果与实时已提交事实一致，不再请求审批

#### Scenario: Interpret a nonzero exit accurately

- **WHEN** Shell 工具正常收集进程退出码 7，另有一条命令在启动前被拒绝
- **THEN** 前者显示非零退出与 7，不标为测试通过或启动失败。后者显示拒绝，不推断退出码、执行耗时或文件修改

#### Scenario: Distinguish a missing result from recorded uncertainty

- **WHEN** 结果写入无法确认，恢复后有明确的 `outcome_uncertain` 补偿结果
- **THEN** 确认前只显示缺少结果，恢复后显示已记录的不确定结论。两者均不计成功，不因审阅重试工具

#### Scenario: Review late completion against its source
- **WHEN** 上一回合的命令在新回合审阅打开时以非零值结束
- **THEN** 不抢焦点、不切回旧轮、不增加新轮统计。查看来源回合时只有一项并显示正确退出码

#### Scenario: Show lost execution evidence honestly
- **WHEN** 恢复时只找到了交接回执，随后补入结果未知
- **THEN** 原项明确显示结果未知，不宣称仍在运行，也不展示虚构的退出或文件统计
