# SessionStart Context Specification

## Purpose

定义本地根会话启动、线程恢复、分支首轮和成功压缩时用同步 `SessionStart` 命令读取当前工作区并补充模型上下文的契约，涵盖授权时机、实际披露范围，以及拒绝、失败与恢复时的原生交付行为。

## Requirements

### Requirement: SessionStart dispatch follows a real activation or installed checkpoint

`SessionStart` SHALL 使用本次操作冻结的用户、项目和已接纳的原生插件命令来源，按 `startup`、`resume`、`compact` 或匹配三者的 `*` 字面 matcher 选择。排除本实例已停用项后按用户、项目、插件 ID 的 ASCII 顺序及来源内声明数组顺序匹配一次，同步和异步合计至多八条。仅同步项进入 SessionStart 计划，同源 ID、配置额度及命令快照继续使用共享 Hook 规则。

新建根会话 SHALL 使用 `startup`。CLI `--resume`、`--continue`、启动选择器和聊天内 `/resume` 成功接管的根线程及分支 SHALL 使用 `resume`。使用 `/branch` 或 `/fork` 创建并成功接管的分支 SHALL 在目标实例持有同一 `resume` 来源。创建和接管本身零派发。运行条件是已接纳的真实对话回合完成既有初始自动压缩步骤，且真实首轮输入自身通过普通请求与批次预检。同步计划 Sync 后不得在该实例中重试。预检拒绝或计划和输入均未接纳前取消保留来源。同步激活上下文 SHALL 在首个普通 sample 前结算，已有自动摘要请求可以先发生。只有离线读取、资源准备、拒绝或取消的切换候选、同线程无操作切换以及仅执行本地命令 SHALL 零派发此来源。准备候选可以持有冻结身份；必须等到目标实际获得对话提交权才允许它消费。

`compact` SHALL 绑定手动或自动成功安装的单个 checkpoint，沿用同一压缩操作快照。同步 SessionStart 的计划须紧邻允许继续的同步 PostCompact 关闭，或无同步 PostCompact 计划的成功 checkpoint。由同一压缩 owner 审查和执行。未成功安装的候选、失败和传输重试 MUST 零派发。越过取消屏障、清理未完成或 Session 已失去可靠写入能力时 MUST 零新派发。

匹配超限或冻结来源无效时 SHALL 跳过本次上下文尝试，并可用稳定原因向 TUI 报告。不得选择部分来源或截取匹配项执行。合法无匹配和非交互 SHALL 零 SessionStart 输入准备、额外的派发平台前检、信任请求、命令与新增持久化事实。共享 Hook 启动 availability 检查遵循现有规则。非交互既有输出词汇沿用原契约。其他 Hook 仍按各自共享配置诊断和运行契约处理。

#### Scenario: Distinguish startup from an adopted resume

- **WHEN** 同一声明组同时定义 `startup` 和 `resume`，用户新开会话，随后通过聊天内选择器完成目标会话接管
- **THEN** 新会话的首个真实对话回合只触发 `startup`，目标的首个真实对话回合只触发 `resume`，候选预览和接管前均零命令

#### Scenario: Defer branch resume checks to admitted dialog

- **WHEN** 用户成功创建并进入一个分支，或以后显式恢复该分支，且冻结声明匹配 `resume`
- **THEN** 接管及仅执行本地命令均零派发，首个符合条件的真实对话回合按当前分支身份和授权处理 `resume`，不触发 `startup` 或重跑祖先历史

#### Scenario: Wait for the exact installed checkpoint

- **WHEN** 自动摘要经过 Provider 回退后成功 Sync 并安装，已配置的 PostCompact 检查随后以已确认的非零退出收口
- **THEN** 对该 checkpoint 只派发一次同步 `compact`，在同步 PostCompact 收口之后，下一采样之前

#### Scenario: Retain resume across manual compaction before the first prompt

- **WHEN** 已接管的恢复会话先执行手动 `/compact`，随后一条对话输入在普通预检时被拒绝，再提交一条可接纳的输入
- **THEN** 手动压缩只运行 `compact`。被拒绝的对话输入不启动或消耗 `resume`。后续首个可采样回合只运行一次同步 `resume`，在普通 sample 前交付

#### Scenario: Keep preview and headless paths inert

- **WHEN** 离线预览、取消 `/resume` 候选或非交互的新建、恢复或压缩具有合法匹配项
- **THEN** 本次没有 SessionStart 命令、审查、模型披露或记录，已经验证的历史上下文仍按原生历史恢复

#### Scenario: Keep the new instance separate from prior decisions

- **WHEN** 同一宿主成功手动重载后接管分支，更新后的原生插件声明匹配 `resume`
- **THEN** 新实例从已发布的来源快照选择声明，不继承前一实例的信任、拒绝、停用、待送模正文或已消耗的首轮机会。旧分支的任务和响应不能授权新目标

### Requirement: SessionStart accepts only authorized bounded context

stdin SHALL 是最多 512 KiB 的规范 UTF-8 JSON，含 `hook_event_name` 值 `SessionStart`、`source`、`session_id`、`thread_id` 和经边界验证的工作区 `cwd`。`startup` 与 `resume` 增加真实 `turn_id`。`compact` 增加 `compaction_id` 与 `trigger`。自动压缩另携真实 `turn_id` 和 `sample_index`，手动压缩使用无 turn/sample 的分支。输入 MUST 排除用户正文、语义/原生摘要、transcript 路径、完整历史、环境值与凭据。实际编码超限时零启动。

所有同步匹配声明 SHALL 先通过平台和输入预检，再逐项确认独立的实例内信任，全部审核同意之前同步命令启动次数为零。每项信任依 `extension/command-hooks` 绑定激活实例、声明来源及修订、命令、matcher、执行模式与披露策略。可采用空闲预审确认的有效信任。真实触发审查的请求和响应须另绑定 `SessionStart` 的实际目标、事件来源及同步计划。同一冻结声明的信任或拒绝覆盖其 matcher 在当前会话实例中的所有后续匹配来源。审查 SHALL 明示配置 matcher、未来授权范围及已获准的正文可能保存、送模和在后续摘要中保留，真实触发审查还须给出实际来源。reset 不改变已提交的历史，撤销后不得再交付未消费的异步正文。拒绝任一同步项 SHALL 跳过整个同步计划。同步命令 SHALL 复用受限环境、真实 workspace FD、进程组清理及双流各 16 KiB 上限，按计划顺序串行运行。每个来源实例或 checkpoint 尝试共享 30 秒命令执行额度，各命令使用配置和剩余额度中的较小值。确定的单项错误可以继续同一计划的后续项。执行额度耗尽允许在清理确认后交付已完成的合格前缀，未启动后缀只留下原因。applied 批次接纳前发生当前取消或执行不确定时，MUST 丢弃全部未提交正文。

同步命令成功退出且 stdout 为空白或严格空对象表示无上下文。仅在显式 `feedback: model`、完整成功退出且输出为严格 `hookSpecificOutput` 对象时 SHALL 将合法文本纳入候选。唯一字段为 `hookEventName` 值 `SessionStart` 与非空 `additionalContext`。单项正文最多 4 KiB，所有送模包装的最终 UTF-8 bytes 合计最多 16 KiB。在成功且已授权的候选中，按声明顺序接纳可容纳的最长完整前缀。总量为各项最终模型包装文本的字节数之和。首个超额候选及其后缀按安全状态省略。外层 wire 与持久化编码另作完整预检。不得截断已接纳正文。`feedback: none` 下的披露返回安全失败，任意普通非零含 exit 2 返回 `hook_exit_failed`。纯文本、重复/未知字段、控制或自动用户消息、无效 UTF-8、截断结果和未授权文本 MUST 排除。原始双流与自由文本错误 SHALL 仅由有界进程 owner 消费。持久化正文仅限经过授权、预算和原生交付验证的最终模型包装。

#### Scenario: Authorize a distinct disclosure

- **WHEN** 相同命令已获 PostCompact 信任，尚未获授权的同步 SessionStart 声明启用 `feedback: model`
- **THEN** 系统仍单独展示 SessionStart 披露审查，脚本只收到本事件允许的元数据，实际接受的上下文可以作为用户层模型数据保存

#### Scenario: Preserve real work on a rejected context

- **WHEN** 用户拒绝审查，或全部输出因非零退出、非法结构、额度或缺少授权而不可用
- **THEN** 首轮使用真实输入继续原流程，或保留成功压缩并用原接续候选继续，脚本结果不改变工具权限或压缩计量

#### Scenario: Reuse a declaration decision only within its approved matcher and instance

- **WHEN** 用户在 startup 的 `*` 声明审查中通过或拒绝，然后同一实例发生 compact，另有同命令的 PostCompact 声明
- **THEN** 本声明采用先前已显示范围内的决定，PostCompact 使用自己的授权。reset 后的新匹配可以重新审查，先前保存的上下文保持其真实历史位置

#### Scenario: Preserve ordered whole bodies

- **WHEN** 多条已审核的同步声明返回合法上下文但完整包装合计超过 16 KiB
- **THEN** 仅使用按声明顺序可容纳的完整前缀，保真保留已接受正文中的 Unicode、换行和空白，超额正文不保存或发送

### Requirement: SessionStart local outcomes preserve the real operation

同步检查已确认拒绝、失败、无输出、平台不可用或上下文预算不足 SHALL 使用安全结果说明并走原对话或压缩路径。取消 SHALL 由原回合或压缩 owner 等待清理并停止下一请求。已确认的 checkpoint 或输入事实必须保留，尚未确认接纳的用户输入按原流程返回。写入结果或必要清理无法确认时 SHALL 关闭后续接纳，保存已确认事实，保留原 owner 至资源清理完成。

#### Scenario: Preserve a completed summary when context is too large

- **WHEN** `compact` 的合法输出会使安装后的窗口不再满足缩减或下一普通候选预算
- **THEN** 仅跳过上下文，既有 checkpoint、计量、待交付输入及 Stop 反馈保持其真实状态，无第二次摘要

#### Scenario: Stop after committing a checkpoint but before context delivery

- **WHEN** 用户在 `compact` 命令中 Ctrl+C，checkpoint 已经 Sync
- **THEN** 先确认资源清理，再报告成功窗口和独立取消结果，当前操作不会再发普通请求

#### Scenario: Preserve the initial batch when earlier feedback is ready

- **WHEN** 已通过真实输入预检，首轮同步 SessionStart 接纳了模型上下文，另有先前合格的异步反馈待提交
- **THEN** 同批依次提交独立的 `async_hook_context` 原生增量、同步 SessionStart 的 applied 关闭、真实初始输入事实与对应原生输入。仅异步内容导致超限时整项省略相应异步内容，保留同步上下文及原输入，不重跑审批、脚本或压缩

### Requirement: Background SessionStart delivers only through a later eligible context

异步 SessionStart SHALL 仅使用当前激活实例预审通过且仍有效的声明，不在真实激活或压缩阶段询问信任。只按本事件的真实目标和元数据冻结输入，不传入已提交用户正文、摘要或同步检查输出。仅有异步项不生成同步计划、applied 或其他同步记录。匹配超限时不得从其中挑选可运行的子集。

`startup` 和 `resume` 的后台派发 SHALL 绑定当前实例首个符合条件的真实输入，在相应初始输入批次成功提交并完成安装后的首个安全点至多派发一次，不因其未获信任、额度不足或后续重载而在下一轮补发。`compact` 的后台派发须在成功安装的 checkpoint 和适用的同步 PostCompact、同步 SessionStart 的连续计划全部收口后的首个安全点，按该 checkpoint 至多一次。不能在相邻计划间插入独立运行记录，不能越过取消、失败关闭或写入不确定的屏障。每个后台命令须有独立且已确定提交的 `hook_run_started`，完成以匹配的 `hook_run_finished` 单独结算，不能串入同步记录的序位或执行预算。

仅已明确授权 `feedback: model` 的异步声明可按 `extension/async-hooks` 接纳正确事件的有界 `additionalContext`。模型交付 MUST 使用同一激活实例后续合法消费点的 `async_hook_context` 增量及对应凭据，不得倒填 `session_start_context`、checkpoint、真实用户输入或已发请求。不能等待结果才允许首轮开始、额外触发压缩或唤醒空闲实例。没有实际交付的正文不持久化、不跨交接或恢复重投。

#### Scenario: Start an async observer only after a real first input

- **WHEN** 分支首轮只匹配已预审的异步 `resume`，首条输入被拒绝，第二条通过并实际提交
- **THEN** 拒绝项零派发。第二条输入完成提交后只为该次 `resume` 准入一次，不创建同步计划。首个采样无需等待后台完成，其结果不能改写已提交的输入

#### Scenario: Preserve the checkpoint and its immediate activation

- **WHEN** 同一 checkpoint 具有同步及异步 PostCompact、同步及异步 SessionStart，且另有摘要请求的后置观察待展示
- **THEN** 先保留该 checkpoint、同步后置及同步激活的连续提交关系。后台检查在该链关闭后准入，延迟的请求观察只在实例内展示，无额外观察记录，不重复安装摘要或追加同步上下文

#### Scenario: Submit eligible background context only once

- **WHEN** 手动压缩后异步 `compact` 在空闲时完成并返回授权的合法上下文
- **THEN** 保持原窗口与已保存的同步激活历史，不创建请求。后续真实输入通过且额度允许时在独立原生增量交付一次。交付前若撤销、停用、替换来源或切换实例，不再发送该正文
