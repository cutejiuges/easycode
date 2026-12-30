## Why

希望像 Claude Code 和 Codex 一样使用系统 Bubblewrap 运行受限命令，避免为 Ubuntu 另做启动器和授权流程。实测 26.04.1 arm64 的默认策略可以支持发行版工具完成一次固定 Shell 调用，24.04.4 amd64 实机在隔离准备阶段被拒绝，需要分别说明可用范围。

## What Changes

- 以两份参考工程开启沙箱后的效果为目标，交互优先对齐 Claude Code。由系统工具准备隔离，EasyCode 沿用已有审批、命令生命周期和结果处理，不叠加其他隔离层。
- 覆盖 Ubuntu 24.04 与 26.04。区分镜像是否预装工具、已有策略下固定命令能否运行、日常调用还有哪些差异。已有拒绝足以得出该组合的结论，不调整参数逐个重试。
- 不改宿主默认安全配置，不借用手装 CLI 的授权，不放宽实际访问范围。去掉专用授权链、安装维护协议、额外诊断入口、随包副本、无沙箱重试和特殊挂载兼容等工作。超出既有边界的环境明确不支持。
- 只列出最小接入方案和仍需复用现有测试确认的行为。没有确认的条件不计为支持，不为缺口扩展产品能力。

## Capabilities

### New Capabilities

- `engineering/distro-bubblewrap-evaluation` — 用可复核的少量证据判定发行版默认隔离条件及参考行为的适用范围。

### Modified Capabilities

无。沿用 `tool/command-execution`、`tool/approval`、`tui/background-commands` 与 `engineering/test-execution` 的已生效契约。

## Impact

仅形成独立评估及接入建议。无新运行时依赖、跨包接口、命令、安装脚本或默认测试任务。原生 Linux、Darwin、Provider、缓存、会话和 TUI 均未改动。与 `harden-ubuntu-shell-launch` 独立，不沿用其中尚未实施的要求或改变其状态。实际接入另行评审。
