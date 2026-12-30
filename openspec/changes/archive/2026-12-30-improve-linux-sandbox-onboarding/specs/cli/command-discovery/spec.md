## MODIFIED Requirements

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
