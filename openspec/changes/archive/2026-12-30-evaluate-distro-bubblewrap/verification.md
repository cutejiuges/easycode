# 发行版 Bubblewrap 验收结论

**仅建议对 Ubuntu 26.04.1 arm64 配备发行版工具的组合，另行评审 Linux 准备步骤。** 评估阶段只验证了固定命令，未改动 CLI、安装和宿主策略。后续日常 Shell 的覆盖范围见[独立接入验收](../2026-12-30-integrate-distro-bubblewrap/verification.md)。

## 发行环境复核

复用 [2026-12-29 对照记录](design.md#默认环境对照)中的内核、AppArmor 版本和开关。各次执行均由普通账号发起，初始 `unconfined`、有效能力为空，宿主 `true` 对照成功。未借用手装 CLI 的授权。

| Ubuntu 与内核 | 发行版工具 | 结论 |
| --- | --- | --- |
| 24.04.4 amd64 实机，`7.0.0-44` | `0.9.0-1ubuntu0.3` | 回环配置被拒绝，停止该组合。 |
| 24.04.5 arm64 最小镜像，`6.8.0-155` | 缺失 | 未补装，能否启动未知。 |
| 26.04.1 arm64 原镜像，`7.0.0-48` | 缺失 | 已加载两条相关强制策略，仍缺可执行程序。 |
| 同一镜像的一次性写层 | `0.11.1-1ubuntu0.3` | 只增加发行版工具，固定命令通过。 |

[24.04 额外包](https://packages.ubuntu.com/noble-updates/all/apparmor-profiles/filelist)与 [26.04 基础包](https://packages.ubuntu.com/uk/resolute/arm64/apparmor/filelist)的规则位置与实测相符。两台客户机均有未定位的启动服务失败提示，已核对 AppArmor 活跃、目标检查结束且正常关机。前后可见保护状态一致，临时写层、镜像和工作目录已清理。26.04 amd64、其他版本组合均未判定。

## 一次调用的证据

两组固定对照请求相同的隔离条件。用目录描述符绑定私有空工作区和只读程序、库目录，隔离用户、挂载、进程、IPC、UTS 和网络，清空环境后设置私有 HOME 等必要值。预定目标为非登录 `/bin/sh`，输入为空，核对 cwd 为 `/workspace`、HOME 为 `/tmp/home` 且 `/proc`、`/etc` 不可见，再执行 `/bin/true` 并打印 `verified`。两次等待均在 3 秒内结束。

- 24.04 实机收到 `child-pid` 和部分命名空间信息，随后回环配置返回 EPERM。无标记、无 `exit-code`，外层退出 1。确认准备失败，无 Shell 退出码，无法据此定位具体拒绝规则。
- 26.04 写层收到初始事件、预期标记和 `exit-code=0`，独立等待外层退出 0。三项结果相符，仅证明该固定命令完成。

按 [Bubblewrap 状态协议](https://manpages.debian.org/unstable/bubblewrap/bwrap.1.en.html)及[发行源码顺序](design.md#2-有差异就收窄支持范围)，首条事件只表明子进程已创建。对照未出现需要重新采样的版本或证据变化，本次未重复运行。

## 最小接入判断

核对[两份参考源码](design.md#参考工程怎么做)后，建议沿用 Claude Code 的系统工具调用和简短提示，采用 Codex 的受信程序选择、描述符固定来源和内层复核。只评审 [Linux 启动入口](../../../../internal/tool/builtin/sandbox_launch_linux.go)到[现有监督入口](../../../../internal/tool/builtin/sandbox_init_linux.go)之间的准备步骤，保留[命令契约](../../../specs/tool/command-execution/spec.md)。直接替换有三处障碍。

1. **启动与监督**。`Cloneflags` 在执行文件运行前就创建六类命名空间，单换程序仍需调用方先获准。建议由系统工具一次创建视图，参照 Codex `linux-sandbox/src/launcher.rs` 的 `exec_bwrap` 使用 [`--as-pid-1`](https://manpages.debian.org/unstable/bubblewrap/bwrap.1.en.html)，让已有监督入口负责回收 Shell。外层 pidfd 指向工具，无法单独证明内层身份和后代回收。固定对照未验证此交接。
2. **工作区**。复用 [`linuxGrant`](../../../../internal/tool/builtin/sandbox_sources_linux.go) 的已打开对象、来源和私有存储检查，切换后核对最终对象与相对 cwd，放行前复核。系统工具递归绑定，现有 [`OpenTree`](../../../../internal/tool/builtin/sandbox_mount_linux.go) 非递归。即使根目录设备号和 inode 相同，也无法单凭它们排除检查后出现的子挂载。替换、越界或意外子挂载须在放行前拒绝。可靠区分能力未证实，普通工作区也暂未通过。
3. **内层入口与权限**。[当前入口](../../../../internal/tool/builtin/exec.go)使用 `/proc/self/exe`，握手还要读取 `/proc/self`。固定视图没有 proc，Codex 的 `inner_exe.rs` 在此条件下也不能通过 `/proc/self/fd` 固定内层程序。须验证入口身份、控制句柄交接和[撤权与过滤](../../../../internal/tool/builtin/sandbox_filter_linux.go)效果，不能假定工具撤权后仍可设置安全位或削减能力上限。

## 复用现有断言

只允许工作区持久可写，系统资源按原清单只读，临时目录私有。命令和后代都不能接触宿主回环、外网、宿主 Unix 套接字或控制句柄。无法满足时停止，不映射宿主根、不增加授权或挂载修复。右栏均需在候选路径上另行实证。

| 现有用例 | 接入前要核对的差异 |
| --- | --- |
| [审批交互](../../../../internal/tui/command_test.go)和[执行接纳](../../../../internal/runtime/exec_runtime_test.go) | 默认 No，仅本次批准。审批与执行开始分别持久化后才启动工具。缺依赖或确认未运行时只在原命令详情简述原因，聊天和文件工具照常。无新权限入口、裸执行或自动重试。 |
| [原生停止与前台执行](../../../../internal/tool/builtin/sandbox_native_linux_test.go)和[进程所有者](../../../../internal/executor/process/owner_test.go) | [原所有者](../../../../internal/executor/process/owner.go)在启动交接后开始计时，不能在交接前阻塞等待准备完成。用现有屏障交错准备、放行与停止。先取消或到期则 Shell 零启动，放行最多一次，丢回执不补发。复用目录替换、私有临时目录、真实退出 125 和双流断言。 |
| [启动回执](../../../../internal/tool/builtin/sandbox_control_linux.go)和[关闭测试](../../../../internal/runtime/exec_shutdown_test.go) | 仅 `commandStarted` 后通知就绪。区分监督进程退出、Shell 退出和两路输出排空。覆盖宿主消失、后代持有管道和超时强停。清理由同一所有者完成，证据不足按 `outcome_uncertain` 关闭，无伪造退出码。 |
| [双 Provider 审批与后台恢复](../../../../internal/app/exec_interactive_unix_test.go)和[大输出恢复](../../../../internal/app/artifact_resume_unix_test.go) | 从 Shell 就绪起按原条件提示 Ctrl+B，交接保留原期限和同一调用。回执、最终结算各一次，恢复不重启进程、不重复提交。核对双流保存、原生请求字节和只读历史不变。 |

## 本次校验

macOS arm64、Go 1.24.13 上分支检查和 `make verify` 通过。普通测试覆盖本平台清单，含双 Provider 审批、后台及大输出恢复，race 按现有清单执行。原生 `make smoke` 61/61 通过。当前变更严格校验通过，全量 OpenSpec 103/103 通过。

Linux 专项仅复核源码与上述既有证据。未启用新后端，无法比较产品性能。未改生产代码、主规格、宿主或其他变更，未引入脚本、依赖或原始日志。
