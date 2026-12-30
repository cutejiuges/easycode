# Ubuntu Shell 启动验证

## 1.1 手装版基线 · 2026-12-29

通过。以普通账号复核[设计中的 P0](design.md)，PATH 仅命中 `/usr/local/bin/easycode`。Ubuntu 24.04.4 amd64，内核 `7.0.0-44-generic`，AppArmor `4.0.1really4.0.1-0ubuntu0.24.04.5`，解析器 4.0.1。程序、临时工作区和拟安装位置同在 ext4，proc、sysfs 和 securityfs 已挂载。手装程序为静态 Go 1.24.13、amd64 v1、CGO_ENABLED=0，真机非交互 PATH 无 Go，工作树工具链为 Go 1.24.13。无证据能将手装版等同当前源码、G29 测试副本或未来受管包。

程序与 `/etc/apparmor.d/usr.local.bin.easycode` 均由 root 持有，权限分别为 0755、0644，SHA-256 前缀分别为 `7504c1170eb1dea4`、`51415d510b4d8080`。内核中本应用条目为 `easycode`、`unconfined`，sha256 和 raw_sha256 前缀分别为 `26ddb1630879ce52`、`fbe6f6c102837301`，raw_abi 为 v5，attach 显示 `<unknown>`。这些值分别标识观测对象，不能互相替代。

同机同账号，4 个可用 CPU，采样前后一分钟负载 0.02、0.17。5 个独立的私有 HOME、工作区与真实 136×44 PTY 会话，使用回环 Responses 模拟服务。每个新 CLI 依次批准两次相同的 Shell 命令，第三次在 Shell 写入就绪管道、等待放行时按 Esc。冷、暖指进程内首调和次调，保留系统页缓存。下表为中位数和范围，每格 5 个样本。

| 观测区间 | 首调（ms） | 次调（ms） |
| --- | ---: | ---: |
| 确认批准到收到 Shell 就绪字节 | 53.861（46.474–58.031） | 38.557（37.164–39.150） |
| Shell 退出到隔离辅助进程退出，均通过 pidfd 观察 | 1.564（1.290–3.287） | 1.453（1.127–1.941） |
| Shell 退出到回环服务收到续写请求，含结果提交和请求开销 | 63.832（62.849–67.814） | 11.090（10.367–11.871） |

Esc 到辅助进程退出为 49.144 ms（49.052–50.112），到界面重新显示空闲提示为 328.842 ms（324.909–341.634）。对 CLI 调用 wait4 取得的峰值 RSS 为 41,400 KiB（40,656–42,504），不累加各进程。10 次正常结果均核对调用配对、固定输出、退出码 0 和未超时未取消。5 次取消均观察到 Shell 和辅助进程退出，未追加模型请求。每轮确认 CLI 无子进程，每个会话均正常退出、终端属性复原、私有目录删除。此处只记录改前值，不能据此计算受管实现的性能差异。

## 1.2 加载前判定 · 同一台 Ubuntu amd64

**未通过，停止在加载前。** 按[安装规格](specs/engineering/ubuntu-shell-installation/spec.md)，必须先证明内核能约束所有进入准备域的路径。现有整程序宽授权已构成安装冲突。以下另列新授权本身缺少的证据。没有观察到越权，也没有对这台日常主机施加试验策略。

| 预期 | 只读核对和对照 | 判定 |
| --- | --- | --- |
| 非授权进程不得取得准备权限 | 运行内核与已安装模块均对应 `linux-hwe-7.0 7.0.0-44.44~24.04.1`。securityfs 报告 `policy/unconfined_restrictions/change_profile=yes`，支持 change_onexec 和 stack。现场 `kernel.apparmor_restrict_unprivileged_userns=1`，`kernel.apparmor_restrict_unprivileged_unconfined=0`。 | 具备切域限制能力，但该组合下不能依赖下述强制叠加机制。未证实存在覆盖所有入口的等效约束。 |
| 直接调用、同 UID 干预和外部既有授权均不能外借 | 普通调用方处于初始策略命名空间，未叠加，标签为 `unconfined`、CapEff=0。手装 CLI、辅助进程和 Shell 均为 `easycode (unconfined)`。辅助进程和 Shell 主线程为 CapEff=0、NoNewPrivs=1、Seccomp=2。[Yama](https://docs.kernel.org/admin-guide/LSM/Yama.html) 的 ptrace_scope=1 按关系限制跟踪。 | 不能从文件属主、主线程状态或跟踪限制推出内核只允许受控调用方进入准备域。既有标签也不能证明命令仍有有效准备权限。 |
| 可核对生效规则及隔离条件 | 可见策略 ABI v5–v9。本应用条目可读，但完整 profiles、模块 mode、userns_force 和 userns_complain 对普通账号均返回 EACCES。 | 未建立生效规则与受审核程序的一一对应。不可读的值保留为未知，不追加调试权限。 |
| 未授权对照保持原有限制 | [G29 同内核的历史对照](../2026-12-30-bound-artifact-quota-scan/verification.md)中，未授权的同内容测试副本返回 `sandbox_unavailable`，撤销临时授权后原路径恢复拒绝。 | 仅证明当时测试对象的拒绝。此次未重新授权或运行候选程序，不能将历史结果计入受管链验收。 |

核对了 Ubuntu [发行清单](https://launchpad.net/ubuntu/+archive/primary/+sourcefiles/linux-hwe-7.0/7.0.0-44.44~24.04.1/linux-hwe-7.0_7.0.0-44.44~24.04.1.dsc)及[对应内核补丁](https://launchpad.net/ubuntu/+archive/primary/+sourcefiles/linux-hwe-7.0/7.0.0-44.44~24.04.1/linux-hwe-7.0_7.0.0-44.44~24.04.1.diff.gz)，补丁 SHA-256 与清单一致。`security/apparmor/lsm.c` 将两个开关映射到不同状态。`domain.c` 的 `is_profile_priv_restricted_to_stack` 对默认非受限域的强制叠加判断要求第二项启用，`priv_restricted_transition` 在满足条件时合并标签。参见 [Ubuntu 安全团队说明](https://discourse.ubuntu.com/t/understanding-apparmor-user-namespace-restriction/58007)。这个判断未覆盖整条启动链，不能从单个开关反推成功或越权。

复核了[两份参考实现](design.md)中的依赖检查、启动前取消和 pidfd 退出判定。沿用了在就绪点取消、区分进程退出和结果到达的测量方法。两套 Bubblewrap 探测均不提供本方案要求的内核授权证明。

未使用 sudo，未改动程序、策略、挂载或开关。复测文件与内核条目摘要、开关和可见策略视图均一致，私有临时目录无残留。没有新授权需要撤销。1.3–1.6 未执行，arm64 未验。按设计第 1 节返回评审，取得满足上述条件的证据后才能在获准的同配置可销毁客户机继续。
