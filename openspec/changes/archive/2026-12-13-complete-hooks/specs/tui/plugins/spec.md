## MODIFIED Requirements

### Requirement: Plugins are browsed from the frozen session snapshot

TUI SHALL 提供无参数 `/plugins`，从本会话已发布的快照显示插件 ID、可选 version、manifest format、贡献种类、可用技能数、已纳入的 Hook 声明数和安全诊断。仅提供技能的插件保留 `Skills only`，含 Hook 的原生插件须明确区分仅有 Hook 与二者兼有。声明数只表示配置已纳入，不能暗示受信、运行成功或获得审批权。状态 SHALL 区分 available、partial、empty、unavailable、invalid、conflict。至少有一项已纳入贡献且无错误为 available，仍有贡献但存在技能叶级错误为 partial，两类贡献均空且无错误为 empty，读取、来源平台或目录额度阻断为 unavailable，manifest、布局、声明非法或存在叶级错误却没有有效贡献为 invalid，插件 ID 冲突为 conflict。声明未获信任、在本实例停用或没有运行沙箱不改变已纳入数量或有效技能的可用性。

有效 ID SHALL ASCII 排序，无法获得 ID 的来源用本地 CLI 参数序号稳定定位。系统 MUST NOT 显示宿主绝对路径、原始 manifest/底层错误或凭据；源数据中的控制与双向字符 SHALL 可见转义，终端列宽和 NO_COLOR SHALL 与现有列表一致。没有配置插件时 SHALL 显示空列表与下次使用 `--plugin-dir` 启动的简洁说明。页面 MUST NOT 暗示可以安装、信任、启停或热加载插件。状态和数量 SHALL 在冲突、技能策略、来源校验及两类贡献的预算纳入决定后一起发布，不能仅根据 manifest 可解析就显示成功。`/hooks` 成功重载后，列表与详情仅依据同一新快照刷新受影响的声明数量和贡献状态。重载失败保留原视图，技能目录和选择语义不变。

#### Scenario: Inspect plugins without executing work
- **WHEN** 用户打开 /plugins 并浏览列表
- **THEN** Provider、磁盘来源读取、Session 写入和进程启动次数均不增加

#### Scenario: Explain a partially usable plugin
- **WHEN** 插件有一个合法技能及一个重复或非法技能
- **THEN** 列表显示 partial 和正确计数，详情可解释禁用项，不声称全部贡献可用

#### Scenario: Render an empty or hostile snapshot safely
- **WHEN** 没有插件或 metadata 含控制/双向字符，终端为 NO_COLOR 或窄屏
- **THEN** 空状态或诊断仍可读，不产生控制序列，所有行受当前列宽约束

#### Scenario: Distinguish a declaration from execution authority
- **WHEN** 用户浏览一个含两条未受信声明且没有默认技能目录的合法原生插件
- **THEN** 显示已纳入两条 Hook 和零个技能，插件不标为空、仅技能或已获运行许可。浏览、信任或停用单条声明均不改变技能计数

#### Scenario: Explain a rejected contribution without exposing its contents
- **WHEN** 首次加载的原生插件声明文件不合法，或外部格式插件试图贡献 hooks
- **THEN** 不展示可用技能或可运行的声明，保留可定位的插件身份和安全错误码，不展示文件内容、命令或宿主路径

#### Scenario: Keep plugin counts synchronized after manual reload
- **WHEN** 先成功重载一份新的声明集合，再因绑定变化导致下一次重载失败
- **THEN** 插件面板与 /hooks 都反映最后成功发布的声明数，技能列表、补全与已准备附件不变，打开面板不重新读盘

### Requirement: Plugin details select skills through the existing composer

在插件列表按 Enter SHALL 打开详情，显示该插件冻结的限定技能名、描述、参数提示、手动/模型调用性和禁用原因。对已纳入的 Hook，详情 SHALL 按事件提供安全摘要和声明数，标注来源与前往 `/hooks` 查看命令、审查和管理的提示。插件详情不显示完整命令、不执行预审或信任操作，不创建 Hook 调用入口。↑/↓ SHALL 导航/滚动，选择保持可见。对合法 user-invocable Skill 按 Enter SHALL 仅将 `/plugin:skill ` 放入 composer，供用户编辑并独立提交；disable-model-invocation 不得阻止合法手动选择。

Hook 摘要、诊断、model-only、invalid、unavailable 或 conflict 项 MUST NOT 被当作可选技能接受。选择本身 MUST NOT 加载正文、建立资源资格、提交输入、批准工具或执行插件；正式提交 SHALL 使用共享准备、来源变化检查、预算、admission 和 Sync 路径。参数提示不得成为真实参数。只替换真实调用文字，来源路径、sidecar 注解和完整默认 prompt 不得混入 composer。`/skills` SHALL 同时显示相同来源的插件限定名，与详情可用性一致。

#### Scenario: Fill a manual skill without submitting
- **WHEN** 用户在详情选择 qa:review 并按 Enter
- **THEN** composer 填入 /qa:review 和一个分隔空格，没有输入 admission、文件读取或 Provider 请求

#### Scenario: Keep a manual only workflow discoverable
- **WHEN** user-invocable=true 且 disable-model-invocation=true
- **THEN** 详情与 /skills 仍允许选择，模型 metadata 继续排除该项

#### Scenario: Reject an unavailable selection
- **WHEN** 用户在禁用或 model-only 项上按 Enter
- **THEN** 不改写草稿、不提交，也不切换到其他同名来源

#### Scenario: Validate source changes at actual submission
- **WHEN** 用户先选择技能，再修改其 manifest 或主文档后正式提交
- **THEN** 共享准备返回来源变化错误，保留可编辑草稿，不新增用户事实或 Provider 请求

#### Scenario: Keep a hook row out of the composer
- **WHEN** 用户在仅含 Hook 或同时含技能的原生插件详情中对 Hook 摘要按 Enter
- **THEN** 不调用相邻技能，不改写草稿或跳转到授权弹窗，无自动信任、命令执行、输入提交或来源读取。Esc 仍可回到列表
