# 使用 EasyCode

首次使用请先按[快速开始](../README.md#快速开始)构建程序。下文的命令假设 `easycode` 已在当前终端的 `PATH` 中。

## 连接模型服务

默认配置文件为 `~/.config/easycode/config.json`。复制[示例](../config.example.json)后，把 `model` 改成服务可用的模型名。可在权限为 `0600` 的本机文件中填写 `api_key`，也可以通过 `EASYCODE_API_KEY` 提供。非空的 `EASYCODE_PROVIDER`、`EASYCODE_BASE_URL`、`EASYCODE_API_KEY` 和 `EASYCODE_MODEL` 会逐项覆盖文件中的值。

`provider` 可选 `openai`（OpenAI Responses）或 `anthropic`（Anthropic Messages）。`base_url` 填写最终 API 路径前缀，例如 `https://api.openai.com/v1`。地址不得含用户信息、查询或片段，即使末尾只有 `?` 或 `#` 也会被拒绝。路径中的 `%3F` 和 `%23` 仍按路径数据处理。HTTP SSE 请求不会自动跟随重定向，使用网关时请直接填写跳转后的服务前缀。仅提供 Chat Completions 的服务暂不支持。其他配置文件可用 `--config PATH` 指定。[配置参考](../openspec/specs/config/json-file/spec.md)

## 离线检查配置

运行 `easycode doctor` 检查默认配置，或用 `easycode doctor --config ./config.json` 指定一个文件。只接受一个非空路径，以短横线开头的文件名请写作 `./-name` 或使用等号形式。单独运行 `easycode doctor --help` 查看用法。

下面是只有环境变量、未设置窗口时的部分输出。报告只显示字段来源、验证状态、策略和预算，不显示路径、实际模型名、URL 或密钥。

```text
Configuration    default file missing
Provider         openai / responses (environment)
Base URL         configured (environment)
API key          present (environment)
Model            configured (environment)
```

`environment override` 表示非空环境变量覆盖了已有文件值。失败时 stdout 保留已确认的部分，`not checked` 表示尚未检查，stderr 给出首个错误和修复建议。退出码 0 表示本地配置通过，1 表示检查或输出失败，2 表示用法错误。平台部分只列构建支持，可选功能缺失不会使有效配置失败。检查不验证鉴权、连通性、模型可用性或实际执行权限，不启动聊天、Hook 或工具，不写入文件。

## 在线验证基础文本生成

`doctor` 通过后，如果还想确认服务能否生成文本，可以主动运行 `easycode provider probe`。**探测会联网，向配置的模型至多发起一次最小生成请求，可能产生费用。** 命令无需交互确认，不读 stdin。仅查看说明可运行 `easycode provider --help` 或 `easycode provider probe --help`。

默认读取 `~/.config/easycode/config.json`。若离线检查用了其他文件，探测时要再次指定同一路径。只接受一个非空的 `--config PATH` 或 `--config=PATH`。例如在确认目标和费用后执行下面第二条命令。

```bash
easycode doctor --config ./config.json
easycode provider probe --config ./config.json
```

第一次连接前，stderr 会说明所选协议、配置来源和实际输出限额。四个非空环境变量仍逐项生效。`supplied by environment` 表示补充文件缺失值，`overridden by environment` 表示替换已有值。请在执行前确认这些设置，尤其是服务地址和密钥的来源。

| 协议 | 生成路径 | 探测输出上限 |
| --- | --- | --- |
| OpenAI Responses | 默认 HTTP/SSE，显式设置 `openai_transport=websocket_auto` 时先尝试 WebSocket | 64 tokens |
| Anthropic Messages | HTTP/SSE | 64 tokens |

两种协议使用相同的 64 token 上限。若配置的 `max_output_tokens` 更低，则使用较低值。固定输入为 `Reply with OK.`，不附加项目指令、历史、工具、推理设置或缓存策略，不运行 Hook，不创建会话。网络操作共用 60 秒期限。只有升级返回 404、405、426 或确认连接不可用，并且尚未写入生成请求时，才可能回退一次 HTTP/SSE。开始发送后不重试、不跟随跳转。断流或取消时，服务仍可能收到请求并计费。

如果看到 `Generation hit the output limit`，请查看报告中的实际限额。低于 64 时检查 `max_output_tokens`。达到 64 时，提高配置值不会增加探测额度。服务端默认推理可能在生成正文前用完额度，即使连接正常也会返回未完成。命令不会自动改写推理设置或补发请求。

清理结束后，stdout 显示一份报告。例如升级被拒，但 HTTP 生成成功时会看到以下内容。

```text
Provider        OpenAI / Responses
Configured      websocket_auto
WebSocket       Upgrade rejected (HTTP 405)
Transport       HTTP/SSE
Warning         HTTP/SSE fallback after upgrade rejection
HTTP response   200
Result          Basic text generation completed
Not tested      Tools, reasoning, prompt caching
```

成功要求合法终态和非空的最终助手文本，回复无需逐字等于 `OK`。结果仅说明本次基础文本生成，不能证明模型身份、工具、推理、缓存或下次请求可用。报告不显示实际地址、模型名、密钥、路径或回复。失败时按 stderr 的建议排查。若升级阶段被拒且未发起生成，先核对 WebSocket 支持与权限。HTTP 生成请求返回 407 应检查代理认证，404 需同时核对 API 前缀和模型，429 需核对限流与额度。收到原生开始事件后断流时，优先排查网关转发与超时。

成功返回 0，含带警告的安全回退。配置、生成、清理或输出失败返回 1，清理失败会单独列出。错误用法返回 2。提示未能交付时不会联网。

## 启动与恢复

在要处理的项目目录中运行 `easycode`。首次使用可先查看 `easycode --help`。根帮助与 `easycode resume --help` 写到 stderr，`easycode sessions list --help` 写到 stdout。帮助与 `--version` 都不需要模型配置。

`resume` 打开选择器，`--resume ID` 指定线程，`--continue` 继续当前目录最近的兼容会话。两者不能同时使用。任一次 `--resume` 传入空串或纯空白，启动时都会返回 2，不会新建或续接其他会话。`sessions list` 离线列出会话。子命令必须放在首位。交互启动不接受额外的位置参数，传入会返回 2。根命令与选择器省略 `--config` 时采用默认文件，重复提供非空路径时以最后一个为准，任一次为空或纯空白都会返回 2。

配置加载先检查整个文件的结构，再检查独立约束和权限，再合并环境变量，依次检查 `provider`、`base_url`、`api_key`、`model` 及依赖 Provider 的策略。`doctor` 和正常启动执行相同检查。将 `anthropic_thinking.budget_tokens` 写成字符串会报 `structure failed`，为 `enabled` 设置过低的整数预算会报 `constraints failed`，并提示检查该预算。

```bash
easycode
easycode --print "概述这个项目"
easycode sessions list
easycode resume
```

### 查找更早的会话

运行 `easycode resume`，或在空闲的聊天里输入 `/resume`。直接输入关键词即可查找当前目录创建的所有已索引会话，包括分支。按 Ctrl+A 切换到全部目录，按 Ctrl+R 重新扫描。选择器按最近更新时间排序，重名时可用 Tab 查看完整线程 ID 与目录。上下键逐条选择，PageUp 和 PageDown 按屏翻动，Ctrl+V 打开只读预览。按 Esc 先关闭预览或详情，再清空搜索，最后退出。清空搜索后，原线程仍在结果中就会保持选中。

按 Enter 恢复所选线程。两个选择器都要求 Provider、wire 和模型相同。启动时若选中其他目录的会话，确认页默认返回列表。按 Tab 选择继续，再按 Enter 确认，恢复后使用当前工作目录和指令。聊天内会排除当前线程，只能切换到同目录会话。知道完整线程 ID 时可直接用 `/resume <thread-id>` 或 `easycode --resume <thread-id>`。

离线查找无需配置模型。下例从全部目录查找 payment，把第一条命令输出中 `Next cursor` 下一行的值作为第二条命令的 TOKEN。

```bash
easycode sessions list --all --search payment --limit 20
easycode sessions list --all --search payment --limit 10 --cursor TOKEN
```

- 两种入口都搜索显式标题、线程 ID、Provider、wire、模型和创建目录。按字面子串匹配，忽略大小写，保留空格，最多 256 个 Unicode 码点。标题独立匹配，正文和父线程 ID 不参与。搜索以短横线开头的内容可用 `--search=-text`。
- 离线列表默认显示 20 条，每页可取 1–200 条。续页时保持目录范围和关键词相同，可调整页大小。若匹配内容或顺序变化，命令会提示去掉 `--cursor` 从头查询。末页没有游标。
- 每次离线查询、选择器首次打开和手动刷新都会核对本地日志，可能重建索引。选择器内改词、切范围和翻页直接使用内存中的结果。存储警告覆盖所有目录，忙碌或损坏的日志可能导致信息过期或缺失。预览与恢复会独立核验目标日志。

## 单次调用与管道

提示词与命令重名时可直接使用 `easycode --print resume`，以选项开头时使用 `easycode --print -- --help`。用 `--print` 只取最终文本，用 `--json` 逐行读取事件。无位置参数或显式传 `-` 时从 stdin 读取。已有提示词时，管道输入会追加到提示词末尾。合并后须为有效 UTF-8，最多 4 MiB。

在 macOS 和 Linux 上，单次命令等待管道读写或套接字输出时，可用 SIGINT 或 SIGTERM 中断。正常慢读会继续等待。若必需的管道读写方向错误，或 macOS 上必需的数据端副本或唤醒读端的描述符达到 1024，命令会在启动会话前报错。取消可能只交付部分内容，请同时检查退出码和 JSONL 终态。输出或清理失败时退出码为 `1`，已提交的回合仍可恢复。请分开接收 stdout 和 stderr，合并到同一管道、套接字端点或普通文件时，已选中 `--json` 或 `--print` 的命令会抑制诊断，包括后续的参数解析错误。

一次性命令的参数或提示词用法错误通常返回 2，按隔离规则抑制诊断时也返回 2。独立 stderr 无法准备或写入时返回 1，不改用 stdout。成功请求无需诊断时不受影响。在 macOS 和 Linux 上，帮助、用法、`doctor` 和 `provider probe` 的本地输出遇到断管、套接字断开，或写入受阻时收到 SIGINT、SIGTERM，都会在无法交付时返回 1。

## 交互与帮助

交互模式中，输入 `/` 浏览命令，输入 `@` 引用工作区文件。用 `/rename` 为会话命名，用 `/resume` 切换会话。会话预览只读取日志。即使回合已经结束，压缩后的激活检查等工作尚未收尾时，预览仍会标记未完成。正式恢复才会处理这些记录，取消切换后请留意目标会话已保留修改或写入状态不明的提示。

输入框为空且显示快捷键提示时，单按半角 `?` 打开快捷键速查。再按 `?` 或 Esc 收起，也可以直接开始打字。想以 `?` 开头，可在支持 bracketed paste 的终端粘贴，或先输入后面的文字，再移到行首补上问号。

输入或选中 `/help`，按 Enter 打开只读帮助。该命令不接受参数，打开成功后清空输入框，失败时保留原稿。同名技能用 `$help` 调用。在帮助页用 Tab、Shift+Tab 或左右键切换 General、Commands 和 Skills，用上下键浏览。页内 Enter 不执行命令。

查看帮助或速查时，Esc 只关闭当前界面。Ctrl+C 会停止正在进行的回合或手动压缩。空闲时，Ctrl+C 在完整帮助页只关闭该页，在速查中会退出程序。

## 审阅本轮修改和命令

在交互聊天中输入 `/changes` 并按 Enter。工作期间面板随已提交的调用和结果刷新，空闲或恢复后显示本线程最近开始的一轮。若本轮只有讨论，面板会显示本轮没有相关调用。新分支只有继承历史时会提示尚无本地回合。看到 `Unavailable · retrying` 时，面板正在重新读取。若显示 `Reopen to retry`，可关闭后重开。用 Ctrl+O 查看更早的历史。

- 顶部按完整相对路径去重，只统计已确认成功的文件操作。同一路径先创建再覆盖会显示一个路径、两次操作。每次 Write 显示写入总行数和字节数，每次 Patch 单列增删行与替换次数。
- Shell 独立列出命令、已知耗时和退出码。等待、检查中、已准入、拒绝、冲突、失败和取消均不算成功写入。提前切到结果页会显示 `Result not confirmed`，列表确认结果后自动展示正文。`unconfirmed` 表示回合已结束但没有确认结果，`outcome_uncertain` 表示已经记录结果不确定。
- `Rewritten` 表示前置检查改写了生效输入。`Post failed` 表示后置检查失败，列表和详情仍保留工具本身的执行结论。首个前置检查确认后，输入页显示原始请求。检查更新时，正在查看的检查正文会自动刷新。已显示的结果不会因迟到的通知跳回开头。
- 用 ↑/↓ 选择，PgUp/PgDn 翻页，Enter 打开原调用，左右键查看输入、结果及可用的检查或保存输出。只有一个可读流时，向右即可进入该流。stdout 和 stderr 都可读时，用 Tab 切换。结果预览只出现在结果首页。保存输出加载中或读取失败时，可按 ← 返回模型结果。再次打开保存输出并读取成功后，对应错误会清除。`display cache budget` 表示页面因缓存上限而折叠。`partial prefix` 表示只保存了前缀，`End of saved content` 只表示到了保存内容的末尾。审批、问卷和信任请求优先。浏览详情时保留当前选择，返回列表移到末项后恢复跟随。
- Esc 从详情回列表，再按一次关闭。返回聊天时直接显示已缓存的回答，自动补读被详情挤出缓存的可见单页正文。已显示的长回答占满缓存时，跟随底部会优先显示较新的完整回答，较早的回答可能折叠为节选。回看时优先保持阅读位置。看到 `Paged text excerpt` 时，按 Ctrl+O 可分页阅读，当前窗口不会反复补读这份长回答。按 PgDn 回到底部或退出浏览恢复跟随时，会重新优先补齐较新的可见回答。Ctrl+C 关闭审阅，有正在运行且可停止的操作时也会请求中断。精确命令打开成功后清空输入框，选中缩写打开则保留原稿。命令不接受参数，同名技能用 `$changes`。

恢复压缩过的会话后，按 Ctrl+O 可以查看检查点之后保存的 SessionStart 上下文。新提交到达时仍会选中原条目，即使它已移出最新页。实时推理保存后会保留原文或 Markdown 模式和当前阅读位置。滚到底部后按一次 ↑ 就能回退，打开另一条推理从头显示。原位置超出可读范围时会提示已定位到邻近行。按 PgUp 可查看更新的内容，PgDn 可翻向更早的记录。`admitted` 表示调用已获准执行。收到启动或进度后，列表和详情显示 `running`。提前切到结果页会显示 `Result not confirmed`，停留在该页即可等结果自动显示。首次打开结果时即可看到适用的提示，包括模型收到的内容已缩减、搜索范围受限或历史修改只保留了摘要。直接打开保存输出也能看到相关提示。首次打开结果、切换保存流、翻页或返回结果首页时，已知限制在加载中和读取失败时仍然可见。即使输出已完整保存，搜索范围仍可能受限。短屏下，模型结果首页可能将保存状态放在方向键提示旁。列宽不足时会省略字节数，优先显示完整的保存状态。保存页中的搜索流可能简写为 `search`。流名旁的 `complete` 或 `partial` 表示完整保存或只保存前缀，`More` 或 `End` 表示保存内容还有下一页或已到末尾。返回主线后，迟到的进度不会覆盖已确认的结果，后置检查仍会独立更新。从前置检查返回结果首页时，已显示的原输入在加载期间仍然可见。缓存空间有限时优先保留输入，仍可用方向键打开已保存的输出。

审阅不会重读工作区、向模型发消息或重跑工具。手工编辑、命令和 Hook 可能造成的其他文件变化不计入汇总。历史记录没有逐行 diff，面板也不提供回滚。

## 查看工作区 Git 差异

在交互聊天中输入 `/diff`，按 Enter。即使还没发送过消息，也能看到自己手改、工具写入和其他进程造成的变化。想核对某一轮中哪些工具真正执行过，用 [`/changes`](#审阅本轮修改和命令)。两个面板都只读。

| 来源 | 比较方向 | 何时查看 |
|---|---|---|
| Unstaged | 暂存区 → 磁盘 | 了解暂存之后又改了什么 |
| Staged | HEAD → 暂存区 | 检查已暂存内容，首次提交前也可用 |
| Untracked | 新出现的磁盘文件 | 检查未纳入版本控制的文件 |
| Conflicts | 未合并状态 | 有冲突时才出现，只展示状态 |

同一路径可以出现在多个来源里。比如把 A 改成 B，暂存后又改回 A，Staged 显示 A → B，Unstaged 显示 B → A。改名拆成删除和新增，子模块只看指向变化。

- 用 ←/→ 切换来源，↑/↓ 选择，Enter 打开。列表和正文都可用 PgUp/PgDn 翻页、Home/End 跳到首尾。← 或 Esc 回到列表，列表中按 Esc 关闭。精确命令打开后清空输入框，从缩写选中打开会保留原稿。命令不接受参数，同名技能用 `$diff`。
- 涉及工作区文件时，打开详情才读取磁盘侧的正文。按小写 `r` 重新检查，详情会先更新列表，再核对同一来源中的原路径。面板不自动刷新。出现 `Stale` 时按 `r` 重试。若文件已变化或缺少本地对象，仍可返回列表查看其他项。
- 审批、问卷和信任请求优先。空闲时 Ctrl+C 只关闭面板，有可停止的回合或压缩时还会请求中断。只想返回聊天请用 Esc。
- `Partial` 表示结果有限。`12+` 表示至少 12 项，`?` 表示尚未确认。原始列表或索引检查超过 2 MiB、超过 32 个子模块、无法核实子模块外部管理目录中的提交指向或检测到已禁用的执行过滤器时，都会出现此提示。每次列表和详情查询各有 5 秒期限。
- `Raw` 的增删数来自本地原始文本比较。单侧上限为 1 MiB、20,000 行、每行 64 KiB。超过任一限制，以及二进制、符号链接、需要自定义转换的文件，只显示元数据和原因。属性规则链最多 31 级，规则对象单个最多 1 MiB、单批合计最多 2 MiB。规则超限、对象缺失、子目录规则不可信或属性含义无法确认时，受影响的文件只显示元数据。转义后的预览最多 256 KiB，`Truncated` 表示内容不完整，首行就超限时只提示原因。

目前需要 macOS、Command Line Tools 自带的 Git 和可用的系统沙箱。在普通仓库或关联工作树中，从子目录启动只显示该目录范围。只使用获准的仓库规则，忽略系统和用户全局配置，不运行过滤程序、不联网补取对象。管理目录、关联或权限无法核实时会拒绝读取。浏览不会向模型发送差异、写入会话、更新索引或授予工具写入资格。

## 在当前工作区开始新会话

空闲时输入 `/clear` 或 `/new`，可以直接开始另一项任务。也可以输入 `/clear 排查 @parser 缓存`，把命令后的文字作为标题。标题中的 `@` 按普通文字处理。与命令同名的技能用 `$clear`、`$new` 调用。

新会话使用当前目录、工作区文件、模型和启动配置，从 Default 模式开始。聊天记录、任务、用量、临时推理设置和授权各自独立。新建本身不会向模型发送消息。原会话仍可用 `/resume <原线程 ID>` 打开。按 Ctrl+G 查看完整返回命令，按 Esc 收起。若原会话来自其他目录，详情会提示回到原目录，用兼容配置运行 `easycode --resume <原线程 ID>`。

准备期间可按 Esc 或 Ctrl+C 取消切换。**新会话连同标题一起保存，即使还没发消息。** 如果取消时已经保存，界面会给出新线程 ID。它仍可在会话列表中找到，也可能成为 `--continue` 选中的最近会话。界面开始关闭原会话后，切换已被接受。若提示保存状态不确定，请保留显示的线程 ID，以便核对。[新会话规格](../openspec/specs/session/fresh-session/spec.md)

## 从已有对话创建分支

在已有对话的空闲会话中，输入 `/branch [标题]` 或 `/fork [标题]` 从当前已提交历史创建分支。成功后进入分支，界面给出返回源线程的 `/resume <thread-id>`。分支沿用当前工作区和模型，各自保存后续对话及标题。可通过会话列表、选择器或 `easycode --resume <thread-id>` 恢复。工作区文件由两条对话共用，修改仍按当前线程的工具审批执行。 [会话分支规格](../openspec/specs/session/branch/spec.md)

想修改前一轮的提示时，在空闲会话输入 `/rewind`。用上下键选择回合，按 Enter 查看范围，再选择 `Branch before this prompt` 确认。列表最多显示最近 200 个在当前线程内已结束并已提交初始输入的回合，切点前须已有提交输入。新分支从所选回合开始前继续，使用当前工作区文件，并将该回合的首条初始输入填入编辑框。修改文字后按 Enter 提交。原样发送时，按 Enter 打开确认，再选择 `Send unchanged`。草稿只在这次进入分支时回填，原对话可通过界面给出的 `/resume <thread-id>` 继续。

## 先规划再实施

在空闲会话中输入 `/plan` 或按 `Shift+Tab` 进入只读 Plan Mode。模型可以读取和搜索工作区、查看已授权输出和技能、提问并维护任务进度。此时修改文件和执行命令的工具不可用。

模型给出完整方案后，可滚动审阅并选择 `Keep planning` 或 `Implement with normal approvals`。输入 `/plan review` 可重新打开当前有效方案。确认实施会在同一会话开启新的 `Default` 回合，即使首个请求前发生自动压缩，也会携带所审方案的完整原文。修改文件和执行命令仍各自经过普通审批。

也可以用 `/plan off` 或 `Shift+Tab` 回到 `Default`，自行发送实施指令。会话恢复从 `Default` 开始，先前方案可在转录或 `Ctrl+O` 中查阅。 [Plan Mode 规格](../openspec/specs/tui/plan-mode/spec.md)

## 查看会话状态和用量

输入框下方会持续显示当前模式。空间足够时，还会显示模型、推理强度（effort）和已提交的上下文估算。比如在一个以 `high` 启动的回合中输入 `/effort low`，当前回合继续用 `high`，下次新回合或独立压缩才用 `low`。

```text
Default · OpenAI / demo · high · next low                  Ctx ~66k/90k · 73% used
```

窄屏会把这组设置缩为 `high → low`。空闲时只显示下次设置，如 `next low`。`omitted` 表示请求省略该字段，服务端默认值未知。`none` 是显式档位。`/effort auto` 选择省略，`/effort reset` 恢复启动配置。这些修改只在当前进程生效。`At selection` 和 `At query` 提示记录命令当时的状态，常驻行会继续更新。

`73% used` 表示估算已用比例。窗口为 100,000 tokens、预留输出 8,000、安全余量 2,000 时，有效输入上限为 90,000。已提交内容估算为 66,000 时，就会看到上面的读数。草稿、排队输入和正在生成的内容尚未计入。自动压缩另有触发条件，可用 `/context` 查看实际阈值。

`at limit` 和 `over limit` 分别表示达到或超过有效上限。`limit unset` 表示未配置窗口，`unknown` 表示估算未知，`Ctx unavailable` 表示暂时无法读取。宽度不足时优先保留当前操作和上限警告。任务区放不下时，若还有空间会显示模型报告的任务摘要。

交互模式中，输入 `/status` 查看当前模型、工作模式、活动操作和下一次操作的推理设置。用 `Thread` 一行的完整 ID 可以执行 `/resume <thread-id>`。上下文显示已提交窗口的本地估算和预算，详情见 `/context`。要排查最近请求的缓存变化，用 `/cache`。

输入 `/usage` 查看当前线程已保存的 token 用量。普通采样、成功压缩和失败压缩分开统计，推理用量已含在输出中。失败压缩没有用量记录时仅显示次数。即使回合后来失败，已保存的采样仍会计入。压缩后累计值保留，恢复同一线程时接着统计。新分支继承上下文，只统计分支创建后的用量。

两个命令都不带参数，运行中也能查看。提交完整命令会清空输入框。如果从 `/sta` 或 `/usa` 直接按 Enter 接受对应候选，关闭面板后会保留前缀和光标位置。

每次打开只读取一次本地快照，关闭重开即可刷新。用 `Tab`、`Shift+Tab` 或左右键切页，上下键或 `PageUp`、`PageDown` 滚动。按 `Esc` 只关闭面板，按 `Ctrl+C` 还会请求停止此刻仍在运行的回合或手动压缩。同名技能可用 `$status` 或 `$usage` 调用。

缓存读取比例按累计输入计算。缺少缓存写入量时，比例显示为不可用。面板不估算费用或账户配额。详见[面板交互](../openspec/specs/tui/session-status/spec.md)和[计量规则](../openspec/specs/runtime/session-status/spec.md)。

需要在特定事件执行本地脚本时，先阅读 [Hooks 配置与信任范围](hooks.md)。

## 查看项目指令来源

在交互聊天中输入完整的 `/context` 并按 Enter。用 `PgDn` 翻到预算和缓存摘要后的 **Project instructions**。长清单可用 `End` 直达末项，`PgUp` 向前翻页，`Esc` 返回聊天。首屏放不下分组时，常规宽度的页脚会提示向下查看。

```text
Project instructions · frozen for this process
Paths relative to project root
2 files · truncated by byte limit
  1. "AGENTS.md"
  2. "services/支付/CLAUDE.md"
```

路径从项目根算起，编号按从根目录到启动目录的实际注入顺序排列。同一目录优先使用 `AGENTS.md`，缺失时才使用 `CLAUDE.md`。没有项目边界时只看启动目录。窄屏下以 `|` 标明路径续行。

启动目录的祖先是符号链接时，清单按实际项目根显示路径。若启动目录本身是符号链接，请从实际目录启动。Hook 配置会独立检查路径，遇到 `hook_config_invalid` 时也可先从实际目录重新启动。

`complete` 表示全部入选，`none loaded` 表示未发现指令。`truncated by byte limit` 表示项目指令的 32 KiB 总预算舍弃了部分正文或后续文件，即使显示 0 份也可能发生。提示针对整个快照，不能据此判断哪份文件被截断或模型上下文是否已满。面板只列来源，不展开正文。

正式进入聊天时，首次成功加载的清单会固定下来。浏览启动选择器不会提前加载。修改文件后，在同一进程中重新打开面板、新建会话、创建分支、恢复或压缩都沿用原快照。要加载新规则，请从预期目录重新启动 EasyCode。新进程恢复旧会话也以本次启动目录为准。

清单表示本地选入的指令，不能证明模型已遵从。恢复会话时，有效历史或摘要中可能保留旧回答的信息。查看清单不会把指令写入会话，但普通对话会将入选内容发送给配置的服务，模型可能在回答或推理中复述它们。请勿在项目指令里放入密钥。
