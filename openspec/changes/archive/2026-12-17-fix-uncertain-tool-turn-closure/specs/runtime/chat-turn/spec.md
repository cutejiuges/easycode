## ADDED Requirements

### Requirement: A blocked tool turn can still seal a confirmed failure

独占工具的结果、同调用同步 Pre 决定或同步 Post 终态表明结果不确定时，当前 Runtime MUST 阻止新的工具执行、审批授权、Hook 执行、模型请求和新回合。原回合的唯一提交者 SHALL 保留已接纳调用的清理及记账责任。仅在结果、适用的同步检查终态、有序原生输出及其安装均已确认且 journal 健康时，提交者 SHALL 为该回合持久化唯一 `turn_failed(code=outcome_uncertain)`。回合失败原因不得覆盖每个调用的真实结果。

#### Scenario: Persist the uncertain result and cancel unstarted siblings
- **WHEN** 已准入的独占工具返回不确定结果或无法与该调用匹配的结果，组内另有尚未准入的调用，全部必要持久化与安装成功
- **THEN** 目标调用以不确定结果收口，未准入项按序保存取消结果且不执行。每个调用仅有一个结果，整组原生输出仅提交一次，随后保存一个失败终态
- **THEN** 宿主只收到一个失败终态，沿用现有对外错误分类，禁止将回合报告为成功或因迟到取消抹去不确定事实。完成收尾不恢复当前实例的执行资格

#### Scenario: Close a frozen post plan without executing hooks
- **WHEN** 目标结果已按该调用确认为 `ResultOutcomeUncertain`，其冻结的同步 Post 计划尚未启动，选择为 `none`，结果已持久化并安装且 writer 健康
- **THEN** 原提交者 SHALL 仅补一条 `tool_post_hook_completed`，沿用 `execution` 来源、`skipped` 处置和 `HookToolNotSuccessful`，不生成检查 started、finished 或 Post 反馈，不调用脚本或派发异步检查
- **THEN** 按既有顺序确认终态与预算结算后才能提交后续取消和配对输出。无 Post 计划时不得虚构检查，有终态时不得再补

#### Scenario: Keep check uncertainty separate from the target
- **WHEN** 同步 Pre 决定为 `HookUncertain`，或目标已取得确定结果而其同步 Post 终态为 `PostHookUncertain`，组内必要提交均确认
- **THEN** 前者保留未执行与目标取消，后者保留原目标结果、路由和已提交检查终态。两者都 MUST 仅以不确定原因结束回合，不得为目标捏造一次执行、第二份结果或一次跳过

#### Scenario: Resolve competing terminal causes
- **WHEN** 当组不确定事实和有序输出都已确认，收尾时同时观察到用户取消或结果正文预算耗尽
- **THEN** 终态记录 SHALL 为 `outcome_uncertain` 且 `cancelled=false`。宿主仍只收到一次 `session_write_failed` 失败，不能报告成功、取消或预算耗尽。不得继续领取输入或创建下一请求

#### Scenario: Do not write across an unconfirmed boundary
- **WHEN** 存在尚未闭合的调用或同步检查，或结果、检查收尾、预算结算、必要的提交观察、输出安装及终态提交中的任一步失败而无法确认安全推进
- **THEN** 提交者 MUST 立即停止后续提交，不提前写终态，不在写入结果未知时重试。宿主收到一次失败，后续恢复仅依据重新加载的事实推进。已 Sync 但安装失败的记录仍须保留

#### Scenario: Preserve definite results and ordinary cancellation
- **WHEN** 工具结果已确定且未发生其他不确定事实，随后回合被取消
- **THEN** 系统 SHALL 保留真实结果和原有取消收口，不将确定成功、确定拒绝或普通取消改判为执行结果不确定
