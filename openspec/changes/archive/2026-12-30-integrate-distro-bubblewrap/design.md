## Context

[提案](proposal.md)面向日常安装的 CLI。[先前对照](../2026-12-30-evaluate-distro-bubblewrap/verification.md)在 Ubuntu 26.04.1 arm64 缺工具的镜像上使用一次性写层，配备发行版 Bubblewrap 后普通账号可以运行固定 Shell。24.04.4 amd64 对照在回环配置时被拒绝，不重试该组合。

只读复核的参考版本及采用范围如下。路径分别相对 Claude Code 的 `restored-src` 和 Codex 的 `codex-rs`。

| 来源 | 观察 | 采用范围 |
| --- | --- | --- |
| Claude Code `a8a678cb6244`，`src/utils/sandbox/sandbox-adapter.ts` 451–490、532–594，`src/screens/REPL.tsx` 2313–2336 | 沙箱可选，显式启用后按配置提示或停止 | 沿用 [命令详情](../../../../internal/tui/command_decision.go) 的简短提示。保留默认 No，不引入自动批准、关闭沙箱或启动时探测。 |
| 同版本 `node_modules/@anthropic-ai/sandbox-runtime/dist/sandbox/linux-sandbox-utils.js` 485–610、719–850，`src/utils/Shell.ts` 316–355 | 按策略组合只读和可写绑定，使用 `--dev /dev`，将隔离与传播交给系统 Bubblewrap。在视图内执行 Shell，按配置使用 `apply-seccomp` | 复用无代理执行、独立会话与父进程退出约束。沿用现有读根和四个设备，不映射宿主根或安装目录。 |
| Codex `f8cc658d4616`，`linux-sandbox/src/launcher.rs` 42–75、107–154，`bwrap.rs` 327–350，`fd_mount.rs` 15–78 | 优先受信系统程序，独立 PID 空间下内层接任 PID 1，按描述符复核挂载 | 复用该分工，保留现有 PID 1 监督。省去随包候选、代理和不同权限的重试。 |
| 同版本 `linux-sandbox/src/inner_exe.rs` 14–42，`linux-sandbox/src/linux_run_main.rs` 601–628、818–838，`linux-sandbox/tests/suite/sandbox.rs` 2001 起 | proc 可见时用运行映像的 `/proc/self/fd/N`，隐藏时沿用已保存的安装路径。测试特意区分两者 | 保留映像身份，用 `linux-sandbox/src/mounts.rs` 91–105 的描述符绑定机制提供固定内层路径。EasyCode 隐藏 proc，安装位置不一定可见。 |
| 同版本 `linux-sandbox/src/linux_run_main.rs` 293–310、379–415、449–470、997–1015 | 内层再次核验 cwd、能力和启动者存活，启动用户程序前关闭附件 | 采用交接后复核和唯一回收。用已有控制通道感知宿主失联，分别确认外层与内层退出。 |
| 同版本 `linux-sandbox/src/bwrap.rs` 327–350、389–406、615–630，`vendor/bubblewrap/bubblewrap.c` 3325–3329、3426–3433 | 按读写策略组织绑定，使用最小设备树。随附的 0.11.2 源码先递归设为从属传播，绑定后只把待卸载旧根转为私有 | 与[发行版对应的 0.11.1 上游传播设置](https://github.com/containers/bubblewrap/blob/v0.11.1/bubblewrap.c#L3307-L3311)及[旧根处理](https://github.com/containers/bubblewrap/blob/v0.11.1/bubblewrap.c#L3405-L3416)一致。两份参考的这条路径均不因单独的 `master:` 标记拒绝执行。 |

### Ubuntu 26.04.1 arm64 实测

两次验证采用同一云镜像、内核 `7.0.0-48-generic`、AppArmor `5.0.2-0ubuntu1~26.04.1` 和 Bubblewrap `0.11.1-1ubuntu0.3`。普通账号 UID/GID 1000，非特权限制开关均为 1，两个相关策略均处于强制模式。

- [首次 P1](verification.md)证明固定 CLI、内层实际映像和只读目标是同一文件，普通账号可核对发送者凭据、pidfd、六个命名空间及最终挂载表。内层为 PID 1，五组能力清空且 `no_new_privs` 生效。原判据要求整个运行期不接收上游变化，因而在发送准备帧前停止。本次修订只调整传播和设备属性的判据。
- 2026-12-30 的独立对照在无外部网卡的一次性客户机中使用相同目录、四个设备和只读 CLI 单文件，直接运行固定的 `/bin/sh`。普通账号看到 15 个初始挂载。工作区、7 个系统目录和 CLI 带 `master:1`，四个设备带 `master:2`，沙箱内未见 `shared:`。宿主根为 `shared:1`。单文件与原版 CLI 的设备号及 inode 相同，`--version` 可执行，安装目录和 proc 不可见。
- 固定 Shell 用管道分阶段等待。客户机在空工作区子目录挂入空的只读 tmpfs，再卸载。内外两侧所见设备号同步从 64769 变为 58，再恢复到 64769。沙箱准备前、准备后引入事件前及清理后的客户机 PID 1 挂载表摘要相同。双流标记、工作区写入、退出事件与外层等待符合预期，退出码为 0。保护状态未变，临时环境已清理。
- 本次复现了入站传播，未见沙箱准备挂载出现在外层。固定 Shell 直接充当 PID 1，CLI 只执行版本查询。完整监督、命令过滤、放行、取消与失联回收仍需在 P1 验收。

## Goals / Non-Goals

**目标**　保留 [Linux 命令契约](../../../specs/tool/command-execution/spec.md)中的逐次批准、离线执行与监督语义，按[规格增量](specs/tool/command-execution/spec.md)界定发行版路径的可见范围。两种准备方式的差异留在 `internal/tool/builtin`。试验必须覆盖正常构建的 EasyCode，单独执行工具、测试副本授权或交叉编译均不足以证明日常 CLI 可用。

**边界**　不扩展安装、配置、命令目录、Runtime 事件、后台协议和历史格式。保留现有 [审批](../../../specs/tool/approval/spec.md)和[后台交互](../../../specs/tui/background-commands/spec.md)。已废弃的 `harden-ubuntu-shell-launch` 为另一套专用授权方案，其分阶段安装和显式检查不在本次实施，旧方案未同步到主规格。

## Decisions

### 1. 在现有启动边界作一次决定

[执行候选](../../../../internal/tool/builtin/exec.go)在审批前冻结 Linux 离线权限上限，包含下述单文件可见范围和宿主到沙箱的单向传播语义。调整唯一当前 Linux 隔离策略的语义标识，经[既有候选指纹](../../../../internal/tool/exec.go)绑定，旧批准不能授权变化后的范围。实际安装路径、文件编号、机器状态均不进入候选指纹或 Provider 前缀。原生路径继续只授予原有资源。构造器与审批渲染不做探测。

批准和执行开始分别确认持久化后，由 [linuxLauncher](../../../../internal/tool/builtin/sandbox_launch_linux.go) 在创建进程前决定一次。

- [默认部署位置](https://packages.ubuntu.com/uk/resolute/arm64/apparmor/filelist)只用于识别安装形态。核对系统提供的 `/etc/apparmor.d/bwrap-userns-restrict` 与 `/usr/bin/bwrap`。只有规则文件不能推定已安装、已生效或可执行。首次选择前确定未配齐的环境保留独立的原生路径及其全部条件，不借助 CLI 专用授权。安装形态不明、对象不可信或选定后缺失均拒绝。两条路径不得在失败后互试。
- 系统程序须由系统持有，检查已打开的目录链、程序类型、可写性、挂载关系、提权位和文件能力。只执行已固定的对象并确认发行版约束仍生效。不查用户 PATH，不解析错误文本选路，不新增启动探测、常驻状态或版本表。
- 复用身份核对、[目录授权](../../../../internal/tool/builtin/sandbox_sources_linux.go)、管道和控制通道。系统工具一次创建六类隔离视图和独立会话，外层不再用原生 `Cloneflags` 或身份映射预先创建它们。

### 2. 只读绑定正在运行的程序

旧方案通过私有 tmpfs 让内层程序在无 proc 时仍有路径可执行。[Bubblewrap 0.11.1 源码](https://github.com/containers/bubblewrap/blob/v0.11.1/bubblewrap.c)的 `--file` 与 `--ro-bind-data` 都复制内容，最终按路径执行。选择 `--ro-bind-fd` 单文件绑定，避免每次读取、写入及删除整份程序。无需映像缓存、散列重算、独立助手或第二次执行尝试。

1. **固定来源**　宿主通过自己的 `/proc/self/exe` 取得正在运行的普通文件句柄。另从核准目录句柄无链接解析其当前位置，复核对象、权限和挂载。拒绝删除、替换、身份不明、额外特权或私有存储冲突。程序路径只辅助核对，不能按 `argv[0]`、PATH 或曾保存的名称重选。
2. **限定可见范围**　程序须在已确认可读的工作区或系统读根内，或者属于明确批准的公开系统 CLI。读根外仅认可明确列作运行资源的系统安装文件 `/usr/local/bin/easycode`，并核对它就是当前映像。须由 root 持有、公开可读可执行、无提权位和文件能力、普通用户不能修改文件或替换目录链，拒绝未核实的别名及多链接。不能从文件名或权限位单独推定公开身份。读根外的用户私有安装不满足条件。
3. **复用目录校验**　[App 回调](../../../../internal/app/command_source_linux.go)和 [Layout.CheckSource](../../../../internal/session/artifact/layout_unix.go)按目录逐级核对。已有读根沿用其校验，额外单文件只用已持有的受信父目录做保守冲突检查，另核对文件身份。不把普通文件传给目录检查，父目录仅供宿主核验，禁止将安装目录加入 `CommandReadRoots` 或传入隔离视图。
4. **交接**　宿主保留原句柄，给工具独立副本，只读绑定到私有只读根的固定文件 `/.easycode-init`，以现有 `--internal-command-child` 进入监督。工具会解析来源并核对绑定对象，不能把 FD 参数视为原子挂载保证。宿主在交接时以实际内层执行映像和最终目标对照原句柄，放行前复核来源。绑定在调用期间可读、可执行，随本次挂载空间销毁。关闭描述符不会隐藏文件，不能靠删除挂载点收权。再次运行该文件也没有本次的控制端或权限。

### 3. 沿用工作区和离线边界

- **初始视图**　外层以固定参数和本次句柄调用[系统工具](https://manpages.debian.org/unstable/bubblewrap/bwrap.1.en.html)，启用独立 PID 空间、`--as-pid-1`、`--die-with-parent` 和全部撤权。输入为空，环境最小化，辅助诊断与用户双流分离。工作区可写，根和原清单的系统目录只读，tmp、HOME 和 Go 缓存私有。禁止宿主根、proc、通用设备树和工程内的占位文件。
- **设备**　复用 `linuxDevices` 和 `linuxDevice`，仅逐项绑定 null、zero、random、urandom。核对持有的来源与实际字符设备、设备号、目标和挂载属性。发行版的 `--dev-bind` 实测为 `rw,nosuid`，四个对象匹配且可正常用作设备时允许此布局。该例外不适用于目录、普通文件或 CLI。原生路径保持现状。
- **传播方向**　[原生挂载](../../../../internal/tool/builtin/sandbox_mount_linux.go)继续私有化并非递归克隆。[发行版绑定](https://github.com/containers/bubblewrap/blob/v0.11.1/bind-mount.c)可能递归。按[内层挂载表](https://man7.org/linux/man-pages/man5/proc_pid_mountinfo.5.html)的可选字段判断[传播方向](https://man7.org/linux/man-pages/man7/mount_namespaces.7.html)。允许私有和只接收上游事件的挂载。`master:` 或伴随的 `propagate_from:` 本身不构成拒绝理由。同时检查 `shared:`，不能因存在 `master:` 忽略向外传播的可能。不能排除向宿主传播时拒绝。宿主来源原有的共享标记与内层目标分开判断，不固定组号，不跨空间比较挂载编号。
- **放行检查**　复用[来源与挂载表解析](../../../../internal/tool/builtin/sandbox_sources_linux.go)。内层比对保留的来源句柄与目标，用 `linuxCwd` 进入审阅目录。宿主在身份交接时核对最终视图，在就绪后、请求放行前复查实际目标、权限、传播方向和 `linuxGrant.verify` 所管的来源及私有存储。发现额外子挂载、遮盖、替换或边界不明即拒绝。在观察者执行文件操作，沿用原有放行与停止裁决，不在锁内等待。
- [监督入口](../../../../internal/tool/builtin/sandbox_init_linux.go)按已选准备方式分开核对。原生 UID 0 的映射、securebits 和能力上限处理保持原状。系统路径要求独立 PID 1、受限单用户映射、非零身份、有效及许可等能力清空、[`no_new_privs`](https://docs.kernel.org/userspace-api/no_new_privs.html) 生效。在固定线程复用 [seccomp 白名单](../../../../internal/tool/builtin/sandbox_filter_linux.go)，不申请能力重新撤权。关闭已消费的附件，控制端禁止继承。放行后派生前核对 `checkLinuxCwd` 与停止状态。Shell 仅继承空输入和独立双流，后代不得恢复权限。

### 4. 明确身份交接和停止顺序

```text
宿主 process.Owner → 系统 Bubblewrap → EasyCode 监督入口 (PID 1) → Shell
宿主与 PID 1 共用本次私有控制通道，各自只等待自己的直接子进程
```

**先接管，再等待**　启动方取得外层 pidfd 后交给 [process.Owner](../../../../internal/executor/process/owner.go)。交接前失败由启动方等待并归还。交接后由同一所有者计时和收尾，`Start` 不等待内层准备。保留 [linuxProcess](../../../../internal/tool/builtin/sandbox_launch_linux.go) 一个句柄，外层 pidfd 只代表工具。

**先核验，再发命令**　系统路径在[现有控制通道](../../../../internal/tool/builtin/sandbox_control_linux.go)上先接收一次内层身份通知，内层随后等原准备帧。套接字对创建时的 [`SO_PEERCRED`](https://man7.org/linux/man-pages/man7/unix.7.html) 不能识别后续继承者。启动前在宿主接收端启用 `SO_PASSCRED`、`SO_PASSPIDFD`，观察者使用 `Recvmsg` 和 `MSG_CMSG_CLOEXEC` 一次收取内核发送者凭据及 [pidfd](https://github.com/torvalds/linux/blob/v7.0/net/core/scm.c)。接收操作须可由停止或外层退出唤醒。在允许下一帧前关闭附带身份的接收选项。载荷或控制数据截断、缺失、重复、无效均拒绝，任何路径均回收未接管的描述符。

宿主仅凭收到的 PID 定位对应 proc 目录，前后确认同一 pidfd 存活，核对外层父子关系、程序对象、命名空间、映射和最终挂载。通过后才下发命令及目录。身份通知只给本次控制通道使用，不进入持久化记录。宽授权的 CLI、进程创建通知、输出文本或身份通知均不代表已放行。数字 PID 不作为宿主信号目标。此交接只在本次调用内生效，不增加公共事件或旧协议兼容分支。

**停止和退出**　沿用单观察者与唯一 `tryRelease`。内层就绪且复核通过才请求放行。停止先接纳、已到期或已失联则不放行。放行先接纳时按既有原子状态至多转发一次 TERM，禁止补发许可。仅 `commandStarted` 启动后台提示计时。

- 内层身份发布和强停登记由同一有界状态转换裁决。强停先到则禁止放行并关闭准备发送方向，迟到的已核验身份由原所有者继续清理。身份先到则停止覆盖已接管的内外层。未通过身份核对的句柄只能关闭，不能作为信号目标。锁内不执行信号、等待、文件操作或回调。观察者退出且停止操作结束后才由最终等待路径关闭已发布的句柄。
- 活性与强停不能只看工具。按已核验的身份优先停止内层，再收回外层。内层回收 Shell 与孤儿，宿主只对外层执行一次 Wait。保留宿主控制端失联即停，验证 [父进程死亡信号](https://man7.org/linux/man-pages/man2/PR_SET_PDEATHSIG.2const.html) 在执行边界的效果，关闭多余端点。外层先退、内层尚未交接时也须确认无遗留，不能从一次信号成功推断结束。
- 优先读完已排队的启动和退出回执，真实退出、内外层回收和双流排空分别确认。放行后失证或清理不明沿用[不确定结果](../../../../internal/tool/builtin/process_execution.go)，关闭超时保留责任。后台沿用同一调用，恢复不启动进程。

## Risks / Trade-offs

- **宿主后续挂卸载可见** → 放行前的最后一次核对只证明当时的布局，无法与宿主独立挂卸载原子同步。其后宿主用户或服务在授权树下按自身权限变更挂载时，命令可能看见新内容，实际可读写范围取决于新挂载和文件权限。使用文档须说明这一点。命令与后代仍无挂载、提权或反向传播权限。不改变宿主传播设置，不增加特权助手、持续监控或周期扫描。
- **无法核验** → 若实际身份、放行前视图、权限或回收无法证明，暂停接入并回到 OpenSpec。保持默认保护，不尝试扩大授权或换路。
- **绑定可见与安装更新** → 同一程序在只读别名可见，不保证删改安装文件后仍可启动。调用期间遇到身份变化拒绝该次交接。已放行运行继续按原身份收尾，不能重选新文件。每个调用独立持有和关闭描述符。
- **性能收益尚未实测** → 验证目标与原文件身份一致、无整份映像写入或遗留副本。同机同构建配置记录短命令冷、热耗时、峰值内存与停止收尾。只比较成功且同口径的执行，系统工具固定负载单列。旧复制方案未实施，不为对照另写一条执行路径。

## Migration Plan

无持久化迁移。仅在一次性客户机按需配备发行版工具。常规构建通过 [Linux 专项](../../../../docs/testing.md#linux-前台命令验收)和真实 CLI 交互后才交付。amd64 独立验证，不用交叉编译推定通过。安装由发行版与用户管理，EasyCode 不装包、不加载策略。回退须先完成在途清理，保留会话并换回原构建。
