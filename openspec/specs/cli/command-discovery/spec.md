# cli/command-discovery Specification

## Purpose

让首次使用 EasyCode 的用户在没有模型配置和会话存储时也能发现已实现的命令，理解交互入口与脚本入口的参数边界，并安全纠正启动用法错误。

## Requirements

### Requirement: Help describes available entry points without startup

根帮助 SHALL 分列离线的 `easycode doctor [--config PATH] [--profile NAME]` 和显式联网、可能计费的 `easycode provider probe [--config PATH] [--profile NAME]`。根和 `resume` 帮助须说明 `--profile NAME` 从所选文件中选择整项配置，优先于 `EASYCODE_PROFILE` 和文件默认项。说明只选用可信文件，原来显式选定文件时须同时传 `--config PATH`。同一 API 前缀的凭据轮换不改变服务匹配，无法区分仅由密钥路由的账号。

根帮助 SHALL 单列 Linux 的 `easycode install --user` 和 `easycode sandbox check`，区分用户目录安装、独立离线执行检查及配置检查。须指出 Linux amd64、arm64 适用范围，不能将其他平台标为支持。

根帮助 SHALL 列出当前可执行的公开子命令、默认交互、一次性文本与 JSON、流式控制、配置路径及版本用法，区分交互选择、精确恢复、按目录继续和离线列表。插件说明 SHALL 准确区分原生插件的 Skill 和受限 Hook 声明与导入格式的 Skill 子集，不承诺自动信任。帮助 MUST NOT 加载配置、发现项目、加载插件、访问会话存储、读取 prompt 或连接服务。

#### Scenario: Discover commands in an empty home

- **WHEN** 用户未配置任何服务，在非终端环境请求根 `-h` 或 `--help`
- **THEN** 退出 0，stderr 展示 `resume`、`sessions list`、`--resume`、`--continue`、`--config` 及默认路径、`--print`、`--json`、`--input-format stream-json` 和 `--version`，stdout 为空，不列私有入口或未实现能力

#### Scenario: Receive scoped help without local resources

- **WHEN** 用户分别请求 `resume --help`、`sessions --help` 和 `sessions list --help`
- **THEN** 各自退出 0，选择器帮助写入 stderr，列表帮助写入 stdout。选择器和根帮助的插件说明一致，离线列表不宣称可用聊天选项

#### Scenario: Discover the two diagnostic paths offline

- **WHEN** 用户在空 HOME 下执行根帮助
- **THEN** 可区分离线检查与可能计费的主动验证，退出 0，帮助仍只写入 stderr，两条诊断路径都未被执行

#### Scenario: Discover profile selection without loading a catalog

- **WHEN** 没有配置文件时分别查看根、恢复选择器和离线列表帮助
- **THEN** 前两者说明命名选择和优先级，列表帮助不列出该选项，均保持原帮助通道

#### Scenario: Discover setup without accepting a probe

- **WHEN** 用户请求根帮助，或对 `install`、`sandbox`、`sandbox check` 之一仅追加 `-h` 或 `--help`
- **THEN** 成功交付后退出 0，根帮助保持原通道，子命令帮助仅写 stdout。说明安装不覆盖已有程序或测试 Shell，建议用刚安装的可信副本的完整路径另行显式检查。检查仅尝试固定离线命令，不能证明实际项目已可执行。两者均无需模型。检查通过不作为配置、聊天或独立文件操作的先决条件，不指引补装共享组件、部署规则或提权。帮助本身不读取 HOME、项目或配置，不创建资源

#### Scenario: Reject unsupported local syntax before any effect

- **WHEN** 原始首参数是 `install` 或 `sandbox`，但除了上述帮助外，余下参数没有精确匹配唯一的 `--user` 或 `check`
- **THEN** 正常交付时只向 stderr 给固定英文用法并退出 2。包括裸命令、混用帮助、额外位置参数、路径、重复选项、`--config`、`--profile`、`--json` 或自定义命令，均不回显、不读 stdin、不访问安装或临时目录
- **THEN** `--print install` 和 `--print "sandbox check"` 保持普通提示语义，配置选项值和恢复目标不被重新分发

#### Scenario: Deliver setup results exactly once

- **WHEN** 合法的两个命令在不支持的平台执行，或任一帮助、用法、结果输出遇到短写、断管或输出受阻时取消
- **THEN** 不支持时给出固定说明并退出 1，不启动子进程。输出失败也退出 1，归还借用的输出资源及其标志，不重发、不换通道、不重复安装或检查

### Requirement: Public command routing inspects only the first argument

CLI SHALL 仅在原始首参数精确匹配已注册子命令时进入相应解析，子命令自行处理余下参数。对仅凭参数和终端条件即可判定的用法错误，CLI MUST 在消费 stdin、加载配置、访问会话或连接服务前拒绝，正常写出诊断时返回 2。stdout 保持空，stderr 只含固定安全英文诊断与对应帮助入口或用法。未知参数、非法选项值、插件目录、控制字节或 prompt 原文 MUST NOT 被回显。一次性输入的内容错误与读取失败遵循 `headless/text-output`，各命令保留既有输出失败及通道隔离规则。

#### Scenario: Reject a misspelling before configuration

- **WHEN** 用户执行 `easycode sesions list` 或 `easycode --config missing.json resume`
- **THEN** 提示查看根帮助并退出 2，不尝试启动聊天、选择器或读取指定文件

#### Scenario: Do not reinterpret data as a subcommand

- **WHEN** 用户输入 `easycode --print resume`、`easycode --json "sessions list"` 或 `easycode --config resume`
- **THEN** 前两者分别进入原有 prompt 解析，末者将 `resume` 当作路径，均不进入子命令

#### Scenario: Preserve a failure to write usage

- **WHEN** `sessions list` 收到越界的 `--limit`，且用法诊断写入失败或短写
- **THEN** 按 `session/list-command` 返回 1，不重试、不改写 stdout、不访问存储

#### Scenario: Interrupt blocked local output

- **WHEN** 在 macOS 或 Linux 上，根命令、选择器或离线列表通过管道或套接字写帮助或用法，对端已关闭，或写入阻塞且进程收到 SIGINT 或 SIGTERM
- **THEN** 写入不可完成时 SHALL 复原借入的描述符标志、释放副本并退出 1，不依赖对端恢复消费，不重发或切换通道。健康的慢读端仍有背压

#### Scenario: Reject a blank resume target

- **WHEN** 除已选帮助或版本外，任一次 `--resume` 显式传入空串或纯空白，包括另有非空 ID 或 `--continue`
- **THEN** SHALL 在诊断正常交付或按隔离规则抑制时按用法错误退出 2，不读输入或配置，不访问会话、不选取最近线程或调用服务

#### Scenario: Keep invalid input private

- **WHEN** 未知选项或非法布尔值含私有字符串、控制序列或路径，或 `resume` 接收到非法插件目录
- **THEN** 用法失败，诊断不含任何原值，亦不打印包含用户输入的动态默认值

### Requirement: Distinguish omitted and explicitly empty configuration paths

除按原规则已选中帮助或版本的路径外，根命令和 `resume` SHALL 仅在省略 `--config` 时选择默认文件。显式空串或仅含空白的路径 MUST 作为参数错误拒绝。多次提供的路径均非空时，仍仅使用最后一次提供的路径。

#### Scenario: Reject a blank selection before reading anything

- **WHEN** 用户执行 `easycode --config=`、`easycode --print --config "" -` 或 `easycode resume --config "  "`
- **THEN** 诊断正常交付或按隔离规则抑制时返回 2，不读取 stdin、默认配置或显式文件，即使已有完整环境变量也不回退

#### Scenario: Keep the last valid explicit selection

- **WHEN** 根命令或 `resume` 收到 `--config missing.json --config selected.json`，其余启动条件合法
- **THEN** 只尝试读取 `selected.json`。若其中任一选项改为空值则整组参数被拒绝

### Requirement: Select a named model profile before startup

根命令的交互、一次性文本、JSON、流式控制、`--resume` 和 `--continue`，以及 `resume`、`doctor`、`provider probe` SHALL 支持一次可选的 `--profile NAME` 或 `--profile=NAME`。名称须遵循 `config/json-file`。除按原规则已选中帮助或版本外，重复、缺值、空值、非法名或保留名 MUST 按用法错误处理。离线 `sessions list` 不接受该选项。

合法名称的查找 SHALL 与环境和文件默认选择共用配置校验。无可选项、名称未命中和生效环境选择非法均按配置错误退出 1，不修改 headless 输出格式。指定配置名 MUST NOT 绕过恢复匹配或授权转移历史。

#### Scenario: Reject invalid names before consuming input

- **WHEN** 执行 `--print --profile= -`、`--json --profile current -`、`resume --profile a --profile a` 或 `sessions list --profile a`
- **THEN** 正常交付用法时退出 2，不回显参数，不读取输入、配置或会话

#### Scenario: Keep selection failures within existing output protocols

- **WHEN** 合法的 `--json` 一次性请求显式选择不存在的项，文件另有可用默认项
- **THEN** 退出 1，stdout 可写时仅产生一条 `invalid_configuration` 错误事件，无配置名、会话或额外诊断行
