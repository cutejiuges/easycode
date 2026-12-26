# tui/model-selection Specification

## Purpose

用户可以在交互聊天中辨认当前服务和备选模型，选择新会话的完整配置，并单独决定是否允许一个指定的新服务在独立分支中接收已提交的原生历史。选择、授权、保存和真正进入会话各自有明确结果。

## Requirements

### Requirement: Inspect a bounded local model catalogue

交互聊天 SHALL 接受 `/model`、`/model current` 和 `/model <name>`。在可编辑聊天中，`current` 只显示当前选择、来源、协议、实际模型与当前实例的推理设置，不触发交接。与 `/status` 复用同一只读观测规则，区分活动操作已捕获的 effort、下一次选择及来源。不得用启动值覆盖临时选择或把下一次值说成正在执行。其余入口要求与 `/new` 一致的空闲条件，不中断、排队或丢弃未处理输入。单目标启动也提供当前信息和配置命名项的指引。无可选项时不创建会话。

列表 SHALL 取自本次启动已加载的配置，按名称 ASCII 升序显示，预选当前项，分别标明当前项和文件默认项。用户可辨别配置名、Provider、实际模型和所聚焦条目声明的 effort、窗口与传输。宿主只投影规范化后的受限模型显示、已识别的枚举、合法数字或固定状态，区分未设置、未核实及无效。未识别的 Provider、effort 等原始输入不得交给终端。未核实的目标不得标为可用、已联网或已验证。仅浏览和移动选择不得读取凭据引用、重新读取设置、申请会话交接许可、写入日志或发起模型、探测、工具或 Hook 操作。不同名称即使指向同一模型也有各自稳定的选择身份。所有页面（含未选目录项）仅展示符合 `runtime/session-status` 的受限模型名或固定摘要，拒绝转义字符、URL、路径跳转等原文进入终端。匹配和发送沿用实际模型。

上下键逐项移动，PageUp/PageDown 翻页，Enter 选择，Esc 退出。直接指定一个名称使用大小写精确匹配，跳过列表并进入同一目标操作页，不能跳过确认。选中当前名称仅反馈当前项。成功反馈或打开当前信息后消费本地命令，不加入输入历史。未知名、额外参数、无效值及依赖当前目标的配置失败给出安全英文提示，不回显无效原值、不回退、无新会话。取消及失败保留原稿，参见 `tui/input-completion`。

#### Scenario: Browse declarations before resolving a provider

- **WHEN** 当前项合法，另一项的 Provider 或 effort 含控制字符但已通过文件结构和独立约束检查
- **THEN** 浏览不输出无效原值，不读取密钥，不改变当前设置。实际选择时在对应阶段拒绝，协议非法时不读取引用

#### Scenario: Compare two profiles with an identical model

- **WHEN** 文件默认项和 CLI 指定项使用相同模型名，用户打开列表，移动到另一项又退出
- **THEN** 两项均保留，当前与默认标记分别正确，退出时当前会话、草稿和设置未变，无凭据查询或外部操作

#### Scenario: Inspect a single target or the current profile

- **WHEN** 单目标用户执行 `/model`，或命名用户执行 `/model current`、选择当前名称
- **THEN** 显示本地当前信息，单目标解释如何配置备选项，没有新根、分支或设置写回

#### Scenario: Preserve pending work and invalid input

- **WHEN** 有未处理返还输入时尝试切换，或空闲时提交不存在的名称、多个参数
- **THEN** 保留原会话与输入，未选择近似名称，未等待空闲后自动执行，未发送命令文本

### Requirement: A new root is the ordinary selection outcome

选定其他名称后，宿主 SHALL 校验该目标并冻结本次选择。操作页默认焦点为取消，普通肯定选项为 `Start new session`，明确说明保留原会话、不传旧对话、继续使用当前工作区及其项目上下文。直达和列表选择 SHALL 呈现相同的目标启动 effort、窗口、实际传输策略与作用范围。说明进入新实例使用 Default 模式、临时 effort 与审批不继承、文件默认不变。用户选择新建或进入携史审阅前 MUST 已展示可能取消源后台工作并保存结算、返回不会重启这些工作的说明。只有完整呈现相关说明后主动移动焦点再确认才可新建或进入审阅。未确认时不得创建正式或暂存日志。新根的生效和隔离遵循 `session/fresh-session`。不写回文件默认项，不更改现有线程的模型或地址，不自动提交第一轮。

选中目标后 SHALL 给出协议和受限模型名，并列呈现当前项和目标项的完整配置名、安全转义的服务来源（scheme、host 及显式端口）和用于区分同域前缀的短标识。短标识只供本地选择核对，匹配必须使用完整服务标识。完整路径、原始配置、密钥引用、凭据与完整服务摘要不得交给终端。无效或不能安全辨认的目标不开放确认。同域不同服务的短标识相同时不得只靠配置名辨认。屏幕不足时提供换行和滚动，缩小到无法呈现必要提示或焦点时撤销肯定选择，空间恢复后重新选择。不得依赖颜色表达差异或授权。

#### Scenario: Use the same confirmation for a direct choice

- **WHEN** 用户在 Plan 模式有临时 effort，分别从列表和 `/model review` 选择另一配置
- **THEN** 两次均展示目标生效设置、重置范围和后台工作影响。仅查看或退出不占用许可、不结算任务，取消反馈仍使用原项

#### Scenario: Start a different protocol without transferring history

- **WHEN** 用户从已运行过工具的 Responses 线程直达 Messages 配置，主动确认新建
- **THEN** 无历史转移入口。新根激活后有独立 ID 和空白历史，使用目标设置，原线程仍可按原配置恢复。选择和交接本身无模型请求

#### Scenario: Retain a frozen target

- **WHEN** 选择 B 后，确认前配置文件、同名条目或凭据环境发生变化
- **THEN** 展示、确认与建连使用同一份已解析目标，无重载、二次查找或静默改选。选择解析时若密钥已缺失则不提供确认

#### Scenario: Prevent accidental creation on a narrow terminal

- **WHEN** 用户在列表按 Enter 后再次按 Enter，或在肯定选项上缩小终端至无法辨认目标后按 Enter
- **THEN** 未经有效主动选择不会创建会话或授权历史转移，恢复尺寸后可读完整必要信息

### Requirement: History disclosure needs an independent informed decision

只有同 family、同 wire、实际模型完全一致且有效服务不同的其他命名项，才可提供独立的 `Review history transfer` 入口。普通选模、新建根、`/branch`、`/rewind`、恢复、既有工具批准或计费提示均不构成授权。先排除已知无资格的源。只有用户主动选择此入口，才按 `session/branch` 申请许可、核对资格、收口已有后台工作并冻结最新已提交切点。无已提交输入、不同工作目录、源不健康或切点不完整均拒绝，禁止改走空白根。准备失败或放弃时必须等待本次许可释放和必要清理，不重启已结算的工作。

独立授权页 SHALL 显示源与目标的完整配置名、两侧可区分的服务来源与短标识、协议及实际模型、源线程完整 ID、已确认的提交序号和新分支完整 ID。说明本地将保存可独立恢复的完整已提交前缀、原线程仍绑定原服务。目标分支发布后即使取消进入也会保留，后续按相同目标显式恢复、`--continue` 或在该服务普通派生后仍可续写。明确说明后续对话及手动或自动压缩可能向目标披露有效原生窗口，包括用户与助手消息、文件内容、工具结果、已交付的 Hook 内容、任务进度、摘要、签名及不透明推理。首次请求可能是自动压缩。说明服务按 API 前缀识别，不能区分同一前缀下的不同账号。历史可见范围与实际发送窗口有别。该选择不授予源工具权限，服务也可能拒绝原生数据。

默认选中 `Cancel`，全部必要披露已在当前排版下连续呈现（分页时须从首屏看到末尾，不能跳过中间内容）后才允许以 Tab 主动切换到 `Authorize and create branch` 并按普通 Enter 确认。重复 Enter、粘贴、控制序列、旧回执或一般创建请求 MUST NOT 成为授权。Esc、Ctrl+C、源或所选目标发生变化、确认不可见时不允许沿用未消费的肯定选择。重排后无法证明完整呈现时复位至取消并重新展示。取消撤销本次授权准备，告知仍使用原配置，已完成的后台结算保留。确认只允许与该次披露完全匹配的一次创建，成功发布的分支持续绑定该目标，不授权向其他服务发送历史。

#### Scenario: Stop after reviewing without creating anything

- **WHEN** 有已准入的后台工作，用户先查看选项再退出，随后重新选择、进入审阅并在独立授权页取消
- **THEN** 第一次未干预工作。第二次进入前已明确说明影响。取消后保留实际结算，释放许可，未创建暂存、未授权、无模型请求

#### Scenario: Invalidate incomplete or rearranged disclosure

- **WHEN** 窄屏直接跳至末页，或选择肯定项后重排使关键行无法完整辨认
- **THEN** 旧肯定焦点失效，不能沿用末页位置确认。用户须重新看完完整披露并主动肯定

#### Scenario: Same hostname with different route prefixes

- **WHEN** 两项的协议、主机、端口及模型都相同，API 前缀不同
- **THEN** 目标页与授权页可辨认两者，路径不可见。用户仅在新根选项确认则不复制任何历史

#### Scenario: Decline, repeat or expire an offer

- **WHEN** 确认页按默认 Enter、粘贴、取消后重新打开，或旧请求的许可、切点、目标或激活实例失效
- **THEN** 默认 Enter 取消，粘贴无授权效果，过期或取消的决定不能提交。再次申请需重新获取有效切点并明确确认

#### Scenario: Disclose the effective window deliberately

- **WHEN** 含原生推理和压缩记录的线程在已核对的最新切点获授权，用户进入目标分支后才发起下一次操作
- **THEN** 授权和创建未发网络请求，目标仅在用户后续实际操作中按原生协议使用有效窗口。返回原服务或转给第三服务均不复用本次授权

### Requirement: Activation is the only point that changes the current selection

模型面板及交接进度 SHALL 独占本次输入并尊重已有审批、提问、Hook 审查的优先级，关闭前的输入不得穿透。交接接受前如有当前源的有效回执要求审批、提问、信任决策或处理返还输入，外层交互宿主 MUST 清除肯定焦点，作废未消费的决定，按实际阶段取消并等待清理。保留有效源回执，不将旧按键转投新焦点。返回后需要重新发起审阅。请求、候选和回执须绑定激活实例和操作身份。仅在发布确定、接受交接、原实例完成退役且目标真正挂载后，才同时更新当前 Profile、设置、选择器兼容判断、历史分支和后续新根的依据。成功后明确反馈实际配置名、受限模型名和启动 effort。未进入的目标不得成为当前项。取消或失败且源健康时提示保留的原配置，另行交付已发布或不确定的结果。每次成功切换均新建独立控制实例和 Provider，启动设置指该实例的选中配置。原实例保持冻结，同一实例中只有 effort 可按既有契约变更。发布和接管的取消、失败、退出以及可用的恢复指引遵循 `tui/session-picker`。

#### Scenario: An incoming decision takes precedence

- **WHEN** 已选定确认焦点但尚未提交时，源的有效审批或返还输入到达，随后旧页面的 Tab 或 Enter 到达
- **THEN** 原确认失效，旧按键既不授权也不答复审批，源侧待处理内容不丢失。用户处理完后不能沿用先前准备

#### Scenario: Continue with the activated target

- **WHEN** A 启动后切入 B，在 B 有合格对话后分别使用 `/new`、`/clear`、`/branch`、`/rewind` 及 `/resume`
- **THEN** 各操作均使用当前已激活的 B 及各自既有的历史和权限规则，当前信息和状态页一致，A 的迟到结果无效

#### Scenario: Reset effort against the new instance
- **WHEN** A 的初始 effort 为 high，B 为 low，用户在 A 临时修改后切换到 B，再在 B 调整并执行 `/effort reset`
- **THEN** B 初始为 startup low，选择序号为 0。重置恢复 B 的 low，旧实例 A 的来源、序号和临时选择均不影响结果

#### Scenario: Keep the active profile after publishing another target

- **WHEN** B 在使用中，C 已确认发布，接受交接前取消，候选清理成功且 B 健康
- **THEN** 当前选择仍为 B，原操作模式及草稿保留，C 可按目标配置独立恢复，不能把 C 误报为删除或当前会话
