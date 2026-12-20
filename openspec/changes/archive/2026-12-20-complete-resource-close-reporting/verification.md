# G25 验收记录

接入前 P 98566、T 65663，2P−3T 为 143。复用 D1–D5 的连接、捕获、候选与诊断用例。dial 或 exchange 持有活跃连接，空闲由 stop 收回。Store.start 在移交前持有申请资源，Exec 及 G23 只读提交者在原生产者退出后结算并归还。chatShutdown 在等使用者退出后关 Store 和 Provider，超时已消费的关闭结果由 earlier 带入。G20 单次成功仅走独立诊断。

修复前定向失败。正常 peer-close 被误报，注入故障后底层实际关一次，后继连接健康，最终客户端却返回成功。搜索在数据关闭失败时仍调用发布并给出引用，命令非空失败前缀仍为 partial/write_failed。同步失败、无需发布、提前退出和发布后目录归还故障均未抵达 Store。

现有 WSClient 与 WebSocket 定向用例通过。断开后流错误仍可见，正常 peer-close 不报清理失败。失败连接和后续健康连接各物理关闭一次，实例只保留固定错误。首轮关闭先向全部登记者发出取消，再关闭和等待。普通请求体或启动失败立即清空续写资格，摘要只在启动成功后移交。Provider.Close 已对 HTTP 与 WebSocket 两项结算，握手降级及 create 次数保持原约束。

定向回归通过。Sync 失败与随后的文件归还失败分别到达保存状态和 Store，非空 partial 前缀关闭失败不发布，另一流实际字节仍在。Exec 与搜索仍由原提交者等待并归还。覆盖阻塞发布、真实 lease、无效搜索材料、单次输出失败和宿主超时升级，Provider 失败与 writer 失败在同一最终结果中各保留一次。darwin/arm64 原生构建及 linux/amd64、windows/amd64 交叉构建通过，Windows 仍拒绝不支持的捕获申请。

一次性 Go overlay 在真实文件操作边界注入故障。覆盖 accounting 归还、预留打开、预留 Sync、第二条流失败，原申请错误未丢失，guard 与已创建的预留可重新加锁。G24 联测通过实际 PickerOpen 和同一 artifactOutputStore 注入候选 Store 关闭或来源 TextCapture 归还失败，均未激活目标，目标日志不变、无在线请求、双方 lease 可重新取得。探针在仓库外，不进入默认测试或生产构建。

正式门禁已覆盖两种来源的配额与真实进程、发布失败、回读完整性、权限和清理用例。独立 race 探针在取消后放行晚到的握手，同时等待两个客户端关闭，验证未移交连接只关闭一次、失败隔离，以及仅含已关闭和含独立失败的两种错误。

首轮 Staticcheck 因相同的两次 Close 断言报错，改为比较首次结果和重复关闭的返回值之后完整重跑。G25 的默认 race 清单与其余三项相同。联合回归中退役故障用例低于 Go 的 0.01 秒报告精度，捕获归还用例 0.15 秒，扩展后的搜索发布用例共 0.15 秒。详见下方联合复审。

整树 P 98653（净变化 87），T 65765（净变化 102），2P−3T = 11。脚本与 fixture 无变化。OpenSpec 严格校验、分支和差异检查通过。make verify 通过，普通 793 项、选定 race 73 项，共 71.671 秒。原生 macOS arm64 make smoke 通过 61 项，耗时 35.934 秒，56 项报告终端恢复，另有 5 项插件场景。未运行其他原生平台及全量 race。

## 联合复审

- 2026-12-20 以当前实现对 8 个包执行一次 `go test -count=1` 定向回归。25 个顶层测试全通过，无跳过。覆盖 macOS 实际管道和租约、双协议崩溃切点、恢复后原生请求、手动压缩、读批次取消、Write 与 Exec 不确定结果、摘要隔离、终态交付及界面回源。
- 从 [G22](../2026-12-20-enforce-thread-invocation-identity/verification.md) 的整批身份判重追到 [G23](../2026-12-20-centralize-runtime-failure-decisions/verification.md) 的配对及封存。原子封锁只有一个写入口，不确定性仅在本次独占调用退出后直接识别。补记时复核安装证据和 writer，追加或观察失败都没有第二个提交入口。
- 对照 [G24](../2026-12-20-encapsulate-session-recovery-obligations/verification.md) 的独立义务及交接，恢复只依赖真实日志。只读批次不转交捕获所有权，Store 清理故障不会变成执行不确定。接管前候选清理失败和接管后来源关闭失败均由宿主结束，未激活目标不执行工具或在线采样。
- 使用隔离 HOME、临时合成文件和 DeepSeek 的 `deepseek-flash`，分别通过 OpenAI Responses 和 Anthropic Messages 运行真实 CLI。每种协议各执行一次 `--print` 和一次新进程 `--continue --print`。四次均退出 0，答案精确匹配，第二轮保留第一轮随机文本。每条日志两组不同的本地 ID，Ready 与 Result 顺序一致，两个成功终态，序号连续，旧前缀逐字节保留。检查输出和临时文件未见提供的凭据，已删除临时会话。真实服务覆盖正常续写，故障使用本地可控替身，未使用 OpenAI 或 Anthropic 官方托管服务。
- [路线图](../../../../docs/roadmap/architecture-governance.md#g22g25-联合复审)已回写各项实测成本和适用范围。未发现正确性或资源所有权阻断项。G26 未实施，继续暂停功能开发，恢复须单独决定。

## 实现复审

2026-12-20 联合复审在未移交的申请路径复现两处遗漏。

- 创建预留失败或只写入部分内容时，空目录或残缺预留会让同一存储根后续无关申请也失败。现在只在数据流尚未打开且对账锁仍归申请方持有时撤销本次未完成预留。目录项与已打开描述符的设备号和 inode 必须一致。未取得可验证目录、发现替换或无法确认旧预留时仍保守拒绝，不扫描删除其他对象。
- 打开线程存储失败时，原本只保留业务错误。现在单独向 G24 的恢复尝试及装配回滚传递固定的关闭失败，保留原业务分类，底层路径不传给宿主。已经移交的 Store 沿用自己的最终关闭出口。

TestReservationRollbackKeepsUnrelatedAllocationsAvailable 在真实目录写入残缺预留并验证撤销后可再次申请，耗时 0.06 秒。额外使用临时 Go overlay 在实际 Start 和 Open 路径注入创建失败、短写、替换、同步与归还失败，复查第二流、对账锁、接收前候选及接收后来源。被替换的文件保留原字节，未激活目标不采样。未将故障开关、原始日志或额外脚本写入仓库。

**四项合验。** [G22](../2026-12-20-enforce-thread-invocation-identity/verification.md#实现复审)、[G23](../2026-12-20-centralize-runtime-failure-decisions/verification.md#实现复审)、[G24](../2026-12-20-encapsulate-session-recovery-obligations/verification.md#实现复审) 与 G25 共 56 项任务完成，四项已于 2026-12-20 同步主规格并归档。归档前 OpenSpec 严格校验 87/87。make verify 通过，普通 795 项、选定 race 73 项，73.813 秒。macOS arm64 原生 make smoke 61/61，34.771 秒，56 项恢复终端，另有 5 项插件场景。定向联合回归覆盖 8 个包、35 项顶层测试，无跳过。三平台构建通过，Linux、Windows 只做 amd64 交叉构建，未执行全量 race。

**真实端到端。** 在隔离目录用当前构建的 CLI 和 DeepSeek `deepseek-flash` 运行 OpenAI Responses 和 Anthropic Messages。每种协议各一次新进程单轮和一次新进程 `--continue`，共四次退出 0。每轮各读一个合成文件，第二轮精确返回两轮随机文本。每线程两个成功终态、两个不同本地身份、Ready 和 Result 按序配对、序号连续、旧日志前缀不变。凭据未出现在检查的输出或临时文件中，会话已清理。真实服务只验证正常路径，未调用 OpenAI 或 Anthropic 官方托管模型。
