## MODIFIED Requirements

### Requirement: Status separates active settings from the committed window

Status SHALL 展示版本、Provider 和受限模型名、Session ID、用于恢复的完整 Thread ID、已确认标题或带 `/rename` 提示的未命名状态、存在时的直接父线程、普通请求工作模式和活动状态。明确标识活动操作的阶段与捕获 effort、下一次选择及来源，保留省略和显式 none 的差别。压缩期间普通请求模式不得误标为摘要的实际模式。

Status SHALL 按本次挂载的实际配置显示名称与选择来源，区分命令行、环境、文件默认和交互选择。单目标配置只标明单目标，不虚构名称。与 `/model current` 的选择一致，两个入口按同一激活实例区分活动操作捕获的 effort、下一次值及来源，沿用既有只读结果的新旧判断。浏览、待确认、仅已保存或取消的目标不得覆盖当前值。此处不得显示服务标识或摘要、原始配置、路径或密钥信息。

窗口部分 SHALL 展示已提交普通上下文的估算、完整容量、预留输出、安全余量和预算状态，另列扣除两项预留后的有效输入上限，标明估算占该上限的已用比例或达到、超出上限的状态，遵循 `tui/context-commands` 的精确边界。完整容量与有效输入上限必须各有标识。估算未知、未配置以及观测失败时分别标明，不猜剩余额度或用量。保留 `/context` 与 `/cache` 详细查询提示。

#### Scenario: Read an idle restored branch
- **WHEN** 用户打开已命名分支，当前为 Default，启动 effort 省略，窗口未配置
- **THEN** Status 明示标题、当前与父线程、空闲和省略设置，显示可得估算及窗口未配置，不显示臆测的剩余比例

#### Scenario: Inspect a pending selection
- **WHEN** 已发出的查询取得一份活动 Plan 回合使用 high、后续选择 low 且已请求取消的快照
- **THEN** 面板明确区分捕获值、后续值和取消阶段，不提前显示空闲或声称 low 已发送。关闭面板不提前解除原有取消状态。对同一快照使用 `/model current` 也分别标注 high 和 low，不把临时选择说成启动默认

#### Scenario: Explain a budget with reserves
- **WHEN** 已提交估算为 95,000，窗口容量为 100,000，预留输出 8,000，安全余量 2,000
- **THEN** Status 保留估算和两项预留，同时标明完整容量 100,000、有效输入上限 90,000 和已超过输入上限。切到 Usage 时不会将 95,000 用作累计 token

#### Scenario: Show the active choice even when two services use the same model
- **WHEN** 用户以 `--profile work` 启动，选择同名模型的 `lab` 后取消，再次选择并成功进入新会话
- **THEN** 两次打开 Status 分别可见 `work` 来自命令行、`lab` 来自交互选择，原会话迟到的状态不改变新选择
