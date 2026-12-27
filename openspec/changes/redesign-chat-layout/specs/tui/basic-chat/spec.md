## MODIFIED Requirements

### Requirement: Composer layout is safe deterministic and cursor aware

输入区 SHALL 根据终端宽高软折行，最多显示 8 行正文并在尺寸受限时进一步收缩，光标始终在可见区域。resize MUST 不改变正文、字节光标或历史条目。窄屏 SHALL 优先显示光标和正文，再按可用空间显示提示。尚未取得尺寸时按 80x24 渲染。光标移动与显示 SHALL 使用一致的字素/显示列映射，纯 render 不执行 I/O 或修改业务状态。

LF SHALL 显示为换行，Tab SHALL 按 4 列制表位展示。C0（LF/Tab 除外）、DEL、C1、双向控制字符 SHALL 显示为可见转义，不得执行原始终端控制。相同安全显示规则 SHALL 用于已提交用户消息。展示副本 MUST NOT 回写正文、Provider 请求、Session 或 cache fingerprint。无色模式 SHALL 仍提供可见的插入位置，转义显示和光标标记不得造成正文光标落在字素中间。

普通聊天 SHALL 在同一终端视图下沿提供可辨识的输入区域。空间充足时，上下分隔线围合编辑正文，首个可见输入行有独立提示符，续行与首行正文左对齐。空且可编辑时显示简短占位和插入位置。占位、光标、行号、分隔与提示 MUST NOT 进入草稿、补全、召回或提交。冻结态不得暗示可以提交。输入随草稿向上增高，正文不足一屏时留白位于聊天内容与底部控件之间。

同尺寸、同编辑行数及焦点下，正文增长、消息换行和常驻状态值更新 MUST NOT 推动编辑区上下跳动。发送、换行、帮助和已有回看入口按真实可用性及空间取舍，避免重复提示。保留现有单行状态字段的语义和优先级，不另增常驻状态行。空间不足时先舍弃装饰与提示，优先保留光标、草稿、可操作队首、当前候选与必要动作。阻塞交互继续优先接管焦点。

#### Scenario: Resize a long draft
- **WHEN** 多行或长单行草稿在正常、窄屏和极小尺寸之间切换
- **THEN** 正文和字节光标不变，视口调整使插入位置可见且不出现负尺寸或越界

#### Scenario: Keep the caret in a smaller allocated input area
- **WHEN** 八行以上的草稿末尾有光标，终端尺寸不变，队列、候选和错误通知把可用编辑区压缩到两行，随后这些控件退出
- **THEN** 实际显示的编辑行始终包含插入位置。上下移动先走真实软折行，仅在整份草稿首尾按原规则召回，Home/End 仍按逻辑行。缩放和辅助行收放不改变原始字节、光标或历史导航状态
- **THEN** 候选仍可辨识时选中项与当前动作同时可见。宽度或高度不足时隐藏并停用候选接受键，不能把不可见的旧候选提交或插入

#### Scenario: Render a terminal escape safely before and after submission
- **WHEN** 草稿包含终端控制字符并随后被接收
- **THEN** 输入区与用户 transcript 均显示可见转义，不输出可执行的原始控制字符
- **THEN** 提交正文保留输入规范化后的原值

#### Scenario: Keep UI state out of requests
- **WHEN** 同一正文经过不同尺寸、光标移动或历史浏览后被提交
- **THEN** 双 Provider 的对应请求 canonical bytes 与稳定前缀不受这些 UI 操作影响
- **THEN** 同一已提交历史在 uninterrupted 与 restored 路径生成等价的后续请求、原生 item 顺序与 fingerprint

#### Scenario: Render without color
- **WHEN** 输入区以无色方式显示含中文、emoji 和软折行的草稿
- **THEN** 仍能识别插入位置，显示列计算与光标移动一致

#### Scenario: Recognize an idle input immediately
- **WHEN** 以 80×24 打开无草稿的普通聊天，历史很短或尚无历史
- **THEN** 输入区位于下沿，具有上下边界、单一提示符、可见插入位置、占位和可用的输入引导。输入可发送内容后提示发送
- **THEN** 输入首个字素后占位消失，清空后恢复，空稿 Enter 不会发送占位，空稿速查与候选规则不变

#### Scenario: Keep the editing position stable during output
- **WHEN** 编辑含硬换行和软折行的草稿，后台输出从不足一屏增长到多屏并刷新状态值
- **THEN** 相同布局下编辑区底部与插入位置的屏幕行保持稳定，续行不重复提示符，出现屏外历史时可发现回看方式
- **THEN** 草稿超过可用行数后仅移动编辑视口，返回短草稿后恢复可用聊天高度

#### Scenario: Preserve controls before decorations
- **WHEN** 有队列、长草稿或候选时调整到 28×10、20×5、1×1 再放大
- **THEN** 28×10 的可操作队首、适用的取回操作与激活的选中候选按焦点保留，补全占用按键时只提示真实可用的操作。20×5 不因装饰丢失光标或必要操作，1×1 可编辑时仅保留可见插入位置
- **THEN** 冻结、审批、问卷或 Hook 审查时不显示可提交的假光标，恢复后正文、光标、队列和选择保持正确

#### Scenario: Avoid double wrapping at an explicit newline
- **WHEN** 一行恰好用完可编辑列后输入单个 LF、继续输入中文并在行尾与下一行之间移动
- **THEN** 只产生一次逻辑换行，不插入额外空行。只有用户连续输入的 LF 才保留相应空白行，末列仍可定位插入点

## ADDED Requirements

### Requirement: Interactive caret and visible regions follow the presented frame

具备可靠定位能力的交互终端 SHALL 将真实终端光标停在当前获焦编辑器的插入点，与用户看到的字素位置和输入法预编辑位置一致。显示标记不得挤移后文、拆开字素或额外制造折行。未取得尺寸、无法可靠定位或极小时 SHALL 使用可见且不改变正文的降级表示。冻结或失焦时不得保留背景编辑光标。无色显示仍应提供可见定位，非交互输出不增加终端指令。

正文、编辑器、活动、辅助与覆盖区域 SHALL 使用同一份尺寸与焦点结果。可交互区域仅依据本次挂载已完整写出的有效画面。被合并、被裁去、部分写入或失效的画面 MUST NOT 作为已显示的依据。终端控制信息仅在输出边界消费，不能泄漏内部标记，关闭和取消后恢复程序接管的光标状态。

#### Scenario: Type Chinese in a wrapped draft
- **WHEN** 在支持定位的交互终端，用户在含中文、组合字符、emoji、Tab 的多行草稿中间使用输入法，期间发生后台刷新与缩放
- **THEN** 最终显示的真实光标与可见插入点位于同一行列，输入法预编辑参考该位置，后方内容不随光标移动而整体右移
- **THEN** 弹层获得焦点后原插入点失效，返回时按新尺寸恢复，取消和退出不留下错误的光标位置或可见性

#### Scenario: Separate initial estimates from terminal measurements
- **WHEN** 首次启动尚无终端尺寸、首份实测尺寸恰好与默认值相同，或快速缩小再恢复原尺寸
- **THEN** 估排期间不按默认尺寸定位或声明任何可点击区域。即使宽高数值相同也要重新确认当次画面，旧尺寸或旧会话的写入结果不能重新生效
- **THEN** 空稿、只移动光标且正文不变、最后一列和没有底部状态行时，真实插入点与同一画面的编辑位置一致

#### Scenario: Handle focus changes and control writes between frames
- **WHEN** 编辑期间报告失焦、重新获焦、切换鼠标模式、出现独占层、恢复终端或退出
- **THEN** 失焦和独占时撤下背景插入点。普通模式输出完成后仍有效的编辑位置继续可见。恢复或重排后的第一帧以新基准绘制，不错行、不清除最后一行正文
- **THEN** 控制消息本身不修改草稿、不确认选择、不重置等待提醒。无焦点报告的终端仍能键盘编辑，关闭后不遗留程序接管的终端模式

#### Scenario: Discard superseded or incomplete screens
- **WHEN** 两次重排仅最后一帧实际写出，或输出遇到短写、关闭、尺寸变化或会话换绑
- **THEN** 仅完整且仍有效的画面提供区域与光标坐标，旧几何不能跨挂载生效，失败沿用原输出错误路径
- **THEN** 普通终端内容不含内部关联标记。重复读取界面不改变代次、不写终端、不触发业务动作

### Requirement: Chat guidance reflects the currently available action

普通编辑区 SHALL 按真实焦点与输入状态显示最重要的可用动作。区分普通发送、活动回合排队、取回、候选接受、等待接收与停止清理。只有确实可用时才提示中断或退出。独占交互只展示当前层动作。工作期间 SHALL 依据已有可观察事实提供至多一行紧凑阶段反馈，结束即释放，不用虚构耗时、完成率或工具终态。相同高度下阶段变化不得使输入跳动。

#### Scenario: Present queue and candidate actions without misleading shortcuts
- **WHEN** 空闲时开始输入，随后进入活动回合，出现排队输入、补全候选和待接收状态
- **THEN** 主动作依次匹配发送、排队、可用的队列操作和候选接受。候选占用的按键不再提示为取回或发送，等待接收时不提供第二次提交
- **THEN** 28×10 下队首、必要队列操作、选中候选与光标在预算内，不额外增加教学行或隐藏重要警告

#### Scenario: Report actual progress through interruption
- **WHEN** 发生真实推理、工具执行、审批占用、停止清理并结束
- **THEN** 阶段反馈只显示实际活动及适用操作，不重复已有提示或暴露原始参数。审批时由审批界面接管，停止清理时不再引导发送，结束后保留真实结果并释放临时行

#### Scenario: Show the actual next action on a recalled or special draft
- **WHEN** 草稿是仅空白、未编辑的回退输入、末尾反斜杠、带明确标题的 `/branch` 或 `/fork`，或正处于文件候选刷新和命令补全
- **THEN** 按真实情况提示无发送、确认后发送、续行、保留标题末尾反斜杠、等待或执行及回填。候选隐藏、撤销、过期和重开后不沿用旧动作
- **THEN** 补全只接受原有输入规则允许的目标。Tab 重新打开与接受区分，Shift+Tab 不与可见候选冲突，不因显示提示而执行命令或访问文件

#### Scenario: Paste a long draft without activating controls
- **WHEN** 收到带粘贴标记的多行正文，包含单独问号、命令前缀、Tab、回车、终端控制文字、中文和表情
- **THEN** 按原编辑规则作为一次输入处理，换行规范化，原文不变成占位或摘要。没有触发速查、补全接受、提交、模式切换或队列操作
- **THEN** 超出原输入上限时拒绝整个改动并保留之前的草稿和光标。正常长稿显示所在行范围和被省略方向，仍可逐字编辑，收起后不保留过期行号

#### Scenario: Keep the original decision visible under a reminder
- **WHEN** 等待提醒出现时顶部正在显示提问、错误、审批或问卷，或活动期间只有 Patch、任务与状态内容改变
- **THEN** 提醒只使用已经分配的安全位置，不替换当前决定、正文首行、候选、输入或错误原因。动作、真实光标与区域同步更新
- **THEN** 工作提示不重复推理、停止或审核状态，不改变现有提醒的等待身份、开始时间及只触发一次的规则
