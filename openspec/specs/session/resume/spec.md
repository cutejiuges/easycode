# session/resume Specification

## Purpose

定义根会话的创建和根线程及分支线程的恢复行为，使用户能在进程重启后安全恢复同一 Provider 的可见对话与原生续写状态，同时明确拒绝不兼容配置、损坏历史和隐式 Provider 转换。

## Requirements

### Requirement: Interactive chat creates a stable root Session identity

未指定 resume 的交互式 Chat SHALL 为逻辑 Session、root thread 和每个 turn 生成全局唯一且格式可验证的标识。Session 元数据 SHALL 记录 root thread、创建时间、Provider family、wire、model、根服务标识 `service_id` 和创建时规范化的绝对 `creation_cwd`，但 MUST NOT 记录 API key、base URL、Authorization、Cookie、敏感 Header、Profile 名称、密钥引用名或配置文件路径。服务标识的推导和分支逐段归属遵循 `session/jsonl-store`。

默认 thread journal SHALL 位于 Session 数据根的日期目录中，并以 thread ID 定位；Session 数据根必须可在测试和宿主装配时显式注入，不得依赖可变全局状态。

`creation_cwd` 只作为 Session 与未来可重建索引的非敏感业务元数据。本切片 MUST NOT 根据该字段自动切换进程工作目录、把 cwd 不同解释为 Provider 不兼容，或用它替代后续工具阶段定义的 canonical workspace root 与路径权限边界。

#### Scenario: Start a new interactive Session

- **WHEN** 用户使用有效配置启动普通交互模式且未指定 resume
- **THEN** 应用创建彼此关联的 session ID 与 root thread ID，并让后续 turn 使用该身份
- **THEN** 持久化元数据只包含恢复所需的非敏感配置摘要和创建 cwd

#### Scenario: Keep creation cwd as metadata only

- **WHEN** 用户从不同 cwd 显式恢复一个当前文本 Session
- **THEN** 应用不因 cwd 不同而自动 `chdir` 或拒绝 Provider 历史恢复
- **THEN** Session 中的 cwd 不进入 Provider request、cache fingerprint 或连接配置

#### Scenario: Keep request cache inputs independent of Session location

- **WHEN** 相同对话使用不同 Session 路径、时间戳或日志设置运行
- **THEN** 这些动态字段不进入 Provider request 的稳定前缀或 cache fingerprint

### Requirement: User can continue the most recent compatible thread

CLI SHALL 提供显式布尔参数 `--continue`，在进入 TUI、创建新 Session 或发起 Provider 请求前协调 Session Catalog，并从当前规范化 `creation_cwd` 中选择 Provider family、wire、model 和线程有效服务标识与当前配置完全一致的最近根线程或可恢复分支。分支以自身最新提交记录参与排序，尚无后续记录时以本线程已提交的 `thread_forked` 或 `thread_summary_forked` 为准。候选 MUST 按最后 committed record 的 `updated_at` 降序、canonical thread ID 降序确定；`--continue` 不得使用文件 mtime 排序，不得解析 symlink 获取另一个 cwd，也不得在本切片中运行 Git 或扩展到其他 worktree。

`--continue` 与 `--resume <thread-id>` MUST 互斥；同时指定 SHALL 作为 CLI 用法错误在读取或修改 Session、打开 Catalog、加载 Provider 配置或调用 Provider 前以退出码 `2` 失败。未找到兼容候选时 SHALL 返回安全英文 `session_not_found`，不得创建替代 Session；存在其他 cwd 或不兼容 family/wire/model 或有效服务不同的 Session 不构成候选。

Catalog 只负责选择 thread ID。选择后应用 MUST 调用与显式 `--resume` 相同的路径，重新取得目标 journal 的连续 exclusive lease，重新执行 Loader、ReplayPlanner、配置兼容检查、Provider 恢复、interrupted-tail 补偿和 writer transfer；Catalog row 不得替代任何恢复校验。取得目标 lease 后 MUST 重新按实际记录核对规范化创建目录与本次启动目录的精确匹配，以及 Provider 三元组和线程有效服务标识。若已选择目标当前 busy，应用 SHALL 返回 `session_busy` 而不得静默选择更旧 thread；若 reconciliation 遇到无法分类的未索引 busy journal，自动选择 SHALL 以 `session_busy` 失败而不是假定它与当前选择无关。

#### Scenario: Continue the latest compatible Session

- **WHEN** 当前 cwd 中存在多个可恢复根线程或分支，且至少两个与当前 family、wire、model 及有效服务均匹配
- **THEN** `--continue` 选择 durable `updated_at` 最新的兼容 thread，并通过现有 resume 路径恢复它

#### Scenario: Ignore another cwd and incompatible provider configuration

- **WHEN** 全局最近 Session 位于不同 `creation_cwd`，或其 family、wire、model、有效服务任一项与当前配置不同
- **THEN** `--continue` 不选择该 Session，并继续在精确匹配候选中确定最近 thread

#### Scenario: Resolve an equal-time tie

- **WHEN** 两个兼容候选具有相同的最后 committed timestamp
- **THEN** `--continue` 确定性选择 canonical thread ID 较大的候选

#### Scenario: Reject continue when no compatible Session exists

- **WHEN** 当前 cwd 中没有可完整验证且与当前配置兼容的根线程或分支
- **THEN** 应用在创建 Session、进入 TUI 或调用 Provider 前返回 `session_not_found`

#### Scenario: Reject a selected busy Session

- **WHEN** Catalog 选择的最近兼容 thread 已被另一个进程持有
- **THEN** 现有 resume 路径返回 `session_busy`，且应用不回退到更旧 thread、不调用 Provider、不修改目标 journal

#### Scenario: Revalidate after catalog selection

- **WHEN** Catalog 选择完成后实际打开的目标 journal 损坏、身份不符、Provider 配置不兼容，或同 ID 文件已换成创建目录不同的有效 journal
- **THEN** descriptor-bound resume 重新校验并安全失败，不修复、不切换目录、不请求模型

#### Scenario: Continue a recently created branch
- **WHEN** 同工作区的兼容根线程与分支共用逻辑 Session，且分支的 `thread_forked` 是两者最新的本线程提交事实
- **THEN** `--continue` 选择分支的 ThreadID。分支被占用时返回 `session_busy`，不退回根线程

#### Scenario: Select the newest thread for the actual service
- **WHEN** 同目录中根 A 创建的跨服务分支 B 比根更新，两个服务的模型与协议完全相同，分别以 A、B 的配置继续
- **THEN** A 只选择 A 的最新兼容线程，B 只选择 B 的最新兼容线程。清空并重建 Catalog 后结论一致。若已选日志与目录中的绑定不一致则拒绝，不另选更旧线程

#### Scenario: Direct restore and automatic discovery have different scopes

- **WHEN** 指定目标的合法日志独立可用，未索引的父线程租约被占用
- **THEN** 匹配配置的显式 `--resume <thread-id>` 不依赖父线程的租约或索引。`--continue` 在全局协调不能确认最新线程时按现有规则返回 `session_busy`，不绕过协调或回退

#### Scenario: 首轮前按目标配置继续摘要分支

- **WHEN** 同一 API 前缀同时支持两种协议，摘要分支只有第 1 条创建记录，按其目标配置筛选时它是最近的兼容线程
- **THEN** `--continue` 选中该摘要分支并重新核验日志。使用源协议的配置不会选中它，源端较晚的独立生成结算不改变目标的排序时间

### Requirement: User can explicitly resume a recoverable thread

CLI SHALL 提供 `--resume <thread-id>` 选择已有根线程或可恢复分支。应用 MUST 在进入 TUI 或发起网络请求前解析标识、定位 journal，并在读取首个 record 或执行任何尾部 repair 前取得该 thread 的跨进程 exclusive lease。load、repair、ReplayPlanner、配置兼容检查、Provider 事务式恢复、interrupted-tail 补偿和后续 writer MUST 使用同一连续所有权窗口；成功恢复后 lease MUST 保持到活动 writer 完成关闭，不得在 load 与续写之间关闭后重新打开 journal。

缺失参数、无效标识、不存在的 thread、不可恢复的 thread、损坏或不受支持的 Session MUST 返回安全英文错误，不得静默创建新 Session 或回退为空会话。当目标 thread 已被另一个进程持有时，resume MUST 在读取后 repair、Provider 恢复、TUI 启动或网络请求前以稳定英文 `session_busy` 失败；失败路径 MUST 释放自身临时资源且不得修改 journal bytes、创建替代 Session 或影响现有 owner。

`--resume` MUST 始终使用调用方提供的 thread ID，不得把缺失或无效值解释为 `--continue`。用户未指定 `--resume` 或 `--continue` 时，应用仍 SHALL 创建新的 root Session，而不是隐式选择最近历史。根线程与分支均使用启动工作目录及其现有工具权限；显式 CLI 恢复不切换目录。分支恢复仅 SHALL 打开该分支 journal，验证其中的根元数据或摘要起点、完整本地前缀、血缘及当前线程身份，沿用同一描述符接管续写，不读取或获取父线程的 journal lease。

#### Scenario: Resume an existing root thread

- **WHEN** 用户传入一个存在、完整且未被其他进程占用的 root thread ID
- **THEN** 应用在一个连续 exclusive lease 下加载全部 committed records、恢复原 Session/thread identity 并启动同一 handle 上的 writer

#### Scenario: Reject an unknown thread

- **WHEN** `--resume` 指向不存在或格式无效的 thread ID
- **THEN** 应用在网络请求前失败且不创建替代 Session 文件

#### Scenario: Reject a concurrently active thread

- **WHEN** 另一个进程已经持有目标根线程或分支的活动 writer lease
- **THEN** 当前 resume 返回稳定英文 `session_busy` 错误且不进入 TUI、不调用 Provider
- **THEN** 目标 journal 的长度、checksum、尾部状态和全部 bytes 保持不变

#### Scenario: Resume after the previous owner exits

- **WHEN** 先前 owner 正常关闭 writer 或进程终止后，用户再次 resume 同一 thread
- **THEN** 新进程可以取得 lease，完整校验 journal，并从最后一个 committed record 的下一 seq 继续

#### Scenario: Do not implicitly continue

- **WHEN** 用户正常启动 EasyCode 而没有传入 `--resume` 或 `--continue`
- **THEN** 应用创建新的 root Session，而不是自动加载最近历史

#### Scenario: Resume an explicit branch independently of its parent
- **WHEN** 用户显式恢复分支的完整 canonical ThreadID，父 journal 已移出存储根，或父线程由另一进程持有活动 writer lease
- **THEN** 应用仅在分支的连续独占 lease 下验证本日志的起点、适用的继承前缀与最新分支边界，恢复共享的 SessionID 和分支自己的 ThreadID，向分支续写时从其最新已提交记录的下一 seq 开始
- **THEN** 分支验证和接管期间不读取、修复或清理父 journal 及其输出存储

### Requirement: Resume requires compatible Provider configuration

所有可写恢复入口 SHALL 核实当前配置的 Provider family、wire、区分大小写的实际 model 以及由有效 API 前缀派生的服务标识。前三项须与本日志起点的 Provider 绑定完全一致。普通根起点使用 `session_meta`，跨 Provider 摘要起点使用 `thread_summary_forked` 中的目标绑定。服务标识须与从该起点逐段验证到当前线程的有效服务完全一致。根 ThreadID、父线程来源及其 API 前缀不能替代目标绑定。服务绑定对单目标文件、纯环境和命名项一视同仁。API key 与地址只从此次有效配置取得。名称、传输策略、凭据引用或密钥轮换本身不改变服务匹配。同一 API 前缀仅按密钥区分账号时，不能保证账号隔离，禁止将本地匹配描述为账号已验证。恢复使用本次选定凭据，不查找原配置名或回用旧凭据。继续执行已有目录限制、推理与预算、原生历史及 checkpoint 验证。禁止使用 Profile 名、显示缩写、服务探测、Catalog 或用户输入替代该校验。

兼容性检查 MUST 在同一独占租约下按实际日志重新执行，早于修复、补偿、writer 接管、产物维护和任何模型请求。完整合法但不匹配的目标以安全英文 `session_incompatible` 拒绝，保留原文件全部字节，释放本次资源，不泄露地址、摘要、密钥引用或配置路径。缺少必需服务字段或分支链非法按损坏日志处理。不得自动选配置、换服务、改写身份、降级到旧读取方式、转换原生历史、生成替代根或分支。转移原生历史或跨 Provider 创建摘要分支仅适用 `session/branch` 的独立交互授权流程。

#### Scenario: Resume with refreshed credentials

- **WHEN** 目标与当前配置的 family、wire、model、服务均相同，改用另一 Profile 名、轮换密钥或仅改变 API 前缀末尾的字面斜杠
- **THEN** 应用用本次连接及策略继续原生历史，新凭据、配置名不进入 Session 或模型输入。即使两个凭据属于不同账号，同一前缀仍按同一服务处理，不能据此宣称账号一致

#### Scenario: Reject a Provider mismatch

- **WHEN** 当前配置的 family、wire 或 model 与日志起点的目标配置不符
- **THEN** resume 在网络请求前失败且原 journal 保持不变
- **THEN** 系统不尝试把原生历史转换为另一 Provider 或模型

#### Scenario: Reject a retargeted name even with an unfinished tail

- **WHEN** 同名 Profile 保留协议和模型，地址从同域的一个租户前缀改为另一个，用户按完整 ID 恢复已有待补偿事实和半行尾部的线程
- **THEN** 即使目标已通过 probe 也拒绝，不修尾、不补偿、无请求，旧线程仍可在原服务按原规则恢复

#### Scenario: Recover only the authorized branch

- **WHEN** A 授权携带原生历史到 B 后在 B 产生新历史，再以 A 配置直接恢复 B 分支，或用 B 配置恢复 A 根
- **THEN** 两次均拒绝。B 配置可以独立恢复 B 分支及其同服务子分支，无须查找父日志或再次授权原切点，后续发往 A 仍需一次新的跨服务分支授权

#### Scenario: 同址跨协议也必须核验目标

- **WHEN** 源与目标服务标识相同，用户以源协议恢复目标摘要分支，或用目标协议恢复源线程
- **THEN** 即使实际模型名相同，两次均拒绝且不修改日志。已有摘要分支无需源配置即可用匹配的目标恢复

### Requirement: Resume replays semantic history and continues native history

恢复成功后，应用 SHALL 依据日志起点和经过语义回放校验的 `provider_native_commit` 等原生事实调用 Provider codec 重建 native history，并单独使用 `HistoryProjector` 生成 TUI 初始 transcript。恢复摘要分支及其后代时，初始摘要由目标 Provider 校验并作为独立历史边界展示。用户可通过 `Ctrl+O` 查看该边界的详情。边界不产生用户输入、普通 turn、工具锚点、任务结果或目标服务生成的 checkpoint。TUI MUST NOT 解析 JSONL 中的 Provider payload。后续用户输入 SHALL 继续使用恢复后的 native history 编译请求，并向原 thread 追加更大的 seq；不得重写、复制或重新编号既有 records。

#### Scenario: Replay visible transcript

- **WHEN** 一个包含多个成功 turn 的 thread 被恢复
- **THEN** TUI 在接受新输入前按原顺序显示各 turn 的用户和 assistant 可见文本
- **THEN** transcript 不显示 thinking、signature、encrypted content、usage 或未知原生扩展

#### Scenario: Continue after resume

- **WHEN** 用户在恢复后的 TUI 提交下一条输入并成功完成
- **THEN** Provider 使用恢复后的 native history 续写
- **THEN** 新 Session records 追加到同一 thread 且 seq 延续既有最大值

应用 SHALL 从经过完整 replay 验证的命令 facts 单独恢复命令历史投影和当前 thread 授权 descriptor 集合，不改变 HistoryProjector 或 native request。恢复不得为重建请求读取 artifact；文件缺失仅在按需查看时报告。

#### Scenario: Resume command details without stored files
- **WHEN** 包含历史 Exec 的 thread 恢复时对应输出文件缺失
- **THEN** 历史命令、原 preview 和状态仍可展示，续写请求保持相同；按需读取显示 unavailable

恢复 SHALL 从完整已验证 Tool ledger 最新成功 task.progress result 单独重建当前任务状态及 source(result_sequence、turn_id、invocation_id)，不从自然语言摘要、计数 preview、RuntimeEvent、Catalog 快照或 UI 折叠状态猜测清单。TaskProgressState 为 none/clear/snapshot 封闭联合，clear/snapshot 保留完整规范更新；仅失败、取消、预算拒绝或未完成调用不能推进当前状态。恢复后的当前列表可以来自失败 turn 内已成功 durable 的任务结果，不因 turn 最后失败而回滚真实事实。

普通后续请求 SHALL 继续使用原生调用/结果及已验证 checkpoint 包装，不每次重复注入内存任务快照。/tasks 和任务 UI 只读该投影，不修改 native history、context revision、权限或 fingerprint；列表完成只说明模型报告，不证明工作通过验证。

#### Scenario: Restore the latest successful task state
- **WHEN** journal 曾成功保存列表甲，随后保存错误更新和未完成调用，旧 turn 最终失败
- **THEN** 在接受新输入前恢复完整列表甲及真实来源，不重新执行任务工具，不从错误或摘要复述安装新列表

#### Scenario: Restore an explicit clearing
- **WHEN** 最后成功 Task 更新为显式空数组，历史和摘要仍提及旧清单
- **THEN** 当前状态为有真实来源的 clear，UI 不复活旧列表，普通请求不重复注入新任务消息

恢复当前任务的 result_sequence SHALL 取自真实成功 result record 的 ResultSequence，并与 live observer 接收的成功 Append 返回 seq 一致；不得复用 ToolHistoryEntry 的 ready Sequence、detail/native seq。当前 domain 更新/状态不携带工具 facade profile；仅 TaskInput 原始事实及 native evidence 负责相应来源限制。恢复后的规划在同一 committed_history canonical 元数据中绑定 source-free 任务内容 stamp，不新增 source/token/TurnInput 附件或网络正文。

#### Scenario: Keep live and restored task content stamps equivalent
- **WHEN** 相同成功任务事实分别沿 live 和恢复路径产生当前状态及下一规划
- **THEN** 实际 result_sequence、规范更新和内容 stamp 一致；不同来源身份但相同规范更新得到相同内容 stamp，不把身份或 facade profile 注入请求

#### Scenario: 在同一目标继续压缩后恢复

- **WHEN** 摘要分支接纳新对话并在目标上成功压缩，用户稍后恢复该线程
- **THEN** 原始摘要边界在本地仍可阅读。请求使用最新目标 checkpoint 和有效后缀，不重复插入初始摘要。目标任务状态仅由本日志实际成功的任务结果决定

### Requirement: Interrupted and failed turns cannot become fabricated history

resume SHALL 只把 durable 且经语义校验的原生事实恢复为 Provider 历史，包括 `provider_native_commit` 的 subagent_result_context、async_hook_context 及已应用 SessionStart 关闭中的原生增量。仅含 `turn_started`、`turn_failed`、未完成 batch 或部分流式文本的 turn MUST NOT 被补全为成功提交；当前文本切片不要求重放失败 turn 的完整 transcript。尾部修复结果 SHALL 可诊断地报告，但不得把修复内容或原生 payload 输出到 TUI 错误中。

若当前回合的最后业务状态为已提交的 `turn_started`、含真实 initial 输入的批次、已闭合工具组后的异步上下文或 steering 批次、已投递的独立委派结果上下文或无 calls sample 与异步上下文的完整续轮批次，且没有 terminal，即使其后已有独立运行记录，应用 SHALL 在完成全量 load/repair、配置兼容检查和事务式 Provider 恢复之后、向 TUI 暴露可用 Session 或接受新 turn 之前，使用原 turn identity durable 追加唯一的 required `turn_failed`，其机器可读 code 为 `session_interrupted`。该补偿记录只收口 lifecycle，不得加入 native history、重放旧输入或调用 Provider；append/Sync 失败 MUST 使 resume 失败并阻止后续副作用。配置不匹配或其他恢复校验失败时不得写入该补偿记录。

#### Scenario: Resume after a cancelled turn

- **WHEN** 最后一个 turn 在任何用户输入或 sample native commit 前被取消或失败
- **THEN** 恢复后的 native history 与该 turn 开始前相同
- **THEN** 下一次请求不包含失败 turn 的用户输入或部分 assistant 文本

#### Scenario: Resume after repairing a tail

- **WHEN** loader 修复了最后一个未完成 batch
- **THEN** 应用只恢复此前 committed records，并以安全摘要报告 Session 已修复

#### Scenario: Close a committed interrupted turn before reuse

- **WHEN** 合法 journal 的最后状态是只有 `turn_started` 的 interrupted tail
- **THEN** 应用恢复此前 committed native history并在网络请求前 durable 追加 `turn_failed(code=session_interrupted)`
- **THEN** 新 turn 只能在该失败边界 Sync 成功后开始，旧用户输入不会被自动重发

#### Scenario: Fail while closing an interrupted turn

- **WHEN** interrupted-tail 补偿记录无法 append 或 Sync
- **THEN** resume 返回安全英文 session 错误且不进入可交互状态、不调用 Provider

恢复 SHALL 保留失败 turn 中已 durable 的用户输入和成功 sample，并以真实 turn 归属投影。内存 queued/claimed、草稿和返还托盘不属于恢复事实，不自动重放；input-only tail 在新输入前按原 turn identity 追加唯一 session_interrupted 失败终态。

#### Scenario: Resume committed steering without issuing a request
- **WHEN** steering 输入 Sync 后进程退出且没有下一 sample
- **THEN** 恢复保留用户文本，本地收口旧 turn，零 Provider/工具调用；用户之后提交的新任务携带完整原生历史

### Requirement: Headless startup creates a stable root Session identity

未指定 `--resume` 或 `--continue` 的 `--print` 或 `--json` 调用 SHALL 在 prompt 校验成功后创建新的逻辑 Session 和 root thread，并为本次 turn 生成稳定且格式可验证的身份。headless SHALL 使用与交互式 Chat 相同的 Session metadata、私有 JSONL、exclusive lease、single writer 和 durable turn 语义；输入无效时不得留下空 Session。

#### Scenario: Start a new headless Session

- **WHEN** 用户以有效配置和 prompt 启动 headless 且未指定 `--resume` 或 `--continue`
- **THEN** 应用创建新的 session/root thread identity，并让本次 turn 的全部事件使用该身份
- **THEN** Session metadata 和 journal 不包含连接 secret、prompt 副本之外的诊断副本或 headless 输出事件

#### Scenario: Reject invalid input before Session creation

- **WHEN** headless prompt 为空、非法或超过输入边界
- **THEN** 应用不创建 Session 目录、Catalog、thread journal 或替代 identity

### Requirement: Headless resume continues native history without replaying prior output

显式 `--resume <thread-id>` 或 `--continue` 与 headless 模式组合时，应用 SHALL 在自动选择完成后复用相同的连续 exclusive lease、ReplayPlanner、配置兼容检查、Provider-owned codec 和 interrupted-tail 补偿路径恢复所选根线程或分支的 SessionID 与 ThreadID。外部 JSONL v1 SHALL 使用原有字段，分支创建仍限于交互聊天。非交互入口只能按同一目标恢复已发布的摘要分支，不能请求独立分支摘要、确认披露或创建分支。当前 prompt SHALL 使用恢复后的 Provider-native history 编译请求，并把新 records 追加到原 thread 的下一 seq；headless MUST NOT 从 Catalog、`SemanticHistoryView`、JSONL payload 或 RuntimeEvent 反向构造续写请求。

恢复出的既有 transcript MUST NOT 作为本次 `--print` 文本或 `--json` 事件重新输出。JSON 模式 SHALL 只输出一次标记 `resumed=true` 的 `thread.started` 和本次新 turn 的事件；文本模式 SHALL 只输出本次新 turn 的最终 assistant 文本。未指定 `--resume` 或 `--continue` 时不得隐式选择最近 Session。

#### Scenario: Resume a thread in text mode

- **WHEN** 用户使用 `--print --resume <thread-id>` 提交下一条 prompt
- **THEN** Provider 使用已恢复的原生历史续写，records 追加到同一 thread
- **THEN** stdout 只包含本次 assistant 最终文本，不包含既有用户或 assistant transcript

#### Scenario: Continue a thread in text mode

- **WHEN** 用户使用 `--print --continue` 提交下一条 prompt
- **THEN** 应用自动选择最近兼容 thread，并使 stdout 只包含本次 assistant 最终文本

#### Scenario: Resume a thread in JSON mode

- **WHEN** 用户使用 `--json --resume <thread-id>` 提交下一条 prompt
- **THEN** 第一条事件是携带原 session/thread ID 且 `resumed=true` 的 `thread.started`
- **THEN** 后续只包含本次新 turn 的事件，不重放既有 turn 或 Provider-native item

#### Scenario: Continue a thread in JSON mode

- **WHEN** 用户使用 `--json --continue` 提交下一条 prompt
- **THEN** 第一条事件携带自动选择出的原 session/thread ID 且 `resumed=true`
- **THEN** 后续只包含本次新 turn 的事件，不输出 Catalog metadata 或既有 transcript

#### Scenario: Reject an incompatible headless resume

- **WHEN** headless 显式或自动恢复的目标缺失、被占用、损坏，或当前 family/wire/model 或有效服务不兼容
- **THEN** 应用在新 Provider 请求和新 turn append 前以既有稳定 Session 错误失败
- **THEN** 原 journal bytes 保持符合现有 repair/compensation 契约，不创建替代 Session

#### Scenario: Resume an existing branch without echoing inherited history
- **WHEN** 一次性或 stream-json 宿主通过既有恢复选项接入合法分支并接纳新输入
- **THEN** 首次新请求根据已验证的原生起点、适用的继承前缀、checkpoint 和分支后续事实使用当前有效窗口，仅追加分支的新记录。JSON 使用原有 resumed `thread.started` 和新操作事件，文本模式仅输出本次最终答复
- **THEN** 输出不重放导入摘要、继承或分支的既有 transcript，外部 v1 不扩展血缘字段或创建操作

#### Scenario: Reject an explicit switch in every non-interactive mode
- **WHEN** 同协议同模型的目标服务改变，用户用 `--print`、单次 `--json` 或 stream-json 显式恢复原线程并选择新 Profile
- **THEN** 均按原错误通道报告不兼容，无新回合、分支、交互授权问题或对任一服务的网络调用。输入中的 `/model` 文本不能授权

### Requirement: Resume keeps a descriptor-bound path ownership chain

resume SHALL 从已安全打开并校验的数据根开始，相对于父目录句柄逐级定位目标 journal；目录类型、权限、journal 类型与权限以及 exclusive lease MUST 绑定到实际参与后续 load/repair/append 的句柄。路径组件在检查后被替换 MUST NOT 改变本次恢复所读取、修复或续写的对象。

#### Scenario: Replace a directory component during resume

- **WHEN** 测试在 resume 路径解析期间确定性地把日期目录替换为指向数据根外的 symlink
- **THEN** resume 在 load、repair、Provider 恢复和网络请求前失败，或继续使用替换前已取得的安全目录句柄
- **THEN** 数据根外的目标不会被读取、截断或追加

#### Scenario: Replace the journal before lease acquisition

- **WHEN** 测试在 journal 路径检查与打开边界把目标替换为 symlink 或非普通文件
- **THEN** resume 不会在替换目标上取得 lease、执行 repair 或启动 writer
- **THEN** 应用返回安全英文 Session 错误

#### Scenario: Continue on the leased file handle

- **WHEN** resume 已安全打开 journal 并取得 exclusive lease
- **THEN** load、可允许的尾部 repair、ReplayPlan、writer transfer 和后续 append 使用同一连续句柄所有权链
- **THEN** 路径随后被重命名或替换不会把续写切换到另一个文件

### Requirement: Resume uses current startup project instructions as external context

新进程通过 `--resume` 或 `--continue` 恢复 thread 时，应用 SHALL 使用当前进程启动工作目录发现的单一项目指令快照编译后续请求。该快照 MUST 独立于 Session `creation_cwd`、Catalog row、JSONL records、恢复出的 Provider native history和 TUI transcript；应用不得自动切换到创建目录读取旧项目指令，也不得把当前绝对 cwd 或项目根直接注入请求或 cache fingerprint。

当前快照与原进程快照相同时，恢复后请求 MUST 满足 native history 恢复等价契约。当前快照不同或不存在时，应用 SHALL 保持既有 records 和 restored native history 不变，只更新请求时的临时项目上下文及其内容派生 cache 输入；本次变化不得成为 Provider 配置不兼容、Session migration 或 journal 重写的理由。

#### Scenario: Resume from a different cwd with the same instruction snapshot

- **WHEN** 用户从不同绝对 cwd 显式恢复 thread，但当前发现得到相同的规范化项目指令快照
- **THEN** 应用不 `chdir`、不修改 Session metadata，并继续使用恢复出的 native history
- **THEN** 绝对 cwd 差异不改变请求 canonical bytes 或 cache fingerprint

#### Scenario: Resume with changed project instructions

- **WHEN** 用户恢复兼容 thread，而当前启动上下文发现的项目指令与原进程不同
- **THEN** 应用不改写既有 JSONL records、不伪造 native history，也不把变化判为 Provider 不兼容
- **THEN** 下一请求只使用当前快照生成一个临时项目指令上下文

#### Scenario: Fail discovery before resumed network activity

- **WHEN** 当前启动上下文的项目指令发现因不安全文件、读取失败或非法 UTF-8 失败
- **THEN** resume 或 continue 在进入可提交状态和发起 Provider 请求前失败
- **THEN** 目标 journal bytes 与恢复出的 native history 保持不变

### Requirement: Resume locally reconciles an unfinished Tool Loop from durable ledger facts

在取得并持续持有目标 thread exclusive lease、完成当前 Loader/ReplayPlanner、Provider 配置兼容检查和事务式 native history 恢复后，resume SHALL 检查活动 tool turn 的完整有序 call group，并在向宿主暴露可用 Session 或接受新输入前完成确定性本地 reconciliation。

- Patch ready但没有approval fact的invocation SHALL按call index使用原identity追加`cancelled/session_interrupted_before_approval` result。PermissionRequest 的运行结论即使已保存也不得充当缺失的审批决定。
- approval allow已durable但execution未started的Patch SHALL追加`cancelled/session_interrupted_before_execution` result；不得恢复grant或复用批准。该规则同样适用于 decision_source=hook，恢复时不得重建审批委托。
- ready但未started的自动允许Read/Glob/Grep/ReadArtifact SHALL追加`cancelled/session_interrupted_before_execution` result。
- result已durable但对应tool-output native entry尚未durable时，系统 SHALL从保存的preview bytes和wire kind重建完整有序output commit，不得重读、重新搜索或修改文件。
- Agent execution started 但无 result 时 MUST 先按本规格核验私有子证据，完整凭据补原冻结结果，无法读取或关联不合法时拒绝恢复。确认无完整凭据的 Agent 以及其他 execution started 但 result 缺失的调用 MUST 按 call index 追加`outcome_uncertain` result，禁止自动重试；Patch不得根据当前文件内容猜测执行结果。
- tool-output entry已durable时，系统 MUST NOT重复追加output。
- 所有缺失output补齐后，系统 MUST以且仅以一个`turn_failed`关闭旧turn。
- 最终sample已durable完成时，resume不得重新执行、重新询问、追加output或重发sample。

reconciliation MUST保持原call index、capability、Provider call identity、wire kind和已durable candidate fingerprint，除本规格 Agent 凭据的本地核验及必要的耐久确认外，只允许纯内存Provider output编码和Session append/Sync；MUST NOT调用任一tool executor、候选准备器或approval presenter，MUST NOT访问Patch目标、恢复进程内session grant、发起Provider请求或自动继续下一sample。每次append/Sync失败 MUST使resume失败并阻止新turn副作用。旧开发schema、未知record/canary或混合revision journal MUST在reconciliation、repair和Provider恢复前fail closed，不得选择兼容reader。

上述常规 ready/approval/started 矩阵 SHALL 在没有未收口 Hook 子状态时适用。有未闭合的同步 PreToolUse plan 时 MUST 先消费已验证的冻结计划，且不读取当前 hooks.json、不重新选择 matcher、不请求信任、不调用 Hook runner：plan 尚未开始或仅完成成功前缀时，追加 gate cancelled 与原工具 cancelled/session_interrupted_before_hook；Hook started 无 finished 时，以同 batch 追加 recovery finished(outcome_uncertain, exit unknown, cleanup_confirmed=false)、gate outcome_uncertain 与原工具 cancelled/hook_outcome_uncertain。系统 MUST NOT 将 Hook 不确定冒充目标工具已执行或宣称旧进程已清理。

gate continue 后的未审批/allow 未 tool-started 状态 SHALL 沿用本条常规取消；gate 阻断和 result 已 durable 时直接复用 result；tool started 无 result 则仍按目标工具 outcome_uncertain 补偿。所有缺失 outputs 只由 frozen results、满足执行准入与确定结果约束的已保存 Pre 段和已收口同步 Post 的冻结反馈编码，结束旧 turn 后不自动采样。reconciliation 再次中断不得重复已 durable 的 Hook completion、gate、result、outputs 或 terminal。

旧 turn reconciliation SHALL 在为该实例安装当前 Hook 来源之前完成，并始终持有原连续 lease；当前配置只服务未来调用。已删除或损坏配置不得改变历史补偿或恢复 bytes；旧事实不建立当前 trust。完成补偿后新 turn 重新接受当前配置和信任检查。与同一 reconciled history 的不中断路径比较时，双 Provider canonical request、native item 顺序、opaque bytes、context footprint 与 cache fingerprints MUST 相同；旧门禁恢复的配置 loader、信任、进程、工具与 Provider 网络调用次数均为零。


已规划同步 Post 的恢复 SHALL 区分真实结果与检查状态：原工具未 started/result 时按既有状态补偿并收口 skipped；tool started 无 result 时仍为原工具 outcome_uncertain，零 Post；成功 result 且有对应分支、无 Post started 时保留成功并收口 Post interrupted；Post started 无 finished 时追加 recovery-origin uncertain finished 和对应 Post terminal，不声称旧进程 cleanup 已确认。已 durable 的前缀反馈保持不变，未开始项不执行。部分 finished 后下一项尚未 started 时只追加 cancelled/session_interrupted_before_post_hook terminal，processed/unstarted_from 等于已有 finished 数量，不能生成 uncertain finished；下一项确实 started 未 finished 时，才为该项追加 recovery-origin uncertain finished 并与 uncertain terminal 同批，剩余后缀不伪造执行。已收口 skipped 后缀完全复用其原因和已冻结 suffix_feedback，不重新判断输入或预算。恢复新建的 terminal 明确 origin=recovery、suffix_feedback 为空；只组合已经 durable 的前缀/后缀模型 bytes，不为未开始项补发提示。完整 Post terminal 而 native outputs 缺失时只用真实结果、适用的 Pre 段与冻结 Post 反馈编码；outputs 已存在时只关闭旧 turn。所有状态均不读当前配置/脚本/artifact，不重建信任，不查询旧 PID，不重跑工具/Hook、不自动采样。第二次恢复不得重复任何已保存事实。

上述 Post 本地恢复 SHALL 同样适用于执行尝试准入后原 error/conflict 已 durable、选择 PostToolUseFailure 的调用，保留原错误与 failure 选择且不执行任何脚本。恢复必须先按同调用的准入/原结果验证 success/failure/none；当前 context、配置、预算和恢复模式不得改变选择。tool_execution_started 只代表执行尝试准入，准入后确定的启动失败仍选 failure；准入前准备错误、原结果 denied/cancelled/outcome_uncertain 为 none。none 不表示原工具没执行。确定失败且存在失败分支、无 Hook started 时只补 recovery cancelled/session_interrupted_before_post_hook terminal；已有 finished 前缀保持原 bytes；只有 Hook started 无 finished 的项补 recovery uncertain，和 terminal 同批。未选中分支没有运行补偿或反馈。

恢复生成 terminal 的 suffix_feedback MUST 为空；既有 terminal 的冻结前缀/后缀完全复用。所有 current 结构验证、双 Provider 事务式恢复和本地 reconciliation 始终持有连续 lease，早于当前来源 Load 与新输入。再次恢复不得重复 result、finished、terminal、outputs 或计费；canonical request/native order/opaque bytes/footprint/cache fingerprint 须等价于同一已补偿历史的不中断路径。

恢复时 route=none SHALL 保持零 Hook started/finished/反馈，并按已验证原事实补适用终态；工具尝试准入但 result 缺失时先沿既有规则补原 outcome_uncertain，再按 none 收口。success/failure 的对应事件未配置时 SHALL 保留该选择并补 recovery skipped/hook_event_unmatched，processed/unstarted_from=0、反馈为空，不要求不存在的分支有后缀。已经 durable 的实时取消 terminal 只复用，不用恢复原因替换：原 error 后当前取消形成的 failure/cancelled 不得重分类成 none。

#### Scenario: Close a patch before approval
- **WHEN** journal在Patch ready durable后、approval fact前结束
- **THEN** resume持久化`session_interrupted_before_approval`结果与matching output并关闭旧turn
- **THEN** approval presenter、候选准备器、Patch executor和Provider stream调用次数均为零

#### Scenario: Locally cancel an ordered ready group
- **WHEN** journal在含Glob、Grep、Read与Patch的ready batch后结束且没有任何started或approval
- **THEN** resume按原call index持久化只读调用的`session_interrupted_before_execution`与Patch的`session_interrupted_before_approval`结果及matching outputs
- **THEN** 所有executor、approval presenter与Provider stream调用次数均为零

#### Scenario: Locally cancel a ready Read
- **WHEN** journal在单个Read ready后结束且没有execution-start
- **THEN** resume使用原identity持久化`session_interrupted_before_execution` result与matching output，且Read executor调用次数为零

#### Scenario: Close an approved patch before execution
- **WHEN** journal包含matching allow fact但没有execution-started
- **THEN** resume持久化`session_interrupted_before_execution`结果且不恢复session grant或修改目标文件

#### Scenario: Fail closed on an uncertain patch
- **WHEN** Patch execution-started已durable但result缺失
- **THEN** resume追加`outcome_uncertain`结果与matching output，不读取目标或自动重试
- **THEN** 旧turn以一个失败终态关闭

#### Scenario: Resume a durable denied result
- **WHEN** deny decision与denied result均已durable但tool-output commit缺失
- **THEN** resume复用冻结preview和原wire kind生成逐字节相同的output
- **THEN** 不重新显示approval也不访问workspace

#### Scenario: Resume durable ordered results
- **WHEN** 异构调用组的全部result facts已按call index durable但tool-output native commit缺失
- **THEN** resume复用逐字节相同的有序模型previews提交output且所有executor调用次数不增加
- **THEN** resume追加一个`turn_failed`且不发起Provider请求

#### Scenario: Resume durable parallel results
- **WHEN** 一个并行只读组的全部result facts已按call index durable但tool-output native commit缺失
- **THEN** resume复用逐字节相同的有序模型previews提交output且所有executor调用次数不增加
- **THEN** resume追加一个`turn_failed`且不发起Provider请求

#### Scenario: Resume a durable Read result
- **WHEN** Read result已durable但tool-output native commit缺失
- **THEN** resume复用逐字节相同的preview提交output，且Read executor调用次数不增加

#### Scenario: Fail closed on uncertain searches
- **WHEN** Glob与Grep的execution-start已durable但results缺失
- **THEN** resume不调用搜索，按call index durable记录`outcome_uncertain`补偿并停止自动推进该turn

#### Scenario: Fail closed on an uncertain Read
- **WHEN** Read execution-start已durable但result缺失
- **THEN** resume不调用Read，durable记录`outcome_uncertain`并停止自动推进该turn

#### Scenario: Do not duplicate a durable output commit
- **WHEN** calls、approval、results和tool-output entry均完整durable但尚无terminal
- **THEN** resume只追加一个`turn_failed`，不重复output且不启动下一sample

#### Scenario: Reject a superseded development journal
- **WHEN** resume目标使用本变更前的Tool/approval/native payload shape或optional record envelope
- **THEN** 系统在 repair、append、executor、Provider 网络请求或 Catalog 发布前失败
- **THEN** journal bytes保持不变且不加载旧decoder

#### Scenario: Continue on the next user input
- **GIVEN** unfinished tool turn已完成本地补偿
- **WHEN** 用户提交下一次输入
- **THEN** Provider请求保持function/custom/tool-use call/output pairing和原生item顺序
- **THEN** canonical bytes与fingerprint等于从同一reconciled history不经重启构造的请求

#### Scenario: Preserve ownership during reconciliation
- **WHEN** 另一个进程竞争同一unfinished tool thread
- **THEN** 只有持有连续exclusive lease的进程可以reconcile，竞争者在读取后repair、Session append或任何外部副作用前以`session_busy`失败

#### Scenario: Do not repeat interrupted artifact reading
- **WHEN** ReadArtifact ready 或 started 后缺少 result
- **THEN** 恢复沿既有取消/不确定规则补偿，不访问文件或自动重新执行

#### Scenario: Reconcile a partly completed plan offline
- **WHEN** 计划有两项，第一项已 continue，第二项未 started
- **THEN** 不续跑第二项，追加 gate/tool cancelled 和原生配对，关闭旧 turn；所有外部执行调用次数为零

#### Scenario: Record uncertain hook recovery
- **WHEN** Hook started 已 durable 但 finished 缺失，且没有目标 tool started
- **THEN** 同批补偿 Hook 不确定、gate 不确定和目标工具 cancelled/hook_outcome_uncertain；不查询 PID、不读取 workspace 或配置

#### Scenario: Recover after configuration disappears
- **WHEN** Hook result 已 durable 而 native output 缺失，配置随后删除或损坏
- **THEN** 仅用冻结结果补齐原 call slot 的输出，canonical bytes/原生顺序/fingerprint 等于同一已补偿历史的不中断路径

#### Scenario: Repeat recovery after a second crash
- **WHEN** 第一次恢复已提交 Hook 补偿 batch 后再次退出
- **THEN** 第二次恢复复用已提交事实，不重复 finished/gate/result/output，旧 turn 最多一个失败 terminal

#### Scenario: Retain lease while a competing process attempts repair
- **WHEN** 持有者正在补偿 Hook，真实竞争进程请求同一 journal
- **THEN** 竞争者 session_busy，不能读取后 repair 或追加；持有者续写 seq 单调，失败路径 bytes 不变

#### Scenario: Recover after success but before the post check
- **WHEN** result=success 已 durable，Post plan 存在且包含成功分支，而无 Post started
- **THEN** 保留唯一 success，Post 记 interrupted 并补齐输出；原工具及 Hook 执行次数为零

#### Scenario: Recover an uncertain post run
- **WHEN** 成功 result 之后只有 Post started 而无 finished
- **THEN** 只补偿 Post uncertain，保留工具 success 及已完成反馈前缀，关闭旧 turn

#### Scenario: Recover frozen feedback without its source
- **WHEN** 结果、Post finished/completed 和反馈已 durable 而 output 缺失，配置/脚本随后消失
- **THEN** 离线生成相同配对 output、canonical bytes/原生顺序/fingerprint，不重算预算

#### Scenario: Preserve lease and idempotency during repeated recovery
- **WHEN** 真实竞争进程在 Post 补偿期间尝试打开/repair，且持有者补偿后再次崩溃
- **THEN** 竞争者 session_busy、失败 bytes 不变；二次恢复不重复 result/finished/completed/output/terminal，seq 单调

#### Scenario: Recover between post items without uncertainty
- **WHEN** 第 0 项 finished 已保存，第 1 项从未 started 而进程退出
- **THEN** 保留第 0 项及反馈，仅追加 cancelled/session_interrupted_before_post_hook terminal；第 1 项没有补偿 finished 或 cleanup 声明

#### Scenario: Recover a started next item separately from its suffix
- **WHEN** 第 0 项已 finished，第 1 项 started 未 finished，第 2 项尚未 started
- **THEN** 只为第 1 项补 recovery-origin uncertain finished，和 uncertain terminal 同批；第 2 项仍是未启动后缀

#### Scenario: Reuse a durable skipped suffix and closed budget
- **WHEN** skipped terminal 及最终预算已保存而 native outputs 缺失
- **THEN** 原因/前缀/反馈/释放余额不变，离线补输出不重复关闭调用或扣账

#### Scenario: Recover a definite failure before its diagnostic starts
- **WHEN** 原 error/conflict result 与双分支计划均已 durable，失败项未 started
- **THEN** 保留原错误，仅补失败分支 interrupted terminal 和配对 output；工具、Hook、信任和 Provider 网络调用次数为零

#### Scenario: Recover a started failure diagnostic
- **WHEN** 失败分支第 0 项 finished、第 1 项 started 未 finished、第 2 项未开始
- **THEN** 保留第 0 项反馈，只为第 1 项补 uncertain finished 并与 terminal 同批，第 2 项与成功分支无伪运行或新提示

#### Scenario: Recover without failure configuration or artifacts
- **WHEN** 失败反馈已 durable、native output 缺失，原配置/脚本/artifact 已删除
- **THEN** 只用冻结 bytes 补 output，恢复后 canonical request、原生顺序和 fingerprint 等价，不访问消失来源

#### Scenario: Keep a competing process outside failure reconciliation
- **WHEN** 恢复正在追加失败检查补偿，真实子进程竞争同一 journal 并尝试 repair
- **THEN** 竞争者 session_busy、失败路径 bytes 不变；持有者 seq 单调，崩溃释放后再次恢复不重复事实

#### Scenario: Preserve a live cancellation after a durable error
- **WHEN** 原工具准入与 error 已保存，当前取消又保存了 failure/cancelled terminal，之后恢复
- **THEN** 保留原错误、failure 选择和原 terminal/code，只补缺失 outputs；二次恢复不重复 terminal、output 或计费

#### Scenario: Recover an unmatched selected event
- **WHEN** 已准入 success 只有失败分支，或已准入 error/conflict 只有成功分支，而 terminal 缺失
- **THEN** 保留 success/failure 并补 recovery skipped/hook_event_unmatched，零计数/反馈且不要求伪后缀，不借用另一分支

#### Scenario: Do not infer a failed process from attempt admission
- **WHEN** tool_execution_started 已保存但原 result 缺失，进程是否启动或文件是否修改未知
- **THEN** 补原 outcome_uncertain，选择 none 并零诊断脚本，不推测原操作失败或未发生

#### Scenario: Select failure for a saved launch error offline
- **WHEN** 准入后进程尚未启动便形成确定 process_start_failed，原 error result 已保存且存在失败分支
- **THEN** 恢复仍选 failure，仅补检查中断终态和配对输出，不尝试启动原命令或诊断脚本

Task 的恢复 SHALL 作为无需审批的 exclusive 调用按原 call slot 补偿：ready 无 started 追加 cancelled/session_interrupted_before_execution；started 无 result 追加 outcome_uncertain；二者不应用候选，保留此前成功清单。已有成功 result 时从保存的完整规范更新恢复状态，即使该组 native outputs 尚未 durable 也不回退列表；缺失 outputs 仅用原冻结计数确认 preview 和原 call identity/wire 编码。失败结果不得携带 applied state，也不得借补偿把旧 candidate 标为成功。

恢复 MUST NOT 调用任务执行器、请求审批、运行工具 Hook、重渲染列表为新结果、按当前预算重算或自动继续模型。部分 Task results 按序保存后崩溃时，仅已成功部分推进状态，后续缺失 result 按普通取消/不确定路径补齐；再次崩溃不得重复 result、更新来源、outputs 或 terminal。完整错误和 checkpoint 来源校验仍早于 repair/补偿。

#### Scenario: Reconcile task readiness without applying it
- **WHEN** Task ready 已 durable 但没有 started，之前已有成功任务列表
- **THEN** 按原 invocation 补 before_execution 取消及 matching output，旧列表保持，任务执行器调用为零

#### Scenario: Reconcile an uncertain task conservatively
- **WHEN** Task started 已 durable 而 result 缺失
- **THEN** 补 outcome_uncertain 与 matching output，不推断候选已应用、不清空旧列表、不重新执行

#### Scenario: Recover success before native task outputs
- **WHEN** Task success result 已 Sync，而原生 outputs 或内存投影通知前退出
- **THEN** 完整列表及来源恢复恰好一次，原冻结确认 bytes 生成 matching output；下一请求 canonical bytes、原生顺序和 fingerprint 等于同一已补偿历史不中断路径

#### Scenario: Resume after only the first task replacement was saved
- **WHEN** 同一 sample 两个 Task ready 中仅第一个成功 result durable，第二个未开始或 started 无结果
- **THEN** 只安装第一个成功更新，第二个按真实状态补偿；二次恢复不重复应用第一项或执行第二项

### Requirement: Resume restores checkpoints and locally closes interrupted compaction

resume/continue SHALL 在连续 exclusive lease、完整 Loader/replay 和 Provider 兼容/原生验证后恢复最新合法 checkpoint 及后续增量，同时保留原始 transcript 和工具详情。合法的中断压缩即使已有部分或全部 PreCompact 检查事实，仍 SHALL 在接收新输入前本地 Sync 唯一 `compaction_failed`（code 为 `compaction_interrupted`，usage_state 为 `unavailable`），保持此次压缩前的窗口。恢复只从已验证的事实判断是否已经存在终态。不得补造 PreCompact finished、决定、脚本清理结论或摘要用量，不得重读旧 Hook 配置和脚本、请求信任、查询旧进程、重新运行检查、执行工具或发起摘要网络请求。completion 已完整持久化但原进程未 finalize 时 SHALL 恢复新窗口，不再追加失败或重复 checkpoint。最新 checkpoint 损坏、来源错配或 Provider 不兼容 MUST 拒绝整个恢复，不回退旧 checkpoint，也不写补偿。

当前启动项目指令/工具目录 SHALL 继续作为外部上下文；checkpoint 不恢复旧 cwd、secret、配置、队列或 permission grant。Catalog 继续可从 JSONL 重建，以最新合法 seq/timestamp 表示最近活动，不保存摘要正文。

#### Scenario: Close an interrupted summary locally
- **WHEN** 合法 journal 以 compaction_started、其任一已提交检查前缀或已通过的 PreCompact 决定结束
- **THEN** 只为本次压缩追加一个中断失败终态，使用旧窗口，Provider 网络、历史脚本/工具运行和信任收集次数均为零
- **THEN** 已提交检查事实逐字不变，缺失 finished 或 decided 继续如实保持缺失

#### Scenario: Resume after Sync before finalize
- **WHEN** completion 已 durable 而进程在内存切换前退出
- **THEN** 重启直接恢复新窗口，下一请求等于 uninterrupted，操作不重复计量或执行

#### Scenario: Fail compensation safely
- **WHEN** interrupted compaction 的补偿 append/Sync 失败
- **THEN** resume 失败并阻止新输入副作用，不放弃 cleanup ownership

#### Scenario: Validate before compensation
- **WHEN** journal 有未完成 started 但更早 checkpoint 来源错配或当前 Provider 配置不兼容
- **THEN** 拒绝恢复，不写 compaction_failed、不改变已有 journal bytes

#### Scenario: Keep history readable after compaction
- **WHEN** 用户恢复压缩过的会话且旧 artifact 文件缺失
- **THEN** 原历史及冻结工具 preview 仍可显示，续写只需原生窗口；按需读 artifact 才报告 unavailable

恢复所有 checkpoint SHALL 验证其必需 task_progress 与各自 compaction_started source 前缀的最新成功任务事实逐字一致。none 只能来自从无成功更新的前缀；clear/snapshot 必须匹配完整规范更新及真实 source result_sequence、turn_id、invocation_id。未来 Task 结果不参与旧 checkpoint 的期望值；恢复最终当前列表继续取完整 ledger 的最新成功结果，不仅取最后摘要自述或 checkpoint 当时列表。

Session/replay 只计算窄 typed 期望状态，Provider 在自身 codec 中验证当前 payload、generation 和完整确定性包装。当前 source identity 不进入模型包装或内容 fingerprint；ProjectCheckpoint 继续投影真实模型 generation，原生 footprint 覆盖其完整任务包装。缺失 task_progress 的旧开发 shape、来源/内容/原生包装错配以及伪造 clear/none MUST 在 repair、补偿、writer 接管和任何网络之前整体拒绝，不回退旧 checkpoint 或加默认字段。

#### Scenario: Restore a task-preserving checkpoint before later updates
- **WHEN** checkpoint 保存甲，后续 native 调用成功更新乙，之后进程退出
- **THEN** checkpoint 用旧 source 验证甲，当前列表从后续成功 result 恢复乙；请求只含有效原生窗口和后续增量，不额外注入第三份列表

#### Scenario: Validate an explicit clear against its saved result
- **WHEN** checkpoint 声称 clear，但 source 前缀最新成功更新为非空列表，或 source 指向失败结果
- **THEN** 恢复失败且 journal bytes 不变，不从模型摘要或当前 UI 推测修复状态

#### Scenario: Reject a missing task checkpoint field with a torn tail
- **WHEN** checkpoint 缺少必需 task_progress 且尾部另有半行
- **THEN** 在 repair/补偿之前拒绝整个恢复，所有旧 bytes 不变，不使用兼容 reader

#### Scenario: Resume task state after completion Sync before finalize
- **WHEN** 含精确任务快照的 completion 已 Sync，进程在内存窗口 finalize 前退出
- **THEN** 恢复新原生窗口及完整规范清单，generation 仍是真实模型文本，零摘要网络、任务执行、重复更新来源或重复计费

Session picker 的离线 reader SHALL 与在线恢复共用完整 Task ready/result 和 checkpoint expected evidence 装配；即使预览只返回文本也必须执行同等来源校验。合法任务 checkpoint 应可离线预览；source 指向 ready/detail/native seq、另一合法结果、未来成功结果，或原生任务 wrapper 被修改后重算 checksum，仍必须整体拒绝，不 repair、不补偿、不联网，原 bytes 不变。每个 checkpoint 的规范更新/状态和查询不携带 facade profile，原输入 profile 的验证不能因离线预览绕过。

恢复后普通、输入候选、摘要候选的规划 SHALL 分别使用对应已验证状态派生的 kind 与规范 domain.TaskUpdate 内容 digest，none 省略；它仅进入同一 committed_history canonical 元数据，不增加 token 或重复网络注入。完整来源 identity 必须校验，但不进入该 digest 或原生摘要包装。

#### Scenario: Preview a valid task checkpoint without model configuration
- **WHEN** Session picker 使用离线 StoredHistoryReader 预览两家合法的任务更新与 checkpoint
- **THEN** 原生输入/结果及 checkpoint 来源全部验证后返回有界预览，不要求模型连接、零网络、零 repair/追加且 bytes 不变

#### Scenario: Reject a forged result sequence in picker preview
- **WHEN** checkpoint 的 source result_sequence 被换成 ready/detail/native seq、其他合法结果或未来结果，checksum 已重新计算
- **THEN** 离线预览与在线恢复均整体拒绝，原文件包括半行尾部的全部 bytes 不变，零 repair/补偿/网络

#### Scenario: Reject a rewritten task wrapper in stored history
- **WHEN** checkpoint 任务 metadata 未变但原生 wrapper 的标签/状态/说明被修改，外层 checksum 已重新计算
- **THEN** 离线 reader 仍按同一 typed expected state 和 Provider codec 拒绝，不能因原生 JSON 自洽而返回部分预览

压缩检查事实及其顺序 SHALL 在 repair、writer 接管和补偿前完整校验。离线预览 SHALL 复用同一检查验证且始终只读，合法中断最多呈现不完整历史。自动压缩发生在 Stop continued 交付前时，SHALL 先关闭压缩，再完成已有的本地 Stop 反馈交付和旧 turn 收口。已成功补偿后再次启动 SHALL 复用已有终态，不重复中断失败、Stop 交付或 turn terminal。没有完整压缩成功事实时不得因检查通过或疑似曾发请求而安装新窗口。

#### Scenario: Recover checked auto compaction before Stop delivery
- **WHEN** 自动压缩已经保存 PreCompact 部分结果或通过决定，发生退出时仍无压缩终态，并且前缀存在待交付的 Stop continued 决定
- **THEN** 同一 lease 下依次关闭压缩、在本地交付已冻结的 Stop feedback、关闭旧 turn，保留压缩前窗口，零 Hook 和 Provider 调用

#### Scenario: Do not repeat local compensation after a second crash
- **WHEN** 首次恢复已成功 Sync compaction_interrupted 后、尚未完成旧 turn 收口便再次退出
- **THEN** 下次恢复只补实际缺失的 Stop 交付或 turn 终态，序号继续递增且已有检查和压缩事实保持原字节

#### Scenario: Reject invalid check evidence before repairing a suffix
- **WHEN** 完整 PreCompact 记录的 CompactionID、scope、plan、ordinal 或生命周期造假，末尾另有半行
- **THEN** 在线恢复与离线预览整体失败，全部 journal bytes 不变，无 repair、补偿、旧配置读取或外部调用

#### Scenario: Restore a completed checked checkpoint without reissuing its request
- **WHEN** 已通过 PreCompact 的新 checkpoint 成功 Sync，随后在内存安装之前退出
- **THEN** 恢复已保存的窗口而不重复检查、摘要、用量或计费
- **THEN** 相同配置和真实下一输入下，普通请求 canonical bytes、原生顺序和 fingerprint 与不中断路径一致

### Requirement: Resume validates before tail repair

resume/continue SHALL 使用连续 exclusive lease 只读加载，先完成 replay、Provider 兼容及原生/checkpoint 校验，再显式修复尾部并 Sync，然后启动 writer 和本地 reconciliation。校验失败 MUST 保持包括未完成尾部在内的原始 bytes 不变。分支 SHALL 在同一 lease 下验证本日志初始批次、适用的完整继承前缀、每条已提交分支边界及定位目标的 ThreadID，再由相应 Provider 验证其原生顺序、初始摘要包装、计量证据与 checkpoint。尾部修复资格只适用于当前分支已验证的创建事实之后。正式恢复分支时，完整验证后 MUST 在目标 lease 下确认已验证存储根经规范日期目录定位到同一持有的文件，并确认文件和目录持久化，再进行 repair、补偿或 writer 接管。目录项确认失败时 MUST 保留原始 bytes，并给出安全英文错误。只读预览和 Catalog 扫描不执行该恢复确认或尾部修复。修复失败或 durability 不确定 MUST 阻止 writer 和新副作用。

原生记录、计量与 checkpoint 的校验 SHALL 使用恢复请求的取消，至少在相邻记录的有界验证之间观察取消。校验阶段接受取消时，恢复 MUST 作为取消收口并等待原 lease 和其他资源释放。已有格式、关联、计量、回放与 checkpoint 投影的阶段错误优先级 SHALL 按现有入口保留，另行定义的计量对账按其契约处理。

执行接纳前的确定取消或超时 SHALL 以匹配调用的结果收口。尚有未收口的工具组且无法完整写入结果与原生输出时，Runtime MUST 阻止新的副作用并保留可回放的 committed 前缀，将该尾部交给既有恢复补偿，不能提前持久化 `turn_failed`。

同一 turn 在尚有未 started 的只读调用时耗尽正文预算，回放 SHALL 按已提交调用次序重建额度，只有额度已耗尽才能接受未启动调用的有界 `result_budget_exceeded` 结果。其他未启动的普通失败和成功结果仍拒绝。

同一连续只读段的已接纳 started MUST 先于该段任何工具结果。Runtime 主回放、metadata 和活动尾部的恢复检查 SHALL 就此顺序作相同判定。前段完整闭合后，跨独占屏障的下一段可继续执行。若独占调用已确定无法继续且其 Post 或预算收口未完成，Runtime MUST 保存原失败及已提交前缀，不追加跨越未收口调用的取消结果。

无审批的 Task 调用在配置策略要求确认而无法执行时 SHALL 允许匹配当前调用的执行前拒绝 `permission_denied`。回放接受该终态和其原生配对，且不能将其解释为 started、批准或需要恢复执行。保持其他未批准调用的既有严格检查。

#### Scenario: Apply the same read-batch order to every replay surface
- **WHEN** 同一只读段前项已有结果，之后才记录后项 started
- **THEN** 活动尾部、已经配对 outputs 的完整日志和元数据回放均拒绝该次序

#### Scenario: Retain uncertainty with an unfinished exclusive barrier
- **WHEN** 独占调用输出不确定结果，Post 或预算还未收口，工具组仍有后续调用
- **THEN** 返回原失败，后续未准入调用不执行，恢复可继续收口原有前缀

#### Scenario: Replay a Task rejected by an ask policy
- **WHEN** 自定义策略对无交互审批能力的 Task 要求确认
- **THEN** 保存未启动的关联拒绝及其输出，在线结束和后续回放均接受

#### Scenario: Replay budget-rejected calls after an execution barrier
- **WHEN** 同一工具组的前序结果耗尽 turn 正文预算，后续只读调用在执行前收到有界预算错误
- **THEN** 重新加载接受已提交的结果与原生输出，未获接纳的工具不执行且不会在恢复时重试

#### Scenario: Reopen a journal after read-only tool admission fails
- **WHEN** 已有 durable ready，而只读工具的 started 接纳前出现确定超时，或写入故障阻止工具组收口
- **THEN** 未获接纳的工具不执行，保存的 journal 可回放并按规则收口，恢复时不会重执行该工具

#### Scenario: Reject an incompatible session with a partial tail
- **WHEN** 当前模型与 Session 不兼容且文件末尾存在半行
- **THEN** 拒绝恢复，journal 全部 bytes 不变

#### Scenario: Repair before local reconciliation
- **WHEN** committed 前缀及 Provider 完整验证通过，尾部存在未完成 batch
- **THEN** 同一 lease 下先修复并 Sync，再从正确 next seq 本地收口，不释放后重新打开文件

#### Scenario: Cancel while validating restored native records
- **WHEN** HTTP 或 WebSocket 尚未开启，恢复请求在原生回放两个记录的验证之间被取消
- **THEN** 恢复停止后续校验并等待当前 lease 关闭，不执行 repair、writer 接管、补偿或 Provider 请求

#### Scenario: Reject invalid inherited facts before repairing a branch tail
- **WHEN** 分支的摘要起点、继承前缀、分支边界、独立摘要计量证据或原生 checkpoint 验证失败，文件末尾另有可修复半行
- **THEN** 恢复返回安全错误，分支全部 bytes 保持不变，不安装候选、不执行补偿、不启动 writer 或 Provider 请求

### Requirement: Picker selection enters the existing explicit recovery boundary

用户从启动选择器确认目标后，系统 SHALL 固定该 canonical thread ID，并重新获得连续 exclusive lease，执行与显式 `--resume` 一致的读取、回放、配置/native 校验、合法修复、补偿和 writer transfer。Catalog 元数据及预览结果 MUST NOT 替代任何检查。目标 busy、删除、损坏或不兼容 MUST 明确失败，禁止选择其他 thread、创建新 Session 或转换 Provider/model。

当前配置 family/wire/model 或有效服务不匹配时选择器 SHALL 显示差异并阻止提交；实际恢复仍须重新验证。恢复成功 SHALL 不自动执行 Provider sample 或旧工具，等待下一次真实用户输入。根线程和可恢复分支均按适用的工作目录规则进入同一恢复路径。`--resume`、`--continue` 和 headless SHALL 共用启动时选中的同一目标，保持既有并发接管和输出规则。

#### Scenario: Resume an explicitly selected root thread
- **WHEN** 用户选中存在、兼容且空闲的 root thread
- **THEN** 恢复同一 Session/thread identity、原生历史与可见历史，保持 lease 到活动 writer 清理完成，不自动调用模型

#### Scenario: Race selection with another owner
- **WHEN** 列表/预览后另一进程取得目标 lease
- **THEN** 恢复返回 session_busy，原 journal bytes 不变，不尝试更旧会话

#### Scenario: Resume the selected branch under the same ownership rules
- **WHEN** 用户在启动选择器显式选择兼容且空闲的分支，并满足既有跨目录确认条件
- **THEN** 应用以分支 ThreadID 定位并验证同一 journal，恢复独立分支状态，保持 lease 到活动 writer 清理完成，等待真实输入才请求 Provider

### Requirement: Cross-directory picker recovery requires explicit workspace acknowledgment

启动选择器（`easycode resume`）中目标 creation cwd 与冻结的启动 cwd 不同时，系统 SHALL 在提交恢复前展示二者，并说明当前项目指令和工具 workspace 使用启动 cwd。确认默认 SHALL 为返回列表，只有明确选择继续才恢复。系统 MUST NOT chdir、自动查找其他 worktree、生成可执行 cd 命令或写剪贴板。该确认不改变既有显式 `--resume` 的跨目录契约。

#### Scenario: Decline a different-directory target
- **WHEN** 用户选中另一目录会话后按 Esc 或接受默认返回选项
- **THEN** 回到列表，未执行恢复、读取项目指令或修改 journal

#### Scenario: Confirm recovery in the current workspace
- **WHEN** 用户明确确认在启动 cwd 继续另一创建目录的会话
- **THEN** cwd 不变，项目指令和工具权限来自当前 workspace，原 metadata/native history 不被重写

### Requirement: Startup recovery exposes cancellation and failure stages honestly

恢复请求 SHALL 具有唯一接收边界。取消早于接收时 MUST 不启动恢复；接收后取消 SHALL 请求终止并等待确定结果和资源清理，不能宣称已撤销持久化变化。恢复成功与取消竞争时，未交付的活动资源 MUST 由原 owner 关闭，禁止泄漏 writer 或启动 Chat。恢复已被接收后 Esc/Ctrl+C SHALL 取消整个启动，确定结果且清理成功返回 130；结果不确定或清理失败返回 1。

发生在可能修改 journal 之前且清理成功的拒绝 SHALL 可返回原列表，保留选择和搜索，等待用户显式重试。已开始合法 repair/compensation 后的失败、Sync 不确定、poisoned 或清理失败 SHALL 结束本次启动，不发布可交互 Chat、不自动重试、不承诺 bytes 未变化。已成功提交的修复/补偿 MUST 保留，不为失败或取消回滚 append-only facts。超时 MUST NOT 放弃资源所有权，必须保持最终完成信号及清理责任。

#### Scenario: Cancel before recovery admission
- **WHEN** 请求尚未接收便被取消
- **THEN** 不读取目标、不获取 writer、不产生恢复副作用

#### Scenario: Cancel after a successful recovery before handoff
- **WHEN** 恢复已产生有效活动资源，但取消先于 Chat 接收完成
- **THEN** 原 owner 关闭 writer/Provider/工具资源并等待完成，UI 不进入 Chat

#### Scenario: Fail after a legitimate durable repair
- **WHEN** 合法修复或中断补偿已发生，后续 artifact/工具/Runtime 装配失败
- **THEN** 保留合法事实并释放资源，以失败结束启动，不将结果描述为只读拒绝或自动重复恢复

#### Scenario: Reject invalid history before repair
- **WHEN** 配置或 native 校验发现不兼容、损坏或旧开发 shape
- **THEN** 修复前拒绝，journal bytes 不变，清理成功后允许用户在列表中另行选择

### Requirement: Resume closes completion checks using only frozen facts

resume SHALL 在连续 exclusive lease、全部当前记录/replay/Provider/checkpoint 校验及合法显式 repair 后，先本地关闭中断摘要，再收口未完成 Stop，最后才安装当前 Hook 来源和接受新输入。不得读取旧配置/脚本/artifact、请求信任、查询 PID、重新执行 Hook/工具或自动请求 Provider。允许纯内存 Provider codec 从已验证事实编码本地交付，不等于允许网络请求。

checks plan 未 started 或仅有成功前缀时 SHALL 同批追加 plan-scope、recovery-origin decided(cancelled, session_interrupted_before_stop_hook) 与 turn_failed，processed 保持前缀；不得给未启动项制造 finished。unavailable plan SHALL 使用冻结的配置/匹配错误收口，不重新推测当前配置。已 started 未 finished 的唯一项 SHALL 与 hook-scope、recovery-origin outcome_uncertain finished、decided(outcome_uncertain) 及 turn_failed 同批，来源指向该真实 ordinal，不宣称旧进程 cleanup 已确认。此前 sample、usage 和事实 bytes 保留。

#### Scenario: Close a check before it starts
- **WHEN** journal 以 sample/usage/checks plan 或合法成功前缀结束
- **THEN** 本地取消并关闭 turn，零 loader/trust/runner/executor/Provider 网络，未运行后缀没有假 finished

#### Scenario: Close an uncertain completion command
- **WHEN** Hook started 已保存而 finished 缺失
- **THEN** 仅该项补 uncertain，决定及 turn_failed 同批，不重跑、不查询进程或伪造 cleanup

#### Scenario: Preserve a frozen source failure
- **WHEN** unavailable plan 已保存而配置后来修好或删除
- **THEN** 恢复仍按原计划安全错误关闭，不重新加载配置或转为通过

### Requirement: Restored stop feedback is never resent or reauthorized

continued 决定 durable 但 native 交付缺失时，resume SHALL 以 prior 决定中最终冻结模型字节和来源纯内存准备 FeedbackOnly，并成功 Sync/finalize 恰好一条 native(hook_feedback)，再补唯一 session_interrupted turn_failed。不得重渲染 reason/wrapper、重新请求授权、增加决定/usage/计费或恢复未保存的用户队列；不得自动把本地交付发送给模型。已保存一记录或三记录交付时 SHALL 恢复实际 native entries 与真实用户关联，不再次交付、返还或重发已保存用户输入。已保存 passed/failed terminal batch 完全复用。

continued 后若有未完成 auto compaction，SHALL 先按原契约本地收口摘要，再完成 FeedbackOnly 交付并关闭 turn；成功 checkpoint 恢复被摘要的旧窗口，再交付冻结原文，不能把尚未保存的反馈或用户输入推定已经包含于摘要。feedback 交付后至其目标 sample 首次请求前的新摘要属于非法事实，不作为可重试恢复窗口；后续普通 sample/工具安全点仍沿既有规则。后续真实工具尾部仍按现有 Tool recovery 配对，不能因为 Stop 扩大执行授权。

下一次真实用户输入 SHALL 从已补偿 native history 续写；相同快照/config 下 canonical request、native 次序、opaque bytes、footprint 和 fingerprints 与同一已补偿历史不中断路径等价。历史信任不安装到新进程，当前来源只服务未来真正调用。纯内存交付编码失败必须失败关闭，durability 不确定必须 poison，不能放弃已接收义务而发布可用 Session。

#### Scenario: Resume after feedback without sampling
- **WHEN** continued 与一记录或三记录 native 交付完整保存后进程退出
- **THEN** 恢复全部真实条目且只关闭旧 turn；Provider 网络/Hook 次数为零，下一真实输入请求与同一事实不中断路径相等

#### Scenario: Recover the post-feedback checkpoint
- **WHEN** continued 后、反馈交付前的旧窗口 auto compaction completion 已保存而进程尚未继续
- **THEN** 恢复新窗口、交付原冻结反馈并关闭，不重新摘要、自动发请求或宣布旧回合成功；反馈后的再摘要不是此合法窗口

#### Scenario: Resume after the hook script disappears
- **WHEN** 有已保存检查/反馈的脚本、配置或输出对象消失
- **THEN** 恢复 bytes 前缀不变，历史只读详情和下一请求仍只由 native/frozen facts 生成

#### Scenario: Complete a pending local delivery
- **WHEN** continued 冻结决定已保存但没有 native feedback
- **THEN** 本地交付恰好一次原最终字节并关闭旧 turn，无新决定/计费、重渲染、配置读取或网络

#### Scenario: Close compaction before delivering frozen feedback
- **WHEN** pending delivery 期间 compaction_started 已保存而 completion 缺失
- **THEN** 先本地保存 compaction_interrupted，再交付反馈并关闭，不恢复未保存用户 claim 或重试摘要

#### Scenario: Recover an admitted user correction
- **WHEN** 三记录交付已 Sync，而内存 finalize/宿主通知前崩溃
- **THEN** 反馈和真实用户 InputIDs/Skill 附件均恢复一次，用户输入保持 committed；无反馈重复、队列返还或虚构用户事件

### Requirement: Completion recovery retains lease and repeated-crash idempotency

Stop reconciliation SHALL 与 load/repair/writer 共用同一连续文件所有权窗口，直到最终 Sync/Close；真实竞争进程在读后 repair、append 或 Provider 恢复前 session_busy，失败路径 journal bytes 不变。二次崩溃后的恢复不得重复 finished/decision/native feedback/user inputs/usage/terminal，seq 单调且原前缀不改写；只补实际缺失的本地交付或终态。任何更早语义/Provider 损坏即使另有半行，也必须在 repair/补偿前整体拒绝；Sync 不确定不得发布可用 Session。

#### Scenario: Compete with recovery from another process
- **WHEN** 持有者正在补偿 Stop 而真实子进程请求同 journal
- **THEN** 子进程 session_busy、零 repair/append，持有者释放或崩溃后才可重新获取 lease

#### Scenario: Crash after a recovery batch
- **WHEN** 首次补偿交付已 Sync、terminal 尚未保存时再次退出
- **THEN** 第二次恢复复用交付，只补真正缺失终态，不重复任何模型反馈、用户输入或预算扣账

#### Scenario: Reject corruption before repairing a suffix
- **WHEN** 合法外壳下的 Stop 身份/计量/反馈语义非法且文件另有半行
- **THEN** 拒绝且全部原 bytes 不变，零 repair/补偿/外部调用

### Requirement: In-chat resume validates the selected thread under its exclusive lease

聊天内选择器 SHALL 以用户选中的完整 canonical thread ID 定位目标。直接输入完整 canonical UUIDv7 SHALL 跳过 Catalog 查询、列表和预览，使用同一个显式恢复入口。指向当前源 thread 的请求 MUST 在尝试取得目标 lease 前识别并返回，保留现有聊天实例。Catalog 候选与预览只提供选择依据，缺失或陈旧的索引行不改变 journal 的恢复资格。

系统 MUST 在读取目标 journal 前取得其跨进程 exclusive lease。在同一描述符与连续 lease 下，先校验 Session/thread 身份、根线程或分支归属、日志起点、适用的分支继承前缀与最新分支边界、目标 `creation_cwd` 与规范化启动 cwd 的精确匹配、当前激活目标的 Provider family/wire/model 和有效服务标识的精确匹配以及现有回放、原生历史和 checkpoint 契约。只有通过上述校验后才允许执行现有尾部修复与中断补偿，并将 lease 转交给目标 writer。目录检查采用既有启动路径规范化语义，保持实际工具工作区和进程目录。启动选择器、`--resume`、`--continue` 和 headless 继续使用各自的工作目录与恢复规则。

聊天内恢复 SHALL 使用首次激活时冻结的实际工作区和私有存储根权限。目标操作 MUST 使用原目录描述符或在实际取得后验证身份等价的描述符，再进入 journal 读取、修复、补偿、artifact 维护或其他写入。若采用重新打开路径的方式，验证结果必须绑定到实际用于操作的描述符。发现替换或身份无法确认时，系统 SHALL 在相关操作前拒绝，不得改用同名目录、空存储或其他权限根。

#### Scenario: Locate a target outside the picker results
- **WHEN** 用户输入当前列表范围外的完整 canonical thread ID，且目标与当前工作区及配置匹配
- **THEN** 应用直接取得该目标的 lease、验证 journal 并恢复原 Session/thread，不打开列表或选择替代会话

#### Scenario: Keep the active thread when its ID is supplied
- **WHEN** 用户输入当前聊天的完整 thread ID
- **THEN** 应用提示当前已在该会话，且不重新取得源 lease、装配或挂载聊天

#### Scenario: Reject stale metadata before repair
- **WHEN** Catalog 显示目标可恢复，但 lease 下读到的 journal 目录或 Provider 配置不匹配，且尾部存在未提交数据
- **THEN** 应用在 repair 前拒绝目标，目标的 committed records 和未提交尾部逐字节保持原样
- **THEN** 应用保留源会话，跨目录时指引从目标创建目录使用独立 CLI 恢复

#### Scenario: Reject a target acquired by a competing process
- **WHEN** 用户确认目标前后，另一进程已取得目标的活动 writer lease
- **THEN** 应用返回 `session_busy`，目标不发生读取后修复或补偿，源继续持有原 lease

#### Scenario: Reject a substituted workspace or storage root
- **WHEN** 确定性屏障在冻结目录身份后、取得目标操作实际使用的描述符前暂停恢复，期间原工作区或私有存储根被替换为同路径的另一目录
- **THEN** 系统拒绝不匹配的描述符，且替代目录未被用于读取 journal、修复、写入或 artifact 维护。源会话及原数据保持原状

#### Scenario: Switch between a source and its branch in the same workspace
- **WHEN** 用户在空闲聊天内按完整 ThreadID 恢复兼容且与启动 cwd 相同的另一个分支或源线程
- **THEN** 应用分别在源与目标的所有权窗口内完成既有交接，目标在自己的 ThreadID、lease 和最新提交位置继续

### Requirement: In-chat recovery isolates the source until handoff acceptance

从目标恢复请求接收至交接被接受前，源会话 MUST 保留原身份、writer、持续 lease 和已保留的聊天状态。接收前取消 MUST 阻止目标恢复。接收后取消 SHALL 请求停止并等待目标的已知持久化结果或确认其不确定，再等待资源清理。接管前作废的成功结果亦由原 owner 清理。恢复使用现有仅依据持久化事实的本地补偿，不自动执行模型请求、历史工具或 Hook。

目标恢复 SHALL 区分 journal mutation 的接收、Sync 成功确认和 durability 不确定。已合法提交的目标尾部修复、补偿以及既有孤儿 artifact 回收结果 SHALL 保留。artifact 回收只能在目标连续 lease 下，以完整验证的目标引用集合为依据，仅处理目标的孤儿，不改动已引用 artifact 或任何源会话数据。

系统 SHALL 将前序写入造成的 poison 与最终 Sync、描述符关闭和 lease 释放的结果分别判断。交接前失败或取消时，只有目标最终清理确认成功且源仍健康，系统才 SHALL 让用户返回源会话并准确报告目标结果。前序 append 或 Sync 不确定的目标实例 MUST 停止接受操作，报告恢复结果不确定，并禁止自动重试，即使最终 Sync 和释放成功也须报告该不确定性。最终清理失败或超时 SHALL 以错误结束交互。超时须沿既有升级路径保留唯一清理 owner，观察最终完成及资源释放后才报告退出。

#### Scenario: Cancel after a durable target repair
- **WHEN** 合法的目标尾部修复已 Sync，但取消早于交接接收
- **THEN** 修复保留，目标在释放全部资源后退出准备状态，源以原运行实例和 lease 恢复交互

#### Scenario: Keep completed orphan maintenance confined to the target
- **WHEN** 目标在持有连续 lease 且完整核对 artifact 引用后，已回收自身孤儿并同步目录，随后在接受交接前取消
- **THEN** 目标孤儿保持已回收状态，目标的已引用 artifact、源 artifact 与源 journal 均保持原样，目标释放全部资源后返回源会话

#### Scenario: Isolate an uncertain target write
- **WHEN** 目标中断补偿 Sync 失败而使 writer poisoned，后续最终 Sync、描述符关闭和 lease 释放均确认成功
- **THEN** 应用报告目标恢复结果不确定，不自动再次恢复目标，源仍可接受用户显式提交

#### Scenario: Finish cleanup after failed candidate release
- **WHEN** 交接前停止候选后，目标最终 Sync 或关闭描述符失败，或最终清理达到关闭时限
- **THEN** 清理责任仍由原 owner 持有，交互进入错误退出并等待其最终完成信号，不发布目标或将源会话作为成功回退

### Requirement: Accepted in-chat resume commits ownership transfer once

系统 SHALL 为每次目标恢复提供唯一交接接收点，并拒绝重复接收。只有目标初始可见 transcript 的首个有界页面已取得并验证、目标控制实例就绪且候选会话生命周期仍有效时，才允许接受交接。空历史使用已验证的空页面。接管前已完成且尚未送模的反馈留在源实例内。交接撤销时若源仍健康，保留仍有效的待投内容，不重启已取消任务。交接确认后丢弃源待投内容。接管前不得把候选控制进度转发到源聊天，也不得向候选路由用户输入。初始投影或控制装配失败、控制实例提前结束或候选已取消时，应用 SHALL 按交接前失败清理目标，保留仍可用的源。

接收成功后，系统 MUST 在保持目标连续 lease 的同时，按 extension/lifecycle-hooks 退役源激活实例并完成其控制循环与资源关闭。SessionEnd 仅在原实例内准入并报告安全诊断，不写入源或目标 journal，不改变目录活动时间或排序。系统 MUST 确认源 writer 最终 Sync、描述符关闭和 lease 释放完成，之后才挂载仍健康的目标、展示其初始历史并启用输入。接收后 Esc 无取消、回退或退出行为，Ctrl+C 与外部退出信号进入宿主退出及清理流程。源关闭失败或超时，或目标在挂载前意外关闭，均 SHALL 以错误结束当前交互，并由各原 owner 收尾，获得最终完成信号后才报告退出。等待期间不得回到源或开放目标输入。启动入口的取消和退出规则保持原有语义。

#### Scenario: Retain the source if the candidate never becomes ready
- **WHEN** 目标已完成 journal 恢复，但首次 transcript 投影失败、目标控制提前结束或候选 context 已取消
- **THEN** 系统拒绝接管，完成候选清理后保留源聊天，候选控制进度及输入没有进入任一聊天

#### Scenario: Keep input disabled while the previous writer closes
- **WHEN** 交接已被接受，源 writer 的关闭暂未完成
- **THEN** 目标 lease 继续由宿主持有，源及目标均不接纳新输入
- **THEN** 源关闭与 lease 释放完成后，以目标原身份挂载一次，展示已验证的初始 transcript 并启用目标输入

#### Scenario: Keep cleanup ownership after the old writer exceeds its deadline
- **WHEN** 交接已被接受，确定性屏障将源 writer 的最终 Sync 阻塞至关闭时限之后
- **THEN** 原 owner 仍等待源 writer 的最终完成和 lease 释放。系统不启用目标输入，也不提前报告退出
- **THEN** 屏障解除后，宿主等待源与目标资源清理结束，再报告关闭超时

#### Scenario: Exit only through the host after handoff acceptance
- **WHEN** 交接被接受且正在关闭源，用户按 Esc，随后按 Ctrl+C 或发送外部退出信号
- **THEN** Esc 保持正在进行的交接，宿主退出信号启动有 owner 的退出流程。系统等待两侧清理完成，未回到源，也未启用目标输入

### Requirement: In-chat resume reconstructs target state from target facts

系统 SHALL 从目标的已验证 native history、checkpoint 和当前 journal 重建独立控制实例、可见 transcript、工具和 Hook 历史、任务清单以及 artifact 访问范围。连接设置、启动推理配置、传输、缓存及预算 SHALL 沿用当前已激活选择的整组冻结设置。项目指令、Skill 和 Plugin 来源沿用本进程的冻结快照。Hook 声明使用交接时本进程最近一次成功加载的完整快照，沿用来源访问时的身份与内容校验。临时工具授权、Hook 信任或拒绝、审批委托、未交付的异步结果、Read 观察、运行中 effort 覆盖及瞬态缓存 continuation SHALL 按新实例初始化。接管前后的控制观察和 UI 结果 SHALL 绑定各自的实例身份。即使返回同一线程，新实例也须使用新的 `activation_id` 写入后续 `turn_started`，不得复用历史运行的消费资格。

在目标持久化事实、冻结设置、下次输入与该次 SessionStart 的确认结果及最终上下文字节相同的条件下，聊天内恢复和独立启动恢复 SHALL 生成等价的 canonical 请求、原生 item 顺序和缓存指纹。交接本身只使用已有 Session record/checkpoint 契约，无额外记录、版本或数据迁移。

#### Scenario: Continue the target's native history on either Provider
- **WHEN** 切换到已保存原生推理、工具调用配对与 checkpoint 的目标，随后提交首条新输入
- **THEN** 请求由目标的已验证原生历史与已提交的新输入及可选 SessionStart 上下文续写，canonical bytes、原生顺序和缓存指纹与相同条件下的独立恢复一致，新 records 追加到目标的下一 seq

#### Scenario: Switch back within the same process
- **WHEN** 用户为源会话临时授权工具和 Hook 并覆盖 effort，切换期间磁盘上的配置或声明发生变化，之后切回源
- **THEN** 新实例使用当前选择的冻结设置和最近一次成功加载的 Hook 声明，不因磁盘改变自动重载，恢复此前 durable 历史与任务状态，工具权限、Hook 信任及 effort 从各自的初始状态开始

#### Scenario: Use the active target after switching profiles
- **WHEN** 进程以 A 启动，随后经 `/model` 激活 B，用户按 ID 恢复与 B 匹配的另一线程
- **THEN** 使用 B 的配置及全新实例恢复，忽略尚未激活的选择与 A 的临时 effort。直接恢复仅与 A 匹配的线程失败，B 状态不变

### Requirement: Resume closes an interrupted PostCompact without retrying observation

当成功 checkpoint 已持久化但 planned PostCompact 仍有未关闭的尾部时，恢复 SHALL 在连续 exclusive lease 下完成 Session 与双 Provider 原生校验，按原成功序号安装同一窗口并用当前 writer 追加一次本地 `post_compact_hook_closed`。关闭遵循 Session 前缀规则。孤立 started 或已有清理不确定的 finished 记为结果未知，真实取消保留取消，全部确定结束按真实结果结算，其余前缀记为中断。恢复不得补造 started、finished、授权、清理或退出信息，不重读旧命令或运行进程，不发 Provider 请求，不写重复 checkpoint 或 `compaction_failed`。尾部关闭先于既有 Stop 或 turn 的本地收口。关闭追加或 Sync 失败须阻止恢复接纳；已成功提交的关闭在再次恢复时复用。离线预览共用完整验证并保持只读。

#### Scenario: Recover either side of dispatch

- **WHEN** 成功 checkpoint 已 Sync 后进程退出，journal 尚无 PostCompact started，或最后一个 started 还没有 finished
- **THEN** 恢复新窗口，无 started 时记录中断，孤立 started 时记录结果未知并保留真实准入身份；不询问旧信任、不运行脚本或摘要，下一实际请求的原生顺序、canonical bytes 和缓存 fingerprint 等于同一已提交窗口的持续运行

#### Scenario: Recover the observer before resolving a pending Stop

- **WHEN** 自动压缩后置检查中断，而 Stop 的本地 native 反馈仍待交付
- **THEN** 先关闭后置尾部，再依原规则本地交付和结束旧 turn；再恢复时三者均不重做

### Requirement: Resume reconciles SessionStart without rerunning old attempts

在线恢复 SHALL 在连续 exclusive lease 下校验完整的 SessionStart 前缀、关闭、实际原生正文与作用域。离线预览共用验证并保持只读。所有完整批次的在线语义、原生和 checkpoint 校验 MUST 早于 repair 和 append。已读到的尾批完整行须先通过固定形状及合法前缀校验，才可进入既有尾部修复。已保存 applied 关闭时，以其真实序号恢复已提交上下文，startup/resume 交付同时保留同批的真实输入。恢复不得重新注入或计费已提交的上下文，不读取旧脚本或信任，不自动发送网络请求。

合法未关闭前缀 SHALL 由原 lease 下的 writer 本地结算。只有已开始且无 finished 或已有不确定执行的前缀才报告结果未知，其他开放前缀依据已保存的事实报告中断。恢复关闭只保存能够由耐久证据推出的关联、范围和安全状态，不得补造进程退出、清理、授权或候选正文。恢复 SHALL 先按既有规则处理适用的压缩和 PostCompact，再关闭已有 durable plan 的旧 SessionStart，最后按原义补偿旧 Stop、工具或 turn 生命周期。恢复关闭自身须先 Sync 才能补偿同一 turn。未确认的写入 SHALL 阻止后续副作用，已提交的恢复关闭在下次恢复原样复用。成功 checkpoint 若尚无 compact 计划便中断，恢复仍只安装已保存窗口。

完成独占恢复和本地结算、成功接管交互根线程或分支线程后，新实例 SHALL 将 `resume` 作为自己的待处理来源；仅由后续首个符合条件的实际对话回合消费。候选打开、预览、切换放弃与非交互路径 SHALL 不启动该检查。新尝试具有自身计划、真实 turn 和独立信任，旧尝试与旧压缩行为不产生新 `compact` 触发。

#### Scenario: Recover a started check without a result
- **WHEN** startup、resume 或 compact 的最后一个检查已有 durable started，进程随后在 finished Sync 前退出
- **THEN** 同一 lease 下先本地关闭旧检查为结果未知，再按现有规则关闭旧 turn，期间无 Hook 进程或 Provider 请求

#### Scenario: Restore an already applied compact context once
- **WHEN** compact 的 applied 关闭已 Sync，公开压缩成功或下一普通 sample 尚未发布
- **THEN** 恢复以已保存 checkpoint 和补充上下文的顺序构建有效窗口，无重复交付，canonical 请求、原生顺序和缓存指纹与相同已保存输入和设置下的持续运行等价

#### Scenario: Reject malformed context before repairing an unrelated tail
- **WHEN** 已提交的上下文与关闭证据不同，journal 末尾另有未完成写入
- **THEN** 全部原始 bytes 保留，不修复尾部，不运行脚本

### Requirement: Resume settles prompt checks before ongoing turn compensation

恢复 SHALL 在连续 exclusive lease 下，先完成完整前缀、合法尾批和 Provider 原生语义验证，再 repair 和本地补偿。离线预览及分支前缀验证共用检查事实的语义验证。尚未关闭的 `UserPromptSubmit` 必须在该 turn 的 Stop 反馈、Tool Loop 或中断终态前关闭并 Sync。已关闭检查、实际执行决定和完整原生交付保持原记录。恢复只结算缺失事实，不请求信任、不启动脚本、不发送网络请求，也不推断尚未写入的用户正文或授权。

复制原生历史的分支 SHALL 只继承切点内已关闭的检查事实、占用过的 InputID 和真实已提交的原生输入。摘要分支不继承源的检查事实、输入或标识。旧记录不给新实例授予信任。分支或恢复实例随后领取的新输入按自身冻结配置和信任正常检查。

#### Scenario: Recover an interrupted prompt check before Stop feedback

- **WHEN** durable Stop 决定尚欠反馈交付，且真实纠正的 `UserPromptSubmit` 前缀在启动事实后中断
- **THEN** 本地结算检查后仅交付原冻结反馈并结束旧 turn。未保存纠正不进入原生历史，再次恢复不重复任何已 Sync 事实

#### Scenario: Verify inherited checks and trust the next input independently

- **WHEN** 从含已拒及已提交输入的已关闭前缀复制原生历史并进入分支
- **THEN** 验证并继承原有标识与历史，创建和切换期间没有检查运行。下一条新输入须按分支实例的当前信任规则审查

### Requirement: Recovery closes independent hook runs without replaying feedback

恢复 SHALL 在连续 lease 下完整验证独立运行身份、目标、审批来源和实际送模的原生关联，按 session/jsonl-store 核对准入、结束、交付凭据和目标 `turn_started` 的 `activation_id`，保留手动压缩的真实准入实例。完成适用的尾部修复后，先按既有顺序收口禁止插入其他记录的开放计划和压缩紧邻链。到达合法位置后，只为缺少结束记录的 `hook_run_started` 追加一次对应的恢复来源 `hook_run_finished`，保留原准入身份，记录结果未知，不制造已确认清理、退出、审批或反馈。八种纯观察事件不参与恢复。未准入项不补运行事实。缺失普通审批或工具结果时仍按工具恢复规则结算。以最后实际提交序号续写，按业务前驱判断中断。原 turn 已结束时，独立尾行不产生第二个终态，也不影响其他 turn 应有的补偿。离线预览只验证，不追加记录。

只有已提交的异步原生增量、同步提示附件与工具结果中的合格反馈可以进入恢复历史。单独的运行摘要、长度或摘要值不构成交付义务。未交付的内存候选 SHALL 丢弃。完整异步交付只恢复一次，不重开续轮、不增加 usage、不重算已冻结预算。不得读取旧配置或命令、重建授权、唤醒模型、重跑 Hook 或工具。原有 Stop continued 的本地交付义务独立履行。损坏或 Sync 不确定沿用既有失败关闭规则。

#### Scenario: Reconcile a suspended run after a protected chain
- **WHEN** 异步 PreCompact 已准入，成功 checkpoint 已安装，进程在同步 PostCompact 或 SessionStart(compact) 的开放前缀内退出
- **THEN** 按各自证据先关闭开放前缀，不新建检查计划。再以原运行身份结算未知，保持 checkpoint 的序号及用量。再次恢复不重复补偿

#### Scenario: Recover a completed worker without a delivery
- **WHEN** 已结算的异步检查仅有长度和摘要，进程在交付批次完整保存前退出
- **THEN** 不推测或补发原文，已保存样本和配对输出按原事实恢复。重启不执行检查或自动采样

#### Scenario: Restore a committed extra sample boundary
- **WHEN** 无 calls sample、usage 与 async_hook_context 已同批 Sync，下一次普通采样前中断
- **THEN** 恢复两个原生增量和一份真实 usage，本地补唯一中断终态，再次恢复不重复提交或请求 Provider

#### Scenario: Separate a delegated verdict from an admitted tool
- **WHEN** 审批检查已结束但未保存审批决定，或 decision_source=hook 的 allow 已保存但缺少执行准入
- **THEN** 分别按审批前或执行前中断收口，零授予、零执行，不以历史结果批准新调用

#### Scenario: Retire only an activated source
- **WHEN** 聊天内恢复在交接接收前被取消，随后一次交接成功接受
- **THEN** 第一次不为切换派发 SessionEnd，未激活候选也不执行。第二次只由源实例在其资源关闭前按本次退役原因处理，目标不接收源实例的后台结果。退役观察结束后源 journal 字节和目录活动时间不变

### Requirement: Completed tool groups cannot reopen after an async continuation

同一回合的工具结果及原生输出已经完整配对，后续无调用 sample、对应的 `sample_usage` 和带 continuation 交付凭据的 `async_hook_context` 原生增量已同批 Sync 时，系统 SHALL 按最后仍未完成的义务恢复。旧工具组只贡献已提交历史，不再产生待执行或待配对义务。完整回放与仅元数据回放 MUST 对该前缀作出相同的合法性判断。

#### Scenario: Stop after a committed continuation that follows tool outputs
- **WHEN** 进程在该批次 Sync 后退出，下一次采样尚未提交，无待闭合的同步 Stop 或新工具组
- **THEN** 对可获得租约的合法会话，目录核对保留条目，离线预览显示未完成且不写 journal。在线恢复在原生验证、必要修复和应前置的同步义务完成后，以原回合身份仅补一次 `turn_failed(code=session_interrupted)`
- **THEN** 两家协议均保留先前工具输出、两项续轮原生增量和每个已提交样本各一份真实用量。恢复旧回合不执行工具或检查脚本、不重新交付反馈、不自动采样。异步上下文不进入用户输入召回

#### Scenario: Repeat recovery or complete the next sample normally
- **WHEN** 已补过中断终态再恢复，或对照回合已正常保存后续最终样本和成功终态
- **THEN** 系统 SHALL 保持已有终态、历史及计量，不补写第二份终态或重复输出。相同配置和相同已提交前缀下，恢复得到的下一请求与原生基准的规范字节、条目顺序和缓存指纹一致

#### Scenario: Settle a different pending background run after the turn
- **WHEN** 已消费反馈的来源已结算，另一个独立后台运行仍缺少结束记录。恢复进程已保存该回合中断终态，在结算另一运行之前再次退出
- **THEN** 下次恢复 SHALL 只补缺失运行的恢复来源 `hook_run_finished`，不得再次补回合终态、消费旧凭据或生成新反馈。若独立结束记录已经存在，继续恢复不得重复结算

#### Scenario: Distinguish delivery after tools from an extra sample
- **WHEN** 工具输出后仅保存工具后异步增量，或该增量连同真实追加输入保存，没有新的无调用样本
- **THEN** 恢复 MUST 保留已配对输出和实际交付，不重复提交或虚增样本计量。该交付不消耗无调用样本触发的一次异步续轮额度

#### Scenario: Classify a new obligation after the continuation
- **WHEN** 续轮之后已有新的待配对工具组或未闭合的 Stop 检查
- **THEN** 系统 MUST 按新的工具或 Stop 义务恢复，不得用普通中断收口跳过它们

#### Scenario: Reject an invalid continuation before selecting recovery
- **WHEN** 交付凭据被重复消费、采样序号不符，或同一回合试图提交第二次无调用样本触发的异步续轮
- **THEN** 系统 MUST 拒绝非法组合且不写补偿，不得通过尾部分类放宽语法或原生校验

#### Scenario: Discard a torn batch without consuming its feedback
- **WHEN** 只留下续轮批次的合法未提交前缀，且完全满足现有尾部修复条件
- **THEN** 系统 SHALL 依据前一个完整边界选择恢复工作。只有在线恢复完成校验后可按原规程修复，残批中的 sample、usage 与交付均不生效，禁止补发未提交反馈

### Requirement: Recovery preserves uncertainty across the tool output commit boundary

活动工具组的结果或与该组绑定的同步前置、后置检查已有可验证的不确定事实时，恢复 SHALL 保留回合级 `outcome_uncertain` 原因，包含配对输出已经持久化而回合终态未持久化的情况。工具和检查各自的身份、结果及执行事实 MUST 分开保留。已配对的恢复计划 SHALL 只携带本组的有限结论，不保留可再次编码的调用。未配对时 MUST 根据真实调用及补偿结果推导，不能注入自选原因。已完整收口的回合不得重分类或改写。

#### Scenario: Resume on either side of the output boundary
- **WHEN** 一组调用中较早的调用结果不确定，后续调用已取消，两个合法前缀分别结束于结果已保存但输出缺失、输出已保存但缺少终态
- **THEN** 仅前者按冻结结果补齐有序输出，两者都以原回合身份补唯一 `turn_failed(code=outcome_uncertain)`。再次恢复不重复写入或触发任何外部执行

#### Scenario: Interrupt reconciliation after it has saved outputs
- **WHEN** 初次恢复为已开始但无结果的调用补写不确定结果、适用的 Post 跳过及输出，在终态提交前再次中断
- **THEN** 再次恢复 MUST 从已保存的事实得到相同的不确定原因，禁止丢失原因、重跑工具、重新授权或自动采样

#### Scenario: Distinguish check uncertainty and ordinary interruption
- **WHEN** 仅同步检查不确定而目标工具未执行或已有确定结果，或对照组所有调用及其检查均确定
- **THEN** 仅检查不确定时 SHALL 保留目标工具原有结果和准入状态，回合原因体现不确定性。无不确定证据的已配对工具组在等待下次采样时中断，仍以 `session_interrupted` 收口

#### Scenario: Keep the conclusion local to the current group
- **WHEN** 工具输出之后仅追加合法 steering 或 `AsyncAfterTools`，或者后续已接受新的样本批次
- **THEN** 前者保留已配对组的结论。后者 SHALL 依据新前缀选择工具、Stop 或普通中断计划，禁止历史组、独立 `PermissionRequest` 或异步运行改写本组归因。不同边界仍须分别满足现有合法性约束

#### Scenario: Reload the actual terminal after an uncertain write
- **WHEN** 上次未确认 `turn_failed` 的写入结果，随后在新的连续租约下重新加载
- **THEN** 已存在合法终态时 MUST 复用，缺失时仅按完整验证后的活动前缀补缺。损坏或原生校验失败时拒绝恢复，不得猜测已保存或重放执行

### Requirement: Replay hands off exactly one current turn recovery decision

Session 在完整回放成功后 SHALL 对消费者交付唯一、有类型约束的主回合恢复结论。合法结论为无活动回合、普通中断、当前工具组恢复或 Stop 恢复。仅所选分支可以携带其对应的已验证证据。消费者 SHALL 只读取得该结论，修改取出的可变副本不得影响后续读取、原历史或其他消费者。回放失败时的空结果没有“已验证且无活动回合”的含义。调用方 MUST NOT 自由组合多个主计划、从历史工具或 Stop 投影重新推断当前义务，或将无效计划降级为普通中断。

完整回放和元数据回放 SHALL 对同一已加载前缀的 Session 批次、作用域、关联及主恢复结论的合法性作出一致判定。元数据结果不得包含可执行的恢复计划或历史正文。该一致性不取代在线恢复或预览专有的 Provider 原生、配置和检查点验证。预览、目录、历史切点检查与在线恢复分别遵守既有读写权限。

未完成的压缩及其相邻检查、激活检查、提示提交检查和独立 Hook 运行 MUST 按各自语法保留。无活动回合不保证所有独立工作已经结束。只有在线恢复可在完整验证及适用的尾部修复之后按依赖顺序补偿。主回合之前应结算的同步事实必须先确认持久化，未结束的独立异步运行在主回合收口后逐一结算。必需的前置提交失败或结果不确定时 MUST 停止后续补偿，不交付可用会话。再次恢复在新租约下重读实际前缀，只补尚缺失的事实。

#### Scenario: Distinguish a pending group from paired outputs

- **WHEN** 同一组调用的前缀先停在结果已齐但尚未提交原生输出处，再停在已配对且仅追加合法的工具后异步上下文或 steering 输入处
- **THEN** 前者只交付带有原序调用的工具恢复结论，后者只交付不带可重编码调用的已配对结论，并保留原组确定或不确定的归因。两个前缀都不交付普通中断或 Stop 计划

#### Scenario: Move from a completed group to a newer obligation

- **WHEN** 已配对组后提交了完整无调用异步续轮，之后分别停在下一采样之前、新工具组、或新 Stop 计划处
- **THEN** 只交付普通中断、该新工具组或该 Stop 对应的唯一结论。旧组仅保留历史作用，同一回合仍拒绝先前使用过的 Provider 调用 ID
- **THEN** 若续轮批次仅有合法可修复的残缺前缀，主结论取自其前一完整边界，不消费未提交反馈或用量

#### Scenario: Retain a delivered Stop until sampling or termination

- **WHEN** 工具输出之后出现 Stop，续轮反馈尚待交付，或交付已完成但下一采样尚未提交
- **THEN** 两者均只交付 Stop 恢复结论。前者按已保存证据处理待交付反馈，后者不重送。下一合法采样按自身结果确定主结论，回合终态清除当前回合的恢复义务

#### Scenario: Separate manual compaction from turn recovery

- **WHEN** 空闲时的手动压缩已提交检查点和对应的 compact 激活检查计划，检查尚未关闭，日志没有活动回合
- **THEN** 主结论为无活动回合，完整回放仍保留这项激活检查。在线恢复仅按其已保存事实结算，不追加回合终态，不合成新输入，不重跑检查。只读调用方不能据此执行补偿或跳过切点约束

#### Scenario: Keep independent evidence and stop on an unconfirmed write

- **WHEN** 已配对的工具组之后，新采样与 Stop 计划已同批保存，随后提交了 Stop 继续决定和纠正输入的检查前缀，恢复在关闭该检查时无法确认提交结果
- **THEN** 主结论仍为 Stop。此次不交付反馈、不写回合终态、不重复工具输出。重新加载后仅按实际缺失事实继续，未提交的用户纠正不能进入原生历史

#### Scenario: Preserve independent work through a second interruption

- **WHEN** 同一激活实例的较早回合已准入一个尚未结束的异步运行，后续回合的初始提示提交检查尚未关闭，期间没有穿插受禁止的独立记录
- **THEN** 前置检查先于该回合补偿。若回合终态已提交而独立运行尚未收尾时再次中断，重开只补该运行，主结论为无活动回合。再次重开不产生额外终态、输出或执行

#### Scenario: Return no recovery decision from a corrupt prefix

- **WHEN** 继承段边界存在未关闭义务、已配对输出被重复提交、残批中已读完整行违反现行提示提交或异步交付关联规则，或当前调用证据无法形成合法恢复计划
- **THEN** 完整与元数据语义回放都拒绝该前缀，不交付可用计划或有效目录投影，不触发修复、补偿或新执行

### Requirement: Recovery separates outstanding work from observed target changes

成功回放 SHALL 同时给出唯一主回合结论和全部适用的独立收尾依据。无活动回合不代表无待处理工作。系统 MUST 区分恢复可能进入的修改阶段、实际确认的修改、结果不明的修改和资源关闭失败。需要恢复不得被当作已经写入。完整回放与元数据回放 MUST 对同一前缀作相同合法性判定，后者不获得补偿权限。

#### Scenario: Retain independent work without a main turn

- **WHEN** 已安装手动压缩 checkpoint，随后的 SessionStart 检查尚未结束，没有活动回合
- **THEN** 只结束该检查以及确实共存的独立运行。保持 checkpoint、原生历史和用量，零新回合、零工具、零模型及零 Hook 重跑

#### Scenario: Validate before changing the target

- **WHEN** 目标同时包含待恢复 Stop 的冻结材料和可修复尾部，但当前绑定无法处理该 Stop 证据
- **THEN** 在修复、补偿或启动任何新执行前拒绝，目标字节不变。只读调用不接管，也不得从旧主回合推断补偿权限

#### Scenario: Preserve phase boundaries after partial success

- **WHEN** 同一前缀有需先结束的同步义务、主回合及之前启动的未结束异步运行
- **THEN** 按合法前缀先完成前置义务，再由对应提交者结束主回合，最后逐条结束剩余异步运行。不得越过失败位置。已确认的前缀和后续不确定性分别保留
- **THEN** 再次独占加载后仅从实际缺口继续。停止检查或工具结果已提交时不得重复提交，不重复投递已交付反馈。已有 Stop 决定但仍缺冻结反馈交付时，只补尚未确认的交付

#### Scenario: Report actual mutations on candidate cancellation

- **WHEN** 聊天内恢复在任何补偿被接受前取消，且没有尾部修复、存储维护或清理失败
- **THEN** 不报告已修改目标，不交接候选，来源在许可安全释放后仍可使用
- **WHEN** 修复或部分补偿已确认，随后写入不确定、候选装配失败或取消
- **THEN** 目标已确认变更不得被撤回或被取消提示掩盖。对已发生的不确定性单独提示，维护报告和最终清理失败独立保留。清理不安全时不得宣布来源可继续

#### Scenario: Keep recovery facts when the prepared target is rejected

- **WHEN** 聊天内恢复已确认目标变更，界面对尚未接收的候选进行最终校验时拒绝，宿主清理后允许返回来源
- **THEN** 恢复草稿并保留目标变更的真实结论。界面的候选拒绝原因不能覆盖宿主已报告的持久化或维护结果。过期回执不得污染下一次切换

#### Scenario: Observe cancellation at the correct recovery boundary

- **WHEN** 只有工具恢复待接管，宿主在进入该补偿前已观察到取消
- **THEN** 不启动本次工具补偿。另有已经完成的修复或维护时，仍按实际结果报告
- **WHEN** 工具补偿已接管，取消在结果、配对或终态之间到达
- **THEN** 原持有者等待该段的确定结果或首个不可确认故障。取消不得被报告为撤销成功，不能因此继续派发新的独立工作、交付候选或重开另一补偿者

#### Scenario: Keep startup and live handoff decisions distinct

- **WHEN** 启动恢复已进入可能修改目标的阶段后失败，即使尚无已确认批次
- **THEN** 保留启动阶段原有的保守失败处理，不自动选择别的线程。只读校验失败且清理成功时仍允许原有显式重试。保留启动取消的既有退出语义，不把保守标记本身当作持久化不确定
- **THEN** 聊天内恢复继续依据真实目标变更、清理和来源状态决定能否返回。成功交接后正常在线写入不得计入先前的恢复报告

### Requirement: 恢复仅在源线程本地结清独立分支摘要

恢复 SHALL 在源日志连续独占租约下验证 `fork_summary_started`、适用的手动范围前置检查、源原生窗口、独立生成的终态及其可用的用量证据。完整验证早于尾部修复、写入和补偿。已关闭的生成只提供源端审计和计量，`generated` 的正文摘要值不能还原可转移的正文或创建许可。任何终态均不改变源的有效原生窗口、压缩前驱、真实输入或任务状态。

对合法但未完成的独立生成，恢复 MUST 在必要的修复和同步之后、接收新输入前，以原操作身份追加唯一的 `fork_summary_finished`，结果为 `interrupted`，计量状态为 `unavailable`。已接纳且缺失结束事实的异步运行按独立运行规则在生成结束后本地结算。此前已保存的前置检查结果不得覆盖，不补造未完成的同步检查、模型输出或用量。不以 `compaction_failed` 代替生成终态，不执行 PostCompact 或 SessionStart(compact)，不重新发请求、执行工具或脚本、寻找或发布目标。写入结果不确定时停止后续写入和副作用，保留所有权直至清理完成。再次恢复只结清实际缺口。

#### Scenario: 生成开始后进程退出

- **WHEN** 源有已确认的独立生成开始及部分同步前置事实，或已准入异步检查，尚无生成终态便退出
- **THEN** 恢复先保存中断的生成终态，再仅结清实际悬空的异步运行。再次打开不重复写入。没有新 checkpoint、工具执行、模型请求或目标分支

#### Scenario: 生成完成后在授权前退出

- **WHEN** 源端已有 `generated` 及真实计量，用户尚未确认创建便退出
- **THEN** 重启恢复相同窗口且只计算一次源端生成用量，不重复生成、不补失败、不恢复待授权正文或自动创建目标

#### Scenario: 拒绝损坏的生成证据

- **WHEN** 源日志的生成终态与开始身份、有效原生来源或计量证据不符，另有末尾半行
- **THEN** 只读验证失败，保留全部字节。不得修复、追加、安装窗口、激活候选或请求模型

### Requirement: 目标从获准的原生摘要起点独立恢复

所有恢复入口 SHALL 仅用目标日志验证 `thread_summary_forked` 的独立单记录首批、逻辑 Session、真实根与直接父身份、目标绑定、源 family 和完整切点见证、`checkpoint` 或 `generated` 来源及 `compaction_id`、正文 SHA-256 和目标原生包装。来源见证仅供本地一致性校验，不证明当前父日志内容，也不授权新的披露。恢复只信任符合既有私有存储和独占写入假设的目标日志。不得将其内部校验等同于对历史审阅原件的独立认证。不得为验证它打开父日志、取得源凭据或复制源内容。初始摘要形状、身份、位置或内容证据不合法时必须拒绝，不得作为普通空根恢复。后续子分支须同时核验本日志的全部原生继承链。

仅有摘要起点也 SHALL 允许恢复，在无其他后续记录时从本地第 2 条继续。源切点只描述来源，目标计量的本地继承截止序号为 0，后续复制原生历史的子分支改用该子分支的实际复制截止序号。所有证据仍须逐项核验，只统计本线程实际发生的样本、切窗压缩和独立分支摘要。禁止从初始摘要推断源工具的结果、授权、输入、执行占用或补偿义务。等待真实输入，按 `session/branch` 保持直接续写和恢复续写等价。 起点类型由合法首批确定。仅有初始摘要或另有一条改名记录仍按分支确认目录及日志持久性，不得按记录总数推断初始根。

#### Scenario: 来源序号大于目标全部序号

- **WHEN** 源最后提交序号为 800，目标在低于 800 的本地序号上完成采样与压缩，随后普通派生并分别恢复
- **THEN** 目标的用量与未重启时一致。其原生子分支验证复制前缀但只统计自己的新增用量，双方均未计入跨协议祖先的费用

#### Scenario: 只恢复目标侧真实义务

- **WHEN** 摘要正文提及父线程调用、批准、任务清单或可读取的产物，目标本地尚未开始对话
- **THEN** 目标无可重放调用、待补偿回合、工具权限、文件观察、任务状态或继承费用。交接和恢复均不发请求，新输入按新实例规则处理

### Requirement: Resume closes handed-off commands without resuming a process

持有独占租约且完成验证后，所有激活路径 SHALL 从原始前缀决定工具配对和独立结算义务。禁止查询或复用系统进程身份、重新审批、重发执行、重跑检查、打开输出文件猜测结果或为恢复而发送模型请求。加载为只读历史不得补写。原生工具配对、被中断的回合和延后检查先按现有顺序恢复，在这些前缀已关闭且尚未开放宿主时才能补写独立未知结论。

#### Scenario: Distinguish an interrupted handoff from an interrupted execution
- **WHEN** 已准入但无工具结果，或已有交接回执但尚无本组原生输出
- **THEN** 前者按原执行不确定规则关闭且没有独立结算。后者沿原恢复顺序用冻结回执补齐一次原生输出，不用未知退出替换回执

#### Scenario: Close independent work after the originating turn
- **WHEN** 已配对的回执缺少结算，可能还存在后续回合、压缩或检查恢复义务
- **THEN** 保留其余义务的合法次序，在可写边界追加一份 `recovery` 来源的未知结算再开放会话。新的终态不得污染后续回合或新增模型输出

#### Scenario: Preserve execution evidence in a recovered handoff
- **WHEN** 已确认的回执含有输入改写说明，激活时缺少配对并需要延后关闭已有检查
- **THEN** 使用原执行说明补齐原生组输出，不换成恢复专用短说明。延后检查按序结清，之后仅对实际结论缺失的回执补写未知，宿主首屏即为该状态

#### Scenario: Preserve the confirmed prefix after another crash
- **WHEN** 恢复写入或安装时再次崩溃，或完成提交无法确认
- **THEN** 原实例停止接纳并保留清理责任。下一次独占恢复只补缺失项，已有合法结算不再追加，完整执行结论与其原授权保持不变

### Requirement: An interrupted MCP call closes from confirmed local facts

恢复 MUST 先持有现有独占租约，只从已确认批次决定缺口。禁止读取 MCP 声明、准备缓存及服务目录，不能下载、连接、重发、重问、恢复启动信任、工具选择或共享资格。无决定的 ready 以 `session_interrupted_before_approval` 取消。已允许而未 started 以 `session_interrupted_before_execution` 取消。started 未有结果一律 `outcome_uncertain`。已有结果保留冻结字节、预算和保存引用，按原顺序补齐仅缺失的配对。已配对只补缺失的失败终态，保留既有不确定性。确认过的未执行组不产生可重试工作。拒绝或中止与结果缺少同批配对必须视为损坏。

#### Scenario: Recover before possible execution
- **WHEN** 在询问前或本次允许后、执行接纳前发生中断
- **THEN** 分别保存对应阶段的取消结果，补齐配对和失败终态，重复恢复不再追加

#### Scenario: Preserve uncertainty through the output boundary
- **WHEN** 一个调用已 started 却无结果，另一个同组结果已确认
- **THEN** 仅补偿缺失结果，复用已有结果，一次性配对并保留不确定失败，任何服务都不会收到请求

#### Scenario: Restore a closed batch without service configuration
- **WHEN** 原生配对已保存，来源文件和原服务均不存在
- **THEN** 只按证据核验或补未关闭的回合，不改写历史，当前实例从未连接、未授权开始

#### Scenario: Ignore progress and later selections during recovery
- **WHEN** 服务已报告进度等于总量，只有 started 已确认而没有结果，恢复时同名包或脚本已更换
- **THEN** 仍结算一次 outcome_uncertain，不能从进度或新版本推断成功。连续两次恢复无重发、无额外记录，也不触发新的准备或共享

### Requirement: Recover foreground delivery only from verified local linkage

父恢复 SHALL 先取得父排他所有权，验证完整已提交前缀。对前台已准入且缺失原调用结果的位置，以及按后台交接契约须补独立结算的位置，按确切子 ID 定位私有日志，并在任何修复前按父到子的顺序取得所需排他所有权，完成两侧身份、原生、预算和终态核验。同一有效工具组最多有两个已准入但缺结果的委派。按父调用顺序检查全部缺口。已核验的完整凭据、已确认无完整凭据和未检查必须逐项区分，禁止交叉、重复或部分安装。核验覆盖全部缺口后才可将计划用于写入，补偿入口须在首次写前拒绝不完整计划。子租约由宿主持有，成功时一次移交装配，失败时由当前持有者逆序逐个释放。任一缺口核验失败时禁止先行修复或补写任何位置。每份句柄只消费一次，任一关闭错误均需继续收回其余句柄，保留原错误并单独计入恢复清理失败，禁止作为普通忙重试或恢复交互。父子验证须早于父尾修复、独立事实补偿、产物清理及首次追加。保持原句柄至对应耐久确认结束或明确中止。不遍历子目录，不重跑子线程、模型、工具、Hook、审批或用户输入。旧回合按原顺序完成必要配对并只关闭一次，禁止自动继续。

#### Scenario: Cancel a ready-only delegation
- **WHEN** 父记录有 ready 而无 started
- **THEN** 按原位置补 cancelled/session_interrupted_before_execution。不访问或创建子日志

#### Scenario: Redeliver a complete receipt
- **WHEN** 子 subagent_finished 与父实际准入、子终态、采样、投影及额度匹配且已确认文件和目录耐久，父无结果
- **THEN** 安装原执行来源的冻结字节、状态、用量和预算原因，保持原 allowance。禁止降为 recovery、重新计时或再次扣费

#### Scenario: Resolve an unprovable result conservatively
- **WHEN** 父已准入且目标确实不存在，或只有合法子前缀，包括已有子回合终态但没有完整完成凭据
- **THEN** 未交接时父按原位置补 recovery 的 outcome_uncertain，安全预览至多 1 KiB。子文件只读取证。忽略符合现有装载规则的未提交尾部，禁止改写子文件。不得重建子成功或人工接管该线程

#### Scenario: Refuse ambiguous I/O and mismatched evidence
- **WHEN** 子线程被占用、打开或持久性确认失败、父子关联错配、已提交中段损坏或终答与冻结凭据不符
- **THEN** 占用且所有清理成功时返回可重试忙，其他失败明确拒绝恢复，不补写父结果，不把错误当作文件缺失。完整性或关联检查未通过时双方不得修复

#### Scenario: Stop at the next missing fact
- **WHEN** 父已有结果、整组输出已配对或补偿期间再次退出
- **THEN** 已有前台实际结果或后台独立结算的位置不再读取子日志。其余已准入缺口仍须核验，顺序补齐缺失结果、原生输出及唯一失败终态，保留不确定原因。全部结清再恢复无额外结果、输出、事件、收费或模型请求

#### Scenario: Validate before touching a repairable parent
- **WHEN** 父尾有可修复半行，但关联子日志被占用、为空、仅有半个起点、损坏或属于另一调用
- **THEN** 不截断父尾、不先补偿其他待处理事实、不清理产物或改写任一日志。释放本次取得的所有权，确认不存在与打开失败不得混淆

#### Scenario: Respect ownership when reconciliation is interrupted
- **WHEN** 父补交已经 Sync，后续内存投影、启动清理或整组原生配对中止
- **THEN** 下一次只按父持久前缀补缺，不重启子操作、不重扣额度、不再读已交付项的子文件。已有父结果保持原执行或恢复来源，严禁相互改写

#### Scenario: Validate the second child before repairing anything
- **WHEN** 父日志有半行，第一项凭据完整，第二项日志忙、损坏或属于另一调用
- **THEN** 全部租约归还成功时，占用报告可重试忙，损坏或错配拒绝恢复。父尾和两份子日志字节均不变，第一项未补交

#### Scenario: Reconcile unequal evidence
- **WHEN** 第一项已准入且确认没有完整凭据，第二项凭据完整
- **THEN** 前项按安全额度补不确定，后项按原额度安装实际结论。整组按序配对，旧回合保留不确定原因。不得通过前项缺证丢弃后项

#### Scenario: Reopen between two parent results
- **WHEN** 第一项父结果已 Sync 后再次中断，第一份私有日志已不可用
- **THEN** 仅第二个缺口需要核验。完成后再次重开不补写任何记录，不访问私有日志也不产生模型请求

#### Scenario: Distinguish an unchecked slot from missing evidence
- **WHEN** 两项都缺结果，但仅核验了 A，或计划拿 A 的证据重复填充、错位绑定 B
- **THEN** 在修复和首次追加前拒绝。直接将不完整计划交给补偿入口也不能写入首项，更不能将未核验的 B 推断为缺证

#### Scenario: Escalate failed release even when the peer is busy
- **WHEN** 第二项忙，回滚时第一份租约 Close 报错，或移交后补偿中止、主动释放失败
- **THEN** 每个已取得句柄只关闭一次，继续清理其余项，原错误和清理错误分别保留。选择器不得继续交互或把组合故障报告为可重试忙。已经确认的写入保留真实前缀

#### Scenario: Seal the recovered turn after a second interruption
- **WHEN** 旧回合的有序输出已补齐但失败终态尚未写入，或者两个缺口均凭完整凭据补交
- **THEN** 离线恢复仅追加缺失的唯一失败终态。本组任一结果或同步检查不确定时采用 outcome_uncertain，否则采用 session_interrupted。已有配对不能重编，不自动重跑或继续采样

### Requirement: Recovery distinguishes handoff pairing from missing background settlement

取得父独占租约后，恢复 SHALL 在任何修复、补偿或清理写入前验证父完整前缀和所有实际缺口。即使活动回合已经结束、切换到后续回合、仅缺原生输出或没有前台工具恢复任务，存在已确认交接但缺独立结算时仍须按真实关联取得该子租约，按前台相同规则核验整个私有前缀、原生证据、额度、终态与目录耐久性。所有验证完成前禁止修改父子日志。遇忙、损坏、关联不符和清理失败沿用严格拒绝与租约回收规则。

若没有已确认交接回执，MUST 沿用普通前台补偿，不按控制消息或私有日志推断交接。已有回执时，缺输出只补原回执，结清其他未决义务与适用的旧回合失败终态，再单独补一份缺失结算。完整有效子凭据使用真实执行结论。只有确认目标缺失或合法未完成前缀才使用后台不确定结论。禁止修改已结束回合、启动子操作、重新收费、触发观察、弹旧提示、恢复控制权或自动采样。父已有结算时只由父日志判定待交付或已交付，不再打开私有文件。

父侧已交接但未结算的义务 SHALL 与当前前台回合分别核验。即使本次只有独立恢复，或活动回合只有初始输入、待配对读取、Stop、压缩或检查的未决尾部，均须先验证后台缺口。能确认的子完成凭据始终按执行来源冻结。已确认结算且只待交付时不构成恢复写入，恢复期间新补写的结算与已有结算均作为挂载前历史。未核验不得用空结果表示确认缺证。

#### Scenario: Crash after receipt and again after pairing
- **WHEN** 完整子凭据已存在，首次恢复仅确认原回执的配对就被打断，第二次恢复仍缺独立结算
- **THEN** 分别在写入前完成证据验证。第二次不重复配对，只关闭仍未结束的旧回合并补唯一真实结算。下一次恢复即使子文件已不可用仍可读取

#### Scenario: Reconcile after the original turn has ended
- **WHEN** 来源回合已成功，子日志是合法未完成前缀，父没有任何活动工具组
- **THEN** 原成功保留。只补后台不确定结算，待真实采样时交付。若日志忙或损坏，拒绝并保留包括可修复尾部在内的父字节

#### Scenario: Reconcile a later interrupted turn before settling an older receipt
- **WHEN** A 的交接已配对且 A 已成功，B 的读取组或自动压缩未收尾，父尾另有可修复半行
- **THEN** 先核验 A 的子证据，忙、关联冲突或损坏均不能先动父尾或补偿 B。通过后仅按 B 自己的事实收尾，再补 A 的结算。A 缺证不会将 B 的失败码改为不确定，B 的补偿也不消费 A 的结论

#### Scenario: Recover a lost installation acknowledgement
- **WHEN** 结算或投递的同步结果未能在内存安装时确认，随后在恢复补偿过程中再次退出
- **THEN** 以每次实际完整合法前缀逐项判定。已有结算不再检查私有文件，已有投递不再补交。尚无结算仍须核验原调用对应的子日志。若恢复补写结算，重开时可读但不得重放完成提示

#### Scenario: Restore exactly one pending report
- **WHEN** 结算提交后进程退出，或结果上下文已经同步但下次模型调用前退出
- **THEN** 前者恢复一份本线程待交付值，后者只恢复原生历史并收口仍未完成的回合。交互或无头显式恢复均不得重复注入或自动请求服务
