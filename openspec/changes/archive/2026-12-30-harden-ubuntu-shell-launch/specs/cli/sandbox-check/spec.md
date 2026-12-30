## Purpose

为日常使用 EasyCode 的用户提供不依赖模型服务和当前工程的 Linux 命令隔离实测，区分构建支持、安装可信度与实际可执行性，并在检查失败时给出安全、可复核的下一步。

## ADDED Requirements

### Requirement: An explicit check has a fixed offline scope

只有原始首参数为 `sandbox`、余下参数精确为 `check` 时，CLI SHALL 启动一次本地检查。`sandbox` 和 `sandbox check` 均接受单独的 `-h` 或 `--help`。除帮助外的其他组合 MUST 在读取 stdin、配置、工作区或创建资源前以固定英文用法拒绝。配置检查、启动聊天、恢复、界面渲染、普通工具调用和帮助 MUST NOT 隐式执行检查。

检查 SHALL 先核验本安装实际使用的 Linux 隔离链是否满足准入条件，满足时在独立私有空目录内通过同一条链仅执行固定的非交互 `/bin/sh -c /bin/true`。不得读取用户工程内容、用户配置、插件、Session、API 凭据或模型输入，不接受自定义命令、路径、环境透传、目标、超时或策略。检查不联网，不授予工具调用权限，不改变任何宿主策略，无权替用户批准下一次执行。

检查 MUST NOT 激活额外配置、使用外部授权、降低隔离要求或在失败后改测另一执行路径。报告不得建议用户修改宿主安全配置。检查结果不能替代后续检查、日常调用或安装验收的独立核验。

#### Scenario: Run without a configured provider or session

- **WHEN** 普通用户从含不可信文件及同名程序的目录执行 `easycode sandbox check`，无 TTY、无可用配置，stdin 仍打开
- **THEN** 检查不等待读取，不发现或写入该工程，不信任 PATH 或环境指定的程序、配置及临时根。在具备条件的系统上固定命令只执行一次，私有目录随清理移除，不生成会话或产物

#### Scenario: Keep concurrent checks isolated during maintenance

- **WHEN** 两次检查与普通命令交错执行，期间出现取消、临时目录身份变化或安装停用
- **THEN** 每次仅持有本次资源，不能读取、移除或确认另一次检查的目录。受管检查与命令共享同一准入和排空规则，禁止以诊断名义使用停用的组件
- **THEN** 无法安全移除本次目录时不触碰替代对象，报告 `Unknown` 并退出 1

#### Scenario: Reject an attempt to change the check

- **WHEN** 只有 `sandbox`、子命令拼错，或追加命令文本、`--config`、`--profile`、`--json`、路径或混合帮助
- **THEN** 退出 2，正常写出时仅 stderr 显示固定用法，不回显任何输入，不启动进程或访问本地资源

#### Scenario: Keep diagnostics separate from approvals

- **WHEN** 一次检查成功后，用户启动 `doctor`、恢复聊天、拒绝命令，或无交互请求命令
- **THEN** 不再检查，`doctor` 只报告构建能力。拒绝和无批准的调用不会启动命令。下一次批准仍须独立验证本次实际工作区与安装

### Requirement: Report only demonstrated isolation and cleanup

检查 SHALL 输出有界英文报告，含本次状态、固定原因、最后可证实的阶段和安全建议。仅在证明本次准备、受限执行、真实退出 0、进程及 I/O 清理和临时资源移除后，才可报告 `Available` 并退出 0。明确缺少支持或已知条件不满足为 `Unavailable`，证据不足、超时、中断或清理不确定为 `Unknown`，两者均退出 1。不得将探测结论缓存为权限，或宣称特定工作区和未来命令必定可用。

#### Scenario: Distinguish a known block from an unexplained failure

- **WHEN** 构建或平台不支持此检查、调用者具有特权、配套文件缺失、策略不符合或内核明确拒绝准备
- **THEN** 确证时分类为 `Unavailable` 并指出检查范围，非 Linux 不启动命令且不推断该平台的 Shell 不可用。仅有权限错误不能归因到某条 AppArmor 规则，缺乏结论时给出 `Unknown`
- **THEN** 不显示原始错误、命令输出、路径、标签、PID、凭据、环境、底层日志或绕过隔离的指令

#### Scenario: Do not infer support from another probe or a packaged profile

- **WHEN** 固定测试曾通过，或同机存在系统隔离工具和规则文件，但本次检查仅能确认所需保护未启用，或生效条件无法核实
- **THEN** 两种情况均不启动固定命令或外部替代探测。已确认缺少必要保护且清理完成时报告 `Unavailable`，无法核实时报告 `Unknown`，均退出 1
- **THEN** 仅有一段权限错误或辅助程序的退出码不足以断定某条规则缺失，不输出原始诊断或调整系统限制的指令

#### Scenario: Never turn partial evidence into availability

- **WHEN** 身份与策略核验耗尽预算，或先得到真实退出 0 或明确拒绝，随后发生清理证据缺失、超时或确认冲突
- **THEN** 从合法检查开始只用一份 3 秒预算，涵盖安装验证、准备、运行和成功判断。到期不得启动后续阶段或复用之前的成功状态
- **THEN** 清理不确定、超时、中断或矛盾优先于成功与已知不可用。能交付报告时仅给出 `Unknown`、最后证实阶段及安全原因，退出 1

#### Scenario: Bound a stalled check and preserve output discipline

- **WHEN** 启动或执行停滞达到 3 秒的检查预算、收到中断、丢失确认或临时目录清理失败
- **THEN** 停止继续放行，取消已启动的工作，等待唯一所有者完成回收，不重启，不承诺阻塞系统调用能在预算内返回。报告能够送达时为 `Unknown`，退出 1
- **THEN** 正常报告仅写 stdout。帮助、报告和用法遇到短写、断管或输出受阻时中断，退出 1，恢复借用句柄，不切换通道或重发
