## MODIFIED Requirements

### Requirement: An interactive session owns its current planning mode

每个交互会话 SHALL 从 `default` 模式开始，并由该会话的单一控制 owner 管理 `default` 与 `plan`。只有 TUI 的显式本地模式控制或用户明确确认方案的实施交接 SHALL 设置目标模式。宿主 MUST 依据关联当前交互实例、会话和请求的接纳确认显示有效模式。每次新的用户操作使用新的请求身份，已有活动及有界近期请求 MUST 按现有去重规则拒绝，宿主不得自动重发。模型输出、用户正文、问卷回答、补全与读取历史 MUST NOT 触发模式切换或方案实施交接。用户已通过普通模式控制离开 Plan 时，可独立提交普通实施输入。

模式控制 SHALL 仅在真实空闲状态接纳。用户输入仍在准备、已接纳但尚未启动、等待排队、当前回合的任何阶段（含起始、问卷、检查和清理）、独立压缩或会话交接许可持有期间，控制 MUST 保留原模式并以现有忙碌或关闭错误拒绝。模式接纳与输入准备、排队、操作启动和交接 MUST 有可确定的先后，失败后不得残留阻碍新输入的占用。取消、宿主或控制循环关闭、会话不可继续若先于接纳，MUST 保留原状态。接纳先于取消时 MUST 返回确定结果。

仍有未结算的后台 Shell 时，模式切换 SHALL 按忙碌拒绝，既有命令保持原授权和期限。

#### Scenario: Switch only after the worker releases ownership

- **WHEN** 当前回合已发布结束事件但仍在清理，用户请求切换模式
- **THEN** 控制返回忙碌且继续使用原模式
- **THEN** 清理完成且队列为空后可以显式再次切换

#### Scenario: Serialize input preparation with entering plan mode

- **WHEN** 一个交互草稿正在准备 Skill 或文件附件，同时宿主尝试进入 Plan Mode
- **THEN** 已取得准备接纳的输入保持当前模式，切换被拒绝
- **THEN** 切换先接纳时，后续接纳的输入使用新的模式

#### Scenario: Reject a transition during a resume handoff

- **WHEN** 当前源会话已为 `/resume` 保留交接许可
- **THEN** 模式切换不改变源或候选会话；交接取消后源会话保留原模式并可继续接纳

#### Scenario: Confirm an accepted transition after caller cancellation

- **WHEN** 调用方在模式接纳边界前或后取消
- **THEN** 接纳前返回取消且模式不变；接纳后返回确定的有效模式，同一请求仍在去重账本时再次送达被拒绝

#### Scenario: Reject mode control during shutdown

- **WHEN** 模式请求已交给当前 owner，宿主或控制上下文在接纳前关闭
- **THEN** 不交换模式，入口占用随确定结果或流关闭收口，正常关闭路径继续

#### Scenario: Do not enter Plan while a writable process is outstanding
- **WHEN** 来源回合已释放但一条可写命令仍在运行或等待结算，用户请求进入 Plan
- **THEN** 保持原模式并返回忙碌，不终止命令。确认结算且其他空闲条件成立后可显式重试
