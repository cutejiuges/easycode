## ADDED Requirements

### Requirement: Creation, correction and refusal have distinct visible states

完整添加和明确空旧串新建 SHALL 区分生成中草稿、等待创建审批、批准、实际执行与最终结果。审批显示操作、来源、真实目标、将建目录与完整安全转义内容，能在窄窗换行和翻阅长行至最后一个字符。展示不可用或过大时不得批准。只提供 `allow_once` 和 `deny`，默认选中拒绝。中断、迟到按键或旧请求不可批准新候选。审批优先级、原编辑草稿、阅读位置、返回最新与详情切换按已有交互规则保留。

未执行组 MUST 按真实位置标识 `Not run`，区分具体纠错原因与同组未执行。仅在实际发出纠错请求时短暂说明正在请模型纠正，不把它伪装成回答、用户拒绝、命令运行、文件变更或已恢复的进行中状态。再次失败应显示明确次数上限与可执行建议。对全部已声明工具的可识别参数错误按 tool/invocation-loop 提供固定英文摘要与简短指引，无法确认原因时不得猜测。错误与详情不回显被拒内容、原始响应、绝对路径或凭据。颜色关闭时仍可辨认。不得向纯文本回答流插入 UI 状态或改变既有机器输出格式。

#### Scenario: Review the complete candidate and default to denial
- **WHEN** 文件中包含很长的中文行、制表符、终端控制字符与末尾空行，用户缩小窗口后翻到末尾
- **THEN** 内容、边界和末尾换行状态均可核对，控制字符不能执行。默认回车拒绝，不出现会话许可，切换焦点不会误批

#### Scenario: Show a correction without claiming success
- **WHEN** 首批有合法读取和格式可纠正的更新，模型随后返回合法创建
- **THEN** 先显示两项均未执行及原因，再出现新建审批。主线、回翻与详情不虚报读取、写入或重复授权

#### Scenario: Show a terminal failure honestly
- **WHEN** 再次失败、纠错前取消或服务端返回矛盾的完成信号
- **THEN** 不留下进行中提示，不宣称已自动纠正。按真实类别提示终止原因和下一步，无额外授权或自动请求
