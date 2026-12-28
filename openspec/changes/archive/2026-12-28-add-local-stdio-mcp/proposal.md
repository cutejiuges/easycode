## Why

[近期计划 F11](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件)希望用户能在日常编程中接入本地文档检索等服务。提案基线的两家 Provider 已共用工具审批、预算和恢复链路。原 MCP 只有占位，目录和历史核验都假定服务工具来自静态注册表。变更接入[本地服务](../../../../internal/extension/mcp/owner_darwin.go)并补足动态工具的调用证据。

## What Changes

- macOS 交互聊天增加 `/mcp`。查看用户和项目声明、审阅真实启动范围、连接、查看工具、勾选共享工具、复核当前模型目标、手动刷新对比变化与断开。打开面板、启动聊天、恢复历史均不自动启动服务。
- 支持受保护的本地程序、常见 `npx` 与 `uvx` 声明，以及用户目录中的 Node.js、Python 脚本。保留常用的 `command`、`args` 配置。包启动声明只解析受支持的形式，不将用户命令直接交给 Shell 或包运行器。
- 首次缺少依赖时，先显示包名、实际工具、来源及下载范围。单独确认后仅宿主能访问指定公共包源。准备进程与常驻服务均禁网。npm 由固定适配器通过本次匿名管道取得受控元数据，uv 使用本次只读 wheel 目录。原生求解器确定依赖，按锁离线安装并核验入口。再次连接优先复用已核验副本，更新需要主动确认。`-y` 不代替授权。
- 连接前审阅实际解释器、服务入口和资料权限。运行期间禁止联网、写入宿主资料或派生其他程序。默认不读取工作区。`readRoot` 只允许为本次连接采集一个相对资料子目录的有限只读快照。服务不直接打开工作区，资料更新需重新连接并审阅。
- 对用户可替换的解释器、准备工具、脚本、依赖和资料，先验证实际对象，再使用本机系统提供的只读卷隔离。准备端和服务端分别持有各自的卷。准备不开放任何监听端口，安装与运行各自只读经校验的制品。隔离不成立时明确停止，不回退到可写目录或开放网络。
- 支持本地 stdio 握手、有界分页发现、工具目录变更通知、真实 `tools/call`、安全数字进度和可验证的退出。按服务隔离故障。依赖准备、服务启动、目录披露和单次工具执行分开授权。本地脚本与有效缓存无需下载确认。
- 每个服务最多发现 256 个工具，用户可单独勾选需要共享的工具。Messages 与 Responses 各自在十项内置工具之后仅追加已选工具，全部服务共用 64 项及每家 256 KiB 的动态上限，超限提示重新选择。Plan 保持七项，headless 保持原十项，无 MCP 时请求与缓存基线不变。动态目录变化可单独定位。
- 调用在输入区展示来源、工具、完整参数和授权范围，默认拒绝。审批、准入、结果和原生输出沿用现有提交次序。清单失效即撤销后续准入，按原连接结算在途调用，区分明确失败、结果无法交付和未知效果。支持有界文本与结构化结果、超长文本保存、Ctrl+O 和 ReadArtifact。服务消失后仍可离线回放，已发送而结局不明的调用绝不重发。
- **BREAKING** 扩展进程内工具与审批封闭联合，增加仅交互使用的 `mcp_call_progress` 数值事件。调整 Session 当前工具事实、保存来源及缓存诊断。只维护唯一当前契约。无历史读取分支、迁移、外部 stream-json 变更或自动启用。
- 不引入远程 MCP 传输、服务联网、私有包源认证、任意安装脚本、Elicitation、资源或提示词浏览、插件贡献、工具 Hook 新目标、自动授权、后台命令或 Subagent。Linux 前台命令已由 F10 在主线独立交付。

## Capabilities

### New Capabilities

- `extension/local-stdio-mcp` [负责配置与信任、受控依赖准备、离线复用、受限启动、协议、发现、失效、调用和回收](specs/extension/local-stdio-mcp/spec.md)。
- `tool/mcp-call` [定义工具命名、Schema 子集、调用身份、输入验证与结果投影](specs/tool/mcp-call/spec.md)。
- `tui/mcp` [定义服务和工具浏览、准备与启动审阅、工具选择与变更复核、逐次批准及焦点恢复](specs/tui/mcp/spec.md)。

### Modified Capabilities

- `tool/invocation-loop` [将固定目录约束限定到内置分区，定义采样快照与独占调度](specs/tool/invocation-loop/spec.md)。
- `tool/approval` [增加 MCP 审批目标、授权来源及失效条件](specs/tool/approval/spec.md)。
- `tool/result-budget` [约束预览、预留、裁剪和结算](specs/tool/result-budget/spec.md)。
- `tool/read-artifact` [按当前线程已提交引用读取 MCP 文本](specs/tool/read-artifact/spec.md)。
- `context/planning` [分开计算内置与动态声明的来源、估算和指纹](specs/context/planning/spec.md)。
- `context/cache-diagnostics` [解释动态分段变化，并校正现有来源数量与实际投影的偏差](specs/context/cache-diagnostics/spec.md)。
- `provider/prompt-caching` [明确工具断点和增量续写失效条件](specs/provider/prompt-caching/spec.md)。
- `provider/anthropic-messages-text` [编译和归并动态结构化工具](specs/provider/anthropic-messages-text/spec.md)。
- `provider/openai-responses-text` [编译显式 strict 的动态 function 与原生配对](specs/provider/openai-responses-text/spec.md)。
- `provider/native-history-persistence` [脱离在线目录核验原生调用和输出](specs/provider/native-history-persistence/spec.md)。
- `runtime/chat-turn` [约束准备和连接的空闲许可，冻结操作目录，处理服务失效、审批抢占与退出](specs/runtime/chat-turn/spec.md)。
- `session/jsonl-store` [保存最小可核验的 MCP 调用证据，拒绝错配](specs/session/jsonl-store/spec.md)。
- `session/resume` [本地补偿缺口，不恢复连接、信任或授权](specs/session/resume/spec.md)。
- `session/output-artifacts` [增加 `mcp_result` 单流及配额和授权约束](specs/session/output-artifacts/spec.md)。
- `tui/input-completion` [保留交互命令与同名 Skill 的独立意图](specs/tui/input-completion/spec.md)。
- `tui/tool-transcript` [展示调用、数值进度、终态和受限历史详情](specs/tui/tool-transcript/spec.md)。

## Impact

- App 按聊天激活实例装配准备与连接资源。已验证包可在用户专用缓存中跨进程复用，内容与启动授权分离。准备使用本机已核验的 Node.js、npm 及其随附的 Arborist，或 Python 与 uv。不能满足隔离和离线安装要求时禁用相应准备操作，不自动安装工具链。Runtime 只持冻结目录与窄执行接口，Provider 和 Session 不依赖在线客户端。使用现有 Go、Sonic、Bubble Tea 与平台能力，不依赖参考工程。Darwin 需验证系统自带的 sandbox-exec 与 diskutil 只读映像能力。只读卷创建有额外时延及临时存储开销，禁止提权或安装辅助服务。
- F11 不改 F10 的 `process.exec`、共享 `process.Owner` / `Handle`、平台命令启动器、Linux 隔离、`doctor` 或命令审批。共同装配点、未归档变更及合流验证见[设计](design.md)。
- 第一阶段已在本机用自制包验证两套禁网准备路径，双回环端口方案因仍可抵达其他本机服务而弃用。尚未接入产品或验证真实公共包源。修订方案待复审。后续实施须用真实受限 stdio 进程、双协议、原生 macOS 终端、故障注入和仓库质量门验收，详见[任务](tasks.md)。
