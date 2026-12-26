## MODIFIED Requirements

### Requirement: Usage reports only local thread evidence

Usage SHALL 明示当前线程范围、分支不含继承历史、普通采样可来自后来失败的回合，以及数据只覆盖已保存的观测。分别展示普通采样、压缩成功、压缩失败且有观测的次数及组内五项 token、缓存读取比例。另列无用量证据的压缩失败次数。为当前线程的分支摘要（Fork summaries）另外展示有观测的操作次数及同口径指标，并区分无证据的终态次数。明示生成不代表分支已发布，缺少用量证据不能推断是否计费。复用摘要、导入摘要和取消发布不产生额外用量。推理量 SHALL 标注已含在输出中。区分已知零、未知、不适用、无观测和溢出。只有可计算的比例显示百分比并保留一位小数。不可计算时标明不可用，空组标记无观测。不得展示金额、订阅剩余、虚构限额或跨线程总账。

#### Scenario: Inspect a fresh branch with history
- **WHEN** 新分支保留祖先的非空上下文，尚无本地采样或压缩
- **THEN** Status 仍可显示上下文估算，Usage 提示只统计当前线程且各组无观测，不能将未观测写成已报告的零 token

#### Scenario: Inspect partial observations
- **WHEN** 普通组显示已知 output 和缺失的 reasoning_output，有一次被拒绝的摘要有计量，另一次中断没有计量
- **THEN** 仍可读普通输出和未知推理、失败压缩的独立用量，以及另一次无观测计数，用户不会看到包含未知项的精确总账

#### Scenario: Show a known zero alongside an unknown
- **WHEN** 普通采样缺少缓存写入量，成功压缩报告未缓存输入 400、缓存读取 1,600、缓存写入 0
- **THEN** 普通组标注写入未知且比例不可用，压缩成功组明确展示写入 0 与 80.0%。空组没有虚构比例

#### Scenario: Discard the branch after generation

- **WHEN** 用户在 A 生成有用量证据的分支摘要后放弃创建，再次打开用量面板或重启 A
- **THEN** 只在 A 的分支摘要组看到一次观测。普通采样、压缩成功和失败组均不变，没有目标用量

#### Scenario: A summary branch has context before its first turn

- **WHEN** 进入只有已授权摘要的 B，尚未发送任何输入
- **THEN** 普通窗口估算包含摘要，所有本线程用量组均无观测，不把源端用量或占用估算当作目标开销
