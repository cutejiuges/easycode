## Why

当前主线里，过程说明、工具调用、执行结果和正式答复主要靠行首符号区分，用户很难从长输出中找到结论。Responses 已保存消息阶段，但聊天投影丢失了可用于区分回复性质的信息，常见的 C/C++ 示例也缺少高亮。

## What Changes

- 给只读助手消息增加封闭的展示分类，保留有依据的过程说明和明确答复。无阶段信息时正常展示，真实推理沿用独立来源与披露规则。
- 为用户输入、助手正文、过程说明、活动推理、工具和结果、异常、标题及代码设计一致的标记、字重、层级色和留白。优先保证终端默认正文的可读性，提供无色和窄屏等价布局。
- 压缩重复状态，保留单次读取或搜索的对象、可核对的短命令输出与关键诊断。区分工具调用完成与程序退出结果，使非零退出、拒绝、超时和结果未知在主线与详情一致。
- 补齐 C 和 C++ 围栏的有界词法着色，区分 Markdown 标题层级。减少过程标签对正文的挤占，保持活动提示、主线与详情的分工。流式、提交、回翻、原文和恢复使用一致的来源与定位规则。
- 对照 Claude Code、Codex 的实际组件和 EasyCode 的终端约束，按代表性内容、尺寸、颜色能力、回翻位置和提交顺序验收。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `provider/transcript-projection` 限定可投影的助手展示分类、隔离边界和恢复一致性。
- `tui/tool-transcript` 定义主线角色层级、工具状态、紧凑结果、组边界与无色语义。
- `tui/reasoning-transcript` 约束真实推理、过程说明和答复之间的可视区别及详情样式。
- `tui/markdown-transcript` 规定标题、代码、C/C++ 高亮与颜色降级、源码定位的关系。

## Impact

- 涉及 `internal/domain`、两家 Provider 的只读 transcript 投影、`internal/protocol` 的查询展示值、`internal/app` 查询转换，以及 `internal/tui` 的展示和布局。跨包调整限于当前只读契约。
- 不修改原生请求或历史、Session 结构、语义历史、工具结果或模型预览格式、推理采集、Runtime 流式事件、headless、权限或终端全局字体配置。不引入主题配置、外部高亮进程或新依赖。
- 基于现有聊天布局与连续回翻。与 `redesign-command-approval-experience` 共用视觉语义，审批决定与焦点由该变更负责。
