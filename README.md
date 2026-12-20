# EasyCode

EasyCode 是一个本地运行的终端编程助手。它能读取和搜索工作区、在批准后修改文件，并恢复本地会话。使用自己的 API 地址、密钥和模型即可启动。

## 快速开始

安装 Go 1.24+、Git 和 Make，然后构建 EasyCode。

```bash
git clone https://github.com/cutejiuges/easycode.git
cd easycode
make
export PATH="$PWD/bin:$PATH"
```

创建本地配置，再填入 `base_url`、`api_key` 和 `model`。[配置样例](config.example.json)

```bash
mkdir -p ~/.config/easycode
cp -i config.example.json ~/.config/easycode/config.json
chmod 600 ~/.config/easycode/config.json
```

`provider` 可选 `openai`（OpenAI Responses）或 `anthropic`（Anthropic Messages）。`base_url` 填写最终 API 路径前缀，例如 `https://api.openai.com/v1`。HTTP SSE 请求不会自动跟随重定向，使用网关时请直接填写跳转后的服务前缀。仅提供 Chat Completions 的服务暂不支持。其他配置文件可用 `--config PATH` 指定。[配置参考](openspec/specs/config/json-file/spec.md)

在要处理的项目目录中运行 `easycode`。

```bash
easycode
easycode --print "概述这个项目"
easycode sessions list
easycode resume
```

单次调用用 `--print` 只取最终文本，用 `--json` 逐行读取事件。无位置参数或显式传 `-` 时从 stdin 读取。已有提示词时，管道输入会追加到提示词末尾。合并后须为有效 UTF-8，最多 4 MiB。

在 macOS 和 Linux 上，即使管道对端保持打开且停止读写，SIGINT 或 SIGTERM 也能解除单次命令的等待。正常慢读会继续等待。若必需的管道读写方向错误，或 macOS 上管道副本或唤醒读端的描述符达到 1024，命令会在启动会话前报错。取消可能只交付部分内容，请同时检查退出码和 JSONL 终态。输出或清理失败时退出码为 `1`，已提交的回合仍可恢复。请分开接收 stdout 和 stderr，合并到同一管道或普通文件时会抑制单次命令的诊断。

交互模式中，输入 `/` 浏览命令，输入 `@` 引用工作区文件。用 `/rename` 为会话命名，用 `/resume` 切换会话。会话预览只读取日志。即使回合已经结束，压缩后的激活检查等工作尚未收尾时，预览仍会标记未完成。正式恢复才会处理这些记录，取消切换后请留意目标会话已保留修改或写入状态不明的提示。

输入框为空且显示快捷键提示时，单按半角 `?` 打开快捷键速查。再按 `?` 或 Esc 收起，也可以直接开始打字。想以 `?` 开头，可在支持 bracketed paste 的终端粘贴，或先输入后面的文字，再移到行首补上问号。

输入或选中 `/help`，按 Enter 打开只读帮助。该命令不接受参数，打开成功后清空输入框，失败时保留原稿。同名技能用 `$help` 调用。在帮助页用 Tab、Shift+Tab 或左右键切换 General、Commands 和 Skills，用上下键浏览。页内 Enter 不执行命令。

查看帮助或速查时，Esc 只关闭当前界面。Ctrl+C 会停止正在进行的回合或手动压缩。空闲时，Ctrl+C 在完整帮助页只关闭该页，在速查中会退出程序。

### 在当前工作区开始新会话

空闲时输入 `/clear` 或 `/new`，可以直接开始另一项任务。也可以输入 `/clear 排查 @parser 缓存`，把命令后的文字作为标题。标题中的 `@` 按普通文字处理。与命令同名的技能用 `$clear`、`$new` 调用。

新会话使用当前目录、工作区文件、模型和启动配置，从 Default 模式开始。聊天记录、任务、用量、临时推理设置和授权各自独立。新建本身不会向模型发送消息。原会话仍可用 `/resume <原线程 ID>` 打开。按 Ctrl+G 查看完整返回命令，按 Esc 收起。若原会话来自其他目录，详情会提示回到原目录，用兼容配置运行 `easycode --resume <原线程 ID>`。

准备期间可按 Esc 或 Ctrl+C 取消切换。**新会话连同标题一起保存，即使还没发消息。** 如果取消时已经保存，界面会给出新线程 ID。它仍可在会话列表中找到，也可能成为 `--continue` 选中的最近会话。界面开始关闭原会话后，切换已被接受。若提示保存状态不确定，请保留显示的线程 ID，以便核对。[新会话规格](openspec/specs/session/fresh-session/spec.md)

### 从已有对话创建分支

在已有对话的空闲会话中，输入 `/branch [标题]` 或 `/fork [标题]` 从当前已提交历史创建分支。成功后进入分支，界面给出返回源线程的 `/resume <thread-id>`。分支沿用当前工作区和模型，各自保存后续对话及标题。可通过会话列表、选择器或 `easycode --resume <thread-id>` 恢复。工作区文件由两条对话共用，修改仍按当前线程的工具审批执行。 [会话分支规格](openspec/specs/session/branch/spec.md)

想修改前一轮的提示时，在空闲会话输入 `/rewind`。用上下键选择回合，按 Enter 查看范围，再选择 `Branch before this prompt` 确认。列表最多显示最近 200 个在当前线程内已结束并已提交初始输入的回合，切点前须已有提交输入。新分支从所选回合开始前继续，使用当前工作区文件，并将该回合的首条初始输入填入编辑框。修改文字后按 Enter 提交。原样发送时，按 Enter 打开确认，再选择 `Send unchanged`。草稿只在这次进入分支时回填，原对话可通过界面给出的 `/resume <thread-id>` 继续。

### 先规划再实施

在空闲会话中输入 `/plan` 或按 `Shift+Tab` 进入只读 Plan Mode。模型可以读取和搜索工作区、查看已授权输出和技能、提问并维护任务进度。此时修改文件和执行命令的工具不可用。

模型给出完整方案后，可滚动审阅并选择 `Keep planning` 或 `Implement with normal approvals`。输入 `/plan review` 可重新打开当前有效方案。确认实施会在同一会话开启新的 `Default` 回合，即使首个请求前发生自动压缩，也会携带所审方案的完整原文。修改文件和执行命令仍各自经过普通审批。

也可以用 `/plan off` 或 `Shift+Tab` 回到 `Default`，自行发送实施指令。会话恢复从 `Default` 开始，先前方案可在转录或 `Ctrl+O` 中查阅。 [Plan Mode 规格](openspec/specs/tui/plan-mode/spec.md)

## 查看会话状态和用量

在交互模式中，输入 `/status` 查看当前模型、工作模式、活动操作和下一次操作的推理设置。用 `Thread` 一行的完整 ID 可以执行 `/resume <thread-id>`。上下文显示已提交窗口的本地估算和预算，详情见 `/context`。要排查最近请求的缓存变化，用 `/cache`。

输入 `/usage` 查看当前线程已保存的 token 用量。普通采样、成功压缩和失败压缩分开统计，推理用量已含在输出中。失败压缩没有用量记录时仅显示次数。即使回合后来失败，已保存的采样仍会计入。压缩后累计值保留，恢复同一线程时接着统计。新分支继承上下文，只统计分支创建后的用量。

两个命令都不带参数，运行中也能查看。提交完整命令会清空输入框。如果从 `/sta` 或 `/usa` 直接按 Enter 接受对应候选，关闭面板后会保留前缀和光标位置。

每次打开只读取一次本地快照，关闭重开即可刷新。用 `Tab`、`Shift+Tab` 或左右键切页，上下键或 `PageUp`、`PageDown` 滚动。按 `Esc` 只关闭面板，按 `Ctrl+C` 还会请求停止此刻仍在运行的回合或手动压缩。同名技能可用 `$status` 或 `$usage` 调用。

缓存读取比例按累计输入计算。缺少缓存写入量时，比例显示为不可用。面板不估算费用或账户配额。详见[面板交互](openspec/specs/tui/session-status/spec.md)和[计量规则](openspec/specs/runtime/session-status/spec.md)。

## 本地命令 Hooks

首次启用时，请先在 `/hooks` 审查命令、来源、读取范围、模型披露和触发条件。当前可在 macOS 执行本地 `command`，普通命令只能读取工作区且禁网。命令可以看到对应事件的输入，包括可能敏感的用户文本或文件参数。修改工作区脚本后请重新审查，声明指纹不跟踪脚本文件内容。

### 选择事件

| 事件 | `matcher` | 触发时机 |
| --- | --- | --- |
| `PreToolUse`、`PostToolUse`、`PostToolUseFailure` | 工具名 | 分别在普通审批前、成功后、已确定失败后运行。命令正常退出但返回非零码仍走成功分支 |
| `PermissionRequest` | 工具名 | 最终参数仍需审批时。信任 Hook 和批准工具是两次独立决定 |
| `UserPromptSubmit`、`Stop` | 省略该字段 | 用户输入交付前、准备正常结束回合时 |
| `PreCompact`、`PostCompact` | `manual`、`auto` | 摘要请求前、保存压缩结果后 |
| `SessionStart` | `startup`、`resume`、`compact` | 新会话、恢复或切换压缩窗口后 |
| `Notification` | `permission_prompt`、`question_prompt`、`idle_prompt` | 用户持续未操作，审批或问题等待约 6 秒，回合结束后空闲约 60 秒 |
| `SessionEnd` | `exit`、`shutdown`、`resume`、`branch`、`clear` | 当前交互实例退出或交接。`/clear` 和 `/new` 都匹配 `clear` |
| `Interrupt`、`StopFailure` | 前者 `interrupt`、`stop_turn`，后者 `provider_error`、`stream_error` | 接受中断，或模型故障导致本回合失败 |
| `PreModelRequest`、`PostModelRequest` | `sampling`、`compaction` | 采样或摘要的逻辑请求前后，不按流片段触发 |

工具名支持 `Edit` 或 `apply_patch`、`Write`、`Bash` 或 `exec_command`，可以用 `|` 连接，如 `Edit|Write`。其余需要匹配的事件每组选择一个值。所有需要匹配的事件也可以单独写 `*`，信任覆盖该声明的全部匹配范围。`Stop`、`UserPromptSubmit` 的组只写 `hooks`。

### 安装与审查

按用户、项目、本地插件的顺序加载。用户文件为 `~/.config/easycode/hooks.json`，项目文件为 `.easycode/hooks.json`。下面的例子在等待审批时检查能否读取事件输入。它只消耗 stdin，可以在 `/hooks` 查看最近一次运行状态。

```json
{
  "hooks": {
    "Notification": [{
      "matcher": "permission_prompt",
      "hooks": [{"id": "check-input", "type": "command", "command": "cat >/dev/null", "async": true}]
    }]
  }
}
```

也可在原生插件根目录的 `.easycode-plugin/plugin.json` 写入 `{"name":"local-checks","hooks":"./hooks/hooks.json"}`，将上述内容保存到插件根目录下的 `hooks/hooks.json`，用 `easycode --plugin-dir /path/to/local-checks` 启动。在 `/plugins` 打开该插件并按 `h` 可筛选它的声明。插件只贡献配置，命令不会自动进入插件目录。外部格式的导入仍仅支持技能。

- `/hooks` 中用方向键和 Enter 选择事件、匹配范围、声明。仅一条时直接进入详情，再按 Enter 查看最近运行。PgUp/PgDn 翻页，Esc 返回。配置错误卡会标明需修复的来源。
- 空闲时按 `v` 预审单条声明，Tab 选择后回车确认，Esc 取消且不改变状态。预审不运行命令。真实同步门禁首次触发时也可现场审查，默认拒绝。拒绝会保留到本实例重置。异步命令和表中最后四行的六种观察事件只能预审，错过的事件不会补跑。
- `r` 重置决定，`d` 停用或恢复该声明。恢复后需重新审查。大写 `R` 确认重载现有配置，插件只重读启动时绑定的声明文件。修改插件清单或技能请重启。重载失败保留旧快照，来源变化会清除相关审查、委托和停用状态。撤销或变更会丢弃关联的待交付反馈，已进入历史的内容仍保留。
- 仅对符合资格的用户级同步 `PermissionRequest`，信任后另按 `a` 委托或撤销文件审批。范围必须只含编辑或写入，用户文件须本人所有、无硬链接且没有项目或插件来源别名。受托命令只能使用系统只读资源与 stdin，无法读取工作区和用户脚本。每次允许只覆盖本次最终文件候选，不产生持续授权。项目和插件不能代批，执行命令始终逐次人审。

每份严格 JSON 文件最大 64 KiB、32 条命令，同一来源 `id` 唯一，合计最多 64 条声明。每个目标同一事件最多匹配 8 条。`command` 最大 8 KiB，`timeout` 是 1 至 30 的整数秒，默认 5 秒，`SessionEnd` 默认 1 秒。stdin 最大 512 KiB，stdout、stderr 各最多 16 KiB。

默认同步运行且 `feedback` 为 `none`。除 `SessionEnd` 禁止出现 `async` 字段外，均可用 `"async":true` 后台观察。后台命令不能阻断、改参或审批。`PreToolUse`、两种工具后置、`UserPromptSubmit`、`SessionStart` 可显式设 `"feedback":"model"` 并返回对应事件的 `hookSpecificOutput.additionalContext`。异步反馈只在合适的模型请求边界进入历史，不唤醒空闲会话。异步前置检查只看到最初的工具参数。同步 `Stop`、`PreCompact` 另有专用的模型反馈格式，详见[架构说明](docs/architecture/overall-architecture.md)。

### 压缩结果检查

将下面的声明合并到项目的 `.easycode/hooks.json` 或用户的 `~/.config/easycode/hooks.json`，空闲时在 `/hooks` 按大写 `R` 确认重载。运行 `/compact 保留 main.go 的变更`，在新窗口保存后审查并授权检查。示例用 macOS 的 `plutil` 读取完整 JSON 输入并提取 `compact_summary`，以退出状态报告摘要是否包含 `main.go`。

```json
{
  "hooks": {
    "PostCompact": [
      {
        "matcher": "manual",
        "hooks": [
          {
            "id": "check-summary",
            "type": "command",
            "command": "summary=$(/usr/bin/plutil -extract compact_summary raw -expect string -o - -- -) || exit 1; case \"$summary\" in *main.go*) exit 0 ;; *) exit 1 ;; esac"
          }
        ]
      }
    ]
  }
}
```

`manual` 匹配 `/compact`，`auto` 匹配已启用的阈值自动压缩，`*` 匹配两者。脚本通过 stdin 读取当前已保存的摘要。TUI 分别显示压缩和检查的结果，脚本输出会丢弃。检查失败、拒绝或取消时保留已保存的新窗口。非交互模式跳过匹配的后置检查并照常提交成功压缩。

### 会话上下文

`SessionStart` 的 matcher 支持 `startup`、`resume`、`compact` 和 `*`。在首条通过预检的普通对话中，新建根会话处理 `startup`，创建并进入分支或恢复已有线程处理 `resume`。手动和自动压缩都在新窗口保存、PostCompact 收口后处理 `compact`。

以下项目声明在交互终端获准后为模型提供一条工作区说明。stdin 的 `source` 可用于区分触发时机。要向模型提供正文，使用 `feedback: model` 并在成功退出时输出事件对应的 `additionalContext` 对象。

```json
{
  "hooks": {
    "SessionStart": [
      {
        "matcher": "*",
        "hooks": [
          {
            "id": "project-context",
            "type": "command",
            "command": "printf '%s' '{\"hookSpecificOutput\":{\"hookEventName\":\"SessionStart\",\"additionalContext\":\"Build and test with make verify.\"}}'",
            "feedback": "model"
          }
        ]
      }
    ]
  }
}
```

`Ctrl+O` 可以查看实际保存的上下文。`*` 的信任或拒绝适用于当前会话实例内该声明的后续匹配。已保存的正文可随有效历史进入后续请求或摘要。非交互模式跳过新命令执行，已保存的上下文随原生历史恢复。

### 提示词提交检查

`UserPromptSubmit` 在初始输入或同轮追加交付给模型前运行，也检查确认后实际提交的 Plan 实施正文。命令从 stdin 的 `prompt` 字段读取当前输入原文，包括用户在其中输入的敏感文本。信任适用于当前会话实例中的后续提交。

```json
{
  "hooks": {
    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "id": "check-submission",
            "type": "command",
            "command": "prompt=$(/usr/bin/plutil -extract prompt raw -expect string -o - -- -) || exit 1; case \"$prompt\" in *DRAFT_ONLY*) exit 2;; esac"
          }
        ]
      }
    ]
  }
}
```

该事件的配置组只含 `hooks`。正常退出 `0` 并返回空输出或 `{}` 时通过，退出 `2` 或在正常退出 `0` 时输出 `{"decision":"block"}` 可阻止该条输入。脚本失败也会返还输入，终端显示固定原因。按 `Ctrl+R` 可取回并编辑，空闲时可在 `/hooks` 中重置信任。非交互模式匹配同步检查时报告 `hook_trust_required`。 同步放行且显式开启模型反馈时，可用 `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"保留原始文件名"}}` 附加上下文，原始输入不变。

## 继续阅读

- [当前功能与平台支持](docs/roadmap/capability-status.md)
- [文档索引](docs/README.md)
- [路线图](docs/roadmap/product-roadmap.md)
- [贡献指南](AGENTS.md) · [许可证](LICENSE)
