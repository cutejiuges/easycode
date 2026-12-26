## MODIFIED Requirements

### Requirement: Session entries offer explicit scope and safe recovery guidance

列表 SHALL 使用无颜色、无终端控制序列的紧凑多行文本，注明当前目录或全部目录范围和最近活动排序。每个条目 SHALL 展示完整 canonical thread ID、UTC RFC3339Nano 更新时间和 Provider family/wire/model。全部目录模式额外展示创建目录。已命名条目另行展示 `Title: <title>`，未命名条目省略该行。分支另行展示 `Branch of: <parent-thread-id>`，使用已验证且完整的 canonical 父 ThreadID，根线程省略该行。ID 不得缩写或截断。有结果时 SHALL 提供 `easycode --resume <thread-id>` 的用法，说明恢复根线程与分支均需匹配 Provider、wire、model 和服务，使用启动时当前目录。提示中 SHALL 一并给出命名配置的通用用法 `easycode --profile NAME --resume <thread-id>`，注明使用显式文件时还须带上 `--config <PATH>`。说明占位项需填入，不能声称仅用默认文件就能恢复所列线程。列表不读取配置，不猜测名称，不显示服务地址或服务标识，不把这些私有信息加入搜索或续页投影。系统 MUST NOT 自动切目录、自动恢复、复制剪贴板或生成带用户路径、搜索内容的可执行 shell 命令。

成功查询 SHALL 显示当前快照内的匹配总数，非空页展示从 1 起算的首末位置。仅当后面还有匹配时才输出一个可复制的下一页游标。游标值单独占一行，说明用 `--cursor` 续页并沿用范围与查询。即使每页 200 条也能继续。当前目录无已索引会话、全部目录无已索引会话、所选范围有候选但无关键词匹配 SHALL 分别说明，均退出 0 且不提供下一页。当前目录空结果提示可尝试 `--all`。现有全存储 busy/invalid 警告适用于所有成功页和空结果，匹配总数不得暗示存储完整或一定可恢复。系统不得把搜索参数或传入游标插入输出、诊断或示例命令。合法元数据恰好包含搜索词时仍按字段原有展示规则输出。

#### Scenario: Display mixed model sessions

- **WHEN** 当前目录列表包含不同 Provider/wire/model 的会话
- **THEN** 输出可辨识各自配置元数据和完整 ID，并提供恢复用法，不声称与当前配置兼容

#### Scenario: Show cross-directory context without changing it

- **WHEN** `--all` 返回不同创建目录的会话
- **THEN** 每项展示安全格式化的创建目录，进程 cwd 不变
- **THEN** 恢复提示不拼接 `cd` 命令或自动替换配置

#### Scenario: Explain empty and bounded results

- **WHEN** 当前目录结果为空或结果因 limit 被截断
- **THEN** 空结果退出 0 并提示扩大目录范围。有后续项时说明实际覆盖的区间、总数与下一页入口，不将单页上限描述为历史上限

#### Scenario: Keep complete recovery identities with duplicate titles

- **WHEN** 列表包含两个同名会话以及一个未命名会话
- **THEN** 两个同名条目各有一行标题，未命名条目省略该行，三个条目都展示各自完整 canonical thread ID
- **THEN** 恢复提示继续使用 thread ID

#### Scenario: Identify a branch with its independent recovery ID

- **WHEN** 离线列表包含同一逻辑 Session 的根线程和一个分支
- **THEN** 两条记录分别显示完整的恢复 ThreadID。分支旁显示独立的 `Branch of` 行，根线程省略该行。分支恢复指向其本身的 ThreadID

#### Scenario: Distinguish no matches from an empty directory

- **WHEN** 当前目录有索引项但关键词无匹配，另有无法更新的忙碌日志
- **THEN** stdout 说明当前范围无匹配、总数为 0 并提示 `--all`，stderr 保留全存储警告，退出 0。不得断言目录中没有会话

#### Scenario: 离线查看同名模型的不同服务

- **WHEN** 没有聊天配置，列表包含协议与模型相同、有效服务不同的两个线程
- **THEN** 两条记录均展示完整线程 ID，指引说明服务也须匹配。输出和游标不含服务标识或配置名，不声称两个线程可共用同一目标。通用用法提示显式文件参数，未从历史猜测原始路径
