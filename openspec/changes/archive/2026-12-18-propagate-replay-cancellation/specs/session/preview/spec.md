## MODIFIED Requirements

### Requirement: Preview validates stored history under continuous short-lived ownership

预览 SHALL 接收根线程或分支的明确 canonical ThreadID，从安全 Repository 获取 descriptor-bound exclusive lease，在同一连续句柄所有权下读取并验证当前 Session、根线程或分支身份、继承前缀和分支边界、record 顺序、native role/关联、checkpoint/source、压缩 usage/provenance 和标题事实，再由原生 Provider 离线投影正文。MUST NOT 使用 Catalog row、文件 mtime 或显示文本替代事实校验，也不得要求预览来源与当前聊天配置匹配。

预览 SHALL 在成功关闭本次 lease、完成本次仓库清理后才发布显示结果。自行打开 Repository 的预览必须关闭它。借用宿主已验证存储根的预览必须结束本次借用，不得关闭共享 Repository 或移交其所有权。用户阅读期间不得持有目标 journal lease。不存在、busy、不支持的 family/wire、损坏记录或任何验证/关闭失败 SHALL 返回安全英文错误，不返回部分成功结果或未经完整校验的标题及正文。受支持 family/wire 的模型使用 journal 已验证 metadata，不要求网络凭据。分支预览 SHALL 只读验证目标 journal 内完整的继承证据，不获取父 journal 的 lease。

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
- **THEN** 只用分支 journal 离线验证继承前缀及原生历史，关闭目标 lease 后显示有界预览，保留 journal 全部 bytes

#### Scenario: A borrowed repository outlives the preview

- **WHEN** 聊天内预览使用宿主持有的存储根并取得目标日志的独占租约，随后预览成功或被取消
- **THEN** 成功清理后可以重新取得目标租约，原宿主能继续使用同一仓库和源会话。预览不替宿主关闭共享根，也不因借用仓库而跳过目标租约清理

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
