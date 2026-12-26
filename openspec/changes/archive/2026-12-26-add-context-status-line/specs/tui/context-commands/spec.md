## MODIFIED Requirements

### Requirement: Context display preserves uncertainty and terminal constraints

`/context` SHALL 展示模型、有效窗口来源估算、配置容量、预留、安全余量及估算方法/质量；分类总量 MUST 与同一查询快照一致。unknown 或未配置窗口时不得显示伪造的可用百分比。窄屏、极小尺寸和无色终端 SHALL 提供可读降级，View MUST 无 I/O。Provider usage 和费用不得混同为当前窗口占用。

/context 和 /status SHALL 分别基于各自打开时的快照展示完整窗口 W、普通输出预留 R、安全余量 S 和配置有效时的精确输入上限 L = W − R − S。常驻行使用最新同口径状态，完整形态标明估算 E 与有效输入上限 L。E 只取普通已提交估算，可能包含非零的固定来源，不加草稿、排队、未提交工具结果或摘要。加载、观测失败、窗口未配置、估算未知和已知零 MUST 可区分。未知和未配置可同时出现，能确定的数值独立可读，缺少 E 或 L 不计算百分比。

展示 SHALL 按未缩写的数值比较。已知 E = 0 且 L 可用时显示 0% used，0 < E < L 时按 E / L 的百分比向下取整，小于 1% 或大于 99% 时分别标明 <1% used 或 >99% used。恰好等于 L 显示 at limit，预算仍为 within_limit。超过 L 显示 over limit，不得因取整误报或发生整数溢出。紧凑百分比也必须标明已用方向，不能只展示裸数字。接近边界时省略会产生误解的缩写数对。

/context SHALL 继续分别展示自动压缩状态、可用时的策略阈值或不可用原因。有效输入上限与自动压缩软阈值不可混用。状态行不得根据固定占用比例预测压缩、触发重试或声称有确定的服务端剩余额度。

#### Scenario: Display an unconfigured window
- **WHEN** 用户未配置 context window
- **THEN** 展示可用估算并标注窗口未配置，不猜测模型容量或绘制确定占用比例

#### Scenario: Render a narrow terminal
- **WHEN** 终端尺寸缩小或颜色被禁用
- **THEN** 空间允许时数值、estimated/unknown 状态和关键操作仍可辨认，极小尺寸优先保留能容纳的退出提示和可用的退出操作，不因重绘改变规划或执行外部操作

#### Scenario: Separate input pressure from automatic compaction
- **WHEN** W 为 100,000，R 为 8,000，S 为 2,000，压缩输出预留为 16,000，策略启用且当前估算为 66,000
- **THEN** 有效输入上限为 90,000，已用 73%，/context 单独给出 65,600 的策略阈值及实际状态。常驻行不承诺何时压缩

#### Scenario: Compare exact values around the limit
- **WHEN** L 为 90,000，E 依次为 0、1、89,999、90,000、90,001，或 E 和 L 接近无符号 64 位上界
- **THEN** 前五种分别表达 0% used、<1% used、>99% used、at limit 和 over limit。极大数仍按精确关系判断，不回绕或显示错误的 0% 与 100%

#### Scenario: Distinguish partial information from a failed observation
- **WHEN** E 已知但窗口未配置，或 E 未知且窗口已配置，或两者均缺失，或新的窗口观测失败
- **THEN** 依次保留估算并说明未配置、保留上限并说明未知、同时说明未知与未配置、按现有查询错误或窗口不可用语义清除旧数值。均不臆造百分比

### Requirement: Local effort commands change only the next operation selection

TUI SHALL 在 composer 提交边界精确识别小写 `/effort`：无参数及 current/status 执行同一查询；原生 level 执行设置；auto/unset 执行同一字段省略选择；reset 恢复启动值；help/-h/--help 只显示静态用法。参数按 ASCII 大小写无关匹配归一化，除此以外的参数、多个参数或额外正文 MUST 本地拒绝，不能发送给模型。帮助不提交控制命令或改变设置，合法档位以权威查询为准。`/efforts`、正文中间的 `/effort` 和文件路径保持普通输入语义。

查询及设置成功的短反馈 SHALL 明确属于命令当时的快照，使用简短英文非模态反馈，不新增独占面板；显示当前操作捕获值、后续选择和 process scope，详细来源/额度/阶段留在既有 `/context`。合法设置经同一控制 owner 接收；关联 response 只表示 admission，匹配的权威 snapshot 到达后才安装数值和成功反馈，不能由调用返回值再更新一次。idle 说明供下一操作使用，busy 明确当前捕获值保持及下一回合/独立摘要生效；starting/finishing/cancel_requested 不得误报为实际发送或清理完成。auto/reset 必须可区分。

参数或设置拒绝 MUST 保留提交前完整草稿、字节光标、历史与队列；接受后可加入进程本地 recall，不能进入 Session、Provider history 或持久化用户回忆。只保留最近通知，状态最多两行、帮助最多六行；空间不足优先 composer。通知不拥有焦点，Esc/Ctrl+C 保持原有输入/取消规则；下一次显式编辑、提交或其他本地命令清除通知，流式/resize 不重复弹出。审批、问卷、Hook、详情和取消清理保持原优先级，不新增绕过 overlay 的通道。帮助不得把低 effort 解释成少测试或弱化质量门。

权威缓存 SHALL 按 selection_revision 排除较旧选择，局部通知/草稿 SHALL 另按 request/generation 与操作身份处理。过期回复不得清除新草稿、抢焦点、关闭新 overlay 或重现旧通知；已经接收的选择不因 UI 取消反馈而回滚。

#### Scenario: Set effort during ordinary streaming
- **WHEN** high 普通回合活动，用户提交 /effort low
- **THEN** 显示下一操作使用 low、当前仍为 high；不插入用户消息、不取消 stream、不重跑工具

#### Scenario: Preserve an invalid draft
- **WHEN** 用户提交 /effort high extra 或被当前冻结配置拒绝的 /effort max
- **THEN** 显示安全英文错误，原始草稿和光标可继续编辑，设置与 journal 不变

#### Scenario: Ignore a stale effort reply
- **WHEN** /effort 查询后用户已编辑新草稿、发起新 /context 或观察到较新选择，旧回复才到达
- **THEN** 不覆盖较新选择、草稿或通知，不抢占新面板；已接受选择仍由 owner 保留

#### Scenario: Keep literal text separate
- **WHEN** 用户输入 /efforts 或正文中间包含 /effort
- **THEN** 按既有普通文本路径处理，不改变 effort

#### Scenario: Keep query aliases and help local
- **WHEN** 用户分别提交 /effort current、/effort status、/effort unset 和 /effort --help
- **THEN** 前两者复用查询，unset 复用 auto；帮助只显示本地用法，零控制提交、网络和设置变化

#### Scenario: Preserve nonmodal keyboard priority
- **WHEN** effort 通知显示期间存在 queued 输入或活动 turn，用户按 Esc/Ctrl+C
- **THEN** 按原取回/取消优先级处理，不要求先关闭新面板；流式与 resize 不重开通知

#### Scenario: Do not undo an accepted choice after dismissing feedback
- **WHEN** low 已被 owner 接收，UI 反馈被取消，之后旧回执或新 Question overlay 到达
- **THEN** owner 仍保留 low，旧回执不清除新草稿或关闭 Question，下次查询能看见合法选择

#### Scenario: Separate observation errors from settings
- **WHEN** context 数值观测不可用，而 effort.query 仍返回合法选择
- **THEN** 快捷通知准确显示设置，/context 安全失败；不回滚选择、不展示旧 profile 数值

#### Scenario: Leave historical feedback intact while the live line moves on
- **WHEN** 命令反馈仍显示本次选择时所捕获的 high 和待生效的 low，期间工作已完成清理
- **THEN** 反馈明确属于当时的命令，常驻行可独立显示下次 low。保持原通知行数、清除时机与按键优先级，不重弹通知
