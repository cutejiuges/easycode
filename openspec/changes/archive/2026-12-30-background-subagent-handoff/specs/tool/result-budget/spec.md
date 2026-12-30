## MODIFIED Requirements

### Requirement: An agent result consumes its original parent allowance once

委派 SHALL 在父原位置冻结动态额度与原始字节数。超额的成功正文必须为 LF 和 `[truncated]` 留位后取最大完整 UTF-8 前缀。标记计入预览，状态为 shortened。未超额正文逐字保留。并行两项时，父侧 SHALL 在为所有后续位置保留安全空间后，同时验证本采样与本回合余额均能容纳两份 32 KiB 的最大预览。只有这样才可提前为两项分别绑定完整额度。否则先按真实动态额度处理单项，提交后再分配下一项。试算时不得有活动票据或已耗尽的正文额度。按第一项用满 32 KiB 再核算第二项，保留每个后续位置 1 KiB 安全空间。试算不改账，始终按原调用索引一次仅持一张票据，复核绑定上限并逐项结清实际预览字节。子工具使用独立账本，不借用父额度。完整子凭据的结果沿用原额度和预算原因，缺证据的安全补偿遵循 recovery 约束。

用户交接时原位置 SHALL 只以已绑定的动态额度、真实回执字节数和 preserved 结清一次。即使原额度超过 1 KiB 也不得把额度改写为回执长度或安全补偿额度。固定回执不超过 1 KiB。独立结算沿用子凭据按同一绑定上限冻结的预览和预算证据，不重开原票据或扣减任何回合的工具结果额度。交付时包含短描述、关联号、状态及转义结果的规范包装按有效历史实际字节参与上下文规划。

#### Scenario: Clip a multibyte answer fairly
- **WHEN** 动态额度小于 32 KiB 且截点落在汉字中间
- **THEN** 返回合法 UTF-8 及单个截断提示，不超过 allowance，不侵占后续安全空间，不回传可读子 artifact

#### Scenario: Reinstall a receipt
- **WHEN** 子成功预览已冻结，父结果尚未落盘
- **THEN** 原字节、原因、额度和分项统计全部保持，只对父最终预览记一次实际字节，禁止用恢复额度再次裁剪

#### Scenario: Refuse exhausted parent preview before launch
- **WHEN** 轮到委派位置时父预览正文额度已耗尽，只有安全终态空间
- **THEN** 原位置为 `result_budget_exceeded`，不创建子身份或产生额外采样。禁止把局部预览上限误判为全局耗尽

#### Scenario: Require full allowances even when answers turn out short
- **WHEN** 扣除两项以外的安全预留后，一种预算只有 65535 字节，另一种充足
- **THEN** 只准入第一项。即使两项实际结果都很短也不能提前假设。第一项结清后才核算第二项，后者可取得全部剩余额度与静态上限中的较小值

#### Scenario: Preserve both answers at the exact boundary
- **WHEN** 两个余额中的较小值恰为 65536 字节，其他并发条件满足，后一项先冻结
- **THEN** 两项都按 32768 字节的上限交付，未使用的预览空间只按实际耗费结算。后一项即使等待期间父回合中断，也不会再次截断或重复扣账

#### Scenario: Keep the second allowance after a recovery gap
- **WHEN** 两项均已按完整额度准入，前项离线补偿只使用安全预览，第二项有完整执行凭据
- **THEN** 离线补偿不重新申请在线票据。回放按原位置分别核算前项的实际补偿字节和后项凭据字节。第二项仍按已绑定的 32768 上限核验，禁止因前项短小而扩大、缩小或重新裁剪

#### Scenario: Account for a long report after handoff
- **WHEN** 用户交接的原调用有 8192 字节额度，子终答超过该额度，随后在另一轮投递
- **THEN** 原轮只扣回执实际字节。子凭据在 8192 内按 UTF-8 和标记规则冻结一次。后一轮不按工具结果计费，实际模型上下文包括转义后的完整冻结内容。恢复不改变两种口径

#### Scenario: Defer only the oversized candidate
- **WHEN** 冻结预览满足原额度，但包含引号与换行，完整报告的编码在同一输入和目录下超限，基础请求可发送
- **THEN** 丢弃本次未提交候选，不退还或重复扣减原回执的预算，不裁去字段或二次截断。下一次成功交付使用同一冻结字节
