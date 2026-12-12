# tui/session-status Specification

## Purpose

让用户在交互式聊天内快速确认当前工作线程、执行设置和窗口预算，并在同一面板核对本线程已保存的模型用量。浏览时保留编辑进度、正在运行的工作及终端输入安全边界。

## Requirements

### Requirement: Two local commands open the same read-only panel

交互 TUI SHALL 在编辑框可提交且没有保留历史首词意图时，识别精确小写首词 `/status` 和 `/usage`，分别打开 Status 与 Usage 页。接受候选时以实际补全后的首词分派。只接受空白后缀，其他参数本地拒绝并保留原稿，英文错误不回显参数。直接提交非精确首词、正文中的命令样式文本和历史草稿按原规则处理。命令及结果 MUST NOT 成为普通聊天输入、输入回顾、附件、会话记录或聊天消息。

完整命令（含 Tab 补全后独立提交）在合法打开时 SHALL 被消费。直接从不同首词选择候选时保存接受前的原稿及字素光标。打开失败或参数无效时保留提交前原稿。两类退出路径均恢复阅读位置，不能自动重开候选。

每次打开 SHALL 请求一次当前线程快照，查询等待、成功、可恢复失败均可关闭。只有同一挂载实例、会话、线程、请求和当前查询代次的已接纳快照才可显示。接纳结果本身不能当作数据。旧面板的延迟结果或错误不得夺回焦点。控制流关闭时作废查询并沿用会话关闭界面。查询失败只显示安全英文原因，旧数据不能作为新结果。面板标注打开时快照，切页、恢复焦点或缩放不重新查询，关闭再打开才获取新观测。

#### Scenario: Inspect an active session
- **WHEN** 模型正在流式生成且编辑框可接收输入，用户提交 `/usage`，切换到 Status 再返回
- **THEN** 直接打开 Usage，仅一次本地查询，两页基于同一份快照，后续流式内容仍由原会话接收

#### Scenario: Keep the chosen tab while waiting
- **WHEN** 用户通过 `/status` 打开面板，在快照到达前切至 Usage，之后收到本次成功结果或错误
- **THEN** 保持在 Usage 页，成功时展示该页数据，失败时只显示本次安全错误。两种状态均可 Esc 关闭，未额外查询

#### Scenario: Ignore older panels and older openings
- **WHEN** `/cache` 或 `/context` 已接纳但数据未展示，用户打开 `/usage`，关闭后立即重开 `/status`，旧结果随后到达
- **THEN** 只有最后打开的 Status 面板可安装匹配的结果，旧查询不会弹出面板、重置标签、覆盖错误或覆盖新稿

#### Scenario: Reject arguments and preserve ordinary text
- **WHEN** 用户提交 `/status @src`、`/usage extra`，或发送正文 `explain /status`
- **THEN** 前两项在本地拒绝，不读取文件或发送内容，第三项按普通对话处理

#### Scenario: Close before the snapshot arrives
- **WHEN** 用户在查询完成前退出并开始编辑，随后旧回执、错误或快照迟到，包括切换离开再返回同一线程的情况
- **THEN** 不重开面板，不修改新草稿、焦点、消息或当前查询

### Requirement: Status separates active settings from the committed window

Status SHALL 展示版本、Provider 和受限模型名、Session ID、用于恢复的完整 Thread ID、已确认标题或带 `/rename` 提示的未命名状态、存在时的直接父线程、普通请求工作模式和活动状态。明确标识活动操作的阶段与捕获 effort、下一次选择及来源，保留省略和显式 none 的差别。压缩期间普通请求模式不得误标为摘要的实际模式。

窗口部分 SHALL 展示已提交普通上下文的估算、完整容量、预留输出、安全余量和预算状态，状态依据扣除两项预留后的输入上限。估算未知、未配置以及观测失败时分别标明，不猜剩余额度或用量。保留 `/context` 与 `/cache` 详细查询提示。

#### Scenario: Read an idle restored branch
- **WHEN** 用户打开已命名分支，当前为 Default，启动 effort 省略，窗口未配置
- **THEN** Status 明示标题、当前与父线程、空闲和省略设置，显示可得估算及窗口未配置，不显示臆测的剩余比例

#### Scenario: Inspect a pending selection
- **WHEN** 已发出的查询取得一份活动 Plan 回合使用 high、后续选择 low 且已请求取消的快照
- **THEN** 面板明确区分捕获值、后续值和取消阶段，不提前显示空闲或声称 low 已发送。关闭面板不提前解除原有取消状态

#### Scenario: Explain a budget with reserves
- **WHEN** 已提交估算为 95,000，窗口容量为 100,000，预留输出 8,000，安全余量 2,000
- **THEN** Status 保留估算和两项预留，显示已超过输入上限。切到 Usage 时不会将 95,000 用作累计 token

### Requirement: Usage reports only local thread evidence

Usage SHALL 明示当前线程范围、分支不含继承历史、普通采样可来自后来失败的回合，以及数据只覆盖已保存的观测。分别展示普通采样、压缩成功、压缩失败且有观测的次数及组内五项 token、缓存读取比例。另列无用量证据的压缩失败次数。推理量 SHALL 标注已含在输出中。区分已知零、未知、不适用、无观测和溢出。只有可计算的比例显示百分比并保留一位小数。不可计算时标明不可用，空组标记无观测。不得展示金额、订阅剩余、虚构限额或跨线程总账。

#### Scenario: Inspect a fresh branch with history
- **WHEN** 新分支保留祖先的非空上下文，尚无本地采样或压缩
- **THEN** Status 仍可显示上下文估算，Usage 提示只统计当前线程且各组无观测，不能将未观测写成已报告的零 token

#### Scenario: Inspect partial observations
- **WHEN** 普通组显示已知 output 和缺失的 reasoning_output，有一次被拒绝的摘要有计量，另一次中断没有计量
- **THEN** 仍可读普通输出和未知推理、失败压缩的独立用量，以及另一次无观测计数，用户不会看到包含未知项的精确总账

#### Scenario: Show a known zero alongside an unknown
- **WHEN** 普通采样缺少缓存写入量，成功压缩报告未缓存输入 400、缓存读取 1,600、缓存写入 0
- **THEN** 普通组标注写入未知且比例不可用，压缩成功组明确展示写入 0 与 80.0%。空组没有虚构比例

### Requirement: Panel navigation preserves terminal ownership and the original draft

打开后页签立即接受导航。Tab、Shift+Tab 或左右键 SHALL 循环切页，上下键和 PageUp/PageDown 滚动，保留各页滚动位置并在 resize 后限制在有效范围。Esc 只关闭，按当前布局恢复应保留的草稿和阅读位置。面板内 Enter、粘贴、续行键和聊天快捷键不得穿透、改写草稿、切换工作模式或操作输入队列。审批、提问与 Hook 审查 MUST 优先显示和消费输入，离开后恢复原页。Plan 审阅邀请不得覆盖面板或被查询消费。

等待、浏览和错误期间，Ctrl+C SHALL 先关闭，再按实时有效目标至多取消一次。自动压缩定位所属回合，手动压缩定位压缩自身。无可取消目标时只关闭。普通回合、自动或手动压缩已经请求取消且正在清理时禁止新开状态查询，原有编辑、队列和取消规则不变。

渲染 MUST 只读已安装数据，使用终端安全文本和实际列宽，按统一高度布局两页。NO_COLOR 仍可识别当前页与状态。窄屏分组纵排，完整标识可通过滚动读取。按宽度收紧页脚，区分 Esc 关闭与 Ctrl+C 停止当前工作，后者只在有实时可取消目标时提示。极小尺寸优先保留能容纳的退出提示。

#### Scenario: Navigate without changing mode or the queue
- **WHEN** 用户在活动回合有排队输入时打开面板，按 Shift+Tab、PageDown、粘贴换行并按 Esc
- **THEN** 切页和滚动有效，模式、队列及运行操作不变，恢复应保留的草稿和阅读位置，不触发新输入

#### Scenario: Route an arriving approval safely
- **WHEN** 面板等待或浏览时有问卷、审批或 Hook 审查到达
- **THEN** 对应界面优先处理后续输入，查询回执不遮挡该界面或改变决定。解除阻塞后回到原页和有效滚动位置，草稿不变且没有第二次查询

#### Scenario: Preserve a plan review while reading
- **WHEN** Plan 回合在浏览期间结束，收到仍有效的审阅邀请
- **THEN** 状态面板不被覆盖，退出后仍可用 `/plan review` 审阅，未自动批准或启动实现

#### Scenario: Stop running work while inspecting it
- **WHEN** 窗口处于状态查询等待或浏览中，活动回合或手动压缩尚未结束，用户按 Ctrl+C
- **THEN** 关闭面板，按聊天此刻已发布的活动身份请求原有取消，不使用面板打开时的历史身份。没有可取消身份时仅关闭，不设置延迟中断，不影响之后启动的工作

#### Scenario: Respect manual cancellation cleanup
- **WHEN** 手动压缩已请求取消且仍在清理，用户通过完整命令或候选 Enter 尝试打开面板
- **THEN** 不新发查询、不重复取消、不转成普通输入，保留原稿和队列。清理后按现有规则恢复可用操作

#### Scenario: Resize safely without color
- **WHEN** 模型名含控制字符或长文本，终端从正常尺寸缩到 28x10、1x1 后恢复且启用 NO_COLOR
- **THEN** 无终端控制注入或布局越界，28x10 可通过滚动和折行读全线程 ID，工作进行中仍可见切页、滚动、关闭与停止提示。极小时仍能按 Esc 退出，恢复后继续停留在原页
