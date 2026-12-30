## MODIFIED Requirements

### Requirement: Help reflects the active command and Skill catalogue

Commands SHALL 按本会话内置补全目录的稳定顺序展示名称、已有的参数提示和说明。显示范围随宿主能力决定，临时忙碌不增删入口。Skills SHALL 只列当前可显式调用的获胜条目，展示合法调用拼写、可用的参数提示、说明和安全来源。禁止模型自行调用但允许用户调用的条目仍可见。有效目录无可调用技能时仅 Skills 提示空态。若整份目录不可用，Commands 和 Skills 均 SHALL 明示不可用，手输 `/help` 与 General 仍可用。不重新扫描或启用被排除的来源。

General 与空稿速查 SHALL 共用一致的快捷键语义。General 说明发送与换行、`/`、`$`、`@`、补全与提交的区别、历史与队列、取消和退出、转录阅读、任务和可用的模式切换。条件操作 MUST 标注适用条件或按状态显示。区分编辑器快捷键与面板本身的导航键，明确聊天输入框有返还项时 Ctrl+R 优先逐条取回、Ctrl+D 逐条丢弃，没有返还项时 Ctrl+R 打开当前会话的输入历史搜索。General SHALL 用固定位置的条目说明搜索内 Ctrl+R 或 ↑ 查找更早的匹配，↓ 返回较新的匹配，Enter 或 Tab 只回填，Esc 取消，Ctrl+C 在有可停止工作时还会停止。返还项变化不得引起当前浏览项跳动。

速查以常用操作为主，提供 `/help` 入口和关闭提示。显示空间有限时 SHALL 优先为可用的 Ctrl+R 留一个位置，按当前状态只显示取回或搜索。没有返还项时不把 Ctrl+D 列作可用操作。无法启动搜索时不提供搜索提示。完整帮助只说明条件，不消费返还项。回填后退出搜索帮助，编辑框按实际分派提示下一步。

#### Scenario: Discover available commands without advertising missing ones
- **WHEN** 用户分别在支持和不支持会话切换、Plan Mode 的宿主中查看帮助
- **THEN** Commands 与各自补全一致，仅在相应能力存在时展示 `/resume`、`/branch`、`/fork`、`/rewind` 或 `/plan`，快捷键不暗示未提供的模式切换

#### Scenario: See the effective invocation spelling
- **WHEN** 当前目录包含同名手动技能 help、插件技能 qa:help、仅模型可用项和被遮蔽项
- **THEN** Commands 显示内置 `/help`，Skills 显示 `$help`、`/qa:help` 和各自来源，排除仅模型可用项和被遮蔽项，不加载正文

#### Scenario: Distinguish empty and unavailable catalogues
- **WHEN** 用户在没有可手动调用技能的会话，或目录构建失败的会话中手输 `/help`
- **THEN** 两者都能浏览 General。前者能查看内置命令，Skills 明示没有可调用项。后者两张目录页均明示不可用，用户仍可切页、退出

#### Scenario: Explain keyboard actions while there is pending work
- **WHEN** 用户在有队列的活动回合查看快捷键
- **THEN** 能区分普通输入区 Esc 优先取回、Ctrl+C 定向停止和帮助内 Esc 关闭，速查与 General 对相同键的说明一致

#### Scenario: Discover the correct action for Ctrl R
- **WHEN** 用户在聊天输入框查阅 General 和有足够空间的空稿速查，期间出现返还输入，取回全部返还项后再次查阅
- **THEN** General 能区分两种用途并说明搜索不会直接提交。速查在有返还项时仅将 Ctrl+R 标为取回，清空后标为历史搜索。完整帮助页内按键不启动搜索或消费托盘。速查上的 Ctrl+R 先收起速查，再按输入框当时的状态处理一次

#### Scenario: Keep the shortcut actionable in a narrow layout
- **WHEN** 28×10 的空稿速查只有一列，用户打开时没有返还项，随后发生输入返还
- **THEN** Ctrl+R 在同一可见位置从搜索切换到取回，仍可看到关闭和完整帮助入口。General 中的当前浏览项不因状态变化而跳到另一操作。若回填的是字面 `/new`，编辑区没有创建会话的提示
