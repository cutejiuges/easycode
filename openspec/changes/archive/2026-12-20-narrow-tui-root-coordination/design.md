## Context

基线 `f8e66ef8`。见[提案](proposal.md)、[聊天要求](specs/tui/basic-chat/spec.md)和[Hook 要求](specs/tui/hooks/spec.md)。G13 确定宿主命令生命周期，G14 已抽出输入、面板与计划状态，G18 使声明选择按真实身份恢复。现存问题可以通过一次局部操作说明。

1. [打开面板](../../../../internal/tui/hook_browser.go)读取 HookView，按 250 ms 刷新。Runtime 的 [hookView](../../../../internal/runtime/hooks.go) 和 [ChatSession.HookView](../../../../internal/runtime/hook_management.go) 会因为回合、后台检查或控制状态给出 Busy。
2. Esc 在顶层将 open 置为 false。[Model.Update](../../../../internal/tui/model.go) 停止接收该面板的刷新，busy 仍是旧值。即便真实工作已结束，[controlBusy](../../../../internal/tui/chat_focus.go) 仍读取它。[submitHandoff](../../../../internal/tui/chat_resume.go) 和[查看新会话来源的 Ctrl+G](../../../../internal/tui/chat_composer.go) 都受影响。这是静态路径，实施首步以真实 Update 顺序复现。
3. 仅在 Esc 清空 busy 可能遗漏 Ctrl+C、宿主退出、重开、取消中和迟到消息。简单移除所有限制会破坏审批、输入和切换顺序。[Runtime 许可](../../../../internal/runtime/resume_permit.go) 对管理与普通切换已有不同的要求。

## Goals / Non-Goals

由仍在使用相应状态的子模型解释该状态，Model 保留跨面板仲裁、命令交付和响应分发。用 Hook 浏览器这一处真实变化验证边界。保留现有命令、文案、键位、布局和会话代次。排除通用面板框架、全局可变注册表、事件总线、焦点栈、全量改写 Model、引入新长驻定时器或更改宿主协议。

## Decisions

### D1　四类判断各自有消费者

| 决策 | 保留的输入 | 归属 |
|---|---|---|
| 焦点、编辑和补全 | 单个最高优先级表面接收按键。编辑还要求没有待接纳、撤回、模式切换和停止。补全额外检查全部 pendingContext | 根的 focus 仲裁。[输入队列](../../../../internal/tui/input.go)说明输入状态，[补全](../../../../internal/tui/completion_state.go)保持独立限制 |
| 通用控制 | activeRequest、活动回合或压缩、待接纳或撤回、停止、手动压缩命令、已提交的切换意图、待切模式及 [Plan 等待](../../../../internal/tui/plan_review.go)。管理请求确实在途时仍独占交互 | Model 使用业务判断，不从旧的 HookView 推断全局运行状态。Ctrl+G 沿用这个范围和原有来源条件 |
| Hook 管理 | 通用冲突加当前打开面板的有效 Busy，以及队列中 state 为空或 InputClaimed 的输入。检查管理能力和尺寸，再按动作区分全局重载与单条声明 | hookBrowser 解释局部状态，inputQueue 解释输入状态。保留仅有待投反馈时适用的撤销路径。按钮、帮助行和提交动作使用同一判据 |
| 聊天切换 | 通用冲突加任何尚存输入、title 请求、effort 中尚未结算的 CommandSetEffort 请求。不能把全部提示当作在途设置 | [chat_resume](../../../../internal/tui/chat_resume.go) 组合输入、标题与设置子状态的语义查询。[chat_shell](../../../../internal/tui/chat_shell.go) 在 fresh 交接处复用该判断 |

保持组合方向单向。通用控制只查询真实在途操作和输入状态，不能调用 hooksBusy。Hook 操作在该基础上叠加当前浏览信息，交接叠加更严格的输入条件。`InputReturned` 尚待用户处理时 inputQueue 仍保留该项，因此会阻挡交接，但不应冒充正在领取的输入。它与后台 Hook 的待投反馈是不同来源。保留 [effort](../../../../internal/tui/effort.go) 已接收设置但仍待投影的等待，不把 CommandQueryEffort 或单纯显示的 notice 算作写入。每笔写入按请求独立结算，交付失败、拒绝、已接纳后匹配快照或宿主退役才解除对应限制。草稿和回合变化只使局部反馈过期。`hasPendingConfirmation` 另用于控制流意外关闭，不能与这些判断合并。

只为上表中由不同消费者解释或会跨边界改变的状态提供窄的值查询。优先复用 hasActiveOperation、waiting 等已有函数，不给每个字段配转发 getter，不缓存另一份忙碌结果。Hook 管理专属判断不能反过来引用自己。真实在途请求和已失效浏览信息分开存取。

### D2　用已有 hookBrowser 管理面板有效期

- **进入。** 普通入口和[插件入口](../../../../internal/tui/plugins.go)显式给出可选来源。面板生成新 epoch，保留单调请求序号，重置临时选择和确认，管理宿主只读一次 HookView 取得本激活的条目、版本和 Busy。[HookEntries](../../../../internal/runtime/hook_host.go) 最终也构造 hookView，禁止先取一遍条目再读一遍完整视图。只有静态宿主才用 HookEntries 或 WithHooks 已安装的条目。没有管理能力就不显示操作入口或启动刷新。Model 只负责获得已存在的宿主能力，面板不保存会话、Context 或命令执行器。
- **刷新。** 面板接收 epoch，判断 open 与当前期是否匹配，再决定是否安装和续订已有 tick。无管理能力时仅保留静态浏览。在途请求期间跳过快照安装，回执返回后恢复，同一轮只有一条刷新链。旧 tick 不能读取新宿主、续订或触发插件更新。保留 install 对激活和 generation 的校验、完整 Reference 重定位、声明消失或忙碌时撤销确认。同一版本的 Busy 可以从真变假，不能以版本相等为由忽略整份视图。只有接受的视图可以更新插件计数，禁止在过期快照被拒后无条件刷新。
- **操作。** [hook_review](../../../../internal/tui/hook_review.go) 中选择、确认和在途关联收归面板。按 [HookControl](../../../../internal/protocol/hooks.go) 约束构造一次命令。大写 R 的 HookReload 绑定当前版本和请求，不读取 selected 或构造 Reference，空列表仍可重载。小写 r 的 HookReset 沿用原来的直接操作。其他单项命令按完整引用及实际可用状态提交，行号只用于导航。根复用 [operationHandle](../../../../internal/tui/operation.go) 执行冻结参数，命令不捕获可变化的根。只用 pending 的请求 ID 和提交时的 Expected 关联回执，不能拿已经前进的宿主版本与 Expected 比较。回执只在仍打开且会话代次有效时结算。沿用请求期间不安装轮询快照的约束，无需额外缓存一份声明列表或再创请求号。失败或拒绝仍有对应回执。读取最新宿主快照后，按实际结论更新界面。
- **退出。** 过滤粘贴。在途时 Esc 或 Ctrl+C 通过原有幂等 revoke 请求撤销，重复按键不重复提交、关闭或清空 pending。延迟命令未绑定、实际已接纳和宿主退役分别依赖原 operationHandle 的拒绝回执、真实回执和退役通知。随后按提示页、确认、层级、退出的优先级处理。Esc 逐层返回。Ctrl+C 沿用当前直接退出及活动操作取消路径，禁止同一按键额外穿透。真正关闭时释放 Busy、临时确认、选择、滚动与刷新资格，消费一次插件返回目标。普通关闭不撤销会话内已确认的信任。
- **退役。** 原 retireOperations 委托面板幂等撤销和失效。宿主退出可以结束本地等待，不声称远端请求未接收。保留 scopeChatCommand 和接收端对嵌套消息的会话代次检查。epoch 约束同一聊天中的浏览期，request ID 和 Expected 约束一次提交，外层 generation 隔离不同聊天。三者不能互换，也不增加新的协议 ID。

对照现有 [按键路由](../../../../internal/tui/chat_keys.go) 与 [聊天外壳](../../../../internal/tui/chat_shell.go)，一个有效 tick 只从现有入口再排一个 tick。收到回执时仅取一次新视图，不调用会续订的入口。无需闭面板后继续轮询或引入全局忙碌查询。Bubble Tea 的 Model 按值返回，命令只携带不可变请求和撤销句柄，写入条目状态前隔离仍被宿主或旧模型持有的切片。

### D3　跨面板只传真实结果

- [plugins](../../../../internal/tui/plugins.go) 当前直接逐条读取 hooks.entries，操作入口还会写 hooks.plugin。把声明计数及按事件统计放到声明持有者，插件保留自己的行格式和目录更新。继续按 domain.HookEvents 的确定顺序展示。关闭面板仍需保留插件摘要所需的有效声明，不能将整个浏览器粗暴置零。
- [信任交互](../../../../internal/tui/hooks.go)单独负责抢占、审批和提交。由浏览器按完整引用处理已确认的展示状态，不能让根按行号修改声明或把展示当作授权。Model 只转发有效协作结果，如返回指定插件或按现有路径发起取消，不新增覆盖所有面板的返回类型。
- 保留焦点先后为关闭、交接提示、问卷、Hook 信任、审批、帮助、状态、Hook、技能、缓存、上下文、插件、任务、历史详情、标题、Plan 审阅、历史重发和输入。抢占仅暂时转移焦点，不能当作关闭。尺寸变化与后台刷新不能自动提交。返回时只恢复仍有效的操作和原草稿。
- Runtime 仍校验是否可接纳。管理许可还要求通知和 Hook 工作空闲，普通切换由原 owner 收束现有 Hook 工作后决定。UI 只允许发起请求，不能因显示可用就发布新会话、释放许可或认定已撤销。[G24](../2026-12-20-encapsulate-session-recovery-obligations/design.md) 负责 PickerCancelled 上真实恢复说明的保留，本项只核对提交和 PickerFresh 在 PickerPrepared 时的二次判定。不要在其他切换已取得许可时重复请求或根据过期快照自行取消。G25 如在接收后报告原会话关闭失败，遵从 shellRetiring 规则，禁止回源、启动候选或重建面板。

### D4　以事件序列证明退出边界

1. 扩展 [hooks_test](../../../../internal/tui/hooks_test.go)。给当前浏览器安装 Busy，经顶层退出，在真实工作结束后不重开面板直接请求切换并检查 Ctrl+G。保留一个确实有待处理输入或管理请求的反例，防止误删全局限制。
2. 在原有窄屏声明重定位和插件返回用例中，加入当前请求取消、旧 tick、错误 Expected、旧激活和关闭再开。核对同一 generation 的忙闲更新、空目录重载后版本递增、请求取消后真实操作胜出。断言无额外命令、无插件摘要回退、未撤销新请求、仅一次返回。用可控消息和原操作持有者，禁止等待真实 tick 或通过 sleep 排序。
3. 复用 [焦点与补全](../../../../internal/tui/completion_state_test.go)、[会话交接](../../../../internal/tui/chat_resume_test.go)、[实际许可](../../../../internal/runtime/resume_permit_test.go)和既有 macOS PTY 场景。检查审批抢占、退役、候选失败回到来源、原草稿、提交次数及终端恢复。无需增加整屏快照矩阵。
4. 静态复查 model.go、operation.go、chat_focus.go、plugins.go、hooks.go 和 chat_resume.go 中实际剩余跨面板字段读取。只改变 Hook 生命周期时不应再同时修改通用控制、插件私有状态和根退役逻辑。方法数变化不能独立证明达成。

## Risks / Trade-offs

- [放宽过多] 旧 Busy 失效时真实工作可能仍在进行 → 保留真实请求与输入限制，复用 Runtime 许可拒绝路径，验证拒绝后来源和草稿。
- [局部状态清除过多] 插件需要已确认的声明 → 分开声明快照与当前浏览有效期，按真实引用更新。
- [抽象扩张] 面板职责搬迁容易变成新框架 → 仅针对已有协作和消费者，保持原 Model 的 Update 与 View 入口及 Bubble Tea 值语义。

## Migration Plan

依赖 G13、G14、G18 已有契约，可以独立评审和延期实施。先复现，再迁移 Hook 进入、请求、退出和插件协作，最后收窄根判断并核对宿主交接。与 G22–G25 无新增编译或持久化依赖。按 TUI 内部迁移成组回退，无数据迁移。此项不阻断恢复开发评估，也不提前解除暂停。
