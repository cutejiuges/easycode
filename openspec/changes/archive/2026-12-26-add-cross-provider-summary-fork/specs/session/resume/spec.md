## ADDED Requirements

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

## MODIFIED Requirements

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

### Requirement: Resume settles prompt checks before ongoing turn compensation

恢复 SHALL 在连续 exclusive lease 下，先完成完整前缀、合法尾批和 Provider 原生语义验证，再 repair 和本地补偿。离线预览及分支前缀验证共用检查事实的语义验证。尚未关闭的 `UserPromptSubmit` 必须在该 turn 的 Stop 反馈、Tool Loop 或中断终态前关闭并 Sync。已关闭检查、实际执行决定和完整原生交付保持原记录。恢复只结算缺失事实，不请求信任、不启动脚本、不发送网络请求，也不推断尚未写入的用户正文或授权。

复制原生历史的分支 SHALL 只继承切点内已关闭的检查事实、占用过的 InputID 和真实已提交的原生输入。摘要分支不继承源的检查事实、输入或标识。旧记录不给新实例授予信任。分支或恢复实例随后领取的新输入按自身冻结配置和信任正常检查。

#### Scenario: Recover an interrupted prompt check before Stop feedback

- **WHEN** durable Stop 决定尚欠反馈交付，且真实纠正的 `UserPromptSubmit` 前缀在启动事实后中断
- **THEN** 本地结算检查后仅交付原冻结反馈并结束旧 turn。未保存纠正不进入原生历史，再次恢复不重复任何已 Sync 事实

#### Scenario: Verify inherited checks and trust the next input independently

- **WHEN** 从含已拒及已提交输入的已关闭前缀复制原生历史并进入分支
- **THEN** 验证并继承原有标识与历史，创建和切换期间没有检查运行。下一条新输入须按分支实例的当前信任规则审查
