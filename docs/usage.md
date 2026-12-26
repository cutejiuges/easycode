# 使用 EasyCode

首次使用请先按[快速开始](../README.md#快速开始)构建程序。下文的命令假设 `easycode` 已在当前终端的 `PATH` 中。

## 连接模型服务

默认配置文件为 `~/.config/easycode/config.json`。只用一个目标时，复制[示例](../config.example.json)后，把 `model` 改成服务可用的模型名。可在权限为 `0600` 的本机文件中填写 `api_key`，也可以通过 `EASYCODE_API_KEY` 提供。非空的 `EASYCODE_PROVIDER`、`EASYCODE_BASE_URL`、`EASYCODE_API_KEY` 和 `EASYCODE_MODEL` 会逐项覆盖单目标文件中的值。没有默认文件时也可直接用这四项启动。

`provider` 可选 `openai`（OpenAI Responses）或 `anthropic`（Anthropic Messages）。`base_url` 填写最终 API 路径前缀，例如 `https://api.openai.com/v1`。地址不得含用户信息、查询或片段，即使末尾只有 `?` 或 `#` 也会被拒绝。路径中的 `%3F` 和 `%23` 仍按路径数据处理。HTTP SSE 请求不会自动跟随重定向，使用网关时请直接填写跳转后的服务前缀。仅提供 Chat Completions 的服务暂不支持。其他配置文件可用 `--config PATH` 指定。[配置参考](../openspec/specs/config/json-file/spec.md)

连接 OpenAI 兼容服务时，`response.completed` 中的 `response.status` 可以省略，提供时必须为 `"completed"`。`response.error` 和 `response.incomplete_details` 各自只能省略或为 `null`。如果完成事件与这些字段冲突，EasyCode 会报告 `stream_protocol_error`，即使已经显示修改草稿，也不会提交本次响应或发起工具审批。

### 配置多个目标

如果常用多个服务，可以把下面的 JSON 单独保存为 `~/.config/easycode/profiles.json`。也可以用它替换默认文件的全部内容。不要保留顶层的单目标字段。示例中的域名和模型名用于演示，请用实际支持相应协议和设置的服务替换。

```json
{
  "default_profile": "daily",
  "profiles": {
    "daily": {
      "provider": "openai",
      "base_url": "https://gateway.example/team-a/v1",
      "model": "Coding-Pro",
      "api_key_env": "EASYCODE_KEY_DAILY",
      "openai_reasoning_effort": "high",
      "openai_prompt_cache_key": "thread",
      "context_window_tokens": 128000,
      "max_output_tokens": 8192,
      "reserved_output_tokens": 8192
    },
    "review": {
      "provider": "openai",
      "base_url": "https://gateway.example/team-b/v1",
      "model": "Coding-Pro",
      "api_key_env": "EASYCODE_KEY_REVIEW",
      "openai_reasoning_effort": "low"
    },
    "messages": {
      "provider": "anthropic",
      "base_url": "https://other.example/v1",
      "model": "Review-Pro",
      "api_key_env": "EASYCODE_KEY_MESSAGES",
      "anthropic_prompt_cache": "ephemeral_5m"
    }
  }
}
```

只使用自己信任的配置文件。即使文件只存环境变量名，其中的地址也决定了密钥发送到哪里。所有命名配置文件都须限制为仅本人可访问。通过自己的密钥管理方式把 `EASYCODE_KEY_DAILY` 提供给当前终端后，可先检查并启动 `daily`。准备使用其他项时，也要在启动程序前提供相应变量。

```bash
config="$HOME/.config/easycode/profiles.json"
chmod 600 "$config"
easycode doctor --config "$config" --profile daily
easycode --config "$config" --profile daily
```

- `--config` 只指定文件。启动、`resume`、`doctor` 和 `provider probe` 都按 `--profile NAME`、非空白的 `EASYCODE_PROFILE`、文件内 `default_profile` 的顺序取第一项选择。选错就报错。只有一个命名项也要明确选择，可以把它设成默认项。切回单目标或纯环境启动时，先清除 `EASYCODE_PROFILE`。
- `profiles` 可包含 1–64 项。名称以英文字母开头，只用英文字母、数字、下划线和短横线，最多 64 个字符。大小写有别，不自动去掉前后空格。小写 `current` 留给查询命令。声明的默认项必须存在。
- 每项都要有 `provider`、`base_url`、`model`，并在 `api_key` 与 `api_key_env` 中二选一。引用名须以 `EASYCODE_KEY_` 开头，后接 1–64 个大写英文字母、数字或下划线。只在准备选中项时读取其引用值。缺失或去掉首尾空白后为空就报错。命名项不使用单目标的四个环境变量，也不继承其他项的设置。
- 示例中的 `daily` 同时启用了推理和上下文窗口，因此显式设置输出上限，预留量至少覆盖该上限。`review` 没有设置窗口。启动时一次读取整个文件，未选项的字段类型或独立预算约束有错也会阻止启动。已准备的地址、凭据和策略保持不变。修改文件或终端环境后，请重新启动。

## 离线检查配置

运行 `easycode doctor` 检查默认配置，或用 `easycode doctor --config ./config.json` 指定一个文件。命名配置可加 `--profile NAME`。两项各接受一次，支持空格或等号形式。以短横线开头的文件名请写作 `./-name` 或使用等号形式。单独运行 `easycode doctor --help` 查看用法。

下面是只有环境变量、未设置窗口时的部分输出。报告只显示字段来源、验证状态、策略和预算，不显示路径、实际模型名、URL 或密钥。

```text
Configuration    default file missing
Selection        selected (single target)
Provider         openai / responses (environment)
Base URL         configured (environment)
API key          present (environment)
Model            configured (environment)
```

`environment override` 表示非空环境变量覆盖了已有单目标文件值。命名项只显示选择来源和密钥来源类别，例如 `command line` 和 `dedicated environment reference`，不回显配置名或变量名。失败时 stdout 保留已确认的部分，`not checked` 表示尚未检查，stderr 给出首个错误和修复建议。退出码 0 表示本地配置通过，1 表示检查或输出失败，2 表示用法错误。平台部分只列构建支持，可选功能缺失不会使有效配置失败。检查不验证鉴权、连通性、模型可用性或实际执行权限，不启动聊天、Hook 或工具，不写入文件。

## 在线验证基础文本生成

`doctor` 通过后，如果还想确认服务能否生成文本，可以主动运行 `easycode provider probe`。**探测会联网，向配置的模型至多发起一次最小生成请求，可能产生费用。** 命令无需交互确认，不读 stdin。仅查看说明可运行 `easycode provider --help` 或 `easycode provider probe --help`。

默认读取 `~/.config/easycode/config.json`。若离线检查用了其他文件或命名项，探测时请再次指定相同路径和选择。`--config` 和 `--profile` 各接受一次，支持空格或等号形式。使用上面的命名示例时，请先确认实际目标和费用，再执行下面的探测命令。

```bash
config="$HOME/.config/easycode/profiles.json"
easycode doctor --config "$config" --profile daily
easycode provider probe --config "$config" --profile daily
```

第一次连接前，stderr 会说明所选协议、配置来源和实际输出限额。探测沿用生成这条提示时确定的目标。单目标的四个非空环境变量仍逐项生效。`supplied by environment` 表示补充文件缺失值，`overridden by environment` 表示替换已有值。命名配置只使用选中项。遇到 HTTP 401 或 WebSocket 升级鉴权失败，请按提示检查该项的内联密钥或专用引用值。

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

`--profile NAME` 也可写作 `--profile=NAME`，每次启动最多指定一次。重复、空白或非法名称属于用法错误，退出码为 2。名称合法但选定文件中找不到对应项属于配置错误，退出码为 1。子命令接收自己的选项，例如 `easycode resume --profile review`。`sessions list` 无需配置，不接受 `--profile`。

配置加载先检查整个文件的结构，再检查独立约束和权限，随后选择命名项或合并单目标环境变量。依次检查 `provider`、`base_url`、`api_key`、`model` 及依赖 Provider 的策略。协议和地址通过后才查询选中的专用密钥变量。`doctor` 和正常启动执行相同检查。将 `anthropic_thinking.budget_tokens` 写成字符串会报 `structure failed`，为 `enabled` 设置过低的整数预算会报 `constraints failed`，并提示检查该预算。

```bash
easycode
easycode --print "概述这个项目"
easycode sessions list
easycode resume
```

### 查找更早的会话

运行 `easycode resume`，或在空闲的聊天里输入 `/resume`。直接输入关键词即可查找当前目录创建的所有已索引会话，包括分支。按 Ctrl+A 切换到全部目录，按 Ctrl+R 重新扫描。选择器按最近更新时间排序，重名时可用 Tab 查看完整线程 ID 与目录。上下键逐条选择，PageUp 和 PageDown 按屏翻动，Ctrl+V 打开只读预览。按 Esc 先关闭预览或详情，再清空搜索，最后退出。清空搜索后，原线程仍在结果中就会保持选中。

按 Enter 恢复所选线程。两个选择器、完整 ID 直达及 `--continue` 都要求 Provider、wire、模型和服务匹配。其他服务的会话仍可只读预览。启动时若选中其他目录的会话，确认页默认返回列表。按 Tab 选择继续，再按 Enter 确认，恢复后使用当前工作目录和指令。聊天内会排除当前线程，只能切换到同目录会话。知道完整线程 ID 时可直接用 `/resume <thread-id>` 或 `easycode --resume <thread-id>`。

**服务按有效 API 前缀匹配。** 路径中的差异也算在内，例如上面的 `daily` 和 `review` 指向不同服务。配置改名、同址轮换密钥或仅改变末尾的普通斜杠不影响匹配。同一前缀背后的不同账号或租户无法识别，继续对话前请自行确认凭据的归属。旧开发版中缺少服务标识的日志无法恢复，原文件保留，不自动迁移。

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

`--print`、`--json` 和 `--json --input-format stream-json` 都在启动时选择配置。例如默认文件中有 `review` 时，可运行 `easycode --profile review --print "检查这个项目的测试入口"`。非交互模式不执行 `/model` 命令，不能授权转移历史。

在 macOS 和 Linux 上，单次命令等待管道读写或套接字输出时，可用 SIGINT 或 SIGTERM 中断。正常慢读会继续等待。若必需的管道读写方向错误，或 macOS 上必需的数据端副本或唤醒读端的描述符达到 1024，命令会在启动会话前报错。取消可能只交付部分内容，请同时检查退出码和 JSONL 终态。输出或清理失败时退出码为 `1`，已提交的回合仍可恢复。请分开接收 stdout 和 stderr，合并到同一管道、套接字端点或普通文件时，已选中 `--json` 或 `--print` 的命令会抑制诊断，包括后续的参数解析错误。

一次性命令的参数或提示词用法错误通常返回 2，按隔离规则抑制诊断时也返回 2。独立 stderr 无法准备或写入时返回 1，不改用 stdout。成功请求无需诊断时不受影响。在 macOS 和 Linux 上，帮助、用法、`doctor` 和 `provider probe` 的本地输出遇到断管、套接字断开，或写入受阻时收到 SIGINT、SIGTERM，都会在无法交付时返回 1。

## 交互与帮助

交互模式中，输入 `/` 浏览命令，输入 `@` 引用工作区文件。用 `/rename` 为会话命名，用 `/resume` 切换会话。会话预览只读取日志。即使回合已经结束，压缩后的激活检查等工作尚未收尾时，预览仍会标记未完成。正式恢复才会处理这些记录，取消切换后请留意目标会话已保留修改或写入状态不明的提示。

输入框为空且显示快捷键提示时，单按半角 `?` 打开快捷键速查。再按 `?` 或 Esc 收起，也可以直接开始打字。想以 `?` 开头，可在支持 bracketed paste 的终端粘贴，或先输入后面的文字，再移到行首补上问号。

输入或选中 `/help`，按 Enter 打开只读帮助。该命令不接受参数，打开成功后清空输入框，失败时保留原稿。同名技能用 `$help` 调用。在帮助页用 Tab、Shift+Tab 或左右键切换 General、Commands 和 Skills，用上下键浏览。页内 Enter 不执行命令。

查看帮助或速查时，Esc 只关闭当前界面。Ctrl+C 会停止正在进行的回合或手动压缩。空闲时，Ctrl+C 在完整帮助页只关闭该页，在速查中会退出程序。

## 查看生成中的修改草稿

在交互聊天中，模型用 Anthropic `Edit` 或 OpenAI `apply_patch` 修改已有文件时，输入框上方可能出现这样的预览。

```text
  Patch · Draft 1 · Generating · 54 B · main.go
    - old
    + new
```

`Draft 1` 标识本次模型响应中的一份草稿。多份草稿交错到达时，只显示最近更新的一份，即使路径相同也各有编号。字节数只计算该调用已收到的参数。`-` 和 `+` 表示模型拟删除和新增的片段。行首的 `…` 表示和上一行之间有间隔，行尾的 `…` 或 `… excerpt` 表示只展示了部分内容。

`Waiting for response to finish` 表示这一项已收齐，仍在等完整响应。草稿阶段不会读取目标文件或请求批准。参数无法可靠展示时，路径和片段会撤下。服务集中发送参数时，可能只看到等待提示，或直接进入后续检查。

你可以继续编辑输入。回看历史、打开面板或窗口空间不足时，预览会缩短或隐藏。停止当前回合会立即撤下草稿。需要审批时，请核对正式界面的目标与完整差异，前置 Hook 可能改写路径和内容。用 `/changes` 确认执行结果，用 `/diff` 查看工作区现状。草稿不会进入历史、恢复界面或非交互输出。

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

## 在聊天中选择模型

输入 `/model current` 或 `/status` 核对当前配置、选择来源和推理设置。正在执行的操作与下一次操作可能使用不同的 effort。单目标启动也可以查询。需要调用名为 `model` 的技能时，请用 `$model`。

空闲时，用 `/model` 浏览启动时载入的[命名配置](#配置多个目标)。用 ↑/↓ 选择，PgUp/PgDn 翻页，Enter 查看。列表标注当前项和文件默认项，展示的是本地声明，尚未检查其他项的地址或密钥。输入 `/model review` 可直接查看 `review` 的确认页。浏览和退出不会请求模型、停止后台工作或改写配置。

确认前请核对当前项和目标项的名称、服务来源及短标识。同一主机的不同 API 前缀也有各自的标识，界面不显示完整路径。目标页列出本次准备好的模型、启动 effort、窗口和传输方式。默认选中 `Cancel`。内容超过一屏时用 ↓ 或 PgDn 读完，再按 Tab 选操作、Enter 确认。按 Esc 退出。窗口太小时先放大，重新核对并选择。

- **只换模型或服务** 选择 `Start new session`。沿用当前工作区和项目指令，创建空白会话，不复制旧对话。以 Default 模式和目标的初始 effort 启动，临时授权、任务清单、用量和草稿不带入。可以从 Responses 切到 Messages，也可以反向切换。
- **需要保留对话** 仅当当前会话在本目录创建、有已提交输入，且目标与当前项协议和模型完全相同、服务不同时，才可单独申请[携带历史](#授权跨服务分支)。同协议只换模型时可以新建空白会话。
- **跨协议继续** 从 Responses 切换到 Messages 或反向切换时，在原目录、有真实输入的空闲会话中选择 `Continue with a summary`。两端即使使用同一个网关也需要[单独授权](#跨协议使用摘要)。

选择新建、审阅完整历史或准备摘要时，程序可能停止原会话中的后台工作并保存结果。此后即使取消，也不会重启已停止的工作。切换成功后，`/new`、`/clear`、`/branch`、`/rewind`、`/resume` 都使用已激活的目标。`/effort reset` 恢复该目标的初始值。重启仍按启动优先级选择，文件默认项不变。

### 授权跨服务分支

例如从 `daily` 打开 `/model review`，选择 `Review history transfer`。程序在本地核对最新已提交历史，并显示原线程、提交序号、目标服务和新分支 ID。授权页默认选中 `Cancel`。完整阅读说明后，按 Tab 选中 `Authorize and create branch`，再按 Enter 才会授权本次创建。返回改选或中途退出后需重新审阅。

**请先确认目标可以接收这些内容。** 分支在本地保存完整的已提交前缀。创建过程不向模型发送请求。此后对话或手动、自动压缩可能向目标发送当前有效窗口，包括用户和助手消息、文件内容、工具结果、已交付的 Hook 反馈、任务进度、摘要、签名及不透明推理数据。首次请求可能就是自动压缩。服务也可能拒绝这些历史，程序不会自动换回原服务重试。

原线程继续绑定原服务。新分支可以恢复，也可能被 `--continue` 选中。后续普通分支仍绑定目标服务，不继承源工具权限。要再把新增对话带回原服务或转给第三个服务，须重新授权。

### 跨协议使用摘要

从 `/model` 选中另一协议的配置，核对两端的名称、模型、协议和服务标识。选择 `Continue with a summary` 后，程序先在本地检查原会话。

1. 已保存的压缩摘要若覆盖最新对话，且能唯一确定最终文本，就直接审阅它。压缩后另行追加的检查上下文留在原会话。无法辨认最终文本时会停止。
2. 需要生成时，先阅读费用提示，按 Tab 选择 `Generate summary`，再按 Enter。此操作会使用原配置，可能调用已批准的手动压缩检查并产生费用。若提示需要信任，请先返回原会话，在 `/hooks` 里审查相关检查。生成不会替换原来的对话窗口。
3. 阅读将保存的**全部原文**。正文可能复述代码或敏感信息。`|` 标记原始行，`:` 标记折行，控制字符以转义显示。使用方向键或 PgDn 逐页查看，调整终端大小后需重新阅读。两次确认均默认取消。读完后按 Tab 选中 `Authorize and create branch`，等选中项显示后再按 Enter。
4. 新分支只保存审阅过的摘要作为历史参考，使用目标设置和 Default 模式。按 Ctrl+O 查看导入的正文。目标在收到下一次真实输入后，才可能收到摘要、当前工作区的项目指令、工具目录和获准的新上下文。未配置窗口时，程序无法确认目标服务的实际容量。

按 Esc 或 Ctrl+C 可取消并等待清理。已经发生的费用和已停止的后台工作不会撤销，放弃的生成结果不会自动找回。原会话保留自己的文件与工具记录、私有推理、任务、权限、缓存和用量。新分支发布后即使没有进入也会保留，可用目标配置和完整线程 ID 恢复。若提示发布状态不确定，请保留提示中的 ID。

### 返回原会话

按 Ctrl+G 查看返回指引。不同配置之间请回到原目录，用原配置重新启动。若曾显式指定文件，请把提示中的 `--config <PATH>` 换成原文件路径。比如从上面的 `daily` 切到 `review` 后，回到原线程可使用下列命令。先把 `THREAD_ID` 换成原线程完整 ID。

```bash
easycode --config "$HOME/.config/easycode/profiles.json" --profile daily --resume THREAD_ID
```

若用的是默认文件，省略 `--config` 及路径即可。已经保存但取消进入的新会话或分支仍然存在，恢复它时用**目标**配置和新线程 ID。若提示保存状态不确定，先保留显示的目标线程 ID，使用 `easycode sessions list --all` 核对。

## 在当前工作区开始新会话

空闲时输入 `/clear` 或 `/new`，可以直接开始另一项任务。也可以输入 `/clear 排查 @parser 缓存`，把命令后的文字作为标题。标题中的 `@` 按普通文字处理。与命令同名的技能用 `$clear`、`$new` 调用。

新会话使用当前目录、工作区文件和已激活的模型配置，从 Default 模式开始。聊天记录、任务、用量、临时推理设置和授权各自独立。新建本身不会向模型发送消息。同目录的原会话仍可用 `/resume <原线程 ID>` 打开。按 Ctrl+G 查看完整返回命令，按 Esc 收起。若原会话来自其他目录，请按[返回指引](#返回原会话)用原配置恢复。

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

输入 `/usage` 查看当前线程已保存的 token 用量。普通采样、成功压缩、失败压缩和分支摘要生成（`Fork summaries`）分开统计，推理用量已含在输出中。失败压缩和分支摘要没有用量证据时单列次数，不能据此判断是否收费。即使放弃创建分支，已记录的生成用量仍归原线程。即使回合后来失败，已保存的采样仍会计入。压缩后累计值保留，恢复同一线程时接着统计。新分支继承上下文，只统计分支创建后的用量。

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
