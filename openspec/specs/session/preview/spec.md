# session/preview Specification

## Purpose

定义未启动聊天会话时对已存储根线程和分支线程的按需只读预览，使宿主能在完整验证 Session 与 Provider 原生历史后展示有界可见文本，同时保证不修复、不补偿、不执行模型或工具，并释放全部临时资源。

## Requirements

### Requirement: Preview validates stored history under continuous short-lived ownership

预览 SHALL 接收根线程或分支的明确 canonical ThreadID，从安全 Repository 获取 descriptor-bound exclusive lease，在同一连续句柄所有权下读取并验证当前 Session、根线程或分支身份、本日志起点、适用的继承前缀和分支边界、record 顺序、native role/关联、checkpoint/source、压缩及独立分支摘要的 usage/provenance 和标题事实，再由原生 Provider 离线投影正文。MUST NOT 使用 Catalog row、文件 mtime 或显示文本替代事实校验，也不得要求预览来源与当前聊天配置匹配。

预览 SHALL 在成功关闭本次 lease、完成本次仓库清理后才发布显示结果。自行打开 Repository 的预览必须关闭它。借用宿主已验证存储根的预览必须结束本次借用，不得关闭共享 Repository 或移交其所有权。用户阅读期间不得持有目标 journal lease。不存在、busy、不支持的 family/wire、损坏记录或任何验证/关闭失败 SHALL 返回安全英文错误，不返回部分成功结果或未经完整校验的标题及正文。受支持 family/wire 的模型使用 journal 已验证 metadata，不要求网络凭据。分支预览 SHALL 只读验证目标 journal 内完整的来源证据，不获取父 journal 的 lease。`thread_summary_forked` 及其后代须以目标协议离线核验原生摘要包装、正文摘要值和后续原生事实，不能依赖源凭据、源端生成结果或父日志。

#### Scenario: Preview another supported provider without its credentials
- **WHEN** 当前聊天配置为 OpenAI，用户预览合法 Anthropic root thread
- **THEN** 使用该 journal 的来源 metadata 离线验证并投影，不需要 Anthropic API key，不调用网络

#### Scenario: Reject a busy or replaced journal
- **WHEN** 真实另一进程持有目标 lease，或目录/journal 在打开边界被替换为 symlink
- **THEN** 返回安全错误或继续使用已安全取得的原句柄，不读取或修改未授权目标，不等待猜测 owner 退出

#### Scenario: Release ownership before showing the result
- **WHEN** 预览验证和投影成功
- **THEN** 结果发布时其他进程可获得该 journal lease，UI 不保留句柄

#### Scenario: Read the verified title even if discovery is stale

- **WHEN** Catalog 最近一次协调看到的标题已经过时，且目标 journal 当前可在 lease 下完整验证
- **THEN** 预览返回本次实际读取的 committed 标题，并在关闭本次 lease、完成所持资源的清理后发布
- **THEN** 无法完整验证或关闭资源时，预览只返回安全错误

#### Scenario: Preview a valid branch while its original parent is unavailable
- **WHEN** 合法分支的源 journal 缺失或由另一进程持有 lease
- **THEN** 只用分支 journal 离线验证其起点、适用的继承前缀及原生历史，关闭目标 lease 后显示有界预览，保留 journal 全部 bytes

#### Scenario: A borrowed repository outlives the preview

- **WHEN** 聊天内预览使用宿主持有的存储根并取得目标日志的独占租约，随后预览成功或被取消
- **THEN** 成功清理后可以重新取得目标租约，原宿主能继续使用同一仓库和源会话。预览不替宿主关闭共享根，也不因借用仓库而跳过目标租约清理

#### Scenario: 首轮前预览摘要分支

- **WHEN** 没有对应服务凭据，用户预览只有完整摘要起点的分支
- **THEN** 返回已验证的标题和直接父线程 ID，消息列表有效且为空，不展示导入摘要正文、来源见证或父线程消息。此后只按原有边界展示目标日志中真实提交的可见对话
- **WHEN** 目标原生包装与正文摘要值不符，即使外层校验正确，且文件末尾另有半行
- **THEN** 拒绝预览，保留全部原始字节，不交付部分结果

### Requirement: Preview never repairs compensates or executes

预览 MUST 保持所有 journal bytes、checksum 和 seq 不变；不得 Repair、Sync journal、启动 writer、追加中断终态或工具输出、恢复临时 grant、访问 workspace 工具目标、清理 artifact、执行工具或发起 Provider 请求。预览 MUST NOT 创建新 Session、正文索引、正文 artifact 或历史迁移。

可修复 EOF 半行/不完整尾 batch SHALL 只投影经过验证的 committed 前缀并标记 incomplete。已提交输入或 sample SHALL 按真实身份保留；未提交输出不得补造。中段损坏、source/usage 不一致 SHALL 失败关闭。预览成功不构成未来恢复承诺。

#### Scenario: Inspect an interrupted tool conversation
- **WHEN** journal 以合法 ready、started、已完成 result 未配对输出或 input-only 状态结束
- **THEN** 仅展示真实已提交可见文本，工具/模型调用为零，前后 journal bytes 完全一致

#### Scenario: Inspect a recoverable half-line tail
- **WHEN** journal 只有合法 committed 前缀加 EOF 半行
- **THEN** 返回前缀预览并标记 incomplete，半行保留且不追加任何记录

#### Scenario: Reject invalid checkpoint evidence
- **WHEN** journal 结构合法但 checkpoint source 或压缩 usage/provenance 与原生事实不一致
- **THEN** 预览失败，不输出部分正文，全部 journal bytes 保持不变

### Requirement: Preview text is a bounded independent projection

预览 SHALL 按完整历史原始顺序返回最多前 128 条非空用户/assistant 消息，并保留 role、turn 和已有 InputID，正文总量最多 32768 UTF-8 bytes。最后一条超限时 SHALL 在 UTF-8 边界截断并标记该消息被截断，任何消息或正文被省略时 SHALL 明确 truncated。空消息不占条数，无可见文本返回有效空预览。预算只影响展示副本，不改变完整验证或 native history。

预览 MUST NOT 展示工具输入/输出、artifact、reasoning summary、thinking/signature/redacted 内容、encrypted content、phase、usage、原始 JSON 或未知 opaque 数据；压缩摘要不伪造普通 user/assistant 消息。安全显示的正文副本 SHALL 最多 196608 bytes，展开控制字符超过预算仍需明确省略。预览文本仅存在于当前预览内存，关闭即丢弃，不进入日志、遥测、Catalog、搜索字段或 Provider 请求。

预览 SHALL 将已验证的当前线程标题作为独立元数据字段返回，并按单行终端安全规则展示。未命名会话不展示标题。分支 SHALL 附带来自已验证的当前分支边界的父 ThreadID，作为独立的有界显示元数据。标题字段遵循会话标题自身的 UTF-8 大小上限，正文的消息数量、字节、截断标志和顺序均按正文单独计算。

#### Scenario: Bound a long multilingual preview
- **WHEN** 已命名会话的已验证历史含超过 128 条消息或 32768 bytes 的中文/emoji 正文
- **THEN** 返回独立标题、正文的原始有序前缀、合法 UTF-8 和准确省略标记，正文与转义展示均按原预算裁剪

#### Scenario: Exclude opaque and tool content
- **WHEN** 双 Provider fixture 同时包含可见文本、原生 reasoning、工具与压缩 checkpoint
- **THEN** 预览正文仅显示原始用户/assistant 文本，不能出现 opaque 或工具内容，也不以摘要替代完整历史

#### Scenario: Preview a named journal before its first turn

- **WHEN** 一个已命名的合法 root journal 尚无可见对话正文
- **THEN** 预览返回标题、空消息列表及正常的空正文提示

#### Scenario: Present branch lineage as metadata
- **WHEN** 分支有已验证的独立标题和父 ThreadID，继承历史中另有父线程标题
- **THEN** 在相同正文预算下显示已提交的对话前缀与分支后续可见文本，分支标题和父 ThreadID 作为独立元数据，正文中不插入这些元数据

### Requirement: Preview cancellation has a verifiable completion boundary

预览 SHALL 支持取消，将同一请求的取消和截止时间传递至读取、Session 语义回放及原生验证，在读取、回放批次间、逐条原生验证和结果发布边界检查取消。成功、取消和失败结果 MUST 在本次清理结束后返回。输入取消早于请求接收时不得开始读取。过期结果只能被丢弃，不能更新另一个 thread 的预览。后续正式恢复 SHALL 重新获取 lease 并重读事实源，不复用预览内存作为 native history。

#### Scenario: Cancel while native validation is in progress
- **WHEN** 故障注入在逐条校验之间阻塞并收到取消
- **THEN** 恢复执行后返回取消、释放 lease，未修改 journal，也不向 UI 发布成功正文

#### Scenario: Change the journal after preview
- **WHEN** 预览结束后另一个 owner 更新 journal，随后用户请求恢复
- **THEN** 正式恢复读取并验证最新事实，不从旧预览构造请求或跳过恢复检查

#### Scenario: Cancel between journal loading and native validation
- **WHEN** 已取得租约并加载目标日志，在语义回放中观察到取消或超时
- **THEN** 不继续处理后续批次，不启动后续原生验证、正文投影或在线补偿。结束本次租约和仓库使用后返回可识别的取消或超时，不返回标题或正文，日志字节不变
- **THEN** 清理同时失败时，保留已经观察到的取消或超时原因并标记清理失败。不得返回标题、父线程、正文、截断标记或表示成功的状态，不得将清理失败作为过期的预览内容丢弃

### Requirement: Preview includes independently unfinished recovery facts

只读预览 SHALL 在已验证前缀存在待修复尾部、主回合恢复义务或任何尚需独立收尾的已持久化事实时标记未完成。独立分支摘要尚未结束，或已经结束但仍有已准入的异步运行待结算时，标记其源日志未完成。仅剩已结束或未启动的可选工作、普通历史失败、无须写入的内存反馈时 MUST NOT 因这些事实标记未完成。该标记不得赋予修复或切换权限。

#### Scenario: Preview a checkpoint with unfinished activation

- **WHEN** 手动压缩提交后只有压缩来源的 SessionStart 计划尚待收尾，当前没有活动回合
- **THEN** 成功的只读预览标记未完成，不生成占位正文，不结算检查，不修改字节。真实恢复收尾后再次预览不再因该计划标记未完成

#### Scenario: Reject invalid history instead of labeling it incomplete

- **WHEN** 前缀本身不符合回放语法或读取被取消
- **THEN** 保持失败或取消结果，释放借用的资源，不用未完成标记代替合法性校验，也不向界面交付部分成功结果

#### Scenario: Distinguish an undelivered decision from idle history

- **WHEN** 已持久化的 Stop 决定仍有交付或回合收尾义务，或只剩已启动但尚未结算的独立异步运行
- **THEN** 预览标记未完成，不触发交付或结算。完成真实恢复后，先前的失败记录或已经结算的运行不再使其显示未完成
- **WHEN** 历史上某个分支切点仍有运行，当前来源末尾已经完整收尾
- **THEN** 预览按当前尾部判断。历史切点仍受其自身的可用性约束，预览完成不能解除该约束

#### Scenario: 预览不补写源端摘要结果

- **WHEN** 源有合法 `fork_summary_started` 及部分前置检查，但没有 `fork_summary_finished`
- **THEN** 预览只投影已提交对话并标记未完成。既不重新生成，也不追加终态。若终态和所有独立结算均已保存，即使从未创建目标，也不因这次生成而标记未完成
