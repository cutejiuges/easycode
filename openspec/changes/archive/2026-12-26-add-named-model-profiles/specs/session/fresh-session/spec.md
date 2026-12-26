## MODIFIED Requirements

### Requirement: A fresh conversation starts at an independent root

交互聊天 SHALL 支持 `/clear [标题]` 和完全等价的 `/new [标题]`。源可以是根线程、分支或没有任何回合的会话。空闲许可成立后，新建独立的 SessionID、根 ThreadID 和激活身份。新根使用当前终端规范化的启动目录、已验证的工作区和存储根、启动时冻结的项目指令及 Skill 和 Plugin 来源。`/clear` 与 `/new` 沿用当前已激活的配置，`/model` 确认新建时使用选中的目标配置。新根 SHALL 采用该配置冻结的 Provider family、wire、model、有效服务、推理与缓存设置。Hook 声明使用宿主最近一次成功发布的完整快照。源创建目录不同也不改变当前工作目录。不得重新按路径信任替代目录。

根日志 SHALL 只包含首批 `session_meta` 和根 `thread_meta`，按 `session/jsonl-store` 绑定目标 `service_id`，不记录配置名、选择来源、服务地址或密钥。有标题时紧接一个单条 `session_title_updated` 批次。省略标题时为未命名。不得复制源前缀、创建父子关系、写入额外标记或把命令作为一次对话。创建不修改工作区，不删除、截断或重写源记录，不改变源文件或原文访问范围。已准入后台工作的必要结算仍由源完成。源完成结算后，新建、取消和退役本身不得再改变源提交序号、内容或最近排序时间。

目标 SHALL 在第一轮对话前完成保存，发布后取消进入不撤销创建。候选装配完成与接受交接时均核对请求、源激活与许可、目标身份和服务、实际装配所用的冻结选择。仅线程或服务匹配不足以接管。发现错配不得激活候选或提交输入，仍按实际发布结果反馈。两条线程按现有 Catalog 的租约、筛选及最近排序规则参与发现。不得提前插入未验证的索引行，已保存的空白根在释放租约并完成协调后也可成为 `--continue` 的候选。

#### Scenario: Start from a named branch
- **WHEN** 用户从带有历史、压缩窗口和标题的空闲分支提交 `/clear`
- **THEN** 打开未命名的新根，序号从 1 开始，无父线程、历史回合或压缩记录。原分支以原 ID 和标题可恢复，已写入的工作文件保持现状

#### Scenario: Start twice before the first turn
- **WHEN** 空白聊天提交 `/new 第一项` 后再独立提交 `/clear 第二项`
- **THEN** 每次只产生一条独立根线程，各自的标题只出现在对应元数据中。释放租约并重建索引后可按原排序和身份恢复，整个过程没有模型请求

#### Scenario: Discover a saved root after cancelling the switch
- **WHEN** 用户取消已完成保存的带标题新根交接，源仍可用，随后目标租约释放并重新协调索引
- **THEN** 可按完整目标 ID 找到具有准确标题的空根。若它是最近的兼容条目，`--continue` 按现有规则选中它。原线程仍可按源 ID 恢复

#### Scenario: Start another task after selecting a different profile
- **WHEN** 以配置 A 启动，在 `/model` 中确认使用配置 B 新建并进入空白会话，随即提交 `/new 复核`
- **THEN** 两个新根分别使用独立身份及 B 的有效服务，只有后一个根的标题为“复核”

### Requirement: Both providers start with only the new session's state

新根 SHALL 使用全新的原生对话、运行实例、输入回顾、空任务、默认工作模式和目标配置的初始推理设置。旧回合、标题、附件、摘要、提交历史、待审方案、审批授权、读取证据、原文访问权、Hook 决定与待投内容、临时 effort、用量和进程内缓存诊断均不得带入。创建本身不发起模型请求、工具调用或目标 Hook。接管后的首个合格真实输入遵循 `SessionStart(startup)`，另行恢复该根即使从未有过回合也按原恢复规则使用 `resume`。

在同一目标身份、相同历史、输入、冻结来源、实际推理设置、传输形态及已交付 Hook 上下文下，双 Provider 即时对话与从相同提交点独立恢复的请求 canonical bytes、原生项顺序和缓存指纹 MUST 分别等价。Anthropic 使用原缓存断点与 TTL 策略。OpenAI 开启线程缓存键时从目标身份派生，关闭时省略，首次 WebSocket 请求使用完整窗口，不得引用源响应。命令、标题、配置名、选择来源和 `service_id` 均不进入模型请求或稳定前缀。即时与恢复路径的缓存诊断可分别标识新建和恢复，等价性不要求两次服务端命中或计量值相同。

#### Scenario: Start clean and return to the source
- **WHEN** 源已有任务、原生推理、工具结果、临时批准和用量，用户新建后提交第一条消息，随后恢复源线程
- **THEN** 新根首轮只使用新输入及其合法上下文，无旧任务、授权或历史用量。恢复源时原有任务、用量及原生续写历史仍可用，临时权限仍按恢复规则重建

#### Scenario: Isolate execution rights and the visible mode
- **WHEN** 源曾读取工作文件并获授权，当前处于 Plan，已有可审方案和已完成未交付的 Hook 反馈，用户在空闲时新建
- **THEN** 目标按 Default 接收输入，没有待审方案或自动实施消息。旧读取证据不能满足目标覆盖已有文件的要求，旧批准、Hook 信任和原文引用均不可用。在目标首轮前查看 `/status`、`/tasks`、`/usage`、`/cache` 和转录，均无源实例的任务、请求样本或用量记录

#### Scenario: Compare the first request across a restart
- **WHEN** 同一已保存新根分别直接提交和重启恢复后提交相同首条输入，满足上述等价条件
- **THEN** 两家各自的请求与缓存证据等价。OpenAI 新连接发送完整窗口，源 Provider 关闭不影响目标请求

#### Scenario: Isolate the first request to another service
- **WHEN** 源已有对话和临时 effort，用户通过 `/model` 在另一服务新建同名模型的空白根并首次提交
- **THEN** 只有目标服务接收这次请求，使用目标配置的初始设置。请求没有源历史或推理数据，目标与按同一配置独立恢复的首请求满足上述等价条件
