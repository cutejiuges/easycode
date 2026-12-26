## MODIFIED Requirements

### Requirement: Interactive resume is an explicit startup command

系统 SHALL 提供 `easycode resume [--all] [--config PATH] [--profile NAME]`。`--profile` 参数遵守 `cli/command-discovery`，至多出现一次，缺值、空值、语法非法、使用保留名或重复按用法错误处理。默认范围为当前规范化启动目录；`--all` 仅移除目录筛选。命令 SHALL 要求 stdin/stdout 均为终端，并在打开存储前校验参数与终端条件；不得回退读取其他终端。帮助 SHALL 返回 0 且不打开配置或存储；未知参数、多余位置参数、缺失选项值及非终端输入输出 SHALL 返回 2 和安全英文诊断。

命令 SHALL 在启动界面前加载并验证当前聊天配置，未知配置名等配置错误返回 1。启动目录和已加载的配置集合在本次启动中保持固定，按 `config/json-file` 选定的目标用于启动恢复，进入聊天后以当前已激活配置为准。只有首参数 `resume` SHALL 进入该命令。已有 `--resume <thread-id>`、`--continue`、headless 和独立 `sessions list` 使用现有 CLI 参数及输出约束。可选线程范围 SHALL 按 session/resume 和 session/catalog 包含可恢复的根线程及分支。选择前 MUST NOT 创建 Session journal、读取项目指令、执行工具或发起模型请求。

#### Scenario: Open the picker with valid configuration
- **WHEN** 用户在交互终端使用有效配置执行 `easycode resume`
- **THEN** 界面加载当前目录候选，尚未创建新 thread 或发起 Provider 请求

#### Scenario: Reject usage before resource acquisition
- **WHEN** 用户请求帮助或传入未知选项、位置参数，或 stdin/stdout 任一不是终端
- **THEN** 帮助返回 0，非法调用返回 2，配置和存储均未打开

#### Scenario: Preserve a headless prompt
- **WHEN** 用户执行 `easycode --print "resume"`
- **THEN** 文本作为原有 headless prompt，不进入选择器

#### Scenario: Resolve a named choice before browsing
- **WHEN** 用户在终端以 `easycode resume --profile work` 启动，文件默认项为另一配置
- **THEN** 选择器按 work 检查兼容性，不自动改选。重复参数返回 2，合法但不存在的名称返回 1，两者都未打开会话存储

### Requirement: Display is bounded terminal-safe and identity-preserving

列表 SHALL 优先使用显式标题辨识已命名的条目，并显示更新时间、Provider/model。分支条目 SHALL 标明分支类型。无标题的条目 SHALL 沿用现有元数据展示。界面 SHALL 在选择详情中提供完整 thread ID、wire、创建目录和实际恢复目录。时间 SHALL 使用当前机器本地时区的固定日期时间并显示时区。列表与详情 SHALL 按已选配置比较 family、wire、model 和有效 `service_id`。不匹配时说明差异字段，服务差异只标明不匹配，不展示服务标识、地址或凭据。启动及聊天内均不得按不匹配条目恢复，不自动更换配置或隐藏历史。

model/wire 的转义展示 SHALL 限制为 256 个 code point，目录为 512 个；元数据的换行、Tab、ESC、C0/C1、DEL、Unicode 行/段分隔符及双向控制符 MUST 可见转义。显式标题 SHALL 遵守 session/titles 的 256 UTF-8 bytes 上限，以通过校验的纯文本展示并保留合法字素，列表按列宽截断，详情可滚动查看完整标题。分支预览 SHALL 展示已从所选 journal 校验出的完整父线程 ID，可经换行或滚动读完。预览 SHALL 使用从所选 journal 校验出的标题，与其他预览内容一同滚动，标题独立于正文展示预算。预览正文 SHALL 保留可见换行和制表布局，其他终端控制符必须转义，并遵循预览展示预算。窄屏、resize 和无色模式 MUST 保持选择与查询不变、无负尺寸，并能辨认当前选择；完整身份可换行/滚动，不得使用缩写身份发起操作。render MUST 无 I/O。

#### Scenario: Render hostile metadata and narrow screens
- **WHEN** model/cwd 含终端控制字符、中文、emoji 或超长文本，且终端被缩窄
- **THEN** 输出无可执行控制序列，展示有界，所选身份不变且详情可查看完整 ID

#### Scenario: Show compatibility without claiming availability
- **WHEN** 候选的 family、wire 或 model 与当前配置不匹配
- **THEN** 界面显示不匹配字段，仍允许符合 session/preview 契约的只读预览，不自动转换历史

#### Scenario: Preview the title from the selected journal
- **WHEN** 同一 thread 的缓存列表标题与已验证 journal 标题不同，或者预览正文达到展示上限
- **THEN** 预览显示其 journal 标题（无显式标题时无标题字段），标题独立于正文限额；列表查询和当前选择仍按原有规则保留

#### Scenario: Keep a long Unicode title and its identity accessible

- **WHEN** 已命名条目标题含 ZWJ emoji 且超出当前列宽，用户缩小终端并打开详情
- **THEN** 列表裁剪不拆开字素，详情显示完整合法标题与 thread ID，所选会话仍按该 ID 关联

#### Scenario: Verify the parent identity for a branch preview
- **WHEN** 用户在窄屏中打开同名根线程和分支的预览或切换选择
- **THEN** 列表可辨认分支，分支预览显示经本次目标 journal 校验的完整父线程 ID。预览、选择与恢复按各自完整 thread ID 关联

#### Scenario: Distinguish different services in a mixed list
- **WHEN** 列表中有两个同协议、同模型的线程，仅一个使用选定服务
- **THEN** 仍可查看两条记录及只读预览。另一条标明服务不匹配，跨目录确认也不能授权其恢复

### Requirement: In-chat resume isolates directory and provider selection

聊天内只允许接管 creation cwd 与启动工作目录一致、Provider family、wire、model 与有效 `service_id` 均和当前已激活配置匹配的根线程或分支。名称不参与身份比较，不能根据名称、模型或所选线程自动切换配置。全目录范围中的其他目录线程 SHALL 可浏览和只读预览。只有在选择器列表中按普通 Enter 才能发起所选线程的恢复。预览不接收恢复操作，Esc 关闭预览并返回原列表与选项。启动选择器的跨目录明确确认对根线程和分支同样适用。

列表拒绝跨目录选择时 SHALL 保留原查询与选中身份，并显示安全转义的创建目录和独立恢复命令，提示从其创建目录以兼容配置启动。按下述统一指引给出含完整 ID 的恢复用法，提示按原文件选择兼容配置，不猜测历史配置名或文件。提示中的命令与完整 UUID SHALL 可通过换行或滚动读取，窄屏也不得丢失完整 ID。上述四项兼容条件中任一不匹配 SHALL 显示差异并阻止接管，目录与配置同时不匹配时 SHALL 允许查看两方面信息。直接指定 ID 遇到目录不匹配时可使用带完整恢复命令的通用目录提示，遇到配置不匹配可使用安全的配置不兼容诊断。提示不得展示配置文件路径、自动切换目录、生成可执行的目录切换命令或操作剪贴板。实际恢复仍按 `session/resume` 从日志重新核验目录与全部兼容条件，不能用列表结果或跨服务分支授权替代。

#### Scenario: Browse another workspace without entering it
- **WHEN** 用户在窄屏通过 Ctrl+A 找到其他目录的线程，在预览中按 Enter，按 Esc 返回列表后再按 Enter
- **THEN** 预览不启动恢复。列表拒绝接管并保留查询和选择，用户能从可滚动或换行的详情读取创建目录、完整 UUID 和独立恢复命令，当前聊天和工作目录保持原状

#### Scenario: Keep incompatible sessions discoverable
- **WHEN** 列表中某线程同时来自其他工作目录且 Provider family、wire 或 model 不匹配
- **THEN** 仍可查看其已支持的只读预览，选择器提供目录提示和配置差异并拒绝接管

#### Scenario: Resume either side of a branch in the same directory
- **WHEN** 原线程和分支都使用当前工作目录及兼容配置，用户从任一侧在选择器选取另一侧，或提供对方完整 ID
- **THEN** 恢复只尝试用户选定的线程，当前线程仍从列表排除。分支使用与根线程相同的兼容和目录校验

#### Scenario: Resume with the newly activated service
- **WHEN** 用户从服务 A 切到同目录、同协议和同模型的服务 B，尝试从列表或用 `/resume <thread-id>` 恢复 A 的线程
- **THEN** 两个入口都拒绝，B 仍是当前服务。B 的兼容线程可以恢复，即使配置名称不同。若用户在接管前取消切到 B，仍按 A 核验

### Requirement: Branch creation uses the active chat handoff and reports durable outcomes

`/branch [标题]` 和 `/fork [标题]` SHALL 在当前交互聊天请求创建本地分支。只有当前启动工作目录与源 journal 的 creation cwd 相同，且源真正空闲、无未确认输入、取回中输入或待处理返还文本时才能开始。界面忙时 SHALL 保留草稿并提示显式重试。创建无需另开选择器或二次确认。普通分支和 `/rewind` SHALL 使用当前已激活配置及当前线程的有效服务校验和创建，不能以启动时的旧选择覆盖。`/model` 的跨服务分支仅按 `tui/model-selection` 与 `session/branch` 的独立授权创建，沿用下述交接和发布反馈，跨配置指引遵循本规格的统一规则。目标准备期间独占终端，显示创建或清理进度，重复 Enter、普通字符与粘贴均由当前焦点消费。

界面接管前 Esc 或 Ctrl+C SHALL 请求取消，等待匹配的创建结果与清理确认。若源仍健康，界面恢复源草稿和光标。反馈 SHALL 区分分支未发布、分支已持久化但未切换、发布耐久性不确定。同配置已持久化分支必须提供带完整 thread ID 的 `/resume <thread-id>` 恢复提示。耐久性不确定时必须说明状态，以完整目标 ID 帮助定位，不能承诺目标存在或可恢复。取消后到达的候选不得切换界面。

只有同一次尝试的已验证目标身份及有界初始 transcript 足以接管时才确认切换。接管获准后，等待源资源关闭，Esc 不撤销接管，Ctrl+C 按宿主退出清理。完成后 SHALL 显示新线程身份、已确认标题和返回源线程的完整指引（同配置使用 `/resume <thread-id>`），再启用目标输入。窄屏下完整命令必须可经换行或滚动读完。源草稿不得带入目标，源异步结果不得覆盖目标界面。终端没有机会交付本次已发布或不确定结果时，由宿主完成清理并通过安全 CLI 诊断报告完整目标 ID。

#### Scenario: Cancel creation and retain the actual publication outcome
- **WHEN** 用户在目标接管前按 Esc 或 Ctrl+C，发布可能尚未发生、已完成或无法确认
- **THEN** 只有清理完成且源健康才返回源草稿，分别显示取消、已保存分支及完整恢复 ID，或明确的耐久性不确定诊断。重复输入和迟到候选不产生额外分支或切换

#### Scenario: Show the source recovery command in the activated branch
- **WHEN** 分支目标通过校验并被接管，用户在源关闭期间调整为窄屏并按 Esc
- **THEN** 完成源关闭后显示新分支，保留可读的完整源恢复命令及目标历史。Esc 不回滚已接受交接，等待期间按键不会成为目标输入

#### Scenario: Branch from the active target
- **WHEN** 用户已切换到配置 B 并完成一个合格回合，随后使用 `/rewind` 或 `/branch`
- **THEN** 浏览与创建都按 B 核对原生历史并绑定 B 的服务，不再使用最初启动的配置，也不沿用此前对其他服务的授权

### Requirement: Fresh session handoff reports a usable way back

提交 `/clear [标题]` 或 `/new [标题]` SHALL 直接请求一次创建和切换，不另开选择器或二次确认。通过 `/model` 确认创建空白根后 SHALL 遵循相同的交接规则。准备、取消和旧实例关闭阶段独占按键并展示真实进度。重复 Enter、文字及粘贴不得创建第二个目标或进入目标输入。接管接受前 Esc 或 Ctrl+C 请求取消，等待实际发布结论、清理和许可释放。源健康且可返回时恢复原编辑状态。接管前继续处理本次源实例的有效回执。若有返还输入或未决控制使其不能切换，则停止接管。恢复草稿时保留其光标、召回位置、首词意图和期间到达的有效结果，返还输入仍在原列表供用户处理。已接受后 Esc 不撤回，Ctrl+C 交由宿主退出清理。过期候选及旧界面的异步结果不得改变当前会话。即使随后重新进入相同 ThreadID，激活前的旧回执也不得生效。

成功接管 MUST 在源最终关闭后显示空白聊天、新线程身份、可选标题和返回原线程的完整命令。同目录同配置用 `/resume <源 ThreadID>`。若源通过跨目录入口启动，在本地详情安全显示受限的原创建目录，说明须在该目录使用兼容配置并给出独立恢复指引（文件来源与命名项按下述统一规则处理），不得绕开聊天内目录限制或将目录插入命令。新界面不得显示为恢复或分支，不自动发送输入，不操作终端模拟器的外部滚动缓冲。

未进入目标时 SHALL 分别报告未创建、已保存且有恢复指引（同配置为 `/resume <目标 ThreadID>`）、保存结果不确定且只能提供目标完整 ID。当前会话的直接返回入口 SHALL 保留到下一次成功切换，与最近一次未进入目标且有定位依据的创建结果分别展示。普通输入、查看状态和未创建的失败尝试不覆盖已有的返回信息。窄屏或无色时仍可通过换行或 Ctrl+G 的可滚动详情读完提示，Esc 返回，极小尺寸恢复后仍能获取完整命令。

已保存或不确定的结果 SHALL 与本次请求和创建种类匹配。候选就绪、接管接受及旧请求的回执均不能证明本次结果已经展示。正常交付时无需重复报告。终端未能交付或输出失败时，宿主在清理后用安全 CLI 诊断补报创建种类、同一分类及完整目标 ID，保持原退出类别和错误优先级，不带标题、目录或输入正文。不得因无法确认展示而重试创建。

#### Scenario: Read the return path after a fresh start
- **WHEN** 用户在分支上发起新建，旧实例关闭期间缩窄终端、按 Esc 并粘贴文字
- **THEN** 目标只在旧实例关闭后启用，输入框和聊天记录为空。用户仍可读到完整源分支恢复命令

#### Scenario: Start from a thread created in a different directory
- **WHEN** 用户从启动时跨目录恢复的会话新建
- **THEN** 目标属于当前启动工作区，旧会话提示使用完整独立恢复命令，进程目录不变

#### Scenario: Retain two distinct recovery destinations
- **WHEN** 从 A 成功进入 B，又在 B 创建 C 后取消进入，接着发生一次未发布失败，终端使用窄屏且关闭颜色
- **THEN** B 仍是当前会话。用户能通过详情区分返回 A 和打开已保存的 C，读完两条命令并返回原稿。右侧裁剪或重排不得混淆两个 ID

#### Scenario: Reject stale output after returning to the same thread
- **WHEN** 从 A 新建 B，再恢复 A 后收到旧 A 的异步转录、任务、状态、文件结果或上一尝试的接管消息
- **THEN** 新激活的 A 只显示当前有效事实，草稿与焦点不受影响，不重新执行旧请求或暴露 B 的状态

#### Scenario: Keep the publication result despite losing focus
- **WHEN** 用户在新根已发布但尚未接管时取消，或输出在结果交付前失败
- **THEN** 前者保留目标，清理后可在健康源看到恢复命令，后者由 CLI 在清理后报告完整目标 ID。结果不确定时不得承诺可恢复

#### Scenario: Exit after accepting but before displaying the target
- **WHEN** 先前创建的提示已展示，本次新根已获接管但在安装目标界面前收到退出信号或发生源关闭失败
- **THEN** 等待资源清理后报告本次新根已保存和完整目标 ID，不用上次提示抵消本次结果，不泄漏标题、目录或原始错误正文

#### Scenario: Cancel a profile change after saving the root
- **WHEN** 配置 A 的聊天已在配置 B 保存新根，用户在接管前取消
- **THEN** 清理后仍在 A，原草稿可编辑，提示中有 B 的独立恢复命令。新根保存成功本身不切换配置

## ADDED Requirements

### Requirement: Recovery instructions identify the configuration of each destination

通过 `/model` 跨配置创建空白根或授权分支时，成功后的返回指引 SHALL 使用源配置，已持久化但未接管的恢复指引 SHALL 使用目标配置。即使工作目录、服务和模型相同，跨配置也须独立启动。使用该侧的有效配置名、文件来源和完整 ThreadID，提醒在对应创建目录使用原配置文件。不得将路径插入命令或显示配置文件路径。配置名无法确定时只可标明待填的 `<profile>`，不得按模型、地址或当前默认值猜测。保存不确定时仅以完整 ID 定位并明确不确定，不提供恢复承诺或重试。

独立启动时，原用默认文件的命名项给出 `easycode --profile NAME --resume <thread-id>`，原用显式文件时 MUST 给出 `easycode --config <PATH> --profile NAME --resume <thread-id>`，明确这是需先替换路径占位符的模板。单目标省略命名参数，仍须保留适用的文件参数和环境提示。离线条目或配置不兼容时，只提示如何指定兼容文件和目标，不把当前选择说成原配置。终端未交付且需退出诊断时，只保留发布分类、完整 ID 和适用的通用原配置提示，不输出实际配置名、路径或遗漏选择条件的命令。

#### Scenario: A named target belongs to an explicit file

- **WHEN** 默认和显式文件都包含 work 和 lab，服务与模型相同但凭据不同。用户从显式文件的 work 切到 lab，或在 lab 已保存后取消进入
- **THEN** 返回 work 和恢复 lab 的指引分别带正确配置名、完整 ID 与待替换的 `--config <PATH>`。即使窄屏也能读全。没有裸命令或真实路径

#### Scenario: Keep the configuration attached to each recovery instruction
- **WHEN** 用户从 work 成功切到 lab，随后在 review 已保存另一目标但取消接管
- **THEN** lab 中的返回提示使用 work 与原线程 ID，未进入目标的提示使用 review 与新线程 ID。窄屏仍可经详情读完两条命令，不显示服务地址、密钥或配置文件路径
