# EasyCode Tool 系统架构设计

## 调用身份的作用域

本地 `InvocationID` 在目标线程已提交的全部 Ready 中唯一。完整回放复用已校验集合，在线提交者核对前缀、已安装增量和本批候选。冲突以 `turn_failed` 拒绝整批且不重抽。提交和安装成功后先登记，再通知观察者。Sync 未确认或 Finalize 失败时封锁当前实例，通知失败不释放已提交身份。重开按真实前缀判重。

OpenAI 的 `call_id` 和 Anthropic 的 `tool_use.id` 用于原生请求和结果配对。`tool.TurnCallIDs` 按原值在同一回合登记并计数。`runtime.runTurn` 与 `session.activeReplayTurn` 各自持有一份，跨采样、工具结果、追加输入和压缩保留，新回合可复用原生标识。`InvocationID` 是本地执行与幂等账本的独立身份，回放仍检查日志内的本地重复。

在线按数量和工作模式检查后，在生成本地身份、提交样本或执行任何工具前拒绝包含冲突项的整组。候选只丢弃一次，不产生成功观测。已经写入的重复 ID 在完整和元数据回放都视作损坏，禁止修改日志或重放工具。

当前可执行能力及平台范围见[能力清单](../roadmap/capability-status.md)。本文的后续目标与历史参考不表示已实现；主规格、代码与验收记录共同约束当前行为。

## 只读委派与单项后台交接

`agent.run` 在 Messages 使用 `Agent`，在 Responses 使用 `run_agent`。简述 `description` 用于父行和后台报告，最多 256 个 UTF-8 字节，`subagent_type` 只允许 Explore 和 Review，`prompt` 是唯一字面任务。完整参数经整组严格解码才进入 ready。委派等待在途后台命令或后台委派结算，无普通审批。只有相邻两项委派可以共享这一独占区间。全部准入尝试结束后只派发已确认的位置。

[父结果账本](../../internal/tool/result_budget.go)在保留后缀安全空间的同时，试算前项用满后两项是否各有 32 KiB。采样或回合余额不足、首轮输入及输出下界不满足份额或窗口时，先处理单项。每项仍在交付时独占一张票据，按实际字节结清。早到的后项先关闭资源，等待前项交付。每个子线程复用至多 8 路的读批，两项合计至多 16 路。

[读取注册](../../internal/tool/binding.go)同时供普通目录和子目录使用。子绑定只接收 Read、Glob、Grep、ReadArtifact 执行器，每次委派各自持有引用集合与读取证据。按原调用位置预留额度，结果先在私有完成凭据中冻结，再由父侧核对并提交一次。失败不会交付过程文字，恢复不重跑任务。见[生命周期与持久化](overall-architecture.md#11-subagent)。

用户[手动转后台](overall-architecture.md#113-单项只读委派转后台)只适用于整组唯一的一项委派。`agent.run` 的 `subagent_backgrounded` 回执与命令的 `user_backgrounded` 回执各自校验。结算沿用原先冻结的结果额度。报告使用普通请求的上下文空间，无需重新领取结果票据。调度和回放共用 `CapabilityID.WaitsForWorkspace` 判定工作区冲突。

## 结构化用户提问

当前能力 `user.question` 的两个 facade 为 Anthropic `AskUserQuestion` 和 OpenAI `request_user_input`，均为 structured JSON。1–4 题、每题 2–4 选项，以稳定题目 ID 和零基选项索引关联答案，支持单选、多选、精确说明文字与显式跳过；模型 schema 不包含预填答案或权限字段。问题值由 protocol 持有不可变编码，tool 别名复用；执行器不依赖 Provider、Runtime 或 TUI。

Question 复用 `tool_call_ready -> tool_execution_started -> tool_call_result -> provider_native_commit`，不增加 Session event、格式版本或历史 reader。它是 exclusive 调度屏障，但 `RequiresApproval=false`；后序调用必须等待其结果 Sync。回答不生成 approval fact/grant，Patch/Write/Exec 的批准规则保持独立。无交互宿主返回 `denied/user_input_unavailable`，没有问卷事件或 stdin 等待。

Runtime 的实例 pending 状态与 AgentLoop owner 接收 `resolve_user_question`，关联 turn、request、invocation 和题目 fingerprint。锁外通过固定 codec、Session 真实信封和 Provider 单项原生输出快照预检，锁内只复核身份及接收。接收不等于提交；接收后遇取消仍先履行结果提交义务，Sync 不确定则 poison，不能发布成功。

完整答案 preview 最多 128 KiB，文字合计 16 KiB，计入 sample 512 KiB/turn 2 MiB；预算拒绝不扣账、不写盘、不丢草稿，成功回答不截断。目录十一项定义参与稳定 fingerprint，题目、答案、请求 ID 和终端尺寸只影响动态历史。两家原生结果保持各自 function_call_output/tool_result，保留 opaque reasoning、phase、signature。

原生恢复与离线 reader 还会核对 Session ready/result 的完整题目和冻结输出；`RestoreRecord.WithQuestionFacts` 只传递已验证的内存事实，不增加 record 或正文副本。仅分别验证两套合法数据不足以证明它们相同，native/shared 题目或答案错配必须整体拒绝并保留原日志。

恢复不重新执行提问：ready 尾部补取消，started 无结果补 outcome_uncertain，result/output 缺口复用冻结答案。正文仅在现有结果 preview 保存；临时 request ID 与 UI 草稿不持久化。TUI 复核提交、单独说明编辑、窄屏滚动和 Ctrl+O 回看共用既有分页/四页缓存；实现与验证见 `internal/tui/user_questions.go`、`internal/runtime/user_question.go`、`internal/app/questions_e2e_test.go`、`internal/app/question_recovery_test.go` 和 `scripts/user-question-smoke.py`。

## PostToolUse 与 PostToolUseFailure 后置检查

同步后置计划与后置命令信任先于候选/普通审批，真实 result 先 Sync，Post 再在同一 exclusive 屏障执行。检查普通错误不改写原工具成功/失败，也不取消独立 sibling，取消/cleanup uncertain 才停止后续工具。成功 stdin 从真实 Patch/Write/Exec metadata 构造；失败 stdin 只从原结果 code 生成安全错误摘要，二者均不读取 preview 或 artifact；Post exit 2 是错误，不是门禁拒绝。

工具层负责规范反馈包装、4 KiB 单项与 16 KiB 共享上限、失败提示预留及调用级预算 ticket。同步 Pre 和两个可能的 Post 分支只预留一次 R。`pre_slots` 记录前置保底位，`pre_actual` 记录实际消耗。只有信任且显式授权的 `additionalContext` 能作为 `ModelOutput` 的独立反馈，先前置、后实际命中的后置。没有模型反馈预留时保留原工具输出额度。即使后置未匹配或返回空反馈，也不会把冻结的 A−R 额度重新扩大。每段按 Sync 后的 sequence 计费，terminal 持久化后只退休一次调用。Provider 保持原生调用配对、顺序和实际结果状态。

Session 独立保存 Post plan、finished 前缀和 completed terminal；后序 start/result/output/steering 不得跨越屏障。恢复零重跑，下一项未 started 不伪造 uncertain finished。详情与原工具真实终态正交，后置批次刷新有序快照；实现与证据见[PostToolUse 变更](../../openspec/changes/archive/2026-11-08-add-post-tool-use-command-hooks/design.md)。

失败分支复用同一执行屏障和预算。`ExecutionAdmission` 是 durable 执行尝试证据，不能当作进程已启动；`SelectPostHookRoute` 将同调用原 success/error/conflict 分别选为 success/failure，其他原结果或无准入为 none。正常 exit=1 仍成功，准备失败无准入。原 error 后取消仍保留 failure；未配置所选分支明确 hook_event_unmatched。ModelOutput 后置构造器绑定冻结分支及原结果，跨事件 ordinal=0 也拒绝。当前精简 plan/route terminal 与中性四字段通知见[失败 Hook 设计](../../openspec/changes/archive/2026-11-11-add-post-tool-use-failure-hooks/design.md)。

## PreToolUse 执行前门禁

用户、项目和原生插件的工具 Hook 仅匹配 Patch、Write、Exec，在 exclusive 屏障内运行。Question、Skill 和只读工具不触发这些事件。信任按 Runtime、Session、工作区、来源 revision 与声明指纹隔离，不能从工具批准、问卷或恢复历史推导。headless 遇到匹配的工具 Hook 时以 `hook_trust_required` 拒绝该调用。仅匹配 PermissionRequest 或仅匹配后台命令时也遵循这一规则，不启动脚本或授予审批。

Exec/Hook 共享 `internal/executor/process` 的单次接收、stdin/双流、退出观察、原组清理和最终 Wait；业务保留各自输出与安全策略。普通 Hook 在 Darwin 使用只读工作区/禁网，Exec 为可写工作区/禁网；来源与进程启动均没有不安全 fallback。前置门禁四类 facts 独立于目标工具 started，冻结计划与原子收口使恢复仅补偿、不重跑。完整配置与界面规则见[总体架构 12.1](overall-architecture.md#121-当前-pretooluse-命令-hook)。

### 前置建议与独立审批

1. `PreToolUse` 串行接收上一个已提交的候选。`hookSpecificOutput.updatedInput` 必须完整，最终候选重新验证路径、参数和审批指纹。`permissionDecision=deny` 需要独立的非空 `permissionDecisionReason`，退出 2 同样拒绝。`allow` 只表达建议。任一 `ask` 均强制人工审批，不能被其他允许建议、会话授权或委托覆盖。
2. 先校验策略。仍需审批时，交互宿主才把请求身份和最终候选交给 `PermissionRequest`。正常退出 0 并返回空输出或空对象表示继续普通审批。`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny"}}}` 可拒绝本次审批。检查失败或信任拒绝同样关闭。`allow` 只有满足下面的委托条件才可能成为批准。
3. 仅限用户级、同步、范围仅含 Patch 或 Write 的可信声明，且用户配置 FD 必须可验证本人归属、单链接和无其他来源别名。空闲时在 `/hooks` 另行委托。受托命令只读系统资源和 stdin，不能读工作区、插件或用户脚本，也不能联网。在所有检查通过且没有强制人审时，最早的有效允许只批准本次候选，不创建 grant。Exec 每次都由用户决定。
4. `tool_approval_decided` 以 `decision_source=hook` 和 `hook` 证据绑定计划、序位与代码。`hook_run_started` 和 `hook_run_finished` 记录真实的 PermissionRequest 运行。恢复核对证据、请求身份及最终指纹，不重做决定或运行脚本。

后台前置只见原始 O，后台审批只观察真实待决请求，二者不能改变执行。同步前置反馈注明所检查入参与最终入参是否一致。异步前置和后置的受权上下文经独立 `async_hook_context` 交付，不挤占同步工具结果预算。真实成功与确定失败各用自己的后置分支，不能借反馈改写工具结果。

### 文件与命令的确认及执行结果

[审批区域](../../internal/tui/approval_view.go)在原聊天输入位置临时接收按键，文件、命令共用屏幕确认、拒绝反馈、一次投递和中断处理。文件审批只消费经过校验的完整 presentation，保持相对路径、有效候选和授权范围可审阅。命令全览和文件差异分别按自己的内容分页。未展示的新选择和连续回车不能提交决定。

[命令确认区](../../internal/tui/command_approval.go)使用当前请求的最终候选，按当前轮的待审 invocation 校验归属。[最近一次决定](../../internal/tui/command_decision.go)及显示序号归当前挂载和轮持有。上一条命令获准后，只有同一调用的启动和终态才能更新执行状态。拒绝时工具终态可以先于决定回执到达。审批已交付、决定已解决、执行已开始、进程已退出是独立事实。

选择、反馈、焦点或尺寸改变会使旧确认画面失效。终端只在整帧写完后确认显示代次。操作未进入宿主回调时才可再次选择，已经进入但结果未知时只允许等待或中断。命令预览按类型化退出状态着色，只有固定外框、双流字节边界和退出码均吻合时才省略重复页眉。展示逻辑不参与授权、执行、保存或请求编译。

## 命令输出存储与查询

`artifact.read` 的两家 facade 都命名为 `ReadArtifact`。输入为不透明 `artifact_id`、raw-byte `offset` 和 `limit`，单页最多 65,536 bytes；它不接受文件路径，不生成工作区 Read 证据。当前目录稳定排序与 schema 估算包括十一项工具。

`session/artifact` 在 Session 根的 `artifacts/<thread-id>/<invocation-id>/` 保存命令、搜索及 MCP 结果。Exec 为 stdout/stderr 原子预留 32 MiB，Glob/Grep 为 search_result 预留 16 MiB，每流最多保存 16 MiB 连续前缀。MCP 仅在需要保存时为 mcp_result 预留 1 MiB，只发布完整结果。thread/root 共享上限分别为 256 MiB/1 GiB。内存仍是每流 512 KiB 头尾，模型预览连同引用提示不超过 256 KiB。完整内联小输出为 not_needed。取得捕获器后，已确认 EOF 的空流还可独立省略。其余结果分别记录 complete、partial、unavailable，保持 exit/timeout/cancelled。

Exec 取得捕获器后立即登记归还。只读批次提交者在 started 持久化且启动投影成功后按序预留，worker 只借用写入。等生产者退出后，提交者按序结算并在退出时归还，无效材料不发布。部分创建失败由 Store 收回已取得的文件和目录，最后释放预留。每次 Close 同步报告安全结果，所属 Store 在宿主关闭时保留同一失败。

[内联暂存清理](../../internal/session/artifact/capture_unix.go)只在已取得捕获、生产者退出且本流确认结束时执行。无需保存或本流观察字节为零时，持预留锁及原文件句柄核对存储路径、产物根、线程、调用、预留和暂存，确认后仅相对删除一次，再归还数据句柄。不重取根锁。原名消失、身份不符、删除或独立关闭失败都由当前捕获和所属 Store 结算。当前流保持 `not_needed`。另一流按自身事实结算，仍需确认保存归属。当单次文本或 JSON 已成功交付且宿主清理失败时，保留原输出并以 1 退出，仅向可用的独立 stderr 诊断。遗留文件由后续有权维护处理。见[故障对照](../roadmap/pitfall-log.md#内联暂存清理失败)。

[打开产物存储](../../internal/session/artifact/store_unix.go)以已校验的 Session 存储根和宿主持有的线程租约为前提。只有固定子目录 `artifacts` 首次确实缺失时才尝试创建一次，成功或该次创建明确返回 `EEXIST` 后在原父 FD 下重新打开一次。所有路径均在实际句柄与当下目录项上分别验证类型、属主、权限及身份，独立同步 Session 存储父目录并复核共享根，不能依赖其他进程的同步结果。随后按原规则打开线程目录，新建时另同步产物根。交付前再次核对整条路径及取消状态。线程和调用目录仍拒绝创建冲突。

交接前失败由打开方只归还本次取得的句柄，保留原始失败和独立关闭结论，不删除共享目录、不关闭借用的 Layout。成功后 [App](../../internal/app/chat_assembly.go) 先登记 Store.Close，再根据已验证的会话引用维护本线程孤儿。打开、维护和运行期捕获清理分别报告，任何一项均不撤销先前已提交的会话事实。

[预留发布](../../internal/session/artifact/reservation_unix.go)在根目录 `accounting` 排他锁下进行。独占创建调用目录后，在同一 FD 持锁写入并同步 `reservation.pending`，不覆盖地改名为 `reservation`，同步调用和线程目录后，再核对调用目录、唯一预留和锁的身份，随后才能打开数据流。预留的正式正文保持唯一当前结构。准备失败时，Store 在对账锁内按已验证的描述符核对目录项身份，只撤销自己新建的预留和空目录。身份不符时保留现场并报告清理失败。历史预留损坏仍拒绝新申请。等待只读 worker 或发布期间如果执行已被封锁，提交者等待原工作退出并归还捕获器，停止新增结果。已发布但未经结果授权的文件仍由后续持有 lease 的维护流程处理。

[跨线程对账](../../internal/session/artifact/quota_unix.go)在同一次根锁独占期间核算全根和当前线程。Store 在加锁和决定准入时复核存储路径、产物根、本线程及锁文件。每次使用独立游标，根和线程各按 128 项分批读取，短批仍读到 EOF。本线程必须恰好出现一次且与所持目录一致。累计超过预算后仍检查后续对象。仅完整核算确认不足时返回 `quota_exceeded`。读取失败、身份不符或有数据却缺预留时拒绝新保存，需要保存的结果报告 `storage_unavailable`。

每笔调用先探测预留，再核对完整候选集合中的预留名、输出 ID 和独立流数。正式预留和准备前缀共用[来源与额度清单](../../internal/session/artifact/reservation.go)。打开输出后按实际 FD 核对目录项与大小。单流不得超过通用上限和该次预留额中的较小值，核算不读输出正文。安全空目录或只含无人持锁的合法准备前缀时计零，不授予重用权。活跃调用计整笔一次。同一流暂存和成品短暂同现或暂存消失时，从原调用目录开头重查，重查总数不超过预留的流数。重查不能掩盖已确认的额外独立流。下一次申请重新探测，取得预留排他锁后按稳定的暂存与成品字节计量。

Darwin 与 Linux 共用[调用目录读取](../../internal/session/artifact/quota_unix.go)。按剩余额度加一调用 `os.File.Readdirnames`，最多保留六个名称，含一个超量判据。短批后在同一游标继续，直到明确 EOF 或已取得超量证据。读取失败时丢弃部分结果。首次检查借用尚未读取的调用目录，重查和预留唯一性复核相对该目录重新打开 `.`。不缓存游标，不依赖 cgo 或标准库内部符号。

等锁、读取批次、逐项处理、重查和决定准入时检查取消。已阻塞的操作返回前继续持锁，取消不覆盖已确认的存储失败，关闭失败另报。独占创建调用目录是接收点。此前观察到取消或超时，存储层返回对应上下文错误。此后仍交付唯一捕获者或确定失败。已接纳的工具照常结算，命令在启动进程前再次检查取消。

[本线程维护](../../internal/session/artifact/cleanup_unix.go)依赖 lease 和本线程已验证的引用集合。维护先取齐本线程的调用名，避免删除影响遍历。安全且无引用的孤儿即使缺预留也能回收。删除未引用输出后先同步目录，重新核对归属并用新游标确认只剩原预留，才可移除无引用的预留。若同步期间出现其他对象，保留预留并报告未完成。移除预留后再次同步并按 FD 身份移除空目录。线程目录同步成功才确认维护持久化。已发生的修改、持久化结果与归还失败独立报告。

需要保存的非空前缀按流判定。数据同步后从原文件句柄取得身份与长度。关闭后、发布前核对暂存，目录同步后核对成品。两次均复核存储路径、产物根、线程、调用、预留及单链接私有文件，已失去归属或长度不符时停止发布流程，返回 `unavailable` 且无候选引用。发现变化时不追删，不因另一流单独删除失败而拒绝有效保存。数据文件关闭失败时仅该流返回 unavailable 和 storage_unavailable，不发布引用，不再重复计作归还故障。已确定 sync_failed、无需保存、提前结束或已完成发布时，剩余资源归还失败由 Store 报告，原有结果和已发布对象保持不变。

发布顺序是文件 Sync → 数据文件 Close → no-replace rename → 目录 Sync → result Sync → native output Sync。`ArtifactReferences` 在 result Sync 后授权；对象存在不等于可读。范围读取验证同一 FD 的长度和 SHA-256，UTF-8 不拆字符，无效 bytes 展示为 `\xHH`，stored EOF 与 source_complete 分开。持有 thread journal lease 并验证完整 replay 后才清理本线程 staging/孤儿；已引用对象不按年龄删除。

**每个新增读取的归属判定**由 [ReadWindow](../../internal/session/artifact/read_unix.go) 负责。[模型与宿主共用的入口](../../internal/app/artifact_boundary.go)先在当前线程查已提交引用。Store 先排除已脱离的根和线程，再以父 FD 相对打开调用目录和对象。读前及交付前核对当前存储路径、所持私有目录和本次对象的身份、属主、权限及单链接要求。只在同一个文件 FD 上扫描一次正文，验证长度与完整摘要，空 EOF 页也不省略。检查只证明观察时的归属，不承诺跨多次文件操作的原子快照。

交付前观察到取消保留取消语义。无法确认归属、元数据或读取失败返回 `unavailable`，确认原件后长度或摘要不符返回 `corrupt`。存储读取失败不交付窗口。临时句柄的独立关闭失败由所属 Store 最终报告，不改变已确定的读取结论。宿主正反向新查询都经过同一入口，已交付窗口的渲染、缓存展示和已提交结果的恢复不再访问文件。

App 在启动和 Exec 前核对私有存储与工作区身份，拒绝二者重合或互为祖先。Darwin 在启动时检查其他读写根，Linux 在每次获准执行时检查实际命令来源，冲突返回 `unsafe_storage_layout`。权限 0700/0600 不能替代这一隔离检查。Darwin/Linux 实现 FD 绑定存储；其他平台拒绝打开不具备安全保证的存储，不能据交叉编译宣称运行支持。

TUI 的 Ctrl+O 打开完整 transcript 列表，↑/↓ 选择、Enter 详情、仅 Shell 的 Tab 切换双流、PgUp/PgDn 分页、Esc 返回列表再关闭。详情 ↑/↓ 滚动；Ctrl+C 保持定向中断，审批优先。app 查询 owner 负责取消和等待；protocol 不引用 tool/session。列表最多 50 条、缓存最多四页，换选择或 session 后用 generation 拒绝迟到回复。查询不修改 Provider、catalog 或 journal，文件缺失/损坏仍保留冻结预览。

设计理由见 [ADR-0005](adr/0005-private-command-output-and-host-queries.md)。关键回归包括 `artifact_exec_darwin_test.go` 的双流省略回读、`artifact_resume_unix_test.go` 的双 Provider 恢复等价和 `artifact_owner_test.go` 的阻塞 I/O 所有权。

## 统一记录与结果预算

`domain.TranscriptView` 与 `SemanticHistoryView` 分离。双 Provider 按 native entry/item 输出用户文本、assistant 文本和调用锚点，不暴露 opaque reasoning、参数或 wire。`app/transcript_projection.go` 用原生提交 seq、调用 ID、调用序号与 facade 能力连接 `session.ToolHistoryEntry`，重复或缺失锚点失败关闭。调用输出本身不制造新的显示锚点。

[`resultPreviewLimit`](../../internal/tool/result_budget.go)统一十一项能力的模型预览静态上限。Read、ReadArtifact、Patch、Write 和 Exec 为 256 KiB，Glob、Grep 为 64 KiB，Skill、Question 为 128 KiB，Agent 为 32 KiB，Task 为 1 KiB。未知能力无额度。模型预览按 UTF-8 字节计算，包含页头、引用、标记、改参说明和正文，不含 Provider JSON 包装。分页、命令捕获、输入与文件存储保留独立约束。

回合账本上限为 2 MiB，每个 sample 上限为 512 KiB。最多 64 次调用，两个维度分别为剩余位置留出每项 1 KiB。并行 worker 返回材料，组按原序从账本取额度或使用本位置的活动票据。同步 Pre 和 Post 共享最多 16 KiB 的预留，始终保留至少 1 KiB 基础额度。Exec 候选绑定扣除预留及改参说明后的正文额度。基础结果与反馈增量各自在 Sync 确认后记实际字节，未使用的预留随票据关闭释放。只有 Pre 时在结果处结清，有 Post 计划时在确认终态后结清。Task 成功候选在 writer 接收前取消，沿用原票据，仅计已提交的取消结果。

同轮追加不重置账本。单工具达到上限不影响后续调用的独立上限。回合只剩安全空间时锁定耗尽状态，停止新副作用准入，配对已有调用并提交原生输出，最后以 `tool_result_budget_exceeded` 结束回合。重开时普通单段结果保留较小的合法额度，适用同步预留的结果必须满足原基础额度。缺失结果沿用 Post 计划扣除预留后的额度。没有 Post 计划的补偿必须声明恰好 1 KiB，两种回放都会核对。两类补偿的实际预览含说明最多 1 KiB。

Read 超实际额度返回 `result_budget_exceeded` 并失效旧覆盖证据。ReadArtifact 在已验证窗口上按实际额度渲染，真实游标保证正进度；它不产生 ReadObservation 或递归保存。Exec 审批 fingerprint 包含实际 allowance，保存失败不改写真实退出状态。Patch/Write 的缩减摘要保留真实副作用终态。搜索 metadata 仅保存模型可见 matches；`omitted_matches - model_omitted_matches` 表示采集覆盖省略，与保存对象 complete/partial 独立。

`tool_ready/tool_started/tool_progress/tool_terminal` 是统一活动事件，只有 Shell 产生进度；`transcript_committed` 在 native finalize 与宿主投影更新后发出。TUI 用提交序号上界查询最新 50 项，把 provisional sample 恰好一次替换为 committed 投影；未提交失败文本只在当前进程标为 unfinished。主线按视口裁剪，Shell 三行、相邻成功 Read/Search 去重计数；Ctrl+O 访问完整记录。正文页最多 64 KiB UTF-8，保存页最多 64 KiB raw / 256 KiB escaped，前后翻页不依赖无限缓存，浏览端统一缓存四页。TUI render 不执行 I/O。

Session/native/checkpoint 均为唯一当前无版本格式。headless JSONL 保留独立外部 v1。预算与保存状态都是 result 的必需字段，恢复直接复用冻结 preview。工具调用按 `tool_call_ready`、`tool_approval_decided`、`tool_execution_started` 和 `tool_call_result` 记录适用的持久化事实。UI 活动与提交提示不写入 journal。完整记录词汇见[总体架构中的 JSONL 事实源](overall-architecture.md#102-jsonl-事实源)。

设计与复用依据见 [ADR-0006](adr/0006-tool-transcript-and-result-budget.md)。

## 工具组的确认与清理

独占执行返回后，由调度器在当前位置一次核对直接失败和实际结果、Pre 决定或 Post 终态。Pre 不确定只保留原调用的取消结果。目标不确定且冻结 Post 未启动时，原提交者仅可按真实准入完成未选中路由的跳过，再验证票据已结清。只有位置完整且 writer 健康才按序取消尚未启动的同组调用。出现第二个提交或安装错误立即停止，不从复合错误中恢复写入许可。

[样本提交](../../internal/runtime/sample_commit.go)在 Sync、原生安装与历史投影后交出一组固定位置。组的 ID 表只用于定位。[调度器](../../internal/runtime/tool_scheduler.go)按最长连续只读段和独占调用推进。至多 8 个 worker 各自填充只读材料，提交者按原序处理保存与计费，等待全部退出并关闭所有捕获器。只有已生效的读取观察可授权写入。组内按路径记录失效代次，健康的原生输出安装与历史投影完成后才激活仍有效的观察。

每个批次先核对回执数和序号。序号必须严格递增，并晚于组内已确认的其他调用和 Hook 事实，批次之间允许插入其他记录。恢复在补写前装入原 Post 计划。`tool_execution_started` 的有效回执决定一次派发义务。若随后的 `ToolStarted` 投影失败，停止接纳并用已取消的上下文派发尚未执行的已接纳位置，等待释放，不新开交互、捕获或发布结果。未确认的位置留给恢复。审批只在决定回执核实后授权。

普通结果、审批拒绝、门禁拒绝保留各自的原子批次。结果确认后依次完成适用的 artifact 授权、基础与 Pre 增量计费、证据校验、Task 安装和通知，最后才发布可重入的结果。票据由调用位置持有，存在 Post 计划时等实际路由的同步终态再关闭。末段与终态同批时按批尾序号计一次增量。只有调用顺序、摘要、结果序号、终态和票据均完整，才能[提交原生输出](../../internal/runtime/tool_output.go)。恢复保留原结果来源和序号，跳过已完成的投影、派发和在线计费。

## 结果校验的证据边界

| 入口 | 可核对的事实 |
|---|---|
| `DecodeToolCallResultPayload` 与 draft | 单个对应能力的 metadata 分支、wire、状态与错误码、预览与预算、Pre 反馈、各类型内部约束。Read 使用规范化相对路径，搜索匹配逐条按序对应完整展示行，Exec 的截断标记必须覆盖流统计中的省略。保存描述符核对流、调用和可用的线程身份。未完成批次的完整行也须通过 |
| `ToolCallResultPayload.Domain` | 直接传入载荷也检查联合和输入。实际 ready 决定 Provider ID，门禁决定有效输入。只有身份、能力、wire 与调用字段一致，才交给回放继续校验审批、接纳、费用及执行来源 |
| `ReadonlyMaterial.ValidateInput` 与独占执行 | 在捕获发布前检查只读材料，冻结后检查可见正文。无效的只读材料不授予覆盖证据或引用，按原调用生成有界错误。独占执行另核对原候选，无法确认副作用时保留不确定结果。两种替代都禁止用于已落盘的记录 |

成功和工具执行结果不确定都须有对应调用的 `tool_execution_started`。未接纳的调用和恢复补偿均不得附带实际执行产物，例如退出信息、流统计、搜索匹配或保存引用。请求中的模式、路径等已知信息仍可保留。完整与元数据回放使用同一关联判断。扫描取得的残尾凭据必须等有效前缀通过回放验证后才能用于修复。恢复、预检与缓存重入不读原文件、命令、技能目录或 artifact 内容。

## 当前独占执行不变量

十一项工具的 JSON 输入统一经过 codec 检查。Read/Glob/Grep 的缺省字段保留默认值，显式 null、重复键与有损 Unicode 失败关闭；Patch 的 custom freeform 保留独立语法解析器。

`runtime/exclusive.go` 持有 typed strategy，统一 Patch/Write/Exec 的 started admission、执行一次、关联验证与结果持久化。started 接收前取消不调用 executor；接收后等待确定提交结果，只有成功 Sync 后才执行。健康取消不 poison，无法确认 durable 结果才 poison。

Patch/Write grant 仅满足各自 capability 的 ask，不覆盖 deny 或前置强制人审，且只在 allow_session fact 成功 Sync 后安装。Exec 保持每次单次 ask，不接收 grant。批准来源反映 policy、interactive、headless、session grant、hook 或 interruption。

执行结果必须匹配 invocation ID、Provider call ID、capability、wire kind 与候选 metadata。错配或非法结果保存为原调用的 outcome_uncertain/invalid_tool_result，停止后续副作用并按模型顺序取消剩余调用；已接纳的执行交由原 owner 清理，不重试执行。

仅工具结果或同步 Pre、Post 的不确定事实已确认提交且必要投影安装成功时，调度器才可在禁止新副作用的状态下继续收尾。目标结果和检查结论分开保留。未启动且路由为空的 Post 计划只记一次跳过，不派发脚本。全组按序结算、原生输出 Sync、Finalize 和观察均成功后，追加唯一 `turn_failed(code=outcome_uncertain)`。迟到取消和预算耗尽不能覆盖原因。宿主收到一次 `session_write_failed`，当前 Runtime 拒绝下一轮。

writer 不可写、提交未确认、Finalize 或观察失败，均停止追加。重开时在新租约下按真实前缀补缺。若已配对则不再编码输出，若已存在终态则不再补写。

> 状态：十一项模型工具及三项 mutation 的 PreToolUse 门禁、PostToolUse 检查已实现；已支持后台交接一条获准命令。通用 sandbox 和全工具 artifact 仍待后续推进
> 更新时间：2026-11-18
> 适用范围：Tool Catalog、Provider Tool Wire、Agent Tool Loop、权限与 sandbox、执行调度、结果预算、Session 恢复和宿主展示
> 前置阅读：[总体架构设计](overall-architecture.md)、[产品阶段路线图](../roadmap/product-roadmap.md)、[踩坑与经验记录](../roadmap/pitfall-log.md)

## 1. 文档定位

本文固定 Tool 系统的完整大图、长期边界和分阶段实现顺序，避免多个长周期 change 各自发明一套调用、权限、恢复或结果协议。

本文同时记录已实现基线与后续目标。当前 `internal/tool` 与 `internal/tool/builtin` 提供 Read、Glob、Grep、单个已有 UTF-8 工作区文件 Patch、structured `Write(file_path, content)`，以及 Darwin 和 Linux amd64/arm64 前台启动和手动转后台的 Exec、ReadArtifact、本地 Skill、结构化用户提问、任务进度和支持单项手动转后台的只读委派。十一项能力具有强类型输入/结果、双 Provider facade 和有序调度；Patch/Write/Exec/Question/Task/Agent 都是 exclusive 屏障，只有前三者需要批准。Anthropic 使用 structured `Edit`/`Write`/`Bash`，OpenAI 使用 custom freeform `apply_patch`、structured `Write` 与 function `exec_command`。交互式 Patch 显示完整 diff，Write 区分创建与覆盖，二者默认聚焦 No；Exec 始终只允许单次批准；headless mutation 无匹配 Hook 时普通 `ask` 以 `approval_required` 失败关闭，匹配项优先 `hook_trust_required`；Question 以 `user_input_unavailable` 失败关闭。无适配构建的命令执行返回 `unsupported_platform`，不得无 sandbox 降级。PTY、可写 stdin、全工具 artifact、跨能力通用 SandboxPlanner、主动推理配置和通用后台任务 UI 尚未实现。被动推理阅读已由独立 TUI 切片交付，不属于模型工具。新增 Tool schema、Session record、权限协议或跨包接口仍须独立 OpenSpec change，经过 `propose -> review/confirm -> apply -> verify -> archive`。

参考工程的使用原则如下：

- Claude Code `@anthropic-ai/claude-code@2.1.88` sourcemap 用于理解产品行为、工具展示、权限交互、工具并发和大结果体验。该目录不是官方完整源码，文件组织和内部实现不作为可复制契约。
- Codex 的 Tool 初版参考提交 `c248f6d48b`，Write 切片另核对 `044da98b4` 用于理解 Responses tool wire、工具路由、sandbox、进程生命周期、结果截断和 rollout 恢复。
- EasyCode 的产品体验优先对齐 Claude Code；内核边界选择可测试、可恢复、能支持双 Provider 的方案。两者存在冲突时，不以照搬任一参考工程为目标。

### 1.1 初次选择 Tool 模块的依据

初次规划 Tool 切片时选择该模块，原因不是 Roadmap 顺序本身，而是已有基线刚好满足它的关键前置条件：

1. 双 Provider 已建立原生 history、request compiler、stream reducer 和 prepared sample 边界，可以在不压平 Anthropic/OpenAI 语义的前提下接入两套 tool wire。
2. Session 已具备 append-only JSONL、exclusive lease、durable batch、typed record 和恢复校验，可以承载“副作用前必须持久化”的调用事实。
3. Runtime 已具备 turn owner、取消、输入队列和 Provider stream 清理路径，可以自然演进为多 sample Tool Loop，而不需要另建第二套 agent lifecycle。
4. ContextPlanner、项目指令和 usage 已有稳定来源与 fingerprint 规则，Tool schema 可以作为新的明确来源加入，而不是混进动态 prompt 文本。
5. Tool 是从文本对话走向真实 coding agent 的最短产品闭环，也是 P4 tool schema cache、P6 hooks/skills、P6 MCP 与 P7 Subagent 的共同前置；继续先做上层扩展会迫使它们依赖空接口。
6. 风险可以通过 Read 首个纵向切片控制：先验证双 Provider、多 sample、durable、ledger 和配对，再引入写文件与进程的不可逆副作用。

因此当时选择整个 Tool 系统作为下一能力模块，但实现单位不是“大而全 Tool change”，而是第 14 节定义的分散纵向 change。这个选择同时满足产品价值、依赖顺序和风险可控三项条件。

## 2. 参考工程结论与 EasyCode 取舍

| 关注点 | Claude Code 可观察行为 | Codex 可借鉴内核 | EasyCode 决策 |
| --- | --- | --- | --- |
| 工具定义 | 工具对象同时承载 schema、校验、权限、执行、展示等能力，产品闭环完整 | router、handler、sandbox、approval 的职责更显式 | 拆分 Capability、Facade、Validator、Policy、Scheduler、Executor、ResultCodec 和 Presenter，禁止上帝 Tool 类型 |
| 工具目录 | 工具按模式、权限、实验能力和动态来源过滤后暴露给模型 | 静态 handler 与动态工具统一路由 | 每次 sampling 使用不可变 `CatalogSnapshot`；可见性过滤在请求前完成，执行时仍二次校验 |
| Provider wire | 原生使用 Anthropic `tool_use`/`tool_result`，JSON 参数支持增量展示 | 原生使用 Responses function/custom tool call/output | 保留两套原生 wire 和输入 decoder；只在参数完整后形成共享 `ToolCallReady` |
| 执行时机 | 可在响应尚未完全结束时启动已经完整的工具 block，降低延迟 | 通常先完成 response item 归并，再由 turn loop 执行 | 首版选择“完整 sample durable 后再执行”；以后若引入流内提前执行，必须单独证明 durable、取消和恢复语义 |
| 并发 | 连续且安全的只读工具可并发，结果展示与模型配对稳定 | 并发和串行策略由工具类型显式决定 | 调度可并发，提交给模型的结果严格保持调用顺序；首版只提供 `parallel_read` 与 `exclusive` 两类 |
| 权限 | 交互式 allow/ask/deny、输入修改和模式切换是核心产品体验 | approval 与 sandbox enforcement 分离 | Policy 只做决策，SandboxPlan 约束实际执行；用户修改输入后必须从解析开始重新验证 |
| 大结果 | 对模型展示有预算和替换文案，完整内容可供用户查看 | 截断策略按工具定制，命令输出支持分段和限制 | 区分完整结果、模型预览、artifact 和 UI 摘要；模型实际收到的字节必须持久化，恢复时不得重新计算 |
| 恢复 | transcript 保存工具调用与结果，产品上维持合法配对 | rollout 记录 response item 和 tool output | JSONL 保存 Provider-native item 与共享执行事实；恢复时补齐未闭合调用，不从 RuntimeEvent 反推历史 |
| 幂等 | 调用 ID 用于关联与去重 | invocation ID、turn state 和 rollout 共同约束 | ledger 只承诺自动执行的至多一次；崩溃后的不确定外部副作用不得自动重放 |

最重要的取舍是：EasyCode 采用 Claude Code 的产品闭环，而不复制其单体工具对象；采用 Codex 的安全边界，而不把 Responses 专有数据模型扩散到共享执行器。

## 3. 核心不变量

1. 只有完整、严格解码且通过语义验证的参数才能形成 `ToolCallReady`；draft、delta 和展示中的预览不得产生副作用。
2. Provider-native history 是下一次 sampling、resume 和配对修复的事实依据；RuntimeEvent 只用于宿主投影。
3. 当前模型 sample 的 Provider-native commit、usage 和全部 ready call 必须先作为一个 durable batch 成功 `Sync`，之后才允许开始工具副作用。
4. 每次工具调用都具有 Provider call ID 和 EasyCode invocation ID；执行 ledger 由 invocation ID 唯一定位，不能依赖工具名或参数哈希猜测身份。
5. 自动执行至多一次不等于外部世界严格 exactly-once。已持久化 `tool_execution_started` 但缺少 `tool_call_result` 的调用恢复为 `outcome_uncertain`，禁止自动重试。
6. 并发只改变实际完成时间，不改变模型可见的 call/output 顺序。
7. 每个已提交的 tool call 最终必须产生合法的 Provider-native output，包括成功、拒绝、取消、验证失败和恢复补偿；不得留下悬空配对。
8. Approval 表示“用户同意意图”，Sandbox 表示“内核能强制的能力边界”，两者不能互相替代。
9. 文件类型、权限、symlink 和 workspace containment 必须绑定到实际打开的句柄；路径字符串预检只能作为早期拒绝，不能作为最终安全证明。
10. 完整工具结果、模型预览、artifact 和 UI 展示是四种不同表示；它们必须来自同一次结果归一化，不能在恢复时按新配置重算。
11. Catalog 顺序、schema 序列化和稳定描述必须确定性生成并参与 fingerprint；动态 cwd、时间、随机 ID 和权限临时状态不得污染稳定前缀。
12. 未实现的工具、事件、配置和 capability flag 不得提前暴露给模型、Runtime 或用户。

## 4. 总体架构

```text
                         +------------------------------+
                         |         Agent Runtime        |
                         | sample -> durable -> tools   |
                         +--------------+---------------+
                                        |
              +-------------------------+-------------------------+
              |                         |                         |
      +-------v---------+       +-------v--------+        +-------v--------+
      | Provider Kernel |       | Tool Catalog   |        | Session Writer |
      | native wire     |       | snapshot/schema|        | facts/ledger   |
      +-------+---------+       +-------+--------+        +----------------+
              |                         |
      facade/result codec               | resolved capability
              |                         |
      +-------v-------------------------v--------------------------+
      |                 Tool Invocation Pipeline                  |
      | decode -> validate -> policy -> approval -> sandbox plan |
      |       -> durable start -> schedule -> execute             |
      +--------------------------+--------------------------------+
                                 |
                    +------------v------------+
                    | Result Budget/Artifact |
                    | native output/presenter|
                    +-------------------------+
```

依赖规则：

- `ToolExecutor` 不导入 Provider、Runtime、Session、TUI 或具体终端实现。
- Provider 只消费无 I/O 的 Tool schema snapshot、validated input/output value 和 facade codec，不持有 executor。
- Runtime 是 Tool 与 Provider 的组合根，负责 durable 边界、多 sample 循环和取消所有权。
- Session 只保存版本化事实，不调用 executor，也不根据记录自行恢复副作用。
- TUI/headless 只消费 RuntimeEvent 和受控 metadata，不读取 Provider SDK 类型或 executor 私有状态。
- 动态 registry、codec、策略、缓存和 map 必须由实例持有；禁止使用生产代码包级可变状态。

## 5. 组件边界

### 5.1 ToolCapability

稳定的共享能力标识，例如 `fs.read`、`fs.search`、`fs.patch`、`fs.write`、`process.exec`。它描述权限和调度语义，不直接等于模型可见名称。

Capability 必须声明：

- 当前强类型输入、结果与 validator。
- 副作用分类与调度分类。
- 所需 sandbox capability。
- 默认结果预算类别。
- 是否支持 executor 级幂等键。

### 5.2 ToolFacade

面向指定 Provider/模型的名称、描述、输入 schema 和 wire mode。同一 Capability 可以存在多个 Facade，例如：

```text
fs.patch
  Anthropic: Edit        / structured JSON
  OpenAI:    apply_patch / custom freeform
  Executor:  PatchExecutor
```

Facade 不执行工具，也不自行放宽 Capability 的安全约束。

#### 工具入口与实际操作

[工具目录](../../internal/tool/catalog.go)先检查当前模式声明的名称和 wire，再完整解码。目录冻结时递归检查对象、数组项、必需集合和额外字段策略。Responses 的 `Write`、`request_user_input`、`run_agent` 使用 `strict:true`。`ReadArtifact`、`Read`、`Glob`、`Grep`、`Skill`、`exec_command`、`update_plan` 有可省略字段，显式使用 `strict:false`。custom 和 Messages 不携带 strict。默认十一项、Plan 七项和只读子任务四项共享同一声明，HTTP、WebSocket 和带工具摘要沿用各自目录，无工具探测不附带目录。服务端模式进入稳定指纹，本地一律拒绝非法字段和类型。只有模型原生的搜索目录与命令工作目录将单独的点号解作根，原生参数保持原样。

[编辑解码](../../internal/tool/patch_decode.go)把单文件 `Add File` 和显式空旧串、非空新串且没有全局替换的 `Edit` 映射到只创建的 `fs.write`。编辑更新仍映射到 `fs.patch`。原始入口、wire 和调用 ID 决定原生输出与恢复证据，规范操作决定 Hook、权限及执行。`tool_call_ready` 的 `create_input` 保存来源、路径和内容，与普通 `write_input` 互斥。改写保留来源，`Write` 与通配匹配创建，两个更新别名继续匹配更新。预检从实际句柄识别已存在目标，禁止降级覆盖。候选指纹绑定只创建限制。必须单次人审，拒绝优先，会话授权、自动允许和委托均不能代批。审批通过并持久化后仍需原子排他发布。

### 5.3 Catalog 与 CatalogSnapshot

`ToolCatalog` 在应用启动或显式刷新时组合 built-in 与未来扩展工具，并生成不可变 snapshot。每个 sampling 只绑定一个内容 fingerprint，至少包含：

- 稳定排序后的可见 Facade。
- Capability 与 executor route 的封闭映射。
- schema canonical bytes 与 fingerprint。
- policy/sandbox 所需的静态 metadata。
- 由稳定 facade 名称、描述和 canonical schema bytes 派生的 fingerprint，不包含密钥、绝对临时路径和易变 world state。

当前在线装配由一份 `tool.Binding` 同时提供只读模型目录与对应执行组件。组件完整性在生成目录时校验。离线恢复按当前 Provider facade 身份核验已保存工具事实，只需要纯声明。

模型只能调用本次 snapshot 中可见的工具。动态刷新只能在 sampling safe point 切换 snapshot；已经收到的调用继续使用其原 snapshot 路由，避免同名工具被静默替换。

### 5.4 InputDecoder 与 Validator

`ToolInputStreamDecoder` 归并 Provider-native delta，仅产生无副作用 draft。完整 item 到达后，strict decoder 生成 typed input，再由 Validator 检查语义、边界、大小和组合约束。

禁止导出的核心构造器接受 `any` 或无约束 `map[string]any`。每个当前 capability 必须具有 typed constructor、strict decoder 和 validator。

### 5.5 ToolPolicy 与 Approval

[工作区装配](../../internal/app/tool_binding.go)为完整目录绑定 `ApprovalPolicy`。默认模式可声明全部十一项，Plan 通过 `ForPlanMode` 选择七项。恢复已有调用使用完整目录，切回 Plan 后新采样仍受七项限制。模式选择不产生授权。

| 能力 | Plan 可见 | 合法调用的默认分类 | 调度方式 |
|---|---|---|---|
| Read、Glob、Grep、ReadArtifact、Skill | 是 | `allow` | 连续读取段 |
| Question、TaskProgress | 是 | `allow` | 独占，分别检查交互条件与任务预算 |
| Patch、Write、Exec | 否 | `ask` | 独占，候选和批准分别校验 |

[`Policy.Decide`](../../internal/tool/tool.go) 只接收完整调用。无效调用返回 `deny`。[采样提交](../../internal/runtime/sample_commit.go)先对整组核对 Plan 能力，越界即按协议错误终止。随后预检只消费明确的策略拒绝。即使先前调用已经生成内存身份与草稿，后项拒绝仍丢弃整组采样，不追加部分就绪事实、审批或工具结果。已提交的用户输入保留。

预检返回的 `ask` 只表示内部分类。变更调用必须先持久化就绪事实并生成合法候选，才进入正式审批。是否需要人工交互取决于前置检查、强制人审、授权、委托和宿主能力。已就绪的 TaskProgress 在预算充足时仍须明确获准。自定义策略返回 `ask` 时，该项按原身份提交 `denied / permission_denied`，不启动执行器、不请求审批、不触发工具 Hook，保留上一次成功任务及其来源序号。

当前 Patch/Write 支持单次或本 Runtime 的各自 session grant（受托命令只可批准单次），Exec 只有单次批准；不写配置，不跨恢复。持久规则与批准时改写命令/路径/patch 均未实现，未来需要独立 OpenSpec；改写候选不能继承旧批准。

三个工具共用一个审批收口流程。Runtime 在同一准入边界验证关联身份、候选指纹和实际提供的选项。Stop、interrupt 或 shutdown 与用户决定竞争，先接纳的结果不可改写。显式 Exec Abort 的来源为 `interactive`，内部中断为 `interruption`。批准事实成功 Sync 后才能安装 grant，执行仍独立等待 started 成功 Sync。只有已发布的审批请求收到对应 resolved。

### 5.6 SandboxPlanner

SandboxPlanner 的目标是把验证后的调用转换为实际执行能力计划，Approval 只能接受或拒绝，不能扩大计划。当前 Exec 的纯内存 `SandboxPlanner` 与 Hook 的只读 launch policy 共用 `SandboxPlan` 和 Darwin 启动骨架：冻结经过 descriptor 校验的 workspace、相对 workdir、读写范围、临时/缓存范围、禁止网络的 profile revision 与 candidate fingerprint；Darwin adapter 将其渲染为系统 sandbox profile。Linux 前台执行器消费同一候选，使用本平台的只读根、固定环境和命名空间策略。跨能力、可配置的通用 planner 尚未实现。

批准不能绕过平台不支持或安全 fallback。某平台无法提供声明的强制隔离时，应失败关闭或明确降级为更严格能力，不能仅用提示文本模拟 sandbox。

### 5.7 ToolScheduler

调度器可并发执行同一连续段内的五类 `parallel_read` 调用。Patch、Write、Exec、Question 和 TaskProgress 属于 `exclusive`。前序结果提交并结清预算后才能接纳独占调用，独占结果提交后才放行后序调用。只有前三项需要变更批准。工具组按原始调用顺序一次提交全部 Provider 输出，成功与拒绝可在同组配对。

### 5.8 ToolExecutor

Executor 接收 typed input、受限执行能力和显式生命周期依赖，返回 typed result。它不负责：

- Provider wire 编码。
- TUI 渲染。
- 权限询问。
- Session 写入。
- call 顺序收集。
- 从全局变量查找配置或 registry。

长运行 executor 必须支持取消，拥有唯一 cleanup owner、最终完成信号和可测试的强制终止路径。

### 5.9 ResultBudget、ArtifactStore 与 ResultCodec

结果归一化一次产生：

1. 完整 typed result。
2. 确定性的模型预览或替换结果。
3. 可选 artifact descriptor。
4. 面向 UI 的受控摘要 metadata。

`ToolResultCodec` 只负责把已冻结的模型预览编码为 Anthropic 或 OpenAI 原生 output。artifact 路径不得把宿主绝对敏感路径、密钥或未授权内容泄漏给模型。

### 5.10 ToolPresenter

Presenter 按宿主约定投影 RuntimeEvent，展示差异、进度和 artifact 提示。修改草稿仅在交互 TUI 展示，三种 headless 模式校验后消费，不对外输出。展示层不得参与执行决策，也不得成为恢复事实源。

## 6. 双 Provider Tool Wire

### 6.1 Anthropic Messages

- RequestCompiler 将 snapshot 编译为 Anthropic tools。
- StreamReducer 归并 `tool_use` block 和 `input_json_delta`，只在 block 完整且严格校验后产生 ready call。
- 工具结果编码为对应 call ID 的原生 `tool_result` content block，并保留错误语义。
- thinking、signature、redacted thinking 与 tool block 的原始顺序必须由 native history 无损保存。

### 6.2 OpenAI Responses

- RequestCompiler 根据 Facade 编译 function tool 或 custom tool。
- StreamReducer 分别处理 function arguments 与 custom/freeform input delta，不能套用 Anthropic JSON 假设。
- 输出编码为与原始 call 类型匹配的 function/custom tool output item。
- reasoning、encrypted content、message phase 和 tool item 的原始顺序必须由 native history 无损保存。

### 6.3 共享边界

Provider reducer 最终交付 `PreparedSample`：原生 envelope、usage、按模型顺序排列的 ready calls 和一次性 finalizer。Runtime 在写入前重新验证整个 sample，随后将原生 commit、usage 与 ready call facts 原子 `Sync`。

draft update 可即时发布给 UI，但不进入 JSONL 高频事实流。任何 stream 失败、取消或不完整 item 都不得生成可执行调用。

## 7. 多 Sample Agent Tool Loop

一个用户 turn 可以包含多个 Provider sample：

```text
durable turn_started
  -> Provider sample N
  -> validate PreparedSample
     ├─ 可执行组 durable provider_native_commit + sample_usage + tool_call_ready[]
     │    -> execute calls
     │    -> durable tool result/rejection/cancellation facts
     │    -> append Provider-native tool outputs
     └─ 未执行组 durable provider_native_commit + sample_usage + tool_batch_rejected + provider_native_commit
          -> 已配对，跳过执行，纠错额度耗尽时结束本轮
  -> sampling safe point
  -> Provider sample N+1 或 durable turn terminal
```

规则如下：

- 每个 sample 独立记录 usage，turn usage 只是投影，不替代原始 sample facts。
- Provider finalizer 只在对应 durable batch 成功后执行一次。
- tool outputs 全部 durable 后才能开始下一次 Provider stream。
- 已交付 same-turn steer：队首自动输入可在 tool outputs durable/finalize 后、下一 sample 前提交；strict-next 仍保持独立 turn 和 FIFO 屏障，输入提交不重置 16/64 或结果预算。
- 每个 turn 必须限制最大 sample 数、最大 tool call 数和累计结果预算；达到限制时产生可恢复的明确终态，不能无限循环。

## 8. 执行 Ledger 与崩溃语义

### 8.1 状态机

```text
ready_durable
     |
     +-- policy denied --------------> denied_durable
     +-- approval rejected ----------> rejected_durable
     +-- cancelled before acceptance -> cancelled_durable
     |
     +-- execution_started_durable
                |
                +-- result_durable --> completed
                +-- failure_durable -> failed
                +-- crash/no result -> outcome_uncertain
```

`execution_started_durable` 是副作用接收线性化点：

- 在接纳前确定取消或超时，按原调用位置写入取消结果，不得启动副作用。Patch、Write 和 Exec 已保存的 allow fact 继续有效为历史事实，回放接受后续没有 started 的 `cancelled_before_execution`。
- started append被接受后，即使context同时取消，owner也必须恰好调用一次executor并取得确定结果；若进程崩溃导致无法确认，恢复为 `outcome_uncertain`。
- `outcome_uncertain` 默认生成补偿 output 并停止自动推进，要求用户检查或显式处理；不得把未知当失败后自动重试。
- 工具组无法闭合时结束活动 Runtime，保留 journal 的可恢复前缀。原生 outputs 尚未完整提交时不追加 `turn_failed`。回放根据已提交结果重建预算，只接受有耗尽证据的未启动只读调用预算拒绝。
- 同一连续只读段的全部 started 先于该段首条结果，活动尾部和已闭合记录适用同一规则。独占调用的 Post 或结果票据尚未收口时，保留原失败及前缀，后续未准入调用留给本地恢复。无交互审批能力的 Task 被自定义询问策略拒绝时，保存关联的执行前拒绝事实，不生成审批或执行记录。

### 8.2 幂等承诺

ledger 可以保证同一 invocation 不被 EasyCode 自动执行两次，但无法消除“外部副作用已经发生、结果尚未 durable”的崩溃窗口。只有 executor 对目标系统提供可靠 idempotency key 或可验证提交协议时，特定 capability 才能声明更强保证。

因此文档和 UI 禁止笼统宣称“所有工具 exactly-once”。首版目标是：自动执行至多一次、结果可审计、不确定状态失败关闭。

## 9. 权限、安全与文件系统

### 9.1 Approval 与 Sandbox 分层

权限请求至少应展示：工具能力、规范化目标、风险摘要、预计写入范围和 sandbox 限制。Approval 结果是 policy fact；SandboxPlan 是 executor 的实际强制边界。即使用户批准，未授权网络、workspace 外写入、敏感环境变量和平台不支持能力仍保持禁止。

headless 无交互宿主遇到 `ask` 时默认失败关闭。未来若支持预授权规则，应由配置快照显式提供，不能在后台隐式批准。

### 9.2 文件工具

- workspace containment、类型、权限和 symlink 判断绑定实际打开的 fd/handle。
- Read/Search 使用受限 handle 或从可信目录 handle 相对打开。
- Write/Patch 在目标目录内创建临时文件，验证后原子替换；权限保留、换行、编码和冲突策略由具体 change 定义。
- Patch 必须验证 base evidence，至少能够检测读取后目标变化；静默覆盖并发修改不可接受。
- artifact 写入使用独立受控根目录和 descriptor，不复用任意模型输入路径。

#### 生成中的单文件修改

[冻结目录](../../internal/tool/catalog.go)按本次声明、名称和原生输入形态确认 Patch。[Messages](../../internal/provider/anthropic/edit_draft.go) 按块观察 Edit 的顶层键、转义和完整行，[Responses](../../internal/provider/openai/patch_draft.go) 按原生调用观察单文件更新区块。两者只记录原始累加器内的位置。路径或行失效时永久退回进度，完整解码仍按原生规则处理。观察不读文件，不参与调度、权限或结果配对。

[发布器](../../internal/provider/patch_draft.go)以帧为单位替换整份快照。每次采样最多观察 64 项，普通进度共用 200 ms 间隔，开始、首次非空、首次目标与增删方向、首次省略、失效和收齐即时发布。无新数据不启动计时刷新。路径上限 4096 字节，增删各保留首行和最近两行，每行最多 640 字节。超限仅影响披露，不能绕过完整候选 256 KiB 的审批展示上限。

### 9.3 进程工具

- shell/argv 形式、cwd、环境变量、网络、超时、输出预算和 sandbox 在启动前冻结。
- 启动后由唯一 process owner 管理 stdin、stdout/stderr、取消、进程组终止与最终 wait。
- 当前命令不开放 `write_stdin`。后台控制绑定本次激活和已经批准的调用，不接受 OS PID 作为授权凭证。
- shutdown 超时不等于放弃 owner；必须有明确的强制取消或升级路径，并等待最终完成信号。

#### 当前前台 Exec 契约

- 输入：合法 UTF-8 command 至多 64 KiB；workdir 是 workspace 内相对目录，模型省略、空串和完整的 `.` 统一为根，保留原生调用以核验恢复；timeout 默认 120,000 ms，范围 1,000–600,000 ms。固定非交互、non-login `/bin/sh`，不提供任意 shell、PTY、stdin 写入或模型可操作的后台 handle。
- 权限：完整命令、相对目录、timeout 与能力摘要一起展示；仅 `allow_once/deny/abort`，不继承 Patch session grant。三种 headless 模式均拒绝需要交互的命令，不扩张外部 JSONL 事件词汇。
- Darwin 上 App 显式读取一次宿主环境，只保留 `PATH/LANG/LC_ALL/LC_CTYPE/LC_MESSAGES/LC_NUMERIC`，并确定覆盖 `NO_COLOR/TERM/PAGER/GIT_PAGER/GIT_TERMINAL_PROMPT`。Darwin 将 `HOME/TMPDIR` 固定到 workspace、`GOCACHE` 固定到 workspace 下 `.cache/go-build`；其他宿主变量（包括 API、Authorization、Cookie、代理和内部变量）不继承。
- Sandbox：workdir 检查绑定实际 fd，系统只读资源与 workspace 可读，写入限定 workspace 和 `/dev/null`，网络禁用。系统 sandbox 不可用或初始化失败时失败关闭；初始化 stderr 不进入用户输出或 progress。
- Darwin 的启动屏障保证退出观察建立后才运行命令；先非回收地观察 leader，再处理原进程组，最后唯一 `Wait`。取消/timeout 使用 TERM、250 ms 宽限、必要时 KILL、有界组收口及 1 s 输出排空；最终回收后不再向旧 PID/PGID 探测或发信号。阻塞的最终 Wait 仍由原 owner 持有，不能靠提前返回释放下一 turn。
- Darwin 保证原进程组清理，不承诺任意进程树或后台任务管理。`setsid`/脱离原组的后代可能继续存在，但仍继承 sandbox；保留输出管道导致排空超时则返回 `outcome_uncertain/output_cleanup_incomplete` 并 poison 当前 Runtime。关闭输出后脱离的进程不能据此检测，前台成功不等于任意后代已终止。
- 输出：stdout/stderr 各保留 512 KiB 确定性头尾窗口，模型 preview 至多 256 KiB，固定 stdout 后 stderr 并保证 UTF-8；原始连续前缀按私有 artifact 策略保存。Session 冻结 preview/字节数/截断和退出 metadata，恢复不重新读取或截断。
- TUI：命令标题使用 160 个码点以内的摘要，异常优先显示状态。展开时主线查询仅给出生效命令和结果的有界副本，运行态使用近期输出。整轮变更列表不携带正文和截断标记。`Ctrl+O` 打开完整 transcript 列表，Enter 进入可分页详情，完整命令复用批准信息，终态预览来自 result durable 后的 typed terminal payload；进度不进 Session。`Ctrl+C` 定向中断后保持取消中，直到 cleanup 与 turn terminal 完成才恢复输入。

#### 用户交接已批准的命令

[交互入口](../usage.md#把已批准的命令转入后台)只控制当前挂载内单个已经放行的内置 Shell。前台阶段由 [Exec 策略](../../internal/runtime/exec.go) 根据本组顺序、冻结的 Hook 声明和回执实际额度判定资格。就绪信号来自 Darwin 私有启动确认或 Linux 的实际 Shell 启动帧。只有在两秒后仍未退出且未到原期限时才提示。执行器持续排空两流，按流拼接未完成的 UTF-8 字符。显示文本与原始捕获独立，共用原进程、时限、保存预留和 Wait。

[会话内的执行槽](../../internal/runtime/exec_progress.go)在锁内选择交接或前台退出，取消、等待和写入均在锁外完成。交接提交一次 `backgrounded/user_backgrounded`，完整改参说明和固定回执只占用一次原工具额度。OpenAI 保留调用身份、状态和码，Anthropic 的 `tool_result` 不标错。后续可继续只读、提问和更新任务，修改须在候选准备之前等待。Exec 准入清空已有和待激活的读取依据。后台运行时开始的读批次不能授权覆盖。

[收尾](../../internal/runtime/exec_settlement.go)由回合提交者或空闲控制循环串行执行。原工具组配对后，独立的 `background_exec_finished` 才能绑定来源回合、执行身份和回执序号。确认落盘、安装本地历史并授权输出后才释放修改等待并公布序号。来源线程的详情将模型回执和本地预览分开。派生线程可读继承的预览，不能取得祖先文件的读取权。未结算的切点不可用。恢复先收口原生配对和延后检查，随后仅为孤立回执补一次 `outcome_uncertain/background_interrupted`，不会重跑或发起模型请求。

#### Linux 前台命令隔离

[平台入口](../../internal/tool/builtin/exec_linux.go)仅在 Linux amd64、arm64 构建启用。`linux-workspace-offline-user-cli-inbound` 和 `linux-minimal-command-environment` 绑定最终候选。运行环境不继承宿主变量。目录及用户可见限制见[使用指南](../usage.md#linux-执行条件)。构建声明、实际命令许可和 Hook 执行相互独立。

1. [App](../../internal/app/command_source_linux.go)在执行时用已有的 `Layout.CheckSource` 和配置加载时取得的文件身份，检查每个实际目录与存储、选中配置和独立 Catalog 的关系。禁止多链接和已加载文件替换，缺失配置仅核对已有祖先。校验通过回调注入，工具层不读取配置、会话或凭据。
2. [启动器](../../internal/tool/builtin/sandbox_launch_linux.go)绑定已打开的工作区、工作目录与[真实来源](../../internal/tool/builtin/sandbox_sources_linux.go)，复核受信别名、对象和挂载表。要求非特权身份、本地受支持文件系统和可确认的挂载关系。出现嵌套挂载、同一挂载点堆叠、额外同设备挂载、非根映射或无法确认的来源即拒绝。旧视图的句柄只用于比对。
3. 宿主在批准并接纳执行后选择一次准备方式。首次缺少发行版规则或工具时，[原生路径](../../internal/tool/builtin/sandbox_mount_linux.go)用独立 user、mount、PID、network、IPC、UTS 空间，非递归克隆来源并私有化传播，切根后核对 cwd，锁定 securebits 并撤权。选定后失败不切换路径。
4. [发行版路径](../../internal/tool/builtin/sandbox_bwrap_linux.go)采用 Claude Code 的独立会话与父进程退出约束、Codex 的固定描述符绑定与 PID 1 监督。宿主[核对受信目录和文件](../../internal/tool/builtin/sandbox_program_linux.go)，用固定句柄执行系统工具。无 proc 的私有根通过 `--ro-bind-fd` 复用正在运行的映像。`/usr/bin/easycode` 沿用系统读根。读根外只接受受信的 `/usr/local/bin/easycode` 或[按正在运行的映像核验的用户单文件](../../internal/executor/linuxinstall/identity_linux.go)。后者按实际路径逐级检查，安装目录固定到描述符并参与私有存储检查、交接和最终放行复核。不从 PATH 或当前 HOME 猜测来源。程序在 `/.easycode-init` 可见，不复制文件或挂载安装目录。
5. 发行版工具创建六类独立空间。[内层入口](../../internal/tool/builtin/sandbox_init_linux.go)恢复父进程死亡信号，[宿主](../../internal/tool/builtin/sandbox_identity_linux.go)只在首次通知接收内核凭证和 pidfd，核对父子关系、AppArmor、映射、能力、no_new_privs、内外层实际执行文件及[最终视图](../../internal/tool/builtin/sandbox_view_linux.go)，再确认读根与授权位置仍然一致才传命令。以目标句柄的挂载编号关联同一挂载空间的传播属性。工作区可写，系统目录只读。只允许四个核准字符设备按用途读写。拒绝 `shared:`，允许仅接收上游事件的挂载，放行后宿主挂卸载可能改变可见内容。
6. 两条路径的 PID 1 在固定线程核对工作目录、关闭附件并应用[系统调用白名单](../../internal/tool/builtin/sandbox_filter_linux.go)。Shell 只继承空输入和双流。[控制通道](../../internal/tool/builtin/sandbox_control_linux.go)分开准备、就绪、放行、真实启动、前台退出与拒绝。就绪后复核来源和最终绑定。`process.Owner` 从交接开始计时，串行裁决放行与停止。放行后至多转发一次 TERM，250 ms 后按 pidfd 升级。内层回收前台和孤儿，宿主只等待直接子进程一次，双流独立排空。
7. 内层身份发布与强停按本次调用原子裁决。强停先到则关闭准备发送方向，已接管时先停内层。外层退出不能代替内层回收。若工具已自行转交内层的强停退出码，必须同时有本次向存活的内层发送强停信号成功的记录及两层退出证据，才能确认主动停止。未经核验的句柄不用于发信号，身份尚未接管时等待准备通道对端全部关闭。确认未启动时不报用户退出码，真实非零退出按原样报告。失证时按 `outcome_uncertain` 封闭本次执行，保留命令详情的检查提示。后台、原生输出配对和恢复复用原链路。
8. 工作区、系统读根与核验所需的安装父目录共用存储检查。复核因取消中断时保留上下文错误，停止交接或放行。[进程所有者](../../internal/executor/process/owner.go)在尚未放行、本次上下文已取消且最终等待确认同一原因时认定取消。已接纳的超时、清理不确定及真实退出优先。

[显式检查](../../internal/tool/builtin/sandbox_check_linux.go)只接收有期限的上下文。它为固定的 `/bin/true` 建立[独占空目录](../../internal/tool/builtin/sandbox_workspace_linux.go)，从计划组装到启动、双流排空、等待和回收都使用上述执行链。普通命令仍须验证完整候选和应用存储，检查不创建工具调用、审批、Session 或 artifact。检查阶段只在当次执行边界记录，`Done` 后才结合放行、Shell 启动、真实退出和清理形成报告。发现替换、非空目录或不确定结果时保留现场，拒绝递归清理。普通命令不会隐式运行检查，历史提示只读已提交结果。

该切片选择 Exec 优先于整文件 Write，是为了补齐已有“读取/搜索 → Patch → 执行验证 → 总结”的真实闭环。Claude Code 2.1.88 的 Bash 批准、默认 No、命令摘要/展开详情指导产品交互；Codex `c248f6d48b` 的 unified_exec、Seatbelt 与进程 owner 分层指导内核边界。两者均只读参考：不引入 Claude Code 的流内提前副作用，也不提前复制 Codex 的 PTY/后台句柄；当前保留双 Provider 原生 call/output 语义，并以 durable started 作为执行接收点。具体证据和范围取舍见 `add-command-execution` 的 proposal/design。

回归入口：`internal/tool/builtin/exec_darwin_test.go`、`exec_detached_darwin_test.go`、`process_execution_test.go`、`internal/runtime/exec_fault_test.go`、`internal/session/exec_writer_test.go`、`exec_fixture_test.go`、`internal/app/exec_interactive_unix_test.go`、`exec_failures_darwin_test.go` 和 `internal/tui/command_detail_test.go`。Darwin 保留真实命令与 race 测试，Linux 见[专项验收](../testing.md#linux-前台命令验收)。Windows 尚无命令适配。

## 10. 结果预算与 Artifact

每个 capability 选择显式预算策略，而不是全局粗暴截断：

- Read 优先保留请求行范围和定位信息。
- Grep/Glob 保留稳定排序后的前后命中，并报告省略计数。
- Exec 可保留头尾窗口、退出码和 stderr 摘要。
- Patch/Write 返回确定性 diff/摘要，不回显整个文件。

命令输出 artifact 已按下述顺序落地；推广到其他工具仍需独立 change：

1. 先把完整结果按策略保存为权限受控 artifact。
2. 生成确定性的模型预览和替换原因。
3. 将“模型实际收到的预览字节 + artifact descriptor + 截断元数据”写入 durable fact。
4. 恢复时复用已保存预览，不根据新预算重新截断。

Exec 从首字节暂存双流，各保存最多 16 MiB 连续前缀；小输出完全内联时尝试删除暂存。搜索工具在扫描上限内增量保存选中原文，并冻结最多 64 KiB 的确定性首尾预览。Exec 冻结最多 256 KiB 预览和 complete/partial/unavailable/not_needed 保存状态，恢复不读对象、不重新截断。JSONL 是事实源，artifact 是按 descriptor 校验的私有数据，Catalog 快照只做可重建索引。详见 [命令输出存储与查询](#命令输出存储与查询)。

### 10.1 Write 已实现边界

`WriteInput` 严格拒绝缺字段、null、重复键、未知字段、非法 Unicode 与尾随 JSON；原始及规范编码均限 1 MiB。`ReadExecution` 是 Read executor 唯一返回值，携带原有 preview 和完整/不可用观察联合。在同一安全 fd 上比较读取前后 identity、mode、size、mtime/ctime，摘要使用原始 bytes。offset=1、到 EOF 且未按行/总预算截断才可能产生证据；Read 仍限 2000 行、单行 2000 码点、preview 256 KiB、文件 16 MiB。

Runtime 的观察表仅由 turn owner 操作，上限 1024，按输出提交顺序淘汰。worker 返回固定 call slot；result durable 不代表模型已见结果，只有全部 native outputs Sync 且 finalize 后才激活。同 sample Read 不能预授权 Write。Patch/Write started、Write conflict 与失败/截断 Read 使相应路径的当前和待生效观察失效；无法确定失败路径时清空观察。Patch 后的新 Read 可在 outputs 提交后生效。正常跨 turn 保留已生效证据，poison、关闭和恢复清空；Exec 等独占调用沿已实现的观察失效边界处理，不为未来能力暴露空接口。

`WritePreparer` 只读，冻结 operation、基本权限、`FileBaseEvidence`、祖先目录 identity、最多 16 层待建目录、精确 final bytes、完整转义预览和 fingerprint。覆盖要求先前完整 Read、文件可读可写且无特殊权限位；同内容报 `write_no_changes`。审批用 `patch / write-create / write-overwrite` 强类型展示，控制字符可见转义后的完整展示不超过 256 KiB。Write 与 Patch grant 独立，Write allow fact 成功 Sync 后才安装 grant。

`WriteExecutor` 在 fd 相对路径上重开并复验，私有 owner 写入完整暂存文件、设置权限、Sync。创建使用 Darwin `RenameatxNp(RENAME_EXCL)` / Linux `Renameat2(RENAME_NOREPLACE)`，绝不回退为普通 rename；已有目标覆盖使用最终基线复验后的同目录原子替换。缺失目录先准备私有树并从叶到根 Sync，再一次发布首个缺失组件。新文件 `0600`、目录 `0700`，覆盖只保留基本 `0777`，不承诺 owner/ACL/xattr 保留。

发布前取消保留原目标。确定发布后完成父目录 Sync 和清理，迟到取消不改写确定成功。发布结果无法确认、目录 Sync 或 cleanup 失败返回 outcome_uncertain。Runtime 停止后续副作用，已确认的组按上述收尾规则配对并关闭，遗留缺口由恢复补偿。owner 只清理身份匹配的自有暂存项。SIGKILL 可留下私有暂存项，resume 不访问它们。

Patch 和 Write 共用暂存所有权校验。发布前在实际文件句柄上核验权限，并从已打开的目录核对暂存项身份。Patch 另外复验 canonical 父目录及目标的 base evidence 后执行替换。发现暂存项身份不匹配时保留陌生目录项和正式目标，无法确认清理时报告结果不确定。

[整批拒绝](../../internal/tool/rejection.go)只接受完整、安全且可明确分类的文件调用。原因限定为 `file_path_prefix`、`patch_context_header`、`patch_missing_base`、`edit_replace_all_create` 和 `file_no_change`。同伴为 `batch_not_executed`。未知入口、错误 wire、任一硬错误或重复 ID 都在采样提交前失败。已声明工具的参数错误仅投影固定英文指引。拒绝组按原生顺序生成错误输出，Responses 使用对应的 custom 或 function 输出，Messages 的每项 `tool_result` 标为错误。四条记录共同 Sync 并一次安装，不产生执行、审批、Hook 或任务记录。

同轮至多一次纠错。拒绝成员占用 64 次调用总额，反馈每项至多 1 KiB，计入 512 KiB 样本与 2 MiB 回合预算。采样仍受 16 次上限约束。第二次拒绝组持久化后以 `turn_failed` 和 `file_correction_exhausted` 结束。恢复先从真实参数复核原因，再逐字节核对输出，覆盖检查点之前的历史。若已配对后缺终态，仅在本地闭合中断。展示使用独立的 `not_run` 条目，`file_correction_started` 仅在流打开后短暂显示。

当前无版本的唯一结构中，`tool_call_ready` 保存必要 WriteInput，包括 content，`tool_call_result` 只保存冻结摘要与 operation/byte/line/created-directory metadata，不重复保存 base/final 文件或候选 diff。审批仍用 `tool_approval_decided`，执行仍用 `tool_execution_started`，不新增 Read observation record。恢复验证按连续只读组与独占屏障检查顺序，不能要求所有调用先 started 后 result。

测试入口：`internal/tool/builtin/write_unix_test.go`、`internal/tool/builtin/write_crash_unix_test.go`、`internal/runtime/write_test.go`、两家 Provider 的 `restore_test.go`，以及 `internal/app/write_e2e_test.go`、`internal/app/write_resume_test.go`、`internal/app/write_stream_test.go`。macOS 已运行真实发布、竞争与进程崩溃测试。Linux arm64 已运行进程所有权及会话续写定向回归。Linux 和 Windows amd64 已交叉编译，发布和故障行为按实际运行平台记录。

### 本地 MCP 工具

`mcp.call` 是共享能力，每个已选声明有独立模型名和参数约束。工具定义、输入证据和实际派发绑定分别由 [MCPDefinition](../../internal/tool/mcp_definition.go)、[MCPReadyEvidence](../../internal/tool/mcp_evidence.go) 与 [MCPBinding](../../internal/tool/mcp_catalog.go) 协作。模型名不用于反推原始身份。内置工具顺序稳定，动态条目独立排序。Plan、独立摘要和 headless 没有动态后缀。

每次调用沿用有序工具组和独占派发。只有 `tool_call_ready` 同批提交后才允许询问。用户仅可批准一次。审批和 `tool_execution_started` 依次确认写入，最后由连接持有者裁决取消和发送。失效先于人工答复时，`tool_approval_decided` 以 `mcp_invalidation` 记录拒绝，与未派发结果同批。没有可信终态时按 `outcome_uncertain` 收口，剩余调用只补配对。MCP 不经过工具 Hook 授权或会话放行。`mcp_call_progress` 仅携带调用身份和数值，不写 Session。

`tool_call_result` 保存唯一规范结果、预览和预算。最多 1 MiB 正文，预览在共享账本内另限 64 KiB。文本按 UTF-8 边界缩短，结构化值超限仅显示说明。完整保存时以 `mcp_result` 引用供 ReadArtifact 和终端分页。恢复用同次 ready、审批及原生调用证据校验，原有结果不重算，缺口不重发。见[固定崩溃切点](../../internal/runtime/mcp_call_test.go)。

## 11. Session 事实与 RuntimeEvent

| 信息 | Session durable fact | RuntimeEvent | 说明 |
| --- | --- | --- | --- |
| Provider 原生 sample | 是 | 可投影摘要 | 下一请求与恢复事实 |
| ToolBatchRejected | `tool_batch_rejected` | 无执行事件 | 每项保留原生身份、有序位置、原因、冻结反馈与字节数，不分配 invocation |
| ToolCallReady | `tool_call_ready` | `tool_ready` | 副作用前置事实 |
| 权限请求与决定 | 决定是；瞬时 UI 状态否 | 仅交互宿主 | 决定影响恢复，动画不影响 |
| 执行开始 | `tool_execution_started`，先于对应执行 | `tool_started` | ledger 线性化点 |
| 结果/拒绝/取消/不确定 | `tool_call_result` | `tool_terminal` | 保证 call/output 配对 |
| Patch 生成进度与片段 | 否 | `patch_draft_updated` | 采样内临时替换，不授权、不回放 |
| 高频 stdout/stderr chunk | 默认否 | 可节流发布 | 完整内容按 artifact 策略处理 |
| 模型预览字节与截断元数据 | 是 | 可投影 | 恢复必须精确复用 |
| 同步前后置计划、运行和门禁 | 是 | `hook_activity`，信任请求和响应仅瞬态 | Hook started 不等于工具 started |
| 同步审批与后台工具检查 | `hook_run_started`、`hook_run_finished` | `/hooks` 最近状态 | 只配对真实准入，不重放脚本 |
| 六种纯观察 | 否 | 当前实例内存状态 | 不进入原生历史或模型请求 |
| Question 题目/冻结答案 | 复用 ready/result | `user_question_requested/resolved` | 未提交草稿不保存，回答不授权 |
| UI 展开、焦点、spinner | 否 | 本地状态 | 不进入协议与缓存 |

当前 Session/native/checkpoint 不含格式版本、canary 或兼容门禁，只有一个当前 strict decoder。`tool_approval_decided` 保存 typed `decision_source` 和安全展示 metadata（capability、相对目标、Exec timeout），不保存 PID、绝对路径、宿主环境、输出 chunk 或底层 cause。Exec 恢复时，未决定批准为 `session_interrupted_before_approval`，allow 但未 started 为 `session_interrupted_before_execution`，started 无结果为 `outcome_uncertain`；均不重试命令。

稳定发布前新增或修改 record kind 时，直接替换唯一 current fixture，并让旧开发 shape fail closed。即使未来稳定发布也不自动授权兼容设计；只有用户明确要求后，才经 OpenSpec 定义历史 fixture、兼容窗口、退出条件和迁移验证。既有 append-only records 不得在 resume 原地改写。

## 12. 配对修复与恢复

恢复器按 Provider-native history 和 ledger 判断：

- 有未收口 Hook plan 时，优先用冻结计划补偿取消/Hook 不确定和目标工具 cancelled；不加载配置、不请求信任、不启动 Hook。Question 没有批准前置；ready 取消、started 缺失结果为不确定、已保存答案原字节复用。
- `tool_call_ready` 已 durable 且无批准的 Patch/Write/Exec：补 `cancelled/session_interrupted_before_approval`；已允许但无 `tool_execution_started`：补 `cancelled/session_interrupted_before_execution`。不调用 policy/preparer/executor。
- 已有确定结果：只重建 Provider-native output，不重复执行。
- `tool_execution_started` 已 durable 但无确定结果：标记 `outcome_uncertain`，生成确定的补偿 output，禁止自动重跑。
- 权限拒绝、验证失败和取消：生成与 Provider call 类型匹配的错误 output。
- output 已 durable 但旧turn没有terminal：不重复output，只补写失败终态。
- 所有未完成工具turn在补齐call/output pairing后写入且只写入一个 `turn_failed`。

恢复阶段只允许纯内存Provider output编码与Session append/Sync，不得调用executor、不得建立Provider stream，也不得自动继续旧turn的下一sample。只有后续真实用户输入可以发起新请求；该请求必须保持native item顺序和tool call/output pairing，并与相同reconciled history不经重启构造的canonical bytes及fingerprint等价。无法等价时必须停止推进，不能通过扁平消息或RuntimeEvent猜测补齐。

## 13. 能力分期

### 13.1 P3 核心能力

- Read、Glob、Grep 已实现强类型输入与结果、双 Provider facade、Unix 文件执行边界和最多 8 路有序并行。三项沿用工作区默认策略，完整合法调用归为允许。
- Edit/structured patch 与 OpenAI `apply_patch` freeform facade：已实现单文件 Patch、批准及 Unix 原子替换。单文件创建走独立的只创建 Write 路径。
- Write：已实现新文件/空文件/缺失父目录链创建、完整 Read 后覆盖、独立批准与强类型 create/overwrite 结果。
- Exec：Darwin 和 Linux amd64/arm64 已实现前台执行、单次批准、隔离、取消与超时、输出预算、进度与详情。交互用户可将符合条件的命令转入后台，并通过 `/ps` 查看或停止。缺少适配或隔离条件时拒绝执行。
- `write_stdin`、PTY、独立于会话的后台进程控制：待各自定义输入、授权和资源所有权后实现。
- allow/ask/deny、approval：已实现 Patch/Write/Exec 闭环；当前命令 SandboxPlan 覆盖 Exec/Hook 的不同策略，不等于通用跨能力策略引擎。
- ledger、配对恢复和通用结果预算：十一项能力均已实现；覆盖所有工具输出的统一 artifact 仍属于后续范围。
- 完整工具输出后的 sampling safe point 已接入 same-turn steer；只领取队首自动输入前缀，strict-next 保持屏障，输入提交不重置 sample/call 上限。

### 13.2 已交付扩展与后续范围

- Skill：已通过 `add-local-skills` 接入 `skill.read`，两家 structured facade 均为 `Skill`，复用只读调度和 durable ledger；不执行脚本，不提升权限。
- TUI 命令/Skill 首词补全只读取冻结展示元数据并编辑草稿，不调用 `skill.read` 或加载正文；正式提交继续使用原有显式附件准备与来源校验。没有新增模型工具、执行权限或持久化字段，见[输入补全规格](../../openspec/specs/tui/input-completion/spec.md)。
- 本地 MCP 已支持逐次授权和动态工具目录。远程传输、外部认证与 Elicitation 留待独立设计。
- P7 支持同批最多两项前台只读委派。普通交互聊天允许将[独立的一项转入后台](../../openspec/specs/runtime/background-subagent/spec.md)，结算后提示一次，空闲时不启动模型。批量交接、自动派发与子线程接管尚未开放。
- 已接入四种工具命令 Hook、其余生命周期事件、独立信任与文件委托、受限原生插件声明和手动重载。P6 后续包括远程 MCP、自动热加载与其他[事件缺口](../roadmap/capability-status.md#hook-后续缺口)。
- 完整跨平台 sandbox 矩阵：P8；P3 只实现已验证平台能力并对其他平台失败关闭。

## 14. 推荐的 OpenSpec 纵向切片

下列名称是纵向切片；批准与 Patch 已合并交付，Exec 为补齐测试验证闭环先于 Write 实现。后续项仍须单独提出。

| 顺序 | 推荐 change | 主要闭环 | 明确排除 |
| --- | --- | --- | --- |
| 1（已实现） | `add-read-tool-loop` | 单个 Read 的 catalog、双 Provider wire、durable ready/result、ledger、一个多 sample 回合 | 并发、写入、shell、通用动态 registry |
| 2（已实现） | `add-search-tools-and-ordered-parallelism` | Glob/Grep、连续只读并发、按调用顺序提交 | 写工具和复杂调度 DAG |
| 3–4（已实现） | `add-approved-file-patch-flow` | allow/ask/deny、headless 失败关闭、完整 diff、双 Provider Patch、base evidence、原子替换与恢复 | diff artifact、任意文件写入 facade |
| 5（已实现） | `add-file-write-tool` | 新文件/整文件写入、原子替换、权限与冲突策略 | 命令执行 |
| 6（已实现） | `add-command-execution` | Darwin 前台 exec、单次批准、进程 owner、取消、超时、输出预算、sandbox 与 TUI 详情 | PTY、后台控制、artifact、非 Darwin 执行 |
| 7（已实现） | `add-command-output-artifacts` | 双流私有保存、ReadArtifact、独立历史与有界分页、恢复等价 | 全工具预算、自动过期 |
| 8（已实现、已归档） | [add-background-process-control](../../openspec/changes/archive/2026-12-27-add-background-process-control/proposal.md) | 已批准命令的手动交接、输出查看、单项停止、独立结算与退出回收 | PTY、`write_stdin`、自动转后台、跨会话控制 |
| 9（已实现） | `add-tool-transcript-and-result-budget` | 各工具预算、artifact、持久化模型预览、恢复等价 | 远程 artifact 服务 |
| 10（已实现） | `add-same-turn-steering` | tool output 后 safe point 注入、缓存与历史语义 | 任意时刻抢占 Provider stream |
| P6（已实现） | `add-local-skills` | 本地目录、显式附件、按需正文和原生恢复 | plugin/system 来源、fork 与热加载 |
| P5（已实现） | `add-structured-user-questions` | 双 Provider 问卷、回答预算、离线补偿与历史 | 自动代答、MCP elicitation |
| P6（已实现、已归档） | [add-pre-tool-use-command-hooks](../../openspec/changes/archive/2026-11-20-add-pre-tool-use-command-hooks/proposal.md) | 独立信任、Darwin 只读检查、四类事实和恢复 | 本切片限于同步 PreToolUse |

首个 change 选择 Read，而不是先搭建“完整通用框架”，原因是：

- Read 能最小闭环验证 catalog、两套 Provider wire、多 sample Runtime、Session durable batch、ledger 和 result codec。
- Read 的副作用风险低，便于先证明恢复与配对语义，再引入写入和进程不可逆性。
- 一个真实消费者足以驱动必要接口，避免提前制造空 Facade、万能 registry 或没有退出条件的抽象。
- 首个 change 仍必须包含拒绝、取消、重放、崩溃点和双 Provider request golden，不能退化成只会调用 `os.ReadFile` 的演示。

## 15. 测试与验收矩阵

每个相关 change 至少覆盖其触及的行：

| 维度 | 必须验证 |
| --- | --- |
| Provider wire | Anthropic/OpenAI request golden、随机 SSE chunk、半包、UTF-8、未知事件、取消和断线 |
| Schema/cache | catalog 排序、canonical schema bytes、filesystem/registration 顺序扰动后的 fingerprint 稳定性 |
| 输入 | partial delta 不执行、strict decode、大小上限、未知字段、修改后重新验证 |
| Ledger | 拒绝、取消、重复 invocation、started 后崩溃、结果 Sync 失败和 `outcome_uncertain` |
| 并发 | 只读并发、exclusive 屏障、乱序完成但顺序提交、无 sleep 的确定性调度测试 |
| 文件安全 | traversal、symlink、TOCTOU 故障注入、实际 handle 类型/权限检查、原子替换失败 |
| 进程安全 | 启动失败、取消、阻塞 stdout、原进程组清理、脱离组限制、shutdown timeout 和唯一 owner |
| 结果 | 工具特定截断、artifact 失败、secret redaction、恢复复用相同模型预览字节 |
| Session | 不可变 fixture、尾部半行、lease 竞争、repair、live/restored 下一请求等价 |
| 宿主 | headless approval 失败关闭、TUI 固定尺寸 snapshot、RuntimeEvent 不改变请求事实 |

任何实现完成前必须通过 `make verify`，并核对 OpenSpec、总体架构、Roadmap、踩坑记录和实际 record vocabulary 一致。

## 16. 尚需由具体 Change 冻结的参数

当前已冻结每 turn 最多 16 个 sample、64 个 tool call、最多 8 路只读并行，以及搜索 64 KiB preview、walker 深度 64/目录项 200,000、Grep 50,000 文件/256 MiB 累计扫描预算。Write 已冻结 1 MiB 输入、256 KiB 完整审批、64 组件路径、16 层缺失目录与 1024 项完整 Read 观察表；编码、换行、权限和冲突策略见 10.1。Exec 的输入、超时、输出、环境与平台隔离策略见 9.3。以下尚未实现的参数由首次消费者所在 change 给出默认值、配置面和测试：

- 交互进程与 PTY 的输入、模型预览，以及通用 artifact 和累计上下文预算。
- approval 规则的持久范围和过期方式。
- 更多 Linux 发行版、文件系统与其他操作系统的命令隔离适配和原生验证。
- 超出基本文件权限范围的 ACL/xattr/owner 保留、二进制写入与跨平台等价策略。
- 可配置 shell/argv、网络授权、CPU/内存配额及任意后代进程 containment。
- `outcome_uncertain` 的用户恢复命令与宿主交互。

在对应 change 批准前，不得通过隐藏默认、占位配置或未消费的 event kind 抢先实现这些选择。

输入召回复用已有语义视图，独立限制为 100 条和 8 MiB，不能用 transcript 短预览作为召回正文。Shell 详情查询完整命令与冻结结果，存在引用时异步预取首个保存页；预取同样计入最多四页的缓存，失败不替换原冻结结果。


### Skill 完整正文预算

`Skill` 接受 `{skill,args?}` 或 `{skill,resource}`，两种输入互斥，资源限制为同来源的规范相对路径。主文档和资源各最多 64 KiB，参数最多 16 KiB，最终包装正文最多 128 KiB；成功预览必须完整，sample/turn 额度不足时返回 `result_budget_exceeded`，不截断技能指令，也不保存为隐藏 artifact。资源结果明确标为资源读取。

## 任务进度的当前边界

`task.progress` 是第十项能力，两个 structured facade 为 `TodoWrite` 和 `update_plan`。`tool.TaskInput` 持有封闭来源 profile；`domain.TaskUpdate` 只持有规范任务和说明，`TaskProgressState` 为 none/clear/snapshot。OpenAI 的可选 explanation 使用显式服务端 `strict:false`，本地仍严格拒绝未知/null/重复字段；其余入口依照[各自声明](#工具入口与实际操作)选择模式。模式属于稳定 Catalog 身份。

TaskExecutor 只构造完整候选，不持有当前清单。任务沿现有 exclusive strategy、ordered scheduler 和 budget ticket 提交，无普通 approval/grant 或 mutation Hook。成功确认最多 1 KiB，只含英文计数；完整 metadata 受规范 64 KiB 与实际 Session/native 编码预检。writer 接收成功结果前取消，复用同一 ticket 写唯一 cancelled；接收后等待确定 Sync。只有成功结果 Sync 后才安装真实 result sequence 的当前投影与通知，失败保留旧清单。

ready/result 使用现有 `tool_call_ready/tool_call_result` 的强类型分支，工具历史保存实际 `ResultSequence`。恢复只补偿或补原 outputs，不重新执行任务。每个 compaction_started 前缀归约期望状态，两家在线/离线 reader 都核对 checkpoint 的任务来源、完整规范内容及确定性宿主包装；包装不含 source/profile，真实模型 generation 独立保留。

当前清单不进入普通 TurnInput。source-free SHA-256 stamp 进入现有 committed_history metadata；none 省略，clear 与 snapshot 不混淆，相同内容不同来源不改 stamp，不增加 token 估算或来源种类。宿主查询和显示不改请求或 fingerprint。Ctrl+O 从每次调用冻结的输入/结果生成完整只读详情，沿用四页/每页 64 KiB 查询缓存。
