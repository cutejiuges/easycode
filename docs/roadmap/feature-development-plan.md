# EasyCode 近期功能开发计划

**2026-12-26 第二迭代 F02、F04、F05a 与第三迭代 F06、F08、F05b 已归档，F07、F09 已验收归档 · 规划基线 `main@2d16fd25`**。集中治理已结束。第一迭代让用户能独立检查首次配置、核对本轮操作。第二迭代已交付显式服务探测和会话元数据检索，输入区已支持持续查看长会话上下文压力。第三迭代已交付 F06 工作区 Git 审阅、F08 命名模型配置和 F05b 项目指令来源查看。当前默认面向 macOS 日常开发和自定义模型服务。按单人维护估算，三个迭代共约 4–6 周，每轮结束按验收结果重新排序。

[产品路线图](product-roadmap.md)定义 P0–P8 的长期目标和退出条件，[能力清单](capability-status.md)记录已交付行为。[治理计划](architecture-governance.md#后续治理顺序)继续使用 G 编号。下文 F 编号只标识功能，表内顺序表示建议排期。第一迭代的三项功能已通过联合验收并分别归档。第二迭代的 F02、F04 与 F05a 已验收归档，其余未标注交付的功能仍为候选。

## 现状与取舍

下表说明各阶段的规划分工，交付进度见各迭代的实施记录。P3 的 [F06 工作区审阅](../usage.md#查看工作区-git-差异) 已可在 macOS 交互聊天中使用，[F07 修改草稿](../usage.md#查看生成中的修改草稿)已完成双协议验收并归档。

**独立改进**　[普通模式主代理编程指令](../usage.md#普通模式的编程指令)已接入双协议采样、预算和缓存。模型按任务区分咨询、审阅与实施，遵循项目规则，保留无关改动并报告实际验证情况。独立摘要按用途排除普通指令。Responses 在可使用 WebSocket 时预检完整帧。这项改进独立于 F14 的子代理调度。

| 领域 | 已有基础 | 对下一阶段的影响 |
|---|---|---|
| P0–P1 工程与双 Provider | 严格 JSON 配置、单目标环境覆盖与命名整项选择，Responses 与 Messages 原生请求、流式响应和恢复 | 空 HOME 下能区分命令错误和配置缺失。离线检查和显式联网探测分别验证配置与最小生成 |
| P2 会话 | JSONL、独占租约、可重建 Catalog、命名、预览、恢复、原生分支和跨协议摘要分支 | 选择器与离线列表已支持全范围元数据检索，完整 ID 可直达。首次打开、刷新和离线续页仍需全存储协调 |
| P3 编程工具 | 十一项工具、完整候选审批、有序结果、受控输出和 Darwin、Linux amd64/arm64 前台命令 | 生成中可见临时修改草稿。`/changes` 按调用展示本轮结果。`/diff` 按 Git 来源展示工作区差异 |
| P4–P5 上下文与 TUI | 原生历史、压缩、缓存诊断、交互帮助、计划审阅、任务进度、状态面板与常驻行 | 常驻行复用模式行与任务投影，显示上下文压力、模型和设置。同协议同模型跨服务须独立授权，跨协议只可审阅并单独授权摘要分支 |
| P6–P8 扩展、子代理与发布 | 本地 Skill、Plugin、17 种命令 Hook 及工程质量门 | macOS 已有本地 stdio MCP，只读子代理支持前台并行和单项手动转后台。Linux 的 Hook 进程和宿主 Git 审阅仍关闭，Windows 还有存储与配置限制。平台发布前需要原生验证 |

## 第一迭代 · 从首次启动到本轮审阅

第一迭代按 F01a → F01b → F03 顺序完成。F01b 复用 F01a 的分发与校验次序。F03 已验证运行中刷新、审批抢占与恢复一致性。各变更的任务页记录验收范围，使用方法见[离线检查配置](../usage.md#离线检查配置)和[审阅本轮修改和命令](../usage.md#审阅本轮修改和命令)。

| 顺序 | 功能与设计入口 | 优先级 / 成本 | 首版验收 |
|---|---|---|---|
| 1 | [F01a CLI 帮助、分发与启动错误](../../openspec/changes/archive/2026-12-25-improve-cli-discovery-and-startup-errors/proposal.md) · [设计](../../openspec/changes/archive/2026-12-25-improve-cli-discovery-and-startup-errors/design.md) · [主规格](../../openspec/specs/cli/command-discovery/spec.md) · [任务](../../openspec/changes/archive/2026-12-25-improve-cli-discovery-and-startup-errors/tasks.md) | 最高 / 小 | 根帮助能发现已有模式与子命令。拼错命令、显式空配置路径或空恢复目标在消费 stdin 前拒绝。区分输入内容错误与 I/O 失败，保持 JSONL 契约。文件检查通过后再按合并字段次序报错 |
| 2 | [F01b 离线配置诊断](../../openspec/changes/archive/2026-12-25-add-offline-configuration-doctor/proposal.md) · [设计](../../openspec/changes/archive/2026-12-25-add-offline-configuration-doctor/design.md) · [主规格](../../openspec/specs/cli/configuration-doctor/spec.md) · [任务](../../openspec/changes/archive/2026-12-25-add-offline-configuration-doctor/tasks.md) | 最高 / 中 | `easycode doctor [--config PATH]` 一次离线加载，报告来源、首个失败和未检查项。无写端 FIFO 也可拒绝。凭据仅显示存在与来源，编译支持与实际可用性分开。无联网、会话或自动修复 |
| 3 | [F03 回合修改与执行审阅](../../openspec/changes/archive/2026-12-25-add-turn-change-review/proposal.md) · [设计](../../openspec/changes/archive/2026-12-25-add-turn-change-review/design.md) · [主规格](../../openspec/specs/tui/turn-change-review/spec.md) · [任务](../../openspec/changes/archive/2026-12-25-add-turn-change-review/tasks.md) | 最高 / 中高至高 | `/changes` 连续提交时可见中间进展，结束后自动核对。跨页统计一致，审批独占输入，原调用详情保持定位。空闲或恢复后查看本线程最近开始的一轮 |

### 首版职责与验收

1. **从空配置到可诊断。** 在隔离目录核对帮助、参数与管道输入。帮助、用法和离线报告复用可取消管道，单次模式区分主动抑制用法诊断和独立通道交付失败。配置包按安全打开、全文件结构解码、独立约束、权限、环境覆盖、基础字段、最终策略的顺序判断。普通加载和诊断对同一输入报告相同的首个失败，区分字段结构和独立预算约束，文件被拒时不披露字段。App 组合平台说明，CLI 负责展示。真实连通性由独立的 F02 命令验证。
2. **从执行到审阅。** Session 回放提供最近本地回合，App 只维护这一轮的工具位置，TUI 面板管理刷新与选择。用两种协议的代表场景核对同路径多次操作、Hook 改写、非零退出与拒绝。只统计确认成功的文件操作，审批由现有界面处理，不推断历史审批或用户、命令的文件影响。
3. **从运行中刷新到恢复。** 持续提交时验证中间结果可见，终态后无需按键。第 51 项修改第一页已有路径时，返回第一页仍显示正确次数。列表先于通知到达时，首个前置检查改变输入表示，已确认的结果和阅读位置保持。窄屏保留失败、改写、切轮及刷新提示。只导航到可读的保存输出并显示保存范围，退出后补回被逐出的可见正文。确认审批解除后选择不漂移，退出不阻塞原本可用的会话切换。重开与恢复后核对同一轮顺序、统计和授权，确认没有重放工具。

## 第二迭代 · 服务接入与长会话

F02 已通过[本机双协议联合验收和 DeepSeek 端到端验证](../../openspec/changes/archive/2026-12-26-add-provider-probe/verification.md)，[命令行为](../../openspec/specs/cli/provider-probe/spec.md)与[探测契约](../../openspec/specs/provider/connectivity-probe/spec.md)已同步至主规格。探测成功仅代表当次最小文本生成，不能推断工具、推理或缓存兼容性。

| 顺序 | 功能 | 优先级 / 成本 | 范围与验收 |
|---|---|---|---|
| 4 | [G29 产物配额扫描](../architecture/tool-system.md#命令输出存储与查询) | 已实现 | Glob、Grep、Shell 和 MCP 申请保存时分批核算，支持同一线程内取消，保持跨进程占用、归属和损坏判据。[验收](../../openspec/changes/archive/2026-12-30-bound-artifact-quota-scan/verification.md)分测等锁、持锁、扫描、内存和取消 |
| 5 | [F02 Provider 主动探测](../usage.md#在线验证基础文本生成) | 已实现 | `easycode provider probe [--config PATH]` 先提示可能计费和实际限额。最小生成隔离项目、工具、Hook 和历史。已用本机服务验证两家协议、升级与回退、失败分类、取消和发送后不重放。DeepSeek 的 Messages 和 Responses 均取得完整正文，后者实际经升级 405 回退到 HTTP/SSE |
| 6 | F04 会话元数据检索与分页 | 已实现 | [交互与命令用法](../usage.md#查找更早的会话)。启动和聊天内选择器均可定位第 201 条，按 ThreadID 保留选择。搜索和翻页只读内存。离线列表用游标校验续页，恢复独立核验日志 |
| 7 | [F05a 常驻状态与上下文压力](../usage.md#查看会话状态和用量) | 已实现 | 模式行按已发布的状态展示模型、活动捕获与下次 effort、任务补位和普通窗口估算。Status 和 Context 显示有效输入上限。窄屏优先保留操作与上限警告 |

**F04 验收**　[提案](../../openspec/changes/archive/2026-12-26-search-and-page-session-metadata/proposal.md)、[设计](../../openspec/changes/archive/2026-12-26-search-and-page-session-metadata/design.md)、[任务](../../openspec/changes/archive/2026-12-26-search-and-page-session-metadata/tasks.md)和[验收记录](../../openspec/changes/archive/2026-12-26-search-and-page-session-metadata/verification.md)已归档。主规格见 [Catalog](../../openspec/specs/session/catalog/spec.md)、[离线列表](../../openspec/specs/session/list-command/spec.md)和[选择器](../../openspec/specs/tui/session-picker/spec.md)。真实双协议续写验证了第 201 条定位，性能分开记录首次协调、输入筛选和翻页。暂不建设正文索引。

**F04 后续独立能力 · 2026-12-30**　[当前会话输入搜索](../usage.md#搜索当前会话的输入)已验收并归档。聊天内 Ctrl+R 优先取回一条返还输入，无返还项时才搜索打开时的召回窗口。搜索和回填只更改界面，实际提交沿用现有命令、技能和文件处理。会话元数据查询、历史分支和后台代理控制各自独立。已在 macOS 和 Ubuntu 通过真实 PTY 验证 Responses 和 Messages 兼容接口。见[提案](../../openspec/changes/archive/2026-12-30-search-prompt-history/proposal.md)、[设计](../../openspec/changes/archive/2026-12-30-search-prompt-history/design.md)、[任务](../../openspec/changes/archive/2026-12-30-search-prompt-history/tasks.md)和[验收](../../openspec/changes/archive/2026-12-30-search-prompt-history/verification.md)。

**F05a 验收**　`add-context-status-line` 的[提案](../../openspec/changes/archive/2026-12-26-add-context-status-line/proposal.md)、[设计](../../openspec/changes/archive/2026-12-26-add-context-status-line/design.md)、[任务](../../openspec/changes/archive/2026-12-26-add-context-status-line/tasks.md)和[验收记录](../../openspec/changes/archive/2026-12-26-add-context-status-line/verification.md)已归档。主规格覆盖 [Runtime 状态观察](../../openspec/specs/runtime/session-status/spec.md)、[输入区与面板](../../openspec/specs/tui/session-status/spec.md)、[上下文与推理设置](../../openspec/specs/tui/context-commands/spec.md)、[模式操作](../../openspec/specs/tui/plan-mode/spec.md)和[任务补位](../../openspec/specs/tui/task-progress/spec.md)。

常驻行复用[交互宿主和控制循环](../architecture/overall-architecture.md#输入区常驻状态)，双协议本机恢复对照保持原生续写请求和缓存指纹等价。DeepSeek 的 Messages 和 Responses 兼容端点均完成切换 effort、冻结面板、恢复、压缩和取消验收。1 轮及 256 轮历史下，4,096 字节响应拆为 1、64 或 1,024 个增量时，历史投影与规划次数均保持不变。等待清理后的空闲值再退出时，各组均构造 6 份状态，额外待发峰值 1 份。

## 第三迭代 · 工作区审阅与模型选择

建议第 5–6 周按可独立验收的范围推进。

| 顺序 | 功能 | 优先级 / 成本 | 范围与验收 |
|---|---|---|---|
| 8 | [F06 工作区 Git 差异审阅](../usage.md#查看工作区-git-差异) | 已实现 | Darwin 交互命令 `/diff` 分别展示未暂存、已暂存、未跟踪和冲突项。按需预览，刷新整个列表后按来源与原始路径恢复选择。只读，不提供暂存、提交、回滚或历史重建。 |
| 9 | [F08 命名模型配置](../usage.md#在聊天中选择模型) | 已实现 | 启动、诊断与探测按命令行、环境、文件默认的顺序整项选择。`/model` 默认新建独立根，同目录同协议同模型换址须另行授权携史。恢复按线程服务复核，同址不区分账号。 |
| 10 | [F05b 项目指令来源查看](../usage.md#查看项目指令来源) | 已实现 | `/context` 按注入顺序列出冻结的项目根相对路径和整体截断状态。仅聊天面板可见，磁盘后续变化不改变进程内结果 |

**F05b 验收**　[来源投影](../architecture/overall-architecture.md#项目指令来源查看)复用启动快照。原生 macOS 终端验证逐字输入、27 份入选来源、截断、窄屏和关闭恢复，查看期间没有网络请求。两家协议的本地模拟对照验证完整请求、原生顺序与缓存指纹。同进程交接后仍使用原规则，新进程恢复时读取新规则。DeepSeek 双协议实测中，查看与未查看的恢复请求正文指纹一致。模型可能沿用历史回答，遵从性需与加载结果分开判断。

F05b 的[提案](../../openspec/changes/archive/2026-12-26-add-project-instruction-sources/proposal.md)、[设计](../../openspec/changes/archive/2026-12-26-add-project-instruction-sources/design.md)、[任务](../../openspec/changes/archive/2026-12-26-add-project-instruction-sources/tasks.md)和[验收记录](../../openspec/changes/archive/2026-12-26-add-project-instruction-sources/verification.md)已归档。主规格见[项目指令](../../openspec/specs/context/project-instructions/spec.md)、[上下文命令](../../openspec/specs/tui/context-commands/spec.md)和[输入补全](../../openspec/specs/tui/input-completion/spec.md)。

**F06 验收**　[提案](../../openspec/changes/archive/2026-12-26-add-workspace-git-diff/proposal.md)、[设计](../../openspec/changes/archive/2026-12-26-add-workspace-git-diff/design.md)、[任务](../../openspec/changes/archive/2026-12-26-add-workspace-git-diff/tasks.md)和[验收记录](../../openspec/changes/archive/2026-12-26-add-workspace-git-diff/verification.md)已归档。主规格见[工作区读取](../../openspec/specs/workspace/git-diff/spec.md)、[审阅面板](../../openspec/specs/tui/workspace-git-diff/spec.md)和[输入补全](../../openspec/specs/tui/input-completion/spec.md)。

**F08 验收**　[提案](../../openspec/changes/archive/2026-12-26-add-named-model-profiles/proposal.md)、[设计](../../openspec/changes/archive/2026-12-26-add-named-model-profiles/design.md)、[任务](../../openspec/changes/archive/2026-12-26-add-named-model-profiles/tasks.md)、[验收记录](../../openspec/changes/archive/2026-12-26-add-named-model-profiles/verification.md)已归档。主规格见[配置选择](../../openspec/specs/config/json-file/spec.md)、[模型选择](../../openspec/specs/tui/model-selection/spec.md)、[分支授权](../../openspec/specs/session/branch/spec.md)和[恢复校验](../../openspec/specs/session/resume/spec.md)。

| 审阅对象 | 事实来源 | 能回答的问题 |
|---|---|---|
| F03 本轮操作 | 当前线程活动或最近一轮的已提交工具事实 | 哪次调用成功、失败、被拒绝、缺少结果或已有不确定结论 |
| F06 工作区差异 | 用户查看时的 Git 基线和工作区 | 此刻有哪些差异，包括用户和其他进程的修改 |
| F07 修改草稿 | 本次采样已接收的 Patch 参数 | 模型正在拟议哪些修改，尚不能确认文件状态、批准或执行结果 |
| 历史逐行差异 | 需要当时独立保留的证据 | 本计划暂不存储，不用当前文件反推历史 |

## F09 跨 Provider 摘要分支

第 11 项已验收归档。沿用 F08 的 `/model` 入口，区分源端生成与目标分支发布的两次决定。已有覆盖当前对话的摘要可直接审阅。保留源原生历史，目标以独立摘要记录恢复。两端的权限、缓存及用量独立。见[使用方法](../usage.md#跨协议使用摘要)、[方案](../../openspec/changes/archive/2026-12-26-add-cross-provider-summary-fork/design.md)和[验收记录](../../openspec/changes/archive/2026-12-26-add-cross-provider-summary-fork/verification.md)。

## 中期候选与进入条件

下表保留原排期编号，已交付功能单列状态。F07 验收时发现的 Responses 完成帧冲突已[独立修复并复验](../../openspec/changes/archive/2026-12-26-fix-openai-completion-metadata/verification.md)。F10 已完成两种 Linux 架构的前台执行验收。F11 已在 macOS 支持本地 stdio MCP。F12 已支持将一条获准命令转入后台。其余平台扩展与远程 MCP 单独推进。

| 顺序 | 功能 | 优先级 / 成本 | 最小可验收结果 |
|---|---|---|---|
| 12 | [F07 渐进式 Patch 展示](../../openspec/changes/archive/2026-12-26-add-progressive-patch-preview/design.md) | 已验收归档 | [任务](../../openspec/changes/archive/2026-12-26-add-progressive-patch-preview/tasks.md)和[验收记录](../../openspec/changes/archive/2026-12-26-add-progressive-patch-preview/verification.md)覆盖两家生成进度、可撤下的片段和正式交接。缓冲响应可直接交接。沿用完整解码、Hook 改写和审批，不依赖 F09 的分支与恢复 |
| 13 | [F10 Linux 安全命令执行](../usage.md#linux-执行条件) | 已实现 | 非特权 amd64、arm64 上逐次批准离线前台命令，核实隔离、取消、后代清理、双流和恢复。[Linux 安装与实测](../usage.md#linux-安装与更新)已分项交付，默认 24.04 仍缺免管理员本机 Shell。Hook 进程、子进程 PTY 和宿主 Git 审阅保持关闭。 |
| 14 | [F11 MCP 本地 stdio](../usage.md#连接本地-mcp-服务) | macOS 交互已实现 | 分开授权下载、只读快照启动、工具子集共享和逐次调用。双协议目录、结果预算和离线恢复已[验收](../../openspec/changes/archive/2026-12-28-add-local-stdio-mcp/verification.md)。远程传输与 Elicitation 另议 |
| 15 | [F12 后台命令与进程控制](../usage.md#把已批准的命令转入后台) | 已实现 | 满足条件后由用户按 Ctrl+B 交接一次，`/ps` 查看状态、输出和单项停止。两家模型各只收到原调用的一份回执。保留超时、退出清理与恢复，不开放 PTY、stdin、自动交接或跨会话接管。 |
| 16 | [F13 前台受限 Subagent](../usage.md#委派只读调查和审阅) | 已实现 | 只读探索和审阅，独立线程、历史、预算、取消、唯一完成信封、恢复与启动和停止 Hook |
| 17 | F14 后台 Subagent | 部分实现 | [F14a 前台并行](../usage.md#委派只读调查和审阅)已支持同批相邻两项、逐项进度、原序交付和中断恢复。[F14b 单项停止](../usage.md#委派只读调查和审阅)已支持从 Ctrl+O 列表或详情确认停止一项，同伴与父回合继续。[F14c 单项转后台](../usage.md#委派只读调查和审阅)已支持手动交接、跨回合查看与停止、一次提示和原线程按需交付，已通过 [macOS 与 Ubuntu 双协议验收](../../openspec/changes/archive/2026-12-30-background-subagent-handoff/verification.md#归档前真实端到端复验)。批量与自动派发、跟进和多轮协作仍待独立设计 |

## 治理与交付约束

- G29 保留每次准入的完整核算，暂不建设持久索引。F11 的 `mcp_result` 已纳入同一核算，覆盖预留正文、准备前缀和 1 MiB 单流上限。G30 在 F03 核对单轮位置上限（当前 64 次调用）与刷新成本，避免新增全历史索引。F04 已分开测量协调与内存查询，F09 已分开核对租约、扫描、完整回放和独立目标恢复成本。
- G31 在 F07 复核采样展示与调度隔离，工具组无新增依赖。F11、F12 接入执行能力时继续收窄 Runtime 依赖。G32 在 F03 复核 G26 的退出与交接，主线、审阅、详情和预取共用四页预算。F05、F06 继续按各自面板验证焦点与过期回执。G33、G28 静态检查随相应调用点复核。确认提交不一致、越权或资源泄漏时优先修复受影响路径。
- G34 用 `make test-ratio` 核算整树验证成本。业务 Go 与测试 Go 至少 1.2:1（`5P >= 6T`），Python/Shell 脚本仍为 4,933 行上限。规划起点为业务 Go 99,488 行、测试及专用支持 66,320 行，脚本预算已用满。按[测试维护说明](../testing.md)逐项核对独立风险、净成本和耗时，优先扩充已有关键回归，为后续功能保留空间。
- 每项功能独立评审、明确授权后实施。按[交付指南](../testing.md)验证新增风险，核对双 Provider 原生语义、缓存、恢复与平台范围，再同步主规格、能力清单和文档并归档。归档时更新本文和其他关联方案中指向该变更的链接。
