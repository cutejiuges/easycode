## MODIFIED Requirements

### Requirement: Compaction usage is a separate durable operation metric

手动和自动切换窗口的压缩 usage SHALL 复用五项三态归一化口径，绑定 CompactionID 而非普通 turn/sample；成功完成时与 checkpoint 原子持久化，Provider raw usage 保留在其自有 provenance 中。获得完整合法响应但候选验证失败时，failed record SHALL 保存 observed normalized usage 和有界 Provider 计量 provenance；未获得可信终态时 SHALL 标记 unavailable，不伪造零或完整账单。usage MUST NOT 进入替换请求、fingerprint 或作为压缩后窗口估算。普通 turn 聚合语义保持不变。

#### Scenario: Account for a rejected candidate
- **WHEN** 模型返回合法完整摘要，但候选因无缩减被拒绝
- **THEN** 失败终态保留本次实际可观察 usage，不混入上一/下一 turn，旧窗口不变

#### Scenario: Preserve uncertainty on interruption
- **WHEN** 摘要 stream 在可信终态前中断
- **THEN** 操作计量为 unavailable，不估计缺失 usage，不发布虚假的普通 sample usage

#### Scenario: Restore usage independently of request content
- **WHEN** 从同一 checkpoint 恢复并读取计量
- **THEN** normalized/raw usage 状态等价且读取不改变下一请求 bytes

## ADDED Requirements

### Requirement: 分支摘要的用量独立归属源线程

源服务为分支生成摘要时，系统 SHALL 将这次调用的计量与 `fork_summary_started` 的 CompactionID 关联。唯一 `fork_summary_finished` 保存真实终态及其计量。生成成功 `generated` 必须为 `observed` 并带有正文原始 UTF-8 字节的 SHA-256。必须在原生流归并确认完整可信的响应后，先独立提取并验证计量证据，再处理迟到的取消、可见正文及后续候选校验。失败或取消若已取得可信计量则同样保留 `observed`，否则为 `unavailable`。恢复时补记的 `interrupted` 只能为 `unavailable`。没有可信计量时不得带数值或原生证据，不能据此断言没有计费。生成终态不保存正文、推理或完整响应。

`observed` SHALL 同时保存源 Provider 的五项三态归一化用量及其仅含原始计量的有界证据。沿用现有摘要原生计量的 64 KiB 上限、严格解码与字段映射。在线恢复及离线预览须逐项核对状态、数值及来源，错配时在修复、写入或请求前拒绝整份日志。该计量独立于普通回合及手动、自动压缩的成功与失败统计。已确认的结果即使后来放弃审阅或发布失败也只归属源端一次。目标安装初始摘要、本地复用已有摘要或重新读取事实均不产生新的模型用量。计量不参与正文、体量、请求或缓存指纹。 仅允许 `provider`、`wire`、`payload`，不接受异步交付或其他普通提交字段。完整可信终态缺少可选指标时按原协议保留未知或不适用，不填零。没有完整可信终态的请求失败、超时、矛盾的完成帧及前置拒绝一律不可用。接收终态后才到达的网络期限不能把已确认的计量改成不可用，也不允许 timeout 与 observed 并存。可持久组合以 `session/jsonl-store` 为准。

#### Scenario: 有可信计量但正文不可用

- **WHEN** 归并取得完整合法终态和计量，随后发现正文全为空白、过长或在提交前发生用户取消
- **THEN** 以失败或取消终态记录一次已验证计量，不保留正文或正文哈希，不安装 checkpoint 或创建目标

#### Scenario: 生成后放弃交接
- **WHEN** 源服务已生成摘要，部分用量指标未知，成功终态已确认，用户在审阅时取消
- **THEN** 源线程保留一次独立的已观察计量，未知指标仍未知，恢复后归属不变。普通回合和切窗压缩统计均不增加，没有目标计量

#### Scenario: 区分取消和进程中断
- **WHEN** 一次操作在取得可信用量后取消，另一次仅保存开始记录便退出
- **THEN** 前者保留已观察计量，后者只补一次用量不可用的中断结论。两次均不制造 checkpoint 或普通样本

#### Scenario: 拒绝不一致的生成计量
- **WHEN** 结束记录外层校验通过，但归一化结果把原生的明确零变为未知，或将另一协议的证据关联到本次生成
- **THEN** 在线和离线均拒绝，不按其中一侧修正另一侧，不修复日志或重发摘要
