# EasyCode 踩坑与经验记录

> 本文按事件发生时记录事实，不作为当前功能清单。版本数字、工具数量、平台验收和当时未实现项需结合后续条目与[当前能力清单](capability-status.md)阅读；当前内部格式没有 canary/schema_version 等版本门禁。

## 后台通知在计时结束前被遮挡

macOS 和 Ubuntu 的真实终端测试中，调查结束后立即输入 `/compact`，再打开并关闭 Ctrl+O，同一条通知在四秒内出现三次。结算和模型交付均只有一份。原实现直到倒计时结束才消费已写出的提示。[终端帧](../../internal/tui/terminal_frame.go)现在在通知首次离开可见布局时核对写完凭据，和到期处理共用[同一确认逻辑](../../internal/tui/background_panel.go)。[回归测试](../../internal/tui/agent_view_test.go)分别在首次写完之前和之后缩小再恢复窗口，前者须补显，后者不能重播。

## 交接前的准入要直接响应父回合取消

子执行在交接后需要独立于父回合继续。若连父日志的启动写入也只通过异步回调接收取消，写入方可能在用户取消后才接收启动记录。[单项准入](../../internal/runtime/agent_handoff.go)直接沿用父取消信号和原期限，[写入屏障测试](../../internal/runtime/agent_test.go)在接收前触发取消并检查没有启动序号。另一回合等待写入时被中断，未准入的后缀也只能取消收尾。[回放测试](../../internal/session/replay_test.go)同时验证完整恢复和索引重建会拒绝后续读取的启动记录。

## 转后台时按工具能力校验回执

双协议交接测试曾在写完委派回执后无法继续。工具活动校验把所有 `backgrounded` 都当作命令，要求附带命令执行元数据。委派没有这些字段。[活动校验](../../internal/protocol/tool_saved_output.go)按能力核对回执，并保留命令独有的约束。[端到端测试](../../internal/app/agent_test.go)在子请求保持阻塞时观察父回合结束，核对原生回执只有一次，再验证结算、压缩和恢复后的报告。

## 单项停止的确认与结果

终端会合并多次刷新。选择从 A 移到 B 又回到 A，即使调用 ID 再次相同，旧帧也不能确认新选择。打开确认、选中停止和提交都要对应已写完的画面。撤销意图立即生效，新画面写完前旧回车或方向键不能落到下一层。失焦期间的重绘不能解除按键隔离。实际终端可同时交付失焦报告和回车，Bubble Tea 仅在报告位于读取末尾时识别它。读取器在报告处返回，后续字节留在原描述符。见[合并输入回归](../../internal/app/terminal_input_unix_test.go)和[终端写入与抢占测试](../../internal/tui/agent_view_test.go)。

停止请求可能与已接收的终答、详情查询或关闭并发。[执行树](../../internal/subagent/control.go)把一次性取消权和名额分开管理。核实终态即撤销取消权，关闭仍由原执行者负责。批次封锁信号可能先于父执行失效标记到达，控制循环要保留已观察的封锁原因。恢复时只有子终态、没有完成凭据且父结果缺失，仍应按 `outcome_uncertain` 处理。见[写入边界与清理](../../internal/runtime/agent_test.go)和[中断恢复](../../internal/app/agent_test.go)。

## 恢复草稿时保留已提交的输入

等待输入接纳时，技能意图和 Plan 实施正文可能先后得到确认。接纳失败后直接装回旧草稿会丢失这两项事实。待恢复的草稿也要通过写时复制接收更新，同时保留各自的浏览位置。切换线程时要一起清空这些召回窗口。没有宿主身份时，解绑转录就是释放旧窗口的时点。见[召回与迟到提交回归](../../internal/tui/composer_history_test.go)。

终端初始估排与实际报告 0×0 的含义不同。收到零尺寸后，仍用默认布局会让隐藏的搜索接受输入。搜索按编辑器实际尺寸布局，终端完成测量并显示当前选择后才可回填。见[整帧回归](../../internal/tui/snapshot_test.go)。

## Ubuntu 首用需要分开验证安装、隔离和项目

2026-12-30，Ubuntu 24.04 默认镜像上，同一候选的用户安装和系统包都能启动，但固定命令未通过原生准备。早期共享规则实验还发现，Qt Flatpak 文档另存成功时仍可能丢失配置更新。已撤销该路线。验收须用新进程读取本轮设置，与安装前、升级、重启和卸载后的结果对照。只在已有条件下使用隔离，不按文件存在或路径推断成功。详见[分项记录](../../openspec/changes/archive/2026-12-30-improve-linux-sandbox-onboarding/verification.md)。

Ubuntu 普通账号常见的 `umask 0002` 会使 Go 1.24 的 `t.TempDir()` 子目录允许组写，触发项目 Hook 来源拒绝。[命令回归](../../internal/app/exec_interactive_unix_test.go)统一复用 `privateAppTempDir` 创建受控项目，保留实际权限校验。

## Responses 输入能装进 HTTP，完整 WebSocket 帧仍可能超限

同一窗口的完整 `response.create` 需要额外的封装字节。原先普通候选只检查 HTTP，接近 16 MiB 时可能先提交输入，重连后才发现完整帧装不下。不能用当前游标或固定字节差推算是否可发送。按会话实际可用的传输复用完整编码器，在输入批次提交前检查，并保留实际发送时的最终检查。[临界回归](../../internal/provider/openai/compaction_test.go)覆盖完整帧恰满、仅 HTTP 可容纳、固定回退和失败后丢弃。

## 同批前台委派的故障与交付

后项先失败时，如果一定等到它关闭完毕再按顺序报告，前项可能已开始新的采样，父侧也可能已经递交结果。首次确认持久化或清理错误时就撤销提交资格，父 writer 在接收处检查。已接收的只按真实回执安装，全部资源仍由原持有者回收。搜索输出归还失败时，等到子存储关闭再报告会错过这条边界。读批应先封锁交付，再继续关闭剩余捕获器。见[读批回收](../../internal/runtime/search_owner_test.go)、[提交边界](../../internal/runtime/agent_test.go)和[最终同步失败](../../internal/session/writer_test.go)。

后项先完成时，等待交付的进度没有后续采样可以刷新。父收集循环用可撤销的发送分支交接，控制循环保留同一序号重试，前项终态解除等待。恢复也要区分两项。第二份日志忙或损坏时不能先修复父尾，前项缺证时也不能扔掉后项真实凭据。见[反序完成和二次中断](../../internal/app/agent_test.go)与[回放屏障](../../internal/session/replay_test.go)。

未完成的子日志也可能有多个硬链接。仅凭缺少完成记录就按缺证补偿，会在文件身份尚未确认时修改父日志。已有子日志均须在原租约下核对正式目录项和文件，确认耐久后才能修复父尾。暂存文件若在取租约前失去身份，也应立即封锁交付并保留无法确认归属的条目。见[恢复核验](../../internal/app/agent_recovery.go)和[暂存发布回归](../../internal/session/branch_publication_test.go)。

## 子线程的终答和父回合的恢复

真实模型返回工具请求后，准入、快速读取和配对可能在同一个 100 毫秒窗口内完成。如果只展示窗口内最早的记录，整个后续采样期间看不到刚完成的读取。控制循环只留最新快照，到期尝试一次非阻塞发布。父调用终态或取消清空待发内容。窄屏按整项换行，避免把 `Ctrl+O` 拆到两行。见[进度与取消回归](../../internal/runtime/agent_test.go)和[折叠行与详情回归](../../internal/tui/agent_view_test.go)。

把普通历史中的可见文字当作委派结果，会把 Responses 过程说明一同交给父模型。应按最后一次已提交采样的引用选择终答，保留普通历史的展示语义。另一个容易混淆的位置是子回合已结束但没有完成凭据。只有从原生历史重算并核实的冻结预览可以补交，单独的终态不能证明交付内容。验证见[原生选文](../../internal/provider/openai/plan_mode_test.go)和[中断前缀及双协议恢复](../../internal/app/agent_test.go)。

子采样已产生工具调用时，沿用普通回合的不可取消提交会把尚未被写入方接收的候选变成持久调用。子终答和工具候选应共用同一个取消边界，配对和清理则等待已接收操作的确定结果。可丢弃的子进度也要逐段检查，工作协程能返回时，控制循环和宿主分发仍可能阻塞。见[提交与进度回归](../../internal/runtime/agent_test.go)。另见[回放检查](../../internal/session/replay_test.go)，父回合结束只重置准入额度，不能让下一回合复用先前的子线程身份。

## 取消 MCP 审阅时的资源归属

2026-12-28 复验时，用户取消审阅后，先前已经发布的候选仍可能随迟到回执返回。面板应保留取消意图，等后台命令结算后丢弃候选。宿主一旦消费放弃确认，即使发布失败，也要立即关闭原候选持有的只读卷和缓存句柄。见[迟到回执与后台结算](../../internal/tui/mcp_test.go)及[发布失败后的回收](../../internal/extension/mcp/owner_darwin_test.go)。

## macOS 本地 MCP 的路径绑定和回环限制

2026-12-27 在 Darwin 上验证，宿主持有旧文件描述符时，另一个进程仍可经原路径打开同名替代对象。资料、脚本和依赖改为从已核验的对象采集只读视图。刷新工具不更新资料，需要断开后重新采集。参见[换绑与快照检查](../../internal/extension/mcp/snapshot_darwin_test.go)。

沙箱的 `localhost:端口` 规则仍能访问本机非回环地址的同端口服务。准备与常驻进程都禁止 IP 网络。只有宿主在单独批准后访问官方源。npm 可能为不同版本约束查询同一包，适配器在本次求解内回放核验过的元数据。受管 DNS 返回保留网段时按来源受阻处理，不能跳过目标地址校验。参见[来源边界](../../internal/extension/mcp/registry_test.go)和[离线安装](../../internal/extension/mcp/preparation_darwin_test.go)。

## Ubuntu 上的命令准备和退出要分别核实

2026-12-30 在 Ubuntu 26.04.1 上复验，系统已带受限 AppArmor 规则并不意味着已安装 Bubblewrap。系统工具的从属绑定允许接收上游事件。检查最终挂载的可选字段时仍须排除 `shared:`，四个设备按实际对象和用途核对。放行后上游挂卸载可见，见[使用边界](../usage.md#linux-执行条件)。

外层进程结束不能证明内层和用户命令都已结束。失联验收还需核对终端的最后一屏与会话事实。实测强停外层时，已写入唯一不确定终态，随后控制流关闭却覆盖了命令提示。现在复用[命令详情](../../internal/tui/command_decision.go)和原会话错误，避免将其误报为会话目录故障。

安装目录检查会在上下文取消时返回拒绝。若把所有拒绝都归为存储冲突，用户按 Esc 也可能看到 `unsafe_storage_layout`。身份交接因取消中止时，观察者还可能先于所有者进入排空。现在[存储检查](../../internal/tool/builtin/sandbox_sources_linux.go)保留取消原因，[收尾回归](../../internal/tool/builtin/process_execution_test.go)固定这一顺序，核对无用户退出码、捕获器只结算一次。

## 目录短批与取消都不能当作扫描结束

2026-12-27 复验 G29 时，在同一线程首笔预留打开前取消，旧实现仍打开剩余 1,023 笔。新实现用独立目录游标，在批次和调用之间检查上下文。正数读取可能返回短批，仍需读到 EOF。成功返回的末批也要先查取消。[对账回归](../../internal/session/artifact/store_unix_test.go)还用另一句柄验证了阻塞期间不能提前交出根锁。

首轮分批后，macOS 上目录名驻留减少，累计分配增加 21%。Go 1.24.13 的 Darwin 目录读取每次都会分配临时目录项，小目录也要再读一次确认 EOF。试过 cgo 和 Go 内部绑定，分别增加了构建分支和工具链升级风险。`unix.ReadDirent` 在 Darwin 续读会重开并跳过前若干项，不能用来追踪正在改名的暂存。最终两端[共用公开接口](../../internal/session/artifact/quota_unix.go)，保留明确的 EOF 检查。衡量代价时区分[累计分配与 GC 后存活堆](../../openspec/changes/archive/2026-12-30-bound-artifact-quota-scan/verification.md)。

2026-12-28 复查还复现了单流预留已经出现两个不同暂存 ID，先打开的暂存消失，重查只剩一个 ID 后误放行。应在打开输出前先检查整批候选，区分两条独立流和同一流的两种名称。回归见 `TestQuotaExcessBeforeStageRetry`。

同日在 Ubuntu 的 ext4 目录里，唯一的 `reservation.pending` 排在第 44 项。准备项不允许存在输出，前两个名称已证明目录损坏。此时未读到准备项，不能推断该名字已消失。[维护与对账共用的检查](../../internal/session/artifact/quota_unix.go)保留超量证据，只有读完仍未见预留时才据此报告不可用。`TestInterruptedPreparation` 固定前两个返回名称，避免依赖文件系统顺序。

## 后台命令的回执和本地结果属于不同的读取时刻

2026-12-27 验证 F12 时，超过 4 KiB 的合法改参被通用 JSON 键序检查误判。使用 Hook 的强类型解码和输入摘要校验后，回执可以完整保留来源与有效参数。大输出实测也发现，复用原命令详情时会把本地截断误标成模型已读。详情改用独立结算序号标识本地预览，旧页不能顶替新结果。回归见[交接与预算](../../internal/runtime/exec_runtime_test.go)、[通知与过期查询](../../internal/app/task_transcript_test.go)和[详情呈现](../../internal/tui/command_detail_test.go)。

复验时还发现，停止请求可能先于进程实际退出，进程退出也可能先于观察者返回。以观察到退出为界，终止宽限期仍显示正在停止，稍后到达的取消不能覆盖已确定的退出。用[进程屏障](../../internal/executor/process/owner_test.go)分别固定这两种顺序。主线和列表还要比较本地结算序号，因为迟到的原生页与本地结论可以共享相同游标。

Ubuntu 上若命令尚未到达审批就报 `hook_config_invalid`，先核对工作区和配置目录的写权限。实测 `umask 002` 生成的临时工作区允许组写。将独立测试工作区权限设为 `0700` 后即可通过来源检查。保留开发机默认配置和原有保护。

同样的权限问题会让测试在首个模型请求前结束，仍等待服务端信号就会超时。[断流用例](../../internal/app/headless_e2e_test.go)和[前台委派用例](../../internal/app/agent_test.go)统一使用 `privateAppTempDir` 隔离工作区。同步调用结束后核对请求次数，异步等待请求时也要观察提前返回。

## Ubuntu 的命令启动限制与工具路径要分开排查

2026-12-27 在 Ubuntu 24.04.4 LTS 实测，构建支持命令执行，但默认 AppArmor 策略拒绝了非特权账号的身份映射。系统 Bubblewrap 也无法完成最小启动。只给受保护的程序副本临时授权后，普通账号成功执行。参见[主机检查步骤](../usage.md#linux-执行条件)。

另一次 Shell 已经运行，两家协议却都缺少大输出引用。原因是测试使用的 `/usr/bin/awk` 经 `/etc/alternatives/awk` 跳转到 `/usr/bin/mawk`，中间目录在沙箱内不可见。[恢复测试](../../internal/app/artifact_resume_unix_test.go)改为在私有临时工程生成固定内容并用 `cat` 输出。保留 17,000,000 字节、保存前缀、流间隔离和恢复等价断言，未扩大系统读根。

2026-12-28 在同一台 Ubuntu 上复验 G29 时，预留发布成功，内核审计随后记录 `unprivileged_userns` 拒绝执行 `/proc/self/exe`。此时还没有启动 Shell。模拟服务因缺少引用返回空响应，又引出了流协议错误。现在[专项](../testing.md#linux-前台命令验收)先由同一程序做最小执行检查，模拟服务始终结束响应，再按命令终态、保存结果和原生请求逐层定位，避免把启动失败归因于配额或服务端。

## Linux 取消不能抢在准备帧之前

2026-12-27 合入主线后，在[真实 Linux 进程测试](../../internal/tool/builtin/sandbox_native_linux_test.go)中先接纳取消，再运行观察者，复现了停止帧被当作准备参数读取。另一次在复核期间用 pidfd 确认强停，迟到的写入失败仍把结果改成不确定。[控制通道](../../internal/tool/builtin/sandbox_control_linux.go)现在保证准备和放行的写入顺序，放行前拒绝启动，放行后只转发一次停止。停止请求的发送结果不能代替最终等待和双流收口证据。

## Linux 切换挂载空间后要重新取得来源

2026-12-27 在 F10 验证中，父端保留的目录句柄仍指向原挂载空间。辅助进程必须在新空间无跟随地重新打开来源，比对设备号、inode 和类型，再核对当前空间挂载关系并克隆。先取得所有克隆再覆盖 `/tmp`，否则宿主临时目录下的工作区会变得不可见。PID 空间与原有 proc 挂载并存时，通过 `/proc/self/ns` 检查自身，直接拼接空间内 PID 1 可能读到挂载方的首进程。参见[目录与挂载](../../internal/tool/builtin/sandbox_mount_linux.go)和[启动交接](../../internal/tool/builtin/sandbox_init_linux.go)。

一次性镜像还复现了 `/usr/local/go` 保留打包者属主的问题。目录即使没有写权限也不满足系统所有权要求。保持相同代码和非特权调用身份，仅在镜像构造阶段按系统工具链安装该目录后，正向验收恢复通过。不要通过信任任意属主或放宽隔离条件处理该问题。

## 主线展开与审批的显示边界

主线、详情和本轮修改共享工具投影。只在主线请求附加有界命令和结果省略标记。否则本轮修改移除预览后，残留的省略标记会让长命令的审阅页校验失败。已保存的思考也要与仍在运行的 Thinking 区分，交接只用真实绑定。

终端可能合并方向键与 Enter。选择尚未画出时必须拒绝提交，PTY 应先验证选中标记，再发送确认键。审批按本轮请求身份接收回执，聊天折叠按调用身份保持，不能用摘要判断两条命令相同。见[审批与执行结果](../architecture/tool-system.md#文件与命令的确认及执行结果)。

## 编辑入口不等于更新已有文件

在合成会话中，Responses 单文件添加、带定位标题的更新和 Messages 空旧串创建都曾在 ready 前终止。泛化报错不足以反推用户那次调用的原文。两家真实服务接口在自然提问时都选过 Write，指定编辑入口后又能生成另外两种形式。应从已声明入口、完整参数和实际 wire 判断，禁止用供应商名称猜测操作。

创建时审批展示、结果预检、历史拼接和恢复均须核对真实来源。回放中普通配对也会清空当前调用列表，因此必须显式标记未执行组，避免把普通已配对或结果不确定尾部当成无工具中断。服务端 strict 要和每层对象的可省略字段对齐，客户端仍执行严格解码。参见[工具系统](../architecture/tool-system.md#工具入口与实际操作)。

## 连续出现的两次命令确认

查找编译器和编译运行是两次独立调用。即使第一条执行得很快，终端合并了中间帧，下一次确认也要保留上一条的决定和已知退出码。界面按当前轮及调用身份核对，不能用命令文字去重。只有写完当前选择的完整画面才允许回车确认。旧投递回执不能在停止失败后重新打开选择。

在本机 macOS 沙箱复验时，`command -v c++` 成功，随后 `c++` 在 `xcode-select` 读取开发目录时以 1 退出。工具正常收尾与程序以零退出是两件事。使用已安装的独立 Command Line Tools 并给编译命令指定 `DEVELOPER_DIR` 后，同一沙箱内编译运行成功。见[操作说明](../usage.md#确认一条命令)。

## 翻页要保留实际显示的交界行

一屏放得下五十条短消息时，滚动一行就换掉半页会挤走仍应可见的内容。现在以用户移动后还能看见的来源限制驱逐量，余项占用可回收的邻页槽。长回答的首尾按保存正文的字节偏移判断，避免把活动尾片段当成全文。参见[连续阅读回归](../../internal/tui/transcript_navigation_test.go)。

## 内联终端的插入点和绘制起点不同

Bubble Tea 1.3.10 增量绘制从上次末行回退并跳过不变行。仅显示系统光标会把输入法定位到状态行。现在由[输出边界](../../internal/tui/model_presentation.go)在同次写入恢复绘制起点并定位插入点，按实测尺寸和写完的画面确认。布局断言要检查光标列和最终屏幕，不能继续要求输入中间有占列的竖线。

## 命令的工作区根与相对路径段

同一条 `pwd` 在 Responses 中省略目录可以进入审批，显式传 `.` 曾触发通用 ready 错误。现由[命令参数解码](../../internal/tool/exec_input.go)在严格解码后只转换完整点号，原生历史保持服务端写法。诊断先核对实际工具类型再给出固定字段提示。仅凭旧通用错误无法还原当次入参。

## 收到 completed 仍要检查响应自身的状态

本地 Responses 服务发送完整 Patch 后，`response.completed` 同时携带 `status=failed` 和非空 `error`，原先普通会话仍弹出审批。复现时分别只保留一个冲突字段，才能发现只看状态会漏掉的错误。现在[共享归并](../../internal/provider/openai/reducer.go)在接纳用量前拒绝矛盾元数据。[HTTP 回归](../../internal/provider/openai/integration_test.go)还覆盖错误对象紧邻错类型字段的情况，解码器的底层错误可能带出相邻原文。[WebSocket 回归](../../internal/provider/openai/websocket_test.go)核对已发送的请求没有重发，下一次显式输入使用完整历史。

## 收齐一项参数后仍可能断流

本地 Messages 服务发送 Edit 的 `content_block_stop` 后断开，客户端已经看到了完整增删片段，但整次响应没有提交。只有后续真实采样结论能结束等待。此时不能调用工具、提交批准或补发请求。双协议服务在首段和收齐两处等待宿主回执，回归见[工具循环](../../internal/app/tool_loop_e2e_test.go)。macOS 终端在 32×8 时可能没有草稿行，放大后可恢复当前预览。验收需分别检查有序事件和留有显示空间的实际画面。

## 回看与实时输出的正文高度可能双向变化

在 90×20 的终端里，回到实时输出时草稿重新占行，可能跳过上一屏末尾和实时首行之间的内容。反过来，只有标题的草稿会借用 Thinking 行，向上翻页时要同时放回 Thinking 和回看提示，也可能少一行。[翻页](../../internal/tui/transcript_viewport.go)要核对新旧两屏的实际范围。面板关闭后还要按新高度更新在途正文的保护范围。[回归](../../internal/tui/transcript_markdown_test.go)检查上下翻页的交界行及暂时离屏的正文优先级。

## 跨协议分支的审阅与恢复

- 计费和发布各有一次肯定选择。相同正文和滚动位置下，选中项发生变化也需要新的实际终端写入回执。折行标记不能与选中项相同。极窄窗口下，单个字素也可能超过正文可用列数，必须先按可用列数转义再折行。见[选择器回归](../../internal/tui/chat_resume_test.go)。
- `thread_summary_forked` 自己就是目标本地第 1 条记录。父切点只能说明来源，不能用于排除本地用量，也不能作为首次恢复时的祖先读取位置。`fork_summary_started` 和 `fork_summary_finished` 属于源，失败或中断后只结算尚未确认的事实。见[恢复回归](../../internal/app/fork_summary_recovery_test.go)与[双向续写](../../internal/app/session_branch_e2e_test.go)。
- 一次生成可能已经计费，但没有可发布的正文。先核对流中起始项、拒答、完成项和终帧快照的一致性，再固定可信计量并选取终答。后续正常文本不能覆盖先前的拒答。取消不应重放请求或把新的结算当成压缩安装。见[终态回归](../../internal/provider/openai/compaction_stream_test.go)。
- 源日志合法追加和旧前缀损坏可能同时发生。先核对审阅过的前缀，确认完整后才能把新增提交当作选择过期。摘要选择过期需重新打开 `/model`。见[来源复验](../../internal/session/summary_fork_test.go)。

## 确认历史转移前要看到实际输出的每一页

Bubble Tea 能把同一次刷新前的多次更新合成最后一帧。在 32×10 的终端上连续输入 22 次 PgDn、Tab 和 Enter，原先仅按滚动位置判断会跳过未输出的披露。现在[终端输出边界](../../internal/tui/model_presentation.go)剥离内部页号，完整写入成功后才确认该页。换页、重排和重新选择都要重新确认。旧页回执、短写、写失败与无关输出都不能解锁。参见[授权交互回归](../../internal/tui/chat_resume_test.go)。

## 跨服务分支要分清源证据和目标故障

两个本机服务可以声明相同的协议和模型，甚至只相差 API 前缀。换端口后恢复被拒绝是预期行为。同服务续写测试应保留原地址，轮换凭据可在原地址验证。仅凭相同前缀不能推断相同账号。参见[启动与恢复回归](../../internal/app/headless_e2e_test.go)。

活动源已经绑定服务。审阅、回溯和普通分支重新读取时，若服务与活动实例不一致，即便行长度和 checksum 都合法也须停写。对尚未接管的目标，服务不匹配只拒绝本次恢复。参见[源绑定回归](../../internal/app/picker_branch_test.go)。

复制已验证的前缀后，目标暂存文件第一次读取失败，随后读回的摘要与源相符。这只能证明第二次读到了相同字节。把第一次的错误归到源会让健康会话停止写入。[分支暂存](../../internal/session/branch_stage.go)保留与授权见证核对的结果，分别处理目标失败和已证实的源改写。参见[等长改写和暂存读取回归](../../internal/session/branch_test.go)与[目标恢复和接管回归](../../internal/app/fresh_session_test.go)。

## 后台只读快照不能抢走模型选择器焦点

`/context` 已接纳但快照尚未送达时，用户可以打开 `/model`。快照到达后，来源会话的面板在后台就绪。如果把所有非输入框焦点都当成待处理交互，就会误关选择器。现在上下文与缓存面板允许后台更新，审批、问卷、Hook 信任和待处理输入仍优先。取消选择后回到来源面板，保留原草稿，不重复读取项目指令来源。见[挂载与迟到快照回归](../../internal/tui/context_test.go)。

## 逐字键入可能保留先前的补全选择

逐字输入 `/context` 时，`/co` 已选中 `/compact`。后者的说明包含 context，继续输入仍能命中。即使精确匹配排在第一行，按身份保留的高亮也可能让 Enter 请求压缩。一次性设置完整草稿无法复现这段选择历史。

[补全状态](../../internal/tui/completion_state.go)只在新近精确命中时对齐高亮，保留之后的手动改选。从缩写提交后撤销时，需把候选抑制绑定到原首词。否则恢复 `/co` 会自动高亮压缩。[补全回归](../../internal/tui/completion_state_test.go)检查实际提交目标、撤销和 Tab 重开。

## 已接纳的查询仍可能拦截下一次取消

接纳回执和窗口快照分别到达。两者之间若已提交下一条输入或请求切换模式，旧查询可能先消费 Esc，或在迟到的快照打开面板后截走 Ctrl+C。[查询状态](../../internal/tui/panel_query.go)在新交互取得焦点时撤销旧展示资格，保留有效的推理设置观测。[查询回归](../../internal/tui/context_test.go)在快照抵达后按 Esc，再运行待发命令，检查宿主没有收到已取消的输入。

## 目录描述符的层数未必对应逻辑路径

启动路径的祖先符号链接可能跨过实际项目中的多层目录。按实际层数从逻辑路径回退会将项目外目录名拼入指令来源。用[真实目录与别名对照](../../internal/context/projectinstructions/loader_test.go)同时核对快照字节和 revision，并在目录链打开后替换别名，确保来源无法核实时拒绝加载。

## 合并状态更新后仍需交付清理结果

快速启动失败时，观察可能从空闲 A 进入启动 B，消费者恢复前又回到 A。若只同最后发出的 A 比较，B 会滞留或界面会一直等待清理。[控制循环](../../internal/runtime/status.go)按相邻状态比较，保留最后一份待发值。[输入区](../../internal/tui/status_line.go)在新操作确认时丢弃失配的旧捕获，避免下一轮结束后又显示上一轮的设置。参见[背压回归](../../internal/runtime/status_test.go)和[唯一读取链回归](../../internal/tui/model_test.go)。

压缩的完成通知可能晚于后续 SessionStart 提交。常驻行只消费已安装的窗口，禁止用旧通知中的压缩后估算覆盖它。参见[压缩后取消回归](../../internal/tui/compaction_presentation_test.go)。

## 终端的最后一个换行也占一行

内部布局按非空尾行计数，Bubble Tea 则会保留分割后的空尾行，满屏时丢掉最上面的一行。1×1 时即使内部视图有光标，真实终端仍可能全空。[聊天宿主](../../internal/tui/session_picker_view.go)在交给渲染器前去掉拼接用的末尾换行。[边界回归](../../internal/tui/task_progress_view_test.go)同时检查可编辑和冻结状态，并用原生 PTY 验证缩放后恢复。

## 探测限额可能先被默认推理耗尽

2026-12-26，DeepSeek Messages 的最小请求收到 HTTP 200，流中只有推理块，随后以 `max_tokens` 和 `message_stop` 结束。原 16 token 上限已耗尽，连接正常仍无法证明最终文本生成。两种协议现共用[上限计算](../../internal/provider/probe.go)，最多 64 个输出 token，较低的显式限额继续生效。单独复验时 Messages 取得了文本并正常结束，模型每次推理开销可能不同。达到上限时[诊断](../../cmd/easycode/provider_probe.go)区分配置限额与探测自身的上限，不加额重发。

同次 Responses 验证中，升级 GET 返回 405，随后一个 HTTP/2 POST 成功。计数时将升级 GET、WebSocket create 和 POST 分开，并记录底层实际写入。升级阶段未发送模型与生成参数，若升级被拒且无法回退，建议应指向升级支持、路径或权限。

## Git 刷新要分别处理请求、列表与仓库身份

2026-12-26，审阅详情时按 `r` 会先查列表，再读取新详情。若在请求发出或后台查询返回时就废弃旧列表，用户在界面接纳新列表前按 Esc，可能回到一份再也打不开的列表。现在由[交互面板](../../internal/tui/workspace_diff.go)在实际安装新列表或退出时退役旧选择。取消刷新只撤销那次交付。仓库不可用、授权失效或无法确认进程清理时，面板立即清空旧列表和详情。

同一工作区的 `.git` 也可能被替换成另一个合法仓库。即使路径、来源完全相同，也不能自动接续旧详情。[仓库绑定](../../internal/tool/builtin/git_repository_darwin.go)在首个 Git 子命令前核对原仓库身份，变化时作废整份观察。验证见[刷新两阶段与乱序回执](../../internal/tui/workspace_diff_test.go)和[真实管理目录替换](../../internal/tool/builtin/git_status_darwin_test.go)。

受限 Git 在读不到子模块 HEAD 时可能成功退出却省略指向变化。即使没有 `.gitmodules`，索引也可以直接记载 Gitlink。审阅按索引核对可授权的指向，外部引用不可验证时显示部分结果。类似地，Git 可能把缺失的历史属性对象报成未设置规则，或在返回等长错误正文时回显原请求编号。显示正文前要核实规则对象和实际内容身份。见[子模块回归](../../internal/tool/builtin/git_repository_darwin_test.go)、[属性回归](../../internal/tool/builtin/git_detail_darwin_test.go)和[对象回归](../../internal/tool/builtin/git_detail_test.go)。

## 独立探测的重发、解压与关闭

2026-12-25，在 Go 1.24.13 上使用本机 HTTP/2 服务，收到完整 POST 后返回 `REFUSED_STREAM`。仅关闭 Resty 重试时，服务端仍收到两份正文。给探测的请求副本清空 `GetBody` 后，只收到一份。原字节、长度、HTTP/2 协商和普通采样保持不变。见 [HTTP 委托](../../internal/provider/transport/probe_http.go)。

Resty 即使关闭自动解析，仍会处理压缩头或输出未知编码警告。探测在解压前判定拒绝状态和流类型，单次请求丢弃外部日志，原始关闭失败与外层关闭失败在注销时合并。gzip 可能在同一次读取中同时交付终态和校验错误。若先交给缓冲区，封帧后可能误报成功。探测丢弃该次已确认损坏的字节，不为等待校验额外读取。见[关闭和解压回归](../../internal/provider/transport/close_test.go)与[进程输出检查](../../cmd/easycode/main_test.go)。

升级失败也可能留下 HTTP 连接。用 `httptrace` 跟踪两个独立客户端，旧实现中后者复用了前者被拒的握手连接。[WSClient](../../internal/provider/transport/websocket.go) 现在使用私有握手传输，不保留失败响应的空闲连接。另一次定向 race 检查发现，连接先通知完成再从登记表删除时，关闭返回后仍可能发生注销。改为先记录结果并注销，再通知连接等待者。客户端停止接纳后在锁外等待全部已登记操作完成。[回归](../../internal/provider/transport/websocket_test.go)覆盖升级拒绝、阻塞写入和最终退役。

复查时，合法的 101 在握手期限之后才返回，旧实现仍会移交给写入方。取消受阻写入时，依赖也可能在 `CloseNow` 前先关闭底层连接并丢掉错误。现在交接前复查期限，写入失败保留在首条消息中，取消排空也能取得阶段。握手与 HTTP 流共用原始关闭结果的观测。握手遇到格式错误的 Location 时，在标准库解析前移除跳转地址，保留 3xx 状态。

另有两种容易被正常请求掩盖的误判。[路径拼接](../../internal/provider/transport/client.go)若先解码，租户前缀里的 `%2F` 会变成分隔符。[Sonic 解码](../../internal/codec/json.go)若忽略大小写，未知扩展 `Status` 和 `Stop_Reason` 会覆盖两家的原生失败信息。现在按转义路径拼接，按确切名称识别原生字段，仍允许其他扩展。见 [Responses](../../internal/provider/openai/integration_test.go) 和 [Messages](../../internal/provider/anthropic/integration_test.go) 的探测回归。

## 会话选择器的提示遮挡与首次打开耗时

2026-12-25，F04 复核。在 32×7 的选择器中拒绝超长输入后，进入跨目录确认并按 Tab，原来的输入错误会覆盖继续选项，按 Enter 却仍能提交。[确认界面](../../internal/tui/session_picker_view.go)现在独占提示区域并固定选项，列表错误只在返回列表时显示。[交互回归](../../internal/tui/session_picker_test.go)还覆盖滚动到底后立即上移、尺寸变化撤销继续和连续翻屏期间提示行数稳定。

对 1,000 份短日志分批各测 5 次，首次打开曾相差约 28 毫秒。改用同一组文件、交替平衡版本顺序后，未复现同幅下降。排查时要区分派生索引是否存在、系统文件缓存和进程启动。全量协调会为每份短日志创建读取器。[加载器](../../internal/session/loader.go)按租约内已知长度限制缓冲，短行只借用到下一次读取，跨缓冲区的行单独积累。长行还需单测分配量，普通切片反复追加在大记录上会多次扩容复制。

## 服务地址中的空查询和空片段

2026-12-25，`base_url` 末尾单独的 `?` 或 `#` 会让解析结果的 `RawQuery` 或 `Fragment` 为空。仅检查内容时，`doctor` 会报告通过，一次性启动还会创建会话并发出请求。[配置校验](../../internal/config/config.go)现在检查合并后的地址中是否存在分隔符，保留路径中的 `%3F` 和 `%23`。[回归测试](../../internal/config/config_test.go)覆盖两种空值、编码路径和环境覆盖。用本地服务复验时，两种无效地址均只产生一条 JSONL 配置错误，未建会话，服务未收到请求。

## 持有目录句柄与当前产物归属

2026-12-20，`main@36d97391`。在隔离的本地 Responses 服务中，Grep 保存超出预览范围的正文，当前线程已取得 durable 引用。正常时 `ReadArtifact` 能读到指定尾部，删除文件后返回 `unavailable`。将 `artifacts` 从 0700 改为 0755，或移走后在原名创建 0700 空目录，当前进程仍返回预览外的原正文。移走根后另一进程以 `--continue` 恢复，再发起同一读取则返回 `unavailable`。没有观察到跨线程越权或 digest 绕过。

[授权入口](../../internal/app/artifact_boundary.go)先查已提交引用，该基线的 [ReadWindow](https://github.com/cutejiuges/easycode/blob/36d97391de57a6e42abdffe474aa46e962ccbbaf/internal/session/artifact/store_unix.go) 从长期持有的线程 FD 相对打开调用目录和文件。旧 FD 仍指向原目录，验证内容无法证明目录仍在当前私有根下。[G37](../../openspec/changes/archive/2026-12-20-verify-artifact-read-ownership/verification.md) 已在[读取入口](../../internal/session/artifact/read_unix.go)补齐读前和交付前的归属复核，恢复沿用冻结结果。只检查最终拒绝会漏掉已读正文的情况，须在读取回调处确认失权后从未进入。换件对照把原文件保留在备用名，在原名放入同内容且单链接的文件，避免只靠链接数就通过。真实 CLI 对照在同一进程失权、移走根及重启后均拒绝新的读取，旧结果与日志前缀保持不变。

[PR #76 主线核验](architecture-governance.md#g37-与-g34-优先子项主线交付)中，Ubuntu 通过 `TestSearchObjectsRejectReplacedLinksAndSameLengthCorruption` 和 `TestArtifactFileTypeAndPermissionsAreCheckedOnOpen`。宿主恢复用例受 Darwin 构建条件限制，证据来自 macOS 提交门禁。

## 压缩回退用例的共享超时

2026-12-20，[主线作业](https://github.com/cutejiuges/easycode/actions/runs/50605887247/job/156150984178)的 `normal-easycode-internal-app-2.jsonl` 显示 [TestPreCompactOpenAIHandshakeFallbackKeepsOneGateDecision](../../internal/app/compaction_e2e_test.go) 在 09:16:09.646 UTC 开始，09:16:19.647 于 `36d97391` 的第 147 行报告 `context deadline exceeded`，09:16:21.158 记录失败。约 10.00 秒触发取消，后约 1.51 秒是报错到测试退出的间隔，不能全算成握手等待或某项关闭耗时。

[同树 PR 作业](https://github.com/cutejiuges/easycode/actions/runs/50605520316/job/156149847084)中该用例为 0.52 秒。两次均为 Ubuntu、Go 1.24.13、4 个作业上限、每进程并行度 2、App 分 2 片。主线同时间段的另一个 App 分片及 Session 进程仍在推进，但多个独立用例明显变慢。旧测试从建服前开始共用 10 秒，[种子回合](../../internal/app/resume_e2e_test.go)自行使用后台上下文，恢复后的[会话循环](../../internal/runtime/session.go)又继承原期限。错误行只说明一次已接纳压缩在等待时观察到取消，无法区分第几次、最后事件或是否已握手。

[G34 优先子项](../../openspec/changes/archive/2026-12-20-diagnose-compaction-fallback-timeouts/verification.md)已将准备、拒绝和回退的期限分开，恢复会话由测试持有，拒绝后和成功后都校验关联空闲快照。Ubuntu arm64 同一输入下，在第二次已接纳且摘要到达时主动取消旧共享上下文，等待立即失败。改后前段已取消，后段仍能完成。故意阻塞摘要时当段约 10 秒失败，最后事件为 `compaction_summarizing`，确认处理器取消、会话退出。另在首次终态后阻塞已交付查询的回执，到期停止投递并正常回收，诊断保留 `compaction_failed`、查询次数和到期原因。仅按查询 ID 识别快照会误收其他线程的空闲事件。仅搜索请求正文片段也会漏掉丢失的助手回复。两项均已用反例核对。对照证实共享期限有干扰机制。主线当时多个进程同时变慢，尚不能确定哪一段耗尽预算、实际 Sync 延迟或是否存在终态遗漏。

另一个独立现象出现在临时 Ubuntu 的 `umask 0002` 下。旧工作区可被同组写入，Hook 在种子阶段返回 `hook_config_invalid`。改用已有的私有工作区夹具后，`0002` 和 `0022` 均通过。该故障发生在压缩接纳前，不能解释历史等待超时。保留生产权限判断。

[修订后的主线作业](https://github.com/cutejiuges/easycode/actions/runs/50627988264/job/156220145800)首次运行仍在 App 第二片第 3 个位置。准备、拒绝、回退和末次清理分别耗时 155.78、152.78、88.96、0.20 ms。先报告 `compaction_failed` 并核实 `hook_denied`，后报告 `compaction_completed`。两次都只查询一次即确认空闲，均未观察到上下文取消。目标用例 0.40 秒通过。若复发，先保存首次尝试的事件序列，按接纳、终态、查询和清理定位，避免从总耗时推断阻塞位置。

## 内联暂存清理失败

2026-12-20 在 `main@a25eba76` 的 macOS CLI、隔离 HOME 和本地 Responses 模拟服务中，只拒绝删除测试目录中的 `.stage`。正常 Glob 内联后没有残留。注入故障后仍返回成功、退出 0、stderr 为空，日志记录一次 `not_needed` 和 `turn_completed`，磁盘多出 11 字节暂存。下一进程在故障持续时以 `session_write_failed` 退出 1，没有请求模型，原日志字节未变。解除限制后可正常恢复并清除残留，保留原日志前缀和配对，没有再次执行工具。

[finishStream](../../internal/session/artifact/capture_unix.go) 原来只收集文件关闭错误，单独模拟关闭失败无法检出删除漏报。[G35](../../openspec/changes/archive/2026-12-20-report-inline-artifact-cleanup-failures/proposal.md) 在原 FD 关闭前验证归属、相对删除，分别结算清理结果。复测同一 macOS 故障，正常对照仍退出 0。仅拒绝删除时 JSON 和文本都退出 1，已交付内容不变，合并流无额外诊断。持续故障恢复没有新请求且日志字节不变，解除后只新增一个回合，原生工具配对保持一致。该对照使用无需修尾或补偿的完整回合，不能推广为所有装配失败都不会修改日志。

联合复审把同一捕获的空流和非空流放在一起验证。移走产物根后，空流清理已报错，另一流却能返回 `complete`，重开后读取为 `unavailable`。在原位置换入同长度的其他文件时，读取为 `corrupt`。现用原 FD 的身份及长度分别核对待发布暂存和目录同步后的成品，两次都检查目录链与预留。只拒绝删除时另一流仍能正常发布。

## 共享目录与独占调用目录的创建语义

2026-12-20 在已就绪的 Session 根下，仅提取建根与同步操作作为控制点，保留旧行为。让两个不同线程先后观察到 `artifacts` 缺失，先建者取得存储，后建者真实调用 `Mkdirat` 得到 `EEXIST`，旧路径直接失败。已有根上的进程配额测试不能证明首次创建安全。线程租约也无法串行化不同线程。

[G36](../../openspec/changes/archive/2026-12-20-coordinate-shared-artifact-root-creation/proposal.md) 只在共享根出现确切创建冲突后重开校验一次。[打开方](../../internal/session/artifact/store_unix.go) 首次就看到安全目录时，也可能处于创建者同步之前的窗口，必须独立同步其父目录并复核身份。确定性交错验证了创建者同步失败时另一方仍可独立成功，同步期间根被替换或取消时不创建本线程目录。不得将此规则推广到线程目录、调用目录或上层 Session 路径。

在文件句柄检查与按名复核之间放宽权限，设备号与 inode 不变。原判据仍可交付不再私有的目录，也会删除权限已变化的暂存。[共用校验](../../internal/session/artifact/reservation_unix.go)现在要求两次观测的私有属性都合格。先保留按名查询确认的 `ENOENT`，让活跃对账按原规则处理合法发布或丢弃，删除方对原名缺失仍报告失败。

## 2026-12-20　对账锁不能冻结正在写的产物

根锁串行化准入和维护，捕获器追加、发布和归还不取该锁。先读 3 字节的暂存，随后追加至 6 字节并释放锁，扫描器再发现预留空闲，就可能按过期长度准入。另一个窗口是已枚举的暂存被改名或丢弃。[计量](../../internal/session/artifact/quota_unix.go)先定整笔或实占，再读取对象，只有确认的暂存变化可有界重查。[回归](../../internal/session/artifact/store_unix_test.go)同时检查足额放行与差一字节拒绝。清理中断要先确保数据删除已同步，再删计量依据，不能让一个线程的失败阻塞整根。

复审时又复现了目录移走后继续清理、同名文件替换后沿用旧长度，以及目录同步期间新增输出却移除预留。持有 FD 只能证明原对象仍在，名字可能已指向别处。[准入](../../internal/session/artifact/store_unix.go)在交接前复核持锁对象与目录归属，[维护](../../internal/session/artifact/cleanup_unix.go)在同步后复核剩余条目，无法确认就停止后续删除。

## 2026-12-20　同一 head 的成功作业可能来自不同 PR

回查 #72，检查摘要同时列出原分支和补交分支对同一提交的两组成功作业。两次运行的关联 PR 数组都为空。按[交付核验说明](../testing.md#pr-与主线交付核验)沿详情链接核对来源、受测基线和实际检出的合并候选。#73 的受测候选与主线集成提交 SHA 不同，父提交和树一致。仓内归档、两项检查、实际主线内容和托管强制状态分别验明。

## 2026-12-20　串联 PR 要核对最终目标分支

[PR #71](https://github.com/cutejiuges/easycode/pull/71) 先合入 `main`，25 秒后 [PR #72](https://github.com/cutejiuges/easycode/pull/72) 才合入 #71 的开发分支。两项都显示已合并，主线仍缺少 G26 的 35 个文件变更。前置 PR 合入后，先核对后续 PR 的目标分支和实际差异。若后续 PR 已合入旧分支，保留原提交，像 [PR #73](https://github.com/cutejiuges/easycode/pull/73) 一样直接向 `main` 补交。合入后再核对主线文件内容，尤其是实现、测试、规格和归档是否一同到达。

## 2026-12-20　聊天切换必须分清请求、提示和候选身份

[推理设置](../../internal/tui/effort.go)原来借用当前反馈判断写入。编辑草稿会过早放行，回合代次变化又可能让已结算写入继续阻塞。按请求独立结算，仅当前交互能更新草稿。另在真实终端复现无标题 `/new` 已创建成功却无法接管。空标题表示新根未命名，不能直接当成一次非法重命名。[接收检查](../../internal/tui/chat_resume.go)仅在新根请求和候选都未命名时允许空值，继续拒绝错目标、错标题和非空历史。

## 2026-12-20　停止刷新后，面板的忙碌快照就过期了

在后台检查期间打开 `/hooks`，顶层 Esc 退出后，旧面板不再收到空闲状态。此前根模型继续使用最后一次 Busy，导致工作结束后仍无法用 Ctrl+G 查看来源或用 `/resume` 申请切换。[面板](../../internal/tui/hook_browser.go)现在只在本次浏览中使用该快照，通用控制只查询真实管理请求。[回归](../../internal/tui/hooks_test.go)先关闭再结束工作，直接检查两个入口，并以退回输入和撤销后迟到的成功回执核对限制仍然有效。

## 2026-12-20　启动记录已经写入，投影仍可能超时

同步 Post 检查的 `hook_execution_started` 已经写入，宿主安装投影时也可能返回超时。此前按取消收尾会多写一条 `tool_post_hook_completed`。现在[提交者](../../internal/runtime/post_hooks.go)在安装失败时保留已确认前缀。[回归](../../internal/runtime/post_hooks_test.go)同时核对最后一条记录和实际启动次数，防止只检查错误码而漏掉额外写入。

恢复与分支首次激活都要从[已验证前缀](../../internal/session/replay.go)取得本地调用身份。只看当前上下文会遗漏已经压缩的调用，只看成功结果会遗漏仅有 `tool_call_ready` 的调用。补偿沿用原身份，后续采样仍须判重。

## 2026-12-20　申请失败也可能影响其他线程

输出预留只写入半条时，共享配额对账会保守拒绝同一存储根内的其他申请。[申请方](../../internal/session/artifact/store_unix.go)在对账锁内核对已打开的对象，只能撤销本次创建且还没有数据流的预留和空目录。无法验证的历史对象保留给持有租约的维护过程。启动时若维护已改变目标目录，后续失败也要保留这个事实。在线交接还须分别检查候选清理结果和原会话状态。

## 2026-12-19　对端保持连接时，取消要能唤醒管道等待

读端保持打开却停止消费时，普通 Write 可能一直占住运行器和会话租约。仅关闭 Provider 无法解决。单次命令的首帧、正文、最终错误和独立诊断都可能堵塞。复制描述符仍共享阻塞位，归还前要恢复本次改动。成功终态已写出后发生的清理错误只能发往独立诊断流。用 `>result.jsonl 2>&1` 时，描述符虽不同，普通文件也会混入一行非 JSON 文本，须与管道一起核对身份。

只读管道也能复制并设置非阻塞位。借入时需核对访问方向，否则 `--print` 可能在请求已完成后才发现 stdout 不可写。macOS 上命名 FIFO 的对端关闭可能无法唤醒 poll，匿名管道测试无法检出。用 [FIFO 回归](../../cmd/easycode/single_pipes_unix_test.go) 固定首次读返回 EAGAIN 后写端关闭的顺序，并验证 EOF。

[真实信号回归](../../cmd/easycode/single_pipes_unix_test.go)先观察管道可读写状态和租约，再发信号。保持对端打开，让子进程在命令返回后停留，父进程此时可重开日志，才能排除靠进程退出自动解锁的假阳性。

## 2026-12-19　相同的失败断言可能命中不同的准备错误

显式推理创建失败后继续传零值，实例可能选用默认设置。两家 [Provider 测试准备](../../internal/provider/testsupport/request.go)按阶段检查采样与目录绑定，故意错配仍留给原用例判定。对原生恢复，先验证一份有效记录，再逐次复制并替换单一事实。用改坏的输出继续验证 Ready 或压缩，会使本应独立的恢复断言失去区分力。缓存策略无效时也可能被默认值掩盖。两侧投影都失败时，两个空结果仍可相等。[恢复对照](../../internal/provider/testsupport/checkpoint.go)须先检查每次投影的错误，再比较内容和下一序号。

## 2026-12-19　按值交接事件仍会共享可写载荷

[回合控制项](../../internal/protocol/control.go)曾直接保留和返回正文切片，生产者或一次读取的改写能影响后续投递。接纳与取出都要隔离。仅标准构造且当前字节仍一致时才能复用正文，身份重绑、作用域校验和取消排空仍由各层负责。用[真实控制订阅](../../internal/tui/model_test.go)核对过期增量，直接向 TUI 投递消息会漏掉这层。

改写后即使正确读到了新正文，交接的事件仍可能引用旧正文及其编码。复制时解除失效引用。读取不匹配的控制项也要返回空事件，避免通过失败结果改写另一个分支持有的载荷。

## 2026-12-19　摘要覆盖历史后，序列义务仍在

[工具结果后立即压缩](../../internal/provider/openai/session_start_test.go)可能只剩摘要和一条压缩补充。采样必须沿用原回合，重新压缩却需要新的真实条目。[跨分界校验](../../internal/provider/native_window.go)从同一次捕获的前驱、位置和已见身份继续。只截取切片会重置 Stop 额度或漏掉重复交付，拿新修订直接比旧来源则会拒绝合法追加。

[回放](../../internal/provider/native_replay.go)中已解码的 checkpoint 可能跟着坏尾记录，也可能在最后一次取消检查前失效。逐条写入调用方的历史会留下部分条目和身份表。将整次回放留在私有状态，成功后一次发布。投影也需拒绝与活动分界错配的 checkpoint。

## 2026-12-19　停止目标的生效与失效都需要核对

[立即启动的输入](../../internal/tui/model_test.go)已经接纳时，回合 ID 可能还没到。此时按 Ctrl+C 曾退出聊天，按 Esc 可能取回输入。按请求保存一次停止意图，在对应回合开始时交付。反过来，[终态可能先于停止命令执行](../../internal/tui/context_test.go)，必须同时撤销命令和清理提示，防止延迟调用。测试退出要先确认界面空闲，日志中出现 `turn_completed` 时界面仍可能在消费终态。

[阅读详情](../../internal/tui/transcript_state_test.go)期间开始新回合，只收起失效的临时内容。已提交正文应继续可读，返回列表才按最新上界重读并定位。检查结果改变时，[失效范围](../../internal/tui/stop_hook_history_test.go)必须包括离屏的旧偏移和各入口共用的输出页，避免换标签后再次命中。

## 2026-12-19　游标标识行位置，同一行内容仍可能更新

[工具与前置检查](../../internal/tui/transcript_browser_test.go)可以在列表游标不变时改变执行状态、输入表示或可读取的结果。失效必须覆盖关闭后的缓存、尚未返回的列表和同源预取。第一次检查收回旧输入，后续选择保留仍有效的原文。列表翻页保留方向、上界和实际选中项。

[补读](../../internal/tui/transcript_markdown_test.go)发出时可用的空间，等到回复时可能已被当前阅读位置占用。读前驱逐会让失败的读取损失原页面。先核对当下保护页再安装，主线锚点只固定正向正文首页，同一游标的离屏分片仍可替换，显式请求优先于附加内容。恢复任务面板时也只恢复锚点，禁止把期间确认的历史与队列恢复成旧快照。

[控制流](../../internal/tui/model_test.go)接纳前的失败不能靠当前活动回合判断，已有回合的迟到终态却必须先检查请求和回合。丢弃失效消息时仍需保持唯一订阅。外壳退出前也必须让聊天模型结算流关闭，否则状态页可能保留加载提示。

## 2026-12-19　交互命令生成、实际执行和回执消费是三个时点

[提交前取消](../../internal/tui/skills_test.go)在返回的命令执行前按 Esc。原实现仍会调用准备入口。宿主须在执行时才登记，撤销句柄须能记住绑定前的取消。已接纳但尚未显示时则按请求身份停止，不能恢复成未提交草稿。

[压缩刷新](../../internal/tui/compaction_presentation_test.go)曾只推进主线代次，导致旧补读回复被丢弃而加载标记长留。换代必须同步解除补读等待。最新页使用实际读到的边界，不能套用上一条普通提交的上限。

## 2026-12-19　取消可能先于派生请求到达，两个阻塞关闭也会互相等待

[HTTP 回归](../../internal/provider/transport/close_test.go)在服务端取消调用者并暂缓向子请求传播，原实现仍交付成功流。建立裁决要检查原调用者的 Done，冻结结果后再清理计时器。装配也要在发布扩展前分别核对准备操作和会话生命周期。

[流式回归](../../internal/headless/stream_runner_test.go)把 stdin 关闭卡在最终错误帧写入期间。若两个描述符共用一条串行关闭路径，父取消无法解阻 stdout。两侧分别响应取消后仍须等待全部关闭结果，既不能把关闭失败当成成功，也不能重写已经报告的终态。

## 2026-12-19　输入读者可能已经离开 stdin，控制退出与交付结束也有先后

当第二条命令正在准备附件时，关闭 stdin 无法取消这次准备。若先等待关闭回执，控制停止与输出排空都会被推迟。[断管回归](../../internal/headless/stream_runner_test.go)在已返回首条命令回执后阻塞第二条准备和输入关闭，分别检查取消、控制退出和最终等待。

[宿主关闭回归](../../internal/app/app_test.go)分别阻塞 Provider 关闭与失败终态写入。父取消之外，单次输出中断和已接纳的整会话关闭也必须触发升级。等待超时后仍要取回同一个关闭结果。把清理取消与启动错误直接合并再投影，会使原始配置故障被误报为用户取消。机器流已交付的失败也不能再次报告。

## 2026-12-19　HTTP 零重试仍可能重发，响应头到达也可能尚未开流

本地 307 对照中，Resty v3.0.0-rc.4 的请求在零重试下仍发出第二次 POST。显式禁止跳转后只到达原端一次。该版本还会在返回流前读取 gzip 头。只设置响应头超时无法解除残缺压缩头阻塞。见[建立与活动计时回归](../../internal/provider/transport/client_test.go)。关闭时须先取消真实请求，再关闭可能与读取共享锁的解压器。已注销也不等于消息输出已关闭，客户端单独等待后者。

## 2026-12-19　回执要跨调用比较，恢复要区分执行产物和输入

只检查当前调用的 ready 序号会漏掉相邻调用收到相同 started 序号的情况。向三项只读组注入重复回执时，原实现仍派发三次，且准备了原生输出。现在仅清理第一个已确认的调用。见[重复回执回归](../../internal/runtime/runtime_test.go)。

重算 checksum 后的完整行仍可能与已确认事实冲突。`internal/main.go` 的后缀 `main.go` 不能充当另一条可见匹配。执行前取消不能携带流统计和保存引用，补偿不能附带扫描结果。无 Post 计划的补偿即使实际正文很短，也必须核对原定的 1 KiB 额度。见[带残尾的日志回归](../../internal/session/current_fixture_test.go)。

## 2026-12-19　冻结额度与实际用量分别核对

原 Runtime 空账本分支遗漏 Skill，会给出 256 KiB。线上由回合创建账本，未发现该分支在线可达。现在缺少账本或票据被另一调用占用时拒绝新执行。[恢复补偿](../../internal/runtime/tool_recovery.go)使用已验证的缺口及原计划。固定样本中 Post 计划为 256 KiB，预留 16 KiB，缺失结果须保留 240 KiB 的基础额度，实际正文含说明最多 1 KiB。将两个数字混用会导致重开时与计划冲突。见[恢复回归](../../internal/runtime/hook_input_rewrite_recovery_test.go)。

## 2026-12-19　转换前保留冲突字段，关联后再判断真实请求

Grep 内容匹配曾经静默丢掉非零 `count`。空匹配从 `content` 换成 `count` 时，完整回放和元数据回放也都放行。前者在转换前拒绝，后者必须拿到真实请求才可判断。`TestGrepResultShapeAndReadyBindingBeforeRepair` 以相同空结果、正确 checksum 和残尾核对两个入口及原日志。双协议测试中手写的 Read 上限与 Grep 模式也偏离原生请求，改为取实际解码输入，保留请求与正文断言。

## 2026-12-19　接纳与投影错误可以同时成立

在 `tool_execution_started` 已 Sync 后拒绝历史投影，旧 Exec 路径执行了零次，只读组还试图发布前序结果，掩盖了原错。现在先登记回执再解释投影错误。已接纳者使用已取消的上下文完成一次派发与清理，未接纳后缀停发。结果也须区分拿到回执和完成宿主安装，缺失原生回执时只释放候选。恢复夹具须从已有前缀的实际序号继续。见 `internal/runtime/exec_fault_test.go`、`runtime_test.go` 和 `hook_fault_test.go`。

## 2026-12-18　启动请求、控制权与输入领取要分开判断

失败的第二个宿主仍可能带有启动标记。复核时发现它能进入两次输入准备，还能向在用实例登记退出原因。现在先取得独占权再检查上次恢复后的健康状态，宿主在准备前确认循环已就绪且仍运行。插件关闭测试也须先启动交互会话，同时监听准备前的提前返回，防止一直等待不会触发的读取回调。

前缀选择可能调用准备器。用 [队列用例](../../internal/runtime/agent_loop_test.go) 在回调内取消宿主，原先仍会启动 worker。选择与领取分开后，在实际领取前重查取消信号，保留现有队列结算路径。回合开始写入在接纳前被明确取消时，后续操作不应被误判为写入失败。

## 2026-12-18　Stop 决定与宿主终态有不同的完成点

在决定已写入、历史观察者返回错误的窗口，原逻辑从已有决定推断终态已发。放行和续轮都可能让宿主收到零次终态，离线恢复还可能吞掉观察错误。现在共享提交步骤返回业务结论和独立的设施错误，在线只报告一次失败，重开按已保存的事实补剩余义务。见 [Stop 故障用例](../../internal/runtime/stop_fault_test.go)。

App 的工具和 Stop 历史由同一实现提供，掩盖了恢复时把 Stop 交付送给工具观察者的问题。单独安装会返回错误的 Stop 观察者后，可以检出遗漏投影和多写终态。现在恢复与在线共用一次原生安装和 Stop 投影，失败后重开只补未完成的义务。

样本和回合的成功也分别记账。样本已安装时保留线程用量和最近样本，必要投影失败不能覆盖最近成功回合。联合候选先绑定真实序号再安装，已交付的样本提交事件不能因后续检查失败再次结算。控制循环等 worker 实际退出才交接，空闲期间依然独占会话。

## 2026-12-18　在线操作缺失要在接管前识别

工厂声明流式可用，实际会话仍可能缺少工具输出准备器。用受控 Read 可以走到模型请求、执行和五批日志提交后才发现无法配对。在线入口现在先核对实例和完整目录。绑定阶段发现缓存策略与协议族不匹配时，返回 `invalid_configuration`，避免被误判为运行中回合失败。恢复还要先看未交付的冻结决定，当前没有启用 Stop 也可能欠一次交付。`TestStopBothProvidersRealRunnerSameTurnAndRestore` 在有半行的前缀上核对配置拒绝、日志原样保留和租约重取。新目录在独立的管理许可内验证，失败不能让旧目录失效。

## 2026-12-18　从当前完整批次判断还欠哪些事实

已提交工具结果、已配对输出和已采样续轮是三个不同的边界。历史里仍有工具，当前回合可能已进入 Stop 或普通待采样。`TestReplayContinuationAfterPairedTools` 对照残批、完整续轮和后续两种采样。保留原组调用槽到投影结束，可以同时看到早先的真实结果和下一组的未完成调用。

`TestSessionStartActivationFixtureRetainsOnlyCompleteDelivery` 复现了一个校验和正确、计划摘要错配的关闭行。输入行还没写入时，原来的尾批收集会丢掉这条证据。`TestPromptSubmitReplayBindsSessionStartAndStopInput` 也验证了只看输入行会漏掉前一个回合的 Stop 反馈。残批必须保留同批已经可见的前导行，共享完整批次的关联校验，失败发生在截断之前。

`TestReplayPlannerReportsToolRecoveryStates` 将 16 次请求的合法前缀与多出来的无调用成功样本对照。后一种没有 `tool_call_ready` 可以校验采样序号，忽略构造 Stop 目标的错误会绕开上限。检查下一样本的资格不能抹掉最后一次工具配对仍需收尾的事实。

主回合关闭后，早先准入的异步运行仍可能尚未结算。`TestPromptSubmitRecoveryClosesJournalBeforeLoadingHooks` 在写入失败终态和提交异步草稿之间重开，只结算原运行。`TestPromptSubmitDualProviderSteeringStopAndCanonicalRestore` 在工具配对和 Stop 继续决定后注入提示检查关闭失败，确认失败时不提前投递反馈，重开不接受未提交的纠正输入。

## 2026-12-18　区分回放取消、丢弃过期结果和清理失败

目录和预览在读取后曾切换到后台 Context。`TestPreviewCancellationStopsReplayBeforeCorruptSuffix` 在真实加载后取消并只破坏末批的内存关联，旧实现仍处理该批并报告日志损坏。回放必须收到原请求。`TestCatalogCancellationDuringMetadataReplay` 还核对第二份日志取消后旧快照、日志字节和租约可用性。关闭失败要沿清理标志传给选择器，仅合并错误无法阻止误重试。原生校验的屏障放在真实样本校验成功后，避免上游增加取消检查导致测试提前通过。

`TestPreviewTitleUsesJournalInsteadOfPickerSnapshot` 在已经得到标题及列表后，分别于租约和仓库关闭时取消并返回关闭错误。先合并关闭错误再判断是否检查取消会丢失取消原因。两层清理结束后，先根据读取结果决定是否检查取消，再合并清理错误。失败时不能交付预览或替换选择器缓存。

分支暂存已证明副本字节和源前缀相同时，回放返回的损坏就是源故障。原先在错误出口再次读取 `ctx.Err()` 会让迟到的取消掩盖损坏。`TestBranchReplayKeepsCorruptionBeforeLateCancellation` 用相邻的取消边界复现并区分两种结果。回放因取消退出时源仍可写，回放已确认独立的 `turn_failed` 没有对应活动回合时必须停用源 writer。

## 2026-12-17　同步检查完成时先核对提交，再更新活动视图

同步 PreToolUse 的不确定结果和目标取消已提交，调用方仍须收到失败。过去只在返回错误为空时结算活动，导致 `/hooks` 仍显示 `running`。现在先确认提交和投影，更新活动后再返回回合失败。`TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary` 同时核对同步 Pre 和 Post 的活动、原工具结果、日志和宿主事件。

## 2026-12-17　分支详情里的 Esc 与下一条恢复命令要分开投递

原生冒烟在退出窄屏详情后立即改变窗口并发送 `/resume`，偶发停留在详情。将 Esc 与命令合并为一次 PTY 写入可稳定复现相同症状。`scripts/session-picker-smoke.py` 等待窄屏的 `Ctrl+G: branch details` 再次出现，再扩大窗口、发送恢复命令，不依赖固定延时。

## 2026-12-17　拒绝新副作用与允许完成当前组需要分别判断

故障注入确认，单看 Runtime 的 poisoned 状态会漏写失败终态，带未启动 Post 计划时还会漏掉配对。只看内存中的结果又会在投影安装失败后继续写入。当前组仅从已确认的出口获得收尾资格。`TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary` 覆盖在线路径。`TestToolLoopCrashPointsReconcileLocallyForBothProviders` 在补齐原生输出后再次切断，验证再次恢复仍保留 `outcome_uncertain` 且只写一次终态。

## 2026-12-17　异步续轮后按历史工具标记误判尾部

同一回合曾经提交过工具并不意味着现在还要配对。在已配对输出之后，独立异步反馈仍停在原工具边界，完整的无调用样本与异步反馈同批提交则已跨过该边界。原 EOF 分类为后一种情况构造了空调用且未配对的非法计划。`TestReplayContinuationAfterPairedTools` 覆盖两种位置以及后续新工具与 Stop，`TestRestoreAsyncContinuationAfterTools` 在两个本地 Provider 上固定交付顺序并截取真实前缀。

## 2026-12-17　跨样本复用 Provider 调用 ID 导致成功回合无法恢复

本地两种协议都能复现。单个 PreparedSample 通过验证且 InvocationID 不同，第二组仍可能复用第一组的原生 ID。将原值登记放入 `commitCallSample` 的整组入口，和回放使用同一身份规则。`TestProviderCallIDScopeAcrossSamplesAndTurns` 核对前一组、下一显式输入和恢复后的完整请求，`TestRunTurnToolDurabilityFailuresPreventLaterSideEffects` 覆盖失败终态 Sync 无法确认。

### [P2/P5/P6][2026-12-17] 新建失败后的重试与终端退出

- 交付最终回执前应撤销旧请求的取消资格，保留递增请求号。否则迟到的 Esc 会阻塞下一次新建。见[重试回归](../../internal/app/picker_branch_test.go)。
- 终端停止读取后，即使结果队列已满，停止信号也要能解除投递等待并完成清理。见[交接停止回归](../../internal/app/picker_owner_test.go)。
- 发生致命错误时，窄屏可能只显示半条恢复命令。退出画面无法滚动，宿主应在清理后补报完整的目标 ID 和恢复命令。见[窄屏回归](../../internal/tui/chat_resume_test.go)。

### [P2/P5/P6][2026-12-16] 新会话的保存、切换与退出

- 新根可能已经保存，但装配或首屏校验随后失败。发布结果取自持有租约的创建路径，单独按请求号确认终端交付。否则坏候选会覆盖正确的线程 ID，或上一条回执让本次提示消失。见[发布与回执回归](../../internal/app/picker_branch_test.go)。
- 接受交接和工作线程开始关闭源之间可能收到退出。接受时就固定退役原因，执行仍由源持有者负责。未激活的候选不触发 `SessionEnd`。见[退出与接管回归](../../internal/app/fresh_session_test.go)。
- 历史中的 `/clear` 可能是正文或显式技能。只改参数应保留首词意图，实际改掉首词才重新分派。见[输入历史回归](../../internal/tui/composer_history_test.go)。
- 原生终端测试看到 `turn_completed` 后，控制循环可能仍在收尾。用 `/context` 确认空闲再切换，避免把正常的忙碌拒绝误判为交接失败。

### [P2/P5/P6][2026-12-16] 异步续轮与会话关闭

- 异步续轮会联合安装采样和上下文。仅在普通提交路径累计用量会让在线值少于恢复值。两条路径在安装后共用计量逻辑，保留各自的写入取消规则。见[写入前后取消与 Stop 叠加回归](../../internal/runtime/prompt_submit_hooks_test.go)。
- 宿主的父生命周期可能先于控制循环结束。交接和 Hook 管理在发放许可及提交变更前都要检查宿主状态，关闭后仍允许释放已持有的许可。见[交接许可回归](../../internal/runtime/resume_permit_test.go)。

### [P2/P4/P5][2026-12-13] 已提交窗口与当前线程用量分别计算

- 分支继承的上下文可以非空，本线程仍可能没有采样。恢复时必须核对全量原生证据，最后一条 `thread_forked` 的 `source_seq` 只用于筛选计入本线程的采样和压缩终态。只看直接父线程 ID 会把更早的祖先算进来。
- 一轮可能有多次已保存的 `sample_usage`，后续失败也要保留。压缩安装成功时一并发布窗口和统计，即使摘要报告零 token，新窗口也可能非空。失败压缩要等 `compaction_failed` 确认写入后才能累计。已同步的成功记录若安装失败，恢复时按成功记录结算一次。
- 缓存写入量缺失时按未知处理，填零会产生虚假的读取比例。各组用累计输入计算比例，不能平均逐次百分比。参见[聚合回归](../../internal/domain/usage_test.go)、[快照回归](../../internal/runtime/status_test.go)与[分支续写回归](../../internal/app/session_branch_e2e_test.go)。
- 光标移回已有命令再改选候选时，提前分派原首词可能误执行 `/branch`。Enter 要与可见高亮一致。另需注意 Bubble Tea 按换行分隔并保留最后一屏，面板底部的模式提示多一个换行就会挤掉顶部页签。见[补全回归](../../internal/tui/completion_state_test.go)和[面板回归](../../internal/tui/session_status_test.go)。

### [P5/P6][2026-12-13] 命令身份、重载与交接

- 相对根 FD 打开清单和声明时，绝对路径的 `RejectWritableFrom` 不适用。改用 `RejectWritableRelative`，校验实际打开的目录和文件。单链接也可能由不同来源路径指向同一 FD 身份，文件代批资格还要排除项目和插件别名。
- 重载只改变来源快照，不能把每个实例的信任和停用状态放进共享目录。空闲许可覆盖整个候选读取和发布过程。拒绝过期回包，撤销时清除还没交付的反馈，已提交历史保持不变。
- `errors.Join(err, nil)` 会更换原始错误值。为关停追加 Hook 清理时，只有确实存在清理错误才合并，避免正常交接的 `context.Canceled` 被宿主误报为运行失败。
- 校验用例见 `internal/extension/hook/config_test.go`、`internal/app/picker_owner_test.go`、`internal/app/chat_resume_e2e_test.go` 和 `internal/tui/hooks_test.go`。

### [P5][2026-12-13] 只读帮助按键也可能触发转录补读

- 窗口放大后，主线可能露出尚未读取的历史正文。即使按键处理函数返回空命令，`Model.Update` 的公共后处理仍可能调度正文查询，或提前结束等待中的转录交接。
- 帮助独占的按键跳过主线投影与补读，仍须撤销空闲提醒。速查保留输入焦点，回合在速查中结束也不能启动空闲计时。速查后的首个输入、活动中断和在途查询结果照常处理。[按键分派](../../internal/tui/model.go) · [转录回归](../../internal/tui/transcript_markdown_test.go) · [提醒回归](../../internal/tui/hook_notification_test.go)
- 回看时放大窗口，屏幕会在原锚点前补齐可见行。若补读仍从原滚动位置开始，新露出的摘要会一直缺少正文。显示、翻页、转录交接和补读共用[可见范围计算](../../internal/tui/transcript_viewport.go)，保留源锚点，待下一条正常事件处理新增可见行。

### [P2/P5][2026-11-24] 分支发布与终端接管分别确认

- 暂存成功和目录 Sync 只能证明持有对象的写入。分支发布还需要检查从已验证根到 UUID 日期目录和正式文件名的定位，并在持有同一目标 lease 时完成确认。
- 当前分支接管前，终端仍可能取消或失去输出。已知发布状态和目标 ID 由宿主独立保存，在 TUI 无法交付时经 CLI 报告。继承输出的原始保存状态与当前线程的读取授权分别投影。

### [P2][2026-11-20] 恢复证据与写入结果以实际阶段为准

- 错误优先级由 grammar、artifact、投影和 Provider 校验的既有次序决定。提前归约只保存经校验的事实和待报告错误。任务状态按 result seq 更新，摘要安装、计量对账、摘要详情复用一次解码。
- Provider 回放要继承恢复请求的取消信号。只在记录边界观察取消，并在 repair 前释放 lease。编码或大小拒绝发生在首次文件写入前，writer 继续使用原序号。已经发生的写入或 Sync 无法确认时仍 fail closed。

### [P2][2026-11-20] 审批决定、执行接纳与文件发布分别确认

- Stop 接纳后不能再批准，已接纳的主动决定也不能被后到取消改写。只校验通用枚举会接受活动请求未提供的选项。共用审批收口在一个准入点冻结选项、来源和决定，批准成功 Sync 后才赋予 grant，执行仍独立等待 started。
- 暂存文件名不能证明它仍指向已写入和 Sync 的对象。Patch 发布前必须核对实际目录和暂存项身份。错配时保留陌生目录项，清理无法确认时停止后续副作用。回归入口为 `internal/runtime/exec_runtime_test.go` 和 `internal/tool/builtin/patch_unix_test.go`。

### [P1/P4][2026-11-20] 流终态和待提交结果各有完成条件

- 两个独立的 active/pending 检查会让采样与原生准备同时接纳。共享准入同时跟踪流清理和准备提交收口。OpenAI discard 保持占用，直到实际旧连接释放完成。
- 普通事件占满队列时，取消仍须让生产者退出并保留唯一终态。OpenAI HTTP 收到候选成功帧后，已有缓冲区内的完整尾帧仍参与协议校验。回归入口为 `internal/provider/reasoning_test.go`、`internal/provider/transport/close_test.go` 与 `internal/provider/openai/websocket_test.go`。

### [P1/P2][2026-11-20] 完整 checksum 只证明记录完整性

- 普通 sample 的原生 usage 与相邻归一化事实可以各自合法却互相矛盾。共享记录结构无法验证两份数据的语义一致性。
- 在线恢复与离线预览都由已绑定的原生 reader 对账，失败发生在 repair 和 writer 接管前。OpenAI 按原生 codec 读取计量证据，其他条目内容仍按回放原顺序校验。回归入口为 `internal/app/reasoning_usage_restore_test.go`。

### [P1/P2][2026-11-19] 共享流程仍有校验与清理顺序

- 发现两家回放在工具输出处反复扫描历史前缀。增量状态保存已检查前缀的首错，到原有工具输出、checkpoint 或终末检查点才报告，避免改变组合损坏的错误优先级。回放验证完整日志，原生 digest 仍覆盖实际有效窗口。
- 采样保留一个 producer。transport 排空及 active 释放后才关闭输出，收到 completed 后仍需等待 durable finalize 才能推进普通基线与 OpenAI 连接续写资格。摘要仍用独立终态，离线预览仍在读 lease 下按现有顺序核验。
- 代表回归位于两家的 `compaction_test.go`、OpenAI `websocket_test.go` 及 `internal/app/cache_e2e_test.go`、`internal/app/reasoning_usage_restore_test.go`。[Provider Kernel](../architecture/overall-architecture.md#5-provider-kernel)

### [P2/P5][2026-11-19] 命名回执、关闭完成和索引发布有各自的时点

- `ChatSession` 的关门信号早于运行 context 取消，标题接纳同时检查两处和请求自身的取消。接纳后等待追加 Sync 才发布成功。
- 追加成功后 writer 关闭仍要执行最终 Sync。关闭等待超时时，宿主保留超时结论，继续等同一个 writer 完成后才释放资源。故障测试分别覆盖追加 Sync 和最终 Sync。
- `turn_id` 与 `parent_thread_id` 的显式空值会被 Go 解码为与缺省相同的零值。标题事实在完整行解码阶段检查成员是否存在，非法单条 batch 在判断可修复尾部之前拒绝。
- Catalog 按 lease 下已验证的快照发布，忙行和发布前变旧的标题可在下次协调刷新。预览及正式恢复分别取得 lease 重新验证。验证入口见 `internal/app/session_title_test.go`、`internal/app/host_lease_test.go` 和 `scripts/session-titles-smoke.py`。

### [P2/P5][2026-11-18] 任务候选、持久化事实与展示身份不能混用

- 现象：执行器返回候选不代表清单已保存；ready/detail/native 序号也不能证明实际成功结果。仅依赖摘要和 token 数会让同长度任务替换遗漏缓存身份变化。
- 处理：TaskExecutor 保持纯候选，成功结果 Sync 后才按实际 result_sequence 安装投影；接收前取消复用唯一 budget ticket，接收后等待确定结果。checkpoint 精确核验开始前缀的成功状态，离线预览与联网恢复均在 repair 前完成全部验证。
- 缓存：只把无来源的规范内容 stamp 加入已有 committed_history metadata；不注入普通请求附件，不重计量，不把 source/profile/UI 混入稳定目录或任务正文。
- 展示：初次 hydration 不能先显示业务 none；同结果序号要比较完整来源/更新/计数；清单、completion 和 effort 共用高度预算，优先保留输入框及当前操作候选。全部完成只自动折叠，不能删除或授予权限。
- 回归：`internal/runtime/task_progress_test.go`、`internal/context/task_progress_test.go`、`internal/headless/task_progress_test.go`、`internal/app/task_transcript_test.go`；完整 CLI/PTY 与质量门见[验收记录](../../openspec/changes/archive/2026-11-18-add-task-progress/verification.md)。
- 质量门：早期任务矩阵曾触发整包累计超时并临时扩大期限。2026-11-18 合并 main 时按用户要求采用远端“轻、准、关键、快”原则：删除重复矩阵、保留关键业务和故障断言，恢复统一 runner 的 20 分钟进程期限与无总预算限制；默认 race 只执行关键正向清单，手动全量入口保留。不能将当前范围宣称为旧穷举集合的等覆盖。


### [P1/P2][2026-11-11] 类型反序列化前遗漏完整事件帧校验

- 现象：两家 Provider 的重复 usage/details/token 成员可由后值覆盖，掩盖 null、超总量关系或已报告计量；OpenAI 重复响应 ID 还可能掩盖终态身份冲突。完整工具参数先到达时，不能只凭参数有效就允许后续异常样本执行工具。
- 根因：直接类型反序列化完整 SSE 帧，局部字段校验只能看到覆盖后的值，无法还原重复成员造成的歧义。
- 修复：在两个 reducer 的任何状态更新与终态接纳前复用 `codec.ValidateJSON`，拒绝重复成员、尾随内容和有损 Unicode，再执行现有类型解码。合法未知扩展仍受控接受；不同事件的计量更新不是重复成员，thinking 明确零和缺失继续遵循独立观测规则。
- 未采用：不使用后值优先、不以零修复异常、不隐式重试，也不把整个服务端事件改为封闭对象从而拒绝全部未知扩展；没有新增 codec、依赖、owner 或兼容 reader。
- 验证：两家 `usage_validation_regression_test.go` 的 8 个修复前失败用例、`internal/app/reasoning_malformed_stream_test.go` 的 6 组失败隔离、`internal/app/reasoning_cli_e2e_test.go` 的 24 组真实 CLI，以及 32 个 PTY 场景、5 轮乱序 race、421,051 次 fuzz 和全量质量门均记录于[全面回归报告](../../openspec/changes/archive/2026-11-11-add-provider-reasoning-controls/regression-2026-11-11.md)。本地模拟服务与 Darwin 验证不代表真实 endpoint 或其他平台验收。

### [P1/P4][2026-11-08] 摘要请求证据与真实 body 分离

- 现象：摘要独立覆盖输出上限、禁用工具并追加指导，但原 evidence 从普通 sampling 路径重编译，输入 hash 与请求属性可能描述错误的用途。
- 根因：编译 body 和产生 receipt 分别取普通配置，手写缓存/WS 派生结构也容易漏掉新增字段。
- 修复：两家各自持有原生用途计划，从同一执行计划导出 body/properties/输入 hash；摘要保留冻结推理策略，manual budget 与摘要上限冲突时在 started 前拒绝。logical input hash 包含指导但排除 Anthropic marker，与 committed source digest 分开。
- 两家 Provider 的 `reasoning_request_test.go` 固定请求与来源证据，OpenAI 的 `websocket_test.go` 覆盖全量、增量与回退。工具往返和自动压缩恢复见 `internal/app/reasoning_e2e_test.go` 及 `internal/app/auto_compaction_test.go`。

### [P1/P2][2026-11-08] 空推理正文不能替代计量事实

- 现象：Anthropic 旧实现固定 reasoning_output=not_applicable，无法表达已报告的 thinking_tokens；普通恢复还缺少 native/normalized 逐项核对。
- 根因：以旧 wire 的四项 raw usage 和可见正文能力推定独立计量不适用，遗漏嵌套 checkpoint/provenance 的当前 shape。
- 修复：thinking_tokens 明确报告为 known（含零），缺失为 unknown；必需原生状态、同批 Sync/finalize、repair 前交叉验证。固定 current fixtures 直接替换，保留 HTML 转义和逐行 checksum，不生成兼容 reader 或运行时 encoder fixture。
- 验证：`internal/provider/anthropic/usage_test.go`、`internal/app/reasoning_usage_restore_test.go` 与 `internal/runtime/anthropic_usage_test.go`；/cache 使用原有五指标，headless 无新增正文/opaque 字段。

### [P5][2026-11-08] 展示预算遗漏宿主适配缓冲

- 现象：推理事件按 Provider/AgentLoop 各 16 项计算时，ChatSession 的转发层仍另有 16 项，实际排队容量会叠加。
- 根因：只检查生产和控制队列，未沿宿主转发完整追踪 payload 的持有与背压。
- 修复：Provider/AgentLoop 保留各 16 项，ChatSession 交互和单 turn 适配改为直接背压；不新增 owner 或按 delta 启动 goroutine。
- 验证：`internal/runtime/reasoning_test.go` 的队列容量/逐片取消回归、既有 host detach 与 shutdown 门闩测试，以及双 Provider × 三种 headless 的取消/断管矩阵和真实 PTY。FIFO 测试改为并发收集全部有限输出，保留完整顺序断言，不再以缓冲容量充当消费屏障。

### [P6][2026-11-06] 平台专属实现和测试辅助函数放在通用文件

- 现象：Darwin 的完整质量门通过，但 PR Linux CI 在 Staticcheck 阶段因无消费者的 launch policy 与测试函数报 U1000。
- 根因：仅在 Darwin 编译的调用方，其专属策略和辅助函数却留在通用文件；交叉编译单一 package 不能替代跨平台静态检查。
- 修复：将专属代码移入 `sandbox_launch_darwin.go` 与 `hook_fixture_darwin_test.go`，共用计划及配置辅助函数保持通用；不加 lint 忽略或跳过测试。
- 验证：宿主 Staticcheck 二进制按 Linux 目标检查全仓库通过，再执行相同 `make verify` 与 Linux CI；Windows 全库静态检查仍有主干同样的既有诊断，未宣称通过。命令与 Hook 的真实执行平台仍仅为 Darwin。

### [文档][2026-11-06] 阶段目标、历史状态和当前能力混写

- 现象：README 把缓存/选择器仍列为未实现，Tool 被标为占位；架构流程包含未实现 UserPromptSubmit/Stop，Tool 章节保留旧 canary，Roadmap 的工具数、命令和配置描述跨多个切片漂移。
- 根因：纵向变更追加说明后，没有同步正文的旧状态和依赖图；ADR 历史范围被误读为当前能力。
- 处理：新增带代码/测试证据的能力清单，更新 README、架构、Tool 与阶段进度；ADR 保留原决策并补当前对照，归档仅修正失效引用，不将未来目标写成已交付。
- 核对：九项模型工具与独立 Hook、六类上下文来源、已实现 CLI/TUI 入口、无版本内部格式、真实默认存储和平台验证限制；本地 Markdown 链接与 OpenSpec 主规格同步校验。


### [P4][2026-11-03] 关闭清理测试把 turn 事件误当作 Provider 启动屏障

- 状态：已修复测试同步，生产契约不变。
- 现象：PR #27 的 Linux CI 在关闭测试中等待 Provider 取消信号，最终触发十分钟测试超时。
- 根因：`TurnStarted` 先于上下文准备和 Provider `Stream`；关闭可能在 Provider 启动前取消 turn，此时不会产生该 Provider 的取消信号。
- 修复：测试用显式 channel 确认进入 `Stream` 后才发起关闭，保留队列丢弃、清理完成前 owner 不退出及单次调用断言。
- 回归：`internal/runtime/agent_loop_test.go` 中的 `TestAgentLoopShutdownDiscardsQueueAndRetainsCleanupOwner`，普通与 race 模式各重复一百次验证。


### [P4][2026-11-03] 缓存标记、完成事件与连接资格混为一体

- 状态：已在 `add-provider-prompt-caching` 修复并加入回归。
- 根因：修改 Raw 所属原生 item 会污染恢复事实；completed 先于 Sync，不能据此建立 previous_response_id；采样子 context 的清理取消不等于用户取消；空闲连接仍占有资源，writer lease 不得先释放。
- 修复：只覆盖最终请求副本，TTL 构造时冻结；收据先验证、Sync/finalize 后建立普通基线与观测。摘要独立 full 连接，失败也重置。turn owner 在外层取消或失败时显式 ResetContinuation，采样计划与诊断元数据在同次规划中冻结。应用先关闭 Provider，再关闭 writer。
- 交互：异步查询必须在提交前具有 request/generation，关闭后迟到 ack/snapshot 不得覆盖新草稿或重开面板；查询不写 Session 或输入回忆。
- 回归：`internal/provider/anthropic/cache_test.go`、`internal/provider/openai/websocket_test.go`、`internal/provider/transport/websocket_test.go`、`internal/runtime/cache_websocket_test.go`、`internal/app/cache_websocket_test.go`、`internal/tui/cache_test.go`；完整证据见[归档验收记录](../../openspec/changes/archive/2026-11-03-add-provider-prompt-caching/verification.md)。

### [P4][2026-10-31] 结构修复先于语义验证会改变被拒绝的会话

- 状态：已随手动压缩实现；恢复前拒绝组合损坏，Catalog 保持只读。
- 根因：Loader 在 EOF 半行时立即截断并 Sync，随后 app 才验证 replay 和 Provider；语义非法前缀加半行尾部会先改文件再拒绝恢复。
- 修复：Load 只读扫描；恢复协调者验证全部前缀后显式 Repair；凭据绑定同一 lease、大小和 digest，取消以截断接收为边界，I/O 失败 poison。Catalog 不修复 journal。
- 回归：`internal/session/repair_test.go`、`internal/app/repair_order_test.go`、原真实子进程 lease 和 Catalog 测试。
- 关联：`openspec/changes/archive/2026-10-31-add-durable-manual-compaction/design.md`。

### [P3][2026-10-30] 预览省略与记录位置混用

- 状态：已修复，`add-tool-transcript-and-result-budget` 的 macOS 全量与 race 验收通过；Linux 原生矩阵因无 runner 未验收。
- 根因：按事件到达顺序拼接正文不能证明其已提交；以搜索 omitted 总数推断采集覆盖会把模型预算裁剪误报为搜索未完成；只有四页游标栈不能支持任意反向浏览。
- 修复：双 Provider 提供原生有序锚点，宿主连接 durable seq/ready 身份，界面以提交上界与 generation 替换 provisional；搜索分别记录模型省略数量和采集省略；正文与保存输出使用真实前后范围查询。
- 回归：`internal/app/transcript_projection_test.go`、`internal/protocol/transcript_query_test.go`、`internal/runtime/result_budget_test.go`、`internal/tui/transcript_state_test.go`。测试不再依赖已移除的 Status 行判断 turn 完成，而消费 typed terminal。


### [P3][2026-10-29] 私有权限不能隔离已获 workspace 权限的命令

- 状态：已修复，随 `add-command-output-artifacts` 验证。
- 根因：命令与宿主使用相同 OS 用户，0700/0600 不能阻止 sandbox 已授权路径内的读取或覆盖；将存储放入 workspace 或把 home 当 workspace 都可能暴露保存内容。
- 修复：启动及每次执行前复用实际 SandboxPlan 的根范围，以目录 FD 身份检查祖先关系；私有 symlink 拒绝，仅显式规范化 macOS 系统别名。校验失败返回 `unsafe_storage_layout`，不静默停用保存。
- 生命周期：同步保存可能阻塞，取消不代表资源释放；进程 owner 在写入/seal 解除阻塞并完成清理后才关闭 done。发布完成也不代表授权，必须等 result Sync。
- 回归：`internal/app/artifact_boundary_test.go`、`internal/tool/builtin/artifact_isolation_darwin_test.go`、`internal/tool/builtin/artifact_owner_test.go`、`internal/runtime/artifact_commit_test.go`。两个 Provider 写死六工具的编译校验也已随七工具 catalog、request golden 和恢复回归一起更新。

### [P3][2026-10-27] 当前契约与宿主清理边界不一致

- 状态：已解决。
- 影响范围：上线前 codec、prepared commit、TUI/一次性 headless 与 Patch 执行链。
- 根因：默认 Sonic codec 可被全局替换；分散 decoder 接受部分 null/重复字段；TUI 满 buffer 阻塞分发，资源关闭等待另一个空闲 facade；Patch 在批准 Sync 前安装 grant，started 绕过取消且非法结果被降级为普通 error。
- 修复：固定 codec 配置并集中严格检查，删除 prepared 简化入口；宿主统一 AgentLoop，detach 后排空并 join，transport 取消活动流；独占工具共用 durable admission 和 uncertain 收口。
- 架构与缓存影响：未新增兼容 reader 或持久化 shape，合法 canonical bytes、checksum 与 fingerprint 不变，内容 revision 与外部 headless 协议保留。
- 回归：`internal/codec/global_isolation_test.go`、`internal/codec/validation_test.go`、`internal/provider/prepared_lifecycle_test.go`、`internal/runtime/session_owner_test.go`、`internal/runtime/current_contract_test.go`、`internal/provider/transport/close_test.go`、`internal/app/host_lease_test.go`、`internal/architecture/current_contract_test.go`。

> 本文记录实际开发中已经发生的问题、根因和防回归措施。  
> Roadmap 中的“已知踩坑与规避”是预防清单；本文是事实日志。

## 1. 记录规则

遇到以下情况必须记录：

- Provider 兼容行为与官方协议或预期不同。
- thinking/reasoning/tool item 出现数据丢失、乱序或无法恢复。
- prompt cache 命中异常下降或发生无法解释的失效。
- stream 重试造成重复输出、重复工具调用或状态不一致。
- session resume/fork/compact 出现历史破坏。
- 权限、sandbox、hook/plugin trust 出现安全问题。
- TUI 在终端恢复、输入路由或流式渲染上出现系统性问题。
- 架构边界导致循环依赖、重复实现或上帝模块倾向。

每一项必须关联自动化回归测试；如果暂时无法自动化，需要说明原因和替代验证方法。

## 2. 记录模板

```text
### [P?][YYYY-MM-DD] 简短标题

- 状态：发现 / 修复中 / 已解决 / 接受风险
- 影响版本或提交：
- 现象：
- 触发条件：
- 根因：
- 架构影响：
- 缓存影响：
- 修复方案：
- 未采用方案及原因：
- 回归测试：
- 关联 ADR/Issue/PR：
- 后续行动：
```

## 3. P0 工程与协议基线

### [P0][2026-09-18] Sonic 默认配置不能直接作为缓存 canonical JSON

- 状态：已解决
- 影响版本或提交：初始脚手架
- 现象：Sonic 的默认高性能配置没有启用 map key 排序，相同语义的 map 可能产生不同请求字节。
- 触发条件：Tool Schema、扩展 catalog 或请求结构包含 map，且插入顺序不同。
- 根因：性能优先配置与缓存所需的确定性目标不同。
- 架构影响：所有缓存敏感 JSON 必须通过统一 codec，业务包不得直接调用 `sonic.Marshal`。
- 缓存影响：可能造成 Anthropic/OpenAI 稳定前缀无意义失效。
- 修复方案：统一使用 `sonic.ConfigStd`，并通过 `codec.MarshalStable` 暴露。
- 未采用方案及原因：没有使用标准库 `encoding/json`，因为项目已经选定 Sonic，且 Sonic 提供稳定排序配置。
- 回归测试：`internal/codec/json_test.go`、`internal/context/cache_plan_test.go`。
- 关联 ADR/Issue/PR：ADR-0001。
- 后续行动：所有 Provider request golden test 必须从统一 codec 生成。

### [P0][2026-09-18] Provider usage 原始字段不能直接计算缓存比例

- 状态：已解决并落地 completed-sample 基线
- 影响版本或提交：P0 架构基线；OpenSpec `add-durable-sample-usage`
- 现象：如果使用 `cached_input_tokens / input_tokens` 作为统一公式，Anthropic 可能出现大于 1 的比例，而 OpenAI 的比例通常不大于 1。
- 触发条件：Anthropic 的 `input_tokens` 是未命中缓存的输入，cache read/write 是独立字段；OpenAI 的 `prompt_tokens` 已包含 `cached_tokens` 子集。
- 根因：两家 Provider usage 字段的分母语义不对称。
- 架构影响：UsageParser 必须先归一化为 `input_uncached`、`cache_read`、`cache_write` 三元组，指标层不得读取 Provider 原始字段计算 ratio。
- 缓存影响：错误口径会产生不可比、甚至大于 1 的命中率，误导缓存优化和成本诊断。
- 修复方案：归一化总输入为 `input_uncached + cache_read + cache_write`；Anthropic 按三者之和作为分母，OpenAI 从 prompt_tokens 与 cached_tokens 子集推导未缓存输入。字段区分 known、unknown 和 not-applicable，只有明确不适用才使用已知 0，缺失或零分母输出 unknown。
- 未采用方案及原因：不将两家原始字段强行命名为同一含义，也不把缺失值当 0。
- 回归测试：`internal/domain/usage_test.go`、Anthropic/OpenAI reducer/commit/restore tests；cache metrics regression 随后续观测能力补充。
- 关联 ADR/Issue/PR：ADR-0002、ADR-0004。
- 后续行动：成本、比例和 telemetry 只消费已落地的 normalized usage；不得重新读取 raw Provider 字段建立第二套口径。

### [P0][2026-09-18] 双轨历史需要显式 HistoryProjector

- 状态：已解决设计口径
- 影响版本或提交：P0 架构基线
- 现象：token 估算、resume 渲染、Stop hook 文本和 Subagent completion 都需要读懂 native history；若没有统一接缝，四处会各写一份 Provider 分支。
- 触发条件：拒绝统一扁平 Message 后，共享消费者仍需要有限的语义视图。
- 根因：NativeHistory 负责存储和恢复，但不负责面向共享层的只读语义投影。
- 架构影响：Provider Kernel 增加 HistoryProjector，输出不可逆的 SemanticHistoryView；共享消费者只使用该视图。
- 缓存影响：投影不参与请求 canonical bytes；token 估算不得改变稳定 prompt 前缀。
- 修复方案：每个 Provider 实现一次 native history -> semantic view，并以 golden fixture 验证 live/replay 一致。
- 未采用方案及原因：不把投影视图作为新事实源，也不允许它反向构造 Provider request。
- 回归测试：Provider projector golden、resume replay、Hook、Subagent 和 TUI semantic fixture。
- 关联 ADR/Issue/PR：ADR-0002。
- 后续行动：P1 先定义接口和最小视图，P2/P5/P6/P7 接入消费者。

### [P0][2026-09-29] 分支语义不能只依赖评审者记忆

- 状态：已解决仓库内门禁
- 影响版本或提交：OpenSpec `harden-architecture-contract-compliance`
- 现象：分支可以使用工具名、用户名或无语义前缀，新增功能与缺陷修复无法从名称识别，也没有一致的本地和 CI 判定入口。
- 触发条件：开发者直接创建任意分支，或 CI 在 detached merge ref 上误判当前 ref。
- 根因：分支约定只存在于文字说明，hook 与 workflow 没有共享 validator。
- 架构影响：单一 POSIX 脚本按显式参数、可信 CI source branch、本地 symbolic ref 的顺序解析；pre-commit、pre-push 和 GitHub Actions 复用同一规则。
- 缓存影响：无。
- 修复方案：普通分支强制匹配语义前缀与 kebab-case，并通过表驱动 shell regression 覆盖 detached、merge ref 和非法名称。
- 未采用方案及原因：未复制 regex 到多个 hook/workflow，也未通过 commit message 猜测意图，因为两者都会产生漂移或歧义。
- 回归测试：`scripts/check-branch-name_test.sh`、`make branch-policy-test`、`.github/workflows/verify.yml`。
- 关联 ADR/Issue/PR：OpenSpec `harden-architecture-contract-compliance`；属于工程治理落实，不新增 ADR。
- 后续行动：管理员仍须把 `branch-governance` 与 `verify` 配为 `main` required checks 并禁止 direct push；仓库文件本身不会自动启用 ruleset。
- 当前策略（2026-11-25）：不恢复重复 pre-push；pre-commit 依次执行分支检查、`make verify`、`make smoke`，任一步失败立即停止并阻止提交。smoke 仅支持原生 macOS，其他本地平台明确失败，不自动跳过。PR 分支检查继续复用同一 validator；远端取消 smoke job，仅保留 `branch-governance` 与 `verify` 两项交付检查。当时远端 ruleset 和 main 的 required checks 均为空。后续配置见 [G28](../testing.md#g28-单人仓库主线保护方案)。

## 4. P1 双 Provider Kernel

### [P1][2026-09-18] Resty v3 当前仍是 RC 版本

- 状态：接受风险
- 影响版本或提交：`resty.dev/v3 v3.0.0-rc.4`
- 现象：Go 模块代理当前没有 Resty v3 稳定版，最新为 RC。
- 触发条件：初始化 Go module 并解析 `resty.dev/v3`。
- 根因：Resty v3 尚未发布稳定标签。
- 架构影响：Resty 被限制在 `internal/provider/transport`，避免 RC API 泄漏到 Provider Kernel 和 Runtime。
- 缓存影响：无直接影响；升级可能改变 request/SSE 行为，因此需要重新检查最终 wire 字节。
- 修复方案：固定 `v3.0.0-rc.4`，通过 transport 契约测试保护；稳定版升级单独处理。
- 未采用方案及原因：未回退 Resty v2，因为项目明确要求使用 Resty v3。
- 回归测试：`internal/provider/transport/client_test.go`。
- 关联 ADR/Issue/PR：ADR-0001。
- 后续行动：每次升级 Resty 都运行双 Provider fixture、SSE chunk、重试和缓存 golden suite。

重点关注：SSE chunk 边界、未知 event、opaque 字段、usage 缺失和兼容服务能力降级。

### [P1][2026-09-18] Resty SSE 能力必须在 Provider Kernel 前置验证

- 状态：接受流程约束
- 影响版本或提交：P1 规划
- 现象：如果直到 RequestCompiler/StreamReducer 已实现后才发现 RC 的 SSE 逐帧消费、背压或取消语义不满足要求，返工范围会扩散到整个 Provider Kernel。
- 触发条件：直接把 Resty SSESource 当作已验证的底层契约。
- 根因：transport 风险被错误地安排在 P1 中段，而不是第一道 gate。
- 架构影响：P1 第一项必须是 transport spike；Resty 只负责 frame，Provider reducer 独立消费事件。
- 缓存影响：SSE frame 丢失或重复会导致 native item、usage 和 cache metrics 不一致。
- 修复方案：用 httptest/mock server 做随机 chunk、半包、UTF-8、取消、idle timeout 和断线 fixture；失败时在 transport 包内切换 raw body + 自研 parser。
- 未采用方案及原因：不带着未知 stream 风险继续实现上层 provider 策略。
- 回归测试：transport chunk-boundary、cancel、timeout 和 reconnect fixture。
- 关联 ADR/Issue/PR：ADR-0001、P1 Roadmap。
- 后续行动：SSE gate 通过前不开始完整 RequestCompiler/Reducer。

### [P1][2026-09-19] Streaming 使用 raw body 与内部有界 SSE parser

- 状态：已解决
- 影响版本或提交：OpenAI Responses text chat 纵向切片
- 现象：Resty v3 RC 的 `SSESource` 默认 event buffer 和 frame/lifecycle 行为不足以固定 4 MiB event 上限、CRLF/EOF、任意 chunk、取消与 idle timeout 契约。
- 触发条件：直接依赖 `SSESource` 回调和默认 buffer 作为 Provider stream 的事实边界。
- 根因：HTTP client 的便利 API 与项目所需的 SSE 协议、资源 owner 和终态语义并不等价。
- 架构影响：Resty 只负责 HTTP 请求和 raw response body；`internal/provider/transport` 独立解析 frame，OpenAI reducer 只解析 Responses JSON event。
- 缓存影响：稳定 JSON bytes 在请求前生成；parser 不接触 request fingerprint，避免 transport 行为污染缓存输入。
- 修复方案：使用有界 parser 和 supervisor，覆盖 LF/CRLF、comment、多行 data、随机 chunk、UTF-8、EOF、取消、idle timeout 和 body/reader 清理。
- 未采用方案及原因：未围绕 `SSESource` 增加兼容补丁，因为其隐含上限和关闭语义仍会泄漏到 Provider。
- 回归测试：`internal/provider/transport/client_test.go`、`internal/provider/openai/integration_test.go`。
- 关联 ADR/Issue/PR：OpenSpec `openai-responses-text-chat-slice`。
- 后续行动：升级 Resty 或调整 event 上限时重跑 transport golden、race 和双轮集成测试。

### [P1][2026-09-18] Go struct embed 不提供 Template Method 动态分派

- 状态：已解决设计口径
- 影响版本或提交：P0 架构设计
- 现象：基类结构体内调用 `self.hook()` 时，外层 embed 类型的同名方法不会被动态分派；代码可以编译，运行时却静默执行基类实现。
- 触发条件：用 struct embed + 方法 shadow 模拟面向对象 Template Method。
- 根因：Go 方法调用是静态绑定，embed 只提升方法集，不改变接收者。
- 架构影响：共享 TurnRuntime 必须持有显式策略接口/函数依赖，禁止依赖 embed 覆写生命周期钩子。
- 缓存影响：错误的 hook dispatch 可能遗漏上下文、工具或 cache invalidation，产生难以定位的 prefix 漂移。
- 修复方案：采用“骨架持有策略接口”的组合形态，小接口通过构造器注入。
- 未采用方案及原因：不引入伪继承层次，也不依赖运行时反射分派。
- 回归测试：Template lifecycle、hook invocation 和 architecture boundary test。
- 关联 ADR/Issue/PR：总体架构 §17。
- 后续行动：代码评审遇到 embed override 一律要求改为组合。

### [P1][2026-09-18] Provider 差异按序列化、能力、策略三类隔离

- 状态：已解决设计口径
- 影响版本或提交：P0 架构设计
- 现象：仅记录“薄 adapter 承载不了差异”无法说明为何双轨成本值得承担，也无法指导未来第三家 Provider 的边界。
- 触发条件：Provider 新增字段或能力时尝试把差异塞进共享 Message/Capability 大对象。
- 根因：没有区分差异泄漏的方向。
- 架构影响：序列化差异留在 wire/native 包；能力差异通过 capability profile；策略差异通过 Kernel 小接口组合。
- 缓存影响：canonical bytes 只由 wire/strategy 控制，能力变化必须显式进入 cache plan revision。
- 修复方案：沿三类框架新增 Provider 边界评审和 fixture。
- 未采用方案及原因：不以“JSON 形状相似”作为共享抽象的依据。
- 回归测试：provider boundary、capability matrix 和 cache golden。
- 关联 ADR/Issue/PR：ADR-0002、ADR-0004。
- 后续行动：新增 Provider 时必须在 OpenSpec proposal 中说明三类差异归属。

### [P1][2026-09-29] Provider compiler 必须唯一拥有 canonical request bytes

- 状态：已解决当前双 Provider 文本请求
- 影响版本或提交：OpenSpec `harden-architecture-contract-compliance`
- 现象：golden/fingerprint 可以基于一份序列化结果，而 transport 又对 `Body any` 二次 marshal，真实 HTTP bytes 存在漂移入口。
- 触发条件：JSON codec 选项、字段默认值或调用方对象在编译后发生变化。
- 根因：request serialization 有 Provider 与 transport 两个 owner，缓存比较的对象不一定等于实际发送正文。
- 架构影响：OpenAI/Anthropic 各自使用 typed builder 和 compiler 生成不可变 canonical JSON；transport 只校验并发送深拷贝快照。
- 缓存影响：request golden、stable fingerprint、uninterrupted/restored 比较与真实 HTTP body 现在使用同一份 compiler 产物。
- 修复方案：移除 transport marshal，将 canonical 值对象的合法性、大小和不可变性固定在构造边界。
- 未采用方案及原因：未继续向 transport 传 typed request，因为那会保留第二个序列化点；也未暴露共享可变 `[]byte`。
- 回归测试：`internal/codec/json_test.go`、`internal/provider/transport/client_test.go`、双 Provider `request_test.go`、`integration_test.go`、`restore_test.go`。
- 关联 ADR/Issue/PR：OpenSpec `harden-architecture-contract-compliance`；落实现有缓存与 Provider 边界，不新增 ADR。
- 后续行动：任何新 Provider/compiler 都必须证明网络正文与 golden bytes 逐字节一致。

### [P1][2026-09-29] OpenAI Responses 终态必须绑定 created identity

- 状态：已解决
- 影响版本或提交：OpenSpec `harden-architecture-contract-compliance`
- 现象：无状态 reducer 只看 event type，会接受缺少 `response.created`、冲突 response ID 或不合法顺序的终态。
- 触发条件：兼容网关串流、乱序、重复 created/terminal，或不同 response 的 terminal 被混入同一连接。
- 根因：response identity 与事件状态分散在 Provider loop，reducer 没有 sample 级 owner。
- 架构影响：每条 stream 创建独立 reducer，固定 created ID、active 状态、有序 item 与唯一 terminal；failed/incomplete 也必须匹配 identity。
- 缓存影响：拒绝把错误 response 的输出提交进 native history，防止后续请求与恢复 fingerprint 分叉。
- 修复方案：非法顺序或 ID 冲突返回稳定 stream protocol fault；仅 active、non-terminal 状态下忽略未知 well-formed event。
- 未采用方案及原因：未只在 Provider loop 保存一个字符串，因为这会把状态转换和验证拆给两个 owner；也未兼容缺失 created 的非标准网关。
- 回归测试：`internal/provider/openai/reducer_test.go`、`provider_test.go`、`integration_test.go`。
- 关联 ADR/Issue/PR：OpenSpec `harden-architecture-contract-compliance`；未改变 wire 能力范围，不新增 ADR。
- 后续行动：新增 Responses event 时先扩展同一状态机和 fixture，不绕过 identity 校验。

### [P1][2026-10-07] 消费端协议失败不能提前放弃 Provider channel

- 状态：已解决双 Provider 文本流生命周期
- 影响版本或提交：OpenSpec `harden-provider-stream-lifecycle`
- 现象：Runtime 收到零值事件、重复 terminal 或 terminal 后事件时立即返回，会停止读取有界输出 channel，使 Provider producer 阻塞在后续发送，Conversation 长期保持 active，并污染下一 turn 与 shutdown。
- 触发条件：Provider 或测试 fake 违反唯一 terminal 契约，或调用取消与 terminal/transport 清理并发发生。
- 根因：terminal 既被当作业务结果，又被误当作 producer 已退出的完成信号；消费 owner 没有在提前失败后继续承担排空职责。
- 架构影响：`StreamEvent` 改为五类封闭 typed constructor 与只读 accessor；Runtime 为每次 stream 派生 context，验证并保留首错，取消后同步排空到 producer 关闭。Provider 创建者仍唯一关闭 channel，channel close 才表示 transport、active 状态和 goroutine 清理完成。现行宿主使用四类事件的迭代契约，自然迭代结束表示同一生产者完成清理。
- 缓存影响：不改变 request bytes、native history、Session records、usage 或 fingerprint；失败 sample 不 finalize，也不进入下一请求。
- 修复方案：首次消费协议错误立即取消派生 context，停止向宿主转发但继续读取；terminal 后任何事件都转为 `stream_protocol_error`，等待 channel close 后再 durable 写入唯一失败边界。AgentLoop 和 shutdown 复用同一完成信号，不增加 watchdog 或无 owner waiter。
- 未采用方案及原因：不启动后台 drainer，因为这会让 RunTurn 在清理未完成时返回；不让消费方关闭 Provider channel，因为 channel 仍由 producer 创建并拥有；不增加超时 goroutine，因为超时返回不能转移资源 ownership。
- 回归测试：`internal/provider/provider_test.go`、双 Provider `provider_test.go`/`integration_test.go`、`internal/runtime/runtime_test.go`、`internal/runtime/agent_loop_test.go`、`internal/headless/stream_runner_test.go`。
- 关联 ADR/Issue/PR：OpenSpec `harden-provider-stream-lifecycle`；沿用现有 Provider/Runtime ownership，不新增 ADR。
- 后续行动：P3 Tool Loop 的多 sample stream 必须复用唯一 terminal、派生 context与同步排空契约，不得为工具边界引入第二个 channel owner。

## 5. P2 Session 与 Headless Agent Loop

### [P2][2026-09-28] JSONL 不能只复制 Claude Code 或 Codex 的表面报文

- 状态：已解决当前文本切片
- 影响版本或提交：OpenSpec `add-jsonl-session-resume`
- 现象：Claude Code 的 transcript 会混合用户/assistant/tool/progress 等消息，Codex rollout 则记录 response item、event 和上下文；二者都包含工具相关事实，但记录边界、恢复来源和宿主事件并不相同。直接照搬任一 JSONL 形状会把 Provider wire、运行时展示和副作用事实耦合。
- 触发条件：在工具尚未实现时先设计 Session schema，并要求未来无损承接 thinking、tool use 和 MCP call。
- 根因：把“JSONL 是容器”误当成“所有事件共享同一语义”。Provider native history、工具幂等 ledger 和 RuntimeEvent 实际具有不同提交时机与恢复责任。
- 架构影响：公共 envelope 只负责当前结构、顺序、批次、归属与完整性；`provider_native_commit` payload 由对应 Provider 私有解码。当前 kinds 除会话与文本回合事实外，已包含 `tool_call_ready`、`tool_execution_started` 和 `tool_call_result`；未来 permission、hook、subagent、cache 使用独立强类型 kind，展示事实不得通过 optional record 绕过完整恢复校验。
- 缓存影响：Session envelope 和动态路径不参与 Provider 请求 canonical bytes；恢复后的请求字节必须与未退出进程的下一轮一致。
- 修复方案：OpenAI 保存 user input item 与有序 output items，Anthropic 保存 user/assistant message、metadata 与 usage presence；共享层只传递 opaque envelope。Read tool result 已在副作用 durable 后作为下一次请求的 input-only native 增量提交，不重复 assistant tool call；MCP call 未来复用工具事实边界，但其 manifest/capability 另行版本化。
- 未采用方案及原因：未将 tool/thinking/MCP 预先塞入通用 `map[string]any`，也未以 UI transcript 反向构造 Provider 请求；这些做法无法保证类型、幂等和 opaque reasoning 无损。
- 回归测试：`internal/provider/openai/commit_test.go`、`internal/provider/anthropic/commit_test.go`、`internal/app/resume_e2e_test.go`。
- 关联 ADR/Issue/PR：ADR-0002、ADR-0003；OpenSpec `add-jsonl-session-resume`。
- 后续行动：Read 的 tool call/result ledger、golden 和恢复 fixture 已由 `add-read-tool-loop` 补齐；MCP、subagent、compaction 分别在对应阶段扩展，不修改既有 payload。

### [P2][2026-09-28] 恢复正确性需要 envelope、batch、语义三层校验

- 状态：已解决当前 schema
- 影响版本或提交：OpenSpec `add-jsonl-session-resume`
- 现象：只校验每行 JSON 可解析，仍可能接受换序、跨线程混写、未知 required 记录、半个成功提交或完整 JSON 但未写完的尾批次。
- 触发条件：进程在多行 commit 中途退出、文件尾部半行、人工修改、磁盘错误或错误版本的 reader 打开新 schema。
- 根因：单行 checksum 不能表达多记录原子边界，也不能判断一组记录能否形成可恢复的 Provider 历史。
- 架构影响：Loader 第一层严格验证单一当前字段结构、canonical UUIDv7/UTC、checksum、文件归属和单调 seq；第二层只向 ReplayPlanner 暴露完整连续 batch；第三层由 Provider 事务式解码全部 native commits，任一错误都不返回部分历史。
- 缓存影响：阻止损坏历史生成看似合法但字节不同的续写请求。
- 修复方案：只允许修复 EOF 尾部半行和最后一个未完成 batch，修复后截断并 `Sync`；中段损坏、完整但校验失败的末行、未知 required 版本全部硬失败。若完整日志以未闭合 turn 结束，恢复先追加 `turn_failed(code=session_interrupted)` 补偿记录，再开始新 turn。
- 未采用方案及原因：不跳过坏行继续扫描，不自动猜测未知 required payload，也不把尾批次中的部分 native commit 交给 Provider。
- 回归测试：`internal/session/loader_test.go`、`internal/session/replay_test.go`、`internal/session/current_fixture_test.go`、`internal/app/resume_e2e_test.go`。
- 关联 ADR/Issue/PR：ADR-0003；OpenSpec `add-jsonl-session-resume`。
- 后续行动：稳定发布后首次引入真实 schema/payload revision 时必须先批准兼容窗口，并增加从不可变历史 fixture 到当前 replay model 的版本专属 regression；SQLite 重建只能消费相同 ReplayPlanner 输出。

### [P2][2026-09-28] 进程内 writer 串行化不能替代 journal 跨进程所有权

- 状态：已解决当前协作进程边界
- 影响版本或提交：OpenSpec `harden-session-journal-ownership`
- 现象：旧实现只在单个 `JournalWriter` 实例内串行化 append，Loader 在 load/repair 后关闭文件，再重新打开续写；两个 Repository 或进程可能从相同 seq 写入，活动 writer 存在时另一个进程也可能截断 torn tail。
- 触发条件：两个 EasyCode 进程同时 resume 同一 thread，或第二个进程在第一个 writer 活跃期间打开带损坏尾部的 journal。
- 根因：把 goroutine 级 actor 顺序误当成 thread journal 的完整所有权，且 load/repair 与 writer 启动之间存在无锁窗口。
- 架构影响：Repository 的可写入口只返回绑定实际 journal handle 的 exclusive lease；同一 lease 从首个 record 读取前覆盖 repair、ReplayPlanner、配置校验、Provider 事务式恢复、interrupted-tail 补偿和 writer 最终 `Sync`/关闭。busy 使用稳定 `session_busy`，在读取、Provider 恢复、TUI 或 journal 修改前快速失败。
- 缓存影响：lease、路径、PID 和时间状态不进入 Provider 请求；双 Provider 回归继续保证 uninterrupted 与 restored 请求的 canonical bytes、native 顺序和 fingerprint 等价。
- 修复方案：Darwin/Linux/Windows 使用非阻塞 OS file lock，Loader 借用、writer 单向接管同一 lease；append admission 使用有界非阻塞队列，Close 先线性化 closing 后继续 drain。真实子进程通过 pipe ready/control 握手验证竞争、正常关闭和异常退出释放，不用 sleep 猜测锁状态。
- 未采用方案及原因：不使用 PID lockfile、TTL 清理或进程级全局 mutex；它们不能绑定当前 journal handle，且会引入 stale metadata 或无法保护其他进程。
- 回归测试：`internal/session/lease_test.go`、`internal/session/writer_test.go`、`internal/session/current_fixture_test.go`、`internal/app/session_process_test.go`、`internal/app/session_service_test.go`。
- 关联 ADR/Issue/PR：OpenSpec `harden-session-journal-ownership`。
- 后续行动：OS file lock 是 advisory lock，只约束当前协作版本；旧版或非协作进程仍可绕过。发布或回滚时禁止新旧二进制同时写同一 thread，绕过锁的修改继续依靠 checksum、seq 和完整回放校验判损。

### [P2][2026-09-28] Provider 内存提交必须晚于 durable batch

- 状态：已解决
- 影响版本或提交：OpenSpec `add-jsonl-session-resume`
- 现象：若 Provider 在收到成功终态时立即把输出写入内存，而 JSONL 随后写盘失败，当前进程能继续携带一段重启后不存在的历史；反过来先发布成功再持久化也会让 UI 与恢复状态分叉。
- 触发条件：成功 stream 终态之后发生短写、`Sync` 失败、取消与 completed 竞态，或 finalizer 被重复调用。
- 根因：Provider reducer、Session writer 和 Runtime terminal 缺少明确提交接缝。
- 架构影响：Provider 只生成 opaque `NativeCommitEnvelope` 和一次性 `PreparedSample`；Runtime 按“写入 native commit + turn complete 的完整 batch并 `Sync` -> finalize Provider memory -> 发布成功 terminal”排序。持久化结果不确定时 Runtime poison，禁止同实例继续采样。
- 缓存影响：同一 committed history 在 live 与 resume 路径产生相同下一请求 bytes/fingerprint。
- 修复方案：finalizer 使用 once 语义，Provider restore 先在临时历史事务式验证，再整体替换。取消/失败不生成 native commit；completed 已形成 prepared result 时，晚到取消不能撤销 durable 提交。
- 未采用方案及原因：不使用异步 best-effort writer，也不允许从 RuntimeEvent 回放 Provider history。
- 回归测试：`internal/runtime/runtime_test.go`、双 Provider `commit_test.go`、`internal/app/resume_e2e_test.go`。
- 关联 ADR/Issue/PR：ADR-0002、ADR-0003；OpenSpec `add-jsonl-session-resume`。
- 后续行动：Read tool result 已沿用同一 durable-before-memory 原则；其他副作用继续复用该边界。compaction/fork 未来只能 append checkpoint/cursor 与 child metadata，不得重写原日志。

### [P2][2026-09-29] 机器 stdout 不能直接复用内部 RuntimeEvent

- 状态：已解决当前文本 headless 切片
- 影响版本或提交：OpenSpec `add-headless-text-output`
- 现象：直接输出 RuntimeEvent 会暴露 timestamp、opaque payload 和未实现 kind；文本 delta 边到边写又会让失败的 shell 命令留下看似成功的部分结果。stdout 写失败后若继续输出错误对象，还会形成不可解析的混合或半行协议。
- 触发条件：为 `--print/--json` 复用 TUI event envelope、从 transcript 提取最终答案，或让多个 goroutine 直接写 stdout。
- 根因：进程内宿主协议、Session 事实源和外部机器协议具有不同兼容性、提交时机与清理责任，不能因都使用 JSON 就合并。
- 架构影响：`internal/headless` 与 TUI 平级，只消费最小 `ChatSession`；JSONL v1 使用独立封闭 event union、严格身份/顺序校验和单 writer 背压。文本结果晚于 durable `turn_completed` 与 stream 闭合；app outcome 区分已报告终态和 stdout 失效，避免 cmd 重复输出。
- 缓存影响：headless 不读取 `SemanticHistoryView` 构造请求，也不把输出事件写入 Session；双 Provider 回归证明 uninterrupted 与 restored 的下一请求 canonical bytes 和 fingerprint 等价。
- 修复方案：在装配前完成 4 MiB 有界 UTF-8 prompt 解析；JSON encoder 先生成完整单行 object 再处理短写，首次失败后永久停用 stdout；取消和断管都执行一次 Interrupt 并 drain Runtime，再按唯一 owner 顺序释放 journal lease 和 Provider。
- 未采用方案及原因：不直接 marshal RuntimeEvent，不抓取 TUI transcript，不安装全局 stdout guard，也不提前声明 usage/reasoning/tool 机器事件；这些方案会固化内部字段、污染 stdout 或暴露没有完整 producer/persistence 的能力。
- 回归测试：`internal/headless/*_test.go`、`internal/app/headless_e2e_test.go`、`cmd/easycode/main_test.go`、双 Provider restore/fingerprint tests。
- 关联 ADR/Issue/PR：OpenSpec `add-headless-text-output`。
- 后续行动：新增外部事件必须通过 OpenSpec 演进 JSONL fixture；stdin JSON 与双向控制已由独立 streaming DTO/fixture 交付，不扩宽一次性协议；独立 usage 更新和 reasoning/tool 事件仍未实现。`turn.completed` v1 已通过 `add-durable-sample-usage` 增加 required usage；`--continue` 复用同一 resume/headless 投影路径。

### [P2][2026-10-05] Follow-up queue 不能伪装成 same-turn steer 或 durable acceptance

- 状态：已解决当前同进程多 turn 切片
- 影响版本或提交：OpenSpec `add-runtime-input-control-loop`
- 现象：活动 turn 期间收到的新输入容易被直接注入当前 prompt、与其他输入拼接，或仅凭 `queued` response 被调用方误认为已经写入 Session；stdin EOF 也容易被错误实现为取消当前工作。
- 触发条件：长期 headless 进程同时处理 submit、interrupt、EOF/shutdown 和 Provider terminal，且当前 turn 只有一次 sampling、没有 Tool Loop safe point。
- 根因：把 admission obligation、durable turn start 和模型内部 steer 混为同一语义，并让 reader/worker 分别读写共享 active/queue 状态。
- 架构影响：Session-bound AgentLoop 成为唯一 admission owner；活动期输入只进入有界 FIFO，每项形成后续独立 turn。command result 先输出，只有 `turn.started` 表示 durable；request identity、queue 与 control output 不进入 Session 或 Provider history。stdout 仍由唯一 writer 投影独立 streaming DTO。
- 缓存影响：control metadata 不参与 Provider request canonical bytes、ContextPlan segment 或 fingerprint；双 Provider 同进程回归与直接 facade 请求 bytes/fingerprint 等价。
- 修复方案：EOF 进入 draining 并执行全部已接受输入；显式 shutdown 进入 closing、取消活动 turn并发布 queue discard。interrupt 必须匹配活动 `turn_id`。caller context 只参与无缓冲 handoff，owner 接受后不再保存或观察该 context。
- 未采用方案及原因：未实现 Claude Code 风格全局 priority queue、`now/next/later` 或 same-turn injection，因为当前没有能维持 Provider-native history 与工具配对的安全插入点；这些能力留待 P3 Tool Loop。
- 回归测试：`internal/protocol/command_test.go`、`internal/runtime/agent_loop_test.go`、`internal/headless/stream_*_test.go`、`internal/app/headless_e2e_test.go`、`cmd/easycode/main_test.go`。
- 关联 ADR/Issue/PR：OpenSpec `add-runtime-input-control-loop`。
- 后续行动：P3 定义 tool result 后的 sampling safe point，再单独设计 same-turn steer；TUI 需要 queue 交互时迁移到 AgentLoop 并删除旧 ChatSession facade。

### [P2][2026-09-29] 路径预检不能代替绑定实际句柄的安全判断

- 状态：已解决 macOS/Linux；其他平台失败关闭
- 影响版本或提交：OpenSpec `harden-architecture-contract-compliance`
- 现象：先 `Lstat` 再 `Open` 时，攻击者可在两步之间把配置、日期目录或 journal 替换为 symlink/其他对象。
- 触发条件：路径组件在检查与打开之间发生确定性交换，尤其是 load/repair 与 writer 接管边界。
- 根因：安全判断绑定路径名的旧时快照，而后续读写绑定另一个实际对象。
- 架构影响：配置使用 no-follow opener；Session 从已打开父目录以 `openat/mkdirat` 逐级取得 handle，lease、load、repair 和 writer 复用最终 journal handle。
- 缓存影响：无直接影响；阻止数据根外内容被读入 Session 后污染恢复请求。
- 修复方案：从同一实际 handle 校验类型、权限和大小，使用真实 symlink 与故障注入交换点做确定性回归；不支持的平台明确失败关闭。
- 未采用方案及原因：未保留 `Lstat` + `Open` 或仅做字符串 containment，因为都不能证明检查对象就是使用对象。
- 回归测试：`internal/config/config_test.go`、`internal/session/repository_security_test.go`、`internal/session/lease_test.go`、`internal/app/session_service_test.go`。
- 关联 ADR/Issue/PR：OpenSpec `harden-architecture-contract-compliance`；落实既有安全硬约束，不新增 ADR。
- 后续行动：P8 为 Windows 等平台实现等价 handle-relative 语义并运行真实平台测试；此前不得安全降级。

### [P2][2026-09-29] Session 核心 payload 不能通过 any 与反射 registry 传播

- 状态：已解决当前强类型记录集合
- 影响版本或提交：OpenSpec `harden-architecture-contract-compliance`
- 现象：导出的 `RecordDraft.Payload any` 与 `DecodePayload() any` 允许调用方拼出 kind/payload mismatch，错误只能在写入或 replay 时通过 type assertion 暴露。
- 触发条件：Runtime/app 直接构造 draft，或 registry 用 reflect 分配 payload 后遗漏 revision-specific 语义校验。
- 根因：异构记录为了复用一个动态入口而牺牲了构造合法性与协议边界。
- 架构影响：`RecordDraft` 成为 sealed 值类型；每个当前 kind 各有 typed constructor、strict decoder 和 validator，descriptor 只返回常量元数据。
- 缓存影响：保持当前 JSONL canonical bytes、checksum 与恢复后 Provider request bytes 确定。
- 修复方案：constructor 立即验证并编码独立 `json.RawMessage`，ReplayPlanner 通过显式 switch 调用目标 decoder。
- 未采用方案及原因：未把动态类型转移到 callback interface 或泛型 registry，因为仍会隐藏 kind 契约；产品尚未稳定发布，因此不保留旧开发 wire reader。
- 回归测试：`internal/session/draft_test.go`、`codec_test.go`、`replay_test.go`、`current_fixture_test.go`。
- 关联 ADR/Issue/PR：ADR-0003；OpenSpec `harden-architecture-contract-compliance`，不新增长期决策。
- 后续行动：稳定发布后若引入真实 revision，必须同时增加 typed constructor、strict decoder、validator、不可变 migration fixture、兼容窗口和删除条件。

### [P2][2026-09-29] Durable append 前必须重新验证 PreparedSample

- 状态：已解决
- 影响版本或提交：OpenSpec `harden-architecture-contract-compliance`
- 现象：导出类型的零值或非法复制可能让 Runtime 在 Provider constructor 之外收到无效 sample，并退化成空 envelope 或错误 finalizer 顺序。
- 触发条件：错误/恶意 Conversation 返回 nil、零值、已 finalize 或内部 payload 非法的完成样本。
- 根因：Runtime 只信任 Provider 创建路径，没有在不可逆 durable append 前守住自己的输入边界。
- 架构影响：envelope clone/validate 显式返回 error；Runtime 在构造 typed draft 和写盘前重新复制验证，并只在成功 `Sync` 后调用一次 finalizer。
- 缓存影响：无效样本不能进入 native history，避免 live memory、JSONL 和 restored request bytes 分叉。
- 修复方案：无效完成样本只 durable 收口 `turn_failed`，不得写 native commit/turn completed，也不得运行 finalizer。
- 未采用方案及原因：未依赖“正常 Provider 不会返回非法值”的假设，因为 Go 导出类型始终可构造零值，Runtime 必须独立防御。
- 回归测试：`internal/provider/provider_test.go`、`internal/runtime/runtime_test.go`、双 Provider commit/restore tests。
- 关联 ADR/Issue/PR：ADR-0002、ADR-0003；OpenSpec `harden-architecture-contract-compliance`，不新增 ADR。
- 后续行动：未来工具副作用或其他 prepared commit 复用同一重验与 durable-before-memory 边界。

### [P2][2026-09-30] 会话发现不能把文件属性或派生数据库当作事实

- 状态：已解决当前 Catalog 与 `--continue` 切片
- 影响版本或提交：OpenSpec `add-rebuildable-session-catalog`
- 现象：若直接按 journal mtime 排序、字符串读取 head/tail 提取 metadata，或把 SQLite row 当成可恢复历史，外部触碰文件、半写 batch、未知 required revision 和陈旧索引都可能让应用选择错误会话。
- 触发条件：实现最近会话发现、删除后索引重建、活动 writer 协调或选择后恢复时绕过 Loader/ReplayPlanner。
- 根因：文件系统属性、轻量文本扫描和派生索引都无法证明 envelope、checksum、batch、lifecycle 与 Provider-native payload 已完整验证。
- 架构影响：JSONL 保持唯一事实源；Catalog 通过 descriptor-relative 枚举、逐 journal exclusive lease、Loader、ReplayPlanner 和纯 Projector 生成最小 SQLite 投影。`--continue` 只从精确兼容 row 选择 thread ID，关闭 Catalog 后仍进入既有 `sessionService.resume` 重新校验并取得连续 writer lease。
- 缓存影响：Catalog path、record timestamp、session/thread identity 和 SQLite metadata 不进入 Provider request；双 Provider e2e 比较 uninterrupted、显式 resume 与 continue 的实际 request bytes、native item 顺序和 fingerprint。
- 修复方案：recency 使用最后 committed record timestamp，并以 canonical thread ID 降序打破平局；reconciliation 在 transaction 外完成全部文件 I/O且任一时刻只持有一个 journal lease，短 transaction 只应用已验证投影。数据库缺失、损坏或 schema 不兼容时从 JSONL 原子重建。当前实现已改用私有 JSON 快照，见本篇 Catalog 首次 I/O 的记录。
- 未采用方案及原因：不采用 mtime 排序，因为它可被外部修改；不采用字符串 head/tail，因为它会形成绕过 strict decoder 的第二套解析器；不采用 DB-as-truth 或 DB-first 快路径，因为当前没有可靠实时索引维护，陈旧 row 不能替代恢复事实。
- 回归测试：`internal/session/catalog/*_test.go`、`internal/session/repository_enumeration_test.go`、`internal/app/resume_e2e_test.go`、`internal/app/headless_e2e_test.go`、`cmd/easycode/main_test.go`。
- 关联 ADR/Issue/PR：ADR-0003；OpenSpec `add-rebuildable-session-catalog`，未引入新的长期事实源决策。
- 后续行动：选择器、显式标题与元数据检索已落地。项目聚合、标签、正文检索与实时索引仍待规划。首次打开、显式刷新与每次离线列表仍完整协调，选择器内匹配与翻页只读本次已验证的内存视图。2026-09-30 在 Darwin/arm64 Apple M1 Pro 上对 25 个 journal 的一次开发基准为约 5.55 ms、4.94 MB、14934 allocs/op，仅作为后续优化对照，不作为跨平台阈值。

### [P2][2026-10-04] Usage 必须与 Provider sample 共享 durable 边界

- 状态：已解决当前文本 sample 切片
- 影响版本或提交：OpenSpec `add-durable-sample-usage`
- 现象：只在完成事件中临时计算 usage 会在崩溃恢复后丢失事实；只保存 turn 累计量又无法与 Provider 原始响应审计对应。把缺失字段当成零还会制造虚假的精确数据。
- 触发条件：Provider completed response 包含完整、部分或显式为零的 usage，随后发生 Session 写入失败、进程恢复或 headless 投影。
- 根因：raw Provider 观测、共享 normalized sample 事实和 turn/宿主投影属于不同所有权层，但此前没有同一个 prepared/durable 边界。
- 架构影响：`PreparedSample` 原子携带 native envelope 与不可变 `SampleUsage`；Runtime 将 `provider_native_commit`、`sample_usage` 和 `turn_completed` 作为唯一 v1 成功 batch Sync，再 finalize 并发布带 usage 的完成事件。Session、protocol 和 headless 各自拥有强类型 wire DTO。
- 缓存影响：raw/normalized usage 不进入 RequestCompiler 或 fingerprint；后续缓存比例只能读取 normalized 三态指标，不能直接混用两家原始字段。
- 修复方案：五项指标显式区分 known、unknown、not-applicable，保留 `known:0`；两家 Provider 保留 raw usage 并投影 normalized usage，恢复与不中断请求的 canonical bytes/fingerprint 保持一致。
- 未采用方案及原因：不新增 v2 或双 reader，因为当前契约尚未稳定发布，保留错误开发基线只会制造永久兼容分支；不把 normalized usage 塞进 opaque native payload，因为 Session 不应解释 Provider wire。
- 回归测试：`internal/domain/usage_test.go`、双 Provider reducer/commit/restore tests、`internal/session/*_test.go`、`internal/runtime/runtime_test.go`、`internal/headless/*_test.go`、`cmd/easycode/main_test.go` 和双 Provider app e2e。
- 关联 ADR/Issue/PR：ADR-0002、ADR-0003；OpenSpec `add-durable-sample-usage`，不新增 ADR。
- 后续行动：成本、配额、TUI usage 展示、缓存请求策略和多 sample 工具回合仍需独立 change；ContextPlanner/token estimator 已由 `add-deterministic-context-planning` 落地。只有冻结契约无法加法演进且旧消费者必须并存时才新增 revision。

### [P2][2026-10-04] 上下文占用不能由累计 usage 或单一语义视图推断

- 状态：已解决确定性规划基线
- 影响版本或提交：OpenSpec `add-deterministic-context-planning`
- 现象：累计每轮 normalized usage 会重复计算不断增长的历史前缀；只估算 `SemanticHistoryView` 又会漏掉 thinking、signature、redacted thinking 和 encrypted reasoning；把两种估算相加还会再次计算可见文本。根据 model 字符串维护窗口表则可能对自定义 `base_url` 做出错误硬拒绝。
- 触发条件：请求前估算下一轮上下文、恢复包含 opaque reasoning 的会话，或对用户配置的 context window 执行本地准入判断。
- 根因：Provider sample usage、可见语义投影、下一请求实际重放的 native history 和模型窗口属于不同事实边界，不能互相替代。
- 架构影响：ContextPlanner 只组合强类型快照；共享层从 `SemanticHistoryView` 估算可见文本，每个 Provider 从 committed native history 生成只含 family/revision/method/state/tokens 的 footprint。Runtime 在 durable `turn_started` 后、Provider stream 前完成规划。
- 缓存影响：semantic estimate 与 native footprint 使用 `max` 覆盖合并而不是相加；normalized usage 不进入 context occupancy、request compiler 或 cache fingerprint。只有 `provider_profile` 进入当前稳定前缀，history 与 input 保持尾部稳定级别。
- 修复方案：使用版本化本地 `byte_heuristic_v1` 和饱和运算，显式保留 `estimated/unknown`；窗口、输出预留和安全余量只接受用户 JSON 配置，不根据 model 名称推断。只有配置存在、估算完整且总量严格超过有效上限时返回 `context_limit_exceeded`。
- 未采用方案及原因：不调用远程 token count，避免规划引入网络副作用；不从 normalized usage 累计上下文，不从语义历史重建 Provider 请求；不把 prompt、opaque bytes 或完整计划写入 Session/Event/日志。
- 回归测试：`internal/domain/context_estimate_test.go`、`internal/context/estimate/*_test.go`、`internal/context/planning_test.go`、双 Provider `footprint_test.go`/restore tests、`internal/runtime/runtime_test.go`、`internal/config/config_test.go` 和 `internal/app/resume_e2e_test.go`。
- 关联 ADR/Issue/PR：ADR-0002；OpenSpec `add-deterministic-context-planning`，不新增 ADR。
- 后续行动：精确 tokenizer、远程计数、项目指令、tool/skill sources、实际 Provider cache policy、compaction 和 context UI 必须分别通过后续 change 接入现有来源/方法契约。

### [P2][2026-10-07] 项目指令发现与会话恢复必须是两个独立事实边界

- 状态：已解决层级项目指令切片
- 影响版本或提交：OpenSpec `add-hierarchical-project-instructions`
- 现象：若 resume 从 Session `creation_cwd` 重读旧规则，或把项目指令提交为普通 user history，新进程会使用过期上下文，连续轮次还会重复叠加规则并污染 native history。
- 触发条件：项目文件在进程运行期间变化、从不同绝对目录恢复同一 thread，或 RequestCompiler 与 finalizer 共用同一个 user item。
- 根因：启动环境上下文、Provider-native 对话事实和 Session 恢复事实具有不同生命周期；把三者合并会让热更新、缓存 revision 和历史重放互相污染。
- 架构影响：应用在 Session/Catalog/Provider 打开前只发现一次不可变快照；Runtime 构造期深拷贝并覆盖宿主逐轮附着值；Provider RequestCompiler 单独生成临时 context，consumer/finalizer 只持有真实 user item。
- 缓存影响：快照 canonical bytes 只包含 renderer/schema revision、项目根相对来源、正文、截断状态和预算；mtime、inode、绝对 cwd 与 Session identity 不参与 `project_stable` fingerprint。空快照不改变既有请求 bytes。
- 修复方案：Darwin/Linux 使用目录 fd、`openat`/`fstatat`、`O_NOFOLLOW` 和打开后 `fstat` 绑定检查与读取；拒绝 symlink/特殊文件/非法 UTF-8，按 root-to-cwd 顺序在包含 framing 的默认 32 KiB 总预算内截断。Loader 与领域快照共享 4 MiB 硬上限，极大参数在读取和预分配前拒绝；canonical bytes 统一由 `internal/codec` 生成。resume 使用当前启动目录重新发现，既有 journal 和 native commits 保持不变。
- 未采用方案及原因：不采用 `Lstat` 后按路径 `ReadFile`，因为存在 TOCTOU；不采用 lossy UTF-8 或跟随 symlink，避免隐藏来源变化；不把快照写入 Session，因为它不是对话事实；不实现文件 watcher，避免活动会话中途改变请求前缀。
- 回归测试：`internal/context/projectinstructions/*_test.go`、`internal/domain/project_instructions_test.go`、`internal/context/planning_test.go`、双 Provider request/integration/restore tests、`internal/runtime/runtime_test.go`、`internal/app/project_instructions_test.go` 和双 Provider app e2e。
- 关联 ADR/Issue/PR：ADR-0002、ADR-0003；OpenSpec `add-hierarchical-project-instructions`，不新增长期 ADR。
- 后续行动：全局用户指令、includes、`.claude/rules`、权限 world state 与 tool/skill context 需独立 change，并继续保持来源、生命周期与缓存稳定性正交。

### [P2][2026-10-10] 未上线阶段保留多版本 reader 会把开发形状固化成产品债务

- 状态：已解决（`add-search-tools-and-ordered-parallelism`）
- 影响版本或提交：内部 protocol/context、Tool catalog/result、Session envelope
- 现象：固定 `Version()`、Tool input/result revision、Session required/optional registry 和按版本 fixture 同时存在时，每次契约调整都要求维护并未发布的旧 reader，调用方也会开始按版本分支。
- 触发条件：把尚无用户的开发 fixture 当成已发布兼容承诺，或把内容 fingerprint、外部 wire version 与进程内固定版本混为一谈。
- 根因：没有区分发布边界的 canary/外部协议和进程内单一当前强类型值，也没有为兼容代码设定进入条件与退出条件。
- 架构影响：进程内 Command/Event/ContextPlan 不携带固定版本；Tool catalog 只使用内容 fingerprint；Session/native/checkpoint 只保留唯一当前结构与按 kind 的唯一 decoder。headless JSONL v1 保留外部协议；Catalog 按结构校验，不依赖 `user_version`。
- 缓存影响：删除虚构 revision 后，Tool segment 只由排序后的 facade 名称、描述与 canonical schema bytes 失效，动态 Session/cwd/time 不进入稳定前缀。
- 修复方案：直接替换 `testdata/current`，旧开发 shape 在 repair/恢复前失败关闭，并增加 AST/fixture 目录架构守卫禁止 V1/V2/Legacy、optional API 和 version 参数 registry 回流。
- 未采用方案及原因：不保留旧 reader、migration graph 或 feature flag，因为当前没有已发布数据需要兼容；保留外部 headless 协议与实际内容身份，不以持久化边界为理由预埋格式版本。
- 回归测试：`internal/architecture/architecture_test.go`、`internal/session/current_fixture_test.go`、`internal/headless/*_test.go`、双 Provider restore tests。
- 关联 ADR/Issue/PR：OpenSpec `add-search-tools-and-ordered-parallelism`；这是发布前演进规则，不新增长期 ADR。
- 后续行动：稳定发布后首次需要破坏性 revision 时，必须先通过 OpenSpec 明确不可变历史 fixture、兼容窗口、迁移方向和删除条件。

重点关注 JSONL 尾部损坏、事件顺序、取消时 flush、Catalog 重建和 native history 恢复。

## 6. P3 Coding Tools 与安全执行

以下条目包含 2026-10-07 对 Claude Code 与 Codex 参考实现的设计调查，以及 `add-read-tool-loop` 实现期间验证过的具体风险。尚未落地的条目保持“发现”；已由实现与回归测试闭环的条目标记为“已解决”。

### [P3][2026-10-07] Call ID 不能把任意外部副作用变成 exactly-once

- 状态：发现（设计阶段）
- 影响版本或提交：P3 Tool 架构探索，尚未进入实现 change
- 现象：若把 call ID 去重描述为“保证不重复副作用”，进程可能在外部写入成功后、结果 durable 前崩溃；恢复器无法判断副作用是否发生，自动重试可能造成第二次写入或命令执行。
- 触发条件：`execution_started` 后执行文件、进程或网络副作用，随后在结果成功 `Sync` 前崩溃。
- 根因：本地 ledger 只能证明 EasyCode 是否已经接收调用，不能与所有外部系统建立原子提交。
- 架构影响：ledger 的统一承诺限定为自动执行至多一次；`execution_started_durable` 是接收线性化点，开始后无确定结果恢复为 `outcome_uncertain` 并禁止自动重跑。只有 executor 提供可靠 idempotency key 或可验证提交协议时，具体 capability 才能声明更强语义。
- 缓存影响：不确定状态和 ledger identity 不进入稳定 prompt 前缀；补偿 output 必须保持 Provider-native call/output 配对。
- 修复方案：先 durable ready 和 execution start，再执行；结果成功后单独 durable。恢复器对 started-without-result 失败关闭并要求显式处置。
- 未采用方案及原因：不使用参数哈希推断“相同调用”，因为相同参数可能是用户有意重复；不把未知结果当失败自动重试，因为会扩大副作用。
- 回归测试：规划随首个副作用工具 change 增加确定性崩溃点、重复 invocation、结果 `Sync` 失败、恢复不重跑和补偿 output fixture。
- 关联 ADR/Issue/PR：[Tool 系统架构设计](../architecture/tool-system.md)；后续对应 OpenSpec change。
- 后续行动：所有 Tool UI 和文档统一使用“至多一次自动执行”和“不确定结果”，禁止笼统宣传 exactly-once。

### [P3][2026-10-07] Provider sample 未 durable 前执行工具会制造不可恢复历史

- 状态：发现（设计阶段）
- 影响版本或提交：P3 Tool 架构探索，尚未进入实现 change
- 现象：Claude Code 可在模型流尚未结束时执行已完成的 tool block；如果直接复制该低延迟行为，工具可能已产生副作用，但包含该 call 的 Provider-native sample 尚未写入 Session，崩溃后无法合法恢复调用来源和结果配对。
- 触发条件：完整 tool block 先于 response terminal 到达，Runtime 立即执行，随后 stream、validation 或 Session append 失败。
- 根因：把 UI 可展示的流式完成、Provider sample 完成和副作用 durable 前置事实混为一个边界。
- 架构影响：P3 首版必须等待完整 `PreparedSample`，将 native commit、sample usage 和全部 ready calls 作为一个 batch 成功 `Sync` 后才能执行。流内提前执行只能由未来独立 change 重新证明协议。
- 缓存影响：只有 durable native history 能进入下一次请求；draft、delta 和未提交 sample 不参与 fingerprint 或续写。
- 修复方案：Runtime 统一拥有 `sample -> validate -> durable -> execute -> durable outputs -> next sample` 生命周期；draft 只投影给宿主。
- 未采用方案及原因：不为了首版 latency 复制推测执行，也不把 RuntimeEvent 当成崩溃恢复事实，因为两者都无法保证原生历史完整。
- 回归测试：规划在 `add-read-tool-loop` 覆盖 stream terminal 失败、durable batch 失败时零 executor 调用、成功 `Sync` 后才调用，以及 uninterrupted/restored 下一请求等价。
- 关联 ADR/Issue/PR：[Tool 系统架构设计](../architecture/tool-system.md)；推荐 OpenSpec `add-read-tool-loop`。
- 后续行动：首个 Read 闭环先证明该边界，再评估是否存在值得单独优化的流内执行延迟。

### [P3][2026-10-07] 每个 Tool Call 都必须得到合法 Output 才能继续采样

- 状态：发现（设计阶段）
- 影响版本或提交：P3 Tool 架构探索，尚未进入实现 change
- 现象：验证失败、权限拒绝、取消或崩溃恢复如果只发布 `turn_failed`，Provider-native history 会留下 call 而没有匹配 output；下一次采样可能被 Provider 拒绝，或让恢复与不中断路径产生不同请求。
- 触发条件：tool call 已进入 durable native history，但执行没有正常成功结果。
- 根因：把 Runtime turn 终态误当成 Provider call/output 配对修复机制。
- 架构影响：成功、验证失败、拒绝、取消、executor 失败和 `outcome_uncertain` 都必须生成与原 call 类型及 ID 匹配的 Provider-native output，再决定是否继续或终止 turn。
- 缓存影响：补偿 output 是 native history 的一部分；其内容和顺序必须确定，恢复与不中断 fingerprint 必须等价。
- 修复方案：由 Provider `ToolResultCodec` 编码强类型结果，Runtime 按原 call index 收集并 durable；Session replay 只依据原生 item 与 ledger，不从展示事件猜测。
- 未采用方案及原因：不删除已提交 call，也不把所有错误压成宿主日志，因为这会破坏 append-only 历史或 Provider 协议。
- 回归测试：规划覆盖双 Provider 的拒绝、取消、验证失败、部分并发失败、崩溃补偿和 resume request golden。
- 关联 ADR/Issue/PR：[Tool 系统架构设计](../architecture/tool-system.md)；后续 Tool Loop OpenSpec changes。
- 后续行动：任何新增 Provider tool wire 必须同时提供所有非成功终态的 output fixture。

### [P3][2026-10-07] Resume 不能成为隐式工具执行或 Provider 请求入口

- 状态：已解决（`add-read-tool-loop`）
- 影响版本或提交：P3 Read Tool Loop
- 现象：旧设计曾把ready-without-started定义为resume后继续执行，并把output-committed定义为自动继续sampling。这会让一个看似只读的恢复命令在用户没有新输入时访问文件或网络；未来替换为写工具后还会放大成隐式副作用。
- 触发条件：进程在ready、started、result或tool-output任一durable点退出，随后用户执行resume/continue。
- 根因：混淆“补齐Provider call/output pairing”与“继续完成旧用户请求”，并把Read低风险误当成通用恢复语义。
- 参考实现证据：Claude Code的streaming tool executor会为排队取消的调用直接合成paired `tool_result`，query取消路径会排空剩余调用以生成结果，消息修复对缺失结果只合成占位而不重执行；Codex在调度前先持久化call item，取消dispatch后返回 `aborted by user` output，history normalization对缺失output插入 `aborted`。两者都优先恢复配对，而不是在resume时重放工具副作用。
- 架构影响：正常路径保持 `ready -> started -> result`；只有started接受前的取消允许 `ready -> cancelled result`。resume将ready关闭为 `session_interrupted_before_execution`，将started-without-result关闭为 `outcome_uncertain`，复用已有preview补交output，并以唯一 `turn_failed`关闭旧turn。
- 缓存影响：本地补偿后的native history是下一次用户请求的唯一事实源；恢复本身不生成请求。相同reconciled history在当前进程和再次重启后的下一请求canonical bytes必须一致。
- 修复方案：ReplayPlanner只输出sealed typed recovery plan；Runtime提供显式local reconciliation生命周期；app在宿主暴露前执行它，全程禁止executor和Provider stream。
- 未采用方案及原因：不因Read只读而重试，因为该特例无法安全推广到Write/Exec；不自动继续sampling，因为用户没有授权新的网络动作；不删除call，因为会破坏append-only与Provider原生历史。
- 回归测试：双Provider分别覆盖ready、started、result和output四个截断点，恢复时替换workspace文件证明零重读，断言零Provider请求，并逐字节比较直接继续与再次重启后的下一请求。
- 关联 ADR/Issue/PR：[Tool 系统架构设计](../architecture/tool-system.md)；OpenSpec `add-read-tool-loop`。
- 后续行动：后续所有工具change复用该恢复生命周期；若某capability需要可靠重试，必须单独提出幂等协议和用户可见语义。

### [P3][2026-10-07] 用户批准不能替代 Sandbox 强制边界

- 状态：发现（设计阶段）
- 影响版本或提交：P3 Tool 架构探索，尚未进入实现 change
- 现象：若 approval 直接决定 executor 能做什么，用户批准一条命令可能意外开放 workspace 外写入、网络、敏感环境变量或平台无法安全支持的能力。
- 触发条件：Policy 返回 allow/用户点击批准后，executor 未再受独立 SandboxPlan 限制；或用户编辑命令后复用旧批准。
- 根因：把产品层的意图确认和内核层的 capability enforcement 合并成一个布尔值。
- 架构影响：Policy 只输出 allow/ask/deny 与批准事实；SandboxPlanner 独立生成实际执行边界。修改后的输入必须重新 decode、validate、policy 和 sandbox plan，批准不能覆盖失败关闭的平台能力。
- 缓存影响：临时 approval 状态和易变 sandbox world state 不进入稳定工具 schema；只有必要的确定结果进入 native output。
- 修复方案：权限协议和平台 sandbox 分 change 落地，但执行入口要求两者都满足；headless 遇到 ask 默认拒绝。
- 未采用方案及原因：不以 prompt 警告或用户确认替代 OS/handle 级约束，也不在无交互环境隐式批准。
- 回归测试：规划覆盖拒绝零副作用、批准仍禁止越界、修改输入触发重验、无交互 ask 失败关闭及不支持平台 fallback。
- 关联 ADR/Issue/PR：[Tool 系统架构设计](../architecture/tool-system.md)；推荐 OpenSpec `add-tool-approval-protocol` 及后续 sandbox change。
- 后续行动：P3 change 必须列出实际支持的平台 capability matrix，不得用一个 `sandbox=true` 空 flag 表示完成。

### [P3][2026-10-07] 大结果恢复时重新截断会改变模型所见历史

- 状态：发现（设计阶段）
- 影响版本或提交：P3 Tool 架构探索，尚未进入实现 change
- 现象：如果 Session 只保存完整 artifact descriptor，resume 时再按当前预算生成 preview，配置或算法变化会让模型看到与不中断执行不同的 tool output。
- 触发条件：工具结果超限、预算配置或截断算法升级后恢复旧会话。
- 根因：没有区分完整结果、模型预览、artifact 和 UI 摘要，也没有把“模型实际收到的字节”视为 Provider history 事实。
- 架构影响：结果归一化必须冻结模型预览字节、截断元数据、artifact descriptor 和完整性信息；Provider ResultCodec 只编码冻结预览，resume 不重新计算。
- 缓存影响：不同 preview 会直接改变下一请求 canonical bytes 和 fingerprint，因此必须与原生 output 一起持久化。
- 修复方案：每个 capability 定义确定性预算策略；完整结果可进入权限受控 artifact，模型 preview 与替换原因进入 durable fact。
- 未采用方案及原因：不使用单一全局尾部截断，也不依赖 artifact 在恢复时仍可读后重新渲染，因为两者都无法保证历史字节稳定。
- 回归测试：规划覆盖预算边界、artifact 写入失败、算法/config 变化后恢复、secret redaction 和 uninterrupted/restored request byte equivalence。
- 关联 ADR/Issue/PR：[Tool 系统架构设计](../architecture/tool-system.md)；推荐 OpenSpec `add-tool-result-budget`。
- 后续行动：首个工具先提供最小确定性 preview；统一预算 change 再扩展 capability-specific 策略，不重写既有 records。

### [P3][2026-10-10] 并行完成顺序不能成为 durable 或模型顺序

- 状态：已解决（`add-search-tools-and-ordered-parallelism`）
- 影响版本或提交：P3 Read/Glob/Grep 有序只读并行
- 现象：如果 worker 完成后直接 append result，较快的后序调用会先进入 Session 和 Provider output，破坏原始 call/output pairing；第 k 个 started 写入失败时直接返回，还会遗留已经接受但未执行的早期调用。
- 触发条件：同一 sample 包含多个只读调用、执行时长不同，或 started append 在批次中途确定失败/进入 poisoned 状态。
- 根因：把 worker completion 当成提交 owner，并在 admission 与执行之间缺少固定 call slot 和明确的失败边界。
- 架构影响：Runtime owner 先完整 durable ready batch，再按 call index 逐个 durable started；最多 8 个 worker 只写独占 slot，owner 等待全部已接受调用后按 call index durable result 和单个 native output commit。第 k 项 admission 失败时，只有更早 accepted 的调用恰好执行并被等待。
- 缓存影响：完成时序和 goroutine 调度不得改变 Provider native item 顺序、下一请求 canonical bytes、Catalog fingerprint 或冻结 preview。
- 修复方案：使用 owner 创建并关闭的 jobs channel、固定结果 slice 和有界 worker group；确定失败允许前序结果收口后写唯一 `turn_failed`，无法确认的写入使 Session poisoned 并阻止下一 sample。
- 未采用方案及原因：不让 worker 直接写 Session，不在普通 sibling error 时取消整组，也不把所有 started 合并为一个无法定位第 k 项接受状态的 batch。
- 回归测试：`internal/runtime/runtime_test.go` 用 channel gates 强制 2/0/1 完成顺序，覆盖 1/8/9 并发峰值、取消线性化点、sibling error、第 k 项确定/不确定失败及 race；`internal/app/tool_loop_e2e_test.go` 覆盖双 Provider 异构 Glob/Grep/Read 配对。
- 关联 ADR/Issue/PR：[Tool 系统架构设计](../architecture/tool-system.md)；OpenSpec `add-search-tools-and-ordered-parallelism`。
- 后续行动：写工具加入后必须在同一 owner 中实现 exclusive 屏障，不能复用只读 worker 语义推断写入安全。

重点关注：重复副作用、路径穿越、symlink、并发结果顺序、patch 增量解析和输出截断。

### [P3/P5][2026-10-11] Patch 批准必须绑定确定候选并在 Session 中先行落盘

- 状态：已解决（`add-approved-file-patch-flow`）
- 影响版本或提交：P3 单文件 Patch 与 P5 diff approval 薄切片
- 现象：若 UI 批准原始 patch 文本、批准后才读文件，或先执行再记录 allow，用户所见 diff、实际写入 bytes 与崩溃恢复事实可能分叉。
- 触发条件：同一 sample 有前序工具、批准等待期文件变化、allow/interrupt 竞态，或在 approval/started/result/output 任一 durable 边界崩溃。
- 根因：把交互提示当成执行授权，没有以 typed input、base evidence 与 final bytes 派生不可变 candidate fingerprint。
- 架构影响：Runtime 只在 ready 和前序 results durable 后准备 candidate；`allow fact -> execution_started -> executor -> result` 分批 Sync，deny fact 与 denied result 同 batch；Patch 是两个连续只读批次之间的 exclusive 屏障。
- 缓存影响：candidate/approval identity、cwd 和时间不进入 Catalog/request fingerprint；只有冻结原生 output 进入下一 Provider 请求。
- 修复方案：Unix 上用 descriptor-relative 重验、同目录 `O_EXCL` 临时文件、完整写入、文件 Sync、`renameat` 和目录 Sync；rename 后不确定结果 poison Session。
- 未采用方案及原因：不让 TUI 直接调 executor，不在 headless 隐式批准，不在 resume 重试 Patch，不以 `Lstat` 后 `Open` 的路径检查替代句柄级约束。
- 回归测试：`internal/tool/builtin/patch_*_test.go`、`internal/runtime/patch_runtime_test.go`、`internal/session/replay_test.go`、`internal/tui/model_test.go`、`internal/tui/snapshot_test.go` 和 `internal/app/tool_loop_e2e_test.go`。
- 关联 ADR/Issue/PR：[Tool 系统架构设计](../architecture/tool-system.md)；OpenSpec `add-approved-file-patch-flow`。
- 后续行动：Write、Exec 或多文件变更不得直接复用本能力的授权范围，必须各自定义 candidate、sandbox 与崩溃语义。

### [P3][2026-10-24] Write 必须区分完整读取、原子发布和不确定提交

- 状态：已解决；真实 Linux 文件系统验收仍待可用 runner，当前记录为验证限制。
- 影响范围：`add-file-write-tool` 的 Read/Write、审批、Runtime、Session 与双 Provider 续写。
- 触发条件：同 sample Read 后立即覆盖、旧 Read 被 Patch 失效、创建时目标被抢占、发布后取消/Sync 失败，或强制终止进程。
- 根因：工具已经读到内容不代表模型已经见到完整内容；目标不存在检查不能代替原子 no-replace；rename 返回后的迟到取消不能证明文件未变。
- 修复方案：Read 证据在 outputs Sync/finalize 后生效，以路径 generation 失效当前和待提交观察；冻结完整候选；创建采用平台 no-replace，缺失目录使用私有树一次发布；发布后继续 Sync，无法确认结果则 poison 并停止后续副作用，健康 journal 仍配对输出。
- 生命周期：只清理 identity 匹配的自有暂存项；SIGKILL 的残留不在 resume 扫描。恢复只补 ready/allow/started/result 尾部，清空授权和观察。
- 验收发现：原恢复计划要求全组 started 先于所有 result，不能表达 Read→Write→Patch 屏障；已改为分组检查并拒绝越过未完成独占调用。headless 曾接收 UI 专用 approval-resolved 导致投影失败，现只向交互宿主发送此事件。审批按终端显示宽度布局，避免中文路径边框错位。
- 缓存影响：Read 观察、目录 evidence、授权和临时路径不进入 catalog fingerprint；只有真实 Write schema 增加稳定目录 segment，原生 history/opaque reasoning 与恢复 request bytes 保持等价。
- 回归测试：`internal/tool/builtin/write_crash_unix_test.go` 使用管道定位发布前后并真实杀死子进程；`internal/tool/builtin/write_unix_test.go` 注入同步、清理及身份替换故障。`internal/runtime/write_test.go` 验证工具屏障。`internal/app/write_e2e_test.go`、`write_stream_test.go` 和 `write_resume_test.go` 验证双 Provider 纵向链路。
- 未采用方案：不拼接多段 Read 授权、不依赖单独 mtime、不回退直接写入、不恢复 grant、不把未知暂存目录递归删除。
- 后续行动：在真实 Linux 支持/不支持 `RENAME_NOREPLACE` 的文件系统执行现有发布用例；交叉编译不替代该运行验证。Exec 合并时另按其批准契约处理观察失效，不提前暴露占位接口。
### [P3][2026-10-24] 提前 Wait 会让后续进程组清理命中复用编号

- 状态：已解决（`add-command-execution`）
- 现象与根因：把直接子进程退出观察和最终回收合并，随后仍对旧 PGID 探测/发送信号，可能在编号复用后操作无关进程；快速退出还可能先于退出观察注册。
- 修复方案：Darwin 启动屏障先建立 kqueue 非回收退出观察，再放行子进程。保留未回收 leader 身份直到原组 TERM/KILL、探测与有界收口结束，最后唯一 Wait；回收后禁止任何旧 PID/PGID 操作。Wait 未完成时仍保留唯一 owner、done 和 writer 生命周期，不因 shutdown timeout 放弃资源。
- 未采用方案及原因：不通过定时扫描系统进程或重复启动 helper Wait 猜测存活，也不把已返回的 result 当作 cleanup 完成信号。
- 回归测试：`internal/tool/builtin/process_execution_test.go`、`exec_wait_owner_test.go`、`exec_darwin_test.go` 和 `internal/runtime/exec_shutdown_test.go`；用确定性屏障覆盖观察竞态、编号复用、最终 Wait 阻塞与下一 turn admission。
- 缓存与事实影响：PID/PGID 不离开 executor，不进入 Session、结果 metadata 或 fingerprint。
- 后续行动：新平台必须证明相同身份保持与唯一回收语义，不能仅因可交叉构建而启用执行。

### [P3][2026-10-24] 进程组清理不是任意后代进程 containment

- 状态：限制已明确并有回归（`add-command-execution` 批准范围）
- 现象与根因：后代通过 `setsid`/`setpgid` 脱离原组后，原 PGID 的 TERM/KILL 无法保证将其回收；若同时关闭 stdout/stderr，前台 owner 甚至不能根据管道检测其存在。系统 sandbox 限制文件/网络能力，但不是进程树容器。
- 当前处置：产品只承诺前台命令和原进程组清理，审批明确不支持 daemon 化。保留管道的脱离进程造成输出排空超时，结果为 `outcome_uncertain/output_cleanup_incomplete` 并 poison Runtime；关闭管道的脱离进程不妨碍前台结束，但仍继承 sandbox。
- 未采用方案及原因：不把 `kill(-pgid)` 宣称为整树终止，不遍历 PID 字符串进行不可靠补杀，不把任意脱离进程隐式登记成后台任务。
- 回归测试：`internal/tool/builtin/exec_detached_darwin_test.go` 覆盖两种真实 setsid 情况及其子进程的越界写入/网络拒绝。测试用独立控制通道回收直接拥有的 fixture 并执行唯一 Wait，不以测试清理能力冒充产品 containment。
- 后续行动：后台/PTY 或更强 containment 需要独立 OpenSpec，先定义长期身份、授权、取消传播与平台等价保证。

### [P3][2026-10-24] Sandbox 初始化 stderr 不能混入命令输出

- 状态：已解决（`add-command-execution`）
- 现象与根因：wrapper 初始化失败时的 stderr 可能包含底层路径和诊断；若直接连接用户 stderr，即使最终错误已脱敏，先前 progress 仍会泄漏内容，普通退出码也不能证明 sandbox 成功启用。
- 修复方案：wrapper stderr 与用户输出隔离；只有成功进入 sandbox 的 shell 才接入用户 stderr fd 并发送私有 ready 确认。初始化失败返回稳定 `sandbox_unavailable`，不发布原始诊断，不进行 unsandboxed retry。
- 回归测试：`internal/tool/builtin/exec_darwin_test.go` 确定注入无效 profile，断言 terminal/每条 progress 均不含诊断 marker、输出计数为零，同时验证正常用户 stderr 保留。
- 缓存与事实影响：底层 cause、绝对路径与宿主环境不进入 native output、Session 或 UI。
- 后续行动：后续平台 wrapper 必须区分隔离初始化与用户命令输出，不能仅在最终 result 上脱敏。

### [P3/P5][2026-10-24] 命令详情必须使用 durable 结果而不是重组进度

- 状态：已解决（`add-command-execution`）
- 现象与根因：容量 1 的进度通知会合并中间帧；把近期输出拼成“完整结果”既不可靠，也会使 UI 和模型看到不同字节。只有两行摘要则无法检查长命令与截断结果。
- 修复方案：Ctrl+O 详情复用批准中的完整命令，运行时显示有界近期输出，终态只接收 result 成功 Sync 后的 typed preview（UTF-8、至多 256 KiB）。完整预览禁止出现在 started/progress；外部 headless JSONL 不新增命令事件。当前无 artifact，省略部分不可恢复，必须保留截断标记。
- 回归测试：`internal/protocol/tool_activity_test.go`、`internal/tui/command_detail_test.go`、`internal/app/exec_interactive_unix_test.go`；覆盖事件 kind/预算、窄屏/滚动/resize、取消期间键盘路由和真实双 Provider 结果展示。
- 后续行动：完整输出 artifact 必须另行定义存储、权限、清理与恢复语义；不能让 UI 展开操作触发磁盘读取或重跑命令。

## 7. P4 缓存与上下文强化

暂无实际记录。

重点关注：非确定排序、动态状态污染稳定前缀、TTL 漂移、cache key 变化和 compaction rehydrate 膨胀。

## 8. P5 Claude 风格 TUI

### [P5][2026-11-05] 逐前缀验证流式边界和瞬时容量

- 空列表项的正文可能从后续缩进行开始。用首个文字节点猜块边界会切断列表，空围栏也可能没有正文节点。适配层记录块解析器实际的 Open 和闭合事件。
- 未闭合代码内的控制字符要先净化再按列换行，否则相同字节在流式与收口时的行边界不同。原逐前缀 fuzz 语料已在 2026-11-18 测试精简中移除；当前保留关键渲染与终端交互回归。
- 各块布局都在限额内时，合并仍可能需要新行数组。合并前预留输入数组与新数组同时存活的容量。窄屏原文详情仅物化可见行，使用原字节位置重新定位。
- 回归入口为 internal/tui 下的 `markdown_stream_test.go`、`markdown_test.go` 和 `transcript_viewport_test.go`。


### [P5][2026-09-19] 先交付 text-only Chat 薄切片，不提前扩张完整 TUI

- 状态：已采用
- 影响版本或提交：OpenAI Responses text chat 纵向切片
- 现象：等待完整 P5 才验证 RuntimeEvent 会延迟发现 terminal、取消、会话隔离和 UI 投影边界问题。
- 触发条件：把最基础的真实流式 Chat 与 Markdown、diff、permission、session picker 一次性实施。
- 根因：完整交互面过大，不适合作为首个 Provider 纵向验收入口。
- 架构影响：当前只增加 ChatSession facade、单行 draft、内存 transcript 和 typed text/failure projection；TUI 不依赖 Provider 或 transport。
- 缓存影响：无；TUI transcript 和 RuntimeEvent 不得反向构造 Provider 请求。
- 修复方案：以两天量级薄切片验证双轮、流式、取消和失败恢复，并把复杂 UI 能力留给 P5。
- 未采用方案及原因：未新增 textarea/Markdown/工具 cell 等依赖，避免掩盖当前协议边界问题。
- 回归测试：`internal/tui/model_test.go`、`internal/tui/snapshot_test.go`。
- 关联 ADR/Issue/PR：OpenSpec `openai-responses-text-chat-slice`。
- 后续行动：后续 P5 继续实现多行 composer、reasoning/tool/diff、permission 和 session picker；P2 负责 JSONL/resume 与 headless loop。

重点关注：高频重绘、终端恢复、按键歧义、overlay 输入泄漏和 snapshot 非确定性。

## 9. P6 扩展系统

暂无实际记录。

重点关注：插件信任、watcher 半文件、skill authority、MCP 故障隔离和 catalog 缓存失效。

## 10. P7 Subagent

前台只读委派见[子线程的终答和父回合的恢复](#子线程的终答和父回合的恢复)。单项手动交接见[转后台时按工具能力校验回执](#转后台时按工具能力校验回执)。

## 11. P8 发布强化

暂无实际记录。

重点关注：跨平台路径/PTY 差异、迁移、诊断脱敏、磁盘故障和隐式全局缓存。

### [P2][2026-10-23] 会话列表不能把全局索引协调当作当前目录的完整事实

- 状态：已解决
- 影响变更：`add-session-list-command`
- 现象：接入列表时发现现有 `ReconciliationReport` 的 busy/invalid 来自全存储枚举，忙碌的已索引会话只保留旧元数据，而未索引会话可能完全缺席。
- 根因：目录筛选发生在协调后的查询阶段；索引是最后验证的投影，不是实时 owner 状态，也不能证明当前配置可恢复。
- 架构影响：列表入口独立装配 Repository/Catalog，继续复用 lease 与安全协调，保留 `--continue` 对 busy-unindexed 的失败关闭语义。
- 缓存影响：无，未修改 Provider request/native history/tool catalog。
- 修复方案：明确标注 storage-wide 警告、完整 ID 与配置匹配恢复提示；存储 owner 关闭后才输出，不新增逐行状态猜测、弱 reader 或隐式模型调用。
- 未采用方案及原因：不将 busy 全部视作列表失败，也不静默宣称结果完整；不把 limit 用作扫描中断条件。
- 回归测试：`internal/app/session_list_titles_test.go`、`internal/session/catalog/list_integration_test.go`。
- 后续行动：worktree 聚合、标题与交互 picker 另立 change。

### [P5][2026-10-28] 多行正文必须贯穿宿主与 Provider，粘贴边界不能靠 UI 上限推断

- 状态：正文裁剪已解决；原始终端解码与缓冲限制明确保留。
- 影响变更：`add-multiline-chat-composer`。
- 根因：原双 Provider 在原生 user item 构造时 TrimSpace，即使 TUI 保留缩进，发送与持久化仍失真；Bubble Tea 在发出 paste 事件前独立累积字节并跳过 RuneError。
- 修复方案：校验与正文构造分离，所有宿主有效输入原样进入 Provider；只有 TUI 规范化 CRLF/CR。输入、布局、历史按职责组合，接收前保留快照，拒绝恢复且不产生幽灵 transcript。不要使用第二个 stdin reader 或计时猜测粘贴。
- 缓存影响：未裁剪正文将合法改变请求字节；固定多行 golden、原生顺序、恢复请求和 fingerprint 等价回归，Tool catalog 与稳定前缀不变。
- 验证：`internal/tui/completion_terminal_test.go` 用真实 Bubble Tea Program 和受控 reader 验证分块输入（2026-11-25 合并原 composer_terminal_test.go 的重复链路，保留中文、空白、CRLF/控制字符和唯一提交断言）；`internal/app/composer_e2e_test.go` 验证双 Provider、三种 headless 模式和恢复。原始终端未闭合 paste 内存上限、U+FFFD 保真和增强键盘协议须单独设计，不冒充已解决。

## 2026-10-30：追加输入必须先预检再持久化

- 影响变更：`add-same-turn-steering`。
- 问题：若先保存输入再发现上下文或请求超限，该正文会留在原生历史，用户缩短重提仍无法恢复可请求状态。UI admission 也不能等同 durable commit。
- 处理：Provider 私有候选历史暴露只读 preview；Context 与请求编译使用相同快照纯内存预检，通过后提交输入关联与原生 commit。Sync/finalize 后才投影正式正文；取消遵循 writer admission，未知结果 poison 并禁止重试。
- 复用：输入与工具输出共享私有 prepared resolution 骨架；Session 保持唯一 writer/lease/codec；TUI 仅有一个控制输出消费者和不可执行本地副本。
- 验证：`internal/runtime/input_commit_test.go`、`internal/runtime/steering_test.go`、双 Provider 的 `steering_test.go`、`internal/session/input_commit_test.go`、`internal/tui/input_test.go` 和 `internal/app/resume_e2e_test.go` 覆盖取消、FIFO、原子取回、原生恢复及 input-only/steering 固定 fixtures。
- 后续边界：队列/returned 不跨进程保存，uncertain 不能重新排队；工具预算、原生 reasoning、已发布协议兼容均不得通过同轮输入偷偷降级。


### [P4][2026-10-31] 摘要成功不等于窗口已安装

- 根因：流式文本、SDK 终态、writer admission 和 durable Sync 是不同边界，任一提前切窗都会使取消或恢复后请求分叉。
- 处理：独立摘要 consumer 拒绝 refusal/incomplete/工具调用；候选先检查缩减与预算，completed Sync 后复用 prepared finalize。summary-native 包装进入窗口，生成 reasoning/raw usage 仅留作 provenance；完整 transcript 不切除。
- 双 Provider 的 `compaction_test.go` 与 `steering_test.go` 覆盖压缩和追加输入。持久化顺序及恢复等价性见 `internal/runtime/compaction_test.go` 和 `internal/app/compaction_e2e_test.go`。
- 取消：120 秒期限使用可控注入验证；shutdown 超时仍等待唯一 cleanup owner。输出断管通过下一次写失败观测，不把 stdin EOF 当作操作取消。


### [P4][2026-11-01] 自动摘要属于采样准备，不能与输入候选争用 pending 状态

- 影响变更：`add-threshold-auto-compaction`。
- 根因：两家 Provider 都拒绝 pending 候选时进行摘要；分别在工具输出和输入预检处触发还可能对同一 sample 重复压缩。Session 旧语法也拒绝一切活动 turn 内摘要。
- 处理：由同一 turn worker 冻结 claim，丢弃候选后摘要，再重建同 InputID/正文；每目标 sample 一次额度。Replay 验证初始提交前或完整工具 outputs 后的 scope，成功 Sync 后切窗且取消不回滚。
- 失败：摘要失败与普通任务失败分别投影；确定收口后旧窗口仍可请求才继续。相同来源抑制之外，连续失败必须跨 revision 累积，否则每轮新输入会绕过熔断。任务最终失败后 queued auto 必须返还，不能被启动成下一任务。
- 缓存：checkpoint scope 决定自动接续包装，恢复校验同一包装；native 原生 item 顺序、opaque reasoning 与稳定目录不转换。
- 自动压缩回归见 `internal/runtime/pre_compact_hooks_test.go` 和 `internal/app/auto_compaction_test.go`。当前固定样本的校验和恢复见 `internal/session/current_fixture_test.go`、`internal/session/post_compact_replay_test.go`。固定 fixture 在测试外更新，不能在测试中用当前 encoder 生成事实源。


### [P2][2026-11-01] 唯一当前格式不需要版本门禁

- 用户明确要求：Session 不存在格式版本字段，未经明确指示不得自行设计多版本兼容。将版本从 8 改回 7 仍保留了错误机制。
- 处理：删除 Session 版本常量、信封/checksum 字段、构造赋值和 decoder 门禁，不以 canary 或 revision 换名保留。严格结构、checksum 与 replay 校验继续承担正确性保证。
- 回归：`internal/session/codec_test.go` 固定无版本 canonical bytes 并拒绝非法附加版本字段；`internal/architecture/current_contract_test.go` 阻止版本标记回流；全量恢复、损坏、lease 与双 Provider 请求等价测试沿用唯一当前 fixture。


## 全工程内部版本门禁清理（2026-11-01）

- 问题：移除 Session 外层版本后，native/checkpoint 仍有 payload_version=3，压缩来源有固定 prompt_revision，Catalog 仍按 user_version 判断重建；三者没有实际兼容需求。
- 处理：删除字段、常量、构造参数与相等性门禁，替换唯一 current fixture。以非法附加版本字段、原生配对、来源 digest/前驱/实际窗口计数验证拒绝路径；Catalog 按完整性、实际字段和索引重建。
- 验证：双 Provider restore/compaction 测试继续对比 canonical request、原生顺序和 fingerprint；Catalog 回归证明无关 user_version 不清空已有投影，错误表结构仍重建；架构守卫覆盖版本字段/常量和 Catalog PRAGMA 回流。
- 保留依据：headless JSONL 是已声明的外部机器协议；Anthropic header 和 sandbox profile version 属于外部语法；应用版本与 UUIDv7 有各自消费者。内容 revisions、fingerprint、估算方法和缓存来源/renderer 标识用于缓存定位与失效，不选择历史 decoder；resume 配置匹配保障 Provider/model/目录边界。
- 规约：无用户明确要求不得自行增加多版本兼容、迁移或内部格式版本门禁；跨磁盘、跨进程或发布本身均不构成需求。


### [P2/P5][2026-11-04] 预览成功不能代替恢复事实与资源接收

- 变更：`add-interactive-session-picker`。
- 原因：Session 日志层 fixture 未必满足 Provider 的完整原生契约；列表、预览、恢复也存在不同的校验和副作用边界。不能因为 JSONL 可回放就绕过 native role、InputID、工具配对或 checkpoint/provenance 校验。
- 处理：离线 reader 与正式恢复共用两家私有校验，预览在独占 lease 下读取且不 repair，结果发布前释放句柄。正式恢复重新读事实源；预览后替换、删除或损坏不能沿用旧正文。
- 所有权：Bubble Tea 返回不代表异步应用 I/O 已完成。单 worker 合并最新意图，显式 Start/Stop/Wait 与资源 Accept，迟到成功也必须关闭。取消函数由 admission 显式转移给 owner；退出完成信号在清理后关闭。
- 失败阶段：repair/补偿前的验证错误可返回列表；开始改变 journal 或清理失败时结束启动。不可从错误文本推测阶段，也不能回滚已提交事实。
- 回归：双 Provider `offline_history_test.go` 和原有 request golden；app `session_preview_test.go`、`session_picker_process_test.go`、`picker_owner_test.go`、`session_picker_test.go`；TUI `session_picker_test.go` 与固定尺寸 golden。
- 文档核对：本次修正 `sessions` 帮助和 Roadmap 的“列表 repair”误述。历史 specs 的 schema revision/显式 schema 版本措辞仍需独立文档收敛；没有据此增加版本字段、迁移器或兼容 reader。
- 真实 PTY 发现的额外边界：输出错误监测包装必须保留 `term.File`，否则 Bubble Tea 无法感知窗口尺寸；正常退出需先固定 UI 终态，避免 owner 结果通道关闭抢先把退出 0 改成 1。`scripts/session-picker-smoke.py` 验证 resize、跨目录确认、无色和 0/130 退出；Darwin 的 PENDIN 作为内核状态单独记录。

### [P2/P5][2026-11-04] 选择器接收线性化与展示预算复核

- 现象：父 context 已取消但 worker 尚未 Stop 时，Accept 原先仍可成功；安全展示刚好填满预算时，下一条正文可能被静默省略。
- 原因：仅检查 owner 标志不能观察已发生的父取消；仅从当前消息预留标记不能处理此前已经用尽的预算。原验收映射还将相关测试误当成直接覆盖。
- 处理：接收/admission 在锁内非阻塞检查 done，取消与关闭仍在锁外且由唯一 worker 收尾；安全预算溢出回收尾部空间保留标记，UTF-8 无完整 rune 时不创建空消息。正文保留换行/Tab，元数据转义行/段分隔符。
- 交互：初次加载失败不显示空列表；陈旧列表注明原范围；短屏保留错误、确认选项，目录和预览可滚动；超长搜索明确提示。
- 回归：`internal/app/picker_owner_test.go` 的已取消接收；`session_preview_test.go` 的双 Provider 校验 barrier、lease 释放与 bytes 不变；`session_picker_test.go` 的真实追加后重读和 clean/compensation/repair 失败分类；`internal/tui/session_picker_test.go` 的精确预算与窄屏状态。
- 架构与缓存：不增加 goroutine、公共协议或存储版本，不从预览反向生成 Provider 请求；完整原生校验与既有 request golden 保持。


## 本地 Skills：冻结附件与权限边界

- 显式正文必须在 admission 前准备，原文与附件分别保存；队列重试和恢复不得再次替换参数或读盘。两家原生消息的第二个文本块必须与 `input_metadata.skills` 的附件一致。
- `disable-model-invocation` 的显式例外只允许当前 turn 已 durable 的同来源、同 revision 辅助资源读取；不能凭 queued 输入、旧 turn 或模型猜名授权主文档。
- 新增 Skill 后必须一起更新八能力目录、request golden、缓存六来源快照和工具结果 strict union。metadata 的 struct canonical bytes 应走既有 `MarshalCanonical`，不能用按 map 键重新排序的 `ParseCanonical` 校验器误拒绝自身结构序列。
- 回归入口：`internal/extension/skill/local_test.go`、`secure_unix_test.go`、`internal/runtime/skills_test.go`、`internal/app/skills_test.go`、`internal/provider/{openai,anthropic}/skill_test.go`、`internal/session/skill_test.go`、`internal/tui/skills_test.go`。

### [P3/P5][2026-11-05] 提问接收不等于落盘，独占不等于批准

- 现象：把提问塞进批准工具会意外生成 grant；收到回答立即关闭问卷会在 Sync 失败或取消竞态下误报成功。
- 原因：调度 exclusive、用户决定和副作用授权具有不同语义，控制命令接收与持久化成功也有不同线性化点。
- 修复：分离 `Exclusive` 与 `RequiresApproval`；既有 turn worker 拥有等待、started/result 提交和清理。回答在锁外预检真实 Session/Provider 编码，锁内复核身份接收；accepted 只表示义务接收，result Sync 后才发布 resolved。恢复只补配对，不重弹问卷。
- 回归：`internal/runtime/user_question_test.go` 的取消、预算、Sync 失败和阻塞清理；`internal/session/question_replay_test.go` 的跨进程 lease/崩溃；`internal/app/question_workflow_darwin_test.go` 的双 Provider Read/Question/Write/Question/Patch/Exec 链。
- 终端经验：满屏视图末尾额外换行会使 Bubble Tea 裁掉首行。固定尺寸 snapshot 还须配合真实 PTY，使用独立事件/窗口握手区分文本增量和 turn terminal，不能用 sleep 或看到部分正文判断已空闲。`scripts/user-question-smoke.py` 覆盖选择、其他文字、停止、无色和 resize，并检查终端模式恢复。

- 恢复核对补充：原生题目/答案和共享 ready/result 即使分别合法，也可能互相不同。通过纯内存 `RestoreRecord.WithQuestionFacts` 绑定二者，在 Provider/offline reader 安装前核对；`internal/app/question_recovery_test.go` 与固定 `question_*_native_*_mismatch.jsonl` 覆盖拒绝及 journal bytes 不变。


## PreToolUse 的信任、计划与恢复边界

- 现象：把本地检查塞入普通工具批准或直接执行配置命令，会让 session grant 绕过检查、崩溃后重跑脚本，或把 Hook started 误认为文件已修改。
- 根因：信任、执行接收和目标工具审批是不同事实；脚本输出即使声称安全也不能成为任意模型上下文。
- 处理：user/project 均默认拒绝，授权只绑定当前实例的精确声明；在候选前冻结有序计划，每次 started 成功 Sync 后恰好交付一次 runner。最后 finished/gate/result 原子收口，取消和不确定分别表达。
- 生命周期：Exec/Hook 共享唯一进程 owner，保留各自 sandbox/输出策略；Shutdown 超时不丢失 stdin/双流/Wait/lease 所有权。Darwin 必须在 helper 注册观察后放行，没有无沙箱 fallback；原组收口不宣称任意脱离子孙容器。
- 隐私：退出码和严格 deny 只产生安全 code/统计；stdout/stderr/reason 不进模型、JSONL、日志、snapshot 或 artifact，审查完整命令仅限本地瞬态 UI。
- 恢复：先使用旧冻结计划本地补偿并关闭旧 turn，随后才 Load 当前来源。未运行或成功前缀取消；started 无 finish 为 Hook 不确定、目标工具 cancelled，不查询 PID、不重跑命令。半行不能掩盖先前完整记录的语义损坏。
- 缓存影响：配置与 trust 不进入 prompt/catalog 段；只有实际工具结果进入历史尾部。恢复保持冻结 preview、原生 item 次序、footprint 与 canonical request。
- 回归入口包括 `internal/session/hook_fixture_test.go`、`internal/runtime/hook_recovery_test.go`、`internal/runtime/hook_shutdown_test.go`、`internal/app/hook_resume_test.go`、`internal/app/hook_host_owner_test.go` 和 `internal/tui/hooks_test.go`。真实终端由 `scripts/smoke-hooks.py` 验证。
- [PreToolUse 首个切片的归档验收](../../openspec/changes/archive/2026-11-20-add-pre-tool-use-command-hooks/verification.md)记录当时的各平台结果。


## [P5][2026-11-06] 补全选择不能改写被保护的草稿或抢占控制键

- 现象：新增接受补全时附加的分隔空格会改变 `/skills`、`/hooks` 浏览返回后的原草稿；候选若在普通 Esc 分支后处理，会先取回队列或停止任务。
- 处理：候选按键在普通队列 Esc/Up 之前接收，保留审批等独占焦点；内置命令共用原提交路径，进入 Skills/Hooks 浏览后还原打开前的 composer 快照。显式 paste 统一作为文本事件处理，关闭抑制不会被流式回复或 resize 清除。
- 性能边界：用 composer revision/字节光标复用名称解析、匹配和布局，关闭身份只克隆至多 65 字节 token，避免短 substring 留住旧 4 MiB 草稿。候选最多 261 个身份、五行选择和一行提示；无可见行时不能吞键。
- 终端经验：一次写入含空格的文字可能解码为多个 KeyMsg；PTY 验收等待最终反馈视图，而不假设原始写入对应单个消息。退出要检查进程实际状态，不能把输出就绪检查超时当作进程仍未退出。
- 回归入口：`internal/tui/completion*_test.go`、`internal/app/completion_e2e_test.go`、`internal/app/completion_terminal_test.go` 和 `scripts/completion-smoke.py`。请求对照固定相同 thread，不删除 cache key 或原生字段来制造等价。
- 关联变更：`add-command-and-skill-completion`。


### 补全追加验证：组合空白、空粘贴与恢复窗口

- 组合字符可附着到普通或全角空格；按 rune 跳过分隔符会让光标落在同一个字素内部，下一次退格拆开该字素。补全改用既有字素导航跳过完整分隔字素，原文不变。
- 已解码空 paste 是无操作，不能触发候选抑制；在聊天输入路由入口直接保留当前状态。
- 提交冻结期间 resize 后，拒绝接收或取消查询不能直接恢复旧布局。各恢复路径共用 `restoreComposer`，按当前尺寸调整并失效草稿解析缓存；内容与合法光标保留。
- 1×1 不能替代 1×24 等极窄但有高度的测试。候选不能只剩省略号仍接收 Tab；不足 13 列时关闭候选按键，恢复宽度后重新显示原选择。
- 回归入口：`internal/tui/completion_revalidation_test.go`；随机编辑序列性质检查为 `completion_fuzz_test.go`。真实 PTY 加入空 bracketed paste、8×24、组合空白补全及退格；双 Provider 逐字节请求/恢复对照增加组合字符、中文和 ZWJ emoji 参数。

## PostToolUse 的真实成功、预算与详情修订

- 现象：沿用 Pre 的单一 ordinal、在结果前执行后置脚本，或复用一次 Commit 给反馈扣账，会混淆成功与检查失败、重复退休调用，恢复时也容易把尚未启动项误记成 uncertain execution。
- 处理：Pre/Post 按 invocation/event/plan/ordinal 关联；真实 result 先 Sync，后置 terminal 关闭独占屏障。ticket 分 reserve/base/feedback/close，反馈绑定 durable sequence，原 A/R 与实际内容由回放交叉验证，terminal 同时绑定规范反馈摘要。
- 发现：仅用原生 output 自身作为恢复证据会放过正文伪造；当前 Anthropic 三份手工 fixture 还显式保存了 encoder 不产生的 success is_error=false。当前 fixture 已替换成唯一 encoder 形状，不引入兼容 reader；RestoreRecord 必须携带独立 typed result/feedback 证据。
- 详情：工具 terminal 后仍可合法检查；完成或跳过要产生聚合投影。post_hook_committed 在快照安装后刷新 post_hooks source，sequence 进入页键并推进 generation，旧页不能覆盖新正文。
- 主线：仅保存瞬态 HookActivity 会使 native outputs 提交后的查询重建或 resume 丢失检查状态。list 增加与 invocation/detail_sequence 绑定的 typed PostHook 聚合摘要，不含正文与原始统计；双 Provider actual transport、恢复查询及 TUI hydration 回归覆盖该窗口。toolClosed 还必须拒绝全部迟到 Pre 活动，而非仅拒绝 checking，避免旧 deny 覆盖 Post 终态。
- 终端：answer 文本可早于最后 native commit 完成显示，PTY 验收不能假定最新列表的固定行号；应在已加载列表中识别稳定工具位置。
- 当前回归见 `internal/session/hook_fixture_test.go`、`internal/runtime/post_hooks_test.go`、两家 Provider 的 `post_output_test.go`、`internal/app/post_hook_e2e_darwin_test.go` 和 `internal/app/hook_resume_test.go`。真实终端使用 `scripts/smoke-hooks.py --event PostToolUse`。详见[归档验收](../../openspec/changes/archive/2026-11-08-add-post-tool-use-command-hooks/verification.md)和[归档核对](../../openspec/changes/archive/2026-11-08-add-post-tool-use-command-hooks/archive.md)。


## PostToolUseFailure 的准入、选择与取消

- 执行尝试 started 成功 Sync 不等于 OS 进程启动。将同调用准入作为显式值传递和缓存，原 error/conflict 才选 failure；准备错误、原 cancelled/outcome_uncertain 不借用失败事件。正常 exit=1 不解析命令语义。
- 当前取消只能阻止启动，不能把已经保存的原 error 改选 none。所选分支缺失固定 unmatched，无运行统计、反馈和伪后缀；恢复沿用同一纯选择。
- 两个备选分支的反馈提示槽不能相加，调用只预留一次 R；未选择分支需要 model 时，原 base 仍为 A−R。分支不复制 invocation/capability，terminal 保存 route，中性通知不保存固定 event。
- Sync 失败后仅阻止新 turn 不够，缓存调用也需要 poisoned 门禁。新增故障注入覆盖计划、原结果、started/finished/terminal 前后 Sync 失败及缓存重入，原工具结果与副作用保持唯一。
- 当前回归见 `internal/runtime/failure_hooks_test.go`、`internal/session/hook_fixture_test.go`、两家 Provider 的 `post_output_test.go` 和 `internal/app/failure_hook_e2e_darwin_test.go`。真实终端使用 `scripts/smoke-hooks.py --event PostToolUseFailure`。验收见[记录](../../openspec/changes/archive/2026-11-11-add-post-tool-use-failure-hooks/verification.md)。

- 全量 race 暴露了已确认停止组的多余信号：输出超限先于退出观察时，owner 即使 probe 已返回 false 仍发送 TERM，Darwin 对已退出组的 EPERM 会伪造 cleanup uncertain。现在仅在组仍活跃或探测失败时启动 TERM/KILL；信号与自然退出并发时，由最终原组探测、唯一 Wait 和流收口确认结果，仍活跃/探测失败/Wait 或排空不确定继续失败关闭。`executor/process/owner_test.go` 通过先 I/O、后退出的通道屏障证明停止组绝不接收信号；原真实 18 KiB 输出断言保持，50 轮 race 重复通过。阻塞 I/O 的假进程显式按运行/交付退出转换状态，永久信号失败的假进程保留活跃组，原清理不确定断言保持。该路径未放宽真实清理不确定的优先级。


## Hook 信任请求的原始长度与编码长度

- 2026-11-11 独立回归发现：合法命令中较多的少于号在 canonical JSON 中按六字节转义，完整审查消息超过原来的 16 KiB 假设；AgentLoop 错判控制事件，导致原回合取消，实际反馈预算检查尚未开始。
- 修复：信任请求 decoder 预算由 8 KiB 原始命令的最坏六倍转义加有界元数据导出；原始限制、未知字段拒绝、默认拒绝及精确声明身份不放宽。三事件最大命令往返和实际端到端编码预算拒绝同时回归，不用截断命令或缩小用例掩盖失败。
- 当前的信任请求编码和真实失败反馈回归见 `internal/protocol/compaction_presentation_test.go` 和 `internal/app/failure_hook_e2e_darwin_test.go`。原始场景见[本轮独立回归](../../openspec/changes/archive/2026-11-11-add-post-tool-use-failure-hooks/regression-2026-11-11.md)。


### [测试][2026-11-11] 共用测试 helper 被平台标签隐藏

- 现象：Windows 全量测试编译失败，平台无关的 session picker 用例找不到 listCatalogStub/listWriterFunc；生产代码构建正常。
- 根因：两个纯内存共用 helper 定义在带 darwin/linux 标签的 session_list_test.go 内，Windows 构建排除了定义但保留了调用方。
- 修复：将 helper 原样移到无标签的 session_list_helpers_test.go；保留平台专属列表测试的标签和业务断言，不复制实现、不跳过 picker 测试。
- 验证：核对五个目标的测试文件选择，重新执行 Darwin 全量质量门、双 Provider E2E race，以及 Linux/Windows amd64/arm64 全库生产构建和测试编译；实际结果及原生运行限制见[追加验收报告](../../openspec/changes/archive/2026-11-11-add-post-tool-use-failure-hooks/windows-helper-regression-2026-11-11.md)。

## [扩展][2026-11-12] 本地 Plugin 的来源、策略与关闭

- Claude 的实际调用名来自目录，frontmatter.name 是展示名；Codex 则采用 frontmatter 引用名。按 importer 分别决定命名和布局，不能把 Agent Plugins DirectChildren 当作单技能根；用四份固定包及命名对照测试锁定行为。
- 忽略 agents/openai.yaml 会把手动工作流暴露给模型。只导入 allow_implicit_invocation 限制，按更严格结果合并；损坏、未知依赖/产品策略拒绝。副文件 absent/present、digest 和有效策略绑定来源，新读取不能被主文档重解析重新启用。
- 限制技能候选不能限制巨量无关条目；按 root/插件/全局计原始枚举并只取上限加一，副文件计入总读取额度。先完成全部 manifest ID 冲突，再扫描；非法但无歧义 ID 也保留冲突资格。硬链接主文档不能把不同资源目录合并。
- 一致性检查失败后不能把“正文不可用”当成“没有读取”。受控读取结果单独保留实际字节消耗，错误时正文仍为空；主文档与副文件都按消耗计费。确定性在读取后修改文件或取消，证明失败读取也耗尽总额度并阻止下一次读取。
- ChatSession.Done 不覆盖发生在 admission 前的 Prepare。用同一来源 owner 跟踪全部借用；Close 超时仍持有原根和唯一 worker，等待文件关闭和读取栈真实结束。每个关闭者用状态门与固定 done 协调，不能在锁或 sync.Once 回调中执行阻塞 Close；Load 取消只同步回滚临时资源。
- Go flag.Value.Set 返回错误会自动回显原值。收集器仅保留安全分类，Parse 后拒绝；String/帮助不显示已配置路径，应用入口也复核参数。
- /plug 补全进入浏览器后取消，应恢复真实补全前草稿并沿用当前窗口尺寸；/skills 选择 plugins 等保留名必须填 $name。真实 PTY 还发现窄屏会截断返回/停止提示，现用紧凑提示并覆盖 28×10 和 8×2。
- 来源 revision 不等于请求内容 fingerprint。只改插件版本或 sidecar interface 注解可以改变私有绑定，但相同 Content/有效 metadata 应保持 wire、footprint 和历史内容指纹；请求不能注入 digest 强制失效。
- 当前回归见 `internal/extension/plugin/source_owner_test.go`、`internal/extension/skill/plugin_safety_test.go`、`internal/app/plugins_test.go`、`internal/app/picker_owner_test.go`、两家 Provider 的 `plugin_restore_test.go`、`internal/tui/hooks_test.go` 和 `scripts/plugins-smoke.py`。完整矩阵见[验收记录](../../openspec/changes/archive/2026-11-13-add-local-plugin-skills/verification.md)。

## [Hooks][2026-11-13] Stop 决定、交付和首次消费必须分开

- 问题：若先把阻断 reason 写入 native，再做覆盖整窗的自动摘要，合法摘要即使没有 reason 也能通过；checkpoint offset 会跨过未消费反馈，下一请求丢失刚接收的要求。摘要提示词不能证明不会丢失。
- 处理：sample/usage/plan 先原子保存；最后 finished/continued 冻结最终字节，形成独立交付义务。prepared 候选先 discard，摘要只看旧窗口；随后以一个 owner 原子交付一/两个 native entry。用户候选超限可返还，已接受反馈不能抛弃。交付到首个目标请求之间禁止再压缩。
- 取消与恢复：continued 接纳前取消保存真实结果和 cancelled 决定；接纳后取消仍本地交付。复合用户输入只能由带取消的 admission 接收，未接纳返还，已 Sync 不返还，不确定 poison。恢复先收口摘要，再纯编码冻结反馈并结束旧回合，重复崩溃不重跑脚本、不重新渲染或计费。
- 集成回归：Stop finished 不能写入以 invocation 为键的工具 Hook 索引；复合 finalize 后宿主必须一次发布两个 native sequence；压缩来源 digest 必须纳入已交付反馈。精确 sample 投影保留空白/空答复并排除全部 opaque，不能从最后非空 transcript 猜测。
- 当前回归见 `internal/runtime/stop_fault_test.go`、`internal/runtime/stop_hooks_test.go`、`internal/session/hook_fixture_test.go`、两家 Provider 的 `stop_hook_cache_test.go`、`internal/app/stop_hook_compaction_test.go`、`internal/app/stop_hook_resume_test.go` 和 `internal/tui/stop_hook_history_test.go`。真实终端使用 `scripts/stop-hook-smoke.py`。[验收记录](../../openspec/changes/archive/2026-11-13-add-stop-command-hooks/verification.md)保存平台与检查结果。


## PreToolUse 改写的表示、选择和准入不能混用

2026-11-14，`add-pre-tool-use-input-rewrite`：

- 原始 stdout 在 16 KiB 内不代表规范输入合格。Sonic EscapeHTML 探针的原始 Write 输出为 12,108 bytes，规范对象为 72,039 bytes。分别限制 raw、canonical、finished、stdin、模型说明和 UI 编码，不能用字符数或前一种表示的长度替代。当前编码和输出回归见 `internal/domain/hook_encoding_test.go` 和 `internal/extension/hook/output_test.go`。
- 同能力不等于同来源语义。Edit 单项子串与 apply_patch 有界 LF 行 profile 必须从 O 的真实 wire 导出，保存、恢复和反向适配共享纯规则。候选 C 不是 E；后项拒绝不能把部分 C 的目标塞入结果 metadata。固定样本损坏校验和崩溃恢复见 `internal/session/hook_fixture_test.go` 和 `internal/runtime/hook_input_rewrite_recovery_test.go`。
- 完整 E 不能无条件前缀到每个结果。准入前的低预算、Post 信任拒绝或取消只需要有界短说明；实际 started Sync 才是共享准入证据，不能从 success/code、正文标签或 Post state 猜测。`internal/runtime/hook_input_rewrite_boundaries_test.go` 覆盖取消交界、单 ticket 和安装/Sync 故障。
- 原生历史仍保存 O，结果和审批使用 E。两家 native 恢复需要同时验证完整原 ready 与输出证明，不能接受 E 冒充原 sample；用 `internal/provider/openai/hook_input_rewrite_test.go` 与 `internal/provider/anthropic/hook_input_rewrite_test.go` 固定 request/cache bytes。
- 新的计划活动会先于信任请求。测试等待 runner 时必须先响应真实 trust，不能把第一条 checking 当作已经启动脚本；完成 gate 的真实 sequence 才能覆盖中间候选。改参和审批交互回归见 `internal/app/hook_input_rewrite_e2e_darwin_test.go` 和 `scripts/input-rewrite-smoke.py`。
- 用同一 invocation ID 测试第二次会话内授权会命中合法幂等缓存。第二次业务调用必须使用新 ID 和同样候选内容，不得为了测试 grant 清空生产缓存或移除重复副作用保护。

- domain 接纳的替换必须能按同一 canonical 参数往返到 tool。Exec 的根目录是显式空串，`.` 不是合法规范路径；在 parser/profile 层拒绝，避免把脚本输入错误误归类为 runner 不确定。反向适配后重新投影比较完整输入，不允许构造器静默默认化。

## 运行中 effort：区分选择、捕获与发送

进程序号和 UI 来源只用于观测顺序，不能进入 request/profile/native 指纹。auto 是省略，不应解析为猜测的模型默认；reset 是恢复本次配置，不能把有效默认输出额度反填为显式值。Body、预检、properties 与 receipt 必须从同一个操作输入编译，工具输出 Sync、Stop continued 和摘要成功都不是应用新选择的边界。

started Sync 前只有原输入 request_id；terminal 后直到 worker/stream 清理完成仍是 finishing，不能提前清空捕获策略、释放 lease 或启动下一操作。UI 除选择序号外还需请求/草稿/操作世代：同序号的旧操作回复也可能过期。设置交换前校验结果及 snapshot，交换后 context 观测失败不能回滚设置，也不能显示旧 profile 的数值。WebSocket 未建立新 baseline 不代表旧 socket 仍有效，真实中间失败/摘要/重连后选回旧 effort 仍须遵守 reset/full。回归入口：`internal/runtime/effort*_test.go`、`internal/provider/openai/effort_websocket_test.go`、`internal/app/effort_e2e_test.go`、`scripts/effort-smoke.py`。

2026-11-14 复审补充：独立摘要在首次 started 写入前取消时不会进入 Provider，不能只依赖 Kernel 的 summary 连接清理；普通 turn 与摘要的原 worker 必须共用失败/取消收口，再发布最终完成。新增真实 AgentLoop + WebSocket 回归证明无中间操作的 high→low→high 保持增量，而已接纳但网络前取消的摘要之后必须 full，旧 response ID 不得复活。Skill 与补全各自保存保留名会漏掉新命令，改为 domain 的同一纯 switch。窄屏通知预算还要扣除状态、可见队列与 composer 的实际行数；64 条队列只裁剪展示，不删除待执行事实，保留 FIFO 头及输入区。权威选择缓存只保存选择字段，不能夹带旧活动身份和窗口数值。复审与完整验证见 `openspec/changes/archive/2026-11-15-add-runtime-effort-control/review.md`。

2026-11-15 回归计时补充：排查“测试超过十分钟”时，先区分普通 `make test` 和顺序执行普通/race 的 `make verify`，使用 `-json -count=1` 分包、分顶层/子测试记录。此次 Darwin/Go 1.24.13 普通全量约 154 秒，race 约 781 秒；主要是 app 的大规模安全/恢复矩阵及大型 fixture 的重复 JSON 校验，不是 effort idle 查询死循环。其他 worktree 同时运行 race/profile 会影响墙钟时间，不能据此宣称隔离性能。profile 的多个 goroutine 累计阻塞也不能直接当成单用例等待。保留全部安全/恢复断言和 race，不用减少矩阵、改 GORACE 或扩大 timeout 掩盖慢路径；后续优化从测得的 JSON/恢复热点及实例环境隔离着手。证据与边界见 `openspec/changes/archive/2026-11-15-add-runtime-effort-control/regression-2026-11-15.md`。

## Plan Mode 的目录、命令与摘要边界

- 只在请求里隐藏写入工具，无法约束已经解码的调用。普通 Plan 请求和流式解码共用受限目录，Runtime 在整批 sample 持久化前再次使用同一允许集合。拒绝发生在审批、Hook 与工具准备之前，已有会话授权不会改变此次准入。
- 交互模式待决与正文提交分别持有。接纳后的迟到取消仍收到权威确认，接纳前取消保留草稿。TUI 局部保留 `/plan`，避免共享 Skill 解析器吞掉 headless 的既有 `/plan` 调用。
- 普通采样策略在操作开始时冻结，摘要的实际请求仍用专用指令、完整目录和禁用工具选择。窗口估算与摘要 wire 各用对应输入。方案审阅确认后把已提交的确切原文放入本次实施输入，摘要只读取旧窗口。双 Provider 回归会让摘要故意遗漏旧方案中的内容。测试见 `internal/app/plan_mode_test.go` 和 `scripts/plan-mode-smoke.py`。
- 流结束并不证明方案可审阅。OpenAI 的进度和最终答复须按原生消息分别识别，Anthropic 的显式输出截断须排除。最终成功和受理中断可以竞态，AgentLoop 还需以 worker 的中断状态决定是否发布候选。回执与实施回合启动之间没有活动 TurnID，终端需保留启动状态以免 Ctrl+C 误退出。回归见 `internal/runtime/plan_review_test.go` 和 `internal/tui/plan_review_test.go`。

## [输入][2026-11-17] 文件候选、冻结内容与操作捕获分别持有

- 新查询发出后继续接受旧 A 行会把用户正在输入的 B 替换成错误路径；只比 query 也无法挡住 ABA。立即撤销旧行资格，核对 workspace/session/composer/目标/request/index revision；同锚点保留发现 deadline/索引，再开才重扫。`internal/tui/file_completion_test.go` 与 `internal/app/file_source_test.go` 用确定屏障验证。
- 目录恰好 4096 项时，批量读取可以返回满批而尚未返回 EOF。需要最多一项的有限 EOF 探针，探针仍受 200000 原始条目预算；溢出时省略完整目录，不发布随机文件系统前缀。`internal/tool/builtin/file_discovery_bounds_test.go` 固定 4096/4097、200000 条目、64 层、1 MiB 目录与 8 MiB 栈边界。
- 源 bytes、截取内容、JSON 包装、存储附件及 UI 摘要不是同一种额度。分别校验 16/64 MiB 实读、64/512 KiB 包装、4 MiB 输入、16/64 MiB record/batch 与整个 4 KiB 摘要；路径转义和 metadata 同样计费，摘要保留完整项前缀。摘要全省略也不能丢失详情来源。
- UserInputCommitted 若在 Sync 后才构造，确定性展示编码错误会错误污染 durability。现在 writer 接纳前构造并严格比对最终事件/摘要，Stop 交付复用同一预检；Sync 后只发布冻结事件。见 `internal/runtime/input_event_preflight_test.go`、`internal/protocol/file_input_test.go`。
- Read 可以通过 unavailable observation 降级交付正文，附件不能沿用这个结果策略。只共享 FD 打开和有限读取机制，附件的任一读前后校验失败均拒绝整条输入；同路径不同范围只读一次，失败读取量不归零，不产生 Read/Write 资格。关闭强制 FD 后仍等待读取栈真实返回，再释放根与 writer/lease。`internal/app/file_shutdown_test.go` 用真实子进程争用验证。
- 内容在准备/queued 时冻结，effort 在操作开始时捕获；两者不能共用冻结时点。取回只返回原文，再提才读取新内容；同轮工具/Stop/自动摘要保留旧策略，strict-next 用最新设置，finishing 不提前启动。`internal/app/file_effort_test.go` 与文件+effort 的 PTY 屏障验证实际请求和收据边界。
- 文件 native 元数据要与完整引用集合、原生块逐字一致，不能用正确 digest 替代语义检查；缺少必需 files 的旧开发 shape 在 repair 前拒绝，保留坏 journal bytes。固定 current bytes、input-only 真进程崩溃和二次恢复见 `internal/app/file_restore_test.go`、`file_crash_test.go`。内部没有版本 reader 或 migration，外部 headless JSONL 不扩展附件字段。

### 文件引用实现复审：取消句柄、缓存消息位置与验收回执

- `os.File.Fd()` 返回的数字不能跨越并发 Close 作为稳定对象身份使用。目录发现的取消回调会关闭目录，附件读取的取消回调会关闭文件；`openat` 与 `fstat` 均改为在 `SyscallConn.Control` 内借用描述符。关闭仍由原 owner 等待真实系统调用和读取栈退出。`TestWorkspaceOpenChildPinsDirectoryUntilOpenatReturns` 在关闭门生效的屏障后继续实际打开，证明已借用对象保持，之后的新打开被拒绝。
- 只在读后快照调用前检查 context，会把快照内发生的取消误归为属性变化，甚至在检查成功时返回正文。快照返回后先再次核对取消，仍保留真实读取计数。`TestWorkspaceFileSnapshotCancellationDuringFinalCheckRemainsCancellation` 在第二次检查中确定性取消并覆盖该检查成功/失败两路。
- Anthropic 的 Stop 反馈也是实际请求中的用户消息。缓存桥接若只累计 user_inputs/sample/tool_outputs，会把多文件长窗口的二十块桥接标记放到更早的反馈消息。`messageCachePositions` 现在计入 FeedbackInput；`file_cache_bridge_test.go` 与固定 marker golden 覆盖两次反馈、Skill+多文件、项目前缀、采样/摘要、三种 TTL 策略及恢复等价，缓存覆盖不改写 native history。
- PTY 脚本等待按键回执时，可能先收到搜索、读取或提交回执。丢掉未匹配事件会误报超时；无阶段边界地取回旧事件又会误认上次 admission。文件 smoke 增加按序保留/单次消费与动作水位，旧视图不能满足新视图等待；用分段粘贴明确抑制及 Tab 重开边界，四项纯单测和真实终端共同验证。

## 严格 JSON 重复解析与测试调度

2026-11-16 定位：UnmarshalRecord 原先重复执行基础校验和两次形状遍历，ObjectMembers 又重复扫描并调用 Sonic 物化字段。arm64 的 Sonic optdec 每次创建 parser 约分配 2 MiB 缓冲区，Go 1.24 的 race 模式会随机丢弃 sync.Pool 条目；因此小对象的重复解码也会引起大量分配与 GC。两个约 624 KB 的预览 fixture 在 race 抽样中累计分配约 1330 MB，这不是峰值 RSS。仅调整 GOMAXPROCS 从 10 到 2/4 未明显改善代表性重测试。

修复把严格校验合并为一次扫描与调用局部字段索引，保留固定 Sonic typed 解码、重复键/未知字段/Unicode/null 拒绝以及 canonical bytes。纯验证不物化数组值；公开 ObjectMembers 仍返回独立副本。测试增加独立 token 差异 fuzz、边界/所有权回归与分配 benchmark，不使用 race 专用替代 codec 或放宽解析规则。

app 的环境敏感测试不能批量加 t.Parallel；统一入口自动分片到独立进程，所有包共用有限执行槽并核对实际完成清单。worker 必须在交回执行槽前标记失败，否则调度线程尚未读取结果时可能启动排队工作。取消需要覆盖测试派生的独立进程组，并保留升级与最终等待；真实子进程和可控时钟验证此边界。实施阶段的计时、覆盖集合和平台结论见[测试执行优化验收](../../openspec/changes/archive/2026-11-20-optimize-test-execution/verification.md)。

Linux CI 回归补充：TurnStarted 只证明回合接纳，不能证明输入已经提交或 Provider Stream 已进入。关闭顺序测试必须等待 fixture 的真实 started 信号后才调用 shutdown；扩大 deadline 无法修正错误前置条件。原关闭顺序断言与操作级 deadline 保持。

2026-11-17 补充：Session 写入先整体编码 checksum envelope，又整体编码含 checksum 的 Record，重复压紧同一大 payload；Sonic 在 race 下的标准库读检查进一步放大了重复工作。编码现在保留全部输入校验，仅编码一次 envelope，散列后追加当前结构固定的末尾 checksum 字段；完整 record 大小仍在追加后校验。`internal/session/codec_equivalence_test.go` 用原 Sonic 整体编码逐字节对照，并覆盖可选字段、转义、所有权和完整大小边界。测试替身也须如实返回取消：强制关闭后返回 nil 会让结果依赖 transport 通知的调度次序，不能靠重试或放宽断言处理。

测试二进制复用补充：标准 `go test` 会把实际选中的 `GOROOT/bin` 放到测试进程 PATH 首位。直接执行二进制必须保留该语义和选中工具链的 GOROOT，否则 setup-go 先安装 go.mod 的最低版本、Go 再按 toolchain 指令切换时，测试里的离线 `go build` 会重新选择旧工具链并触发 GOSUMDB=off 错误。调度回归通过真实嵌套命令验证所选工具链，不能通过开放测试外网或关闭校验绕过。

原生 Linux profile 进一步定位到 Hook 值对象重复编码：输入重写恢复矩阵累计分配约 12.8 GB，其中 Sonic 编码栈池占 82.64%，TSAN 内存范围检查占约一半 CPU 样本。嵌套 MarshalJSON 在 Sonic race 路径额外的标准库读检查中再次执行，频繁校验又重复编码同一输入。HookToolInput 的校验、digest 与 HookInputEffect 的大小/摘要校验现在复用调用局部的编码；HookInputEffect 和 HookFinished 复用子对象字节，保持原错误分类、canonical bytes 和 digest。优化不能修改池、关闭 race 或改变固定 fixture；累计分配也不能当作峰值内存。Linux 多分片对照并未稳定提速，默认改用 4 命令 / 2 分片，最终是否达标仍以完整验收报告为准。

内存测量补充：只减少总命令数不能保证降低峰值；高 RSS 包如果在 app 分片后集中运行，6 路峰值仍可能高于 8 路。调度器为两个 Provider、Runtime、Session、Tool、TUI 设置共享重包限额并提前交错执行，避免排队的重包阻止可运行的轻包。编译/静态检查必须独立于测试的 GOMAXPROCS，否则测试降为单核会把静态检查一同拖慢。二进制优先硬链接以避免重复复制文件缓存；峰值 RSS、累计分配、系统可回收缓存必须分别解释。

2026-11-18 第一轮调整曾保留普通测试全集，并通过排除清单缩小 race；该方案已被同日用户明确要求的进一步精简取代。当前按关键业务风险删除冗余普通测试，默认 race 使用正向关键清单，不再让新增测试自动参加 race；清单重复、失效和平台空计划仍报错，手动全量入口保留。测试风格以 AGENTS.md 的“轻、准、关键、快”为准，覆盖范围缩小不宣称与旧集合等覆盖。

精简时，删除测试也会暴露仅由测试引用的生产包装函数和遗留辅助类型，应删除无消费者的代码，不能靠恢复无价值测试或抑制 Staticcheck 消警。核实引用时必须包含 build tag 对应的其它平台：`unsupportedProcessLauncher` 在 Darwin 未使用，但仍由其它平台执行器消费，保留并按实际平台约束编译。自行 `go build` 普通 CLI 的测试不会因父进程使用 race 而检测 CLI；重执行 race 测试二进制的 helper 才继承检测，不能把两者等同。原始日志、profile 与中间清单只存本地或 CI artifact，归档保留简短结论与必要元数据，清理同步维护链接。当前范围与验证见[测试维护说明](../testing.md)。

2026-11-25 验收时全仓业务/测试 Go 至少 3:2。2026-12-22 按[测试维护说明](../testing.md)调整为至少 1.2:1，测试脚本预算保持 4,933 行。本地 pre-commit 仍需在分支检查通过后执行 `make verify`，成功后再执行 `make smoke`，任一步失败阻止提交。不缓存成功、不按变更文件跳过，不恢复 pre-push。smoke 当前仅支持原生 macOS，其他本地平台明确失败。远端只保留 `branch-governance` 与 `verify`，不再运行或要求 smoke。历史本地验收不能代替新 hook 的实际成功记录。

### [P2][2026-11-19] Writer 等待超时不能作为会话已经关闭的证据

聊天内会话交接要求目标输入等到源 writer 真正结束。关闭等待的 context 可以在最终 Sync 与实际文件关闭期间到期，宿主必须保留超时结果并继续等同一个 writer 的完成信号，再释放共享根。前序 poisoned 也必须与最终 Sync 和释放错误分别判断，否则会把清理成功的候选错误归为无法回到源会话。回归覆盖阻塞的最终 Sync 和真实跨进程租约竞争，见 `internal/session/writer_test.go`、`internal/app/in_chat_recovery_test.go`。

## PreCompact 的写入确认、网络准入与终端阶段

- 检查通过决定 Sync 仅确认授权事实。网络准入前观察取消，零摘要请求。若 checkpoint 的完成 Sync 已确定成功，则必须安装窗口。`internal/runtime/pre_compact_hooks_test.go` 对两种 Sync 注入取消。
- 自动压缩的瞬态检查和信任事件只供宿主投影。只有对应终态关闭活动压缩。started 前失败可报告 `durable=false`，TUI 的信任弹窗也须在定向取消无 resolved 时随终态关闭。`scripts/pre-compact-smoke.py` 与 `internal/app/pre_compact_stream_test.go` 验证交互和 wire。
- 单记录检查事实必须在完整行解码时验证 batch 字段。生命周期回放前，伪造的多记录 batch 可能把非法完整行隐藏在可修复尾部内。`internal/session/pre_compact_replay_test.go` 验证拒绝伪造触发、退出码及超预算通过证据。

## PostCompact 关闭必须保留成功检查点

- checkpoint Sync 后可以恢复已知成功窗口，即使进程还未开始检查。Session 在成功记录中冻结后置计划，恢复沿实际 checkpoint 序号安装窗口，再按已保存前缀添加关闭事实。started 无 finished 只能记录不确定，不能补造进程结果。 [回放回归](../../internal/session/post_compact_replay_test.go)
- 公共压缩终态会释放 AgentLoop 的活动压缩身份。先发送本地已安装通知更新 Context/Cache，再保留同一取消和清理 owner 直至后置检查关闭。后置致命错误停止下一 sample，已成功摘要的计量仍保留，自动压缩失败预算也保持成功后的状态。 [运行时回归](../../internal/runtime/post_compact_hooks_test.go) · [TUI 回归](../../internal/tui/compaction_presentation_test.go)

## 交互 CLI 的进程信号所有权

`SIGTERM` 同时触发 CLI 的 context 取消和 Bubble Tea 的信号处理时，事件循环可能先退出，Bubble Tea 的信号 goroutine 随后阻塞在发送退出消息，终端也无法恢复。聊天界面沿用启动会话选择器的 `WithoutSignalHandler`，由 CLI 的 context 驱动关闭。终端内 Ctrl+C 仍由 TUI 按键处理。

### 2026-11-20：Catalog 的文件预检无法约束 SQLite 首次 I/O

- 现象：Catalog 预检并关闭描述符后，SQLite 按路径重新打开主库和 sidecar。确定性替换实验显示，打开连接或事务时 SQLite 可先读写替换对象。
- 处理：持久投影改为 `catalog.json`。在实际句柄上校验私有目录和普通文件。取得 Catalog 锁后从严格校验的 Session journal 协调元数据，快照在同目录暂存并原子发布。
- 验证：覆盖非法对象拒绝、替换身份检查、缺失或损坏快照重建、忙会话与进程竞争。CLI、TUI 继续通过 Session journal 完成正式恢复。

### 2026-11-20：Headless 末帧阻塞需要保留 transport owner

- 原流式收口先结束 transport owner，再写最终 error。继承的阻塞 stdout 被放满时，宿主取消无法解除该写入，后续清理和进程退出停滞。
- 末帧写完才退出 transport owner。CLI 在 macOS/Linux 使用可取消的描述符，退出时恢复继承的阻塞标志。输出不可用或终态已交付后保留原结果，避免因关闭失败再写一次 error。
- 独立可控管道确认最终 error 写入卡住后取消，核对单一终态边界、进程退出、journal 字节及 lease 重获。

### 2026-11-20：一次请求的窗口证据必须同源

- Context、体量、原生 revision 与摘要来源分开抓取可能出现不同窗口。每次规划从同一捕获派生视图和证据，摘要预算拒绝保持先于后续投影错误。
- HTTP 完整逻辑请求与 WebSocket 实际发送后缀来自同一冻结计划，前缀比较共用于传输选择和请求收据。编译版 CLI 验证了首帧、增量、独立摘要、重置和握手回退的字节及结果。

### 2026-11-20：工具接纳结果也要通过重开回放

- 批准后取消、只读工具接纳前超时和同组前序调用耗尽预算，均可能合法地产生未 started 的结果。回归同时检查执行次数、journal 重开和严格回放。工具组无法完整收口时保留可恢复尾部，避免越序写入 turn 终态。
- Patch 的 rename 和父目录 Sync 成功后提交已确定。后到取消不应覆盖成功或使会话停止，无法确认的同步和清理错误继续失败关闭。

### 2026-11-20 已解码命令的拒绝与流失败分开

- 附件准备拒绝沿同一命令 owner 产生关联响应。未知 Skill 不关闭已建立的 headless 流，真正坏帧和 transport 失败仍由各自 owner 收口。
- Responses 成功前校验已知输出的身份及完成状态。HTTP 和 WebSocket 统一按解码后的错误事件处理，冲突或错误不进入成功样本。活跃窗口在复制前裁去归档段，完整历史仍保留原生事实。
- Catalog 以末条 seq 找到最后事实，使用该记录的真实 UTC 时间排序。墙钟回拨后，严格可回放的 journal 仍是可查询候选。


### 2026-11-22 SessionStart 的原生物理尾项与采样身份

已保存的压缩上下文可能位于已闭合工具组或待交付 Stop 反馈之后。以物理尾项判断资格和 TurnID 会错误拒绝无 steering 的续采。两家 Provider 根据已验证逻辑前驱作出采样决定，同时把真实附加上下文保留在请求序列中。已安装 checkpoint 时收到取消，压缩历史保留成功，操作 owner 仍按取消结束并返还 auto 队列。

合法激活交付是三记录批次，压缩上下文是独立单记录。加载时先验证完整行的批次形状，避免把伪造的 singleton 当成可修复尾部。尺寸预检使用实际批次位置和 arity，使用相同 writer 编码规则。 [恢复与取消边界](../../openspec/changes/archive/2026-11-24-add-session-start-context/design.md)

### 2026-11-24 历史分支的回合切点与延迟按键

- 首条用户输入的 native commit 之前可能已有该轮触发的自动压缩和 SessionStart。历史/工具状态只能从 `turn_started` 之前的完整批次继承。确认比对源已同步范围的全量见证，证实损坏的后缀也会停止源写入，已推进的合法提交则要求重新选择。 [切点回归](../../internal/session/historical_cut_test.go) · [双 Provider 续写回归](../../internal/app/session_branch_e2e_test.go)
- 聊天控制消息带激活代次，终端按键本身没有。创建确认时连续按 Enter，其中一个按键可能在新分支激活后才交付。回填草稿需实际编辑或主动选择原样发送才提交。历史正文碰到当前同名命令或 Skill 时，按保留的首词意图进入准备。 [终端回归](../../internal/tui/rewind_test.go)

### SSE 解压和 HTTP 请求取消的顺序

Resty 在关闭自动解析时仍装配内容解码器。读取其底层响应体可能只看到压缩数据或 EOF，导致两种 Provider 都报告终态缺失。SSE owner 使用经过包装的响应体。空闲超时时先取消实际 HTTP 请求，使持锁的解压读取解除，再关闭响应体并等待退出。终态通过独立的流 context 交付，保留原空闲错误。 [传输规格](../../openspec/specs/provider/http-stream-transport/spec.md) · [gzip 回归](../../internal/provider/transport/client_test.go)

### 2026-11-24 提交检查和原生输入各自确认结果

检查进程或检查写入结果未知时，当前输入可能仍明确未提交，可交还本地草稿。只有原生输入批次已获接纳且提交无法确认时才标记输入未知，禁止重提。先结算已明确拒绝的输入，再由原 claim owner 交付通过项。Stop 的冻结反馈在检查收口后仍须本地交付。

Session 修复前要验证末尾完整行仍满足检查授权，包括伪造批次形状及对已拦截 InputID 的复用。验证通过的撕裂尾部可以修复，修复不会将其不完整原生交付计作已保存。 [Runtime 回归](../../internal/runtime/prompt_submit_hooks_test.go) · [Session 回归](../../internal/session/prompt_submit_replay_test.go)
