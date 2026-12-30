# engineering/linux-distribution Specification

## Purpose

让 Linux 用户在模型配置和工程访问之前就能选择适合自己的安装方式，验证下载内容的来源，在不改变系统保护或影响其他应用的前提下开始工作。使用同一制品分别验证基础功能和本机 Shell，逐项说明证据及限制。

## Requirements

### Requirement: Deliver verifiable Linux executables through two installation channels

每个正式发布的 Linux amd64 和 arm64 目标 SHALL 提供单文件和 Debian 包，随附独立签名的发布清单。清单须唯一绑定发布版本、源修订、操作系统、架构、文件名、长度与内容摘要。同一目标的包内 CLI 与独立文件 MUST 字节一致。首次执行任何下载程序前须能用独立可信的公钥核验，不能要求运行下载物来验证其自身。

#### Scenario: Verify the selected artifact before use

- **WHEN** 用户按发布说明选择平台和版本，在没有 EasyCode 配置的环境验证单文件或包
- **THEN** 可从既有可信来源核验签名和目标制品，确认发布版本和架构后才执行。验证无需模型、EasyCode 服务或项目凭据
- **THEN** 目标缺失、重复、版本或架构错误、签名不可信、篡改或长度不符均停止，不运行安装或以同站未签名摘要替代来源验证

#### Scenario: Install and remove the system package without changing host policy

- **WHEN** 管理员明确选择通过包管理器安装、升级、移除或清除已核验的系统包
- **THEN** 包仅投放系统持有且普通用户不可写的 `/usr/bin/easycode`、必要包元数据和许可。包内不附带隔离工具，不直接或间接依赖、推荐或建议安装 Bubblewrap、额外策略或管理服务，不以脚本或触发器配置宿主或试运行 CLI
- **THEN** 验收核查包内容、元数据、事务计划和实际变化。路径归属不明或事务涉及共享隔离组件时停止。无论相关组件原来是否存在，安装和移除均不接管其他包、手装目录或用户数据，不使原本缺少的组件成为日常操作的硬依赖

### Requirement: Preserve host protections throughout first use and maintenance

Linux 交付、安装、运行和排障指引 SHALL 保留原有主机权限及共享应用行为。EasyCode、两种安装渠道及其使用说明 MUST NOT 部署、卸载或引导用户加载共享规则、为 CLI 或辅助程序申请特权、调整内核保护、改变用户组、替换系统工具或要求禁用隔离。发现受限时不提供特权修复、无隔离重试或自动切换环境的入口。

#### Scenario: Respect a missing or existing deployment

- **WHEN** 主机没有隔离工具、已有符合条件的部署、策略由其他软件持有，或磁盘文件与生效状态不符
- **THEN** 只复用现有执行链认可的当次条件，缺项或拒绝不触发部署、修复、叠加、替换或清除。软件包安装权限不转交运行中的 CLI。既不宣称系统文件存在即可执行，也不把更换安装位置当作权限修复
- **THEN** 排障说明不指向有共享影响的管理员准备步骤，不要求其他应用改变版本或设置。不自动连接外部主机、传送项目、会话或密钥，不借助额外执行器运行命令

#### Scenario: Detect application regressions that do not affect document saving

- **WHEN** 在有可用基线的 Ubuntu 24.04 桌面分别验收两种安装渠道的初装、使用、升级、重启和卸载
- **THEN** 与同机原始状态比较共享组件、规则文件、实际加载状态、限制开关、权限及其他程序。用 GTK 和 Qt 的代表性 Flatpak 打开、编辑、另存合成文档并重开。还须确认本轮最近文件或等价配置实际写入并由新进程读回
- **THEN** 仅文档保存、窗口正常或文件时间变化不能通过。基线失效须更换样本。出现新增配置丢失、应用回归或系统保护变化时阻断发布。缺少可复核证据不得宣称通过

#### Scenario: Preserve ownership across updates and removal

- **WHEN** 旧版仍在运行、用户切换已核验版本或移除其选定的安装
- **THEN** 指引要求先结束旧进程、核对文件归属，升级后以确认的新副本重新启动和检查。回退只恢复可信旧版，不接管后来出现的其他目标。卸载仅移除本渠道拥有的安装文件，保留手装版本、另一渠道、用户配置、会话及原有共享组件
- **THEN** 验收时复核无残留进程或挂载。宿主独立更新后须重新验证，更新后的成功不得替代原始结果

### Requirement: Qualify basic use independently of local command execution on Ubuntu 24.04

Ubuntu 24.04 SHALL 为首要验收目标。按架构、镜像及更新级别、渠道和已有部署条件披露安装、配置模型后聊天及项目读写、固定检查和真实项目执行结果。使用最终签名候选在独立初始环境验证，基础使用与普通用户免管理员本机 Shell 各自需要证据。共存和保护不变是两项的共同前提。未通过本机执行验收 MUST NOT 宣称 24.04 全功能开箱可用。

#### Scenario: Start with a new user on the default system

- **WHEN** 在全新 24.04 amd64 和 arm64 环境中，普通账号无原有安装、额外授权、模型配置或工程，另以独立快照验证包版
- **THEN** 单文件流程无需管理员、编译器、预装额外隔离工具或修改 PATH。先验签并确认安装，再由用户显式实测该目标。包版单列系统安装权限，以普通账号检查。分别记录实际选路和结果
- **THEN** 受限样本仍能按原有条件配置模型、聊天、读取并逐次批准文件修改。验证命令明确未启动时确认脚本标记为零，已有改动可读回，后续授权操作正常。未知结果不能算作预期拒绝或验收成功，审批拒绝和启动失败不可混淆

#### Scenario: Require direct evidence of administrator-free local Shell

- **WHEN** 计划为某个 Ubuntu 24.04 默认组合声明普通用户从零安装后可直接运行本机 Shell
- **THEN** 在无额外权限、预备操作或系统组件变更的同一宿主和账号，以同一实际安装先通过固定检查，再以双协议真实模型和终端在同一合成项目验证逐次审批、拒批零启动、同意只执行一次、真实退出、隔离范围、禁网、回收与终端恢复。重启和升级后复验
- **THEN** 系统包的安装后结果、既有特例、预先配置的环境、其他主机、模拟服务、交叉构建和独立工具成功不能替代用户安装的证据。若仅基础使用通过，须说明 Shell 取决于已有隔离，不能把基础通过计作本机 Shell 通过

#### Scenario: Preserve independently working environments

- **WHEN** 在已具备发行版受限条件的 Ubuntu 26.04 amd64 和 arm64 或具备独立原生条件的主机上验收
- **THEN** 普通账号以两种渠道分别实测候选并验证项目命令，保留现有系统手装版准入及安全边界。原生路径通过无需补装工具。只声明对应环境的结果，不改变 Ubuntu 24.04 默认组合的结论
