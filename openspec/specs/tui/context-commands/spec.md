# tui/context-commands Specification

## Purpose

定义贴近 Claude Code 的上下文查询、手动压缩与会话内 effort 交互，使用户理解当前窗口、启动约束、活动捕获和后续选择，指定摘要重点、取消操作并查看完整历史，同时保留现有 composer、队列、工具详情与 overlay 焦点。

## Requirements

### Requirement: Local context commands are distinct from user messages

TUI SHALL 在 composer 提交边界识别首行精确命令 `/context` 与 `/compact`，后者可带剩余正文作为保留重点；`/context` 带参数 MUST 本地拒绝。命令和其显示结果 MUST NOT 形成 Provider user_inputs 或普通用户 transcript。其他非精确匹配文本 SHALL 保持普通文本行为，不按子串猜测命令。拒绝时 MUST 保留草稿、光标和历史；接受后可加入本地 recall，不伪造持久化用户输入。

#### Scenario: Submit summary guidance
- **WHEN** 用户提交 `/compact 保留权限决策和未完成测试`
- **THEN** 文本作为摘要重点传递，TUI 不生成普通用户输入提交或普通 turn

#### Scenario: Preserve ordinary text
- **WHEN** 用户提交 `/compactness`、文件路径或正文中间包含 `/compact`
- **THEN** 按普通输入处理，不执行本地压缩

#### Scenario: Reject a busy operation without losing the draft
- **WHEN** 活动 turn、审批或已排队输入存在时提交 `/compact`
- **THEN** 显示安全英文 busy 提示，草稿/光标保持，且无压缩网络或 started fact

### Requirement: Compaction uses a concise main transcript and expandable history

进行中的压缩 SHALL 显示 `Compacting conversation` 状态，不输出普通 assistant delta。成功 SHALL 显示简短 `Conversation compacted` 边界与 Ctrl+O 历史提示；完整摘要默认折叠，只在历史/详情中展开。手动压缩本身 MUST NOT 自动发起普通回答；用户已排队的显式新输入可在清理和成功终态后继续。原始用户/assistant/tool 历史和工具详情 MUST 保持可访问，恢复后边界顺序一致，不重放 spinner 或伪造实时耗时。

#### Scenario: Complete without follow-up input
- **WHEN** 手动压缩成功且没有排队输入
- **THEN** 显示完成边界后等待输入，普通 Provider sample 调用次数不增加

#### Scenario: Inspect old details after resume
- **WHEN** 成功压缩并重启后用户通过 Ctrl+O 查看压缩前工具详情和摘要
- **THEN** 原条目关联/内容不变，摘要作为独立边界详情显示，不作为用户或 assistant 原消息

#### Scenario: Do not show a false completion
- **WHEN** 摘要失败、取消或完成提交尚未确定
- **THEN** 不显示成功边界，不收起为已完成摘要，旧历史仍可查看

### Requirement: Composer and cancellation remain responsive during compaction

压缩期间 SHALL 允许编辑草稿并有界排队新输入，排队输入不参与当前摘要。Ctrl+C SHALL 定向取消活动 CompactionID；Esc 在详情层先关闭详情，在普通输入层有 queued auto 时先取回，否则取消压缩。过期操作完成/取消事件 MUST NOT 清除新操作状态。普通失败或取消后 auto 输入 SHALL 返还，strict-next 保持现有顺序规则；正文和草稿不得静默丢弃。

#### Scenario: Queue and continue after success
- **WHEN** 压缩期间用户提交新输入，随后压缩成功
- **THEN** 输入在新窗口上按 FIFO 继续，旧摘要请求中没有该输入

#### Scenario: Recover queued input after cancellation
- **WHEN** 用户取消压缩且有 queued auto
- **THEN** auto 进入 returned tray，可取回编辑；取消清理前不自动启动新 turn

### Requirement: Context display preserves uncertainty and terminal constraints

`/context` SHALL 展示模型、有效窗口来源估算、配置容量、预留、安全余量及估算方法/质量；分类总量 MUST 与同一查询快照一致。unknown 或未配置窗口时不得显示伪造的可用百分比。窄屏、极小尺寸和无色终端 SHALL 提供可读降级，View MUST 无 I/O。Provider usage 和费用不得混同为当前窗口占用。

/context 和 /status SHALL 分别基于各自打开时的快照展示完整窗口 W、普通输出预留 R、安全余量 S 和配置有效时的精确输入上限 L = W − R − S。常驻行使用最新同口径状态，完整形态标明估算 E 与有效输入上限 L。E 只取普通已提交估算，可能包含非零的固定来源，不加草稿、排队、未提交工具结果或摘要。加载、观测失败、窗口未配置、估算未知和已知零 MUST 可区分。未知和未配置可同时出现，能确定的数值独立可读，缺少 E 或 L 不计算百分比。

展示 SHALL 按未缩写的数值比较。已知 E = 0 且 L 可用时显示 0% used，0 < E < L 时按 E / L 的百分比向下取整，小于 1% 或大于 99% 时分别标明 <1% used 或 >99% used。恰好等于 L 显示 at limit，预算仍为 within_limit。超过 L 显示 over limit，不得因取整误报或发生整数溢出。紧凑百分比也必须标明已用方向，不能只展示裸数字。接近边界时省略会产生误解的缩写数对。

/context SHALL 继续分别展示自动压缩状态、可用时的策略阈值或不可用原因。有效输入上限与自动压缩软阈值不可混用。状态行不得根据固定占用比例预测压缩、触发重试或声称有确定的服务端剩余额度。

#### Scenario: Display an unconfigured window
- **WHEN** 用户未配置 context window
- **THEN** 展示可用估算并标注窗口未配置，不猜测模型容量或绘制确定占用比例

#### Scenario: Render a narrow terminal
- **WHEN** 终端尺寸缩小或颜色被禁用
- **THEN** 空间允许时数值、estimated/unknown 状态和关键操作仍可辨认，极小尺寸优先保留能容纳的退出提示和可用的退出操作，不因重绘改变规划或执行外部操作

#### Scenario: Separate input pressure from automatic compaction
- **WHEN** W 为 100,000，R 为 8,000，S 为 2,000，压缩输出预留为 16,000，策略启用且当前估算为 66,000
- **THEN** 有效输入上限为 90,000，已用 73%，/context 单独给出 65,600 的策略阈值及实际状态。常驻行不承诺何时压缩

#### Scenario: Compare exact values around the limit
- **WHEN** L 为 90,000，E 依次为 0、1、89,999、90,000、90,001，或 E 和 L 接近无符号 64 位上界
- **THEN** 前五种分别表达 0% used、<1% used、>99% used、at limit 和 over limit。极大数仍按精确关系判断，不回绕或显示错误的 0% 与 100%

#### Scenario: Distinguish partial information from a failed observation
- **WHEN** E 已知但窗口未配置，或 E 未知且窗口已配置，或两者均缺失，或新的窗口观测失败
- **THEN** 依次保留估算并说明未配置、保留上限并说明未知、同时说明未知与未配置、按现有查询错误或窗口不可用语义清除旧数值。均不臆造百分比

### Requirement: Local cache inspection is concise and isolated from model input

TUI SHALL 在 composer 提交边界精确识别独立 /cache，不接受参数；/caches、正文中间的 /cache 或非命令文本 MUST 保持普通正文。合法命令 SHALL 只查询宿主缓存快照，不产生 user_inputs、turn 或网络。接受后可加入本地 recall，拒绝时保留草稿与光标。/context SHALL 增加当前缓存策略及 transport 的简短摘要；/cache SHALL 展示最近 durable 普通 sample、最近成功 turn 聚合、独立摘要、内容/策略变化和实际 transport 原因，不默认将长诊断插入聊天主线。

面板 SHALL 明确 process scope、restored_baseline、未观测、disabled、known zero 与 unknown，不显示原始 key、prompt、header、opaque reasoning 或绝对路径。Esc 关闭面板并恢复草稿，Ctrl+C 与审批/历史详情沿用既有优先级，查询中的迟到响应不得重新打开已关闭面板或覆盖新请求。固定尺寸、窄屏、小屏、无色与 hostile metadata SHALL 有有界可读展示；View 无 I/O 且不改变请求 fingerprint。

#### Scenario: Inspect cache during a running turn
- **WHEN** 用户提交 /cache 且普通任务活动中
- **THEN** 显示最近 committed 观测与活动状态，不取消任务、不启动新 turn

#### Scenario: Reject cache arguments without losing work
- **WHEN** 用户提交 /cache extra
- **THEN** 显示安全英文参数错误，草稿、光标和 Provider 调用次数保持

#### Scenario: Close before the response arrives
- **WHEN** 用户在查询返回前关闭面板，随后旧快照到达
- **THEN** 旧结果不重开面板，不覆盖新的 /context 或 /cache 查询状态

#### Scenario: Render unknown usage in a narrow terminal
- **WHEN** cache_write unknown 且窗口很窄
- **THEN** 仍可辨识 unknown、有效策略和关闭操作，不显示虚假的百分比

### Requirement: Context inspection explains frozen ordinary inference settings

`/context` SHALL 展示非敏感推理设置：Provider、启动冻结的 thinking 模式/manual budget、Anthropic display、summary 策略、普通输出上限及其 explicit/default/未设置来源；effort SHALL 展示当前操作捕获值、后续选定值、选择来源、阶段和生效边界。starting 不表示已有 durable TurnID 或真实发送，finishing 不表示清理已结束。活动窗口数值及捕获策略属于同一 committed 查询视图，idle 时展示下一操作将捕获的选择。用户选择、操作捕获、真实请求和返回观测 MUST 分开；省略项表示 provider default 或未发送，不伪造具体默认强度、不等于 disabled；OpenAI 无显式输出上限标记 server default/unknown。summarized 不表示必然有正文，omitted/空 thinking 不表示 reasoning usage 为零。

不可变启动字段 SHALL 由应用纯内存装配，effort 状态和动态窗口 SHALL 来自同一控制 owner 的内部查询快照，不从 UI 的乐观更新推断生效。内部事件 SHALL 使用唯一当前 typed payload 和严格 validator；headless 外部既有 context.snapshot 数值 shape MUST 通过显式安全投影保持不变。UI 不直接访问 Provider 或配置文件；查询/重绘无 I/O、不推进 revision、不改变请求、输入队列或设置。所有字段共用有界布局，普通/窄屏/极小尺寸/NO_COLOR 下仍可辨认有效状态和关闭操作，长设置按既有安全终端规则处理。

窗口数值只描述 ordinary committed context，不能当作正在进行的摘要输入、staging 或 usage。数值观测失败时 MUST 按既有规则报错，不显示与捕获/选定 profile 不符的旧数值；effort 快捷查询及合法选择保持独立可用。选择序号只用于隔离迟到观测，不显示成 Session/格式版本。

#### Scenario: Inspect adaptive settings
- **WHEN** 启动配置为 Anthropic adaptive/high、普通上限 16384 后打开 /context
- **THEN** 显示真实启动字段、选定 effort 和来源，活动提示与 Ctrl+O 阅读仍只反映实际返回内容

#### Scenario: Explain omitted settings honestly
- **WHEN** OpenAI 所有新增字段省略，或 effort 选择为 auto
- **THEN** 显示对应参数未发送、普通输出上限未知，不将其标成 medium、零或已关闭

#### Scenario: Query while a tool or summary is active
- **WHEN** high 任务或摘要活动中已接受 low，随后打开/关闭 context 面板
- **THEN** 当前设置仍显示 high，后续选择 low 明确待生效；窗口仍为同一 committed snapshot，原任务、队列、取消和焦点优先级保持

#### Scenario: Preserve external output contracts
- **WHEN** 配置主动推理并通过 stream-json 查询 context，或使用 text/json 输出
- **THEN** 既有外部 context.snapshot 和一次性输出的字段/版本不因内部设置展示扩张，推理正文和 opaque 哨兵不可见；effort 状态仅通过显式 effort 控制返回

已有 headless reasoning_output 字段 SHALL 按 provider/usage-accounting 返回 known/unknown 数值状态；字段结构/版本保持不等于计量语义仍为 not_applicable。TUI 设置展示不得承诺估算预算是已计费 usage 或配置值已被 endpoint 验证。

#### Scenario: Render a constrained terminal
- **WHEN** 窄屏、极小高度、NO_COLOR 或含 hostile metadata 的模型名下打开面板
- **THEN** 文本经过安全处理、有界裁剪，Esc 关闭仍可辨认，重绘不触发网络或配置读取

#### Scenario: Separate display choice from observed thinking
- **WHEN** display omitted 且 thinking_tokens 为 30，或 summarized 但响应没有可阅读正文
- **THEN** 配置、真实计量和 unavailable 各自准确展示，不推断零消耗、不制造正文，Ctrl+O 不改变请求

### Requirement: Local effort commands change only the next operation selection

TUI SHALL 在 composer 提交边界精确识别小写 `/effort`：无参数及 current/status 执行同一查询；原生 level 执行设置；auto/unset 执行同一字段省略选择；reset 恢复启动值；help/-h/--help 只显示静态用法。参数按 ASCII 大小写无关匹配归一化，除此以外的参数、多个参数或额外正文 MUST 本地拒绝，不能发送给模型。帮助不提交控制命令或改变设置，合法档位以权威查询为准。`/efforts`、正文中间的 `/effort` 和文件路径保持普通输入语义。

查询及设置成功的短反馈 SHALL 明确属于命令当时的快照，使用简短英文非模态反馈，不新增独占面板；显示当前操作捕获值、后续选择和 process scope，详细来源/额度/阶段留在既有 `/context`。合法设置经同一控制 owner 接收；关联 response 只表示 admission，匹配的权威 snapshot 到达后才安装数值和成功反馈，不能由调用返回值再更新一次。idle 说明供下一操作使用，busy 明确当前捕获值保持及下一回合/独立摘要生效；starting/finishing/cancel_requested 不得误报为实际发送或清理完成。auto/reset 必须可区分。

参数或设置拒绝 MUST 保留提交前完整草稿、字节光标、历史与队列；接受后可加入进程本地 recall，不能进入 Session、Provider history 或持久化用户回忆。只保留最近通知，状态最多两行、帮助最多六行；空间不足优先 composer。通知不拥有焦点，Esc/Ctrl+C 保持原有输入/取消规则；下一次显式编辑、提交或其他本地命令清除通知，流式/resize 不重复弹出。审批、问卷、Hook、详情和取消清理保持原优先级，不新增绕过 overlay 的通道。帮助不得把低 effort 解释成少测试或弱化质量门。

权威缓存 SHALL 按 selection_revision 排除较旧选择，局部通知/草稿 SHALL 另按 request/generation 与操作身份处理。过期回复不得清除新草稿、抢焦点、关闭新 overlay 或重现旧通知；已经接收的选择不因 UI 取消反馈而回滚。

#### Scenario: Set effort during ordinary streaming
- **WHEN** high 普通回合活动，用户提交 /effort low
- **THEN** 显示下一操作使用 low、当前仍为 high；不插入用户消息、不取消 stream、不重跑工具

#### Scenario: Preserve an invalid draft
- **WHEN** 用户提交 /effort high extra 或被当前冻结配置拒绝的 /effort max
- **THEN** 显示安全英文错误，原始草稿和光标可继续编辑，设置与 journal 不变

#### Scenario: Ignore a stale effort reply
- **WHEN** /effort 查询后用户已编辑新草稿、发起新 /context 或观察到较新选择，旧回复才到达
- **THEN** 不覆盖较新选择、草稿或通知，不抢占新面板；已接受选择仍由 owner 保留

#### Scenario: Keep literal text separate
- **WHEN** 用户输入 /efforts 或正文中间包含 /effort
- **THEN** 按既有普通文本路径处理，不改变 effort

#### Scenario: Keep query aliases and help local
- **WHEN** 用户分别提交 /effort current、/effort status、/effort unset 和 /effort --help
- **THEN** 前两者复用查询，unset 复用 auto；帮助只显示本地用法，零控制提交、网络和设置变化

#### Scenario: Preserve nonmodal keyboard priority
- **WHEN** effort 通知显示期间存在 queued 输入或活动 turn，用户按 Esc/Ctrl+C
- **THEN** 按原取回/取消优先级处理，不要求先关闭新面板；流式与 resize 不重开通知

#### Scenario: Do not undo an accepted choice after dismissing feedback
- **WHEN** low 已被 owner 接收，UI 反馈被取消，之后旧回执或新 Question overlay 到达
- **THEN** owner 仍保留 low，旧回执不清除新草稿或关闭 Question，下次查询能看见合法选择

#### Scenario: Separate observation errors from settings
- **WHEN** context 数值观测不可用，而 effort.query 仍返回合法选择
- **THEN** 快捷通知准确显示设置，/context 安全失败；不回滚选择、不展示旧 profile 数值

#### Scenario: Leave historical feedback intact while the live line moves on
- **WHEN** 命令反馈仍显示本次选择时所捕获的 high 和待生效的 low，期间工作已完成清理
- **THEN** 反馈明确属于当时的命令，常驻行可独立显示下次 low。保持原通知行数、清除时机与按键优先级，不重弹通知

### Requirement: Context shows the frozen project instruction list separately from estimates

交互聊天的 `/context` SHALL 在现有可滚动面板的预算与缓存摘要之后展示独立的项目指令分组，标明本进程冻结和项目根相对路径的含义，给出实际入选数量及整体字节预算截断状态。有来源时从 1 开始按原顺序编号，每份文档占一个逻辑条目，以项目根相对路径呈现。MUST NOT 排序、按文件名合并、补全缺失层级、推断未入选数量、标记某一项被截断或暗示服务端已接收或遵守了指令。

来源分组 SHALL 独立于普通已提交窗口的分类和总量。沿用同次查询的已有项目指令汇总估算，缺失该分类时不补造。MUST NOT 分摊逐文件 token、改变上限和压缩阈值，或将项目字节截断解释为上下文超限。正文、绝对目录和来源清单不得追加到聊天主线、输入历史、其他面板或常驻行。原有命令参数和本地回忆规则保持不变。

当分组位于首屏下方时，常规尺寸（80×24）的面板 SHALL 就地提示可向下查看。若快照已截断，首屏及分组标题滚出视口后的长清单仍须提示项目指令截断。提示不含路径、不占用额外正文行，不干扰原有退出和滚动提示。窄屏可省略辅助提示，分组内的完整说明仍可通过滚动查看。

#### Scenario: Inspect a complete nested set
- **WHEN** 快照完整保留 `AGENTS.md` 和 `lib/AGENTS.md`，窗口未配置
- **THEN** 分组显示冻结、2 份、未截断，依次编号展示两个相对路径。原有项目指令估算只计一次，窗口仍为未配置

#### Scenario: See truncation independently of window pressure
- **WHEN** 字节预算使快照只保留一份文档，整体已截断，普通窗口仍在上限内
- **THEN** 显示 1 份和整体字节截断提示，只列保留项。普通窗口状态与自动压缩提示保持原值

#### Scenario: Distinguish the two empty states
- **WHEN** 一次快照没有候选，另一次因预算不足连首份文档都未保留，两次普通窗口均省略项目指令分类
- **THEN** 前者明确未加载项目指令，后者明确零份入选且因字节预算截断。两者没有路径或虚构的零 token 分类

#### Scenario: Discover details before scrolling a long list
- **WHEN** 80×24 终端首次打开面板，已截断的来源分组在可见区下方且路径折行后超过一屏
- **THEN** 首屏能发现项目指令详情和截断提示。向下翻页可读到分组的冻结说明、路径基准和字节截断原因，End 可见末项及截断提示，向上仍能读到首项，窗口与缓存信息保持原顺序

### Requirement: Source inspection follows the lifetime of the accepted context panel

TUI SHALL 仅在当前聊天挂载中已接纳且仍有效的 `/context` 查询收到匹配、有效、可用于打开面板的快照时，从该挂载的宿主读取一次冻结来源并与窗口一起展示。仅有提交返回或接纳回执时不得读取来源。查询被拒绝、撤销、过期、解码失败或只允许更新 effort 观测时，MUST NOT 读取或安装来源。其他命令及常驻状态更新不得触发读取。

面板 SHALL 持有本次只读结果。重绘、导航、缩放、流式输出和高优先级交互覆盖期间，来源展示 MUST NOT 再次读取宿主、访问文件或改变清单。后台已有操作、草稿、队列、审批、问卷、Hook 信任、取消和会话交接规则保持不变。面板关闭、控制流关闭、作用域替换或挂载退役后不得沿用旧结果。新挂载即使指向相同线程，也只接受自身的查询。重新绑定其他作用域时，未接纳的查询须一并撤销并返还原稿，旧回执不得锁住输入。

#### Scenario: Receive a valid reply once
- **WHEN** 用户在活动回合查询，依次收到接纳结果、有效上下文快照和后续常驻状态更新，并滚动、缩放、按 Esc 关闭后再次查询
- **THEN** 接纳时尚未读取来源，每次成功打开仅取一次。后续更新与重绘不改变已打开的内容，Esc 只关闭面板。面板获得焦点时按 Ctrl+C 仍在关闭后走原有取消路径

#### Scenario: Discard a superseded reply
- **WHEN** 快照到达前，Esc、新的共享面板查询或 `/diff` 已撤销原查询的展示资格，或原操作代次失效、挂载退役
- **THEN** 迟到快照不读取来源、不重开面板、不影响新查询及已结算的草稿。原有允许的 effort 观测仍按既有选择序号处理

#### Scenario: Respect a later cancellable operation
- **WHEN** 查询已接纳但快照未到，用户提交普通输入、切换模式、进入方案审阅、编辑或保存标题，或打开转录详情、插件、任务等会被面板遮盖的视图
- **THEN** 旧查询失去展示资格。无论迟到快照在取消键之前或之后送达，均不读取来源、不抢占新操作的取消键。合法 effort 观测仍可更新。

#### Scenario: Dismiss candidates while a snapshot is pending
- **WHEN** 查询已接纳但面板尚未打开，用户输入新的命令前缀并在候选可见时按 Esc
- **THEN** 界面仅收起候选，保留草稿和光标，不取回队列或停止回合。待展示的查询同时失效，迟到快照不得读取来源或打开面板

#### Scenario: Reject a reply from a previous mount with matching IDs
- **WHEN** 同一会话和线程重新挂载，两次挂载的首个查询具有相同请求 ID。新查询已接纳，先送达旧挂载的有效快照，再送达新挂载的快照
- **THEN** 旧消息不读取任何挂载的来源，不结算新查询。新消息只读取当前宿主一次并打开当前面板

#### Scenario: Preserve higher priority interactions
- **WHEN** 查看时出现审批、问卷或 Hook 信任请求
- **THEN** 高优先级交互独占输入，决定按键不同时滚动或关闭面板。返回仍有效的面板时保持原来源和有效阅读位置，不重复调用宿主

#### Scenario: Keep replies with their originating chat
- **WHEN** 聊天内选择器暂时遮挡来源会话，此前已接纳的查询收到有效快照
- **THEN** 仍在挂载的来源会话可在后台结算自己的查询，不抢走选择器焦点。交接取消可回到原会话。进入退役后不再读取或显示旧来源，接管成功的目标没有继承原面板

### Requirement: Instruction paths remain readable and safe in a terminal

面板 SHALL 在布局前把路径内的换行、制表、终端控制序列、双向格式控制和 Unicode 行段分隔符转成可见的单行转义文本，保留可打印中文和目录层级。不得执行路径内的控制指令或允许其伪造条目。长路径 SHALL 依显示列宽折行，仅首行显示编号，所有路径续行有独立标记并保留原有空格。用户可通过原有导航阅读，不把视觉折行计为额外文件或预算截断。无色终端用文字传达状态，极小尺寸优先保留可用的关闭操作。

#### Scenario: Inspect an unusual directory safely
- **WHEN** 项目相对路径含中文、空格、引号、换行、ESC 和双向控制字符，且超过一行
- **THEN** 该路径有且仅有一个序号，控制字符显示为转义文本，无额外终端操作。常规宽度下可滚动读到完整文件名和后续来源

#### Scenario: Distinguish continuation text from a second file
- **WHEN** 合法目录名的普通字符恰好在换行后以 `  2. AGENTS.md` 开始，用户滚动至上一行已不可见
- **THEN** 新行仍有明确的续行标记，不能冒充第二份文件。真实下一项保留独立编号，放大后路径内容和数量不变

#### Scenario: Resize while reading
- **WHEN** 无色终端缩至路径前缀后仅剩两列，目录名含占四列的 `⸻`，随后缩至单列或仅能容纳页脚，再放大查看
- **THEN** 滚动位置仍在有效范围内，无法同时容纳标记和字素时可暂隐路径，不能溢列或显示无标记的片段。关闭操作始终可用。恢复空间后可阅读原状态及全部条目，无额外查询或输出到聊天主线
