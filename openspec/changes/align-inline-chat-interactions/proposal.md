## Why

上一轮把命令审批放在终端下方，但仍以独立视图重绘，文件审批则完全替换聊天。需要逐项查看思考、合并搜索和长命令结果时，只能跳转到 Ctrl+O。用户希望能边读对话边查看细节，直接在输入位置决定是否执行。

## What Changes

- 在当前主线为真实的可读思考、工具调用及其结果提供有明确开合状态的同行操作。调用和对应结果联动，连续成功的读取按组展开。支持鼠标和纯键盘，不把助手的正常回答折叠起来。
- 共用主线历史与底部交互行。文件创建、覆盖、补丁及命令审批均在输入区原位接管焦点，显示完整可滚动的生效内容和固定选项。保留默认 No、拒绝反馈、许可范围、再次请求识别及终端防误批。
- 只消费可公开展示的有界副本。Ctrl+O 继续提供原有分页、保存流与精确审阅。会话切换清掉开合状态，回翻、选择复制和终端缩放保持原有语义。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `tui/basic-chat` 统一命令及文件审批所在的输入区域和可见帧约束。
- `tui/reasoning-transcript` 在保留 50 条非推理主线位置的同时显示可折叠的思考。
- `tui/tool-transcript` 按真实调用身份展开调用和结果，保留状态、截断来源和阅读锚点。

## Impact

影响 `internal/protocol` 只读列表投影、`internal/app` 查询、`internal/tui` 布局与输入、相关测试与使用说明。接续 `improve-chat-visual-hierarchy`、`redesign-command-approval-experience`、`fix-responses-patch-creation`，同步规格时按此顺序接纳新要求。无 Provider 请求、会话事实、权限、凭据、工具参数或非交互输出改动。
