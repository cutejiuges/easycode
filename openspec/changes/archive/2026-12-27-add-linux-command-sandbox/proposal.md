## Why

[近期计划](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件)中的 F01–F09 已交付，Linux 用户可以读代码、修改文件和审阅本轮操作，却无法在同一次对话内批准运行测试并把结果交回模型。F10 可以复用两家 Provider 现有的审批、输出与恢复流程，补齐从修改到验证的最后一步。

## What Changes

- 在具备隔离能力的 Linux amd64、arm64 上，非特权用户可逐次批准前台 `Bash` 或 `exec_command`。审批可审阅完整命令、相对目录、超时、权限和私有输出额度，默认选中 `No`。拒绝、反馈、中断和无交互拒绝沿用原流程。
- 将宿主持久写入限定在本次打开的工作区，运行资源只读，临时目录与用户环境隔离。核对工作目录路径和真实身份，拒绝不明子挂载、私有存储与选中配置暴露。隔离终端、网络和宿主套接字。任何必需限制无法兑现都禁止放行。
- 从受控进程交接开始，将隔离准备和命令运行计入同一超时。停止和放行只能先确认其一，失去启动回执不重发命令。分别确认 Shell 结局、后代终止、双流排空和输出结算。进程结局不确定时阻止后续副作用，独立保存故障保留确定的执行结果。
- 聊天中区分拒绝、启动条件不足、真实非零退出、超时、中断和结果不确定。离线 `doctor` 分别报告命令与 Hook 的构建支持，运行时限制只在已授权的执行路径检查。
- 保持 macOS 既有执行、Hook 和 Git 审阅行为。Linux 命令 Hook 和 `/diff` 保持关闭。不开放后台任务、交互式子进程、联网例外、自动批准或降级执行。

## Capabilities

### New Capabilities

无。两家 Provider 继续共用 `process.exec`。

### Modified Capabilities

- `tool/command-execution` 增加 Linux 的授权与隔离条件、执行许可、超时与进程回收、输出及双协议恢复验收。
- `cli/configuration-doctor` 更新构建矩阵，明确运行权限和命令实际可用性不在离线检查范围。
- `tui/basic-chat` 保证逐次审批可审阅，并按冻结结果提供本地指引，避免把启动或清理问题解释为 Shell 退出码。

## Impact

- `internal/tool/builtin` 实现固定的 Linux 执行策略。`internal/executor/process` 复用唯一计时、观察、终止和等待流程，补齐放行前取消与确认强停的表达。`internal/app` 组合实际来源与私有路径检查，复用 `internal/session/artifact` 和 `internal/config` 的既有打开边界。`internal/tui` 展示既有字段。`cmd/easycode` 沿用早期辅助入口与诊断报告。
- 使用 Go 和已有 `golang.org/x/sys/unix`，不安装特权程序、常驻服务或额外运行时。平台策略影响审批指纹，工具目录、Provider 原生记录、稳定前缀和缓存契约不变。不新增用户选项、模型参数、Runtime 事件、日志种类或历史读取分支。
- 两个目标架构各需原生正向执行和受限环境拒绝证据。用真实本地测试的通过与失败、双协议续写、交互终端及 macOS 回归验收。交叉编译或只观察到拒绝不能证明 F10 可用。技术取舍和证据要求见[设计](design.md)，实施顺序见[任务](tasks.md)。
