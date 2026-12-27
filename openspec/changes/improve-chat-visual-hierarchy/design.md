## Context

复盘连续查找、写文件、编译和回复的场景。过程说明是 Responses 的 `commentary`，结论是 `final_answer`，该示例没有推理项。肉眼却只看到相同的助手圆点。`Read 0 files · 1 searches`、重复的 Shell 状态和预览页眉、未突出显示的 C++ 又挤占了结论的空间。以下样例使用合成内容。

已有 `redesign-chat-layout` 的 D5 和 `add-continuous-chat-scrollback` 提供角色标记、来源、分页和回翻边界。本项在这些边界内补足呈现，保留现有主线、统一详情、编辑器、状态行和跟随模式。

| 现有路径 | 需要解决的缺口 |
| --- | --- |
| `internal/provider/openai/native.go`、`transcript.go` | 原生消息保存 Phase，构造助手投影时只传文字。现行 `provider/transcript-projection` 又明确禁止暴露 phase |
| `internal/tui/markdown_view.go`、`tool_presenter.go` | 用户整段反显，对助手正文主要换标记。工具名、参数、结果近似同重，计数无单复数，预览重复状态文案 |
| `internal/tui/markdown_layout.go`、`markdown_highlight.go` | 所有标题都使用同一粗体，语言表没有 C 和 C++。带颜色的代码样式需要与外层消息样式安全组合 |
| `internal/tool/builtin/process_execution.go`、`internal/app/transcript_queries.go` | 终态预览是给模型的有界文本，另有结构化状态、退出码和双流统计。不能把预览当成结构化 stdout |

## Goals / Non-Goals

**目标**

- 用户能迅速定位答复、理解哪些步骤已完成、发现需要干预的异常。单色截图去掉颜色后仍能区分来源与状态。
- 真实推理、可见过程说明和助手答复各有明确证据。两家 Provider 的无阶段消息都能正常阅读。
- 为中文长文、常见的 C/C++ 示例和窄屏提供稳定的可读层级。浏览、切换原文、流式转提交和恢复保持源位置。

**非目标**

- 不改变终端字号、字体、全局调色板或用户的 Ghostty 设置，不发送探测背景色的终端请求。不引入主题系统、代码执行、编译、语义分析或外部高亮程序。
- 不折叠或丢弃助手正文，不将过程说明移入推理区，不推断模型私有思考。无新增流事件、历史记录、额外采样、缓存前缀、快捷键或自动读取保存输出。
- 审批弹层归 `redesign-command-approval-experience`，本项只负责工具活动在主线与详情中的一致展示。

## Decisions

### D1 · 对照参考工程

只读核对 Claude Code 2.1.88（`a8a678c`，路径相对 `../claude-code-sourcemap/restored-src/src`）和 Codex（`f8cc658d46`，路径相对 `../codex/codex-rs/tui/src`）。以下记录实际差异与移植边界。

| 主题 | Claude Code | Codex | EasyCode 取舍 |
| --- | --- | --- | --- |
| 用户问题 | `components/messages/UserPromptMessage.tsx` 76 以顶端间距和主题背景形成问题块，简洁布局可去掉底色 | `history_cell/messages.rs` 使用提示标记和悬挂缩进。`style.rs` 的 `user_message_style_for` 对已知背景轻微调色，未知背景保留默认值 | 沿用问题块、醒目标记与同列缩进。EasyCode 没有可靠背景色输入，以粗体和前景强调代替大面积底色，不额外探测终端 |
| 助手与阶段 | `components/messages/AssistantTextMessage.tsx` 的圆点、正文、间距和 Markdown | `history_cell/messages.rs` 的 AgentMarkdownCell 携带 phase，`chatwidget/streaming.rs` 796 附近用阶段处理活动状态，`transcript_view/turn_details.rs` 按阶段和完成标记划分折叠范围 | 保持正文连续，明确阶段才显示 Progress 或 Answer。阶段不能替代真实完成事件 |
| 推理 | `components/messages/AssistantThinkingMessage.tsx` 39–77，常规紧凑弱化斜体，详细模式缩进 Markdown | `history_cell/messages.rs` 410 附近的弱化斜体摘要和缩进 | 保留现有活动提示和 Ctrl+O 入口，结束后按真实保存情况留在详情 |
| 工具与结果 | `components/messages/AssistantToolUseMessage.tsx`、`components/ToolUseLoader.tsx` 将等待、成功和错误状态落在标记，工具名加粗，参数常规。`components/MessageResponse.tsx` 与 `tools/BashTool/BashToolResultMessage.tsx` 独立组织输出 | `exec_cell/render.rs` 的 Exploring / Explored、加粗动词、退出状态色、缩进输出与省略行 | 工具名、目标和结果分别控制强度，保持 EasyCode 的分组边界和可信状态。仅使用当前能证明的输出信息 |
| 正式答复边界 | 助手块的上间距分隔前后内容 | `history_cell/separators.rs` 的 FinalMessageSeparator 支持带标签的界线 | 有过程的明确答复用至多一行短标题分隔，短问答不堆装饰，不估算耗时或编造完成状态 |
| Markdown | `utils/markdown.ts` 62–130，引用栏、分级标题、可选高亮和纯文本降级 | `markdown_render.rs` 的标题、强调、链接与语法着色分层 | 用终端属性和层级标记表达标题，扩充现有有界词法器，保留受控 SGR 与源码映射 |

补充核对 Claude 的 `components/shell/OutputLine.tsx`、`components/messages/CollapsedReadSearchContent.tsx` 和 Codex `exec_cell/render.rs` 的 `output_lines` 与读取分组。两者都保留有用片段或对象，Codex 也给非零退出独立信号。只留字节数会丢掉编译器路径等最有用的短输出。EasyCode 在已有授权预览里保留可证明的片段，不执行输出中的 ANSI 或链接。

### D2 · 从可信消息取得展示分类

增加 `domain.AssistantPresentation` 闭集值，零值 `Neutral`、`Progress`、`Answer`。只读含义分别为无阶段、显式过程说明、显式答复。值名与各家 wire 枚举解耦。`Answer` 在界面上表示模型给出的答复，不证明轮已完成、检查通过或内容已验证，Stop 继续、修正、拒绝与取消仍由各自事实展示。

| 来源 | 分类与投影 |
| --- | --- |
| Responses 已有 assistant message，原生 phase 恰为 `commentary` 或 `final_answer` | 在 `internal/provider/openai/transcript.go` 逐 item 映射为 Progress 或 Answer。只对现有非空可见文本生效，多个 text part 沿用该 item 的既有拼接和位置 |
| 原生阶段缺失、未知或其他合法值 | Neutral。沿用现有 Provider 入口验证，不能借此接受原本非法的 wire，不能将其他产品支持的阶段擅自加入 EasyCode |
| Anthropic 可见 text block | 在 `internal/provider/anthropic/transcript.go` 显式给 Neutral。同批有工具、处于末条或语气像结论都不改变分类 |
| 实时 `AssistantTextDeltaPayload` | 无可信阶段，按中性正文即时显示。只有通过正式投影取得分类后才更新该消息 |
| reasoning、用户、调用、Hook、压缩、上下文和其他来源 | 独立类型，禁止设置非零分类。真实推理沿用现有 reasoning 契约 |

**传递路径**

1. 扩展唯一的 `domain.NewTranscriptAssistant` 和 `domain.TranscriptItem`，更新所有构造点、值拷贝和 `Validate`。分类非零仅允许助手项。原始 phase、Provider ID、signature、redacted、encrypted 和未知扩展继续封闭在原边界。展示值不经过 `SemanticHistoryView` 或 `history.go` 的计划提取逻辑，选择会话时的预览继续遵守 `session/preview`，不显示分类或原始阶段。
2. `internal/app/transcript_projection.go` 保存同一已提交 item，`transcript_queries.go` 的 `transcriptListItem` 将分类传给当前 `protocol.TranscriptListItem`。主线和 Ctrl+O 使用同一来源。当前内部列表对象只编码非零的展示分类值，缺省为 Neutral，构造、严格解码和校验一致，拒绝未知枚举、显式 null、原始 phase 字段和其他 kind 的非零分类。保留单一当前结构，不新增 reader 或迁移。正文页按已有 cursor 回连列表元数据，不复制正文或向正文页另加分类。
3. `internal/tui/transcript_state.go` 构建 `transcriptMessage` 时传值，`transcript_range.go` 的长文窗口与 `transcript_browser_view.go`、`transcript_markdown_detail.go` 的详情沿用同一来源。活动流采用默认值。不能通过内容匹配、调用相邻性、最后一条、语言或 Markdown 标题推测分类。不要扩充 `SampleCommitPayload`、`TextPresentation` 或实时文本事件。
4. 先保持临时文本可读，在现有交接点按 `TextPresentation.Locate` 和真实 cursor 替换。连续 delta 对应多个原生消息时分别着色，正文完全相同也据位置切分。缺乏精确证明时沿用现有定位提示与正式投影，禁止猜测。无保存、失败或不确定仍保留相应标记。晚到旧页不能覆盖新挂载或当前选择。
5. 视觉分类不参与原生持久化、模型续写、请求序列化、摘要、Hook、headless、Session、日志或 fingerprint。恢复和压缩后只对仍在可见范围内的原生项重新投影。改动跨 domain / protocol，必须验证同一历史的连续与恢复路径请求及投影等价。

### D3 · 一套可降级的视觉规则

沿用 `internal/app/app.go` 的 `markdownColorEnabled` 判定，输出为 TTY、`TERM` 不是 `dumb` 且 `NO_COLOR` 值为空时启用受控 SGR。审批、主线、活动区、详情和 Markdown 使用同一份传入能力。关闭颜色时不输出颜色、粗斜体、反显、下划线等样式控制。终端自身的光标与模式控制仍只由原输出边界负责。

由 TUI 实例持有能力，以私有角色常量和纯函数将语义转换为有限样式。沿用终端默认前景和 ANSI 基础色，避免把深色主题的固定 RGB 或大面积反显套到浅色主题上。字高由终端网格决定，层级由短标签、字重、间距和对比形成。下表是默认映射，颜色仅作辅助。

| 元素 | 有色 | 关闭样式或单列符号不可用 |
| --- | --- | --- |
| 用户 | 青色粗体 `›`，首行强调，后续正常高对比。撤去当前整段反显 | `>` 与悬挂缩进 |
| 普通助手 | `●` 和默认前景，段落自然连续 | `*`，不加臆测的 Answer |
| Progress | 蓝或青色 `·`（Progress），说明文字次级，长文维持正常可读对比 | `~`，详情标 Progress |
| Answer | 青色粗体 `● Answer`，正文默认前景，Markdown 自管层级 | `* Answer`，极窄用 `=` |
| 活动推理 | `∴ Thinking` 或来源相符的 Reasoning，次要色、斜体，随附已有详情提示 | `? Thinking` 或 `? Reasoning`，保留保存状态 |
| 工具 | `◆`，名称粗体，参数正常，未决点弱化，成功点绿色 | `+`，保留动词和结果 |
| 结果 | 次级 `└`，内容在工具正文列内再缩进两列，重要数值正常对比 | `-`，续行与内容对齐 |
| 拒绝、取消、超时 | 黄色 `!`，状态词和可操作原因保持正常对比 | `! Declined`、`! Cancelled`、`! Timed out` |
| 非零退出、失败、冲突、不确定 | 红色 `!`、加粗对应状态和必要数字。未知结果突出 `Outcome uncertain` | `! Exit 2`、`! Failed`、`! Conflict`、`! Outcome uncertain` |
| Hook、检查、任务、边界及系统错误 | 保留各自来源与可信状态，原因优先 | 保留来源名和状态词，不能冒充助手正文 |

标记区通常两列。只使用实际占一列的符号，回退 ASCII 仍占相同列宽。不为每段过程加独立标题。主线用固定栏和正文强度区分，明确答复在足够宽的正文区用同行 Answer 前缀和悬挂缩进。窄屏缩为两列。Ctrl+O 列表和详情用完整阶段词，保持一项一行，按显示列截断，保留选择符。无色 ASCII 栏中，`~` 为过程说明，`=` 为明确答复，`*` 为普通回复。字形与 SGR 变更不改变相同尺寸的断行。用户输入的 `~ Progress`、`Thinking` 或 ANSI 序列永远只按原来源展示。

**80×24 的普通主线，显式阶段且真实工具结果已到达**

```text
› 请写一个 C++ 排序示例并检查能否编译
· 先检查工作目录。
◆ Searched once  *.cpp
◆ Write  demo.cpp
  └ Created demo.cpp
◆ Shell  command -v c++  · Allowed once · exit 0
  └ /usr/bin/c++
! Shell  Declined · c++ demo.cpp -o demo && ./demo
● Answer  已创建 demo.cpp。编译命令被拒绝，未验证运行结果。
          ## 实现
            void sort(int* a, int n) {
                // 比较相邻元素
            }

─────────────────────────────────────────────────────────
❯ Send a follow-up…
```

**28×10 的无色会话节选，实际显示行数按编辑区余量裁定**

```text
> 写个 C++ 示例
~ 先检查工作目录。
+ Searched once
! Shell Declined
  c++ demo.cpp -o demo
= 文件已创建，未编译。
  可在本地手动验证。
```

这些标签仅为展示副本。两例都没有推理来源。另一个确有推理的样本在活动位置显示 `∴ Thinking · Ctrl+O to inspect`，进入详情后按来源显示 `Anthropic thinking` 或 `OpenAI summary`。推理活动结束与保存按 `tui/reasoning-transcript` 收口。示意只画关键信息，原有编辑器与状态栏按实际预算保留。

### D4 · 组织消息组、折行和定位

1. 保持提交顺序，用标记、字重和同行前缀分隔，避免每个阶段占一整行。消息组之间不额外生成空白锚点。首屏与跨页共用现有物理行到来源的一一映射，保持 `visibleRange`、`setTop`、`holdScreen` 和终端命中范围一致。
2. 阶段前缀只随首行出现，续行补相同列宽，长文片段使用短标记。缓存条目的来源键保持稳定，分类影响布局宽度时只重排该条目。聚合组保留首尾 cursor 和原 invocation，结果缩短后优先定位同一调用、同类子行，找不到再提示并回到所属工具。装饰不增加未读或滚动位置。工作阶段复用 `chat_space.go` 原有一行，不能推测进度或与推理重复。
3. 先按终端显示列扣除标记、工具结果缩进、标题前缀和列表内部缩进，再折正文。表格按剩余宽度决定是否降为字段。不要对带 SGR 的字符串按 rune 或字节切片。宽字素、组合字符、emoji 沿用安全布局。极窄依次撤去装饰、子缩进和长标签，在单列正文无法并排时状态词与正文分行。可见错误原因优先于长目标和快捷键尾注。
4. `markdown_view.go` 的普通行、`rangeText`、缺页摘录、流式尾文、详情和工具行共用源角色策略。基于已净化的文本与有界样式片段生成行，每一行闭合 SGR。内联代码和词法 token 优先于外层弱化，粗体和标题组合，片段结束恢复父样式。避免把二次包装的 ANSI 串交给原文解析器。用户输入、工具数据、错误和审批内容不进入助手 Markdown。
5. 继续用现有 grapheme、源码映射与 `rawWindow`。切换 `r` 还原安全的原文，标签在正文外，未闭合正文和不完整页遵循已有语义。无新 I/O 或整段预取。颜色改变只更新呈现，宽度改变只重排现有布局。阶段改变复用解析树和 token，缓存布局键要覆盖会影响布局的分类与属性。预算统计新前缀、SGR、行、锚点和临时共存成本。
6. 保留 50 项主线窗口、单页 64 KiB 和主线、详情、回顾共享的最多四页。阅读态收到新阶段、新工具终态、组拆分或缩放，按同一来源重新定位，锚点淘汰沿用明确提示。跟随态保持最新，装饰本身不触发回底或新内容提醒。主线 body、问题提示、最新入口、鼠标命中区和插入点使用相同布局行数。审批抢占时撤销背景交互，返回后按有效来源恢复。

### D5 · 工具活动的最小有用信息

`tool_presenter.go` 先按已经验证的 `ToolActivityPayload`、工具结果注记、保存状态、检查和审批事实确定语义，再按宽度输出。主线和 Ctrl+O 列表共用状态词、名称和失败优先级，详情保留原始可读证据。对来自工具的文本只做安全显示，不匹配 `Exec outcome`、`stdout`、`denied` 等字串来推断语义、提取结果或删除行。

| 情形 | 主线 | 保留的事实 |
| --- | --- | --- |
| 相邻正常 Read / Glob / Grep | `Read 1 file`、`Searched once`、`Read 2 files · 3 searches`。单次可附有界目标或搜索模式。不输出零项 | 规范相对路径去重、搜索按调用计数。不同问题、助手正文、审批、检查、异常、保存告警和其他活动均断组。跨页继续提示，详情逐调用可选 |
| Write / Patch | 强调动作与相对目标，下一行保留有界安全变更摘要 | 示例中的 Created 来自可用变更摘要。只显示有依据的创建或覆盖语义。候选、已接纳、真实终态和事后检查分别说明，保留 summary-only 告知 |
| 等待、运行、已准许 | `Shell`、命令摘要、`Waiting` 或 `Running`，当前轮可附 `Allowed once`。有 recent 时最多三行 | 决定不替代执行。成功用已提交事实，Running 不能从 Waiting 或批准推断 |
| Shell 已结束 | success / ok 仅说明进程收尾，已知 exit 0 才是正常退出。已知非零用 `! Exit 2` 等明确数字，所有列表、主线和审批结果一致 | 不确定、取消、超时、拒绝与失败优先于退出数字，等待或未实际执行不能推断 exit 0。无输出不加空结果头 |
| 拒绝、失败、非零、冲突、超时、取消或不确定 | 状态词与原因靠前。能由已知类型和码明确翻译的拒绝只显示一次 `Declined`，未知码保留安全码及可用原因 | 不把拒绝画成执行失败，不为未知或未执行补 exit 0。检查失败与原始工具结果分开。用户反馈仍在原详情边界内 |
| ReadArtifact、Skill、Question、TaskProgress | 独立名称、对象和既有专用结果摘要 | 保存输出的读取不增加工作区计数，回答与任务保持已提交冻结顺序。Hook、压缩、外部来源沿用专属标识 |

- 宽屏顺序为动作、目标、结果，放不下时状态移到长目标前。普通命令摘要最多 160 个码点且最多两行，按字素截断后明确省略，审批正文不走此限制。预览最多三行，省略提示和重要风险另计。保留已有预览的截断提示及可用头尾，缺少尾部证据不得用前缀冒充完整尾部。长目标与提示同样折行，严禁渲染后在右边界追加溢出的 `↑ more` 或 `Ctrl+O`。
- `internal/tui/transcript_live.go` 与 `transcript_state.go` 在活动转终态和查询回填时保留现有可用结果注记。`TranscriptResultNotes`、`Truncated`、保存范围和本地折叠独立表达，查询有而临时活动尚无的注记只在取得后展示。`Ctrl+O` 指向现有详情，只有有权读取的当前来源才提供保存流分页。不存在、损坏或仅保存部分内容时显示真实限制并保留已有预览，不隐式取回数据。
- 结果确定后，先用类型化事实选状态。只对已知未截断的短执行预览做纯展示去页眉。按 `internal/tool/exec_output.go` 和 `process_execution.go` 规定的固定外框、双流已知字节数、退出码和精确边界校验整份现有预览，完全吻合才显示对应的可见正文。不能搜索分隔词拆流，不能从文本推断状态或控制工具。单流保留有效输出，双流区分并优先保留 stderr。输出中夹带相同页眉仍按正文处理。长输出在三行预算内保留可用首尾并标省略。
- 实时与查询的 `ResultPreview` / `Preview` 可能只有 4096 字节前缀。不能证明分界时只展示已有安全预览片段或统计与详情入口，不能冒充完整双流。异常保留有用诊断。拒绝反馈不从模型预览再次外显。原始预览与保存范围在详情按原权限读取。
- `tool_presenter.go` 当前只检查首项能否分组。每个成员都须检查真实状态和遗漏提示，不能把只有查询才携带的 `CoverageIncomplete` 当作实时已知。由 `transcript_state.go` 将查询注记带到主线，保留终态刷新，避免因分组吞掉检查和保存限制。

### D6 · 推理和 Markdown 的细节

**推理**

`reasoning.go` 保留真实来源、可读性、保存状态和活动优先级。正在推理只占原有提示位置，审批、工具、问卷与停止优先。块完成可等待保存，已保存退出主线，失败或不确定保持真实提示。Ctrl+O 内的推理标签用弱化斜体，正文按原规则缩进，代码和错误保证可读。unavailable 无正文和阅读动作。阶段和文字内容均不得触发推理提示。

**标题与代码**

- 在 `markdown_layout.go` 依据 AST heading level 设置层级。各级都保留紧凑的 `#` 等级前缀，H1 加粗和下划线，H2 加粗与强调色，H3–H6 加粗，窄到影响正文时收为短等级标记。无色以相同前缀标明级别，前缀映射回标题源位置。行内代码用青色，链接保持可读目标，引用栏弱化。代码用固定缩进、保留空白，围栏语言可在有空间时显示短的规范语言名，不回显任意 info 元数据。
- `markdown_highlight.go` 的语言识别只看首个 info 字段，大小写归一，`c` 进入 C，`cpp`、`c++`、`cxx`、`cc` 进入 C++，未知语言走现有纯文本。`markdown_highlight_languages.go` 复用基础扫描步骤，根据语言分派关键字和前缀。关键字洋红，字符串与字符绿色，数字青色，注释次级，预处理指令黄，普通标识符和标点保持正文前景。保证数字与字符串、注释与操作符实际有不同类别。
- 以 `#include <vector>`、`std::vector<int>`、`for`、`bool`、`true`、字符转义、十六进制及后缀、`//`、`/*…*/` 和中文注释作为代表。识别行首空白后的预处理指令与续行、常见编码前缀和 C++ 原始字符串。原始串先验证不超过 16 字节的合法定界符，再有界匹配闭合序列，内部引号、注释符和换行不串色。按词法着色，不计算宏、类型或模板含义。
- 继续按既有 `128 × (n + 1)` 步骤计费，包含 lookahead、定界符比较、状态转换与发射。单块输入至多 256 KiB，嵌套栈不超过 64，scratch 至多 16 KiB，token 与解析节点共用 32768 上限，派生数据含临时共存计入 2 MiB。无全局可变表、回溯正则、外部依赖或后台任务。token 连续、无重叠、UTF-8 边界合法，重连逐字节一致。
- 关闭颜色时不启动高亮。未闭围栏遵循原有流式收口，不完整正文页只给安全原文。识别失败或超预算时丢弃未完成样式、明确说明并保留可读代码。未知语言纯文本无需报错。按来源、内容和语言复用成功及失败结果，resize、切换原文、展示阶段变化和重复 View 不重扫。淘汰释放关联内容。

### D7 · 验收基准

| 场景 | 核对点 |
| --- | --- |
| 108×16 与 80×24，同轮含过程、搜索、Write、Shell 成功和拒绝、H2 与 C++、答复 | 能指出用户、过程、异常和结论。无假推理、零计数、重复拒绝或整段反显。命令和结果边界清楚 |
| 相同内容分别用深色、浅色、非空 NO_COLOR 和纯键盘终端 | 主要状态在无色下仍可辨。正常色模式确有不同的受控样式，去样式后的折行、锚点和输入位置稳定，无串色 |
| 40×12、28×10、极窄，中文路径、组合字符、emoji、长错误和多行代码 | 优先正文和异常，不越界、不截坏字素，标题有所属正文。编辑器、提示、滚轮和回到底部入口位置正确 |
| 有真实推理的 Anthropic 与 OpenAI，缺少阶段的正文，重复同文，Stop 续答 | 推理与阶段不混淆，原顺序、可读性和提交状态正确，无私有值进入语义消费者 |
| 流式切块、跨 64 KiB 页、阅读中提交、审批抢占、resize、Ctrl+O / r、恢复 | 无闪白、跳底、正文重复或重算整个历史。来源可定位，页面预算不变，重放外观一致 |
| 终态前后视图及原生请求对照 | 只比较应等价的已提交事实，临时审批标记不伪造为持久信息。原生顺序、canonical bytes、fingerprint 和工具副作用不变 |

## Risks / Trade-offs

- [流式尚无阶段] → 先正常显示，取得正式投影后按位置补齐标签。避免为了抢先着色改动流和提交协议。
- [主题与字体差异] → 依赖默认正文、文字标签和单列回退，不让颜色或斜体承担唯一语义。实机检查浅色、深色和无色。
- [装饰或颜色扰动滚动] → 指示符附着已有来源，预算不足先撤装饰。限制重新布局范围，先核对原始位置，再检查外观。
- [工具摘要过度精简] → 以异常和遗漏类别为优先，保留可见入口和真实详情。无需自动获取新的正文或保存流。
- [旧设计覆盖新契约] → 已同步的布局和回翻作为共同基线。新增层级条款独立命名，不重复替换前一变更的完整布局要求。

## Migration Plan

先完成只读投影和等价验证，再接入角色、工具、Markdown 与历史布局，最后对照片段和实机测试。与审批变更按先审批后主线的顺序合验，后者可独立处理没有审批标记的活动。回退时成组撤回构造、查询及消费者的分类变更，无需迁移 Session。复用既有质量门和 PTY 场景，默认脚本预算净增为零。
