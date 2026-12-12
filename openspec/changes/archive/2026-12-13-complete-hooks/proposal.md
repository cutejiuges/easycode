## Why

EasyCode 的八类同步命令 Hook 已能保护输入、工具、压缩与完成，但预检、信任、披露和恢复规则分散，后台检查也没有不改写历史的交付路径。团队需要在真正询问权限时做决定，并让耗时检查在后续模型请求中提供线索。

## What Changes

- 先重制已有八类事件。统一封闭能力定义、操作快照、执行预检、预算和执行证据，保留按事件区分的授权顺序、参数串行改写、提交与恢复语义。
- 重做 `/hooks` 的事件、匹配范围、声明和运行详情，支持空闲预审、重置、会话停用及手动原子重载。仅显式本地 EasyCode 插件可贡献受限命令声明。
- 增加 `PermissionRequest` 和 `SessionEnd`。只有用户级、受信且另获委托的同步审批声明可以批准当前 Patch 或 Write 候选一次。Exec 逐次人审，强制人审优先，项目和插件不得代批。
- 增加 `Notification`、`StopFailure`、`Interrupt`、`PreModelRequest`、`PostModelRequest`。交付十五类事件。两参考工程共有的十一类中覆盖九类，子代理启动与停止随 P7 真实子线程补齐。六种新增纯观察只在当前实例展示运行状态和安全诊断，不写 Session，避免退役或空闲提醒改变最近会话排序。
- 扩展 `PreToolUse` 和 `UserPromptSubmit` 的显式模型上下文。除会话结束外允许异步观察，五类事件可经授权交付异步反馈。后台结果不能控制原操作、改写历史或主动唤醒空闲会话。空闲时仍及时结算，错过有效窗口的检查不补跑。
- **BREAKING** 扩充唯一当前的运行时、审批、需持久化的 Hook 运行证据、激活归属、原生增量和 Session 记录契约，替换相应当前 fixture。拒绝不符合当前结构的旧开发数据，不增加格式版本、双读或迁移。外部 headless 协议保持原样。

## Capabilities

### New Capabilities

- `extension/permission-request-hooks` 定义最终候选审批、委托边界和冲突规则。
- `extension/async-hooks` 定义后台任务、取消、异步上下文及有界续轮。
- `extension/lifecycle-hooks` 定义基于实际交互的等待通知、按来源区分的失败、中断和会话结束。
- `extension/model-request-hooks` 定义普通采样与压缩的请求观察。

### Modified Capabilities

- `architecture/single-current-contract`、`extension/command-hooks` 统一事件、执行、信任和来源快照的当前契约。
- `extension/local-plugins`、`tui/plugins`、`tui/hooks` 增加插件来源、审查、启停、重载及后台结果展示。
- `extension/pre-tool-use-input-rewrite`、`extension/user-prompt-submit-hooks` 扩展权限表达与授权反馈。
- `extension/post-tool-use`、`extension/post-tool-use-failure`、`extension/stop-hooks` 分离同步决定与异步观察。
- `extension/pre-compact-hooks`、`extension/post-compact-hooks`、`extension/session-start-context` 区分原有提交顺序与后台触发。
- `tool/approval`、`tool/file-patch`、`tool/command-execution` 明确工具审批来源、实际弹窗和强制人审。
- `tool/invocation-loop`、`tool/result-budget` 界定同步屏障、票据结算和迟到结果。
- `runtime/input-control`、`runtime/chat-turn`、`runtime/conversational-input` 约束审批、交接、上下文消费及回合收口。
- `session/jsonl-store`、`session/resume`、`session/branch` 更新有序提交、离线结算、精确切点与实例隔离。
- `provider/native-history-persistence`、`provider/history-projection`、`provider/transcript-projection` 验证原生交付、单向语义投影及主线和详情的展示顺序。

## Impact

影响 domain、protocol、extension、runtime、tool、session、provider、app 与 TUI。复用现有进程 owner、Darwin 只读禁网沙箱、单 writer 和双 Provider 编译链。没有新增模型工具、远端服务或对参考工程的构建依赖。实施时同步架构、能力大纲、Roadmap、踩坑记录与用户说明。MCP、子代理、外部通知、文件监听、非命令处理器、自动唤醒与真实结果替换仅记录缺口。
