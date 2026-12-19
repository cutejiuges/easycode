## 1. 固定现状与取消边界

- [x] 1.1 对照 [设计](design.md)和两份增量规格核对 `NewModel`、`submitContext`、Context 兜底、无 Context 的定向中断及独立等待者，包含 Darwin 专属入口。记录各调用的目标、身份、回执来源和关闭方，列出基线 `make test-ratio` 结果。
- [x] 1.2 复核 `TestModelQueuesInterruptUntilSubmitIsReady`、`TestComposerCancellationDuringAdmissionBarrier` 和 `TestSkillPreparationCancellationAndStaleResponse`。用确定性屏障区分执行前撤销、交付中拒绝、已接纳尚未消费回执，保留成功时恰好一次定向中断的断言。记录当前实现能暴露的差异。
- [x] 1.3 在 `transcript_state_test.go`、`transcript_markdown_test.go` 现有场景中固定主线与补读交错，核对压缩刷新时旧加载标志、最新页序号和后续补读次数。用受控返回顺序确认风险，禁止依赖 sleep。

## 2. 装配和归还交互操作

- [x] 2.1 实现单一的宿主短操作入口。以屏障验证回调运行在调用者路径，回调前拒绝与业务失败分开，父值、期限与独立取消均保留。验证父取消、显式停止及控制器先结束均唤醒申请者，停止登记后不再增加在途计数。
- [x] 2.2 在 `assembleChatModel` 和 `chatResources` 接入操作来源。验证首次进入、候选预载失败、候选被放弃与正常激活各自只结束所属寿命，headless 不启动该来源。
- [x] 2.3 将停止登记和最终等待接入 `chatShutdown.finish`。用 `TestChatResourcesShutdownTimeoutEscalatesAndClosesDependencies` 及 `TestTerminalOutputFailureDuringHandoffWaitsForOwnedLeases` 核对输出背压、超时升级、最终错误和 lease。未执行的命令不得阻止关闭，已执行命令返回前不得释放借用资源。
- [x] 2.4 在命令执行栈内绑定撤销句柄，宿主独占归还。用 1.2 的屏障及无 UI 消费的场景检查撤销先于绑定、已开始调用尚未返回、重复撤销与延迟执行。确认不向 UI 暴露完成函数，锁内无回调或等待。
- [x] 2.5 以同一可编译单元替换 `tui.NewModel`、第 3、4 组的全部旧 Context 使用及生产、测试装配。先完成入口接线，再逐组复核行为。检查 `exec_interactive_darwin_test.go`、`reasoning_terminal_darwin_test.go`、`effort_terminal_darwin_test.go`、`headless_e2e_test.go`、`compaction_e2e_test.go` 和直接构造 Model 的测试，不能让无入口的替身静默通过。

## 3. 迁移命令并保持结算权威

- [x] 3.1 迁移 `Append`、`Retract` 和手动压缩的待接纳状态。交付失败按种类及身份匹配。用 `TestComposerSubmissionOwnershipAndRecovery`、`TestModelSubmitsAndProjectsOrderedDeltas` 和 `TestContextRejectionAndStaleCompletionPreserveDraft` 检查拒绝只恢复一次，成功不重提，旧失败不清除新等待。
- [x] 3.2 将延迟停止意图绑定到明确提交，区分 starting、queued 与失败。执行 1.2 的屏障场景并核对 queued 不隐式取回，匹配的启动只停止一次，无关回合不受影响。在活动回合内追加时另核对准备撤销与已接纳返还的区别。
- [x] 3.3 接入独立的回合中断和压缩取消，核对自动压缩所属 turn 与手动压缩 ID。用 `TestInChatCommandsKeepPreCompactCancellationInChat` 和 `TestPostCompactPresentationKeepsInstalledWindowDuringCancellation` 验证重复停止及迟到失败不改变已确认结果。覆盖先停止后出现自动压缩、相同 turn 仅收到一次中断以及当前停止交付失败时的收尾。
- [x] 3.4 迁移审批、问卷、Hook 信任与管理。用 `model_test.go`、`user_questions_test.go`、`hooks_test.go` 核对取消不伪造决定、同类旧错误不解除新请求、直接 Hook 回执保留版本与请求身份。
- [x] 3.5 迁移标题、模式与计划确认。用 `TestSessionTitleExitAndClosedControlDoNotLoseLastConfirmation`、`TestPlanPendingFreezesDraftAndCancelsOnlyMode`、`TestPlanReviewConfirmationOwnsOnlyItsRequest` 证明撤销不覆盖已提交结果。
- [x] 3.6 迁移状态、缓存、上下文、任务及 effort 查询和设置。用 `TestStatusCloseReopenAndRemountIgnoreEarlierQueries`、`TestTasksIgnoreStaleSnapshotsAndIsolateScope`、`TestEffortSameRevisionOldOperationAndNewOverlayCannotRestoreFeedback` 核对回执、快照、错误与设置代次。
- [x] 3.7 复用 `context_test.go` 与 `session_status_test.go`，通过真实有序项在接纳与快照之间插入 Esc、替换与控制关闭。验证不重开旧页、不误停、不二次恢复，任务初始消息不能覆盖后发查询。
- [x] 3.8 区分 `noticeTick` 和 `NotifyHook`。扩展 `TestNotificationTracksActivityWithoutChangingFocus`，在本地提示已显示、通知尚未投递时重置活动或退役。验证旧命令不再投递、有效等待只通知一次，关闭可解除在途等待。

## 4. 迁移读取和切换

- [x] 4.1 保留 `LoadInitialTranscript` 的显式准备 Context，移除异步首读兜底。用 `TestLoadInitialTranscriptRejectsInvalidPageBeforeAdoption`、`TestInChatResumeOwnerKeepsSourceUntilCandidateIsAccepted` 核对 nil、取消和读取失败不得发布候选，成功不重复预载。
- [x] 4.2 合并首读、提交与压缩刷新中的失效动作，保持请求上界和最后提交序号分离。执行 1.3 及 `TestMainTranscriptReplacesProvisionalExactlyOnceAndRejectsLateReplies`，核对旧等待被撤销，新页面可补读且新文本未丢失。分别验证旧样本上限后的合法压缩页、指定上界越界、加载失败解除交接与下一次成功刷新。
- [x] 4.3 迁移详情、附加输入与输出、可见正文补读，保留独立代次。用 `TestCommandBrowserSessionChangeInvalidatesOldReplies` 和 `TestInheritedCommandOutputDoesNotRequestForeignArtifactPages` 核对重绑、翻页、关闭后无旧页写入和多余预取。
- [x] 4.4 复核 `Init`、`scopeChatCommand`、`receiveChat` 与退出。用 `TestInChatResumeHandoffScopesNestedMessagesAndKeepsInputDisabled` 和 `TestFileCompletionRebindWaiterAndPendingActiveCancellation` 验证旧批次及同线程重挂隔离、控制流与文件等待者保持唯一。在 `shellRetiring` 期间收到窗口消息时，验证仅更新外壳尺寸，不经原文件端口或聊天模型启动工作。
- [x] 4.5 使用 `picker_handoff_test.go` 与 `picker_owner_test.go` 的接受及失败路径。把旧命令延迟到接受成功后、来源清理结束前执行，断言不调用目标。验证拒绝候选不阻断来源，准备取消不结束已激活目标，接受后来源清理失败不会回装来源或丢失创建事实。

## 5. 独立验收与移交

- [x] 5.1 检查所有生产 TUI 文件无长期 Context、后台兜底、捕获父 Context 的工厂或未归还操作。对照 `runtime/chat-turn`、`runtime/input-control`、G11 和实际记录名称，复核控制器、Provider、Session、headless 未引入契约变化。
- [x] 5.2 优先在现有用例扩充独立断言，核查 `scripts/race_policy.json` 是否覆盖新增并发边界，重点核对登记与停止并发、活动句柄绑定与撤销。优先复用已选用例，说明净成本、独立风险和耗时。执行 `make branch-check`、`make verify`、`make smoke`、`openspec validate --all --strict`，记录耗时、测试预算、实际场景和原生终端恢复证据。
- [x] 5.3 在本变更保留简短验收结论及未覆盖范围，检查架构、路线图、踩坑记录和测试引用。逐项回写任务，向 G14 交付实际操作入口、停止目标和读取失效边界。独立验收未通过时不得启动 G14，
