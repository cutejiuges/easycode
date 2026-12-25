## ADDED Requirements

### Requirement: Configuration inspection shares the startup decision and reports safe provenance

诊断与普通加载 SHALL 对同一文件选择和环境使用相同的安全打开、严格解码、独立约束、权限、覆盖及校验次序，并给出一致的首个失败类别。单次诊断 MUST 从一次加载取得结论和来源，不为报告重新打开文件或重读环境。文件来源 SHALL 区分默认和显式，区分已加载、默认缺失和检查失败。合并成功后四个基础字段 SHALL 分别标明来自文件、非空环境变量或缺失，并标明环境是否替代已有非空文件值。来源已知不代表校验通过。遇到首个失败时 MUST 保留此前已核实的结果，标出失败类别与安全修复方向，其他未核实项标为 `not checked`。文件被拒绝时 MUST NOT 从文件或环境推导本次生效字段。

报告、错误与提示 MUST NOT 输出实际路径、文件正文、模型原文、URL、未知字段名、环境原值、密钥片段、长度、摘要、底层错误或控制字符。API key 只允许存在状态及来源。可显示的配置值限于已验证的封闭枚举、策略开关和预算数字。

#### Scenario: Identify the winning source even for equal values

- **WHEN** 文件和 `EASYCODE_MODEL` 提供相同非空值，`EASYCODE_API_KEY` 仅含空白，文件含密钥且权限合法
- **THEN** 模型来源标为环境覆盖，凭据来源标为文件且存在，不显示两者原值

#### Scenario: Preserve the default and explicit file distinction

- **WHEN** 在支持安全打开的平台提供完整环境，默认文件不存在，随后显式选择同一不存在路径
- **THEN** 前次正常通过并标明来自环境，后次与普通加载一样失败，不能回退到环境或解释成字段缺失

#### Scenario: Do not inspect rejected file contents

- **WHEN** 路径为 symlink、文件有未知键，或权限过宽的含密钥文件另有环境覆盖
- **THEN** 与普通加载保持一致的文件失败，报告不从被拒绝的文件推导任何生效字段，不显示键名、路径、凭据或部分内容

#### Scenario: Keep the failed stage visible

- **WHEN** 文件及基础字段合法，普通推理输出与上下文预留不匹配
- **THEN** 普通加载和诊断均返回 `invalid_configuration`。诊断保留字段来源和已验证的基础结论，指出推理输出与预留约束，未完成的策略不得被报告为已生效

#### Scenario: Identify an independent thinking constraint

- **WHEN** `anthropic_thinking` 为 enabled 且整数预算低于已有领域下限，或该字段存在类型错误
- **THEN** 前者 SHALL 报文件约束失败并指向 thinking 预算，后者报结构失败。普通启动与诊断保持一致，两者均不展示配置原值、字段来源或未确认的策略

#### Scenario: Preserve structural precedence in a mixed file

- **WHEN** 文件同时含类型错误和合法整数但低于下限的 thinking 预算、显式空推理选项或超出范围的输出上限
- **THEN** 诊断和普通加载 SHALL 先报告结构失败，约束和生效字段均未检查。修正结构后才报告独立约束失败。省略可选项与显式空值或零值保持不同语义，不暴露成员名或原值

#### Scenario: Observe one coherent configuration

- **WHEN** 打开后路径被替换，或最终 family 与原文件的推理或缓存设置冲突
- **THEN** 仅依据已打开句柄和本次合并结果判定。对策略冲突保留已知来源，指出失败类别及安全修复方向，不将未校验策略作为已生效值

#### Scenario: Report an empty query or fragment in the effective base URL

- **WHEN** 环境变量将文件中的合法 `base_url` 覆盖为带空查询或空片段的地址
- **THEN** 离线检查 SHALL 指明环境覆盖与 URL 失败，保留已核实的 Provider，后续字段标为未检查。普通启动和离线检查均不得披露地址原值

### Requirement: A configuration FIFO must not wait for a writer

Darwin 和 Linux 上，普通启动与离线诊断遇到命名管道时 MUST 无需写端接入即可拒绝，按非普通文件报告 `invalid_configuration`，不得读取其内容、回退到环境或尝试其他文件。类型与权限检查 MUST 仍绑定实际打开的同一句柄。

#### Scenario: Reject a pipe without a peer

- **WHEN** 默认或显式配置路径指向没有写端的 FIFO，即使环境已提供全部基础字段
- **THEN** 两种入口均能在无写端时返回 1，未启动聊天或产生会话。诊断只报告文件检查失败、修复方向和独立的平台说明，生效字段与策略均未检查
