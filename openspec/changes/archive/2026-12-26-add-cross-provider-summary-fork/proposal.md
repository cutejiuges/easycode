## Why

[F09](../../../../docs/roadmap/feature-development-plan.md#f09-跨-provider-摘要分支) 要让用户能把当前工作交给另一家模型继续，自己决定披露哪些历史。F08 已能辨认并冻结命名目标，但跨协议只能新建空白会话，现有原生分支会复制整段历史，直接用 `/compact` 准备交接又会改变源会话的有效窗口。

## What Changes

- 空闲时在 `/model` 或 `/model <name>` 选择另一协议。保留空白新建和同协议同模型换址的原生授权，另提供 Responses 与 Messages 双向的摘要分支。共用同一 API 前缀也要审阅和授权。
- 已安装摘要覆盖当前对话且能从原生证据确定最终正文时本地复用。缺少覆盖时先说明计费、后台结算和源端检查，再由用户决定是否请**当前服务**生成独立摘要。只记源端操作与用量，不安装 checkpoint，不改源对话窗口。取消创建仍保留已发生的结算。进度、局部回答和错误帧不能充当最终摘要。来源有误或最终正文歧义时停止，不代替用户发起生成。
- 在本地安全显示完整待转移正文、真实两端、工作区上下文和保存影响。再次明确授权才可创建指定分支。核对发布文件与获准首批的一致性，分别反馈未发布、发布不确定、已保存与已进入。摘要可能复述代码或敏感信息，用户可以拒绝。创建、接管和恢复不向目标发请求。
- 同一 Session 下建立独立目标线程。只把审阅过的文本作为历史参考，由目标 Provider 编码和保存。保留本地父子关系，隔离原始消息、私有推理、任务状态、执行授权、原始用量与缓存。等待真实新输入，支持独立恢复、再次压缩和后续分支。
- **BREAKING** 扩展唯一当前内部日志词汇、原生窗口起点、恢复前驱、只读转录查询和交互宿主状态。未实现新语义的二进制不能读取含新事实的日志。原有根、原生分支及切窗压缩仍按各自严格语法验证，不迁移、不改写历史，不增加兼容读取或格式版本。

## Capabilities

### New Capabilities

- `context/fork-summary` — 独立源端生成、有效摘要复用、正文寿命、源与目标预算及不可安装的结果。

### Modified Capabilities

- `tui/model-selection` — 跨协议操作、独立计费确认、全文审阅、取消与一次性创建。
- `tui/hooks` — 手动范围的披露说明、交接期间的预授权检查与阶段提示。
- `tui/session-status` — 展示源端分支摘要用量，与安装压缩分列。
- `runtime/input-control` — 许可内单次显式生成、控制互斥、定向取消和清理。
- `runtime/session-status` — 源端独立计量、初始摘要线程与后代的用量归属。
- `extension/pre-compact-hooks` — 分支摘要沿用手动前置门禁、受信脚本和异步准入。
- `extension/model-request-hooks` — 以非安装生成的持久终态确认请求观察。
- `context/compaction` — 区分生成与安装，支持从目标初始摘要继续压缩。
- `context/planning` — 初始摘要的修订、体量与内容指纹。
- `provider/native-history-persistence` — 目标初始摘要的原生编码、严格回放、后继窗口与前驱关系。
- `provider/history-projection` — 从原生证据选定最终正文，目标以独立的只读转录条目展示并支持 Ctrl+O，保留真实输入与工具锚点。
- `provider/prompt-caching` — 复用源摘要请求策略，隔离目标线程路由与缓存。
- `provider/usage-accounting` — 归一化独立摘要生成的可信用量及缺失证据。
- `session/jsonl-store` — 源生成开始与结束、目标首批及各自回放语法。
- `session/branch` — 摘要分支的来源见证、授权、独立发布和后续派生。
- `session/catalog` — 根据分支实际起点建立目录、标题、亲缘和目标服务索引。
- `session/titles` — 摘要分支从自己的创建标题开始改名。
- `session/preview` — 无需父日志的只读验证与未完成状态。
- `session/resume` — 源中断补偿、目标独立恢复、后续续写等价。

## Impact

变更涉及 `internal/{domain,protocol,provider,context,session,runtime,app,tui}` 及 Hook 集成。沿用现有配置、HTTP/SSE 与 WebSocket 策略、交接 owner、独占租约和原子发布。无需新依赖、工具、外部事件、Hook 类型、CLI 参数或 headless 创建入口。本次不做同协议异模型迁移、原地切换、任意历史切点转移、摘要编辑、自动改投或后台协作。

验收重点为双向披露边界、故障与取消的确定结果、源窗口保持、指定目标时无父依赖的恢复与独立的目录协调成本、真实终端与缓存等价。只在后续明确授权 Apply 后实施，验收后再同步主规格、架构及路线图。
