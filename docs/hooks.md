# 本地命令 Hooks

首次启用时，请先在 `/hooks` 审查命令、来源、读取范围、模型披露和触发条件。当前可在 macOS 执行本地 `command`，普通命令只能读取工作区且禁网。命令可以看到对应事件的输入，包括可能敏感的用户文本或文件参数。修改工作区脚本后请重新审查，声明指纹不跟踪脚本文件内容。

## 选择事件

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
| `SubagentStart`、`SubagentStop` | `Explore`、`Review` | 子线程首输入已确认、完成凭据已保存 |

工具名支持 `Edit` 或 `apply_patch`、`Write`、`Bash` 或 `exec_command`，可以用 `|` 连接，如 `Edit|Write`。其余需要匹配的事件每组选择一个值。所有需要匹配的事件也可以单独写 `*`，信任覆盖该声明的全部匹配范围。`Stop`、`UserPromptSubmit` 的组只写 `hooks`。

## 安装与审查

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
- 空闲时按 `v` 预审单条声明，Tab 选择后回车确认，Esc 取消且不改变状态。预审不运行命令。真实同步门禁首次触发时也可现场审查，默认拒绝。拒绝会保留到本实例重置。异步命令和 `Notification`、`SessionEnd`、`Interrupt`、`StopFailure`、`PreModelRequest`、`PostModelRequest`、`SubagentStart`、`SubagentStop` 这八种观察事件只能预审，错过的事件不会补跑。
- `r` 重置决定，`d` 停用或恢复该声明。恢复后需重新审查。大写 `R` 确认重载现有配置，插件只重读启动时绑定的声明文件。修改插件清单或技能请重启。重载失败保留旧快照，来源变化会清除相关审查、委托和停用状态。撤销或变更会丢弃关联的待交付反馈，已进入历史的内容仍保留。
- 仅对符合资格的用户级同步 `PermissionRequest`，信任后另按 `a` 委托或撤销文件审批。范围必须只含编辑或写入，用户文件须本人所有、无硬链接且没有项目或插件来源别名。受托命令只能使用系统只读资源与 stdin，无法读取工作区和用户脚本。每次允许只覆盖本次最终文件候选，不产生持续授权。项目和插件不能代批，执行命令始终逐次人审。

每份严格 JSON 文件最大 64 KiB、32 条命令，同一来源 `id` 唯一，合计最多 64 条声明。每个目标同一事件最多匹配 8 条。`command` 最大 8 KiB，`timeout` 是 1 至 30 的整数秒，默认 5 秒，`SessionEnd` 默认 1 秒。stdin 最大 512 KiB，stdout、stderr 各最多 16 KiB。

默认同步运行且 `feedback` 为 `none`。除 `SessionEnd` 禁止出现 `async` 字段外，均可用 `"async":true` 后台观察。后台命令不能阻断、改参或审批。`PreToolUse`、两种工具后置、`UserPromptSubmit`、`SessionStart` 可显式设 `"feedback":"model"` 并返回对应事件的 `hookSpecificOutput.additionalContext`。异步反馈只在合适的模型请求边界进入历史，不唤醒空闲会话。异步前置检查只看到最初的工具参数。同步 `Stop`、`PreCompact` 另有专用的模型反馈格式，详见[架构说明](architecture/overall-architecture.md)。

## 观察只读子代理

按事件分别预审。每组只写一个 `matcher`，支持大小写精确的 `Explore`、`Review` 或 `*`。可同步或异步观察，不接受模型反馈，不能阻止委派或更改结果。每个事件最多匹配 8 项，共享一秒期限。非交互模式、平台不支持、未预审或已关闭启动权限时不会运行。

输入仅有 `hook_event_name`、`session_id`、`thread_id`、`turn_id`、`cwd`、`subagent_thread_id` 和 `subagent_type`。线程和回合指向直接父。停止时额外提供 `status`，取值为 `success`、`failed`、`timeout` 或 `cancelled`。不包含任务、路径列表、答案或推理。只创建线程没有启动观察，缺完成凭据没有停止观察。取消后仅保留已确认停止的清理机会，恢复不补发。子内部不执行普通 Hook。

在 Ctrl+O 中[只停止一项委派](usage.md#委派只读调查和审阅)不会触发父回合的 `Interrupt`，同伴和已启动的父回合后台 Hook 继续运行。转后台沿用原子线程和来源回合，不重复启动观察。交接回执和停止回执本身不触发 `SubagentStop`。若首输入前取消，没有启停观察。若终答已获接收并最终成功，停止观察仍报告 `success`。

## 压缩结果检查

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

## 会话上下文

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

## 提示词提交检查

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
