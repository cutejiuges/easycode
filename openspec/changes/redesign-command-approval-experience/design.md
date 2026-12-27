## Context

复盘一组连续调用时，第一次申请查找编译器，获准后退出码为 0。随后提出编译并运行的另一条命令，申请、调用和候选指纹均已变化，最终被拒，未启动第二条命令。这能解释当次“按 Yes 又回到同一框”的体验，不能排除同一请求投递失败或界面重复的其他路径。验收分别覆盖这三种情况。下文使用合成示例，不保存现场会话或凭据。

当前实现有三个断点。

- `internal/tui/chat_view.go` 在 `focusApproval` 直接返回弹层，完全盖住工具主线。`command_approval.go` 的 `Command 1-1 of 1` 统计折行，单行时与请求次数极易混淆。标题总是 Waiting，边框的横线与正文内边距差两列，格式化宽度与 rune 截断也无法处理宽字素。
- `internal/tui/approval.go` 的布尔值只表示已按确认，`model.go` 在失败时只把原因写到可能被遮住的摘要。`chat_events.go` 处理请求和解决，尚无跨两次确认的上下文。
- `internal/runtime/session.go` 的 `ResolveApproval` 成功只对应 `agent_loop_command.go` 的 accepted / resolving。`exclusive.go` 在决定提交后才发 resolved，拒绝先提交拒绝结果，允许还要过独立的执行入口。UI 必须允许这些事件先于异步回调到达。

## Goals / Non-Goals

**目标**

- 首屏回答三个问题。上次决定到了哪一步，本次会执行什么，当前选项授予多大权限。
- 各次审批有清晰边界，重复输入只影响原焦点。错误可见、取消可达，任何时候都没有隐含批准。
- 保持回翻和详情的阅读位置，宽屏有上下文，窄屏能读全命令，极小尺寸明确暂停决定。

**非目标**

- 不合并不同命令，不识别所谓安全前缀，不自动重试，不提供本轮、目录或会话级命令放行。沿用 `tool/approval` 与 `tool/command-execution`。
- 不新增事件、审批队列、Shell 解析器、解释模型或跨会话决定记录。不改文件审批、问卷、Hook 信任和 headless 的决策流程。

## Decisions

### D1 · 参考实现与取舍

只读对照相邻检出版本。Claude Code 路径相对 `../claude-code-sourcemap/restored-src/src`（2.1.88，`a8a678c`），Codex 路径相对 `../codex/codex-rs/tui/src`（`f8cc658d46`）。路径定位行为，不依赖其实现。

| 参考位置 | 实际处理 | EasyCode 选择 |
| --- | --- | --- |
| Claude `components/permissions/PermissionDialog.tsx`、`BashPermissionRequest/BashPermissionRequest.tsx`（同一 permissions 目录，435–475） | 权限色顶线与标题，完整命令和弱化说明在选择器前，跟随焦点提示可用操作 | 保留会话尾部，顶线隔开审批，命令最高对比，提示随焦点切换，去掉四边封闭大框 |
| Claude `components/permissions/BashPermissionRequest/bashToolUseOptions.tsx`、`BashPermissionRequest.tsx` 的 `onSelect` | 根据建议生成有范围的选项，部分选择支持 Tab 附言 | 各项写明后果，只消费内核有序决策。EasyCode 只有拒绝允许附言，沿用默认 No 和 Esc 中断 |
| Codex `bottom_pane/approval_overlay.rs` 的 `dismiss_resolved_request`、`advance_queue`、命令头与 `available_decisions` | 依据请求身份更新，原因和带命令提示符的内容分层，选项受能力限制。切队时的等待绘制标志有 Permissions 条件 | 借鉴身份校验和展示后激活。EasyCode 为串行单请求，不复制队列，把展示约束显式用于每次 Exec |
| Codex `history_cell/approvals.rs`、`exec_cell/render.rs` | 历史区明确标识本次许可与命令片段，运行和结果另有状态 | 上一次决定和真实结果分栏理解，在同一工具行就地更新。新请求出现时即使上一帧被合并也仍能辨认 |
| Codex `bottom_pane/approval_overlay/clipping_tests.rs`、`app/event_dispatch.rs` 的 FullScreenApprovalRequest | 裁剪时给完整阅读入口，展开使用原始请求 | Ctrl+G 在审批内查看原请求，独立于普通聊天的同键会话详情 |
| Codex `activation_key_guard.rs`、`bottom_pane/mod.rs` 与 Claude `hooks/toolPermission/handlers/interactiveHandler.ts` | Codex 为视图切换区分报告重复和普通按下。Claude 的短暂保护针对分类器交互 | 仅跨焦点保护连续回车，不给每次改选增加等待，不移植自动批准 |

### D2 · 按本轮次序和真实身份组织信息

1. 请求仍经 `DecodeToolApprovalRequested` 和现有 turn、焦点互斥检查。只在本挂载、本轮接纳全新 `process.exec` 请求时递增从 1 开始的显示序号。文件授权、策略自动决定、重绘、滚动、投递失败及重试不计数。序号不参与决定、持久化或幂等判断。
2. `internal/runtime/tool_scheduler.go` 在调度前按整组发送 ready。正常交互按 invocation 关联当前轮的待审 Shell，不能取最后一条工具。`internal/tui/transcript_live.go` 中的活动与关闭事实可校验所属调用，不依赖当前可见的 50 项。ready 可携带改写前内容，只有当前审批请求提供授权目标。当前审批持有该不可变请求。使用挂载作用域、turn、request、invocation 和 fingerprint 关联决定。请求展示所用的命令、目录、超时、改写、原因和有序选项必须同源。重入时若完整当前请求相同则保持选项、滚动、反馈和锁定，既不新增槽也不重发。当前未解决时收到不同请求、同 ID 字段冲突、无效集合或无从验证的当前身份，一律冻结并定向停止所属轮，禁止以覆盖当前框来排队。
3. 上一次审批只保留本轮最近一个已解决 Exec 的身份、序号、最多两行且不超过 160 个码点的安全命令摘要、决定及已证实的工具状态。只从当前请求与同一 invocation 的已验证活动取值，上一项的命令片段不能借用当前命令。重复收到最近已解决请求不得重新打开。更早的陈旧请求依赖现有有序事件流及所属工具的活动身份拒绝，缺少有效待审工具依据时失败关闭，不建无限去重表。过期挂载和已结束轮的消息按现有 scope 隔离。
4. 上次决定摘要和授权标记属于当前轮的临时展示。回到主线在对应 Shell 活动原处合并决定，工具进度和终态仍以现有投影为准。刷新时仅按同一工具身份保留标记，随项逐出。上次决定摘要单独有界，轮结束或换绑清空。恢复的历史只显示已有事实，不从成功或 `ExecutionAdmitted` 反推用户曾选 Yes。
5. 即使两条命令文本完全相同，新请求和新调用仍显示新序号、默认 No。界面不根据时间、命令相似度或指纹相等去重，也不为两条命令推断依赖关系。

### D3 · 视觉与空间分配

下面是 108×16 下第二次审批示意。确认区底部对齐。上部只取本轮已可见的上下文，跳过尚未执行的后续 ready 项和重复的上一项。首条审批没有 Previous 行。翻阅历史、帮助或详情时保留上次决定，不抽取背景内容。

```text
  ◆ Write  demo.cpp
    └ Created
  · Checking the compiler

── Shell approval #2 · Waiting ─────────────────────────────────────────────
  Previous #1  command -v c++    Allowed once · exit 0
  Run this command?
  $ c++ demo.cpp -o demo && ./demo
  In .  ·  120000 ms  ·  Foreground  ·  Workspace writes  ·  No network
  Detached processes may survive.  Output limits in details.

    Yes, allow once
  › No, decline this command
    Abort turn
  ↑↓ choose   Enter decide   Tab add feedback   Ctrl+G review   Esc interrupt
```

- 顶线和标题使用警示色与粗体，`#n`、当前选择的 `›` 和选项文字有高对比。命令用默认前景，`$` 和每行续接位置由界面生成。说明用次要色，风险、改写和错误始终可读。成功色只给已确认的事实，禁止用绿色暗示推荐 Yes。无色保留符号、缩进和文字。
- 布局按实际可用列计算，复用字素和终端 cell 度量。先预留工作模式强制提示、标题、上次决定短提示、目录和超时、安全摘要、改写警告、三项选择、状态或错误、按键以及至少一行命令，再分配其余空间给命令和上下文。长命令优先于装饰和无关历史。使用全宽顶线和有限内距，超宽屏命令正文可用到 120 列，剩余右侧留空。相同布局结果驱动 View、翻页和输入使能。
- 当前命令取最终有效 `Command`，原样保存，显示副本按现有安全路径显式显示控制字符、双向控制与制表符，保留真实换行和缩进。每个物理行有独立命令栏，用户内容无法冒充选项、上次决定或状态。命令和原因按纯文本绘制，不执行 ANSI、Markdown、超链接或隐式 Shell 重写。不得额外展示工作区绝对路径、内部 ID、环境或原始错误。
- 命令从开头开始，真实换行与软折行有不同标记。多页才显示 `Lines 1–3/8`。PgUp/PgDn 只滚动当前区域。Ctrl+G 切至同一审批内的只读全览，保留标题、区间和按键提示，展示完整相对目录、超时、有效命令和 `Reason`（含额度与改写来源）。再次 Ctrl+G 返回原选择、反馈和独立阅读位置。全览可用上下、Home/End、翻页和正文滚轮，不可提交。非反馈态 Esc 或 Ctrl+C 仍中断。
- 固定区放不下相对目录时明确省略并提示 `Ctrl+G review path`，全览连续呈现完整目录前禁用 Yes。以已写出的源区间跟踪目录连续前缀，快速跳尾不算呈现了中段。改写请求固定 `Input changed` 与来源说明，最终有效输入作为审查对象，沿用最小 32×18 限制。
- 滚动只改变当前页，重排以当前段首可见源字素位置重新定位。按请求和宽度缓存有界折行索引，命令至多 64 KiB，原因至多 1024 字节，反馈至多 16 KiB。窗口变化不复制全部会话或丢弃反馈。

**窄屏样例**

40×12 的普通请求可去掉历史和顶线，选项保持纵向，第二次审批仍可查看上次决定。下例的命令恰好单页。

```text
Shell #2 · Waiting
Prev #1 · Allowed once · exit 0
$ c++ demo.cpp -o demo && ./demo
In . · 120000 ms · Foreground
Workspace writes · No network
Detached processes may survive
  Yes, allow once
› No
  Abort turn
↑↓ choose · Enter decide · Tab feedback
Ctrl+G review · Esc interrupt
```

80×24 优先保留上下文和完整选择文案。28×10 在无改写且单页可容纳时可用横排选择，实际列数不足则退回尺寸保护。示例如下。

```text
Shell #2 · Waiting
Prev #1 Allowed once exit 0
$ ./demo
In . · 120000 ms
Foreground · Workspace write
No network · Detached
processes may survive
 Yes once  › No  Abort turn
↑↓ Enter · Tab · ^G info
Esc stop
```

风险、当前对象、决策、范围、上次决定短提示或当前错误仍放不下时显示 `Resize to review · Esc stop`，保持当前状态，禁止提交。更小时优先保留 `Resize` 和能容纳的退出提示。没有硬编码的小窗假宽度。尺寸恢复后重新显示并激活，禁止补发之前的 Enter。

### D4 · 决定状态与回执

在现有私有 `approvalOverlay` 内将命令提交状态和选择、编辑、阅读位置分开。投递结果由 `Model.operation` 回送类型化私有消息，捕获请求身份及本次 operation handle，工作线程不写界面。沿用 `operationHandle.revoke` 和宿主唯一 cleanup owner，不加后台定时器。

| 输入或事实 | 可见状态 | 允许的下一步 |
| --- | --- | --- |
| 有效新请求 | `Waiting`，第 n 次，无反馈，焦点 No | 读命令、选项、拒绝反馈、停止 |
| 在已显示的可操作帧确认一次 | `Submitting · Allow once`、`Decline` 或 `Abort turn`，选择冻结 | 立即锁定并发出一次请求。重复按键与旧鼠标事件不能提交 |
| `ResolveApproval` 返回 nil，当前请求仍未解决 | `Received · Awaiting confirmation` | 保持锁定，可定向停止。没有“命令已执行”或成功图标 |
| 明确未调用宿主方法，如本次 operation 未获接纳且当前挂载仍活动 | `Not sent · Choose again`，原因留在审批区，重置为 No | 保留当前拒绝草稿，重画后明确重选，可重试一次新的投递。缺少可用宿主则显示 unavailable 并只允许停止 |
| 已调用方法却返回错误，无法证明决定未接收 | `Decision unconfirmed · Esc stop` | 持续显示安全原因并锁定，等待匹配解决、终态或用户中断。禁止重试或用消息文本分类 |
| 匹配 resolved 先到或后到 | 关闭决定区，原 Shell 行显示 `Allowed once`、`Declined` 或 `Aborted` | 撤销句柄，忽略迟到回调。中断也可能产生 abort，不冒称用户选择了某项 |
| 真正 started / progress / terminal | `Running`，随后呈现可信结果，或拒绝、失败、取消、不确定 | 保留工具原有顺序。terminal 先于本地回调也不回退状态，只有已知 exit code 才显示数值 |
| Esc 或 Ctrl+C，关闭、换绑、轮终态 | 定向停止时 `Stopping…`，退出时撤销当前持有者 | 停止提交失败须在当前层说明并允许再次停止。等实际终态再解锁新轮，新挂载拒绝旧回调 |

`internal/tui/operation.go` 的 refused 消息可证明未调用 work。进入 work 后的错误统一按未确认处理，不能根据 `context.Canceled` 或错误字串猜测接收时机。过期尝试、不同作用域和已解决旧请求的回执不得关闭当前审批。相同 request 身份但 turn、invocation、候选或可用决策冲突时保留当前证据并显示安全错误，冻结并定向停止。已在停止时不重复发送。权威 abort 可以覆盖尚未确定的选择。

**两条真实事件顺序**

- 允许时先有 resolved，再可能 started，最后 terminal。`Allowed once` 可以和 `Exit 2` 一起出现。`internal/tool/builtin/process_execution.go` 正常收尾时即使程序非零退出也会给 success / ok，只有 exit 0 表示命令正常退出。超时、异常、取消和不确定优先。审批和主线复用同一结果词。
- 拒绝或中断时 `exclusive.go` 经 `installResult`、`notifyToolResult` 先发工具 terminal，再发 resolved。活动表此时已经删除该项，在当前请求保留同 invocation 的结果，锁定等待解决，不能再次校验为“仍在 waiting”或重新开放按键。收到 resolved 后将两份事实合并移交上一项，忽略迟到回调。整轮先失败则按轮终态撤销，不补决定。请求本身是审批身份依据，ready 只交叉核对，不要求工具仍在可见列表。

### D5 · 实际展示和按键

- `chat_focus.go`、`chat_keys.go`、`chat_view.go` 使用同一个焦点与布局结果。普通审批中 ↑/←、↓/→ 在三项间循环，Enter 只确认已显示的选择。无字母、数字、鼠标单击或粘贴批准。Ctrl+G 只在非编辑、可审查时切换全览。滚轮按 `terminal_mouse.go` 已写出的正文矩形和当前代次逐行处理，不泄漏到背景。不启动后台补全或历史补读，关闭鼠标后键盘等价。
- No 上 Tab 进入独立拒绝反馈，表明随拒绝发送，显示字节数、插入位置和滚动窗口。复用 `composer.go` 字素移动、删除和排版，不接通召回、补全或队列。多行粘贴原子接纳，超过 16 KiB 整次拒绝并提示。提交去首尾空白。Enter 提交拒绝，Esc 返回选择保留反馈并显示有反馈，切 Yes 不发送，Ctrl+C 在任意态定向停止。
- 复用 `model_presentation.go` 已有首行标记及完整写入登记机制。为审批页使用与模型选择页互斥的本地呈现代次，跨挂载单调变化，仅在 Update 中生成。身份、更改选择、编辑内容、切页、几何、错误、交互锁定或焦点改变使旧代次失效。相同可操作画面可复用代次，无关进度不能持续阻塞选择。仅传内部代次，不把审批 ID 编入控制序列。
- 在 `StartupModel` 的最终按键分派前核对已写完的代次与当前批准条件。帧可合并时仅最后实际写完的一帧生效。被裁掉首行、短写、失焦、尺寸未测量、旧帧及被抢占时忽略决定键，保留停止。方向键可以更新待显示选择，紧接的 Enter 如未见新选择则被消费，不能排队到下一帧。在提示区给出 `Confirm after selection appears`，再次明确按下才能提交。新请求绝不沿用上次选择。
- 该确认与鼠标、颜色及真实光标能力解耦。`internal/app/session_picker.go` 在普通键盘模式也经 `ModelPageOutput` 输出，复用其登记，未启用 `WithTerminalFrames` 时仍可完成审批。具备终端帧时同步更新 `terminalGeometry` 的审批代次，清除旧按压、命中区和后台光标。`session_picker_view.go` 先挂已有 chat 帧标记，随后挂互斥的审批页标记，沿用 `modelPageWriter` 先取页标记再取 chat 标记的顺序。只在实际可见的完整审批首行上发布，保留现有末尾换行裁剪和错误时清零规则。两个标记在唯一输出边界移除，无色、纯键盘和正常退出不泄漏控制串。纯 Model 测试可直接验证选择逻辑，实际宿主展示保证必须经 StartupModel 和 writer 另验。
- 新帧写出后连续 Enter 仍可能误拒下一请求或误发草稿。Bubble Tea 此路径缺少可靠松键事件。在同一挂载实际提交命令决定后，对跨审批退出或重选的无修饰重复 Enter 使用一秒静默窗口。连续 Enter 顺延，其他明确导航、编辑或选择立即解除，停止优先。拦截时提示松开 Enter 或重新选择。使用归约时的单调时间，无定时器。此保护不能替代画面代次，不能作为批准依据。
- 被覆盖的 `Ctrl+O` 页、回翻锚点、草稿、选择和模式按现有挂载恢复。处理期间继续投影有效状态，不能恢复一份过时的全模型快照。审批期间不触发额外读页、磁盘、进程或 Provider 调用。

### D6 · 验收与变更衔接

| 检查 | 必须可观察的结果 |
| --- | --- |
| 查找工具获准并退出 0，短时间内申请编译 | 第二框是 #2，有上次允许一次和 exit 0，本次命令醒目且默认拒绝。拒绝后第二条无 started，第一条仅一次 |
| 同文新调用、同一活动请求重发、未解决时冲突 | 分别为全新决定、幂等保留、失败关闭。文件授权不计入命令编号 |
| 拒绝先到 terminal、允许后 exit 2、同批后续 ready | 拒绝不解锁或重报，非零退出不染绿，不将后续命令冒充当前命令 |
| 全览与反馈 | 长目录跳尾不能绕过中间页，滚轮不泄漏，超限粘贴完整拒绝，退出全览不确认 |
| 投递与 resolved 交换顺序，旧尝试回调晚到，停止时撤销 | 不闪回 Waiting，不把已接收标为成功，错误留在前景，不重复调用宿主 |
| 连续方向键与 Enter、双 Enter、帧合并、部分写入、失焦和 resize | 只有已展示选择可提交，迟到事件不跨轮，键盘降级可正常交互 |
| 108×16、80×24、40×12、28×10、极小屏、改写阈值上下 | 中英文、组合字素、换行、长路径和控制字符不越界。行号与审批次序分离，危险提示不被挤掉 |
| 从历史或详情抢占，随后回到原位置 | 按键不穿透，草稿和阅读锚点保持，工具终态与真实调用数相符 |

## Risks / Trade-offs

- [命令与说明争用高度] → 分页展示详细原因，保留风险摘要和改写来源。尺寸不足优先暂停决定。
- [确认过快被吞] → 仅拦截未展示的决定与跨交互重复 Enter，主动改选可立即操作。用真实 PTY 和 Ghostty 复验快慢两种输入。
- [失败原因不够细] → 现有宿主返回值不足以证明已调用后的接收状态。保留锁定和定向中断路径，禁止把未确认当成重新放行机会。
- [两项设计重复呈现] → 本项拥有确认区和临时决定标记，视觉变更复用 Shell 行并保留标记，不新增第二条活动。

## Migration Plan

先验证事件时序，再接入布局和实际帧，最后验收焦点与真实终端。基于当前已同步的聊天和回翻规格增量实施，回滚可整体撤回该交互及其接线，无持久化迁移。沿用既有测试和 smoke 场景，新增默认脚本预算为零。验收完成前不把示例画面记作产品实测。
