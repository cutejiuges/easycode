## Why

[F14a](../2026-12-30-parallelize-foreground-subagents/verification.md) 允许两项调查并行，[F14b](../2026-12-30-stop-foreground-subagent/verification.md) 允许停止其中一项。当模型只发起一项耗时的调查时，用户想先讨论别的问题仍得等它结束或取消已经开始的工作，因此本次选择[近期计划第 17 项](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件)中的手动后台交接，称为 F14c。

## What Changes

- 普通交互聊天中，整个工具组只有一项 Explore 或 Review，子首输入确认满两秒且空稿时，可按画面提示用 Ctrl+B 转后台。原任务、连接、只读权限、期限和预算保持不变。原调用的交接回执完成原生配对后，父回合可继续处理输入、采样和回答。若其他工作依赖调查，父模型可先说明进度并结束本次回答。
- Ctrl+O 从原调用查看进度、确认单项停止、核对回执和最终结论。父回合结束或开始下一轮后仍可操作。运行中的调查允许父线程读取，修改、命令、MCP 调用和新委派等待结算，界面标明在等哪一项。切换会话须先停止并等结算，或等其自然结束。
- 结算后解除执行限制，当前交互实例按实际显示的通知去重。空闲时保存结论，不主动请求模型。原线程下一次能容纳报告的普通采样会带上结论，包括显式恢复后的普通采样。容量不足时照常提交用户请求，Ctrl+O 可读冻结预览及等待原因。每个父线程只保留一个位置，报告加入原生历史后才能再次手动交接。
- **BREAKING** 父端增加 Agent 专属交接回执、独立结算记录和有来源的原生报告。原调用只配对一次。报告附原任务短描述，压缩覆盖原调用后仍可识别。原生历史分支可回看切点前已结算的结果，仅原线程能投递尚未加入历史的报告。只采用当前契约。
- 双项、混合组和无头调用维持前台执行。模型不能主动转后台。不增加工具、命令行参数、通用任务面板、自动唤醒、接管、跟进、子对话恢复、跨服务协作或新权限。保留 Shell 的 Ctrl+B、`/ps` 和计划清单 `/tasks`。

## Capabilities

### New Capabilities

- [`runtime/background-subagent`](specs/runtime/background-subagent/spec.md) 定义用户交接、后台持有、结算、通知与父线程交付的完整生命周期。

### Modified Capabilities

- [`tool/foreground-subagent`](specs/tool/foreground-subagent/spec.md) 说明用户交接例外和原调用的唯一结果。
- [`tool/invocation-loop`](specs/tool/invocation-loop/spec.md) 规定前台屏障的释放条件与后续调用顺序。
- [`tool/result-budget`](specs/tool/result-budget/spec.md) 区分交接回执字节和结论的上下文成本。
- [`runtime/foreground-subagent`](specs/runtime/foreground-subagent/spec.md) 界定前台取消资格、等待责任和名额归属。
- [`runtime/input-control`](specs/runtime/input-control/spec.md) 增加交互观察、交接和后台停止，限定中断与会话切换。
- [`runtime/chat-turn`](specs/runtime/chat-turn/spec.md) 界定父回合继续、结算与下一次采样的次序。
- [`session/jsonl-store`](specs/session/jsonl-store/spec.md) 校验父回执、结算、投递身份和日志顺序。
- [`session/resume`](specs/session/resume/spec.md) 核验未结算子凭据，分别补齐原生配对和独立结算。
- [`session/branch`](specs/session/branch/spec.md) 限制切点及待交付内容的归属。
- [`provider/native-history-persistence`](specs/provider/native-history-persistence/spec.md) 增加有独立来源的原生增量及事务恢复。
- [`provider/anthropic-messages-text`](specs/provider/anthropic-messages-text/spec.md) 保留唯一 tool_result 并独立表达结论。
- [`provider/openai-responses-text`](specs/provider/openai-responses-text/spec.md) 保留唯一 function_call_output 和完整、增量请求一致性。
- [`provider/history-projection`](specs/provider/history-projection/spec.md) 按真实送入历史的位置估算和只读投影。
- [`provider/transcript-projection`](specs/provider/transcript-projection/spec.md) 区分原调用、结算和送入上下文的真实位置。
- [`tui/basic-chat`](specs/tui/basic-chat/spec.md) 限定空稿快捷键与编辑优先级。
- [`tui/tool-transcript`](specs/tui/tool-transcript/spec.md) 在原行和详情呈现后台状态、通知与停止确认。

## Impact

基于 `fbcb8cea`。涉及 domain、protocol、subagent、tool、runtime、session、provider、context、app、tui 和 headless 的边界校验。更新两家工具说明与受影响的目录指纹、原生及缓存 golden、当前日志 fixture 和使用文档。Agent 交接不依赖平台能否运行 Shell。模型参数、四项子工具、Hook 输入、外部控制协议、Catalog 结构及依赖方向保持不变。无新增依赖、兼容读取或迁移。详见[设计](design.md)和[验收任务](tasks.md)。
