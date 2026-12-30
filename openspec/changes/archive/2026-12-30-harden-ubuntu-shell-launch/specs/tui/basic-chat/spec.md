## MODIFIED Requirements

### Requirement: Shell feedback distinguishes startup limits from command results

聊天界面 SHALL 在现有 Shell 活动和详情内按已确认的状态、错误码和退出信息解释结果。对于缺少命令适配、无法建立沙箱、私有布局不安全或普通启动失败的执行，用户 MUST 能分辨属于哪种限制，并获得简短、安全的英文指引。不得引导用户绕过隔离、授予永久权限或自动重试。不得根据命令文本、输出、当前机器的平台或当前诊断结果改写历史结论。

#### Scenario: Explain why an approved shell could not start

- **WHEN** 已批准命令以 `sandbox_unavailable` 结束且无已知命令退出码
- **THEN** 主线可辨识沙箱不可用，详情提示检查主机隔离支持，附条件式英文指引 `On Linux, run 'easycode sandbox check'.`，未显示辅助进程退出码、底层诊断、绝对宿主路径或伪造的命令输出
- **THEN** 窄屏仍可进入详情。查看、改变终端尺寸和恢复均不触发探测、审批或执行。该指引不推断原主机、当前平台或具体失败原因，不自动复制或提交命令

#### Scenario: Distinguish absent support from an unsafe layout

- **WHEN** 命令分别因 `unsupported_platform` 和 `unsafe_storage_layout` 返回错误
- **THEN** 前者指出当前调用所用构建缺少支持，后者提示检查工作区、配置与私有存储的位置。不能将两者显示为同一种运行权限问题。仅 `sandbox_unavailable` 且无真实退出码的命令错误显示隔离检查指引

#### Scenario: Keep the last outcome distinct from the next approval

- **WHEN** 本轮第一条命令因沙箱限制未能启动，模型又提交了一条摘要相同但调用身份不同的命令
- **THEN** 前一条的失败只属于原调用。新命令要求独立决定，不能沿用旧批准、拒绝反馈或运行状态。上一条的迟到通知不得改变本次选择

#### Scenario: Avoid announcing a shell launch during setup

- **WHEN** 执行已接纳但仍在准备隔离，随后启动失败或用户中断
- **THEN** `Running` 只表示本次执行正在处理，不展示虚构的命令输出或成功启动提示。`process_start_failed` 说明无法启动进程，已确认中断则显示 `cancelled`。人工或同步检查拒绝不出现虚假的运行状态
- **THEN** 定向中断后仍等待终态，超时与中断分别可辨认。已保存的用户输出保持可查，未知退出码不显示为 0

#### Scenario: Keep a real exit separate from uncertain cleanup

- **WHEN** 命令已运行后返回非零退出码并打印类似沙箱错误的文本，另一次命令清理无法确认
- **THEN** 前者显示确定的退出码，可按原有规则查看输出。后者优先标记结果不确定，即使已知前台退出码也不声称整个调用成功或可以安全重试。单独保存失败只改变保存标记

#### Scenario: Keep guidance local to interactive display

- **WHEN** 用户在聊天中查看失败详情，或在无交互模式请求同一命令
- **THEN** 本地指引只在对应 Shell 结果的开头出现一次，不污染输入、已保存的流、翻页偏移和返回位置。关闭详情恢复原草稿和焦点
- **THEN** 显示说明不进入模型预览、后续请求、Session 或无交互输出。没有新增决策选项、重试入口或平台探测
