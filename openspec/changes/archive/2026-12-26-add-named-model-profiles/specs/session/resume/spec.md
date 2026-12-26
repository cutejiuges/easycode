## MODIFIED Requirements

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

CLI SHALL 提供显式布尔参数 `--continue`，在进入 TUI、创建新 Session 或发起 Provider 请求前协调 Session Catalog，并从当前规范化 `creation_cwd` 中选择 Provider family、wire、model 和线程有效服务标识与当前配置完全一致的最近根线程或可恢复分支。分支以自身最新提交记录参与排序，尚无后续记录时以已提交的 `thread_forked` 为准。候选 MUST 按最后 committed record 的 `updated_at` 降序、canonical thread ID 降序确定；`--continue` 不得使用文件 mtime 排序，不得解析 symlink 获取另一个 cwd，也不得在本切片中运行 Git 或扩展到其他 worktree。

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

### Requirement: Resume requires compatible Provider configuration

所有可写恢复入口 SHALL 核实当前配置的 Provider family、wire、区分大小写的实际 model 以及由有效 API 前缀派生的服务标识。前三项须与根元数据完全一致，服务标识须与本线程最新合法分支边界或无分支时的根服务完全一致。服务绑定对单目标文件、纯环境和命名项一视同仁。API key 与地址只从此次有效配置取得。名称、传输策略、凭据引用或密钥轮换本身不改变服务匹配。同一 API 前缀仅按密钥区分账号时，不能保证账号隔离，禁止将本地匹配描述为账号已验证。恢复使用本次选定凭据，不查找原配置名或回用旧凭据。继续执行已有目录限制、推理与预算、原生历史及 checkpoint 验证。禁止使用 Profile 名、显示缩写、服务探测、Catalog 或用户输入替代该校验。

兼容性检查 MUST 在同一独占租约下按实际日志重新执行，早于修复、补偿、writer 接管、产物维护和任何模型请求。完整合法但不匹配的目标以安全英文 `session_incompatible` 拒绝，保留原文件全部字节，释放本次资源，不泄露地址、摘要、密钥引用或配置路径。缺少必需服务字段或分支链非法按损坏日志处理。不得自动选配置、换服务、改写身份、降级到旧读取方式、转换原生历史、生成替代根或分支。携带历史去异服务仅适用 `session/branch` 的独立交互授权流程。

#### Scenario: Resume with refreshed credentials

- **WHEN** 目标与当前配置的 family、wire、model、服务均相同，改用另一 Profile 名、轮换密钥或仅改变 API 前缀末尾的字面斜杠
- **THEN** 应用用本次连接及策略继续原生历史，新凭据、配置名不进入 Session 或模型输入。即使两个凭据属于不同账号，同一前缀仍按同一服务处理，不能据此宣称账号一致

#### Scenario: Reject a Provider mismatch

- **WHEN** 当前配置的 family、wire 或 model 与 Session 元数据不同
- **THEN** resume 在网络请求前失败且原 journal 保持不变
- **THEN** 系统不尝试把原生历史转换为另一 Provider 或模型

#### Scenario: Reject a retargeted name even with an unfinished tail

- **WHEN** 同名 Profile 保留协议和模型，地址从同域的一个租户前缀改为另一个，用户按完整 ID 恢复已有待补偿事实和半行尾部的线程
- **THEN** 即使目标已通过 probe 也拒绝，不修尾、不补偿、无请求，旧线程仍可在原服务按原规则恢复

#### Scenario: Recover only the authorized branch

- **WHEN** A 授权分支到 B 后在 B 产生新历史，再以 A 配置直接恢复 B 分支，或用 B 配置恢复 A 根
- **THEN** 两次均拒绝。B 配置可以独立恢复 B 分支及其同服务子分支，无须查找父日志或再次授权原切点，后续发往 A 仍需一次新的跨服务分支授权

### Requirement: Headless resume continues native history without replaying prior output

显式 `--resume <thread-id>` 或 `--continue` 与 headless 模式组合时，应用 SHALL 在自动选择完成后复用相同的连续 exclusive lease、ReplayPlanner、配置兼容检查、Provider-owned codec 和 interrupted-tail 补偿路径恢复所选根线程或分支的 SessionID 与 ThreadID。外部 JSONL v1 SHALL 使用原有字段，分支创建仍限于交互聊天。当前 prompt SHALL 使用恢复后的 Provider-native history 编译请求，并把新 records 追加到原 thread 的下一 seq；headless MUST NOT 从 Catalog、`SemanticHistoryView`、JSONL payload 或 RuntimeEvent 反向构造续写请求。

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
- **THEN** 首次新请求使用已验证的继承原生前缀与分支后续事实，仅追加分支的新记录。JSON 使用原有 resumed `thread.started` 和新操作事件，文本模式仅输出本次最终答复
- **THEN** 输出不重放继承或分支的既有 transcript，外部 v1 不扩展血缘字段或创建操作

#### Scenario: Reject an explicit switch in every non-interactive mode
- **WHEN** 同协议同模型的目标服务改变，用户用 `--print`、单次 `--json` 或 stream-json 显式恢复原线程并选择新 Profile
- **THEN** 均按原错误通道报告不兼容，无新回合、分支、交互授权问题或对任一服务的网络调用。输入中的 `/model` 文本不能授权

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

### Requirement: In-chat resume validates the selected thread under its exclusive lease

聊天内选择器 SHALL 以用户选中的完整 canonical thread ID 定位目标。直接输入完整 canonical UUIDv7 SHALL 跳过 Catalog 查询、列表和预览，使用同一个显式恢复入口。指向当前源 thread 的请求 MUST 在尝试取得目标 lease 前识别并返回，保留现有聊天实例。Catalog 候选与预览只提供选择依据，缺失或陈旧的索引行不改变 journal 的恢复资格。

系统 MUST 在读取目标 journal 前取得其跨进程 exclusive lease。在同一描述符与连续 lease 下，先校验 Session/thread 身份、根线程或分支归属、分支继承前缀与最新分支边界、目标 `creation_cwd` 与规范化启动 cwd 的精确匹配、当前激活目标的 Provider family/wire/model 和有效服务标识的精确匹配以及现有回放、原生历史和 checkpoint 契约。只有通过上述校验后才允许执行现有尾部修复与中断补偿，并将 lease 转交给目标 writer。目录检查采用既有启动路径规范化语义，保持实际工具工作区和进程目录。启动选择器、`--resume`、`--continue` 和 headless 继续使用各自的工作目录与恢复规则。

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
