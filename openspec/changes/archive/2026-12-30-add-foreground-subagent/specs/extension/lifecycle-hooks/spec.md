## MODIFIED Requirements

### Requirement: Observation does not acquire control

本规格六类事件 SHALL 只使用当前激活实例预先审查的声明，未授权、无交互、无匹配均不启动进程或索取新信任。命令依据退出状态报告结果，exit 0 通过，其他退出为检查失败。原始流仅用于有界清理，不能解释为模型反馈、审批、重新执行、控制或终端指令。同步与异步都沿用相同限制。用户能按事件、来源、声明、触发原因和安全状态定位一次检查。

本规格六类事件及 PreModelRequest、PostModelRequest SHALL 共用受限命令与清理所有者。同步及异步模式均由当前实例在内存中确认接纳和结束，运行记录只用于实例内有界详情或当次安全退出诊断。禁止写入 Hook 运行记录、业务记录或原生历史，禁止恢复、重放或充当授权和反馈证据。保持原始业务提交、取消和失败分类，资源清理不确定仍须停止新准入并等待终局。

除 SessionEnd 的专属期限外，上述观察每次触发 SHALL 从可派发时起共享 1 秒绝对期限，所有同步和异步声明共用剩余时间，单项取配置与剩余时间的较小值。无可用额度时跳过未启动项。已经接纳的项超时须取消并等待实际清理。不得因分流、排队或逐项执行获得新的一秒。

#### Scenario: Share one observation deadline
- **WHEN** 同一最终失败匹配多个同步和异步观察，其中一项用完剩余期限
- **THEN** 未启动项报告跳过，已运行项进入清理，不延长下一个命令的截止时间，不新增任何观察日志记录

#### Scenario: Keep an untrusted observer passive

- **WHEN** 会话结束或最终失败时用户没有预审相应声明
- **THEN** 不出现命令授权框，不执行脚本，原终态独立收口

## ADDED Requirements

### Requirement: Child observations correspond to actual startup and a single terminal decision

父实例 SHALL 仅在关联子线程已发布且首回合的字面首输入对确认后触发一次 SubagentStart，时机早于第一次子请求。仅有 turn_started 不构成启动。真实启动且 `subagent_finished` 已确认后才可触发一次 SubagentStop。在线正常收尾必须成对触发，不确定或中断恢复不得补发。输入固定为 `hook_event_name`、`session_id`、直接父的 `thread_id` 和 `turn_id`、`cwd`、`subagent_thread_id` 及 `subagent_type`。仅 SubagentStop 必需额外的 `status`，只允许 `success`、`failed`、`timeout`、`cancelled`。不得向观察命令传递任务、答案、工具参数、文件名、请求、凭据或推理。同步与异步合计最多 8 项，共用每事件 1 秒绝对期限。只观察，不重试、改写或唤醒。

#### Scenario: Differentiate actual startup
- **WHEN** 准入被拒、子日志只完成创建、普通分支切换、普通对话或离线重放
- **THEN** 两个事件均不触发。对子执行不得派发普通 SessionStart、Stop、模型请求观察或父工具检查

#### Scenario: Observe a cancelled run
- **WHEN** 子首输入已确认且启动观察已触发，随后取消与成功竞争
- **THEN** 仅在实际胜出的完成凭据确认后，按其状态触发一次停止观察。取消收尾使用独立有界清理期，已禁止新进程时不启动脚本

#### Scenario: Limit observation authority
- **WHEN** 未预审、非交互、平台不支持、合并超额、脚本超时或返回控制内容
- **THEN** 不具资格时零进程，超额整组跳过。观察错误及输出不改变任务结果，不放宽现有清理和关闭规则

#### Scenario: A durable turn start alone is insufficient
- **WHEN** 子日志已写 turn_started，但首输入预检失败、写入前取消或进程退出
- **THEN** 无启停观察。首输入已确认但尚未发出首个请求便取消时，按已启动任务的可证明终态处理。离线恢复一律不补观察
