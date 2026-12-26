## ADDED Requirements

### Requirement: Named profiles declare complete independent targets

命名配置 SHALL 只含必填的 `profiles` 对象和可选的 `default_profile` 字符串。`profiles` SHALL 含 1 至 64 个命名项。名称按原文区分大小写，须匹配 `^[A-Za-z][A-Za-z0-9_-]{0,63}$`，保留小写 `current`。声明的默认项 MUST 精确指向已有项，即使启动时另有选择。禁止与顶层单目标字段混用。

只使用默认文件或用户通过 `--config` 显式指定的文件。工作区、项目指令、扩展、Hook 结果、历史记录或 Catalog MUST NOT 隐式提供、覆盖或选择配置项。文件私有权限不能证明目标可信。

每项 SHALL 是独立的严格对象，须声明字符串 `provider`、`base_url`、`model`，以及 `api_key`、`api_key_env` 两个字符串字段中的恰好一个。每项可使用单目标的推理、缓存、传输、上下文和压缩字段，沿用其类型、约束与省略语义。项间 MUST NOT 继承或拼接，不允许嵌套配置目录。`api_key_env` 仅限命名项，值须匹配 `^EASYCODE_KEY_[A-Z0-9_]{1,64}$`。

#### Scenario: Separate targets with identical model names

- **WHEN** `Work` 和 `work` 指向同一模型名但使用不同前缀、凭据和输出策略
- **THEN** 两项都能独立选中，省略的策略使用自身默认值，模型名大小写不变

#### Scenario: Reject an ambiguous profile catalog

- **WHEN** 目录为空、超过 64 项、含重复名、非法名或 `current`，或默认项不存在，或命名配置同时包含顶层 `model`
- **THEN** 整份配置失败，即使显式指定了其中一个合法目标也不启动

#### Scenario: Check declarations across the entire file

- **WHEN** 未选项缺少必填字段、同时声明两种凭据、引用 `EASYCODE_API_KEY`、含未知或重复成员，或单目标使用 `api_key_env`
- **THEN** 文件被拒绝，尚未查询任何密钥引用

### Requirement: Resolve only the selected credential and freeze the prepared target

启动 SHALL 冻结已检查的命名配置清单，浏览和定位其他项不读取其凭据环境变量。准备选定目标 SHALL 沿用单目标对 provider、地址和模型的规范化规则。只有 provider 与有效地址均通过本地检查后才允许读取该项引用，每次准备至多读取一次。引用值和内联值同样去掉首尾空白，缺失或为空 MUST 在凭据校验时失败，不得使用其他密钥。名称和引用变量名仍按原文精确校验。准备成功的目标 SHALL 冻结有效策略、服务、模型和凭据，后续文件或环境变化不得影响该目标。选择与浏览 MUST NOT 联网或写回配置。

#### Scenario: Validate the selected route before looking up its credential

- **WHEN** 选中项声明合法引用，先使用未知 Provider，再用合法 Provider 与含 query 的地址，最后修正地址
- **THEN** 前两次分别停在协议和地址校验，均未查询密钥变量。最后一次只读该项一次，与相同内容的内联值按相同规则去首尾空白

#### Scenario: Leave unselected credentials unresolved

- **WHEN** 已选目标有效，另一项引用的合法变量没有设置，且全局密钥可用
- **THEN** 启动和浏览不受影响，准备另一项时报告缺少凭据，零请求且已激活的目标不变

#### Scenario: Retain the prepared credential

- **WHEN** 目标准备完成后修改其密钥变量和文件中的服务地址
- **THEN** 已准备目标仍使用原来的服务与凭据，显示或请求均不重新加载

## MODIFIED Requirements

### Requirement: Merge configuration with explicit precedence

`--config` 只选择文件路径。用法和文件检查通过后，启动 SHALL 依次采用显式 `--profile`、非空 `EASYCODE_PROFILE`、文件 `default_profile` 中首个提供的选择。环境选择仅在空串或纯空白时视为省略，其余按原文精确匹配。生效的环境选择非法或找不到对应项时 MUST 返回 `invalid_configuration`，不得回退。命名文件无选择时即使只有一项也须拒绝，单目标文件或默认文件缺失时不得接受命名选择。

命名目标 SHALL 整项生效，不读取 `EASYCODE_PROVIDER`、`EASYCODE_BASE_URL`、`EASYCODE_API_KEY`、`EASYCODE_MODEL`。无命名选择的单目标文件及默认文件缺失时，仍按字段独立应用这四个非空环境变量，再执行 Provider 校验。空环境变量不得覆盖文件值，不隐式补全字段。

#### Scenario: Environment variables override JSON fields

- **WHEN** 单目标 JSON 文件包含完整配置且 `EASYCODE_MODEL` 设置为另一个非空模型名
- **THEN** 合并后的 model SHALL 使用环境变量值
- **THEN** 未被环境变量覆盖的 provider、base URL 和 API key SHALL 保留 JSON 值

#### Scenario: Empty environment variables do not erase file values

- **WHEN** 单目标 JSON 文件包含完整配置且某个环境变量未设置或为空字符串
- **THEN** 合并后的对应字段 SHALL 继续使用 JSON 值

#### Scenario: Choose a whole target without global overrides

- **WHEN** 命令行、环境和文件默认分别选择三个已有项，且四个单目标环境变量均已设置
- **THEN** 采用命令行指定项的全部配置，省略命令行选择时采用环境项，环境选择仅含空白时采用文件默认项。三次均不取四个单目标环境变量

#### Scenario: Do not guess a target

- **WHEN** 命名文件只有一项却没有选择，或生效的环境选择含首尾空格，或显式选择不存在的名称
- **THEN** 启动、诊断和探测均报告选择错误，不尝试其他项或单目标启动

### Requirement: Reject invalid or unsafe configuration files

配置文件 MUST 是 JSON 对象。任一层的未知字段、重复或类型错误字段、非法 JSON、缺少必填声明、选中目标缺少必填值或其 `base_url` 非法 MUST 返回稳定英文配置错误。错误文本、配置摘要和 CLI 输出 MUST NOT 包含 API key、Authorization、文件中的 secret 或完整敏感 URL 凭据。

#### Scenario: Reject malformed JSON before starting TUI

- **WHEN** 配置文件不是合法 JSON
- **THEN** 应用返回 `invalid_configuration`
- **THEN** 应用不创建 Provider、不发起网络请求且错误不包含文件 secret

#### Scenario: Reject missing explicit configuration file

- **WHEN** 用户通过 `--config` 指定的文件不存在或不可读
- **THEN** 应用返回 `invalid_configuration`
- **THEN** 应用不会静默回退到默认文件或环境变量配置

#### Scenario: Reject insecure base URL values from JSON

- **WHEN** 选中目标的有效 `base_url` 来自 JSON，包含 userinfo、query、fragment、无效 host 或非 HTTP(S) scheme
- **THEN** 应用返回 `invalid_configuration`
- **THEN** 错误不回显 URL 中的密码、token 或 API key

### Requirement: Protect local configuration secrets

包含非空 `api_key` 的单目标文件及所有命名配置文件 SHALL 在 Unix 文件系统上使用用户私有权限，同一已打开句柄的 group/other 权限位必须全为零。命名目录、准备结果及包含它们的对象 MUST NOT 通过调试格式化、序列化、错误或诊断输出目标原值、引用变量名、密钥或未选项正文。仅允许按消费场景投影已批准字段。应用创建配置目录或文件时 MUST 使用用户私有权限。读取权限过宽的文件 MUST 返回明确英文配置错误并停止启动。

#### Scenario: Accept a private configuration file

- **WHEN** 配置文件包含 API key 且权限为用户私有可读（例如 `0600`）
- **THEN** 应用可以读取并继续完成配置校验
- **THEN** API key 不会出现在配置摘要、错误或 TUI snapshot

#### Scenario: Reject a world-readable secret file

- **WHEN** 配置文件包含 API key 且 group 或 other 具有读取或写入权限
- **THEN** 应用返回 `invalid_configuration`
- **THEN** 应用不发起 Provider 请求

#### Scenario: Protect references even without inline keys

- **WHEN** 命名文件中所有项只含密钥引用，文件权限为 `0644`
- **THEN** 在读取引用前报告权限失败。未含密钥的普通单目标文件仍可在此权限下通过文件检查

### Requirement: Expose configuration selection through the CLI

CLI SHALL 通过 `--help` 区分 `--config PATH` 的文件选择、默认路径与 `--profile NAME` 的命名选择。已有 `--version` 行为和 headless 输出契约 SHALL 保持不变。

#### Scenario: Show config flag in help

- **WHEN** 用户执行 `easycode --help`
- **THEN** 输出包含 `--config` 及其默认路径语义

#### Scenario: Version flag does not require configuration

- **WHEN** 用户执行 `easycode --version` 且未配置环境变量或配置文件
- **THEN** 应用正常输出版本并退出

### Requirement: Freeze and validate reasoning after Provider environment overrides

单目标环境合并或命名目标选定后，非 Anthropic family MUST 拒绝任何显式 Anthropic 推理字段，非 OpenAI family MUST 拒绝任何显式 OpenAI 推理字段，即使其语义类似缺省或关闭。校验 SHALL 在 Provider 网络、Session 创建及后台任务前完成，错误不得回显密钥、完整 URL、配置正文或非法值。合法设置 SHALL 在对应目标准备完成时冻结，配置文件后续变化不影响活动进程。满足恢复匹配条件的 resume/continue SHALL 使用本次选定目标的设置，不从旧 journal 猜测或恢复未保存的设置。

#### Scenario: Reject a family overridden by the environment
- **WHEN** JSON 配置 Anthropic thinking，环境变量把最终 family 改为 OpenAI
- **THEN** 合并后拒绝组合，零网络与零 Session 创建，错误不含配置中的合成 secret

#### Scenario: Ignore later file edits
- **WHEN** 合法启动后修改配置文件的推理字段
- **THEN** 活动进程后续请求维持冻结设置，render/getter 不重读文件

#### Scenario: Resume with current startup settings
- **WHEN** 同一服务、协议及模型的会话用不同合法推理配置重新启动
- **THEN** 新请求使用当前设置，旧 append-only records 保持逐字节不变，不自动请求或重跑工具

### Requirement: Startup identifies the first actionable configuration failure

系统 SHALL 依次完成路径选择、同一打开句柄的类型与大小检查、全文件严格结构解码、全文件独立约束、适用的权限检查，再执行目标选择或单目标环境合并。所有项的声明和引用名须在选择前完成校验，任一项结构失败优先于所有独立约束失败。独立约束包含单目标已有的 thinking 内部组合、显式空推理选项、缓存和传输枚举、显式输出上限、窗口与预留的合法性、显式自动压缩对窗口的要求及摘要预算。对选定的有效目标 SHALL 依次检查 `provider`、`base_url`、`api_key`、`model`，再检查依赖最终 Provider 的推理、缓存、传输及预算关系。首个失败 SHALL 返回 `invalid_configuration` 与安全英文原因，基础字段错误指明应修复的字段及可用配置入口。失败 MUST NOT 包含传入值、路径、URL、密钥或底层错误原文，亦不得改变 headless 协议。

#### Scenario: Report the first missing field

- **WHEN** 在支持安全打开的平台上默认配置不存在且四项环境变量均为空，用户普通启动
- **THEN** 退出 1，先指出缺失 `provider` 及修复方式，不报告推理配置错误，不创建会话或发起请求

#### Scenario: Distinguish missing values from invalid ones

- **WHEN** 最终 Provider 非空但不受支持，或合法 Provider 的 URL 非法且密钥和模型均缺失
- **THEN** 前者提示允许的 Provider，后者先提示 `base_url` 的约束。两者均不披露实际值

#### Scenario: Reject an empty query or fragment before startup

- **WHEN** 其余字段齐全，生效的 `base_url` 以未转义的 `?` 或 `#` 结尾
- **THEN** 即使查询或片段内容为空，启动也 SHALL 在创建会话或发起请求前报告 `base_url` 错误。一次性 JSON 模式仅输出一条配置错误。路径中的 `%3F` 和 `%23` 仍是合法的路径数据

#### Scenario: Keep source checks ahead of overrides

- **WHEN** 显式文件不可读、JSON 结构非法或含密钥文件权限过宽，即使环境变量齐全
- **THEN** 报相应文件错误，不回退到默认路径，不以缺字段或策略错误覆盖文件错误

#### Scenario: Reject malformed structure before independent constraints

- **WHEN** 同一文件既有字段类型错误或未知成员，又有取值非法的 thinking、空推理选项或越界输出上限
- **THEN** 启动 SHALL 先报告结构错误，结果不受成员排列或遍历顺序影响，不执行权限之后的合并和策略解析。同一阶段内不指定多个错误的先后

#### Scenario: Keep independent file constraints ahead of merged checks

- **WHEN** 缺少 Provider 的文件只含 `{"auto_compact":true}` 或只含 `{"max_output_tokens":0}`
- **THEN** 前者先报告缺少窗口，后者先报告无效的输出配置。两者都不先报缺少 Provider，未通过文件检查时不进入合并校验

#### Scenario: Resolve the effective family and preserve JSONL framing

- **WHEN** 一次性 `--json` 合法提交 prompt，环境覆盖使基础字段齐全，但与文件的 Provider 专属策略冲突
- **THEN** 退出 1，stdout 可写时仅产生一个既有 `error` 事件，携带安全配置错误，无附加提示行或伪造的线程和回合事件

#### Scenario: Preserve stage ordering across profiles

- **WHEN** 一项的输出上限为零，另一项的模型类型错误，且文件权限过宽
- **THEN** 先报告结构错误，修复后依次暴露独立约束和权限错误。均不推导生效字段或解析引用

#### Scenario: Validate only the prepared target against its provider

- **WHEN** 未选项结构与独立约束合法，但最终 Provider 与其推理策略冲突
- **THEN** 其他合法项可单独启动。准备冲突项时先校验四个基础字段，再报告策略冲突，不创建会话或联网

### Requirement: Configuration inspection shares the startup decision and reports safe provenance

诊断与普通加载 SHALL 对同一文件、目标选择和环境使用相同的安全打开、严格解码、独立约束、权限、选择、适用的覆盖及校验次序，并给出一致的首个失败类别。单次诊断 MUST 从一次加载取得结论和来源，不为报告重新打开文件或重读环境。文件来源 SHALL 区分默认和显式，区分已加载、默认缺失和检查失败。报告 SHALL 区分单目标和命名选择，命名选择只标明命令行、环境、文件默认或缺失。完成选择后，四个基础字段分别标明文件、环境、环境覆盖、专用环境引用或缺失。来源可从声明得知，未读取引用时值状态必须为 `not checked`，不得宣称凭据存在或缺失。命名项须标明单目标环境覆盖不适用。来源已知不代表校验通过。遇到首个失败时 MUST 保留此前已核实的结果，标出失败类别与安全修复方向，其他未核实项标为 `not checked`。文件被拒绝时 MUST NOT 从文件或环境推导本次生效字段。

报告、错误与提示 MUST NOT 输出实际路径、文件正文、模型原文、URL、未知字段名、配置名、引用变量名、环境原值、密钥片段、长度、摘要、底层错误或控制字符。API key 只允许存在状态及来源。可显示的配置值限于已验证的封闭枚举、策略开关和预算数字。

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

#### Scenario: Separate selection from credential failure

- **WHEN** 显式选择未知项，或已选项的 Provider 和地址合法但引用变量为空白
- **THEN** 前者保留文件检查和命令行来源，基础字段未检查。后者保留已核实的协议和地址结论，标明专用引用与凭据失败，后续检查未执行。两者均不泄露名称或原值
