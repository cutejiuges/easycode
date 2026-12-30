# 当前能力与实现边界

> 交互命令逐次确认，保留同轮上次决定和已知结果。聊天正文按显式阶段分层，推理和工具结果独立显示，支持 C/C++ 围栏着色与无色降级。见[操作说明](../usage.md#确认一条命令)。原生 Ghostty 窗口的人工观感仍待核验。

> 2026-12-26 已验收 [F07 修改草稿](../../openspec/changes/archive/2026-12-26-add-progressive-patch-preview/verification.md)和 [Responses 完成帧校验](../../openspec/changes/archive/2026-12-26-fix-openai-completion-metadata/verification.md)。
> F08 已接入命名模型配置。恢复会核对每条线程的有效服务，跨服务携带历史须在当前会话中单独授权。见[配置与存储](#配置存储与平台)和[使用指南](../usage.md#在聊天中选择模型)。
> 2026-12-26 复核[输入区常驻状态、上下文压力与面板隔离](../../openspec/changes/archive/2026-12-26-add-context-status-line/verification.md)。
> 2026-12-18 复核第二阶段会话装配和回合控制。2026-12-16 核对的能力包括交互式 Plan Mode 与方案审阅、本地 Plugin 技能包、启动推理控制、会话内 effort 选择及本轮回归修复、结构化用户提问、PreToolUse 参数改写、15 种本地命令 Hook、命令/Skill 首词补全、交互帮助与快捷键速查、工作区文件引用、任务清单、会话命名、聊天内会话恢复、同 Provider 最新及历史回合分支、双 Provider 被动推理阅读与当前线程状态和用量。
> 本文记录当前代码可执行的能力；[产品 Roadmap](product-roadmap.md)保留阶段目标与剩余工作。已接受的 ADR 和归档 change 记录各自当时的决策，不能单独作为现有功能清单。

## 用户入口

| 能力 | 当前实现 | 边界与证据 |
| --- | --- | --- |
| 双 Provider | Anthropic Messages、OpenAI Responses；HTTP/SSE，OpenAI 可显式启用 WebSocket。Responses [完成元数据](../../openspec/specs/provider/openai-responses-text/spec.md)与成功事件矛盾时，拒绝提交该样本，也不触发其工具审批 | 不隐式支持 Chat Completions，不实现登录/OAuth/订阅鉴权；`cmd/easycode/main.go`、`internal/provider/{anthropic,openai,transport}` |
| [普通模式编程指令](../usage.md#普通模式的编程指令) | 交互与无头入口共用固定正文。Messages 发送 `system`，Responses 完整和增量请求都发送 `instructions`。本地估算 256 token | 指令不授予权限。Plan 和子代理独立，摘要与探测省略。`--print` 聚合整轮文本，严格格式依赖模型。可用 WebSocket 时预检完整帧。见[请求与预算](../architecture/overall-architecture.md#63-稳定序列化) |
| CLI | `--help` 列出公开入口，默认 TUI 拒绝多余参数，显式空配置路径或空恢复目标报用法错误。支持 `--version`、`--config PATH`、`--profile NAME`、`--plugin-dir PATH`、`--resume ID`、`--continue`、`--print`、`--json`、`--json --input-format stream-json` | `--resume` 与 `--continue` 互斥；非交互模式只在启动时选定目标，不能创建分支；`cmd/easycode/*_test.go` |
| 模型选择 | `/model current` 和 `/status` 显示当前配置和来源。空闲时用 `/model` 浏览，或用 `/model 名称` 直达目标页，确认后新建独立根会话 | 只查看不结算后台工作。选择新建或进入携史审阅可能取消后台工作并保存结果。未接管前仍使用原配置，不写回文件。见 `internal/app/picker_models.go` 与 `internal/app/fresh_session_test.go` |
| 离线诊断 | `doctor [--config PATH] [--profile NAME]` 检查配置来源、首个失败、推理及窗口预算、编译支持 | 不联网、不试运行工具、不写入会话。只展示安全字段，分开提示字段结构错误和预算约束，未完成检查单独标记。本地管道可取消。见 `cmd/easycode/doctor.go` 与 `internal/config/inspection.go` |
| 主动探测 | [`provider probe [--config PATH] [--profile NAME]`](../usage.md#在线验证基础文本生成) 显式联网，提示来源、有效输出限额和可能计费，报告实际传输、回退、生成与清理结果 | Responses 和 Messages 的上限均为 64 个输出 token，较低显式限额优先。至多尝试一次生成，不创建会话，不推断工具、推理或缓存兼容性。见 `cmd/easycode/provider_probe.go` 和 `internal/provider/probe.go` |
| 会话发现与切换 | `sessions list [--all] [--search TEXT] [--limit N] [--cursor TOKEN]`、`resume [--all] [--config PATH] [--profile NAME]`、聊天内 `/resume [thread-id]` | 全范围先检索元数据再分页。离线列表无需模型配置，拒绝 `--profile`，续页复核匹配结果。选择器需要配置和终端，允许只读预览其他服务的会话，按线程 ID 保持位置，预览独立读日志。聊天内要求空闲且目录与配置兼容。见[用法](../usage.md#查找更早的会话)、[双协议验收](../../openspec/changes/archive/2026-12-26-search-and-page-session-metadata/verification.md#真实服务端到端验证)、`internal/app/chat_resume_e2e_test.go` 与 `scripts/session-picker-smoke.py` |
| 新建会话 | 空闲时用 `/clear [标题]` 或 `/new [标题]` 新建独立根会话，Ctrl+G 查看返回命令。同名技能用 `$clear` 或 `$new` | 复用当前已激活配置和工作区，重新建立历史、用量和权限。保存后取消切换仍可恢复，空会话参与 `--continue` 排序。源实例的 `SessionEnd` 匹配 `clear`。 [新会话规格](../../openspec/specs/session/fresh-session/spec.md) |
| 会话分支 | 空闲时用 `/branch [标题]` 或 `/fork [标题]` 从最新已提交历史创建并进入分支，在 `/resume`、会话列表和 `--continue` 使用独立 ThreadID | 同一工作区、Provider、wire、模型和服务。保留有效原生窗口、任务清单与历史工具预览。原文访问、写入证据和临时批准按当前线程重新建立。 [分支规格](../../openspec/specs/session/branch/spec.md) |
| 跨协议摘要分支 | `/model` 复用最近且覆盖当前对话的压缩终答，或经独立计费确认后向源服务生成。授权前按目标配置预检最短输入，展示完整原文。目标只以独立摘要起点恢复，Ctrl+O 可查看 | 两种方向均支持。生成计入源线程的 `/usage`。不迁移原生历史、权限、文件、任务或缓存，不在 headless 中授权。见 [F09 验收](../../openspec/changes/archive/2026-12-26-add-cross-provider-summary-fork/verification.md) |
| 跨服务历史授权 | 当前目录、协议和模型相同且服务不同时，可从 `/model` 进入独立审阅。核对来源、目标与提交范围后单独授权一次创建，分支绑定目标服务 | 只复制当前线程最新已提交前缀。发布后即使取消进入也保留。创建不发请求，后续对话或压缩可能向目标发送有效原生窗口，包括文件、工具结果和不透明推理数据。见 `internal/app/session_branch_e2e_test.go` |
| 历史回合分支 | 空闲时用 `/rewind` 浏览最近最多 200 个合格回合，确认后从该轮开始前创建并进入分支，首条初始输入回填为临时草稿。原样发送需单独确认 | 只选当前线程段已收口且有初始输入的回合，切点前须有已提交输入。分支使用当前文件。首词未改时保留正文或显式 Skill 意图，提交时按当前来源准备。 [分支规格](../../openspec/specs/session/branch/spec.md) · [终端回归](../../internal/tui/rewind_test.go) |
| 会话命名 | 空闲时用 `/rename <名称>` 保存或用裸命令打开预填编辑框。标题 Sync 后确认，按最新有效事实恢复 | 单行 256 UTF-8 bytes，允许重名。改名计入最近活动，可影响 `--continue`。标题仅供宿主展示和发现，测试见 `internal/app/session_title_test.go` 与 `scripts/session-titles-smoke.py` |
| 会话状态与用量 | [常驻行](../usage.md#查看会话状态和用量)显示模式、Provider、模型、当前与下次 effort，以及已提交估算占有效输入上限的比例。`/status` 查看线程身份和完整设置，`/usage` 查看本线程已保存用量 | 仅交互聊天，两个命令均无参数。同名 Skill 用 `$status` 或 `$usage`。[常驻行](../../openspec/specs/tui/session-status/spec.md)随已发布状态更新，任务区因高度不足隐藏时可补位显示进度，面板共用打开时的快照，关闭后重开刷新。见[面板](../../internal/tui/session_status.go)与[查询和观察回归](../../internal/runtime/status_test.go) |
| 回合审阅 | `/changes` 持续展示本轮 Patch、Write 与 Shell，空闲时定位最近本地回合。可翻页及查看原调用详情。按来源刷新检查，区分改写、执行结果和后置检查失败，退出后恢复可见正文补读 | 仅统计确认成功的文件操作，审批独占输入，恢复不重放工具。无 Git 差异、历史 diff 或回滚。见[使用指南](../usage.md#审阅本轮修改和命令)、[单轮查询](../../internal/app/turn_changes.go)与[刷新回归](../../internal/tui/turn_review_test.go) |
| 工作区 Git 审阅 | `/diff` 区分未暂存、已暂存、未跟踪与冲突。运行中可浏览，按 `r` 手动刷新，支持子目录与可验证的关联工作树 | 限 macOS 交互聊天与受限的本机 Git。范围以启动工作区为准，超限或受限内容显式标注。只读，不上传差异。见[使用指南](../usage.md#查看工作区-git-差异)、[状态与详情](../../internal/tool/builtin/git_review.go)和[交互回归](../../internal/tui/workspace_diff_test.go) |
| 本地 slash commands | `/help`、`/changes`、`/diff`、`/model [current\|名称]`、`/status`、`/usage`、`/cache`、`/context`、`/compact [instructions]`、`/effort [level\|auto\|reset]`、`/skills`、`/hooks`、`/plugins`、`/mcp`、`/tasks`、`/rename [标题]`、`/resume [thread-id]`、`/clear [标题]`、`/new [标题]`、`/branch [标题]`、`/fork [标题]`、`/rewind`、`/plan`、`/plan off`、`/plan review`，以及可调用 Skill 的 `/<name>` / `$name` | 支持 `/` / `$` 首词补全及冻结来源筛选。非交互输入不执行 TUI 命令，stream-json 使用独立 typed 控制消息。`$model`、`$mcp` 可调用同名技能。支持命令控制的交互宿主另提供 `/ps`。`/cost` 尚未实现 |
| [当前会话输入搜索](../usage.md#搜索当前会话的输入) | Ctrl+R 有返还项时只取回一条，否则搜索打开时的召回窗口。Ctrl+R 或 ↑ 找更早项，↓ 找较新项，Enter 或 Tab 只回填，Esc 保留原稿 | 上限 100 条、合计 8 MiB、单条 4 MiB。包括已接纳但可能尚未提交的输入，不读其他线程或完整日志。[聊天规格](../../openspec/specs/tui/basic-chat/spec.md) · [帮助规格](../../openspec/specs/tui/interactive-help/spec.md) · [草稿与意图](../../internal/tui/composer_history_test.go) · [终端确认](../../internal/tui/snapshot_test.go) · [双协议对照](../../internal/app/completion_e2e_test.go) |
| 交互帮助与快捷键速查 | 无参 `/help` 只读查看快捷键、当前命令与可手动调用的技能。可编辑空稿且空间足够时单按 `?` 打开速查，继续输入即收起。Esc 只关闭帮助或速查 | 交互模式下用 `$help` 调用同名技能。浏览不发起请求、不写输入历史或 Session。 [目录与导航回归](../../internal/tui/help_view_test.go) · [双 Provider 对照](../../internal/app/completion_e2e_test.go) |
| 交互式 Plan Mode | 空闲时用 `/plan`、`/plan off` 或 `Shift+Tab` 切换。双 Provider 冻结七项只读规划工具，完整终结方案可用 `/plan review` 审阅并携原文进入同一会话的 Default 实施回合 | 方案确认与工具审批独立，恢复从 `Default` 开始，历史方案可读。见 [运行时规格](../../openspec/specs/runtime/plan-mode/spec.md) 与 `scripts/plan-mode-smoke.py` |
| 命令/Skill 补全 | 确定性筛选、上下键选择、Tab 填入、内置 Enter 执行及 Skill Enter 只填入；Esc 关闭、paste 抑制、窄屏停用 | 命令/Skill 仅首词名称；正文文件引用使用独立来源，不含普通参数值补全；`internal/tui/completion*_test.go`、`internal/app/completion_e2e_test.go`；候选不进入 Session 或缓存前缀 |
| 工作区文件引用 | 正文光标处 @ 路径补全、引号及行范围、提交时冻结、独立摘要/分页详情、双 Provider 原生恢复 | 8 引用、16/64 MiB 源读取、64/512 KiB 包装；候选会话索引 50000 项/16 MiB、渐进代次与分层 ignore、单 worker/准备 gate；不授予工具权限；`internal/app/file*_test.go`、`internal/tui/file*_test.go`、`scripts/file-mentions-smoke.py` |
| 本地 MCP | [`/mcp`](../usage.md#连接本地-mcp-服务) 受信程序、家目录脚本、受限 npx 和 uvx 声明。可手选工具、逐次审批并分页查看结果 | macOS 交互，MCP 2025-11-25，同步工具。其他平台仅历史阅读。见[所有权](../../internal/extension/mcp/owner_darwin_test.go)、[离线恢复](../../internal/runtime/mcp_call_test.go)和[共享选择](../../internal/tui/mcp_test.go) |
| 本地插件 | `--plugin-dir`、`/plugins`、限定 Skill 和原生 Hook 声明。外部导入仅技能，保留 Codex 副文件调用限制 | 复用既有工具、命令信任、权限和原生恢复。未开放 marketplace、插件脚本、插件贡献 MCP、Agent 或自动重载。`internal/app/plugins_test.go`、`cmd/easycode/plugin_integration_test.go`、`scripts/plugins-smoke.py` |
| 启动推理控制 | 五个严格 JSON 字段；Anthropic thinking/display/独立 effort、OpenAI effort/summary、普通输出上限；/context 只读来源 | thinking/display/summary/输出额度启动冻结，effort 按完整操作捕获；窗口预留和摘要 manual budget 预检；不探测模型、不降级或重试；两家 `reasoning_request_test.go`、`internal/app/effort_e2e_test.go`、`scripts/reasoning-controls-smoke.py` |
| 会话内 effort | `/effort` 短通知、auto/unset/reset、内置补全；stream-json effort.query/set/snapshot | 下一操作生效，工具/Question/审批/Stop/自动摘要冻结，独立摘要接纳时捕获；纯进程选择和序号不写 Session/配置，活动 starting/finishing 可查；`internal/headless/effort_test.go`、`internal/app/effort_e2e_test.go`、`scripts/effort-smoke.py` |
| 输入控制 | 多行、字素编辑、decoded paste、有界历史、同轮追加、FIFO strict-next、原子取回、停止返还 | 未提交队列/草稿只在内存；同轮追加在完整工具 outputs 后，或 Stop continued 决定闭合后的交付安全点提交；`internal/runtime/agent_loop_test.go`、`internal/tui/composer*_test.go` |

## 十一项模型工具与执行前检查

| 能力 | Anthropic / OpenAI facade | 当前限制 |
| --- | --- | --- |
| 读取 | `Read` / `Read` | 只读，UTF-8、路径/文件大小/行与预览限制；大文件不保证形成可覆盖 Write 的完整 Read 证据 |
| 文件查找 | `Glob` / `Glob` | Glob 和 Grep 可用 `path="."` 表示工作区根。工作区内有界确定性 walker；不是无限递归扫描 |
| 文本搜索 | `Grep` / `Grep` | 有界逐行 RE2、上下文和输出模式，搜索原文可按策略保存 |
| 局部修改 | `Edit` / custom `apply_patch` | 更新一个已有 UTF-8 文件，或[经单次审批排他创建](../usage.md#用编辑工具新建文件)。可纠正输入整批不执行，每轮至多纠正一次。交互聊天可看[生成进度与片段](../usage.md#查看生成中的修改草稿)，服务缓冲时可能直接交接。完整候选、批准和原子替换独立于草稿。无任意多文件 patch |
| 整文件写入 | `Write` / `Write` | 新建或整文件覆盖，输入最多 1 MiB；覆盖需先前已交付完整 Read；同 sample 读取不能预授权覆盖 |
| 受限命令 | `Bash` / `exec_command` | Darwin、Linux amd64/arm64，非登录 `/bin/sh`、最小环境、工作区写入、禁网、单次批准、取消、超时和有界输出。交互聊天可用 [Ctrl+B 和 `/ps`](../usage.md#把已批准的命令转入后台)，不提供子进程 PTY 或 `write_stdin` |
| 保存输出读取 | `ReadArtifact` / `ReadArtifact` | 当前线程已授权 artifact 的有界 raw 范围；不产生 Write 的读取资格 |
| 本地技能正文 | `Skill` / `Skill` | 只读加载主文档/同来源资源；主文档/资源各 64 KiB，最终包装正文 128 KiB，受共享 sample/turn 预算约束；不执行脚本或提升权限 |
| 结构化提问 | `AskUserQuestion` / `request_user_input` | 1–4 题，单选/多选/其他文字/说明/明确跳过及复核；exclusive 但不需权限批准；headless 返回 `user_input_unavailable`，恢复不重问 |
| [只读委派](../usage.md#委派只读调查和审阅) | `Agent` / `run_agent` | 同服务单层 Explore、Review，同批相邻两项只读并行，逐项进度、双层预算、原序交付及本地恢复。交互聊天可将独立单项用 Ctrl+B 转后台。Ctrl+O 跨回合查看并按 `x` 确认停止。结算提示一次，原线程下一次可容纳结论的普通采样交付，空闲不唤醒。无头模式可发起前台委派，恢复原线程也可交付已有报告。见[终端确认](../../internal/tui/agent_view_test.go)、[双协议验证](../../internal/app/agent_test.go)、[预算验证](../../internal/subagent/control_test.go)与[双端验收](../../openspec/changes/archive/2026-12-30-background-subagent-handoff/verification.md#归档前真实端到端复验) |
| 任务进度 | `TodoWrite` / `update_plan` | 完整替换、空数组清除、最多 20 项，成功 result Sync 后应用；无普通批准/Tool Hook，`completed` 仅模型报告 |

十一项工具共享原生 call/output 配对、结果预算和恢复。同一回合内重复的 Provider 调用 ID 会使整次采样在提交前被拒绝，新回合可复用。连续只读批次最多 8 路；Patch/Write/Exec/Question/Task/Agent 为独占屏障，只有前三项需要普通副作用批准。验证入口包括 `internal/app/tool_loop_e2e_test.go`、`internal/app/questions_e2e_test.go` 与 `internal/app/hook_e2e_darwin_test.go`。

PreToolUse Hook 是三项 mutation 的前置门禁，**不占用模型工具项**。它读取用户、项目和显式插件的冻结声明、逐项默认拒绝的内存信任，并在候选和普通批准前执行；Darwin 只读工作区、禁网，每项默认 5 秒/最大 30 秒，同步前置每调用总执行预算 30 秒，stdin 最大 512 KiB、双输出各 16 KiB。headless 同步匹配项返回 `hook_trust_required`，无匹配沿用普通 `approval_required`。四类 durable facts 保证恢复只补偿、不重跑；不保存原始 stdout/stderr 或自由文本 reason。PostToolUse 已支持成功 Patch/Write/Exec 的同步只读检查：执行前独立信任，真实结果先 Sync，默认 none、显式 model 结构化反馈，4 KiB/项与 16 KiB/调用、分段预算及零重跑恢复。后置错误保持工具真实成功，Ctrl+O 后置详情按 durable sequence 刷新。PostToolUseFailure 已覆盖已准入 error/conflict、启动失败和确认清理超时；正常非零 exit 仍走成功分支。success/failure/none 与检查 disposition 独立，双分支先信任、只 reserve 一次，失败输入只含安全摘要。取消不改写原错误，恢复零外部副作用，计划通知中性。PreToolUse 已增加三项 mutation 的完整参数改写：唯一当前 finished 保存 unchanged/replaced input_effect，串行 O/C/E 选择，重新验证目标与普通审批，执行准入独立于 Post，模型说明按真实准入和恢复事实计费；原生调用保持 O，恢复验证后零重跑。活动摘要与 Ctrl+O 详情区分候选、选择和拒绝，极窄屏停用无法完整审查的批准。

Stop 已支持精确答复的完成前检查、同回合最多两次续轮、累计 30 秒及原 16/64 限额。默认 none 不转发阻断文本；显式 model 的正常 exit0 阻断才可续轮。决定和本地交付独立，必要时先摘要旧窗口，随后交付冻结反馈及真实纠正；恢复零重跑、零网络，先补反馈再结束旧回合。Hook 来源独立于用户 recall，headless 同步匹配要求信任，坏来源拒绝完成。证据为 `internal/app/stop_hook*_test.go`、双 Provider `stop_hook_cache_test.go`、`scripts/stop-hook-smoke.py` 和[验收记录](../../openspec/changes/archive/2026-11-13-add-stop-command-hooks/verification.md)。

UserPromptSubmit 在输入进入自动压缩预算、SessionStart 或原生交付前检查。支持首轮、工具后追加、Stop 续轮中的真实纠正，以及审阅确认后实际提交的 Plan 实施正文。分批返还被拦截项，保留同批通过项的 FIFO 顺序。非交互同步匹配用既有终态报告 `hook_trust_required`。同步放行可附带显式授权的模型上下文，按输入逐项保存。[双 Provider 验证](../../internal/app/prompt_submit_e2e_darwin_test.go)

### 本地命令 Hook

详见[配置和按键](../hooks.md)。当前 17 个事件分为三组。

| 范围 | 事件 | 状态与权限 |
| --- | --- | --- |
| 八种既有同步路径 | PreToolUse、PostToolUse、PostToolUseFailure、Stop、PreCompact、PostCompact、SessionStart、UserPromptSubmit | 保留各自的同步门禁、检查或上下文契约。PreToolUse 可改参、拒绝、建议放行或强制人审。Pre 和 Post 按调用共享模型反馈预留 |
| 独立审批 | PermissionRequest | 最终候选仍需批准时运行。仅满足文件归属条件的用户级同步声明，经单独委托才可批准一次 Patch 或 Write。强制人审和 Exec 不能代批 |
| 纯观察 | Notification、SessionEnd、Interrupt、StopFailure、PreModelRequest、PostModelRequest、SubagentStart、SubagentStop | 只在当前交互实例中保留最近状态，须提前信任。两种模式均不写运行记录、不恢复、不改变主流程 |

除 SessionEnd 外均可声明后台运行，须先在 `/hooks` 预审。异步只观察，前两组的后台执行和同步 PermissionRequest 用 `hook_run_started`、`hook_run_finished` 留痕。Pre、两种 Post、UserPromptSubmit、SessionStart 可明确授权异步上下文。`async_hook_context` 是原生历史提交角色，交付到历史后才进入请求与缓存计算。每轮最多一次仅由后台反馈引起的续轮，不唤醒空闲会话。Stop 已续轮标记和采样总限额不会因异步反馈重置。

`/hooks` 提供事件、范围、声明、详情和运行状态，支持空闲预审、重置、停用与恢复、独立委托及手动重载。会话交接不继承授权。`/plugins` 可按来源进入。重载失败保留旧快照。重载成功后，变更或移除来源的全部声明都失去原信任、委托、停用状态和待交付反馈。配置、信任和未交付反馈不进入模型稳定前缀。关键验证见 `internal/extension/hook/config_test.go`、`internal/runtime/hooks_test.go`、`internal/app/picker_owner_test.go`、`internal/app/chat_resume_e2e_test.go`、`internal/tui/hooks_test.go`。

### Hook 后续缺口

以下 13 个事件均未提供配置、常量或占位执行入口，按实际生命周期分别立项。

| 尚未开放的事件 | 必须先建立的真实触发源和验收条件 |
| --- | --- |
| Elicitation、ElicitationResult | MCP 会话、请求 ID 与用户响应、拒绝或取消配对。问卷无法提供 MCP 生命周期 |
| PermissionDenied | 独立策略拒绝及可安全披露的原因，区分人工拒绝、Hook 拒绝与执行错误 |
| TaskCreated、TaskCompleted、TeammateIdle | 任务稳定身份、增量转移和协作成员生命周期。现有 TodoWrite 和 update_plan 只替换整表 |
| WorktreeCreate、WorktreeRemove | 实际拥有工作树的创建、回滚和释放，验证归属。会话分支只复制历史 |
| CwdChanged、FileChanged | 目录切换或文件监听服务，覆盖外部变更与去重。单次工具写入不代表所有文件变化 |
| ConfigChange、InstructionsLoaded、Setup | 配置事务、可追踪指令装载或明确安装入口。仅手动重载 Hook 不产生这些事件 |

## 历史、上下文、缓存与展示

2026-12-17 更新了[工具回合恢复](../../openspec/specs/session/resume/spec.md)。工具已配对且异步续轮已提交后中断，恢复只补缺失的回合终态及独立检查记录。当前工具组有已确认的不确定结果或同步检查证据时，即使原生输出已提交，恢复仍保留 `outcome_uncertain` 原因。恢复不会自动重跑工具或脚本。详见[架构治理验收记录](architecture-governance.md)。

| 领域 | 当前实现 | 仍未实现 |
| --- | --- | --- |
| 原生历史 | 两家共用会话准入、原生窗口、普通采样、独立摘要与有序回放，各自负责 request、reducer 和 native codec。保留 thinking/signature/redacted thinking、encrypted reasoning、message phase 与未知 opaque 扩展，单向投影供读取 | 跨 Provider/wire 转换、自动后台派发 |
| Session | append-only JSONL、批次/seq/checksum、typed 当前 decoder、跨进程 lease、验证后 repair、原生恢复与本地中断补偿；私有原子快照为可重建根线程和分支索引，投影最后已验证会话标题及线程有效服务 | tag、项目/worktree 聚合、全文搜索、实时索引、迁移器/历史 reader；内部 Session/native/checkpoint 无格式版本标记 |
| 上下文 | `provider_profile -> tool_catalog -> [mcp_catalog] -> [project_instructions] -> [skill_catalog] -> committed_history -> current_input`，确定性 CachePlan、来源 fingerprint、本地 `byte_heuristic_v1`、显式窗口预算 | 远端精确 token count、自动文件 rehydrate、动态 git/env/world-state 注入 |
| 项目指令 | 从启动目录发现并冻结分层的 AGENTS.md/CLAUDE.md，临时注入双 Provider 请求。交互式 [`/context`](../usage.md#查看项目指令来源) 只读展示实际保留的项目根相对路径、顺序和整体字节截断状态 | 正文查看、逐文件计量、全局用户指令、includes、`.claude/rules`、热加载 |
| 缓存 | Anthropic disabled/5m/1h 显式断点；OpenAI omit/thread key；可选 WebSocket durable 前缀增量与受限回退；`/cache`/`cache.query` | 费用/价格、长期累计遥测、动态插件目录策略；不能保证服务端命中 |
| Usage | 双 Provider 保留原生 usage，恢复和离线预览时按原生证据核对普通采样。五项三态指标供回合聚合和进程近期观测。当前线程分列普通采样、成功压缩、有观测的失败压缩和源端分支摘要生成（`Fork summaries`）。失败压缩与分支摘要生成各自记录无观测次数。推理量已含在输出中，Anthropic `thinking_tokens` 可为已知或未知。恢复延续本线程累计值，分支排除所有祖先 | 实时独立 usage 流、cost 面板、配额与完整 metrics/tracing |
| 压缩 | 手动 `/compact`、显式窗口下阈值自动摘要、独立 CompactionID/checkpoint、失败保留旧窗口、完整历史可读、取消和恢复、同步 PreCompact 与 PostCompact | 删除旧 JSONL、通用分块摘要 |
| TUI | [底部编辑区、跨页回看、置顶提问、未读与返回、可用终端的滚轮和选字切换](../usage.md#回看对话)、只读帮助与快捷键速查、流式 Markdown、代码/表格/原文阅读、resize/窄屏/NO_COLOR、输入区文件与命令批准、问卷与 Hook 审查、思考及工具结果原位开合、Ctrl+O 分页详情、上下文与缓存、常驻输入压力与 effort、状态与用量面板、会话恢复及最新和历史回合分支、命令/Skill 与正文文件补全、thinking/summary 活动提示及 Ctrl+O 阅读、冻结设置查询与有界滚动、[Ctrl+B 转后台和 `/ps` 查看或停止命令](../usage.md#把已批准的命令转入后台) | effort 之外的运行中推理切换、跨祖先段或回合内切点、通用后台任务面板 |
| 输出保存 | Exec stdout/stderr 与搜索连续前缀、完整 MCP 结果、授权 descriptor、ReadArtifact、独立宿主详情查询。保存前[分批对账](../architecture/tool-system.md#命令输出存储与查询)，同一线程内可取消。恢复不重读 artifact | Read/Patch/Write/Skill/Question 的通用自动 artifact、自动过期、远程 artifact 服务 |

补全验证入口为 `internal/tui/completion*_test.go`、`internal/app/completion_e2e_test.go` 与 `scripts/completion-smoke.py`。候选状态只在 TUI 内存；正式提交仍执行 Skill 来源校验及既有输入生命周期，手输/补全/恢复保持双 Provider 请求和缓存等价。

PostCompact 在手动或自动压缩的新窗口保存后运行。每项声明经过独立信任审查，可读取同一份已安装的语义摘要。退出状态报告本地检查结果，TUI 同时保留压缩结果。非交互匹配在 Session 中记录跳过原因，stream-json v1 维持原有压缩帧。恢复保留成功窗口并只收口尚未关闭的检查。 [运行时验证](../../internal/runtime/post_compact_hooks_test.go) · [回放验证](../../internal/session/post_compact_replay_test.go) · [CLI 验证](../../internal/app/task_compaction_cli_test.go) · [归档验收](../../openspec/changes/archive/2026-11-22-add-post-compact-command-hooks/verification.md)

SessionStart 在新根线程首轮使用 `startup`，在成功创建并进入分支或恢复根线程及分支后的首轮使用 `resume`，并覆盖手动和自动 `compact`。创建和接管阶段不派发。获准上下文随真实首轮输入原子保存，或在已安装的 checkpoint 后独立保存。Ctrl+O 按真实游标显示正文。恢复只结算旧计划和恢复原生正文；非交互沿用原有输出。 [主规格](../../openspec/specs/extension/session-start-context/spec.md) · [归档验收](../../openspec/changes/archive/2026-11-24-add-session-start-context/verification.md)

相关证据包括两家 Provider 的 `exec_restore_test.go`、`stop_hook_cache_test.go`、`hook_input_rewrite_test.go`，以及 `internal/app` 下的 `cache_e2e_test.go`、`resume_e2e_test.go`、`hook_resume_test.go`、`questions_e2e_test.go` 及[当前规格目录](../../openspec/specs/)。具体平台与完整测试命令以各 change 的验收记录为准。

## 配置、存储与平台

默认从 `~/.config/easycode/config.json` 读取主配置，`--config PATH` 可指定其他文件。一个 JSON 文件只能采用以下一种配置形式。

- 单目标配置按字段接受非空的 `EASYCODE_PROVIDER`、`EASYCODE_BASE_URL`、`EASYCODE_API_KEY` 和 `EASYCODE_MODEL` 覆盖。没有默认文件时也可直接用这四项启动。
- 命名配置含 1–64 项 `profiles`。按 `--profile`、非空白 `EASYCODE_PROFILE`、`default_profile` 顺序精确选择整项。只有一项也不猜测，选错不回退，不使用上述四项覆盖。每项独立提供 `api_key` 或 `api_key_env`，后者只允许 `EASYCODE_KEY_` 开头的专用引用。校验全文件声明和预算并检查私有权限后，才选择目标。选中项的协议及地址通过检查后才读取其引用值。准备好的目标保持冻结。见 `internal/config/config_test.go` 和 `internal/app/provider_probe_test.go`。

窗口、压缩和缓存选项只通过 JSON 配置。没有项目级主配置合并、TOML 主配置或额外凭据登录。Skills、Hooks 与显式 Plugin 目录使用各自来源规则。原生插件可以贡献受限技能和单份 Hook 声明，按来源独立审查。

可写恢复要求 Provider、wire、模型和有效 API 前缀相同。`--continue` 还要求创建目录匹配。服务标识 `service_id` 取自 API 前缀，配置名、配置文件路径和密钥不参与匹配。允许同服务改名或轮换密钥，无法识别仅凭密钥区分的账号或租户。旧开发日志缺少必需服务标识时拒绝恢复，不改写文件。见 `internal/app/headless_e2e_test.go` 和 `internal/session/branch_test.go`。

默认数据根为 `~/.easycode`：journal 为 `sessions/YYYY/MM/DD/<thread-id>.jsonl`，Catalog 为 `catalog.json`，私有输出位于 `sessions/artifacts`。其权限、实际 descriptor 身份和 sandbox 读写根关系均在装配/执行边界检查；不向模型暴露存储路径。没有启用默认 diagnostic 日志文件、plugin 安装目录或文件 watcher。

| 平台/范围 | 实际边界 |
| --- | --- |
| Darwin | 当前真实命令/Hook 沙箱、文件发布、PTY/TUI 与完整 `make verify` 的主要验收平台 |
| Linux | 支持 Unix 配置、Session 和文件工具。amd64、arm64 支持[用户安装、Debian 包与显式检查](../usage.md#linux-安装与更新)。默认 Ubuntu 24.04.5 验证了基础使用，本机 Shell 被拒绝。只有在[隔离条件](../usage.md#linux-执行条件)满足时支持前台启动与手动转后台，Ubuntu 26.04 已验证发行版受限 Bubblewrap，其他环境保留原生路径。其余架构无命令适配。Hook 进程和 `/diff` 未启用。验证范围见[专项验收](../testing.md#linux-前台命令验收) |
| Windows 等 | 缺少等价安全 opener 的运行路径明确失败关闭；全库 Windows 静态检查仍有与 main 相同的既有诊断，交叉编译单一 adapter 不表示完整质量门或功能支持 |
| 跨平台承诺 | 任意脱离子孙进程、通用沙箱、通用后台任务和全平台发布矩阵尚未完成；每项平台结果以对应 change 验收记录为准 |

## 后续能力与审阅入口

P6 已提供本地 Skills、17 种命令 Hook、显式插件目录和手动 Hook 重载。macOS 已接入本地 stdio MCP。远程 MCP、插件脚本执行、marketplace、安装和自动热加载仍是后续目标。P7 已支持前台只读委派、相邻两项并行、单项停止及手动转后台。自动派发、跟进和 P8 telemetry 尚未接入。`doctor` 已提供离线检查，`provider probe` 已支持显式在线检查。同线程原地换模、通用后台任务和通用迁移尚未交付。

- [快速开始](../../README.md) · [使用与配置](../usage.md) · [本地命令 Hooks](../hooks.md)
- 长期目标及剩余验收：[产品 Roadmap](product-roadmap.md)。
- 实现边界：[总体架构](../architecture/overall-architecture.md)、[Tool 系统](../architecture/tool-system.md)。
- 必须遵循的规约：[AGENTS.md](../../AGENTS.md)。
- PostToolUse 验收：[verification.md](../../openspec/changes/archive/2026-11-08-add-post-tool-use-command-hooks/verification.md)。
- PreToolUse 验收：[verification.md](../../openspec/changes/archive/2026-11-20-add-pre-tool-use-command-hooks/verification.md)。
- PreToolUse 参数改写验收：[verification.md](../../openspec/changes/archive/2026-11-15-add-pre-tool-use-input-rewrite/verification.md)。
- PreCompact 验收包含双 Provider、Darwin PTY、stream-json、恢复和 WebSocket 回退。[验证记录](../../openspec/changes/archive/2026-11-19-add-pre-compact-command-hooks/verification.md)
- 命令/Skill 补全：[归档核对记录](../../openspec/changes/archive/2026-11-06-add-command-and-skill-completion/archive.md)、[追加验证报告](../../openspec/changes/archive/2026-11-06-add-command-and-skill-completion/revalidation.md)。

推理展示只读取 Anthropic thinking 与 OpenAI summary_text 白名单，opaque-only 为 unavailable；签名、密文、raw 和未知扩展不进入显示或 headless。主线不累计完成推理行，活动显示共用 64 KiB/50 项，查询正文与其他详情共用四页缓存。提交来源与 sample/block 映射仅在内存中存在，这部分展示不改变存储；启动推理控制另将 Anthropic raw usage 当前 shape 扩展为必需 thinking_tokens 状态，并替换固定 current bytes，旧开发 shape 拒绝。验证入口为 `internal/provider/*/reasoning_stream_test.go`、`internal/provider/*/reasoning_restore_test.go`、`internal/runtime/reasoning_test.go`、`internal/tui/reasoning_test.go`、`internal/app/reasoning_e2e_test.go` 与 Darwin `scripts/reasoning-smoke.py`。

启动控制与观测分开：display omitted/空 thinking 仍可有正值 usage，summarized 不保证正文。摘要保留同一冻结策略及独立额度，manual 冲突在 started 前拒绝；成功/候选失败计量分别归属 CompactionID。`internal/app/reasoning_usage_restore_test.go` 验证固定正值/零/unknown、raw/normalized 不一致及旧 shape 在 repair 前拒绝；`internal/runtime/reasoning_test.go` 验证取消后仍等待已接收提交的确定结果，`scripts/reasoning-controls-smoke.py` 覆盖 Darwin 双 Provider、NO_COLOR、/context、/cache、工具后摘要/预算拒绝、阅读和取消。外部 JSONL v1 字段不增加，reasoning_output 的值/状态按新计量契约更新。

2026-11-11 全面回归补齐双 Provider 完整事件帧校验，重复成员不能覆盖 usage 或响应 ID，异常样本不提交成功事实或执行工具，合法未知扩展和连续零值观测保持原义。当前代表入口为两家 `usage_validation_regression_test.go` 的严格 usage 回归与 `internal/app/reasoning_e2e_test.go` 的工具续写和输出过滤回归；当时 24 组真实 CLI、32 个 PTY 场景、5 轮乱序 race、421,051 次 fuzz 与完整质量门证据见[归档回归记录](../../openspec/changes/archive/2026-11-11-add-provider-reasoning-controls/regression-2026-11-11.md)。启动控制的主规格已同步；运行中设置切换、真实模型服务和全平台终端验收仍不在该交付范围。

- PostToolUseFailure 验收：[verification.md](../../openspec/changes/archive/2026-11-11-add-post-tool-use-failure-hooks/verification.md)。

- PostToolUseFailure 独立回归与审查编码修复：[regression-2026-11-11.md](../../openspec/changes/archive/2026-11-11-add-post-tool-use-failure-hooks/regression-2026-11-11.md)。

- Windows 共用测试 helper 标签修复与跨平台编译追加验收：[windows-helper-regression-2026-11-11.md](../../openspec/changes/archive/2026-11-11-add-post-tool-use-failure-hooks/windows-helper-regression-2026-11-11.md)。

- PostToolUseFailure 最终契约核对与归档：[archive.md](../../openspec/changes/archive/2026-11-11-add-post-tool-use-failure-hooks/archive.md)。

- 本地 Plugin 技能包：[使用与受限字段](../../openspec/specs/extension/local-plugins/spec.md)、[设计与参考源码](../../openspec/changes/archive/2026-11-13-add-local-plugin-skills/design.md)、[验证记录](../../openspec/changes/archive/2026-11-13-add-local-plugin-skills/verification.md)。

## 工作区文件引用的当前边界

`domain.InputDraft` 区分交互引用与普通字面输入；`ChatSession.Append` 仅在交互宿主取得控制权且仍运行时接收 typed 草稿，经 `Runtime.InstallInputSources` 装配的实际来源组合 Skill/文件准备后进入 admission。只有完整冻结附件进入队列与 native facts；原文仍用于 recall/取回，文件内容不递归解析。准备不捕获操作的模型设置，不产生 Read/Write/Hook/Skill 权限事实。内容准备和搜索的退出先于 Workspace、writer 与 lease 释放。

两家 `InputMetadata.files` 为必需非 null 数组，项为 input_id/attachments；缺失字段的旧开发 shape 在 repair 前拒绝。文件选择、源行数、实际范围、ends_mid_line、truncated、content、digest 同时校验；真实 digest 不能掩盖非法范围。冻结 JSON 数据包装只作为用户文本块，身份、digest、绝对根与搜索状态不进入 prompt 稳定前缀。压缩窗口不自动重新附带旧文件，完整历史仍可读取；恢复等价需两侧实际推理设置相同，override/选择序号不持久化。

4 KiB 摘要只保存完整来源项前缀和 total/items/omitted，预先构造并验证提交事件；正文由 transcript owner 分页提供，离线 picker 只保留摘要。外部 headless JSONL 沿用现有字段，普通 @ 不读文件。Darwin PTY 验证两家 Provider、NO_COLOR、光标/范围、过期候选、忽略规则、准备中 effort、排队取回、strict-next、停止和终端恢复；真实 input-only 子进程崩溃验证 lease/repair/单调 seq 与重复恢复零重读。具体命令、数值和平台限制见[验收记录](../../openspec/changes/archive/2026-11-17-add-workspace-file-mentions/verification.md)。

任务清单通过 Ctrl+T、只读 `/tasks` 和 stream-json `tasks.query` 观察，Ctrl+O 保留原调用详情。精确成功来源进入 checkpoint，内容 stamp 仅参与既有 committed_history 缓存身份；不新增估算来源或普通请求附件。验证见 `internal/runtime/task_progress_test.go`、`internal/app/task_transcript_test.go` 及[任务进度验收](../../openspec/changes/archive/2026-11-18-add-task-progress/verification.md)。清单与子代理的联动、后台任务管理和协作依赖仍属后续能力。
