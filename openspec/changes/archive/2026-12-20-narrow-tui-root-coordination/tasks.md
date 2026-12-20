## 1. 固定一次面板失效路径

- [x] 1.1 校对 G13、G14、G18 的焦点、声明和命令归还边界。按 [D1](design.md) 列出通用控制、编辑、补全、Hook 管理与切换的真实消费者。用 `make test-ratio` 记录实施前成本和可复用场景。
- [x] 1.2 在 [Hook 交互](../../../../internal/tui/hooks_test.go) 用真实 Update 顺序安装 Busy、退出面板、结束宿主工作。记录不重开面板时切换请求和符合来源条件的 Ctrl+G 是否受阻。保留真实在途工作拒绝的对照。

## 2. 面板持有有效期和操作

- [x] 2.1 将普通及插件入口、epoch 更新、刷新条件和临时状态释放收归 hookBrowser。核对管理入口只读一次视图、静态入口无操作、同版本可从忙转闲。用旧 tick 验证关闭不再取快照，重开或回执不触发第二条刷新链。
- [x] 2.2 迁移声明安装、选择与确认的局部处理，保留激活、代次和完整 Reference 判定。复用 TestNarrowReviewAndLateRunStayBoundToTheDeclaration 检查声明变更、窄屏及迟到运行不会误操作新行。对照无选中行的 HookReload 和按引用的 HookReset，保留原确认语义。单条声明重载后若引用变化，退出详情时应优先定位仍存在的事件。
- [x] 2.3 迁移请求关联、取消与回执处理。验证请求 ID 单调，错误 Expected、旧请求及其他会话消息不能覆盖新状态。核对命令绑定前撤销和已受理后成功两种情况，以提交时版本接受回执，再读取新版本，不能残留等待。
- [x] 2.4 将 retireOperations 的 Hook 分支委托给面板。复用现有 operationHandle 和宿主范围，验证重复退役不重复撤销、迟到消息不重新开放、终端退出仍由原 owner 等待。
- [x] 2.5 用明确的插件来源和声明统计替代 plugins 对面板内部状态的写入与遍历。迁移信任结果展示更新。复验 TestPluginHookSummaryAndBrokenSourceCannotActAsSkills，核对确认、详情、插件返回和普通退出各自只发生一次。补验重载使插件摘要移位或清空时，返回仍能定位原事件、保持技能隔离并只提示有效入口。

## 3. 收窄根模型的协作

- [x] 3.1 由输入队列、标题、推理设置和 Hook 浏览器解释自身对控制的影响。根按用途组合条件。复验 1.2，验证失效 Busy 不再阻断，真实待处理输入或模式切换仍受限。
- [x] 3.2 对照 InputReturned、InputClaimed、后台待投反馈、设置提示及实际 CommandSetEffort 的不同限制。补验编辑、新查询或回合切换发生后，设置写入须等到拒绝、交付失败、匹配的已接纳快照或宿主退役才能解除限制，过期显示不得触碰新草稿。用 TestFreshHandoffKeepsReturnPathAndSavedTarget 和 TestFreshHandoffRequiresAnEmptyCandidate 核对来源查看与 fresh 接纳前复核，包括未命名空根的接收和带历史或错标题目标的拒绝。用 TestResumePermitSerializesPreparationAndDirectControls 确认宿主仍有最终准入权。
- [x] 3.3 复验 TestVisiblePanelChoicePrecedesHandoff 和 TestInChatResumeHandoffScopesNestedMessagesAndKeepsInputDisabled。核对问卷、信任与审批抢占、尺寸变化和交接前安全回源，原草稿与宿主提示仍在。接收后源退役失败不得回源。一个键最多触发一次操作。
- [x] 3.4 静态核对 Model、操作退役、插件、信任与切换调用。确认没有读取关闭面板旧 busy、跨面板写临时字段或复制一套状态机，明确仍由根保留的焦点和命令责任。

## 4. 验收

- [x] 4.1 更新[总体架构](../../../../docs/architecture/overall-architecture.md)的 TUI 边界及[路线图](../../../../docs/roadmap/architecture-governance.md)。记录复现序列、修复后效果、测试净成本与任务状态，不改变功能开发决策。
- [x] 4.2 运行 `openspec validate --all --strict`、`make verify` 和原生 macOS `make smoke`。核对已有真实终端场景的操作结果和恢复信号，记录耗时及未覆盖平台。
