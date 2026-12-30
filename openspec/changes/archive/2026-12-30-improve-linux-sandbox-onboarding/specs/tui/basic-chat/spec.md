## MODIFIED Requirements

### Requirement: Shell approval exposes the actual foreground scope before a decision

命令审批 SHALL 让用户在决定前读到完整的有效命令、工作区相对目录、超时、前台启动、转后台与脱离限制、工作区写入、禁网及每流、每次、每线程与总保存额度。普通命令与已有改写审阅均可在当前确认区或其只读展开区查看完整权限说明。保留显式单次同意、默认拒绝、拒绝反馈及中止回合，MUST NOT 以构建支持或历史批准替代本次同意。

Linux 命令审批 SHALL 在决定前明确说明隔离中可能读取和执行当前 CLI 单文件，安装目录不因该绑定获得额外授权。不得显示绝对安装路径或推断本次后端已经就绪。

审批 SHALL 写明命令始终先在前台启动，符合条件后可由用户转后台。切换不改变授权、工作目录、超时、沙箱和额度，审批本身不提供后台启动选项。

#### Scenario: Review a command with the default directory and no rewrite

- **WHEN** 两家协议分别请求在默认目录执行命令，输入未被改写
- **THEN** 用户看到 `.`、实际超时、有效命令和安全说明，可核对私有输出最多每流 16 MiB、每次 32 MiB、每线程 256 MiB、总计 1 GiB。额度是上限，不承诺一定保存
- **THEN** 仍只有允许本次、拒绝和中止回合三种决定。默认 `No`，可用 Tab 输入拒绝反馈。拒绝不改草稿，不发起沙箱探测或留下可复用授权

#### Scenario: Keep long or rewritten input reviewable across a resize

- **WHEN** 命令跨多行，目录很长，或安全说明含改写来源，审阅时用户滚动并调整终端尺寸
- **THEN** 完整目录、命令、说明和来源均可在当前审批内读到。固定栏省略的目录内容须先完整呈现才能批准。查看完整说明本身不提交决定。用户能识别当前目录、超时、滚动位置和选择。显示副本处理控制字符及宽字符，不能修改待执行字节
- **THEN** 尺寸不足以辨认关键信息和选项时，提示调整窗口并阻止盲目批准，保留中断。恢复尺寸后保留原候选、选择和反馈。提交中不得重复提交，过期响应不能关闭当前审批

#### Scenario: Keep background control outside the approval
- **WHEN** 用户正在阅读命令，按下 Ctrl+B 或仅同意本次执行
- **THEN** 审批不能触发后台运行，只有实际受限命令启动后按独立操作才能交接

#### Scenario: Review the executable scope before allowing the command

- **WHEN** 用户审阅普通、多行或改写后的 Linux 命令，或调整窗口导致完整说明无法直接展示
- **THEN** 在原确认区保留可辨识的单文件提示和完整审阅途径。容纳不了核心提示及安全操作时不能盲批，拒绝与中断仍安全。不会增加授权选项、运行检查或改变其他平台的范围

### Requirement: Shell feedback distinguishes startup limits from command results

聊天界面 SHALL 在现有 Shell 活动和详情内按已确认的状态、错误码和退出信息解释结果。对于缺少命令适配、无法建立沙箱、私有布局不安全或普通启动失败的执行，用户 MUST 能分辨属于哪种限制，并获得简短、安全的英文指引。不得引导用户绕过隔离、授予永久权限或自动重试。不得根据命令文本、输出、当前机器的平台或当前诊断结果改写历史结论。

#### Scenario: Explain why an approved shell could not start

- **WHEN** 已批准的 Shell 确认因隔离准备拒绝而未启动，记录为 `error`、`sandbox_unavailable` 且无已知命令退出码
- **THEN** 主线可辨识沙箱不可用，详情明确命令未启动、本次未完成验证，并以条件式英文给出 Linux 的 `easycode sandbox check` 入口，说明使用同一份已核验安装，未显示辅助进程退出码、底层诊断、绝对宿主路径或伪造的命令输出
- **THEN** 窄屏仍可进入详情。查看、改变终端尺寸和恢复均不触发探测、审批或执行

#### Scenario: Distinguish absent support from an unsafe layout

- **WHEN** 命令分别因 `unsupported_platform` 和 `unsafe_storage_layout` 返回错误
- **THEN** 前者指出当前调用所用构建缺少支持，后者提示检查工作区、配置与私有存储的位置。不能将两者显示为同一种运行权限问题

#### Scenario: Keep the last outcome distinct from the next approval

- **WHEN** 本轮第一条命令因沙箱限制未能启动，模型又提交了一条摘要相同但调用身份不同的命令
- **THEN** 前一条的失败只属于原调用。新命令要求独立决定，不能沿用旧批准、拒绝反馈或运行状态。上一条的迟到通知不得改变本次选择

#### Scenario: Avoid announcing a shell launch during setup

- **WHEN** 执行已接纳但仍在准备隔离，随后启动失败或用户中断
- **THEN** `Running` 只表示本次执行正在处理，不展示虚构的命令输出或成功启动提示。`process_start_failed` 说明无法启动进程，已确认中断则显示 `cancelled`。人工或同步检查拒绝不出现虚假的运行状态
- **THEN** 定向中断后仍等待终态，超时与中断分别可辨认。已保存的用户输出保持可查，未知退出码不显示为 0

#### Scenario: Keep a real exit separate from uncertain cleanup

- **WHEN** 命令已运行后返回非零退出码并打印类似沙箱错误的文本，另一次命令清理无法确认
- **THEN** 前者显示确定的退出码，可按原有规则查看输出。后者优先标记结果不确定并提示先核对现场。即使已知前台退出码也不声称整个调用成功、未运行或可以安全重试。单独保存失败只改变保存标记

#### Scenario: Keep guidance local to interactive display

- **WHEN** 用户在聊天中查看失败详情，或在无交互模式请求同一命令
- **THEN** 本地指引只在对应 Shell 结果的开头出现一次，不污染输入、已保存的流、翻页偏移和返回位置。关闭详情恢复原草稿和焦点
- **THEN** 显示说明不进入模型预览、后续请求、Session 或无交互输出。没有新增决策选项、重试入口或平台探测

#### Scenario: Keep guidance local to the recorded result

- **WHEN** 逐项查看未能建立沙箱、审批拒绝、布局冲突、真实非零退出和结果未知的历史
- **THEN** 仅已确认的 `sandbox_unavailable` 且无已知退出码的 Shell 详情附加这条静态指引。其他结果保持各自说明，切换平台查看不改判。指引不作为待输入文本、命令按钮、模型回执、Session 内容或日志保存

#### Scenario: Resume work after the host becomes ready

- **WHEN** 前一次工具修改已提交，随后批准的验证命令因沙箱不可用而未启动。用户日后另一次固定检查通过并恢复会话
- **THEN** 原修改与未执行的验证仍分别可辨。用户可继续聊天、读取和按次批准修改。不会重放补丁、补跑命令、推断项目已验证或将实测标为原调用成功。若再次请求命令，仍需新调用和默认拒绝的逐次决定
- **THEN** 查看失败详情不提供加载共享规则、系统配置操作、特权指令、切换环境或无隔离重试。不要求用户将系统日志、安装路径或实测内容发给模型
