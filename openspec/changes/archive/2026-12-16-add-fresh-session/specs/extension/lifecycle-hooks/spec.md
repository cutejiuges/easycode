## MODIFIED Requirements

### Requirement: SessionEnd runs only on retirement of an adopted instance

SessionEnd SHALL 仅同步运行，matcher 只接受 `exit`、`resume`、`branch`、`clear`、`shutdown` 或 `*`。触发主体是已取得实际对话提交权的激活实例。正常退出归 exit，宿主有序关闭归 shutdown，接受聊天内恢复、分支或新建根会话交接后旧实例退役分别归 resume、branch、clear。`/clear` 和 `/new` 共用 clear，声明匹配和 `/hooks` 展示均按这一拼写。每次退役只选一个原因，多个关闭请求共享同一结果。输入仅含事件、真实 Session/thread、受限 cwd、激活身份、`reason`，不伪造 turn。普通回合结束、用户中断、同线程无操作、预览、创建或发布分支或新根、候选准备和撤销均不触发。

新根交接 SHALL 在接受时确定源实例的唯一退役原因。关闭先取得退役权时禁止再接受切换，原实例按实际退出原因退役。接受先成功时，随后到达的退出、取消或重复关闭不得把 `clear` 改写为 `exit` 或 `shutdown`。原因的确定不提前执行命令，也不豁免原有预审、健康或时限检查。候选仅在源关闭成功且真正取得对话提交权后成为激活实例。

系统 SHALL 先停止接收、完成活动操作和普通后台清理，健康 writer 仍持有 lease 且工作区仍可用时，以独立清理上下文执行已预审的命令。单项默认 1 秒，事件累计运行至多 1500 毫秒，期限取配置和剩余额度的较小值。不得弹窗、阻止退出或撤销已接受交接。确定的脚本失败以安全摘要供交互宿主或退出诊断读取。超时后仍由原 owner 等待实际清理及 writer 最终关闭，再释放 lease。writer 已失去可靠写入能力时不启动，进程崩溃后不补跑。退役检查只在原实例内进行。不得因观察追加、重写或更新时间记录，不改变源日志末尾、目录最近排序或目标分支的切点。

#### Scenario: Discard a candidate then accept a switch

- **WHEN** 用户先放弃已准备的目标，之后真正接受另一个目标
- **THEN** 放弃时双方均零结束命令，接受后仅旧实例按 resume 退役一次，源 lease 释放前新实例不能接收输入

#### Scenario: End a source after publishing a branch

- **WHEN** 分支精确前缀已发布且交接已接受，源实例配置已预审的 branch 检查
- **THEN** 旧实例仅在内存中收口退役检查，源与目标日志不因观察追加，目标不继承该任务。重建目录后，`--continue` 仍选最后有真实提交的兼容线程

#### Scenario: Respect the shutdown budget

- **WHEN** 退出检查达到期限而进程等待尚未结束，宿主再次关闭
- **THEN** 只发起一次取消和升级，清理完成前不释放资源、不启动第二次检查

#### Scenario: End the old instance only on accepted fresh handoff
- **WHEN** 用户先放弃新根候选，再通过 `/new` 完成交接，源实例已预审匹配 clear 的检查
- **THEN** 放弃候选不触发任一方的退役检查。接受后仅源按 clear 退役一次，执行时源租约仍有效，命令不接收标题、旧聊天正文或目标授权。目标不继承决定，其 SessionStart 遵守新根的 startup 时机

#### Scenario: Resolve shutdown on either side of fresh handoff acceptance
- **WHEN** 源存在已经预审的退役检查，宿主在准备就绪后有序关闭，分别让关闭先于接管或让接管成功后尚未开始关闭源时收到退出
- **THEN** 在原健康条件满足时，前者只按 shutdown 退役一次，后者只按 clear 退役一次。尚未取得提交权的目标不执行任何结束检查

#### Scenario: Avoid synthetic start or end events for a saved but abandoned target
- **WHEN** 新根已保存但尚未取得对话提交权即被放弃，之后用户显式恢复这条空线程
- **THEN** 原尝试不对该目标触发启动或结束检查。另行恢复只在首个合格对话按既有 resume 规则处理，不补跑 startup，也不引入 SessionStart 的 clear 事件
