## ADDED Requirements

### Requirement: Resume closes handed-off commands without resuming a process

持有独占租约且完成验证后，所有激活路径 SHALL 从原始前缀决定工具配对和独立结算义务。禁止查询或复用系统进程身份、重新审批、重发执行、重跑检查、打开输出文件猜测结果或为恢复而发送模型请求。加载为只读历史不得补写。原生工具配对、被中断的回合和延后检查先按现有顺序恢复，在这些前缀已关闭且尚未开放宿主时才能补写独立未知结论。

#### Scenario: Distinguish an interrupted handoff from an interrupted execution
- **WHEN** 已准入但无工具结果，或已有交接回执但尚无本组原生输出
- **THEN** 前者按原执行不确定规则关闭且没有独立结算。后者沿原恢复顺序用冻结回执补齐一次原生输出，不用未知退出替换回执

#### Scenario: Close independent work after the originating turn
- **WHEN** 已配对的回执缺少结算，可能还存在后续回合、压缩或检查恢复义务
- **THEN** 保留其余义务的合法次序，在可写边界追加一份 `recovery` 来源的未知结算再开放会话。新的终态不得污染后续回合或新增模型输出

#### Scenario: Preserve execution evidence in a recovered handoff
- **WHEN** 已确认的回执含有输入改写说明，激活时缺少配对并需要延后关闭已有检查
- **THEN** 使用原执行说明补齐原生组输出，不换成恢复专用短说明。延后检查按序结清，之后仅对实际结论缺失的回执补写未知，宿主首屏即为该状态

#### Scenario: Preserve the confirmed prefix after another crash
- **WHEN** 恢复写入或安装时再次崩溃，或完成提交无法确认
- **THEN** 原实例停止接纳并保留清理责任。下一次独占恢复只补缺失项，已有合法结算不再追加，完整执行结论与其原授权保持不变
