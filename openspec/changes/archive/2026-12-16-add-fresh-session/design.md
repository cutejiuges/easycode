## Context

### 为什么先补这里

[能力清单](../../../../docs/roadmap/capability-status.md)和 [P2、P4、P5 计划](../../../../docs/roadmap/product-roadmap.md)列出了会话交接与上下文管理的现有入口。`internal/tui/chat_resume.go` 只接收恢复、最新分支和历史分支，`internal/session/branch_stage.go` 要求切点已有用户提交。`/compact` 又必须保留摘要。空白上下文目前只由 `internal/app/session_service.go` 的根会话创建入口提供。见 [提案](proposal.md)。

| 候选 | 直接收益 | 当前依赖及取舍 |
| --- | --- | --- |
| 聊天内新根会话 | 同项目连续做独立任务，保留随时返回的入口 | 直接复用已有根记录、许可、原子发布与首屏校验。两家均能做请求级回归 |
| 常驻状态栏 | 减少查看预算的操作 | `/status`、`/usage` 已提供按需快照，实时刷新与窄屏布局可以单独推进 |
| 跨 Provider 切换 | 用另一家模型继续任务 | 需要目标配置、摘要分支、取消和恢复的一整套新约定，不能搬运不透明推理 |
| MCP、后台任务或子代理 | 扩充工具或并行工作 | 仍缺独立连接、任务或子线程的生命周期与授权边界，不能用现有前台任务列表代替 |

### 参考工程核对

只读核对 Claude Code 2.1.88（`a8a678c`，下表相对 `restored-src/src/`）与 Codex（`3cf6869a24`，相对 `codex-rs/tui/src/`）。按用户从敲命令到重开旧会话的顺序比对。

| 决策点 | 源码和行为 | EasyCode 的选择与理由 |
| --- | --- | --- |
| 命令和焦点 | Claude Code 的 `commands/clear/index.ts`、`clear.ts` 在本地执行，别名有 `new`、`reset`。Codex 的 `slash_command.rs`、`chatwidget/slash_dispatch.rs` 将 `New` 和 `Clear` 分开派发，均接受名称并有运行限制，前者可进入工作树选择 | 采用 Claude Code 的直接切换，保留 Codex 可选标题和忙时拒绝。只占用 `/clear` 和 `/new`，不新增工作树选择或 `/reset` |
| 视图和状态 | Claude Code 的 `commands/clear/{conversation,caches}.ts` 清空消息、文件观察、部分缓存及计划标识，回到原工作目录，保留部分后台任务并重写模式等元数据。Codex 的 `app/{event_dispatch,history_ui}.rs` 分开处理清屏、延迟行、浮层与新线程 | 两个入口都在接管后换掉应用的聊天投影。保留工作文件和终端环境。旧任务留在旧线程，不能跨越实例执行或交付，目标从 Default 开始 |
| 身份与落盘 | Claude Code 的 `bootstrap/state.ts`、`utils/sessionStorage.ts` 在换 ID 后重置文件指针，`materializeSessionFile` 等到首条用户或助手消息才建档。Codex 的 `app/session_lifecycle.rs` 先启动线程，在 `adopt_fresh_session` 中另行 `thread_set_name`，失败可以单独提示 | 空会话也须能立即按 ID 找回。首批元数据和可选标题在同一次发布中可见。代价是即使取消进入，也可能多出一个可恢复的空会话 |
| 输入归属 | Codex 的 `app/session_lifecycle.rs` 先准备后暂停输入并处理原线程。`app/tests/new_session_tests.rs` 中 `replacement_failure_keeps_current_task_and_restores_input` 和 `fresh_session_saves_input_restored_by_a_queued_interrupt` 分别验证替换失败、延迟中断返还 | 沿用单个前台会话的约束。接管前仍处理源结果，出现待处置输入就撤销切换。原稿和返还文本各归其位，不悄悄转投目标 |
| 计划、权限与 Hook | Claude Code 的 `commands/clear/conversation.ts` 在重置前运行结束 Hook，重置后立即处理 `SessionStart(clear)`。`screens/REPL.tsx` 另有明确携带方案的流程。Codex 的 `app/new_session.rs`、`app/session_lifecycle.rs` 重新选择启动设置和权限 | 只为旧实例增加 `SessionEnd(clear)`。目标按现有首个合格输入触发启动 Hook，沿用当前项目的冻结来源，独立取得权限。普通新建不携带方案、不启动实施 |

### 现有实现需要补齐的边界

| 位置 | 直接复用的风险 | 约束 |
| --- | --- | --- |
| `internal/tui/composer_history.go`、`model.go` | 普通上下键历史只存正文，恢复时丢掉 `HasSkill`。历史中的同名技能或普通正文可能被当成新建命令 | 只给两个冲突首词保留既有输入意图，见[补全规格](specs/tui/input-completion/spec.md) |
| `internal/app/picker_owner.go`、`internal/runtime/hook_observers.go` | `Accept` 先成功，`activate` 稍后才登记退役原因。中间遇到关闭时，控制循环可能先按 `shutdown` 退役 | 将接管和原因登记作为同一个决定，见[许可规格](specs/runtime/input-control/spec.md)和[生命周期规格](specs/extension/lifecycle-hooks/spec.md) |
| `internal/app/picker_owner.go`、`internal/tui/chat_shell.go` | 分支结果通过候选一致性检查后才保留，旧的单条提示又兼任返回入口。候选损坏或连续失败可能覆盖可用的 ID | 将可信的发布结果、当前返回入口与本次候选分别处理，见[交接规格](specs/tui/session-picker/spec.md) |
| `internal/app/session_service.go` | 正式恢复只对已识别的分支重验发布持久性。无来源标记的空根无法事后区分创建入口 | 对满足初态形状的根统一重验，见[新根规格](specs/session/fresh-session/spec.md) |

## Goals / Non-Goals

- 一次交互请求仅创建一个目标。明确区分已保存、已接受切换、已允许输入三个时点。
- 复用同一个交接 worker、权威的空闲检查和存储发布路径。数据来源按会话语义分开，保持已有分支精确复制与恢复补偿的约束。
- 保持默认启动方式、headless 输入分派、模型协议、记录结构及现有项目扩展加载策略。范围不涉及工作树切换、删除会话、回滚工作文件、跨线程召回或自动提交首条消息。

## Decisions

### 1. 命令、历史输入与焦点

`internal/tui/completion.go` 在启用交接的命令目录增加 `clear` 和 `new`，参数提示均为 `[title]`。`/help`、`/skills`、文件候选与提交共享交互命令识别。保留 `domain` 中跨宿主保留名集合，避免改变非交互的同名技能。沿用 `completion_state.go` 的精确高亮规则，只在新近输入完整命令时调整高亮，用户随后主动选择的项优先。

按以下顺序处理一次按键，复用 `model.go`、`chat_resume.go` 和 `rewind_draft.go` 已有的分派。

1. 先看当前焦点、粘贴与换行键。只有普通编辑器中的独立 Enter 能发起创建。小屏隐藏、已关闭或过期的候选无法把缩写解释成新建。可见候选的 Tab 只填入，Enter 保留原始后缀并按高亮项分派一次。
2. 首词仍受保护时，正文和显式 Skill 意图优先于命令及其补全。恢复的语义视图已有 `SemanticMessage.HasSkill`，当前已接纳的输入也有原首词意图。仅对冲突首词在有界召回条目中保留正文或显式技能标识，不保留技能正文或附件。沿用相邻同文折叠并取最近一次的意图。不得用文本相等代替来源判定。普通上下键召回与返还取回都不新加发送确认，`/rewind` 未编辑的草稿仍按原要求确认。实际改掉首词才解除保护。缺失的显式 Skill 按既有错误路径处理。
3. `domain.SplitInputHead` 分出真实后缀，按现有分支标题规则先区分省略和全 `Zs`，其余交给 `domain.ParseSessionTitle`。保留控制字符交给校验，防止 `TrimSpace` 吞掉非法字符。精确命令标题末尾的反斜杠为文字。`/clear 修复导入 @parser` 只设置标题。若用户起初编辑的是普通正文，迟到的文件候选也必须随编辑目标失效。
4. 发起前保存补全前的草稿、字素光标、回顾位置与适用意图。复用 `handoffBusy` 与现有控制等待检查。发起时和收到准备结果后、请求接受前都检查源的待确认、排队、领取、取回、返还输入和未决变更，包括 Plan 实施等待启动。接管前旧代次仍消费匹配的控制结果，不能让准备视图吞掉返还文本。发现冲突即停止接管，先收妥本次结果并清理，再恢复编辑器。仅恢复编辑快照，保留期间到达的有效输入、运行结果及仍有效的计划，不用旧模型副本覆盖新状态。

### 2. 保存、接受交接与激活

`internal/tui/session_picker_types.go` 增加独立的新建操作。请求绑定请求号、源线程和可选标题，不携带预选目标、范围或历史切点。宿主另行关联源实例、匹配许可与生成的目标身份。用现有 `pickerOwner` 顺序执行，`chat_shell.go` 只消费匹配当前请求、阶段和聊天代次的结果。三处决定有不同的责任人和可撤销范围。

| 决定 | 通过条件 | 通过后必须完成的工作 |
| --- | --- | --- |
| 接纳发布 | 宿主持有匹配的空闲许可，源仍健康，目标已校验和同步，宿主和本次尝试未取消 | 仅接纳一次，绑定实际生成的 SessionID 与 ThreadID。锁外排他发布，等待实际发布结果。取消只能阻止后续接管 |
| 接受交接 | 源仍持有本次许可且是当前实例，双方存活，尚未取消，无本地输入冲突。候选与已保存结果、期望身份、标题、根关系及空首屏完全匹配 | 以登记源退役原因成功为接受点。此后不再退回源。等待源 Hook、worker、控制流、writer 最终 Sync、Close 及租约释放 |
| 激活目标 | 源关闭成功，宿主未退出，目标仍可用且属于同次接受 | 由宿主授予实际对话提交权并激活实例，TUI 核对同一身份再挂载，递增聊天代次，显示新会话后允许编辑。退出时由实际持有资源的宿主清理 |

#### 许可与候选校验

`internal/runtime/resume_permit.go` 的 `ReserveHandoff` 增加新建意图。唯一控制循环裁决输入准备、队列、操作收尾和后台 Hook 结算。只有拿到可用许可才生成目标、暂存或装配。沿用原请求，不用生成的 ID 改写它。新根的两个 ID 各自不同于源，标题与请求一致，无父线程。分支保留源 SessionID、不同的 ThreadID 及有效分支标题。`LoadInitialTranscript` 成功只说明页有效，新根还要核对页面确为空、无更早历史且来源与候选一致。已保存但候选错误时拒绝接管，不从候选倒推发布结果。

#### 退役与关闭竞争

在 `internal/app/picker_owner.go` 的接受路径内完成最后一次检查，通过已持有的许可在源控制实例登记唯一退役原因。登记与 `closeHookOwner` 读取并固定原因共用同一同步边界。若源已开始退役，则拒绝本次交接。只允许在有界内存临界区内确认请求、状态及原因，登记成功后不得再走可失败的接受步骤。返回成功或唤醒执行交接的 worker 之前，原因已固定。实际脚本、通知、等待和资源关闭均在锁外。接管与退出沿用同一个清理 owner，等待超时也不转让所有权。放弃候选只做资源回收，未获提交权的目标不触发结束 Hook。

| 发生点 | 目标与提示 | 源与清理 |
| --- | --- | --- |
| 拒绝或接纳发布前取消 | 未创建，忙碌或输入错误保留原稿 | 如已暂存，仅清理可证归属的对象并确认释放许可 |
| 接纳发布后、取得保存结果前取消 | 等待发布结果，不能先报取消成功 | 冻结输入直至本次清理结束 |
| 确定发布失败或无法证明是否持久 | 前者未创建，后者说明不确定并给完整目标 ID | 不重试、不删除可能已发布对象。仅在清理确认且源健康时返回 |
| 已保存、接受前取消、返还输入或首屏失败 | 保留目标和恢复命令，不把标题写入源 | 先关候选再释放许可，返回健康源并保留编辑状态和返还输入 |
| 接受前源失效、清理或释放无法确认 | 保留真实发布结论 | 宿主终止，不能重开源输入或激活候选 |
| 接受后源关闭受阻、失败或宿主退出 | 已保存。Esc 不回退，Ctrl+C 请求退出。未激活的候选由原 owner 关闭 | 阻塞时等待最终结果。关闭失败或退出时停止交接，保留已确定的 `clear` 原因，执行仍受 Hook 健康和预审规则约束 |

### 3. 根会话发布与崩溃恢复

`CreateRootJournal` 直接在正式路径写入首批。若先调用它再改名，其他读者可能看到无标题的中间状态。`PrepareBranch` 又需要已有用户输入的前缀和 `thread_forked`。保留两种不同的业务准备过程，只共享创建初始记录和安全发布的机制。

1. **准备。** 在 `internal/session/lifecycle.go` 提取根元数据草案构造，普通启动和交互新根共享。`GenerateRootIdentity` 生成两个 ID。复用现有批次编码，必要时从 `writer.go` 提取纯编码步骤。序号 1、2 为同批 `session_meta` 和根 `thread_meta`，有显式标题时序号 3 为独立 `session_title_updated` 批次。用 Loader 和 ReplayPlanner 核对全部已提交记录、目标身份、启动目录、Provider、标题及无待修复尾部。下一序号分别为 3 或 4。
2. **发布。** 从 `internal/session/branch_stage.go` 复用同目录私有文件、排他租约、文件 Sync、不可覆盖改名、正式路径复核、目录 Sync 及同步后复核。目录和文件安全检查绑定实际打开的描述符，复核借用工作区和存储目录身份。保留 Darwin、Linux 的平台限制，缺少保证时停止。仅确认发布后才能把同一租约转给 writer、打开目标原文存储及进行维护。源 writer 不参与根内容生成。
3. **恢复。** `internal/app/session_service.go` 的可写恢复路径统一适用，包括聊天选择器、直接 `/resume`、CLI `--resume`、`--continue` 及既有 headless 恢复入口。先在同一租约下完成现有严格加载、身份、适用的目录约束、兼容性及回放校验。仅当合法已提交前缀恰为上述根初态时复用持久性重验，普通启动创建的同形根也适用。依据真实批次与记录种类，不靠文件长度、标题、时间、Catalog 或有无可见转录判断。存在可修复尾部时仍须先重验正式路径、文件 Sync 与目录 Sync，失败保持原字节、禁止 repair、补偿、启动 writer 和原文维护。保留分支原有重验，其他已有内容的根沿用原恢复路径。
4. **发现。** 沿用 Catalog 的只读协调、忙碌条目处理和按最新提交时间及 ThreadID 的排序。持有租约时不保证立即可列出。释放租约后，满足目录、family、wire 和 model 条件的空根也可能被 `--continue` 选中。列表与预览均不做修复或代替正式打开的持久性确认。

| 中止时刻 | 重启后的依据 |
| --- | --- |
| 私有暂存尚未改名 | 仅有非正式名称，枚举忽略。正常撤销只删除能证明归本次所有的暂存文件，崩溃后不按名称批量清理 |
| 已改名，目录持久性尚未证实 | 正式条目可能存在或缺失。只校验实际存在的正式条目，缺失按既有找不到处理，不补建、不自动再试 |
| 保存确认后，首个输入前 | 初态已是完整合法的根，可按原 ID 恢复。无需接管标记，也不因曾经取消切换而隐去或删除 |

### 4. 按既有装配路径隔离状态

`internal/app/picker_executor.go` 根据明确的操作选择新根或分支准备，沿用 `openChatResourcesWithHooks` 和 `finishPickerCandidate` 组装资源及首屏。`internal/app/app.go` 要在普通启动的空 `resumeThreadID` 分支前识别交互创建。由宿主明确选择新根暂存，准备或发布失败直接交付该次结果，禁止退回 `service.create` 造成第二次创建。普通启动与新根复用空 `NewConversation` 和初始状态。仅传入新根所需的启动快照、实际目标身份和已确认的 writer，禁止从源历史或 UI 投影构建请求。准备上下文只负责本次操作，候选生命周期归宿主所有，成功移交后结束准备不能取消目标。

| 范围 | 归属和验证 |
| --- | --- |
| 终端宿主 | `chatEnvironment` 持有已验证的工作区、存储根、配置对应的项目指令、Skill 和 Plugin 来源。使用宿主冻结的配置与最近一次完整发布的 Hook 声明，不重新扫描或从失败重载取半份结果。关闭源不能关闭借用资源 |
| 新实例 | 新建 Provider、原生对话、控制循环、工具策略、任务、统计、编辑器及文件查询。沿用启动推理设置，从 Default 开始。即使源处在 Plan，目标也没有待审方案、实施确认或自动首条消息。`newWorkspaceTools` 可借用工作区句柄，`runtime.readObservations`、原文引用、批准、委托和 Hook 信任均须独立 |
| 旧实例 | 取得可用许可前完成已接纳后台任务的必要结算，以结算后的源 journal 作为不变性基准。已完成但仍待投的反馈只留在未退役的源实例，已取消工作不重启。重新进入旧线程时恢复已提交事实，按新激活身份建立临时状态 |
| 生命周期 | `internal/domain/hook_event.go` 和 `/hooks` 在 SessionEnd 增加 `clear`，两种命令共用。已预审匹配项受原健康条件和时限约束，观察不写日志事实。目标创建、展示和查询均不触发 SessionStart。直接激活后首个合格对话使用 `startup`，单独恢复即使无回合也走 `resume`，不增加启动事件的 `clear` 匹配值 |

#### 双 Provider 首轮请求验收

以同一已保存目标初态的独立副本，分别验证直接继续和恢复后提交。固定工作区来源、实际输入、推理设置、上下文与 Hook 交付内容、请求形态和缓存策略，逐 Provider 比较 canonical bytes、原生项及顺序、稳定前缀和请求指纹。使用无附加内容或有效输出相同的 Hook 来检验等价性，单独验证不同启动原因。Anthropic 保留断点和 TTL，OpenAI 仅在启用线程键时由目标身份派生 `prompt_cache_key`，关闭时省略。首次 WebSocket 请求使用完整窗口，不携带源 `previous_response_id`。不通过删除字段凑等价。`internal/runtime/cache.go` 的 `fresh` 与 `restored_baseline` 用于解释来源，服务端命中率和返回用量也不是请求等价条件。

### 5. 结果交付与返回入口

宿主在实际发布路径保存创建种类、请求身份、已核验目标和发布分类，后续候选校验、装配、取消、关闭失败都不能改写这份结论。既有分支与新根共享这段交付逻辑，分开处理各自的身份约束和文案。TUI 只接收候选校验与展示所需信息。`prepared` 和 `Accept` 均不算已告知用户。

成功挂载只显示新会话身份、已有的标题行和简短的英文提示。不要让 `chat_shell.go` 单凭曾经挂载过聊天就显示 `Resumed`。同目录与跨目录示例如下。

```text
New session <new-thread-id>
Return to previous session with /resume <source-thread-id>

New session <new-thread-id>
Open the original directory with a compatible configuration.
Run easycode --resume <source-thread-id>
```

- 使用源已校验的 `creation_cwd` 与当前规范化启动目录比较。跨目录时沿用选择器的安全文本处理，仅在本地详情显示受限的来源目录。命令只拼接已校验的完整 ID，不构造 `cd` 命令、不改变工作目录。
- 当前激活实例保留一次直接返回入口，另有最近一次未进入目标的结果。例如从 A 进入 B，创建 C 后取消，B 中同时能找回 A 和已保存的 C。未发布失败不覆盖已有可定位结果。下次成功切换再按新来源建立返回信息。借用 Ctrl+G、滚动与 Esc，缩小时保留可发现的详情入口，极小尺寸放大后仍能读完。无无限历史栈，不把提示写进 transcript。
- 复用宿主串行交接和终端返回结果。一次创建形成可查看的结果并结束交接后才允许下一次创建，上一请求的报告按请求号确认。由 `internal/app/session_picker.go` 对照同一请求的最终投影和终端运行结果。挂载成功或返回源且完整提示已安装、终端正常输出时，无需 CLI 重复报告。更晚的尝试不得冒认上次结果已交付。终止、输出失败或确认缺失时，`cmd/easycode` 在最终清理后用安全诊断补报仍未确认的已保存或不确定结果，保留原失败优先级。只包含创建种类、分类和完整目标 ThreadID，不含目录、标题、内部错误正文或敏感数据。输出失败边界允许重复提示，禁止重复创建。进程硬崩溃时只能依赖磁盘恢复。

## Risks / Trade-offs

- **误发本地命令或旧草稿**。同时覆盖普通召回、受保护回填、取回、不可见候选及补全后取消。从 A 到 B 再恢复 A 时，旧 A 与新 A 的线程 ID 相同，仍须用激活身份和 UI 代次隔离迟到结果。
- **同一操作被误报成两次创建或丢失结果**。扩充现有发布和 owner 屏障测试，覆盖接纳两侧的取消、目录 Sync 失败、接受后执行交接前退出、旧实例关闭等待及结果交付失败。继续用已有分支的路径替换测试验证共享机制。
- **启动和恢复的状态混淆**。用本地可控服务比对两家请求、用量及工具资格，单独检查 OpenAI WebSocket 首次完整请求、目标成功后回到源。验证空白根和带标题根在租约释放后的发现与恢复。
- **测试维护成本**。初始 `make test-ratio` 为业务 95,192 行、测试 61,589 行，脚本 4,933/4,933 行。优先扩充现有 Go 链路，不新增受版本管理的测试脚本或调整预算。复用现有 PTY 工具进行专项实机验证，记录实测耗时和终端恢复证据。

## Migration Plan

本变更沿用唯一当前日志结构，无迁移步骤。升级说明标明同名 Skill 的美元前缀入口、SessionEnd 新增的 clear 过滤值及空会话对最近排序的影响。回退代码前，使用新过滤值的用户需移除相应声明，避免旧版本拒绝该配置来源。已保存的新根和源会话继续按原记录结构恢复。
