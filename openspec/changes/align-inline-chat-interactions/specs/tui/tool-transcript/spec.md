## ADDED Requirements

### Requirement: Chat rows disclose tool activity and results in place

主线 SHALL 通过可识别的折叠标记、键盘和支持鼠标时的点击，原位开合工具调用及其对应结果。每次调用独立，合并的正常读取与搜索允许整体开合。调用、输出、状态与保存限制不得混淆。出现错误、拒绝、未执行或非零退出时，理由在折叠态仍可辨认。不得因展开访问保存流、再次执行、改变审批状态、触发新请求或挤占用户正在输入的草稿。

#### Scenario: Inspect the outcome without leaving the chat
- **WHEN** 终端有一组读取和两次相同文案的命令，用户点击或按 Ctrl+Y 展开其中一项
- **THEN** 只展开对应组，显示成员或该调用的生效摘要、返回内容及已知状态。再次操作收起，截断内容标记并可在 Ctrl+O 继续查看
- **THEN** 选中的工具仍在可见区域时，Ctrl+O 可直接在详情列表中定位有对应持久化游标的调用。没有选择则保留原有定位方式
- **THEN** 普通方向键和回车仍属输入区，Alt+上/下选择可见的其他折叠项，没有颜色仍能区分状态

#### Scenario: Preserve reading and reject stale clicks
- **WHEN** 终端重排、当前调用完成、跨页或回翻时新内容抵达
- **THEN** 可保留的目标按身份重新定位，不把展开内容算作未读消息。切换线程不会继承选择。拖选、旧帧、尺寸变化、候选或审批期间的输入不能误切换
