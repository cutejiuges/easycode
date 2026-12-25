## Why

用户需要在创建会话或向自定义服务发送内容之前，确认采用了哪份配置、哪些字段被环境变量覆盖，以及本机有哪些执行限制。启动时的首条报错无法同时回答这些问题。

## What Changes

- 在 F01a 的首参数路由和帮助中加入 `easycode doctor [--config PATH]`。无须终端，提供离线文本报告、明确的退出码及安全修复建议。报告写入支持管道取消。
- 普通启动与诊断共用安全打开路径。在 Darwin 和 Linux 上，配置指向没有写端的命名管道时也能及时拒绝。
- 从一次加载中保留来源和已核实的结论。区分文件结构、独立预算约束、基础字段和策略失败，未检查项明确标出，被拒绝的文件不贡献配置字段。
- 展示当前构建支持的安全文件打开、会话存储、工作区文件工具、前台命令和 Hook 执行范围，区分平台支持与实际可用性。
- 密钥仅披露存在状态与来源。禁止发请求、创建会话、扫描项目、启动进程、自动修复或修改配置。在线探测另列 F02。

## Capabilities

### New Capabilities

- `cli/configuration-doctor` 规定命令、离线报告、平台说明、输出边界及退出语义。

### Modified Capabilities

- `config/json-file` 规定普通加载和诊断共同遵循的特殊文件拒绝规则、来源及失败时可披露的信息。

## Impact

依赖 F01a `improve-cli-discovery-and-startup-errors`。`internal/config` 保有加载与校验职责，现有平台适配提供自身编译支持事实，`internal/app` 组合说明，`cmd/easycode` 处理命令与展示。更新命令帮助、使用文档和必要回归。无配置 schema、Provider 请求、Session、headless 事件或第三方依赖变更。
