# F10 验收结论

2026-12-27，在 `feat/linux-command-sandbox` 独立工作树完成。首轮基线 `3e8dd660`，随后合入 `origin/main@a4e68293`。三份增量规格共 7 项需求、31 个场景。复跑入口见[测试说明](../../../../docs/testing.md#linux-前台命令验收)。

## 初次验收的执行与交互

- 两个隔离的 Alpine Linux 客户机均运行 `7.3.9-0-virt` 内核和目标架构二进制。arm64 使用 HVF 硬件虚拟化，amd64 使用 QEMU TCG 整机模拟。以 UID/GID 1001 运行前台命令与宿主 PTY。仅在一次性客户机内准备挂载、身份和受限对照。
- 两端均从子目录按输入跑 `sh ./test.sh`，退出依次为 0、2、0。验证真实退出 125、空 stdin、临时目录隔离、双流分离和持久写入。替换工作区、目录或系统根，增加子挂载、绑定别名，改用特权身份或关闭用户命名空间时均未执行用户命令。工具链保留打包者属主时拒绝，改为系统所有后复验成功。
- 对照可连接的回环、非回环测试地址与工作区 Unix 套接字，受限程序和后代收到明确拒绝，服务端无新增连接。核对非标准句柄、普通线程与子进程、禁止新命名空间及 amd64 的 x32 调用。换组且关闭输出的后代在前台结束或宿主消失后释放独占锁。TERM 无效时取消和超时均收口。
- 验证准备帧截断、启动前撤回来源、移走 Shell、放行后失去退出回执和句柄归还。以控制帧和真实等待状态区分启动失败、已确认停止和 `outcome_uncertain`。故障注入覆盖许可前后取消、强停失败、唯一等待、阻塞写入、独立清理失败与回合关闭。
- 两端用本地 Messages 和 Responses 服务验证读、改、批准、执行、17,000,000 字节输出、前缀与另一流回读、原生续写。按 `tool_call_ready`、`tool_approval_decided`、`tool_execution_started`、`tool_call_result` 分别恢复，检查补偿和禁止重跑。复用两家 `TestExecNativeResultsRestoreExactly` 检查原生顺序、请求和缓存。没有使用线上模型、真实凭据或公网测试目标。
- arm64 的真实 CLI 另以两家本地协议分别运行 `--print`、`--json`、`--json --input-format stream-json`。六组均按原调用配对 `approval_required`，无运行进度、命令标记或批准界面，能继续生成最终答复。
- 两端均用真实 CLI 和 Linux PTY 验证默认拒绝、Tab 反馈、缩到 28×12 禁止批准、恢复 88×24 保留选择、批准后退出 2、Ctrl+O 保存输出跨 64 KiB 翻页、Tab 换流、`--continue` 后回看、Ctrl+C 中断和终端属性恢复。中断以只在命令输出中出现的标记和工作区文件为准。

## 初次验收的成本与质量门

同一离线脚本的单次分段观测，单位为毫秒。创建含来源校验，准备含最终复查，回收从收到前台退出证据算起。模拟 CPU 耗时不用于比较架构性能。

| 客户机 | 预留 | 创建 | 隔离准备 | Shell 启动 | 运行 | 首进程回收 | 排空与归还 |
|---|---:|---:|---:|---:|---:|---:|---:|
| arm64 | 0.086 | 0.869 | 1.297 | 0.115 | 0.491 | 0.136 | 0.042 |
| amd64 | 7.217 | 21.525 | 58.482 | 2.444 | 12.741 | 4.150 | 2.272 |

- macOS 的 `make branch-check`、`make verify`（95.548 秒）、`make smoke`（61/61，35.246 秒）通过。Linux arm64 的 `make verify`（88.934 秒）通过。两平台均执行默认 race 清单，另行对进程放行、执行与捕获阻塞路径执行定向 race。`openspec validate --all --strict` 通过 93/93。
- 业务 Go 114,101 行（+1,557），测试 Go 76,330 行（+429），比例 1.4948:1。脚本仍为 4,933 行，未增加 fixture 或默认 race 入口。新增专项前台用例约 2.04 秒（arm64）和 2.87 秒（amd64），主要验证真实停止、放行前复查和目录替换，独立于默认测试。双协议用例复用原 Darwin 断言。
- Linux amd64 另通过全仓 vet、Staticcheck 和专项执行，未在该模拟架构重复全仓 `make verify`。Linux riscv64、Windows amd64、FreeBSD amd64 完成交叉构建，选中无适配路径。Linux 386 的额外构建受现有 Sonic 32 位限制阻断。当时未验证其他发行版、物理 amd64 主机或 Windows 原生终端，后续 Ubuntu 真机结果见下文。

## 合入主线后的复验

- 独立分支快进至 `a4e68293`。恢复 F10 时解决六处审批文件和两处文档冲突，保留内联确认、Ctrl+G 全览、实际绘制检查及根目录 `.` 归一化。两家协议的读改执行与四个恢复边界均复验通过。
- 第一轮复现同摘要的上一条启动失败只显示 `Failed`，以及停止帧先于准备参数导致误报清理不确定。第二轮用 pidfd 确认宽限期内已强停，复现迟到写入覆盖停止结论。修正后核对[调用身份与上次结果](../../../../internal/tui/command_test.go)、[真实进程取消](../../../../internal/tool/builtin/sandbox_native_linux_test.go)、交接顺序、必需来源和双流回收，未发现新的阻塞问题。
- 单独运行的提前取消回归，arm64 耗时不足 0.01 秒，amd64 模拟耗时 0.28 秒。两端均验证正常前台执行、超时和中断，特权身份和关闭用户命名空间均拒绝。真实 Linux PTY 验证默认拒绝及反馈、Ctrl+G 额度与禁止提交、24×10 不能盲批、恢复 88×24 保留选择、批准后退出 2、跨 64 KiB 回读和换流、`--continue` 后查看历史、中断和终端属性恢复。
- 最终 `make branch-check`、macOS `make verify`（90.250 秒）、原生 `make smoke`（61/61，38.983 秒）及 Linux arm64 `make verify`（88.773 秒）通过。另跑 Linux arm64 执行与所有者的定向 race、Linux amd64 全仓 vet 和 Staticcheck，并交叉构建 Linux riscv64、Windows amd64 和 FreeBSD amd64。`openspec validate --all --strict` 通过 100/100，任务 30/30。
- 合入后业务 Go 119,237 行，测试 Go 77,818 行，比例 1.5323:1。测试脚本 4,930 行，预算 4,933 行。平台限制沿用初次验收记录。Linux Hook、宿主 Git 审阅、后台命令和子进程 PTY 均未启用。

## Ubuntu amd64 真机复验

- 2026-12-27 在 Ubuntu 24.04.4 LTS、内核 `7.0.0-44-generic`、ext4 上用 Go 1.24.13 离线构建。普通账号无有效能力。默认 AppArmor 限制开启时，`doctor` 报告构建支持，实际执行返回 `sandbox_unavailable`，未生成文件。两个协议的真实 PTY 都显示上一条失败原因，新请求仍默认拒绝。
- 参考 Claude Code 的依赖提示和 Codex 的最小命令预检。真机系统 Bubblewrap 0.9.0 运行最小命令也被拒绝。按 [Ubuntu 应用级策略](https://documentation.ubuntu.com/release-notes/24.04/#unprivileged-user-namespace-restrictions)，仅为校验过摘要且普通用户不可修改的 CLI、builtin 和 app 测试程序临时加载 `userns` 规则。测试进程保持普通身份，未修改全局策略。
- 提前取消、强停、超时、目录替换和私有来源校验通过。使用两家本地模拟服务验证读改执行、四个恢复边界和真实 CLI 的默认拒绝、反馈、全览、窄屏、单次批准、退出 2、跨页与双流、恢复、中断及终端还原。宿主回环和 Unix 套接字能连通，命令及后代均被拒绝。检查无额外句柄，另起会话的后代在前台结束后释放独占锁。
- [大输出恢复](../../../../internal/app/artifact_resume_unix_test.go)首轮因 Ubuntu 的 `awk` 链接穿过不可见的 `/etc/alternatives` 失败。改用临时工程中确定的 17,000,000 字节输入，读根和断言保持不变。单独对新 app 测试程序复验通过，Responses 用时 0.55 秒，Messages 用时 0.35 秒。卸载全部临时规则并删除副本后，原程序重新得到预期拒绝，远端临时目录已清理。
- 修正后真机 `go mod verify` 和 `make verify`（48.643 秒）通过。本地 `make branch-check`、`make verify`（71.318 秒）及 macOS `make smoke`（61/61，37.162 秒）通过。业务和测试 Go 行数为 119,237 和 77,820，比例 1.5322:1。未安装常驻服务或永久策略，未调用线上模型。
