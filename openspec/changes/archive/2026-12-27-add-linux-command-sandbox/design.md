## Context

[提案](proposal.md)对应[近期计划 F10](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件)。最初的缺口分析基于 `main@3e8dd660`。实施后已合入 `main@a4e68293` 的审批、根目录参数、聊天与 Patch 变更。第 5 节说明合入后的交互，实测记录见[验收结论](verification.md)。

### 当前缺口和选择依据

| 候选 | 当前代码和约束 | 此轮判断 |
|---|---|---|
| F10 安全前台命令 | [非 Darwin 启动器](../../../../internal/tool/builtin/exec_unsupported.go)拒绝全部命令。[候选](../../../../internal/tool/builtin/exec.go)和[读根](../../../../internal/tool/builtin/sandbox_plan.go)却固定使用 Darwin 策略。两家协议已完成调用、审批、执行日志、保存和恢复 | 计划中下一项高优先级能力。接通后 Linux 用户可在一次对话内完成读、改、运行测试和按输出纠错。主要增量集中在一个平台执行边界 |
| F11 本地 MCP | [现有接口](../../../../internal/extension/mcp/mcp.go)是占位，缺少可信启动、实际调用、动态目录、缓存隔离和生命周期 | 影响扩展系统、权限和两家请求编译。可独立排期 |
| F12 后台命令 | [执行流程](../../../../internal/runtime/exclusive.go)按本次调用收口。后台执行还要定义跨回合持有、终止、结果交付和恢复 | 与此次前台生命周期不同，不能通过提前交付结果实现 |
| F13、F14 子代理 | [控制接口](../../../../internal/subagent/control.go)尚无真实执行。前台仍缺独立线程预算和完成信封 | 先有可靠的前台路径才能评估后台协作 |
| G29 配额对账 | [配额扫描](../../../../internal/session/artifact/quota_unix.go)仍遍历整个根，单线程内没有取消点 | 独立治理。此次记录预留耗时，复用现有账目与租约，不改变扫描 |

### 两个只读参考工程的取舍

核对 Claude Code 2.1.88（`a8a678c`，路径相对 `restored-src/src/`）和 Codex（`f8cc658d46`，路径相对 `codex-rs/`）。以下只采用可验证的行为与边界，两个工程均不进入构建。

| 参考入口 | 观察到的行为 | F10 的决定与验收差异 |
|---|---|---|
| Claude Code · `components/permissions/BashPermissionRequest/bashToolUseOptions.tsx`、`tools/BashTool/UI.tsx` | 审阅单次命令，拒绝可反馈。时间线压缩摘要，进度与结果可展开，也有长期规则与转后台的入口 | 用现有单次审批、反馈和 Shell 详情。默认 `No`，不提供长期放行或后台快捷键。普通请求也要看见保存额度 |
| Claude Code · `utils/Shell.ts` 的 `219–245`、`279–336`、`373–402` 行 | 启动前检查中断，处理丢失的 cwd，文件输出有防跟随保护，结果后处理目录和挂载点 | 借鉴启动前取消与结果后清理。缺失目录直接拒绝，命令内切换目录不影响下次。保持独立双流，不复用宿主临时输出路径 |
| Claude Code · `utils/sandbox/sandbox-adapter.ts` 的 `220–303` 行、`components/sandbox/SandboxDoctorSection.tsx`、`tools/BashTool/shouldUseSandbox.ts` | 对设置、技能和 Git 路径单独处理，识别 worktree，说明依赖与例外 | 保护 EasyCode 实际配置与私有目录，不追加主仓库写根，不在用户工程创建或清扫占位文件。构建报告与单次执行失败分开，无配置例外 |
| Claude Code · `restored-src/node_modules/@anthropic-ai/sandbox-runtime/dist/sandbox/linux-sandbox-utils.js` 的 `719–838` 行 | 组合独立会话、随父退出、网络与 PID 隔离、独立 proc 和有条件的套接字过滤 | 必须脱离控制终端、绑定宿主存活且禁止宿主通信。首批命令无 proc 视图、代理或可选过滤。分别验证失去父端及本地套接字拒绝 |
| Codex · `core/src/tools/orchestrator.rs`、`linux-sandbox/src/launcher.rs` | 审批、首次受限尝试与扩大授权重试分别裁决 | 保留审批与平台适配分层。F10 没有扩大授权重试，任何已放行调用不能再次派发 |
| Codex · `linux-sandbox/src/linux_run_main.rs` 的 `291–326` 行、`fd_mount.rs`、`bwrap.rs` | 切换视图后同时核对预期路径和设备号、inode，验证来源与最终挂载目标后关闭描述符，对项目元数据处理例外 | 验证宿主来源、子空间来源、挂载结果和最终 cwd。对照 `bwrap_tests.rs` 中 `helper_launch_rechecks_globs_and_root_identity_before_mounting`、`protected_symlinked_directory_subpaths_fail_closed` 和 `proc_self_fd_access_follows_masks_and_the_final_proc_mount` 选择替换和句柄泄漏测试 |
| Codex · `linux-sandbox/src/seccomp.rs`、`linux_run_main.rs` 的监督与父进程退出处理 | 过滤核对 ABI、通信和进程间能力，受限执行与监督分离 | 固定离线策略，只允许同限制内派生进程，父端仅持有本次可信首进程的身份。用户程序不能持有回执通道 |
| Codex · `core/src/exec.rs` 的 `990–1148` 行 | 分别处理取消、超时、进程组清理与输出排空，对中止的读任务仍等待结束 | 沿用 EasyCode 的宽限和排空期限，分别确认命令退出与流完整性。禁用输出文本推断，直接测试快速退出、阻塞读写与进程组变化 |

### 本次复审核实的实现差距

| 基线事实 | 修订后必须满足 |
|---|---|
| [命令规划](../../../../internal/tool/builtin/exec.go)和[沙箱计划](../../../../internal/tool/builtin/sandbox_plan.go)写死 Darwin 身份与宿主目录。当前 [App 诊断](../../../../internal/app/doctor.go)已经独立读取两个构建常量 | 让平台选择同时覆盖候选、执行和读根。保留诊断报告结构，不新建探测器 |
| [目录布局](../../../../internal/session/artifact/layout_unix.go)的 `CheckRoots` 只核对已持有的两个根。`CheckSource` 不识别所有挂载别名，也不知道配置文件和独立 Catalog | 复用目录检查，补充实际来源、私有文件与新视图验证。初始布局失败和获批后的命令拒绝有不同的报告位置 |
| [进程所有者](../../../../internal/executor/process/owner.go)在 `Start` 返回、启动观察协程后才计时。`ObserveExit` 无放行门禁，终止请求的返回值被丢弃 | 启动器只交接受控进程。计时先于任何许可，放行与停止有唯一先后，不能确认终止时保留等待责任 |
| [执行收口](../../../../internal/tool/builtin/process_execution.go)先申请捕获，部分失败提前返回。[捕获实现](../../../../internal/session/artifact/capture_unix.go)只在 `Finish` 核验归属并丢弃已确认不需要的流，`Close` 仅归还 | 区分尚无生产者、已排空、无法确认结束。保存失败、独立清理失败和进程不确定分别结算 |
| [审批请求](../../../../internal/tool/approval.go)已包含私有保存额度，[普通弹层](../../../../internal/tui/command_approval.go)仅在改写时显示 `Reason`，尺寸限制也只覆盖改写 | 复用同一说明，渲染和按键共用可审阅条件，按真实终态给出本地指引 |

## Goals / Non-Goals

**目标**　用户能批准一次实际离线测试，看到它是否启动、如何结束、哪些输出可读。两家 Provider 各自使用原生历史续写。外部行为见[命令规格](specs/tool/command-execution/spec.md)、[诊断规格](specs/cli/configuration-doctor/spec.md)和[聊天规格](specs/tui/basic-chat/spec.md)。

**信任边界**

- 目标为 Linux amd64、arm64 的普通非特权用户。信任宿主内核、EasyCode 可执行文件与系统运行资源。将命令、工程中的可执行代码和所有后代视为不可信。拒绝宿主 root、特权凭据或无法确认的身份。每次按实际能力决定，发行版、版本或容器标签都不能代替验证。
- 授权工作区内容的读写，含项目脚本、Git 元数据和已在其中出现的文件对象。禁止授予外部 worktree 管理目录、私有会话、输出、选中配置或 Catalog。工作区已有的硬链接可能与别处共享同一文件，已有 FIFO 可与协作进程交换数据。路径隔离不承诺消除这些既有关系、识别工程中全部秘密或抵抗另一同权限宿主进程主动改写文件。审批和使用文档必须说明工作区写入范围。使用文档还要提示工程元数据、共享文件与项目内秘密的风险。不得用后置清扫修改用户文件。
- 不承诺任意构建工具、访问宿主包缓存、下载依赖、CPU 或内存限额。后台、PTY 子进程、Linux Hook 和宿主 Git 审阅均不在范围。用户获批的命令可以在相同限制内调用可见的系统程序，不能借此开启 `/diff` 或其他内部入口。

## Decisions

### 1. 共享审批和执行骨架，平台提供一套确定的策略

```text
Bash / exec_command
  → tool_call_ready → PreToolUse → effective input + allowance
  → PermissionRequest → human decision
  → tool_approval_decided (Sync) → tool_execution_started (Sync)
  → commandArtifactBoundary → ProcessExecution → process.Owner
                                                 ↓
                                    Linux launcher → PID 1 → /bin/sh
  ← tool_call_result (Sync) ← confirmed outcome + bounded output
  → provider_native_commit → next sample or turn closure
```

[Runtime](../../../../internal/runtime/exec.go)和[独占执行](../../../../internal/runtime/exclusive.go)保留原有门禁和提交顺序。Plan 模式不提供 Exec。命中必须执行的同步 Hook 仍按[独立的 Hook 规则](../../../specs/extension/command-hooks/spec.md)处理，不能以命令可用为由忽略检查。异步观察没有裁决权。无阻断 Hook 时无交互 `ask` 继续以 `approval_required` 拒绝。拒绝决定和结果同批持久化。批准与开始分别确认，开始接收前取消走 `cancelled_before_execution`，开始确认后派发恰好一次。若投影在确认后失败，保留已取消上下文的派发，严禁启动。`tool_execution_started` 只证明执行已接纳。

[候选](../../../../internal/tool/exec.go)沿用现有稳定字段，`posix-sh-nonlogin` 绑定 `/bin/sh`。Linux 使用 `linux-workspace-offline` 与 `linux-minimal-command-environment`，不允许任何宿主环境名透传。平台文件用常量和返回新值的函数同时驱动 `ExecPlanner`、`SandboxPlanner`、`CommandReadRoots`、实际启动及 `CommandSandboxSupported`。同一策略身份只有一种目录、环境和系统调用含义，执行前核对，不以同名可变表替代。只有策略、最终输入和额度进入审批指纹，实际路径、主机探测、PID 和时钟不得污染工具目录或缓存。Darwin 保留原值，不支持构建只走拒绝路径。

沿用 [App 装配](../../../../internal/app/chat_binding.go)和 [Executor](../../../../internal/tool/builtin/exec.go) 的小接口。执行边界只接收 `func(context.Context, *os.File) error` 类型的实际来源校验，App 组合现有布局与私有文件检查。更新 `NewExecExecutor` 全部调用方及测试注入，构造阶段只保存依赖。执行器不导入 Session、配置、TUI 或 Provider。`internal/executor/process` 只负责通用生命周期与明确的失败分类。Linux 的挂载、过滤、控制通道和进程实现按职责分文件留在 `internal/tool/builtin`。不把 Darwin 的 Hook、Git 或启动凭据整体提取成 Unix 共用实现。

### 2. 先验证实际授权，再在新命名空间重建同一视图

两个参考工程都使用 [Bubblewrap](https://github.com/containers/bubblewrap)。它可减少挂载代码，代价是引入外部程序信任、版本差异和额外进程回收。这里保留一条固定的自有辅助进程路径，用已有的 Go 与 `x/sys/unix`，让同一宿主所有者能直接监督本次 PID 命名空间。代价是自行证明挂载、去权、过滤及终止。两种架构必须先过原生可行性验证。无法满足时回到方案评审，禁止运行时改试更宽松后端。

**Ubuntu 真机复核**　Claude Code 的 `sandbox-adapter.ts` 和 `SandboxDependenciesTab.tsx` 给出依赖检查与用户提示。Codex 的 `linux-sandbox/src/launcher.rs` 选择可用的 Bubblewrap，`linux_run_main.rs` 用最小命令检查 proc 挂载。实测同一主机的系统 Bubblewrap 也受用户命名空间策略限制。借鉴两者，把[手动验证与诊断步骤](../../../../docs/usage.md#linux-执行条件)分成构建支持、普通账号实际执行和受限工具路径三步。离线报告不启动探测，程序不修改宿主策略。

**宿主准入**

1. [聊天根装配](../../../../internal/app/chat_environment.go)继续通过 `OpenLayout` 和 `CheckRoots` 将会话与工作区绑定到实际根。初始存储与工作区重叠走原有配置错误。Linux 在 `openCommandArtifactBoundary` 建立长期布局时只检查始终使用的工作区与私有存储根。仅供命令使用的系统目录从同一平台定义按需取得，留在执行时经 `CheckSource` 核对。避免不可访问的可选工具目录阻塞聊天、恢复或只读文件操作。Darwin 保持原来的启动检查。每次执行前保留 [commandArtifactBoundary](../../../../internal/app/artifact_boundary.go) 的 `Layout.Check`。对取消引起的校验中止先按上下文处理，不能误报为目录冲突。
2. [配置加载](../../../../internal/config/config.go)已解析实际选择并对打开的文件取 `Stat`。[App](../../../../internal/app/app.go)掌握独立的 `catalogPath`。把加载时已经解析的来源定位、存在性和已打开文件身份作为宿主私有的只读值，随交互配置一起交给 App。配置包继续独占解析，App 不重新解释 `~`、相对路径或读取凭据。相对路径锚定到加载时工作目录，选择器、切换模型及恢复沿用同一实际来源。私有文件检查在获准的 Linux 执行边界完成，按已打开的父目录和文件核对身份、祖先关系及链接数。已加载文件被替代、存在不可排除的多链接别名、目标位于可见根内或与未来 Catalog 写入位置冲突时拒绝。默认文件确实缺失时核对其最近已存在祖先与待解析分量，不能把任意缺失目标的祖先 `/` 当作授予或冲突依据。App 只把通过或安全失败交给执行器。文件实际位置不进入候选、日志、Session 或 `doctor`。
3. 复用 [Unix 工作区](../../../../internal/tool/builtin/workspace_unix.go)的根句柄与逐段无跟随打开。冻结相对目录、预期路径及设备号、inode、类型和挂载来源。对每个实际宿主目录执行 `Layout.CheckSource`，覆盖可写工作区和只读系统根。系统路径链需由宿主系统所有，对普通用户不可改写。只允许受信的系统目录别名，解析、打开后复核并按目标保留合法别名。可选项只有确认缺失才省略。工作区与系统来源互相覆盖或无法确定来源时拒绝。
4. 目录祖先检查不能单独识别挂载别名。结合 [mountinfo](https://man7.org/linux/man-pages/man5/proc_pid_mountinfo.5.html) 中的挂载关系、文件系统根与 [statx](https://man7.org/linux/man-pages/man2/statx.2.html) 实际挂载身份核对映射。分别检查宿主与私有视图，按分量判断嵌套，禁止简单字符串前缀。拒绝来源下的额外子挂载、覆盖、未能排除的别名与特殊虚拟文件系统，不递归带入挂载，也不通过浅克隆显示遮盖层下的内容。系统目录内的受信合并布局可以共享同一来源。

**子空间交接**

[Linux 的挂载命名空间约束](https://man7.org/linux/man-pages/man7/mount_namespaces.7.html)及[内核的挂载树复制检查](https://github.com/torvalds/linux/blob/master/fs/namespace.c)要求区分持有来源身份和在当前空间执行挂载。父端持有的旧空间目录 FD 用于比对身份。不得假定在创建新挂载空间后还能对旧 FD 直接做 `OPEN_TREE_CLONE`。采取下列单一路径。

1. 宿主按 [Go Linux 启动选项](https://go.dev/src/syscall/exec_linux.go)重执行 `/proc/self/exe`，同时新建 user、mount、PID、network、IPC 和 UTS 空间并[建立独立会话](https://man7.org/linux/man-pages/man2/setsid.2.html)。只将非零宿主 UID、GID 单项映射为内部 0，禁止更改附加组。检查实际[用户映射](https://man7.org/linux/man-pages/man7/user_namespaces.7.html)与凭据，不把禁止 `setgroups` 当作已清空继承组。拒绝异常权限。宿主不自行切换命名空间、挂载或更改凭据。
2. [早期分派](../../../../cmd/easycode/main.go)在普通参数解析、配置、信号与服务初始化前进入 `RunCommandChild`。核对固定入口、首进程身份、父端提供的命名空间对照、通道及来源 FD 类型和数量。父端也要核对实际创建的子空间与本次子进程。准备许可之前不做挂载，更不能启动 Shell。无交接、伪造或错序交接直接失败，内部 Git 入口仍拒绝。此入口无特权，不把隐藏参数当作授权凭据。
3. 子端先递归设私有传播，在自己的挂载视图内从可信根用 [openat2](https://man7.org/linux/man-pages/man2/openat2.2.html) 重新取得已核对路径的来源句柄。禁止链接和魔术链接，按该空间的挂载表核对路径与来源，再与父端保留的对象身份逐一比对。挂载 ID 属于各自视图，不能要求跨空间 ID 相等。仅用比对通过的**子空间句柄**作 [open_tree](https://man7.org/linux/man-pages/man2/open_tree.2.html) 非递归克隆，经 [mount_setattr](https://man7.org/linux/man-pages/man2/mount_setattr.2.html) 限权与 [move_mount](https://man7.org/linux/man-pages/man2/move_mount.2.html) 放到私有目标。按实际目标复验挂载属性、对象和预期目录结构。
4. 在私有命名空间以 tmpfs 覆盖已验证的现有临时挂载点，所有新建目标只落在私有临时文件系统。先取得待移入的独立挂载句柄再覆盖临时挂载点，兼容工作区位于宿主临时目录。执行 [pivot_root](https://man7.org/linux/man-pages/man2/pivot_root.2.html)，切至新根并卸下旧根，关闭所有旧视图入口。再从新 `/workspace` 按相对目录无跟随、禁止跨挂载地打开，核对身份并经此 FD 切换。以实际 cwd 和完整期望路径再次比对，删除或移出也拒绝。禁止对旧 FD 执行 `fchdir`。
5. 就绪后父端用仍持有的根、私有布局和来源身份作最后复核。子端取得执行许可后紧邻启动再核对新视图下的 cwd 路径和对象。任何不一致都不能改用其他对象。这个检查确定放行时的授权，不保证运行中工程内容静止。

| 可见对象 | 固定策略 |
|---|---|
| 工程 | 仅工作区映射至 `/workspace` 可持久写入，禁止设备与提权语义。相对目录为空时使用此根，绝不沿外部 Git 指针追加挂载 |
| 系统资源 | `/bin`、`/usr/bin`、`/lib`、`/usr/lib` 及存在的 `/lib64`、`/usr/lib64`、`/usr/libexec`、`/usr/include`、`/usr/share`、`/usr/local/go` 只读、禁止设备与提权。验证 `/bin/sh`、受信别名和实际动态加载所需路径，不开放整个 `/usr` 或宿主 `/etc` |
| 临时根与设备 | 新根骨架只读，`/tmp`、`/tmp/home`、`/tmp/go-build` 本次私有。只映射经句柄核对类型和设备号的 `/dev/null`、`/dev/zero`、`/dev/random`、`/dev/urandom`。不授予宿主 `/dev`、`/proc`、`/sys`、`/run`、家目录或终端 |
| 环境与输入 | 重新构造 `PATH=/usr/local/go/bin:/usr/bin:/bin`、`HOME=/tmp/home`、`TMPDIR=/tmp`、`GOCACHE=/tmp/go-build`、`LANG=C`、`LC_ALL=C`、`NO_COLOR=1`、`TERM=dumb`、`PAGER=cat`、`GIT_PAGER=cat`、`GIT_TERMINAL_PROMPT=0`。stdin 接空设备。拒绝宿主 PATH、代理、加载器、Shell 启动脚本及 EasyCode 控制变量透传 |

### 3. 只从已去权和过滤的执行线程启动

- 辅助进程是可信监督者和本空间的 PID 1。网络空间无代理、宿主网络设备或转发。内部保留本次控制通道。用户 Shell 无控制终端，只继承指向空设备和两根独立管道的标准三流。辅助入口的标准输出、错误从进程创建起接空设备，用户流写端另行传入，启动 Shell 后监督者立即关闭自己的副本。
- 可信准备路径用 [LockOSThread](https://go.dev/src/runtime/proc.go) 固定实际派生线程。准备后锁定禁止 UID 0 重新获取能力的 [securebits](https://man7.org/linux/man-pages/man7/capabilities.7.html)，按仍具备所需权限的次序清除 bounding、ambient、inheritable、permitted 与 effective 集合，验证清零与 [no_new_privs](https://man7.org/linux/man-pages/man2/PR_SET_NO_NEW_PRIVS.2const.html)。新空间的 0 只映射非特权调用者。验证放行和派生均在同一已受限线程上完成，绝不把普通调度的另一个 goroutine 当作受限启动路径。任何检查失败均不就绪。
- 对额外 FD 从取得开始设置关闭继承，核对接收后的 FD 归属和互异性。派生前以 [close_range](https://man7.org/linux/man-pages/man2/close_range.2.html) 的 `CLOSE_RANGE_CLOEXEC` 等机制保证包括调用方遗留的非标准 FD 均不能到达命令。仍需由 PID 1 使用的控制端只在其自身保留。确保普通文件、管道、套接字、宿主根和控制 FD 均无意外继承。
- [seccomp](https://man7.org/linux/man-pages/man2/seccomp.2.html) 先校验目标 ABI，拒绝其他架构与 x32。按架构明确允许必要的本地文件、计算、管道、线程、进程与信号操作，其余默认拒绝。禁止创建与连接对外套接字、间接异步网络入口、内核密钥服务、跨进程取句柄与调试、挂载和命名空间修改。只放行参数可验证的普通 [clone](https://man7.org/linux/man-pages/man2/clone.2.html) 组合，禁止改变监督归属或创建新空间。不能检查指针内容的 `clone3` 拒绝执行，可返回 `ENOSYS` 让正常线程库改用同样受限的 `clone`。验证实际 Go 启动、两种 ABI 的普通子进程与前台管道可用。
- 过滤必须在向父端报告就绪前生效，并由 Shell 与后代继承。监督者以已开通道做有界读写，不能为控制通信给命令开放创建套接字的权限。禁止将错误文本、未验证子进程提供的状态、环境变量或参数当作启动凭据。

### 4. 把放行、终止和回收纳入同一所有者

**时间与决定顺序**

[process.Owner](../../../../internal/executor/process/owner.go) 继续持有唯一执行计时器、读端、观察协程和最终等待。Linux 的 `Launcher.Start(ctx)` 只获取本地资源、创建尚未获得执行许可的辅助进程并交接句柄，绝不在此等待准备、就绪或 Shell 启动。交接前创建失败由创建者归还所有资源，已起子进程必须等待。已创建且能控制时立即移交，不在启动器中另设后台等待者。

宿主取得句柄时用已有 `Clock` 取单调起点，记录冻结期限并在启动观察协程前设定计时器。超时默认 120,000 ms，范围 1,000–600,000 ms。覆盖就绪等待、最后复核、执行和监督，不重复拨给 Shell。审批、先行布局检查、配额预留与同步创建不计入该时限，分别检查取消。展示耗时沿用 `ProcessExecution` 的更早起点。超时启动终止流程，不能承诺在截止瞬间结束阻塞的内核或存储操作。

把唯一 `process.Handle.ObserveExit` 调整为 `ObserveExit(ctx context.Context, tryRelease func() bool) error`。由 `Owner.Run` 在栈内持有本次放行和首个停止原因。Linux 观察者在就绪复核后调用一次 `tryRelease`，该函数在锁外取得时钟与上下文的最新状态，由单一决定点裁决放行、已观察到的取消或到期以及所有者已接纳的停止。先停止则不能授予许可。先授予则即使随即取消也按可能已执行处理。观察者发现已到期时同时唤醒所有者，不能依赖 Shell 自行退出。退出与停止竞争时以先确认的终态或停止原因为准，只认一次，取消和超时标志互斥。所有文件操作、时钟回调、唤醒、信号和等待在锁外。取消只禁止放行或触发终止，不能使观察者提前放弃退出确认。[Darwin](../../../../internal/tool/builtin/exec_darwin.go) 已在其启动阶段注册 kqueue 并放行，沿用原流程，接收同一签名但不走第二次许可。同步更新测试替身，不增加可选接口或第二种 owner。

**交接与证据**

```text
宿主持有 pidfd 及控制端                       私有 PID 1
     绑定身份，登记观察  ── prepare ───────→  建立视图，去权并过滤
     复核来源与时限      ←─ ready ─────────  等待单次许可
     获得执行权          ── release ───────→  复核 cwd，启动 /bin/sh -c
     持续观察            ←─ started ───────  确认 exec 成功
     接收退出证据        ←─ exited ────────  取得前台 Shell 的真实等待状态
     确认首进程结束 → 唯一 Wait → 排空与结算
```

1. 通过 [SysProcAttr.PidFD](https://go.dev/src/syscall/exec_linux.go) 随创建取得独立 pidfd，明确与 [Go 自有进程句柄](https://go.dev/src/os/pidfd_linux.go) 的分别释放责任。发送准备许可前核对身份、[退出可观察性](https://man7.org/linux/man-pages/man2/pidfd_open.2.html)与[定向信号权限](https://man7.org/linux/man-pages/man2/pidfd_send_signal.2.html)。缺少可靠身份就关闭交接，不回退为扫描或事后按裸 PID 查找。
2. 每次调用仅用一对私有、保留消息边界的本地控制端。初始化数据有明确长度上限，使用已验证的工作目录和命令字节。控制帧定长、状态有限，只允许上述顺序或启动前的固定拒绝类别。禁止传递任意描述符、底层错误或原始诊断。单一观察协程复用等待，同时观察 pidfd 和控制端。写入不得阻塞，退出同时可读时先消费已到达的完整帧。缺失、重复、截断、错序和矛盾均不得当作成功。失联或异常必须唤醒终止流程。
3. 许可仅在锁外发送一次。发出结果不明不重发。子端拒绝迟到、无效或重复许可。只按固定 argv 启动一次 `/bin/sh -c`，命令是独立参数，不拼接初始化脚本。明确区分确认未能 exec 与已启动后自行退出 125、126、127。`started` 取自可信派生成功，`exited` 取自对前台 Shell 的等待，信号退出沿用 `128 + signal`。这两种控制帧不写入 RuntimeEvent 或 JSONL。
4. PID 1 通过单一等待路径回收前台和被托管的孤儿，记录前台身份，不让通用等待抢走 Shell 状态。监督循环同时处理子进程退出、停止请求和控制端消失，不能只阻塞等待前台。Shell 正常退出立即发送证据并结束首进程。依靠 [PID 命名空间首进程的终止语义](https://man7.org/linux/man-pages/man7/pid_namespaces.7.html) 覆盖另建进程组和关闭双流的后代。主机只观察受控的这一个身份。
5. 停止先于放行时，由观察者在就绪后发送停止帧，避免提前停止被误读为准备参数。已经批准放行时，放行写入和 `Terminate(false)` 分别登记，后到的一方通过私有通道请求 PID 1 向受控命令发送 TERM。即使在复核期间已经强停，仍按 pidfd 与最终等待结果裁决。保留 250 ms 宽限，仍活动则 `Terminate(true)` 经 pidfd 对首进程发 KILL。记录请求与实际结果，信号失败先复核并发退出，强停失败时关闭父端写方向使监督者感知宿主消失并退出。通道 EOF 也用于宿主崩溃，禁止把 [PDEATHSIG](https://man7.org/linux/man-pages/man2/PR_SET_PDEATHSIG.2const.html) 单独当宿主寿命。无可靠结束证据时保持失败关闭和唯一等待责任。
6. `GroupAlive` 观察首进程身份，`ObserveExit` 不回收。所有信号结束后只由 `Wait` 回收直接子进程并释放 pidfd，之后无身份操作。退出后双流仍未结束沿用独立 1 秒排空期限，超期关闭读端并等待实际退出。写入、等待或关闭仍阻塞时，关闭调用可超时，原所有者继续持有资源与完成信号，线程租约不释放。

**结果裁决**

给 `process.Failure` 补齐内部的已确认停止、已确认未启动与移交失败后回收不明等必要分类，使用类型判断。`Owner.Run` 仅在先有明确的停止原因且等待证据一致时，将确认停止排除在普通等待失败之外。`ProcessExecution` 对 `StartError` 先分辨清理不明、取消与布局冲突，再做普通启动错误映射。`Wait` 返回成功仅用于真实已知的用户退出码。区分基础设施失败和 `ObserveExit` 自身失去观察能力。保留[既有结果校验](../../../../internal/tool/exec_result.go)和对外词表。

| 已确认证据 | 结论 |
|---|---|
| 平台未编入适配、私有布局冲突、隔离或策略前提不满足、普通进程创建失败，均能证明未执行 | 分别为 `unsupported_platform`、`unsafe_storage_layout`、`sandbox_unavailable`、`process_start_failed`。不添加用户退出码 |
| 用户进程实际退出且未先接纳停止，受控资源已收口 | `success/ok` 与实际退出码。保留非零状态，不解读输出关键词 |
| 已接纳取消或超时，确认未放行，或已获得正常退出证据，或已确认本次定向强停生效 | 清理完成后为 `cancelled` 或 `timed_out`。只有真实 Shell 状态才设置 `ExitKnown`，否则 `false` 与占位值 0。只有发信号的请求记录不够 |
| 许可后丢失或矛盾证据，首进程意外消失，进程或双流清理不可确认 | 不确定优先，返回 `outcome_uncertain/process_cleanup_uncertain`，排空超期用 `output_cleanup_incomplete`。有真实前台退出码也不能覆盖不确定状态 |
| 已确认命令结果，只有保存、丢弃或关闭失败 | 独立反映流的保存状态或宿主清理失败，不改变进程结果，不重做命令 |

### 5. 让用户在决定前看清范围，在结束后看清证据

[内联审批](../../../../internal/tui/command_approval.go)复用 [Runtime 已发出的说明](../../../../internal/runtime/approval.go)。只读全览展示完整说明和私有输出额度，界面不再维护一份定额或解析英文文案。

```text
Shell approval #2 · Waiting
Previous #1  sh ./test.sh  Allowed once · Sandbox unavailable
$ sh ./test.sh
In src · 120000 ms · Foreground · Workspace writes · No network
Detached processes may survive
  Yes, allow once
> No
  Abort turn
↑↓ choose · Enter decide · Tab feedback · Ctrl+G review · Esc/Ctrl+C stop
```

- 根目录显示 `.`，不更改实际输入。Ctrl+G 切到全览，再按一次返回。页面按原文显示完整 `Reason`，保留改写来源。用不同栏标区分命令与说明，按[组合字符的终端列宽](../../../../internal/tui/composer_layout.go)折行。目录省略时，由[终端实际绘制的帧](../../../../internal/tui/terminal_frame.go)确认连续展示范围。跳过中段不能批准。
- [按键](../../../../internal/tui/chat_keys.go)和[渲染](../../../../internal/tui/approval_view.go)共用纯内存布局判断，复用改写审批的尺寸保护。无法容纳必要信息、当前决定与可滚动正文时，只允许调整尺寸、退出反馈或中断。恢复尺寸保留原选择，提交后等待匹配的响应。普通拒绝保留草稿，模型须以新调用重新请求。
- 活动主线沿用 `Waiting`、`Running`、紧凑摘要和最多三行近期用户输出。运行态表示执行器工作中，不代表 Shell 已成功启动。Ctrl+C 定向中断，等待真实终态后恢复输入。审批拒绝、同步检查阻断、取消、超时、非零退出和保存状态走各自现有投影。

**已合入的交互变更**

| 主线变更 | 复用的行为 |
|---|---|
| `redesign-command-approval-experience` | `prepareCommand` 已把完整 `Reason` 放入 Ctrl+G 审阅，`commandPanel` 保留底部确认区、审批序号、上次结果、目录阅读进度与尺寸保护。复用它们，避免再次附加额度、重建弹窗或替换既有选项文案。连续同摘要请求需按调用身份分开 |
| `improve-chat-visual-hierarchy` | [上次决定](../../../../internal/tui/command_decision.go)、主线和详情共用已确认的启动限制分类。指引只出现在结果开头。保留窄屏、无色和已有短输出行为 |
| `fix-exec-root-workdir` | 直接消费 [Exec 输入](../../../../internal/tool/exec_input.go) 对省略、空串和 `.` 统一生成的根目录候选，原生参数仍由各自协议保存 |

[主线](../../../../internal/tui/tool_presenter.go)保留稳定类别。[Ctrl+O 详情](../../../../internal/tui/transcript_browser_view.go)用[历史查询](../../../../internal/app/transcript_queries.go)和实时投影共有的 `ToolShell`、`Status`、`Code`、`ExitKnown` 与退出码决定说明。仅在结果视图首段插入一次本地可滚动说明，保持源字节偏移、返回位置、已保存双流分页与草稿。禁止按当前 OS、诊断、模型预览或 stderr 匹配历史原因。先判不确定，再判取消、超时和启动失败，最后显示真实退出。

| 状态 | 详情或动作 |
|---|---|
| `unsupported_platform` | `The build used for this request did not support shell commands.` |
| `sandbox_unavailable` | 状态为 `Sandbox unavailable`，说明为 `Check host isolation support.` |
| `unsafe_storage_layout` | `Keep private storage and configuration outside command-visible paths.` |
| `process_start_failed` | `The command could not start. Check the working directory and shell availability.` |
| 已知退出或独立保存失败 | 保留 `exit 2`、`exit 125` 等真实结论和保存标记，不追加启动故障文案 |
| `outcome_uncertain` | `Command outcome unknown. Inspect the workspace before continuing.` 不提供重试操作 |

[离线报告](../../../../cmd/easycode/doctor.go)继续显示 `Build support only. Permissions and execution not tested.`。Linux amd64、arm64 的 `Command sandbox` 为 `supported`，`Hook process` 为 `unsupported`。Darwin 两者支持，其他无适配构建两者不支持。配置无效仍保留首个错误与报告，特权账号或受限主机不改变构建事实。启动、查看历史、构造、渲染和诊断均不启动探测程序。

### 6. 分开结算进程、输出和原生历史

- `ProcessExecution.Run` 继续在进程创建前申请捕获以保留第一字节。收到捕获后由它独占 `Finish` 与 `Close`。尚未移交、没有流生产者的启动失败仅归还已取得的资源，不能伪造 EOF 或按名清扫。真实流已经接管时，所有提前退出路径先等待写者结束，再统一按每流实际 EOF 和保存需要结算。隔离拒绝且两流确认空时走 `Finish(true, true, false)`，再关闭。未确认结束的流不得走空流丢弃。残留继续计入有效占用，只能由本线程持有租约并校验日志后的维护方处理。
- 复用[私有输出契约](../../../specs/session/output-artifacts/spec.md)。每流内存 512 KiB，模型预览以批准时的实际 allowance 为准且不超过 256 KiB，先 stdout 后 stderr。每流保存上限 16 MiB、每次 32 MiB、每线程 256 MiB、全根 1 GiB。超限、保存故障或中断均继续排空，按实际完整性报告。同步和发布成功只产生候选，结果持久化与本线程授权完成后才可读取。独立的丢弃或归还错误沿 `Store` 的清理通道报告，不覆盖退出结论。`process.Owner.Done` 不等于外层 `ProcessExecution.Done`，后者还须等待归还完成。
- 按[审批恢复契约](../../../specs/tool/approval/spec.md)处理。仅有 ready、批准后无开始、开始后无结果分别补 `session_interrupted_before_approval`、`session_interrupted_before_execution`、`outcome_uncertain`，保持原调用身份并以 `turn_failed` 关闭旧轮。已有结果且原生输出未提交则复用冻结输出。恢复不重新准备旧命令、查询旧 PID、重新询问或通过留存文件推断成功。
- 不确定时立即阻止后续工具和采样。日志健康时持久化不确定结果，依次配对剩余取消调用、原生输出与唯一失败终态。日志提交不可确认则保留失败关闭，不宣称成功。进度和控制信息不持久化。比较同一份历史分出的连续和恢复请求，核对原生项顺序、规范字节和 fingerprint，避免将独立运行的时间差计入比较。

### 7. 验收以独立证据为准

| 阶段 | 通过证据 | 不能作为通过依据 |
|---|---|---|
| Linux amd64 和 arm64 各自原生验证 | 非特权账号在短期隔离工程中从子目录实际运行 `sh ./test.sh`，按文件内容断言。改变输入后真实退出 2，再恢复为 0。核对用户标记、持久写入、空 stdin 和退出证据 | 交叉编译、只运行辅助程序、只有拒绝、跳过或由宿主先运行测试 |
| 来源与通信边界 | 用屏障替换目录、系统来源和配置。额外挂载的上下层分别放哨兵。用同一无秘密夹具先确认受控服务可达，再验证受限命令和后代确实运行、观察到拒绝且服务未收到连接。包含工作区内 Unix 套接字与预留非标准 FD | 只检查无输出、程序缺失、服务未监听、凭据未正确设为对照或外部网络本就不可用 |
| 生命周期 | 通过可控时钟、就绪屏障、独立进程身份或持锁见证，覆盖许可两侧取消、快速退出、TERM 无效、宿主退出、后代换组及断开输出、强停失败与读写阻塞。资源归还之前无法继续下一轮 | 依赖 sleep、按命令名搜索进程、只看 EOF、只观察到信号发送或用测试夹具代为清理后宣称正常 |
| 两家协议及交互 | 复用 [App 的批准执行循环](../../../../internal/app/exec_interactive_unix_test.go)和本地双协议服务，验证读、改、测试、续写与无重跑恢复。在每个目标架构完成原生执行，在真实 Linux 宿主 PTY 验证焦点、窄屏、中断、分页和退出恢复 | 只检查 prompt、用一种 Provider 推断另一种、将宿主 PTY 交给命令或以静态快照代替终端恢复 |
| 成本与平台 | 分别记录预留、创建、隔离准备、执行、退出和清理耗时。macOS 走现有 smoke，原生 Linux 另跑质量门与正向验收，受限环境验证零执行。核对 [构造约束](../../../../internal/architecture/current_contract_test.go) 覆盖两种 Linux ABI | 扩大脚本或 fixture 预算、无理由增加默认 race、把原生 Linux 验收塞进仅限 macOS 的 `make smoke` |

基线为业务 Go 112,544 行、测试 Go 75,901 行，脚本 4,933 行已满。优先扩充已有用例。普通测试验证平台分派、可控的拒绝与所有权。单独原生验收必须要求实际成功，任何目标未具备条件均标未通过或未验证，不能以跳过计入。详细顺序见[实施任务](tasks.md)。

## Risks / Trade-offs

- **发行版、容器和内核策略不同** → 只按实际可建立的隔离给出执行结论。常规聊天、只读工具和配置检查不能因为缺少命令隔离而新增启动探测。运行时拒绝须与构建不支持分开。
- **自建隔离路径需要持续维护** → 固定一套策略，先做原生可行性验证，禁止多后端自动尝试。任一必需边界不可成立时先修订方案再实施。只交叉编译的架构不宣称原生通过。
- **工具链依赖未暴露的目录、联网或系统接口** → 文档标明首批离线范围。真实工具退出时保留结果，不以扩展环境继承、放开宿主目录或豁免过滤排障。
- **宿主和命令并发退出** → 绑定身份、记录唯一许可、分离命令状态与监控状态，回收确认前禁止重用进程身份。受控进程结束不代表磁盘清理已经完成。
- **连续请求摘要相同会混淆结果** → 通过调用身份关联回执。复验上一条失败、当前默认拒绝、迟到决定和真实终端绘制。

## Migration Plan

先验证 Linux 执行边界，再接通命令装配、构建报告和界面，最后联合验收。未经验收不得将 F10 标为已交付。运行时不安装依赖、不修改系统策略、不启动常驻进程。无需数据迁移、格式或版本分支。若需回退，停止接纳新命令并等待活动所有者收口，整体撤回本次平台实现及支持声明，恢复 Linux 的拒绝执行路径。既有审批不复用，既有日志不重写。
