## ADDED Requirements

### Requirement: Select a named model profile before startup

根命令的交互、一次性文本、JSON、流式控制、`--resume` 和 `--continue`，以及 `resume`、`doctor`、`provider probe` SHALL 支持一次可选的 `--profile NAME` 或 `--profile=NAME`。名称须遵循 `config/json-file`。除按原规则已选中帮助或版本外，重复、缺值、空值、非法名或保留名 MUST 按用法错误处理。离线 `sessions list` 不接受该选项。

合法名称的查找 SHALL 与环境和文件默认选择共用配置校验。无可选项、名称未命中和生效环境选择非法均按配置错误退出 1，不修改 headless 输出格式。指定配置名 MUST NOT 绕过恢复匹配或授权转移历史。

#### Scenario: Reject invalid names before consuming input

- **WHEN** 执行 `--print --profile= -`、`--json --profile current -`、`resume --profile a --profile a` 或 `sessions list --profile a`
- **THEN** 正常交付用法时退出 2，不回显参数，不读取输入、配置或会话

#### Scenario: Keep selection failures within existing output protocols

- **WHEN** 合法的 `--json` 一次性请求显式选择不存在的项，文件另有可用默认项
- **THEN** 退出 1，stdout 可写时仅产生一条 `invalid_configuration` 错误事件，无配置名、会话或额外诊断行

## MODIFIED Requirements

### Requirement: Help describes available entry points without startup

根帮助 SHALL 分列离线的 `easycode doctor [--config PATH] [--profile NAME]` 和显式联网、可能计费的 `easycode provider probe [--config PATH] [--profile NAME]`。根和 `resume` 帮助须说明 `--profile NAME` 从所选文件中选择整项配置，优先于 `EASYCODE_PROFILE` 和文件默认项。说明只选用可信文件，原来显式选定文件时须同时传 `--config PATH`。同一 API 前缀的凭据轮换不改变服务匹配，无法区分仅由密钥路由的账号。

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
