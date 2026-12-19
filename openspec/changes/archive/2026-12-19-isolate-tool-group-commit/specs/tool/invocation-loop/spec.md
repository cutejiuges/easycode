## ADDED Requirements

### Requirement: Confirmed execution survives a later projection failure

系统 SHALL 区分目标工具的 `tool_execution_started` 未接收、接收后等待提交、确认成功和写入失败。接收后即使发生取消也必须等到提交结论。对已验证有效输入且取得唯一合法 started 提交凭据的调用，随后本地投影失败 MUST 保留恰好一次派发和等待清理的义务，立即停止新的准入，用已取消的上下文通知尚待派发的已接纳执行器，禁止因投影失败新发交互、启动进程、修改目标文件、重试或继续采样。未获确定接纳的调用 MUST NOT 进入执行器。

#### Scenario: A started projection fails inside a read batch
- **WHEN** 前两个只读调用的 started 均已确定提交，第二个在派发前投影失败，组内仍有后续调用
- **THEN** 前两个调用各向匹配的执行器派发一次并等待清理，第三个及后续调用不再准入，报告原故障且保留可供恢复判定的日志前缀

#### Scenario: An exclusive admission has no confirmed receipt
- **WHEN** 独占调用已有允许决定，但写入 started 返回未确认的提交结果
- **THEN** 不调用执行器，不凭允许决定推断执行成功或取消，不重试写入或继续下一调用，重开时按实际日志恢复

#### Scenario: Projection fails after an exclusive call was accepted
- **WHEN** 已批准的独占调用取得确定的 started 序号，随后历史投影失败
- **THEN** 已选执行器仅收到一次带取消信号的调用并完成清理，不重新准备候选、审批或派发进度，不发布该次返回值，不补写后缀或回合终态。重开时对仅有 started 的前缀按结果不确定处理

#### Scenario: An admission failure leaves earlier accepted reads intact
- **WHEN** 一段只读调用已确认前几个 started，下一次 started 写入失败
- **THEN** 已接纳的调用各执行一次并等待退出，未接纳的调用不派发。写入状态不确定时停止追加，确定未写且先前证据仍可信时最多保存已接纳的连续前缀，不越过缺口

### Requirement: A tool group pairs only proven results in ready order

系统 SHALL 以同一已提交 sample 的全部 `tool_call_ready` 为配对范围。每个位置必须有唯一、与原始调用和已选输入相符的持久化结果，以及适用的同步门禁和后置检查收尾证据。审批与门禁拒绝 SHALL 保留各自的同批原子性。在线还须成功安装必要投影并结清该调用预算。仅凭结果数量、执行完成顺序、某次提交的序号、内存候选或其他组的证据 MUST NOT 发布原生输出、追加普通失败终态或启动后续采样。

#### Scenario: A rejection batch and an executed result share a group
- **WHEN** 一个调用在门禁或审批阶段被拒绝，另一个调用执行成功且有同步反馈
- **THEN** 拒绝调用没有 started，使用拒绝批次内实际结果序号，成功调用等待适用的同步检查闭合，最终按 ready 顺序各配对一次并只计入已提交的正文与反馈

#### Scenario: A complete result count hides an unfinished obligation
- **WHEN** 结果数与调用数相同但有重复身份、错组来源、未确认的结果或缺失的必要同步终态
- **THEN** 禁止提交整组输出和写入掩盖缺口的回合终态，保留已确认事实并按实际故障停止当前操作

#### Scenario: A rejection result is durable before its projection fails
- **WHEN** 同批拒绝与结果已确认，随后门禁、结果或历史安装失败
- **THEN** 保留拒绝与结果各自的真实序号，停止后续准入、输出和普通终态。重开按已有事实恢复，不重写拒绝批次或重复外部操作

#### Scenario: A read in this group cannot authorize an overwrite
- **WHEN** 当前组完整读取一条此前没有覆盖证据的路径，随后同组请求覆盖它
- **THEN** 不能基于本组读取批准覆盖。只有配对输出成功安装后仍有效的读取证据才可供下一组使用，期间已失效的证据不得复活

#### Scenario: The native output is durable but installation fails
- **WHEN** 工具组对应的原生输出已确定提交，随后安装或投影失败
- **THEN** 在线不再提交或继续采样，禁止以先前的不确定结果代替本次故障收尾，重开确认已配对时只补缺失的回合义务，不重复执行、扣费或追加输出

#### Scenario: Recovery fills only missing positions
- **WHEN** 合法前缀包含已冻结的结果、仅有 started 的调用或仍未执行的 ready，原生输出尚未配对
- **THEN** 按恢复计划保留现有字节，仅补缺失的结果与检查事实，按同一顺序配对一次，不重新询问、执行工具、运行 Hook 或请求模型

#### Scenario: A later fault cancels the exceptional terminal write
- **WHEN** 工具或同步检查已确认结果不确定，随后未执行后缀、同步收尾或原生输出提交失败
- **THEN** 停在已确认的前缀，不追加特殊或普通回合失败记录，只向宿主报告一次失败。重开依据实际配对状态补缺，不重新执行
