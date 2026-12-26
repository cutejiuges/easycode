## MODIFIED Requirements

### Requirement: Help describes available entry points without startup

根帮助 SHALL 分列离线的 `easycode doctor [--config PATH]` 和显式联网、可能计费的 `easycode provider probe [--config PATH]`。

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
