# context/project-instructions Specification

## Purpose

定义 EasyCode 如何从启动工作目录所属项目中安全、确定地发现层级项目指令，并生成可供上下文规划与双 Provider 请求使用、但不污染会话历史的不可变快照。

## Requirements

### Requirement: Project instructions follow a bounded hierarchy and fixed precedence

系统 SHALL 从进程启动时规范化的绝对工作目录向父目录查找最近的 `.git` 项目边界；常规目录形式和 worktree 使用的常规文件形式均 SHALL 被识别为边界。找到边界时，候选目录 MUST 是该项目根到启动工作目录的连续目录链；未找到边界时，候选目录 MUST 只包含启动工作目录，不得继续扫描其父目录。

每个候选目录 SHALL 优先选择 `AGENTS.md`；仅当该名称不存在时才回退到同目录的 `CLAUDE.md`。选中的文件 MUST 按项目根到启动工作目录的顺序进入快照，同层不得同时加载两个名称。除固定名称外，系统不得发现用户级记忆、`.claude/rules`、include 指令或其他文件。

#### Scenario: Discover instructions from root to startup directory

- **WHEN** 项目根和启动工作目录各自存在 `AGENTS.md`，中间目录不存在候选文件
- **THEN** 快照按项目根文件、启动工作目录文件的顺序包含两份指令
- **THEN** 每份来源使用项目根相对路径而不是绝对路径

#### Scenario: Prefer AGENTS in the same directory

- **WHEN** 同一候选目录同时存在 `AGENTS.md` 和 `CLAUDE.md`
- **THEN** 系统只选择 `AGENTS.md`，且 `CLAUDE.md` 不影响快照内容、revision 或 fingerprint

#### Scenario: Fall back to CLAUDE when AGENTS is absent

- **WHEN** 候选目录不存在 `AGENTS.md` 但存在 `CLAUDE.md`
- **THEN** 系统选择该 `CLAUDE.md` 并保留其项目根相对来源

#### Scenario: Limit discovery outside a project

- **WHEN** 启动工作目录及其祖先都不存在可接受的 `.git` 边界
- **THEN** 系统只检查启动工作目录中的固定候选名称
- **THEN** 系统不读取任何父目录中的项目指令

#### Scenario: Reject an unsafe project boundary

- **WHEN** 向上发现遇到名为 `.git` 的 symlink 或特殊文件
- **THEN** 发现以 `project_instructions_unsafe` 失败，而不是越过该层继续扫描父目录
- **THEN** 系统不读取伪边界目标或边界之外的项目指令

### Requirement: Project instruction snapshots are deterministic and bounded

项目指令快照 SHALL 使用固定 schema revision，对预算内保留的每份文档保存规范化的项目根相对来源与规范化 UTF-8 内容，并在快照上保存一个整体截断状态。有候选文档但预算不足以放入公共头或下一份文档的完整边界时，快照 MUST 标记截断且不纳入该文档及其后续文档。完整边界已放入的文件即使原文为空或截断后没有留下完整字符也 MUST 计入文档。无候选或恰好容纳全部内容时保持未截断。来源路径 MUST 使用 `/` 分隔，不得包含项目根绝对路径、启动 cwd 字符串、文件时间戳、inode、随机 ID 或遍历时序。

系统 SHALL 对最终可注入的规范化文本应用显式正整数总字节上限。应用默认值 MUST 为 32 KiB，任何可构造的上限 MUST 不超过 4 MiB。领域快照构造器和 Loader 构造器 MUST 同时拒绝零值、负值及超过 4 MiB 的配置；拒绝 MUST 在文件读取、预分配或其他外部副作用前完成。系统 MUST 按根到启动工作目录的既定顺序消费该预算；内容超过剩余预算时，只能在有效 UTF-8 边界确定性截断当前文件、标记快照已截断并停止加入后续文件。相同文件 bytes、相同相对来源、相同上限和相同 schema revision MUST 产生相同 canonical snapshot bytes 与内容派生 revision。

快照 canonical JSON MUST 通过仓库统一的稳定 codec 生成，保持既有 bytes 与 revision 不变；领域包不得直接配置第三方 JSON codec。指令读取 MUST 使用与硬上限无关的固定小缓冲，且任何保留区预分配 MUST 受已校验的 4 MiB 硬上限约束。

当启动路径的祖先含符号链接时，来源 SHALL 相对实际发现的项目根，路径分量须与已打开的目录身份一致，不能拼入项目外的别名或目录名。无法验证归属时 MUST 安全失败。保持原边界、同层优先级和文件打开检查。

#### Scenario: Derive labels from the opened project hierarchy

- **WHEN** 通过项目外的目录别名进入实际项目内的多层子目录，分别从真实路径和别名路径加载同一组文件
- **THEN** 相对来源、文档顺序、规范字节和 revision 均相同。若候选标签与已打开目录不符则加载失败，不产出错误来源

#### Scenario: Build the same snapshot twice

- **WHEN** 文件内容、相对来源、总字节上限和 schema revision 完全相同，但 mtime、inode 或扫描时序不同
- **THEN** 两次快照的文档顺序、canonical bytes、revision 和截断状态完全一致

#### Scenario: Truncate at a UTF-8 boundary

- **WHEN** 一个选中文件使规范化注入文本超过剩余字节预算，且截断位置落在多字节字符内部
- **THEN** 系统回退到此前最后一个有效 UTF-8 边界并标记快照已截断
- **THEN** 快照不加入当前文件的剩余内容或任何更深目录的文件

#### Scenario: Preserve existing behavior when no instructions exist

- **WHEN** 全部候选目录都不存在 `AGENTS.md` 和 `CLAUDE.md`
- **THEN** 系统产生无文档的有效快照
- **THEN** 该快照不要求 Provider 增加上下文 item，也不改变既有请求 canonical bytes

#### Scenario: Accept the hard byte-limit boundary

- **WHEN** 调用方以恰好 4 MiB 的上限构造 Loader 或领域快照
- **THEN** 构造成功且后续渲染、截断与 revision 仍遵守相同的确定性契约

#### Scenario: Reject an excessive byte limit before allocation

- **WHEN** 调用方以超过 4 MiB、平台 `MaxInt`、零值或负值构造 Loader 或领域快照
- **THEN** 构造立即返回稳定英文错误，且不读取文件、不调用 Provider、不尝试与该参数规模相当的预分配

#### Scenario: Preserve canonical snapshot identity through the shared codec

- **WHEN** 相同文档、截断状态与字节上限通过统一 codec 构造快照
- **THEN** 对同一固定输入，变更前后的快照 canonical bytes 和内容派生 revision 逐字节一致，已有 Provider 请求 golden 保持不变
- **THEN** 生产领域代码不直接导入或配置 Sonic

### Requirement: Project instruction reads are descriptor-bound and fail closed

系统 MUST 仅通过固定候选名称读取指令，并把文件类型、symlink 状态、权限和读取对象校验绑定到实际读取的文件描述符。指令候选 MUST 是常规文件；候选 symlink、目录、设备、FIFO、socket、打开后类型不一致或路径逃逸 MUST 以稳定英文 `project_instructions_unsafe` 失败，不得跟随到项目内外目标或回退同层另一名称。

选中文件存在但无法读取 MUST 以 `project_instructions_read_failed` 失败；内容不是合法 UTF-8 MUST 以 `project_instructions_invalid_utf8` 失败。不存在的候选可按优先级继续发现。平台无法提供所需的 descriptor-bound 安全语义时 MUST 明确失败，不得退化为 `Lstat` 后普通 `Open`。

#### Scenario: Reject a symlink candidate

- **WHEN** 优先候选 `AGENTS.md` 是指向项目内或项目外目标的 symlink
- **THEN** 发现以 `project_instructions_unsafe` 失败且不读取目标内容
- **THEN** 系统不回退读取同目录的 `CLAUDE.md`，也不调用 Provider

#### Scenario: Replace a candidate during open

- **WHEN** 测试在候选路径检查与读取之间确定性地把常规文件替换为 symlink 或特殊文件
- **THEN** 系统失败，或继续读取此前已经安全打开并校验的同一常规文件描述符
- **THEN** 替换后的目标内容不进入快照

#### Scenario: Reject invalid UTF-8

- **WHEN** 一个已选择的常规文件包含非法 UTF-8 bytes
- **THEN** 发现以 `project_instructions_invalid_utf8` 失败且不返回部分可用快照

### Requirement: One startup snapshot serves the process lifetime

应用 SHALL 在首次正式装配聊天时，从当前进程启动工作目录发现项目指令，在创建或恢复聊天 Session、进入聊天界面或发起聊天 Provider 请求前形成一份不可变快照。启动选择器的浏览、预览和跨目录确认阶段 MUST NOT 提前读取项目指令。同一进程从首次成功加载起复用快照，包括零份入选的结果。后续装配失败不解除冻结，加载本身失败 MUST 沿用现有错误且不得缓存为空快照。相同进程中的全部 turn MUST 使用该快照，文件在进程运行期间发生变化 MUST NOT 热更新活动会话。新进程启动，包括显式 resume 或 continue，SHALL 从该新进程的启动工作目录重新发现快照。

加载、注入与查看链路 MUST NOT 将项目指令内容和来源直接写入 Session JSONL、RuntimeEvent、诊断日志或 telemetry。模型自行生成的回复或推理可能复述指令，系统仍按原生历史契约处理，不从中恢复规则。安全错误只可包含稳定错误码与不泄露内容的相对来源摘要，不得包含指令正文、绝对路径、Provider secret 或其他文件内容。

#### Scenario: Change an instruction file during a running Session

- **WHEN** 应用已建立快照后，选中的项目指令文件被修改
- **THEN** 当前进程后续 turn 继续使用启动时快照
- **THEN** 系统不叠加新旧版本，也不把变化写入 Session records

#### Scenario: Reload instructions in a resumed process

- **WHEN** 新进程从相同启动工作目录恢复既有 thread
- **THEN** 应用在恢复可用状态和下一次 Provider 请求前重新发现项目指令
- **THEN** 恢复只使用新进程的单一快照，不从 Session 或 Provider 历史恢复旧快照

#### Scenario: Defer discovery until chat assembly
- **WHEN** 用户进入启动选择器，预览另一创建目录的会话并取消跨目录确认
- **THEN** 浏览和取消不读取项目指令。之后正式恢复时使用本进程的启动目录，不切换到历史创建目录

#### Scenario: Freeze a successful empty discovery
- **WHEN** 首次正式装配时没有指令文件，之后用户创建 `AGENTS.md` 并在同一进程新建或切换会话
- **THEN** 原会话和新挂载仍报告零份且未截断，普通请求仍无项目指令。新进程从相同目录正式恢复才使用新增文件

#### Scenario: Separate discovery failure from later activation failure
- **WHEN** 首次读取指令失败，修复文件后重试成功加载，但后续目标恢复失败，用户又改动文件并重试
- **THEN** 首次失败不产生可查看的空快照。首次成功加载的内容和来源在最后一次重试中仍有效，恢复失败不引起第二次成功发现

### Requirement: The chat host exposes only retained project instruction sources

聊天宿主 SHALL 能从当前普通请求所用的同一份冻结项目指令快照，只读返回预算处理后实际保留的项目根相对来源序列和快照整体截断标志。每份保留文档对应恰好一项，保持根到启动目录的顺序及原有路径字符。即使正文为空，只要文档边界已经入选就 MUST 保留该项。结果 MUST NOT 携带正文、绝对路径、候选清单、未入选来源、逐文件截断推断或串行化快照。调用方改动返回的序列不得影响快照、其他调用方或后续请求。

读取 SHALL 只访问已冻结的内存，成本独立于历史长度，不触发发现、文件校验、上下文规划、模型请求、工具、Hook 或持久化。此投影 MUST NOT 进入 RuntimeEvent、控制回执、Session、Catalog、诊断日志、遥测、外部 headless 输出或新增模型输入。保持原有临时项目指令注入、原生历史、请求 canonical bytes、计量与缓存 fingerprint 的语义。

#### Scenario: Read ordered retained sources and isolate callers
- **WHEN** 根目录的 `AGENTS.md` 为空且同层 `CLAUDE.md` 非空，中间层只有 `pkg/CLAUDE.md`，启动目录为 `pkg/api` 且有 `AGENTS.md`，三份均能放入预算
- **THEN** 结果按顺序恰为 `AGENTS.md`、`pkg/CLAUDE.md`、`pkg/api/AGENTS.md`，未截断。替换返回序列中的首项后再次查询仍得相同结果

#### Scenario: Distinguish a retained prefix from an omitted document
- **WHEN** 一份快照只能保留第二份文档的正文前缀，另一份恰好完整保留第一份但放不下第二份边界
- **THEN** 前者给出前两项，后者只给出第一项。两者均报告整体截断，均不指认被截断的文件，也不返回剩余候选

#### Scenario: Keep a boundary even when no character fits
- **WHEN** 两份文档的最后一份只含一个三字节汉字，一次恰好容纳全部渲染文本，另一次少一字节但仍能保留该文档完整边界
- **THEN** 两次都按序返回两项。前者未截断，后者正文回退到空且仅报告整体截断，不从正文是否为空反推来源或状态

#### Scenario: Keep the process snapshot across chat operations
- **WHEN** 首次加载后磁盘上的 `AGENTS.md` 被替换为同层 `CLAUDE.md`，随后在同进程中压缩、创建新会话、恢复或建立分支
- **THEN** 同进程各次查看仍只列原 `AGENTS.md`，后续普通请求只注入原来源和原正文。新进程从同一目录正式恢复时只列并注入新 `CLAUDE.md` 及其正文，无需重写原有记录

#### Scenario: Observe without changing continuation
- **WHEN** 对每家 Provider 固定 ThreadID、配置与缓存策略、工具和技能目录、项目指令快照、有效原生历史、实际注入的 SessionStart 等上下文及下一输入，分别对照有无查看、未中断与恢复后的普通续写
- **THEN** 查看本身不发起任何网络请求，也不增加持久化记录，不产生携带指令路径或正文的事件。原生 item 顺序、完整逻辑请求 canonical bytes、完整请求与分段 fingerprint 一致。项目指令按原契约临时注入，不要求连接增量帧与恢复后的完整帧相同
