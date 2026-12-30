# F13 前台只读子代理验收

分支 `feat/foreground-subagent`，macOS arm64。48 项任务全部完成，20 份增量规格已同步到主规格。9.2 已通过 Ghostty 人工验收和 IntelliJ IDEA 集成终端实测。

## 契约与功能

- `openspec validate add-foreground-subagent --strict` 通过。20 份增量规格、58 条变更，`openspec validate --all --strict` 通过 104/104。`make branch-check`、`make verify`、`make smoke` 依次通过。本轮完整验证 86.27 秒，macOS 原生冒烟 61/61，38.21 秒。
- [双协议与恢复](../../../../internal/app/agent_test.go)覆盖独立任务、真实文件读取、父子上下文、原序回执、四个崩溃位置、子占用或空文件叠加父半行、缺失凭据、重复恢复、取消和第五次拒绝。[WebSocket](../../../../internal/app/session_branch_e2e_test.go)核对两条实际连接、缓存键和各自的增量游标。额外用临时 Go overlay 对两家已配对的父子前缀分别重编译，四组请求的原始字节、原生项顺序、规范字节和 SHA256 均一致。
- 额外在仓库外注入子完成与父结果的 Sync 故障。两次都在父续轮前失败关闭。原程序重开后各保留一份凭据、一个父结果，没有重跑子任务。缩短独立期限后验证超时允许父续轮。实际 CLI 另测推理额度冲突、第八次终答、末轮仍有调用、33 项整批拒绝、混合越权、断流和 32768 字节 UTF-8 截断含标记。外层 Provider JSON 不计入正文预算。
- 两家本地流式替身下 `--print`、`--json`、`--json --input-format stream-json` 均只对外输出父内容及原有协议事件。SIGINT 中断阻塞子流时，单次文本模式退出码 1、stdout 为空、stderr 为安全的 `user_cancelled`。以上本地替身用例没有外网请求。

## 实施复核

- 复查 Claude Code 的 `runAgent.ts`、`agentToolUtils.ts` 及 Codex 的 `codex_delegate.rs`、`spawn_guard.rs`。子运行时只保留受限的 Provider 操作、读取执行器和进度、观察出口。两家共用[原生回放和终答引用核对](../../../../internal/provider/agent.go)，保留各自的正文选择。实测父装配后改写项目指令，父子请求仍使用冻结值。
- 修复[子工具候选在接收前忽略取消](../../../../internal/runtime/sample_commit.go)、[跨回合子 ID 重用](../../../../internal/session/replay_tool.go)、[完成记录校验和私有采样上限](../../../../internal/session/agent_completion.go)。中断混合组时首项 Read 保留，Agent 只交付一次取消凭据，末项 Read 未获准入。重开后不额外请求模型。
- 真实 CLI 另验私有日志仅有起点、仅至回合启动、首输入批次中断、首输入已提交、正在等待读取结果和完成凭据后有半行六个位置。前五种只补不确定，最后一种交付原预览，子文件字节均不变。显式恢复子 ID 被拒绝。双协议下子 Grep 保存的大结果可在原线程按范围读取，父及兄弟线程使用同一 ID 均返回 `unauthorized`。
- 复现并修复控制循环积压进度和窄屏详情统计丢失。工作协程、控制循环、会话分发的进度均可丢弃。Ctrl+O 的分类计数、耗时与用量独立换行。[窄屏回归](../../../../internal/tui/agent_view_test.go)验证详情保留冻结预览。

## 真实服务复验

在隔离 HOME 和合成项目中手动调用 DeepSeek 的 `deepseek-flash`，分别使用 OpenAI Responses HTTP/SSE 和 Anthropic Messages，未连接两家官方托管模型。常规 CLI 验证运行中查看详情和成功交付。另用临时构建在 HTTP 请求写出时核对固定标记、工具目录、缓存键摘要与计数。默认测试与仓库依赖不变。

| 协议 | 成功委派 | Esc / SIGINT 取消 | 进程强制退出 | 修复后 Review 的折叠行 |
| --- | ---: | ---: | ---: | --- |
| Responses | 6 | 2 / 1 | 1 | 2 Read、1 Glob，缓存写入量未知，保持 `tokens unknown` |
| Messages | 5 | 2 / 1 | 1 | 2 Read、2 Glob，合计 4025 tokens |

- 统计包括修复前后，恢复副本不重复计数。两家 Explore 均读出指定值，Review 均识别跨文件零值判断错误。子请求只开放四个只读工具，未见父对话、兄弟任务或排队标记。样例私有文件标记仅在子侧出现。父装配后修改项目指令，同一会话仍用冻结值，重开后采用新值。显式开启 Responses 线程缓存键时各自稳定、父子与兄弟相异。
- 分别在子首请求、读取后续轮按 Esc，父子各一次失败终态、一份子凭据、一个父级取消结果，没有额外父续轮。修复后从按键到观察到取消行及父失败记录，Responses 单次约 83 ms，Messages 单次约 67 ms。子线程 ID 恢复被拒绝，`--continue` 重开无网络，显式续问只新增一次父请求。SIGINT 退出码 1，stdout 为空。
- 两家均在子读取后请求期间强制结束测试进程，重开只补 `outcome_uncertain`。另在真实成功日志副本保留完整凭据，模拟父准入后缺结果和父子半行。补交结果与原执行逐字段相同。两类前缀均未重跑模型，子日志字节不变，第二次恢复不再追加。

## 9.2 交互与平台

- 在 macOS 的 IntelliJ IDEA 集成终端运行本地安装版，模型使用本机 Responses 流式替身。Review 折叠行从 1 Read 更新到 2 Read，Ctrl+Y 展开和收起。Ctrl+O 内左右切换任务和结果，等待页从 `Result not confirmed` 原位更新为 `REVIEW_OK`。Esc 逐层返回，Ctrl+O 可直接关闭。滚轮、翻页和 Ctrl+L 能定位到中文长答首尾。前台委派期间空输入 Ctrl+B 不交接，有草稿时左移。Enter 排队后用 ↑ 取回，打开详情直至完成再返回，草稿仍在且未提交。
- Explore 读取一次后在主界面按 Esc，显示 `subagent_cancelled`，没有额外父回答。`--continue` 回到同一父线程，成功与取消的原任务、耗时及结果均保持，续问仅收到一次 `PONG`。恢复前的父记录前缀与两份子日志字节不变。再主动发起一次同名 Review 后，三次委派各有唯一匹配凭据，父记录未出现文件私有标记。
- 对照两次由用户单次批准的普通命令。首次在前台退出，复验在 `Ctrl+B to run in background` 提示出现后按 Ctrl+B，实窗显示 `Backgrounded · /ps`，随后显示本地退出状态。会话仅有一次 `user_backgrounded` 回执和一条 `background_exec_finished` 成功记录。两次退出 EasyCode 后均回到 Shell，启动器比对终端属性均为 `TTY restored`。
- macOS PTY 驱动真实 CLI，使用 Ghostty VT 解析文本帧。在 88×24、67×21、55×16、92×25 下核对折叠更新、Ctrl+O 列表、左右切换、运行中等待确认到结论、返回和翻页。Ctrl+B 不接管前台子代理，有草稿时左移。排队可取回，保留的输入在整组配对后进入父请求。另用本地受控命令核对原有 Ctrl+B 后台交接。正常退出验证 termios、备用屏和括号粘贴模式复原。
- 首轮复现快速读取计数滞后及窄屏拆开快捷键。改为[控制循环合并最新统计](../../../../internal/runtime/agent_loop_worker.go)和[按项换行](../../../../internal/tui/agent_view.go)。双协议复验均在 Review 结束前显示 2 Read，55 列下 Ctrl+O 完整。取消、终态与恢复未见旧进度覆盖结果。
- 2026-12-30，用户确认 Ghostty 独立窗口人工实测通过。上述逐项操作和会话核对来自 IDEA 集成终端，窄屏尺寸数据来自 PTY、VT 文本和固定尺寸快照。未单独验证系统 Terminal，Linux 与 Windows amd64 此前仅交叉编译。

## 质量门成本

`make test-ratio` 统计业务 Go 132908 行，测试 Go 81970 行，比例 1.6214:1。测试脚本 4930/4933 行，冒烟目录断言等行替换。fixture 共 327 份、5434048 字节。没有修改比例或预算。

同一次完整检查中，双协议与中断前缀 2.03 秒，重复委派及限额 0.67 秒，独立连接 0.45 秒，混合组中断 0.56 秒，私有发布与进程崩溃释放 0.14 秒。新增跨回合身份冲突回归 0.01 秒，矛盾完成凭据回归低于报告精度。默认 race 的子连接中断与恢复 0.42 秒，清理所有权、进度合并与取消 0.02 秒。窄屏换行回归低于普通测试计时精度。另对根名额竞争、采样提交、私有发布、双协议恢复、独立 WebSocket、窄屏投影、命令快捷键及后台交接执行定向 race。耗时来自并行测试中的单项记录，不代表串行总开销。
