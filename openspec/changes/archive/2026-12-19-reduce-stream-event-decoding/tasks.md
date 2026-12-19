## 1. 在当前宿主上确认成本

- [x] 1.1 核对 G04、G06、G14 已有门禁与装配，记录提交、Go 环境和驱动版本，运行 `make test-ratio`。若 G12 已实施，确认 G17 前后使用同一历史实现与提交边界。
- [x] 1.2 按[设计](design.md)复核已有两家 headless 严格解码计数，补齐实际 TUI 控制项。固定 1、64、1024 个分包，记录内部构造、实际严格解析、各层验证、字节复制、宿主投递和外部编码。解释与 `7599be2b` 计数的差异，不能用 TUI 消息直投代替。
- [x] 1.3 用无探针的同一驱动记录短答、密集增量、较大分包、混合推理与背压取消的原始分配、耗时、排队峰值和排空后存活量。在现有用例中分别证明交接别名、严格读取和输出基线。

## 2. 先隔离交接，再评估正文复用

- [x] 2.1 保留 Provider 的双向独立复制，在 `NewCorrelatedTurnItem` 和 `TurnEvent` 的文本分支隔离可写字节。分别改动标准和独立构造的输入及读取结果，验证再次读取不受影响、交接后无竞态，记录仅做隔离的成本。
- [x] 2.2 将私有不可变结果限制在 `NewAssistantTextDelta` 的非空合法 UTF-8 输入及实际稳定编码上。用相同原始字节独立构造事件强制严格解码，核对多字节、转义、控制字符与空白等价，空正文与非法 Unicode 不会获得复用资格，公开编码不变。
- [x] 2.3 在 `DecodeAssistantTextDelta` 按种类和全部原始字节决定是否复用。验证原地改写、等长合法替换、换 kind、无结果、不同转义、未知字段、重复键与尾随内容仍按唯一严格路径判断。计数范围包含构造，标准未变正文最多完整严格解析一次。
- [x] 2.4 复核 `Event.Validate`、`StreamEvent.Validate`、`validateRuntimeEvent`、`ControlItem.Validate`。以合法正文单独改变时间戳、保留字段、身份和 request ID，确认各边界拒绝非法组合、合法正文身份由 Runtime 重绑定，推理和终态不获得复用权限。

## 3. 核对真实消费与失败路径

- [x] 3.1 沿双协议 reducer 与 Runtime 执行 `TestRunTurnDurableSuccessOrderingAndIdentity`、`TestRunTurnRejectsEventAfterTerminalWithoutFinalizing` 和 `TestRunTurnCancelsAndDrainsAfterInvalidEvent`，确认逐项校验、错误优先级、终态和排空顺序不变。
- [x] 3.2 复用 `TestRunTurnCancelCompletionRacePublishesOneTerminal`、`TestReasoningCancellationDuringAcceptedCommitWaitsForRealResult` 与 `TestReasoningPublisherBackpressureCancellation`。在非终态额度饱和时验证取消仍可清理并交付唯一流终态，正文抑制、推理 Started/Completed、回合终态和已接纳写入结果不变。
- [x] 3.3 运行 `TestAgentLoopWaitsForProviderChannelCloseBeforeFollowUp` 和 `TestHostDetachDrainsFullOutputBuffer`。固定提交改变分包，确认队列容量、关闭所有者、请求数、规划和缓存刷新次数及已提交修订不变。
- [x] 3.4 在 `TestOrderedTurnScopeAndSingleSubscription` 的控制流上交付关联正文和过期正文，验证可见顺序、过期隔离、订阅续接和下一回合。`TestModelSubmitsAndProjectsOrderedDeltas` 只作直投拼接对照。
- [x] 3.5 对照 `TestStreamProjectorAndEncoderMatchV1Fixture`、单次非法载荷、`TestReasoningHeadlessBothProvidersAllModesWithToolAndEOF` 与 `TestStreamJSONProvidersPreserveSameProcessNativeHistory`。确认固定 JSONL v1 字节、动态请求关联、推理隐藏、单次 JSON 逐项输出与纯文本成功后输出。
- [x] 3.6 复用 `TestHeadlessJSONBrokenPipeCancelsAndReleasesLease` 及 `TestStreamJSONBrokenOutputCancelsAgentLoopAndReleasesLease`，确认断管触发取消和清理，重开不混入上一轮文本。

## 4. 独立验收与阶段交接

- [x] 4.1 按[增量规格](specs/runtime/chat-turn/spec.md)核对实际严格解析、原校验点及输出数量。完成密集短增量五对计时，对比原始、仅隔离和隔离加复用三份数据，明确大块、非文本与背压成本。收益不足则先修订提案、规格和任务，再撤回加速部分，隔离缺口单独结论，不引入版本或开关。
- [x] 4.2 执行必要的并发验证、`make branch-check`、`make verify`、`make smoke`、`openspec validate --all --strict` 和 `git diff --check`，核对架构、治理路线图、产品状态及踩坑记录。仅保留简短独立验收、取舍和未覆盖范围，原始报告留在忽略目录。
- [x] 4.3 交付正文分包、输出与取消对照。若 G12 已先完成，按[阶段约定](../../../../docs/roadmap/architecture-governance.md#第六阶段历史与事件成本)运行并记录一次联合回归，核对持续与恢复请求、工具续轮、正常及取消输出。若 G12 尚未完成，只记录交接，联合状态仍待验。
