# cli/linux-user-install Specification

## Purpose

让普通账号在没有模型配置和系统写权限时，将已验证的 Linux 单文件安装到自己的命令目录。明确目标占用、提交中断和多版本并存的处理方式，保护已有程序和用户数据。

## Requirements

### Requirement: Install the running executable for the invoking user only

Linux amd64 和 arm64 的 `easycode install --user` SHALL 只把当前运行程序安装到本账号经核验的 `$HOME/.local/bin/easycode`。不接受目标、源文件、覆盖、配置、下载和执行选项。不读取标准输入、项目、模型配置、密钥或 Session，不联网、启动其他程序、试运行沙箱或修改 PATH、Shell 配置、宿主安全设置和现有目录权限。仅交付不超过 1 KiB 的固定英文报告，成功写 stdout，失败写 stderr。不能泄漏实际路径、环境值或原始系统错误。

#### Scenario: Install without elevated privileges

- **WHEN** 普通用户从下载目录显式安装，已存在安全的绝对家目录，目标目录缺失
- **THEN** 仅按需创建归本用户的私有目录和独立可执行普通文件。落盘完成且目标身份确认后退出 0，给出固定的用户安装路径写法及该副本的检查命令，明确 Shell 尚未实测。检查命令使用带引号的完整目标写法，不渲染 HOME 原文，也不选用下载副本或裸命令
- **THEN** 安装成功与 Shell 能否运行分别判定。无需管理员、模型、已装隔离组件或 PATH 包含目标目录。其他位置的旧程序、共享工具、系统策略和用户启动文件不变。不提示修改权限或登录配置

#### Scenario: Keep existing files and untrusted destinations intact

- **WHEN** 目标已存在、两个安装并发、目标链含链接或不可信可写组件、HOME 不合格、当前身份有特权或平台不支持
- **THEN** 已有目标不被覆盖、跟随或删除。竞争者至多一个发布成功。除已确认目标与正在运行的程序就是同一个合格文件可返回已安装外，拒绝者退出 1
- **THEN** 不按当前目录或 PATH 寻找替代位置，不自动修复权限，不让目标之外的已有文件发生变化

### Requirement: Publish atomically and report installation uncertainty

安装 SHALL 在实际打开的文件和目录上核验身份、权限及同一挂载下的发布条件。只允许完整内容经同步后一次无覆盖发布。取消先被接纳时不得发布，进入提交后必须判断真实结果。不支持安全发布时 MUST 拒绝。

#### Scenario: Cancel or lose a destination during staging

- **WHEN** 写入中断、目标目录被替换、发布前同步失败或先接纳取消
- **THEN** 无已发布的残缺文件，只回收确认属于自己的暂存对象，不删除替代物或已有目录。清理无法确认时明确报告不确定并退出 1

#### Scenario: Fail after the name becomes visible

- **WHEN** 名称已发布，随后目录同步、最终身份核对或报告交付失败
- **THEN** 退出 1，不能因错误撤销、覆盖、重发或再次安装。能交付时区分提交状态未知与已完成，提示先核对目标。中途断电后的已有目标按原冲突规则处理

#### Scenario: Never change the tested copy after a collision

- **WHEN** 用户的 PATH 已命中手工安装的旧程序，或安装中途目标被其他发布者抢先占用
- **THEN** 仅将确认发布的对象或同一已安装对象报告为成功。签名相同、文件名相同或摘要相同均不等于同一对象。不能按位置自动运行曾占用目标的程序
- **THEN** 快速安装流程在校验、安装、提交确认或报告失败后停止，不接着执行旧版的检查。升级后须用已核验目标重新启动和实测，不共享先前结论

#### Scenario: Keep installation independent of a later check

- **WHEN** 安装已确认，用户随后跳过检查，或该副本的检查明确失败或结果未知
- **THEN** 安装报告始终仅确认目标已经安装并注明 `Shell` 为 `Not checked`。检查退出状态只属于该次检查。安装不被撤销或重新执行，不自动修复系统或调用另一安装
- **THEN** 安装说明提供独立使用同一副本进行配置检查和开始聊天的路径，不要求先通过 Shell 检查，也不保证实际工程验证会成功
