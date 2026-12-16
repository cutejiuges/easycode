## Why

多轮工具调用、压缩或恢复后，用户需要知道当前线程、正在生效的设置以及这个线程保存了多少 token 用量。`/context` 提供普通请求的窗口估算，`/cache` 展示当前进程的近期观测。两家 Provider 已有可核验的采样和压缩记录，P5 可以直接用它们回答这些问题。

## What Changes

- 参考 Claude Code 的标签页交互，`/status` 和 `/usage` 分别打开同一只读面板的 Status 和 Usage 页。两者均可在运行中查看，每次打开只查一次。切页、滚动、缩放与关闭均在本地完成。
- 完整命令打开面板后清空。直接从前缀接受候选时保留接受前的原稿和光标。参数错误保留原稿。审批、问卷与 Hook 审查仍优先处理，结束后回到原页。
- Status 给出版本、线程及来源、已确认标题、Provider、受限模型标识、普通请求工作模式、活动阶段、捕获与后续推理设置。借鉴 Codex 对当前窗口与累计用量的区分，窗口只展示已提交普通上下文的本地估算和预算。
- Usage 仅统计本线程已保存的普通采样、成功压缩和有用量的失败压缩，另列无用量证据的失败次数。展示五项归一化指标，缓存写入量缺失时保留未知并隐藏确定比例。压缩不清零普通采样，恢复延续本线程计数，分支剔除所有祖先。
- 复用现有输入控制、提交和原生证据校验。查询只读内存，不探测服务，不改变模型输入、缓存策略、操作、权限或日志。
- 保留 `/context`、`/cache` 和非交互入口的既有语义。两个新名称只在交互聊天占用裸 slash，同名 Skill 可用美元前缀调用。
- 本次不提供订阅配额、单价、金额、跨线程统计、外部遥测、配置编辑或自动刷新。

## Capabilities

### New Capabilities

- `runtime/session-status` 定义单次只读状态查询、线程用量的聚合、发布、故障隔离与恢复。
- `tui/session-status` 定义两个命令、双页布局、忙时与窄屏交互、草稿和焦点保护。

### Modified Capabilities

- `tui/input-completion` 增加两个交互专属内置候选，明确精确命中时的高亮、接受候选与原稿恢复，以及同名技能、参数、文件引用和历史意图的分派规则。

## Impact

- 影响 `internal/domain` 的有界计量、`internal/protocol` 的进程内查询、`internal/runtime` 的提交投影与控制循环、`internal/app` 的恢复装配和 `internal/tui` 的输入及面板。
- 保持 Provider wire、native history、Session JSONL、checkpoint、Catalog、外部 stream-json v1 和配置格式不变。无需迁移、新依赖、文件读取权限或后台任务。
- 实施时补足关键回归与双 Provider 续写验证，更新 README、架构、能力清单、路线图和踩坑记录。
