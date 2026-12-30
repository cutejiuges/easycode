## MODIFIED Requirements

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
