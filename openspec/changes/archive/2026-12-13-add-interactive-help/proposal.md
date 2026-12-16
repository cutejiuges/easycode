## Why

完整交互会话已有 14 个内置命令拼写，用户还可以调用本地及插件 Skill。用户需要在终端里查到可用入口、同名技能的实际写法，以及当前 Esc 会关闭面板、取回输入还是停止任务。

## What Changes

- 新增交互式无参 `/help`。General、Commands、Skills 三页只读，支持翻页、滚动、窄屏和无色显示。普通活动回合中可立即查看，不占用输入队列。
- 提交时以可见的选中候选为准。成功打开后清空本次命令，包括选中 help 前的 `/hel` 前缀，关闭后可直接继续输入。校验失败保留原稿、光标和历史浏览位置。`/rewind` 回填仍按原首词意图处理。
- 可编辑空稿单按 ASCII `?` 打开快捷键速查。继续输入时收起并正常处理首字符。不可显示时不截获问号，正文、多字符事件和显式粘贴照常编辑。
- 帮助与补全共用当前会话目录，按实际宿主能力显示命令。帮助和 `/skills` 中可显式调用的技能名称与实际填入一致。
- **BREAKING** 交互聊天的裸 `/help` 改由内置命令占用，同名技能用 `$help` 调用。空稿单键问号在速查可用时改变用途，用户仍可显式粘贴以问号开头的文本。
- 问卷、Hook 信任和审批始终优先。Esc 只关闭当前帮助界面，Ctrl+C 按当前焦点和活动状态处理。浏览不改变主线回看位置，不触发历史正文补读。

## Capabilities

### New Capabilities

- `tui/interactive-help` 定义帮助内容、页面导航、速查、焦点优先级和本地只读边界。

### Modified Capabilities

- `tui/input-completion` 明确 help 候选的接受、同名技能、参数与文件处理、成功清空和失败恢复。
- `tui/basic-chat` 明确问号单键与字面输入的区别、提示可见性、控制键和共享行预算。

## Impact

- 业务改动限于 `internal/tui`。复用现有 Model、补全目录、输入布局和取消路径。验证复用 `internal/tui`、`internal/app` 的测试及本地 macOS PTY。同步 README、架构、能力清单、Roadmap 和相关踩坑记录。
- 不新增依赖、配置、命令执行通道或宿主接口。帮助不读取 Skill 正文，不触发 Hook、文件搜索、权限请求或模型调用。Provider、Runtime、Session、稳定缓存、一次性 headless 和 stream-json 的契约保持原样。
