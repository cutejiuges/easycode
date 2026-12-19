## 1. 复核 G13 交付边界

- [x] 1.1 先核查 [G13 任务](../2026-12-19-move-ui-operation-contexts-to-host/tasks.md)和独立验收结果。对照实际 `RunOperation` 入口、撤销句柄、接纳与停止关联、读取代次和清理时序更新[设计](design.md)。记录两份共享能力的增量标题无冲突，前置未满足时停止实施。
- [x] 1.2 以 G13 验收后的源码重算根模型字段、方法与分布，列出外壳和各交互状态的实际写入点、控制消费者和测试预算。对照 `chat_focus.go`、`chat_space.go` 固定焦点顺序、忙碌条件和局部按键例外。

## 2. 先迁移转录

- [x] 2.1 把主线、详情、阅读视口及查询绑定组合进会话内转录模型。保留外部装配和显式预载入口。用 `TestLoadInitialTranscriptRejectsInvalidPageBeforeAdoption` 和 `TestCommandBrowserSessionChangeInvalidatesOldReplies` 验证重新绑定后无旧页面或旧等待。
- [x] 2.2 迁移详情导航、选择、各来源偏移、前后翻页及输出请求。核对列表刷新保留 Through、Newer、游标和非首项选择。确认缓存命中与异步返回校验一致，加载与失败时旧行不能误操作。用 `transcript_browser_test.go` 与 `command_detail_test.go` 证明选择、流、字节边界和继承输出限制未漂移。
- [x] 2.3 收敛缓存插入、替换、保护、失效和补读淘汰。以受保护页与可选预取争用最后空位的场景验证总计不超过四页，主页面优先、无空位不重复补读、附加页不可用有提示。覆盖替换等待期间保护集改变或读失败。核对没有游离展示页，命中仍能说明缺失原因，来源淘汰清除 Markdown 派生引用。
- [x] 2.4 迁移临时正文、工具进度、已提交页、推理和补读交接。用 `TestMainTranscriptReplacesProvisionalExactlyOnceAndRejectsLateReplies`、`TestMarkdownHandoffWaitsForBodyAndRetainsNewDelta` 和 G13 压缩刷新场景核对替换一次、保留新增量及取消后可恢复读取。
- [x] 2.5 迁移 SessionStart、Hook、推理和任务的展示失效。用 `TestSessionStartSavedContextAdvancesOpenTranscriptWithoutMovingAnchor`、`TestReasoningReaderCancellationRemainsAboveLateBoundaries`、`TestTasksCurrentListCannotOverwriteFrozenTranscript` 校验真实边界、选择和历史不可变性。
- [x] 2.6 迁移可见视口、滚动和 Markdown 显示输入。用 `TestDetachedTranscriptHydratesRowsRevealedByResize`、`TestHelpKeepsTranscriptReadsAndScrollIndependent`、`TestMarkdownViewDoesNotParse` 验证阅读锚点、延迟补读及 View 无解析和 I/O。
- [x] 2.7 复用 `TestStopHistoryInvalidatesOnlyBoundPagesAndRejectsLateReplies`。核对首次计划、更新及相邻样本的分页隔离。检查本地偏移历史耗尽时反向请求的 Stop 序号、目标、摘要及方向，优先在现有用例检查真实查询参数，不扩充巨型 fixture。
- [x] 2.8 对照 `transcript_queries.go` 和 `transcript_owner.go`，复核同一调用更新但列表游标不变的路径。验证关闭重开、停在正文时更新及先发后到的旧列表不会恢复旧工具状态，不因单次进度重复查询，仍有效的无关页不受影响。核对首次前置检查使同一调用的旧输入正文与预取失效，后续检查不清除有效原文。检查推理升级同步命中与异步返回的最终展示一致。

## 3. 迁移编辑和输入状态

- [x] 3.1 合并编辑、历史召回和两类候选的本地转换。复用 `composer_history_test.go`、`completion_state_test.go`、`completion_terminal_test.go`，核对字素光标、原文、粘贴、换行、选择优先级与未编辑 rewind 意图。
- [x] 3.2 迁移文件候选身份、抑制和可接受性。用 `TestFileCompletionRejectsOldRowsABAAndOldIndexRevision` 和 `TestFileCompletionRebindWaiterAndPendingActiveCancellation` 核对过期行失效、等待者唯一、接受只编辑且不提交。
- [x] 3.3 将本地命令和候选执行的草稿结果显式交给根决策，删除通过已打开面板反推恢复策略的分支。用 `TestHelpAcceptsTheVisibleChoiceAndConsumesOnlySuccess`、`TestVisiblePanelChoicePrecedesHandoff`、`TestStatusCompletionRespectsVisibleChoiceAndLiteralText` 核对每次处理仅消费或恢复一次。
- [x] 3.4 分离待接纳、预览、认领、取回与返还状态。复用 `composer_model_test.go` 和 `TestPromptSubmitHookReviewAndReturnedInput`，核对容量、顺序、拒绝、取回和定向停止仍按 G13 的真实结果结算。
- [x] 3.5 用 `TestTasksAndFilesShareHeightAndModalFocus`、`TestFileCompletionInvalidSubmitAndLateEffortDoNotTouchNewDraft` 核对返回稿、光标和锚点，不回滚期间确认的历史、任务或返还输入。复用 `TestFileCompletionExclusiveFocusStreamingPasteAndNewline` 检查同修订异稿、缩放与结果到达时检索次数及等待者归属。

## 4. 迁移阻塞交互和面板

- [x] 4.1 将审批、问卷与 Hook 信任各自的选择、输入、提交等待和匹配结果交给所属状态。用 `TestApprovalFeedbackEscapeAndResolutionLifecycle`、`TestQuestionUnansweredSkipRejectionAndStaleMessages`、`TestHookAndQuestionOverlaysRemainMutuallyExclusive` 核对各自编辑、拒绝和 Esc 的处理层级、焦点独占、身份不匹配和重复按键。
- [x] 4.2 移交帮助、技能、插件和 Hook 浏览的局部导航。保留 Hook 管理专有回执。用 `help_view_test.go`、`TestHelpYieldsToApprovalAndTargetsActiveWork`、`TestApprovalOwnsKeysOverSkillsUntilTurnCleanup` 和 `hooks_test.go` 核对抢占、插件与 Hook 往返时原位置恢复与目录只读。
- [x] 4.3 迁移状态、缓存、上下文、任务与 effort 的局部快照、分页及显示状态。用 `session_status_test.go`、`context_test.go`、`task_progress_test.go` 和 `effort_test.go` 核对G13 接纳到快照之间的关闭、过期快照、独立进度、关闭重开与窄屏选择。
- [x] 4.4 收窄标题、模式、计划审阅和召回确认对根状态的写入。用 `TestSessionTitleEditorUsesCompletionAndPreservesFocus`、`TestPlanReviewWaitsForHelpToClose`、`TestPlanReviewConfirmationOwnsOnlyItsRequest` 及 `rewind_test.go` 检查原稿、确认目标和阻塞期间的展示优先级。

## 5. 收口路由和会话交接

- [x] 5.1 统一根焦点、按键去向、返回结果和停止决策。用 `model_test.go`、`TestTasksFocusPrioritiesAndActiveCancellation` 与 `TestStatusPreservesReviewFocusAndCancelsOnlyLiveOperation` 验证 Esc 不穿透、Ctrl+C 只停止正确目标、Ctrl+O 不绕开审批，速查后的首个编辑键只处理一次。
- [x] 5.2 收窄 `projectControlItem`、`reduceRuntimeEvent` 和 `projectRuntimeEvent`。用 `TestModelSubmitsAndProjectsOrderedDeltas`、`TestCommandInterruptKeepsDraftBlockedUntilTurnCleanupTerminal` 和 `TestMountedTitleStreamClosureKeepsTheLastConfirmation` 核对有序消费、真实终态、关闭与下一次订阅。使用真实 `ControlItem` 检查首次订阅、处理后一次续订和关闭后零续订。核对交付失败、直接回执与测试用事件均不增设订阅。
- [x] 5.3 合并刷新入口，保留交接布局与本地帮助例外。通过 `transcript_markdown_test.go`、`help_view_test.go` 及 `TestNotificationTracksActivityWithoutChangingFocus` 核对本地浏览与 resize 不触发查询，过期回复不引发连带补读，正常活动仍撤销空闲提醒，极窄窗口不丢草稿或队列。
- [x] 5.4 让外壳通过聊天提供的候选校验和交接动作访问所需事实。用 `TestInChatResumePreservesCompletedDraftAndPortOnFailure`、`TestFreshHandoffRequiresAnEmptyCandidate`、`TestInChatResumeHandoffScopesNestedMessagesAndKeepsInputDisabled` 检查来源恢复、创建身份及嵌套旧消息隔离。在已接受但未激活时送入 resize，核对来源不发起文件检索或历史工作，目标仅按最新尺寸激活一次。
- [x] 5.5 核对生产会话与查询线程的绑定，移除任务子模型对根身份的写入。用有序控制项区分合法启动前失败、独立压缩与 SessionStart、冲突身份的终态，验证失效事件不能提前清除计划、阻塞交互和 G13 停止等待。

## 6. 独立验收与联合回归

- [x] 6.1 对比实施前后的写入点和根模型规模。分别追踪缓存淘汰、候选接受、审批反馈和只读面板导航，确认无跨子模型直接写入、根模型回传、复制的协议、无用转发、额外输出消费者或反向依赖。记录结果及有理由保留的根职责。
- [x] 6.2 执行 `make branch-check`、`make verify`、`make smoke` 和 `openspec validate --all --strict`，记录 G14 独立结论、耗时、预算与原生终端恢复。优先沿用现有代表场景，不增加重复的测试矩阵或脚本预算。
- [x] 6.3 联合 G13 复核接纳前后取消、审批抢占与回执、关闭面板后旧快照、压缩与正文补读、同游标更新与旧回复、同线程重挂、切换失败和终端退出。复用上述普通、重点 race 与 macOS PTY 证据，必要时以 `make test-race-full` 检查两项交叉的共享状态和清理，不重复执行已覆盖的等价场景。
- [x] 6.4 用 `TestInChatResumePreservesCanonicalProviderContinuation` 和 `TestCachedProvidersSameThreadLiveAndRestoredCanonicalRequests` 既有双协议验证对照交互切换、连续运行与恢复请求的规范字节、原生顺序及缓存指纹，确认浏览、取消与恢复无重复提交或工具副作用。
- [x] 6.5 仅保留简要独立与联合验收结论、实际未验证范围和 G17 交接点。核对两份 change、架构、路线图、踩坑记录、测试路径与实际 record 名称并回写状态。
