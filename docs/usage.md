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

## 单次调用与管道

提示词与命令重名时可直接使用 `easycode --print resume`，以选项开头时使用 `easycode --print -- --help`。用 `--print` 只取最终文本，用 `--json` 逐行读取事件。无位置参数或显式传 `-` 时从 stdin 读取。已有提示词时，管道输入会追加到提示词末尾。合并后须为有效 UTF-8，最多 4 MiB。

在 macOS 和 Linux 上，单次命令等待管道读写或套接字输出时，可用 SIGINT 或 SIGTERM 中断。正常慢读会继续等待。若必需的管道读写方向错误，或 macOS 上必需的数据端副本或唤醒读端的描述符达到 1024，命令会在启动会话前报错。取消可能只交付部分内容，请同时检查退出码和 JSONL 终态。输出或清理失败时退出码为 `1`，已提交的回合仍可恢复。请分开接收 stdout 和 stderr，合并到同一管道、套接字端点或普通文件时，已选中 `--json` 或 `--print` 的命令会抑制诊断，包括后续的参数解析错误。

一次性命令的参数或提示词用法错误通常返回 2，按隔离规则抑制诊断时也返回 2。独立 stderr 无法准备或写入时返回 1，不改用 stdout。成功请求无需诊断时不受影响。在 macOS 和 Linux 上，帮助、用法和 `doctor` 的本地输出遇到断管、套接字断开，或写入受阻时收到 SIGINT、SIGTERM，都会在无法交付时返回 1。

## 交互与帮助

交互模式中，输入 `/` 浏览命令，输入 `@` 引用工作区文件。用 `/rename` 为会话命名，用 `/resume` 切换会话。会话预览只读取日志。即使回合已经结束，压缩后的激活检查等工作尚未收尾时，预览仍会标记未完成。正式恢复才会处理这些记录，取消切换后请留意目标会话已保留修改或写入状态不明的提示。

输入框为空且显示快捷键提示时，单按半角 `?` 打开快捷键速查。再按 `?` 或 Esc 收起，也可以直接开始打字。想以 `?` 开头，可在支持 bracketed paste 的终端粘贴，或先输入后面的文字，再移到行首补上问号。

输入或选中 `/help`，按 Enter 打开只读帮助。该命令不接受参数，打开成功后清空输入框，失败时保留原稿。同名技能用 `$help` 调用。在帮助页用 Tab、Shift+Tab 或左右键切换 General、Commands 和 Skills，用上下键浏览。页内 Enter 不执行命令。

查看帮助或速查时，Esc 只关闭当前界面。Ctrl+C 会停止正在进行的回合或手动压缩。空闲时，Ctrl+C 在完整帮助页只关闭该页，在速查中会退出程序。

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

在## 交互与帮助

交互模式中，输入 `/status` 查看当前模型、工作模式、活动操作和下一次操作的推理设置。用 `Thread` 一行的完整 ID 可以执行 `/resume <thread-id>`。上下文显示已提交窗口的本地估算和预算，详情见 `/context`。要排查最近请求的缓存变化，用 `/cache`。

输入 `/usage` 查看当前线程已保存的 token 用量。普通采样、成功压缩和失败压缩分开统计，推理用量已含在输出中。失败压缩没有用量记录时仅显示次数。即使回合后来失败，已保存的采样仍会计入。压缩后累计值保留，恢复同一线程时接着统计。新分支继承上下文，只统计分支创建后的用量。

两个命令都不带参数，运行中也能查看。提交完整命令会清空输入框。如果从 `/sta` 或 `/usa` 直接按 Enter 接受对应候选，关闭面板后会保留前缀和光标位置。

每次打开只读取一次本地快照，关闭重开即可刷新。用 `Tab`、`Shift+Tab` 或左右键切页，上下键或 `PageUp`、`PageDown` 滚动。按 `Esc` 只关闭面板，按 `Ctrl+C` 还会请求停止此刻仍在运行的回合或手动压缩。同名技能可用 `$status` 或 `$usage` 调用。

缓存读取比例按累计输入计算。缺少缓存写入量时，比例显示为不可用。面板不估算费用或账户配额。详见[面板交互](../openspec/specs/tui/session-status/spec.md)和[计量规则](../openspec/specs/runtime/session-status/spec.md)。

需要在特定事件执行本地脚本时，先阅读 [Hooks 配置与信任范围](hooks.md)。
