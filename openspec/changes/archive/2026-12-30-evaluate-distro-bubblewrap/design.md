## Context

**结论**　Ubuntu 26.04.1 arm64 在默认 AppArmor 保护下，配备系统 Bubblewrap 后一次固定 Shell 对照成功。建议只考虑参考工程已经使用的系统工具路径。当前 24.04 实机明确拒绝，该组合停止。没有证据支持自动切换程序、简化隔离参数或引入专用授权。两者都没有完成 EasyCode 产品接入验收。

### 默认环境对照

2026-12-29，普通账号、无有效能力、初始 `unconfined` 调用方。每项原始探测先确认宿主 true 能运行。下表两个开关分别为 `apparmor_restrict_unprivileged_userns` 与 `apparmor_restrict_unprivileged_unconfined`。只描述实测组合，不用版本或开关选路。

| 对象 | 保护与程序 | 观察和结论 |
| --- | --- | --- |
| 24.04.4 实机 amd64，`7.0.0-44-generic` | AppArmor `4.0.1really4.0.1-0ubuntu0.24.04.5`，1 / 0，系统 `0.9.0-1ubuntu0.3`，未见对应默认规则文件 | 先收到子进程和部分命名空间信息，随后回环配置报 EPERM，工具退出 1，没有目标标记或命令退出事件。该请求不可用。没有借用手装 CLI 的外部授权，未从错误文本推断某一条规则。 |
| 24.04.5 最小云镜像 arm64，`6.8.0-155-generic` | AppArmor `4.0.1really4.0.1-0ubuntu0.24.04.9`，1 / 0，无工具、无对应默认规则文件或目标策略条目 | 原始安装缺依赖。未补装，未测工具执行，不能视为内核拒绝。 |
| 26.04.1 云镜像 arm64，`7.0.0-48-generic` | AppArmor `5.0.2-0ubuntu1~26.04.1`，1 / 1，未预装工具，已有 `bwrap` 和 `unpriv_bwrap` 两个 enforce 条目 | 默认策略确实生效，初始镜像仍缺程序。 |
| 上一镜像的一次性写层 | 只配备 Ubuntu 发布的 `bubblewrap 0.11.1-1ubuntu0.3`。确认包内无安全规则、sysctl 文件或安装维护脚本 | 普通账号一次运行固定 Shell，收到预期标记、命令退出事件 0，外层等待结果 0，无超时，空工作区清理完成。普通用户读取完整策略列表被拒绝，不妨碍工具本身运行。 |

**对照范围**　使用真实目录描述符绑定空工作区和只读程序、库目录，私有 tmp 和 HOME，请求独立 user、mount、pid、ipc、uts、net 视图，无 proc、无代理、空标准输入。固定非登录 Shell 核对 cwd、HOME、不可见的 proc 和 etc，执行 true 后打印固定标记。以 pidfd 限时观察直接进程并独立等待。未运行用户代码，未验证任意工作区、命令过滤、后台或恢复。此前 Codex 参数探测已在同一台实机失败，这次仅为核对描述符和状态事件补做一次。拒绝后不改参数重试。

**复核依据**　[24.04 最小镜像](https://cloud-images.ubuntu.com/minimal/releases/noble/release/)和[26.04 镜像](https://cloud-images.ubuntu.com/releases/26.04/release/)分别校验官方 SHA-256，前缀为 `7796da5675bf13d2` 和 `7fd0f52ad740e2ab`。QEMU 11.2.0 在 Mac arm64 上硬件虚拟化，独立内核、临时写层，无网络设备和目录共享。两个客户机启动均有未定位的服务失败提示，AppArmor 均为 active，固定检查均结束并正常关机。记录仅覆盖实际完成的检查。前后对照开关、目标规则文件和可见策略名称与模式清单，未见变化。实机程序和可见策略摘要一致。临时镜像及工作目录已清理。

24.04 的规则在[额外包](https://packages.ubuntu.com/noble-updates/all/apparmor-profiles/filelist)。核对的 0.9.0 包另含旧内核 sysctl 配置和安装后处理，因此未在干净客户机上安装。26.04 的[基础包](https://packages.ubuntu.com/resolute/amd64/apparmor/filelist)及[实测 arm64 包](https://launchpad.net/ubuntu/+archive/primary/+files/apparmor_5.0.2-0ubuntu1~26.04.1_arm64.deb)提供默认规则，客户机规则摘要前缀 `d61facde27707b9c` 与包内相符。两版工具包按 Ubuntu 软件源索引核对。[Claude Code 故障说明](https://code.claude.com/docs/en/sandbox-troubleshooting)和[Codex Linux 说明](https://developers.openai.com/codex/concepts/sandboxing)都把这类宿主限制交给环境配置处理。本变更不采取需要改变宿主保护的步骤。

### 参考工程怎么做

只读核对 Claude Code `a8a678cb6244` 和 Codex `f8cc658d4616`。以下路径分别相对 `restored-src/src/` 和 `codex-rs/`。

| 环节 | Claude Code | Codex | 取舍 |
| --- | --- | --- | --- |
| 是否启用 | `utils/sandbox/sandbox-adapter.ts` 451–490、532–594 默认未启用，依赖不满足时 `screens/REPL.tsx` 2313–2336 视配置提示或停止。可排除命令 | `sandboxing/src/bwrap.rs` 46–171 按权限配置检查系统程序，500 ms 固定 true 和 pidfd 用于提醒。`linux-sandbox/src/launcher.rs` 107–154 在执行前确定候选 | 评估两家启用隔离的路径。选择可信系统程序，交互只保留简短可用性说明。不开启无隔离路径。 |
| 如何准备 | `utils/sandbox/sandbox-adapter.ts` 220–361 转换读写规则。运行库按配置绑定文件视图、隔离 PID 和网络，可选代理 | `linux-sandbox/src/bwrap.rs` 327–350、1332 起与 `fd_mount.rs` 15–102 固定来源，内层助手复核目标 | 采用系统程序和现有 Linux 监督职责。复用目录身份验证与离线限制，不增加通用策略配置、代理或新隔离层。 |
| 如何收尾 | `utils/Shell.ts` 240、316–355 创建前检查取消，先接管再关副本。`utils/ShellCommand.ts` 337–381 负责停止和清理 | `linux-sandbox/src/linux_run_main.rs` 379–415、997–1015 在执行边界复验存活，区分子进程退出和管道结束 | 沿用现有唯一所有者、期限与结果。无需重建第二套进程管理逻辑。 |

Claude Code 的运行库位于 `restored-src/node_modules/@anthropic-ai/sandbox-runtime/dist/sandbox/linux-sandbox-utils.js` 273–300、485–610、706–850。其完整配置检查包含 socat，本次离线对照没有使用代理，也不代表整个 Claude Code 已运行。Codex 的 `linux-sandbox/README.md` 53–83 说明缺少程序与命名空间受限分别处理。`linux_run_main.rs` 745–772 是特定 proc 预检分支，`core/src/tools/orchestrator.rs` 366–495 是经分类的拒绝和审批决定，均不能为本机的回环配置失败提供透明修复。

## Goals / Non-Goals

**目标**　对齐参考工程已启用沙箱时的普通命令体验，只回答发行版工具可否使用、最小接入点在哪里、哪些现有效果尚未验证。

**非目标**　不复制参考源码，不实现额外隔离档位、专用启动器、策略安装与升级、全机审计、常驻代理、诊断入口、随包程序或例外重试。不给现有 CLI 添加权限或改变工具目录、Provider、缓存、Session、Darwin 和其他 Linux 路径。

## Decisions

### 1. 只替换准备步骤

若另行接入，沿用[执行入口](../../../../internal/tool/builtin/process_execution.go)和[现有所有者](../../../../internal/executor/process/owner.go)。系统工具承担创建命名空间和文件视图，保持 [Linux 初始化与监督](../../../../internal/tool/builtin/sandbox_init_linux.go)中仍需要的过滤、放行和命令退出处理。参照 Codex 的内层助手复用当前内部入口。禁止外层和内层同时创建同一套隔离或重复负责同一个子进程。现阶段不增加接口、公共包或候选注册表。

交互对齐 Claude Code 的简短反馈。正常显示命令和工作目录，沿用默认 No 和本次批准。可运行就执行一次。依赖缺失或隔离失败时，在现有命令详情说明能确认的原因，聊天和独立文件工具可继续使用。没有可靠命令退出事实时不展示 Shell 退出码。无需另加启动探测、弹窗或配置向导。

### 2. 有差异就收窄支持范围

- **系统规则**。以发行版默认管理的保护为基础。旧变更 `harden-ubuntu-shell-launch` 的 L/P/W、强制切域证明、单独安装锁和管理员审计针对新授权。本评估不引入新授权，不把这些要求移植过来。既有发行版规则含 `attach_disconnected`，这项观察既不单独否定也不证明任意命令安全。
- **文件视图**。[现有来源检查](../../../../internal/tool/builtin/sandbox_sources_linux.go)拒绝意外子挂载，[原挂载逻辑](../../../../internal/tool/builtin/sandbox_mount_linux.go)非递归克隆。两版系统工具的 fd 绑定都走递归绑定。只考虑能沿用现有对象和最终 cwd 复核、范围明确的普通工作区。遇到不支持的子挂载、目录替换或权限差异，执行前拒绝。若无法可靠区分，保留未验证结论，不增加专用挂载修复或扩展读取范围。
- **执行时机**。沿用[已有控制](../../../../internal/tool/builtin/sandbox_control_linux.go)和[过滤](../../../../internal/tool/builtin/sandbox_filter_linux.go)。用户进程只有在审批与执行开始确认、隔离就绪和唯一放行后才运行。状态事件只描述已观察的阶段，不能作为执行许可。停止先被接纳时零启动，放行后不补发。后台、关闭和恢复仍由原调用负责。沿用既有计时、双流排空、真实退出和不确定结果处理。

[0.9.0 对应源码](https://launchpad.net/ubuntu/+archive/primary/+sourcefiles/bubblewrap/0.9.0-1ubuntu0.3/bubblewrap_0.9.0-1ubuntu0.3.dsc)与[0.11.1 对应源码](https://launchpad.net/ubuntu/+archive/primary/+sourcefiles/bubblewrap/0.11.1-1ubuntu0.3/bubblewrap_0.11.1-1ubuntu0.3.dsc)均按发行清单核对。前者的 fd 发行补丁复用 `bubblewrap.c` 1105、1220–1233，后者见 1111、1239–1254、2015–2017。两版均见 `bind-mount.c` 386–398。0.11.1 的 `bubblewrap.c` 3198–3203 发送首条状态，3278 才配置回环，3504 起的等待也先于部分过滤和 cwd 处理。这解释了为何早期事件不足以判断命令已执行。

### 3. 只补能影响结论的证据

复用[原生启动与停止](../../../../internal/tool/builtin/sandbox_native_linux_test.go)、[审批与后台恢复](../../../../internal/app/exec_interactive_unix_test.go)、[大输出恢复](../../../../internal/app/artifact_resume_unix_test.go)已有断言。当前用例运行的是原生路径，不能据此声称新路径通过。今后仅在接入评审时核对现有覆盖缺口，使用可控屏障验证放行与取消交错，不增加默认脚本、重复矩阵或后台等待者。

## Risks / Trade-offs

- **24.04 默认能力不足** → 已知拒绝保留，不改机、不反复尝试。其他补丁组合有不同证据时再独立复核。
- **把一次成功外推到产品** → 26.04 仅证实普通账号固定命令可运行。实际目录、命令过滤、取消、后台、恢复与 26.04 amd64 均未据此通过。没有可比的新产品性能数据。

## Migration Plan

无运行时迁移。保留一份短评估和差异说明即可。若后续确认采用，只评审 Linux 内部最小适配。遇到必须扩大权限或另造一整套管理链才能支持的情形就停止，现有实现保持原状。
