# cli/configuration-doctor Specification

## Purpose

帮助用户在任何模型请求或会话创建之前，用一条离线命令检查所选配置与本机构建支持范围，定位首个可修复的问题，并安全地分享不含配置原值的检查结论。

## Requirements

### Requirement: Doctor is an explicitly local command

系统 SHALL 在根帮助列出 `easycode doctor [--config PATH] [--profile NAME]`。只有原始首参数精确为 `doctor` 时才启动本地解析。命令 SHALL 接受各至多一次的 `--config PATH` 与 `--profile NAME`，可分离或用 `=` 连接，顺序不限，分离值不得以 `-` 开头。路径非空且非纯空白，名称须符合 `config/json-file`。也可单独使用 `-h` 或 `--help`。帮助向 stdout 说明命名选择优先级和单目标环境覆盖，返回 0，不读配置。未知选项、聊天选项、空值、缺值、重复选项、非法名称、混用帮助和选择选项或多余位置参数 SHALL 只给出安全英文用法，退出 2，在解析失败时不读取配置。

#### Scenario: Discover an offline check

- **WHEN** 用户在没有 TTY 或 HOME 的环境中执行 `easycode doctor --help`
- **THEN** 输出离线范围、配置选择与退出码并成功退出，既不解析路径也不访问存储

#### Scenario: Reject incompatible input without touching the path

- **WHEN** 用户执行 `doctor --json`、`doctor --config=`、`doctor --config a --config b`、`doctor --config --print` 或 `doctor foo`
- **THEN** 退出 2，stderr 给出固定用法，stdout 为空，不回显原值，不进入普通启动。与根命令一样拒绝显式空路径，诊断另限单个路径，不从多个非空值中择一

#### Scenario: Keep existing prompt behavior

- **WHEN** 用户执行 `easycode --print doctor` 或 `easycode --json doctor`
- **THEN** 保留单次 prompt 和 stdin 语义，不生成诊断报告

#### Scenario: Keep profile syntax distinct from lookup

- **WHEN** 用户分别执行 `doctor --profile=current` 和 `doctor --profile work --config file`，后者的有效文件中没有 `work`
- **THEN** 前者只报告用法并退出 2，后者报告配置选择失败并退出 1，两个通道都不回显名称或路径

### Requirement: Report only what the offline check established

有效配置报告末尾 SHALL 静态提示可另行执行 `easycode provider probe [--config PATH] [--profile NAME]`，注明需沿用相同文件和目标选择、会联网且可能计费。不代入实际路径或名称，不自动执行，不将建议列为已检查项。

命令 SHALL 向 stdout 输出有界英文文本，依次说明离线范围、文件选择、目标选择来源、四项基础字段来源及状态、已核实的 Provider 与协议、传输及缓存策略、推理及输出设置、上下文预算、自动压缩可用性与平台能力。命名项须标明单目标逐字段覆盖不适用，区分文件凭据与专用环境引用，不显示配置名、引用变量名、URL、模型原文、密钥及其摘要。修复建议须适用当前配置形式。命名文件权限不合格时只提示收紧文件权限，不建议通过全局密钥绕过。协议或地址失败时引用值尚未读取，状态必须为 `not checked`。未核实部分 MUST 明示 `not checked`。配置有效时返回 0。配置失败时保留已核实结果，stderr 给出首个安全 `invalid_configuration` 原因和修复建议并返回 1。输出写入失败或短写 SHALL 返回 1，不重发报告。

#### Scenario: Explain effective policy without claiming connectivity

- **WHEN** 用户用合法 OpenAI 配置选择 `websocket_auto`，或使用合法 Anthropic 配置
- **THEN** 分别展示 Responses 及所配置的传输策略，或 Messages 及其 HTTP/SSE 路径。明确未测试连接、鉴权、模型和服务能力，不声称实际使用了 WebSocket、命中缓存或工具可执行

#### Scenario: Separate an optional limit from a broken budget

- **WHEN** 其余配置有效，未配置窗口且未显式开启自动压缩，或窗口不足以容纳默认摘要预留
- **THEN** 返回 0，分别展示窗口未配置或摘要预留不足，不推测模型上限。显式启用自动压缩却缺少窗口时则报告配置错误并返回 1

#### Scenario: Show configured limits

- **WHEN** 用户配置合法窗口、输出预留、安全余量和显式关闭的自动压缩
- **THEN** 展示窗口、两项预留、有效输入上限、普通输出与独立摘要输出上限及关闭状态，不将未指定的普通输出上限打印为零

#### Scenario: Preserve a useful partial result

- **WHEN** 文件已通过检查，非空环境变量覆盖模型，最终 Provider 有效但基础 URL 无效
- **THEN** 显示文件已加载、模型来源为环境覆盖、Provider 及对应协议、URL 检查失败。密钥与模型仍可标来源，未校验的项目与后续策略注明 `not checked`。报告保留平台说明，stderr 指明应修复的字段，退出 1

#### Scenario: Separate a rejected file from a policy conflict

- **WHEN** 配置文件本身缺少显式自动压缩所需的窗口，或文件合法但环境覆盖后的 Provider 与推理选项冲突
- **THEN** 前者报告文件约束失败且不展示字段来源，后者保留已验证的基础项与来源并指出推理策略失败。两者均给出相应修复方向，构建支持说明仍可见

#### Scenario: Stop on a failed report write

- **WHEN** 帮助、报告或诊断写入失败或短写
- **THEN** 退出 1，不重发内容、不切换输出通道补发报告、不启动聊天

#### Scenario: Close or cancel a real pipe

- **WHEN** macOS 或 Linux 上，帮助、报告或诊断的标准管道失去读端，或在写入受阻期间收到 SIGINT 或 SIGTERM
- **THEN** 无法交付时 SHALL 退出 1，归还描述符及原阻塞标志，不用等待对端恢复，不重发或改道。未取消的正常慢写不设额外超时

#### Scenario: Suggest an explicit next step after offline success

- **WHEN** 用户以显式路径运行 `doctor` 且配置有效
- **THEN** 报告保留未验证远端的说明，并提示使用相同配置主动检查。路径原值不可见，服务端观察到零次连接，退出 0

#### Scenario: Avoid recommending a rejected configuration

- **WHEN** 所选配置无效
- **THEN** 只提示修正首个错误，不引导用户用当前无效配置发送请求

#### Scenario: Keep file and credential stages independent

- **WHEN** 仅含密钥引用的命名文件权限为 `0644`，收紧权限后发现所选项地址非法
- **THEN** 两次检查分别提示文件权限和地址问题，均不读取引用、不建议设置全局密钥。首次不推断有效选择，第二次不宣称密钥缺失或已验证

#### Scenario: Explain the selected profile without disclosing it

- **WHEN** 环境选择的命名项通过专用变量取得密钥，四个单目标环境变量也已设置
- **THEN** 报告环境选择、文件中的服务与模型来源、专用引用凭据存在及单目标覆盖不适用。建议沿用相同选择，零网络请求

#### Scenario: Report missing referenced credentials without recommending a global override

- **WHEN** 指定项引用的变量缺失，全局密钥已设置
- **THEN** 显示凭据检查失败，提示检查配置中的引用，后续检查标为 `not checked`，不建议改用全局密钥或立即探测

### Requirement: Diagnostic scope is bounded by the selected configuration

离线诊断 SHALL 只读取选择配置所需的路径、HOME、目标文件和适用的配置环境。命名选择只允许按需读取选择变量及选中项声明的专用密钥变量，不枚举环境或检查其他目标的凭据。命令 MUST NOT 通过 stdin 取值、请求网络、发现项目或扩展、调用 Hook、启动进程、试运行沙箱、创建或修复文件、访问 Session 或 Catalog。命令 SHALL 分别披露安全配置打开、完整本地会话存储、工作区文件操作、前台命令沙箱和 Hook 进程的构建支持情况。`Command sandbox` 和 `Hook process` MUST 独立取值，始终标明 `Build support only. Permissions and execution not tested.`。缺少可选执行能力只产生说明，不改变合法配置的成功结论。具备 Linux 命令适配的构建 SHALL 在已有平台说明中给出静态的 `easycode sandbox check` 提示，注明为另行显式执行的离线检查。

#### Scenario: Distinguish compiled support from tested availability

- **WHEN** 在 macOS 或 Linux 上对合法配置运行检查
- **THEN** 两者均报告支持安全配置、会话与工作区文件路径。macOS 显示具备命令和 Hook 适配。Linux amd64 和 arm64 构建显示具备前台命令适配、缺少 Hook 进程适配。其他未包含命令适配的 Linux 构建仍显示两者不支持。均不承诺本机权限或运行可用性，目录内容保持不变

#### Scenario: Fail closed on unsupported secure opening

- **WHEN** 当前构建无法安全打开配置文件，即使环境中基础字段全部存在
- **THEN** 说明不支持该文件访问路径并返回 1，不将其视作默认文件缺失，不尝试不安全读取

#### Scenario: Keep offline support independent from Linux runtime permissions

- **WHEN** 同一支持前台命令的 Linux 构建分别在允许隔离、禁止隔离和不满足命令身份条件的环境中检查同一份有效配置
- **THEN** 各次检查均返回 0，显示命令 `supported`、Hook `unsupported`，明确未测试运行权限。不得读取命名空间、挂载、内核开关或进程信息来猜测支持程度，未创建子进程或尝试建立沙箱

#### Scenario: Keep platform information on a configuration failure

- **WHEN** Linux 构建检查无效配置
- **THEN** 仍分别显示命令与 Hook 的真实构建支持，保留首个配置错误、后续未检查状态和退出码 1，不把平台限制归因于配置，也不泄漏文件路径或环境值

#### Scenario: Keep support independent from an earlier refusal

- **WHEN** 本机刚有一次获准的命令因沙箱不可用而被拒绝，随后用户执行离线检查
- **THEN** 单独的构建报告不读取历史结果，不建议提权、关闭隔离或启用 Hook。检查不会再次执行命令或改变后续审批

#### Scenario: Keep the Linux hint independent of model setup

- **WHEN** 支持 Linux 命令的构建分别检查有效配置和配置错误
- **THEN** 可见同一静态检查入口，提示另用同一份可信程序检查，不带模型选择或用户路径。仅检查本次配置，不要求先通过 Shell 实测。不得搜索其他安装、读取历史实测、推断具体主机缺项，或建议安装工具、加载规则及提升权限。实际安装、权限和命令仍未测试。原结论、退出码、配置错误和联网探测提示条件不变，其他构建不声称可实测
