## ADDED Requirements

### Requirement: Hook browser state expires with its owning interaction

管理操作 SHALL 受当前面板有效期、会话激活、请求和版本约束。针对单个声明的操作还必须绑定完整声明身份，整份配置重载不得依赖选中行。浏览快照的忙碌信息只对当前管理交互有效。关闭面板后 MUST 停止刷新链并撤销已失效的确认。取消在途请求必须等待实际结论或宿主退役，不能以取消意图代替真实回执。

#### Scenario: Reject stale refresh and operation replies

- **WHEN** 面板关闭再打开、会话切换或宿主关闭后收到旧刷新、旧请求结果或其他激活实例的快照
- **THEN** 不启动额外刷新，不覆盖新选择或插件摘要，不撤销新请求的等待，也不对已退役的操作追加提交

#### Scenario: Refresh and reload without an active declaration

- **WHEN** 当前管理宿主没有任何可操作声明，用户按现有流程确认重载
- **THEN** 允许按当前激活与版本请求一次整份重载，不要求存在当前行，不虚构声明。仅支持浏览的宿主不显示可提交操作，也不发起刷新或管理请求
- **WHEN** 重载期间请求撤销，随后匹配的真实成功回执到达且新快照版本已经前进
- **THEN** 按提交时预期版本识别该回执，按已接受的新快照更新界面和插件摘要。不能把撤销意图当成操作从未发生的证明

#### Scenario: Return through the correct navigation level

- **WHEN** 从插件页进入 Hook 浏览器，存在确认、详情或在途操作时用户按退出键
- **THEN** 按原有优先级处理当前层。只有真正离开浏览器才返回插件页并释放局部状态。普通入口不凭空进入插件页，已确认的声明状态仍正确显示

#### Scenario: Keep real management exclusions

- **WHEN** 正在执行、清理、管理或领取输入，或管理所依据的声明已失效
- **THEN** 过期界面不能授予管理权限。遵守原有受理限制，只有待投反馈时仍保留允许的撤销路径。管理限制不能直接替代会话移交的判据
