# config/json-file Specification

## Purpose

为本地交互使用提供可复用的用户级 JSON 配置入口，同时保留环境变量配置兼容性，并在读取、合并和错误处理过程中保护 API key 等敏感信息。

## Requirements

### Requirement: Load configuration from a default or explicit JSON path

系统 SHALL 支持从 JSON 文件读取 `provider`、`base_url`、`api_key` 和 `model` 字段。未提供 `--config` 时 SHALL 使用 `~/.config/easycode/config.json`；提供 `--config <path>` 时 SHALL 使用用户指定路径。路径中的 `~` SHALL 按当前用户 home 目录解析，不能通过工作目录猜测。

#### Scenario: Load the default user configuration

- **WHEN** 用户未提供 `--config` 且默认文件存在且内容合法
- **THEN** 应用读取 `~/.config/easycode/config.json` 作为配置基础值
- **THEN** 应用在发起 Provider 请求前完成统一配置校验

#### Scenario: Load an explicitly selected configuration

- **WHEN** 用户提供 `--config /tmp/easycode.json` 且该文件存在且内容合法
- **THEN** 应用读取指定文件而不是默认路径
- **THEN** 配置路径不会被写入请求正文或 API 错误

#### Scenario: Keep environment-only startup compatible

- **WHEN** 未提供 `--config` 且默认文件不存在
- **THEN** 应用继续允许仅通过环境变量提供配置
- **THEN** 应用不会为了创建默认文件而产生磁盘写入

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

### Requirement: Configuration security checks bind to the opened file

配置加载 SHALL 在读取正文前，以不跟随 symbolic link 的方式打开目标，并从同一个已打开文件句柄校验普通文件类型、大小和支持平台上的权限。路径检查与文件打开之间发生的替换 MUST NOT 使应用读取未经校验的文件；无法提供该保证的平台 MUST 明确拒绝不安全路径，而不是降级为先检查路径再打开。

#### Scenario: Reject a symbolic-link configuration

- **WHEN** 默认或显式配置路径本身是 symbolic link
- **THEN** 应用在读取正文前返回安全英文 `invalid_configuration` 错误
- **THEN** 应用不发起 Provider 请求且错误不暴露链接目标

#### Scenario: Reject a file swapped during secure open

- **WHEN** 测试在路径解析与文件打开边界确定性地把目标替换为 symlink、目录或权限不安全的文件
- **THEN** 应用拒绝配置或只读取已经取得并完成句柄校验的原文件
- **THEN** 未经同一句柄校验的替换目标内容不会进入配置

#### Scenario: Validate permissions on the opened file

- **WHEN** 配置文件包含非空 API key 且已打开文件的实际权限允许 group 或 other 访问
- **THEN** 应用根据该文件句柄的 metadata 返回 `invalid_configuration`
- **THEN** 先前对路径执行的检查结果不能覆盖句柄检查结果

### Requirement: Configure an explicit context token budget

JSON 配置 SHALL 接受可选的顶层整数 `context_window_tokens`、`reserved_output_tokens` 和 `context_safety_margin_tokens`。`context_window_tokens` 存在时 MUST 大于零；两个预留字段省略时 SHALL 默认为零，存在时 MUST 为非负整数，且其无溢出之和 MUST 严格小于 context window。预留字段在 context window 缺失时 MUST 被拒绝，避免产生看似生效但无法执行的配置。

这三个字段 SHALL 只由显式 JSON 配置提供；当前切片不新增环境变量覆盖。系统 MUST NOT 根据 Provider 或 model 名称填充缺失窗口。类型错误、负数、超出受支持整数范围、算术溢出或非法字段组合 MUST 返回稳定英文 `invalid_configuration`，且不得启动 Provider 请求。

#### Scenario: Load a complete context budget

- **WHEN** JSON 配置包含 `context_window_tokens: 200000`、`reserved_output_tokens: 20000` 和 `context_safety_margin_tokens: 4096`
- **THEN** 合并后的配置保留三个显式数值供上下文规划使用
- **THEN** 既有 Provider 字段合并和校验语义保持不变

#### Scenario: Default omitted reserves to zero

- **WHEN** JSON 配置只增加合法的 `context_window_tokens`
- **THEN** 输出预留和安全余量均为零
- **THEN** 系统不从 model 名称或远程服务补全预留值

#### Scenario: Keep an omitted window unenforced

- **WHEN** JSON 配置和环境变量启动方式均未提供 context window 或预留字段
- **THEN** 配置加载保持兼容且上下文预算为未启用
- **THEN** 现有环境变量启动不需要新增变量

#### Scenario: Reject reserves without a window

- **WHEN** JSON 配置包含 `reserved_output_tokens` 或 `context_safety_margin_tokens` 但没有 `context_window_tokens`
- **THEN** 应用返回英文 `invalid_configuration`
- **THEN** 应用不创建 Provider 或发起网络请求

#### Scenario: Reject an impossible or overflowing budget

- **WHEN** 任一预算字段为负数、非整数、超出受支持范围，或两个预留之和大于等于窗口或发生整数溢出
- **THEN** 应用返回英文 `invalid_configuration`
- **THEN** 错误不包含 API key、prompt、历史正文或完整敏感 URL 凭据

### Requirement: Configure a bounded compaction output budget

JSON SHALL 接受可选顶层整数 compaction_output_tokens，省略时默认 4096，显式值必须在 1..65536；类型错误、null、负数、零、重复和溢出 MUST 返回 invalid_configuration。字段只由 JSON 配置，不新增环境变量或按模型猜测值。无 context_window_tokens 时允许该字段但不推断容量；显式窗口和显式摘要输出值存在时，其与安全余量之和 MUST 严格小于窗口。省略字段产生的默认值不适配小窗口时只拒绝压缩预检，不使原本合法普通配置启动失败。该配置不得修改普通 reserved_output_tokens 或普通请求输出策略。

#### Scenario: Preserve default startup
- **WHEN** 既有合法配置没有 compaction_output_tokens
- **THEN** 普通启动语义不变，摘要默认上限为 4096

#### Scenario: Apply an explicit summary budget
- **WHEN** 配置合法摘要输出上限 8192
- **THEN** 两家摘要请求分别发送对应实际 wire 上限 8192，摘要预检使用同一值

#### Scenario: Reject impossible explicit budgets
- **WHEN** 显式摘要输出值不在范围内或加安全余量大于等于显式窗口
- **THEN** 在 Provider 请求前拒绝配置，错误不包含配置正文或 secret

#### Scenario: Keep a small ordinary window usable
- **WHEN** 窗口为 2048、普通预留合法且未配置摘要输出上限
- **THEN** 普通启动成功，手动压缩以预算不足拒绝且不写 started

### Requirement: Configure explicit Provider cache and transport policies

JSON 配置 SHALL 接受三个可选顶层字符串：anthropic_prompt_cache 为 disabled、ephemeral_5m 或 ephemeral_1h，默认 disabled；openai_prompt_cache_key 为 omit 或 thread，默认 omit；openai_transport 为 http_sse 或 websocket_auto，默认 http_sse。字段名与枚举值大小写精确匹配；null、未知值、非字符串、重复字段和未知字段 MUST 以安全英文 invalid_configuration 拒绝。三个字段只由 JSON 显式设置，本切片不增加环境变量、CLI 覆盖或模型名推断。

既有 Provider 环境变量合并完成后，非 Anthropic family MUST 拒绝非 disabled 的 anthropic_prompt_cache，非 OpenAI family MUST 拒绝非 omit 的 openai_prompt_cache_key 或非 http_sse 的 openai_transport；无关 family 的缺省值允许。websocket_auto SHALL 表达用户允许尝试连接与严格安全回退，不表示远端支持已验证。配置错误不得在 Provider 网络、Session 创建或后台任务后才被发现。

#### Scenario: Keep environment-only startup unchanged
- **WHEN** 用户仅提供既有 Provider 环境变量
- **THEN** 缓存字段省略、HTTP/SSE 为默认，无新必填配置

#### Scenario: Enable the complete OpenAI path
- **WHEN** 合并后的 family 为 openai，key 为 thread，transport 为 websocket_auto
- **THEN** 配置成功，key 与 transport 独立生效，不自动改变 store=false

#### Scenario: Enable an Anthropic lifetime
- **WHEN** family 为 anthropic，anthropic_prompt_cache 为 ephemeral_1h
- **THEN** 普通与摘要请求使用固定一小时显式策略，OpenAI 字段仍为默认

#### Scenario: Reject a family changed by the environment
- **WHEN** JSON 启用 Anthropic 缓存而环境变量将最终 family 覆盖为 openai
- **THEN** 合并后拒绝非法组合，错误不回显文件、API key 或 URL

#### Scenario: Reject an invalid cache value
- **WHEN** 任一新字段为 null、布尔、未知枚举、大小写别名或重复字段
- **THEN** 返回 invalid_configuration，数据目录与 Provider 请求均未改变

### Requirement: Configure explicit native reasoning settings

JSON SHALL 接受可选字段 `anthropic_thinking`、`anthropic_effort`、`openai_reasoning_effort` 和 `openai_reasoning_summary`。anthropic_thinking MUST 是封闭判别对象：disabled 只允许 type；adaptive 允许 type 及可选 display；enabled 要求 type/budget_tokens 并允许可选 display。budget_tokens MUST 为 1024 至普通有效输出上限减一的整数，其他分支不得携带。display SHALL 仅接受 summarized/omitted；省略时不发字段，disabled 携带 display 必须拒绝，不支持 updates 或隐式补 mode。

anthropic_effort SHALL 仅接受 low/medium/high/xhigh/max；openai_reasoning_effort SHALL 仅接受 none/minimal/low/medium/high/xhigh/max；openai_reasoning_summary SHALL 仅接受 auto/concise/detailed。省略表示不发送对应字段，不等于关闭或某个固定强度。xhigh/max 的 Anthropic effort 与显式 disabled thinking MUST 被拒绝。

字段名、判别值和枚举 MUST 大小写精确匹配；未知、重复、跨分支字段、null、空串、错误类型、非整数、非法 Unicode、尾随内容及溢出 MUST 返回安全英文 invalid_configuration。配置只从既有 JSON 入口读取，不增加环境变量、CLI 推理开关或任意参数透传。

#### Scenario: Configure adaptive thinking
- **WHEN** Anthropic 配置包含 adaptive thinking 和 high effort
- **THEN** 配置成功且不产生 budget_tokens，不按模型名称改写设置

#### Scenario: Validate manual budget boundaries
- **WHEN** Anthropic 普通有效输出上限为 4096，manual budget 分别为 1023、1024、4095、4096
- **THEN** 仅 1024 与 4095 成功，不自动夹取或提高输出上限

#### Scenario: Distinguish omitted and disabled thinking
- **WHEN** 分别省略 anthropic_thinking 与显式设置 disabled
- **THEN** 前者不发送 thinking，后者发送明确 disabled，两者不被归一化为同一 wire

#### Scenario: Reject cross-branch and malformed settings
- **WHEN** adaptive/disabled 对象带 budget_tokens，enabled 缺 budget_tokens，或对象含 null、重复键、未知字段
- **THEN** 返回 invalid_configuration，零 Provider 请求和零 Session 创建

#### Scenario: Reject incompatible disabled effort
- **WHEN** Anthropic 显式 disabled 与 xhigh 或 max effort 同时存在
- **THEN** 配置在资源装配前失败，不静默降低 effort

#### Scenario: Request summarized or omitted thinking explicitly
- **WHEN** adaptive 或 enabled 分支显式设置 display 为 summarized 或 omitted
- **THEN** 合法配置精确保留该值，display 省略时不补默认值；正文是否返回仍由服务端决定

#### Scenario: Reject malformed display before opening resources
- **WHEN** disabled 带 display，或 display 是 updates、null、大小写别名、错误类型或重复字段
- **THEN** 返回 invalid_configuration，零请求与零 Session 创建，不删除 display 后重试

### Requirement: Configure bounded ordinary output independently from compaction

JSON SHALL 接受可选整数 `max_output_tokens`，范围 1..65536；该范围是本地实现边界，不表示远端模型上限。普通 Anthropic 请求 SHALL 映射为 max_tokens，省略时沿用 4096；OpenAI SHALL 映射为 max_output_tokens，省略时继续不发送该字段。不得修改 compaction_output_tokens 或从输出预留反向生成 wire 上限。

普通 manual budget 在普通有效上限内即为合法普通配置；与摘要独立上限不相容时 SHALL 由 context/compaction 在操作预检时拒绝，不将该问题误报为普通启动配置无效，不修改任何配置值。

配置窗口存在且显式 max_output_tokens 时，reserved_output_tokens MUST 大于等于该值。窗口存在且任一新增 Anthropic 推理字段存在时，预留 MUST 覆盖 Anthropic 普通有效输出上限；任一新增 OpenAI 推理字段存在时 MUST 同时显式配置 max_output_tokens 并由预留覆盖。违反时在资源装配前拒绝，不自动修改预留或推断窗口；所有新字段省略时维持原有预算行为。

#### Scenario: Apply an explicit ordinary output cap
- **WHEN** 配置 max_output_tokens 为 16384 且预算组合合法
- **THEN** 两家普通请求使用各自 wire 名称发送 16384，摘要继续使用独立上限

#### Scenario: Reject an insufficient ordinary reserve
- **WHEN** 窗口已配置，max_output_tokens 为 16384 而 reserved_output_tokens 为 8192
- **THEN** 返回 invalid_configuration，不发起请求且不将任一字段自动改成 16384

#### Scenario: Require a known OpenAI cap for configured reasoning with a window
- **WHEN** OpenAI 配置窗口和显式 effort 或 summary，但未配置 max_output_tokens
- **THEN** 启动失败，不能声称已为未知输出上限充分预留

#### Scenario: Preserve existing small-window startup
- **WHEN** 所有新增字段省略且既有小窗口/预留配置合法
- **THEN** 启动和预算判定维持原行为，不因新增固定 Provider 默认上限而失败

#### Scenario: Keep an unconfigured window unknown
- **WHEN** 用户显式配置推理参数但未配置窗口
- **THEN** 允许结构合法配置，不推断容量、不要求窗口外的输出预留、不保证服务器接受

#### Scenario: Keep an ordinary manual configuration usable
- **WHEN** 普通 manual budget 为 8192、上限 16384，摘要默认上限为 4096，其他既有配置约束合法
- **THEN** 普通启动成功，后续摘要必须在本地预检拒绝，不自动扩大摘要额度或使普通启动失败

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

### Requirement: A configuration FIFO must not wait for a writer

Darwin 和 Linux 上，普通启动与离线诊断遇到命名管道时 MUST 无需写端接入即可拒绝，按非普通文件报告 `invalid_configuration`，不得读取其内容、回退到环境或尝试其他文件。类型与权限检查 MUST 仍绑定实际打开的同一句柄。

#### Scenario: Reject a pipe without a peer

- **WHEN** 默认或显式配置路径指向没有写端的 FIFO，即使环境已提供全部基础字段
- **THEN** 两种入口均能在无写端时返回 1，未启动聊天或产生会话。诊断只报告文件检查失败、修复方向和独立的平台说明，生效字段与策略均未检查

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
