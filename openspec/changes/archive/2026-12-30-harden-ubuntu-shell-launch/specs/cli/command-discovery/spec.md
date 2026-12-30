## MODIFIED Requirements

### Requirement: Help describes available entry points without startup

根帮助 SHALL 分列离线的 `easycode doctor [--config PATH] [--profile NAME]`、无需配置且会实际启动固定 Linux 隔离检查的 `easycode sandbox check` 和显式联网、可能计费的 `easycode provider probe [--config PATH] [--profile NAME]`。根和 `resume` 帮助须说明 `--profile NAME` 从所选文件中选择整项配置，优先于 `EASYCODE_PROFILE` 和文件默认项。说明只选用可信文件，原来显式选定文件时须同时传 `--config PATH`。同一 API 前缀的凭据轮换不改变服务匹配，无法区分仅由密钥路由的账号。

根帮助 SHALL 列出当前可执行的公开子命令、默认交互、一次性文本与 JSON、流式控制、配置路径及版本用法，区分交互选择、精确恢复、按目录继续和离线列表。插件说明 SHALL 准确区分原生插件的 Skill 和受限 Hook 声明与导入格式的 Skill 子集，不承诺自动信任。帮助 MUST NOT 加载配置、发现项目、加载插件、访问会话存储、读取 prompt 或连接服务。

#### Scenario: Discover commands in an empty home

- **WHEN** 用户未配置任何服务，在非终端环境请求根 `-h` 或 `--help`
- **THEN** 退出 0，stderr 展示 `resume`、`sessions list`、`--resume`、`--continue`、`--config` 及默认路径、`--print`、`--json`、`--input-format stream-json` 和 `--version`，stdout 为空，不列私有入口或未实现能力

#### Scenario: Receive scoped help without local resources

- **WHEN** 用户分别请求 `resume --help`、`sessions --help` 和 `sessions list --help`
- **THEN** 各自退出 0，选择器帮助写入 stderr，列表帮助写入 stdout。选择器和根帮助的插件说明一致，离线列表不宣称可用聊天选项

#### Scenario: Discover the two diagnostic paths offline

- **WHEN** 用户在空 HOME 下执行根帮助
- **THEN** 可区分只检查配置与构建支持的 `doctor` 和可能计费的 `provider probe`。退出 0，帮助仍只写入 stderr，两条诊断路径都未被执行

#### Scenario: Discover profile selection without loading a catalog

- **WHEN** 没有配置文件时分别查看根、恢复选择器和离线列表帮助
- **THEN** 前两者说明命名选择和优先级，列表帮助不列出该选项，均保持原帮助通道

#### Scenario: Discover the fixed sandbox check without running it

- **WHEN** 用户在空 HOME 下查看根帮助
- **THEN** 在配置检查和在线验证之外，另列尝试真实本地隔离的 `sandbox check`，未执行任何诊断

#### Scenario: Read scoped sandbox help

- **WHEN** 用户在没有配置和 TTY 的环境执行 `easycode sandbox --help` 或 `easycode sandbox check -h`
- **THEN** stdout 给出固定英文说明，指出检查仅用于 Linux、会尝试运行固定命令、不联网且不验证当前工程。退出 0，stderr 为空，不创建临时目录或子进程

#### Scenario: Preserve sandbox words in existing inputs

- **WHEN** 用户执行 `easycode --print sandbox`、`easycode --json "sandbox check"` 或传入 `--config sandbox`
- **THEN** 前两者仍按原输入解析，最后一项的值仍为文件路径，不调用探测
