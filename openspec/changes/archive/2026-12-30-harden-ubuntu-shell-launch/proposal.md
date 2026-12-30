> **已废弃 · 2026-12-30** 日常 Shell 采用发行版 Bubblewrap，见 `integrate-distro-bubblewrap`。独立启动器及其分阶段授权、安装与显式诊断未交付。仅保留[实机证据](verification.md)与原评审记录，规格增量未同步。

## Why

日常 CLI 需要在保留 Ubuntu 默认安全配置的前提下运行受限 Shell。Ubuntu 24.04.4 实机的手装版依赖覆盖整个程序的外部授权，普通账号使用系统 Bubblewrap 的两种隔离探测均在回环配置时被拒绝，当前没有验证通过的默认配置路径。

## What Changes

- **当前停在 P1.2**。保持现有主机不变，暂停原分阶段授权方案。安装、升级、诊断和运行均不新增、激活、替换或撤销宿主安全策略。缺少可证明的内核约束或需要额外授权时停止。发行版受限 Bubblewrap 只作为可行性对照，采用它需另行提案和评审。
- **BREAKING** 受限 Ubuntu 只有在发行版默认启用的保护下，经过同配置隔离验收的完整启动链才能提供 Shell。整程序宽授权、辅助程序存在、软件包附带规则、一次命令成功均不满足准入条件。没有合格路径时拒绝执行，保留普通聊天、文件工具和无需额外授权的 Linux 原生能力。
- 保留启动前逐次审批、执行开始持久化、来源核验、准备权限收缩和唯一放行。用户命令及后代始终受原有离线视图和过滤约束。取消、超时、双流、后台和恢复共用一次执行的清理责任。失败不切换后端、不重试。
- 只管理本产品的文件和准入状态。安装与维护必须能确认生效组合，封闭新请求并排空在途调用。外部策略由发行版管理，安装方无权修补或接管。先复核默认配置能否满足全部条件，再评审实现和交付。
- 保留显式离线 `easycode sandbox check` 的规划。使用与实际命令相同的隔离链，区分已证实可用、明确不可用和证据不足。检查不能授权后续调用。聊天详情提供安全指引。启动、恢复、帮助和 `doctor` 不做动态探测。

## Capabilities

### New Capabilities

- `cli/sandbox-check` — 无需配置、仅运行固定隔离检查，报告有限且可操作的诊断。
- `engineering/ubuntu-shell-installation` — 默认安全配置下的准入、安装一致性、维护排空、停用和回退。

### Modified Capabilities

- `tool/command-execution` — 受限宿主的可信启动、授权收缩、进程交接与清理证据。
- `cli/command-discovery` — 注册诊断入口，区分配置检查、沙箱检查与在线请求。
- `tui/basic-chat` — 仅在已记录的沙箱不可用详情中提示显式诊断。

## Impact

涉及 Linux amd64/arm64、安装与构建、`cmd/easycode`、`internal/tool/builtin`、`internal/executor`、App 装配、TUI、架构守卫与使用和测试文档。预期复用 Go 公开 API、现有 `x/sys/unix` 和命令执行所有者，不引入 cgo、常驻服务或外部沙箱后端。保留 Darwin、其他构建、Linux Hook 与 Git 限制、Provider 工具目录及缓存、Session 事实和大输出契约。与 G29 独立，当前不迁移任何安装，不交付未验证的入口。
