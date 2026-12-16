# extension/post-compact-hooks Specification

## Purpose

在手动和阈值自动压缩成功安装新窗口后，允许用户授权本地同步命令核验实际保存的语义摘要，分别呈现压缩结果与检查结果，并让恢复保留已提交窗口及有序执行事实。

## Requirements

### Requirement: PostCompact observes an installed checkpoint

PostCompact SHALL 使用与本次 PreCompact 一致的冻结操作快照，按实际 `manual` 或 `auto` trigger、声明的单一字面 matcher 选取命令。先排除本实例已停用项，再按用户、项目、已接纳的原生插件 ID 的 ASCII 顺序及来源内数组顺序匹配一次。每项 matcher MUST 为 `manual`、`auto` 或 `*`，feedback 仅支持省略或 `none`。合法无匹配 SHALL 维持现有压缩和续写路径。同步及异步合法匹配合计超过八项时 MUST 先于模式判断跳过后置检查，记录安全原因 `hook_match_limit`，禁止截取部分执行；来源无效继续服从共享来源和 PreCompact 规则。只有同步项进入成功记录的后置计划。若只有完整同步计划造成成功记录超过编码限额而跳过分支可编码，SHALL 以 `hook_plan_limit` 保留同一成功 checkpoint，零命令和信任请求。

系统 MUST 等到完整成功记录已 Sync、新有效窗口已 finalize 且宿主已安装其摘要历史和快照后，才可针对真实 checkpoint 审查或派发 PostCompact。此前的 PreCompact 拒绝、摘要失败、预算拒绝、取消或未确认 Sync 均不得触发命令或审查。只选择最终安装的成功 checkpoint，传输回退及未安装的候选不得生出额外计划。PostCompact 不能改写成功 checkpoint、已安装摘要、usage、任务或权限，也不能触发额外模型调用、上下文注入或压缩重试。

#### Scenario: Match the trigger after successful installation

- **WHEN** 手动压缩成功保存并安装，用户同步声明为 `manual`，项目依次声明同步 `auto` 和 `*`
- **THEN** 只审查用户 `manual` 和项目 `*`，全部获信任后按稳定顺序执行各一次

#### Scenario: Do not run for a rejected candidate

- **WHEN** PreCompact 停止本次压缩、候选未通过检查或 checkpoint Sync 未能确认
- **THEN** PostCompact 审查与执行次数均为零

#### Scenario: Count foreground and background matches together

- **WHEN** 本次触发匹配七个同步项和两个异步项，来自已发布的用户、项目及插件来源
- **THEN** 按 `hook_match_limit` 跳过整个事件，不审查或启动任意前缀，已安装的 checkpoint 仍然成功

### Requirement: PostCompact discloses the exact summary only to trusted commands

每项声明 SHALL 沿用独立且默认拒绝的会话内授权，精确绑定当前激活实例、具体来源及 revision、声明、执行模式、披露策略和受限运行环境。空闲预审及同步真实触发审查 MUST 显示完整命令和来源、触发作用域、timeout、只读禁网限制、对当前摘要的读取权限。真实触发的同步响应 MUST 校验实际 session/thread、CompactionID、scope、事件、声明快照、plan digest 和 request ID。同步路径的平台和实际输入编码预检先于触发审查，所有同步匹配项信任完成前同步命令启动次数为零。已保存的 PreCompact 或其他信任不能授权 PostCompact。非交互的合法限额内同步匹配 SHALL 在本次平台前检、输入准备、审查、命令启动之前跳过，安全原因为 `hook_trust_required`。

stdin SHALL 是最多 512 KiB 的规范 UTF-8 JSON，包含 `hook_event_name: PostCompact`、`session_id`、`thread_id`、`compaction_id`、规范工作区 `cwd`、`trigger` 和 `compact_summary`。手动作用域 MUST 不含 turn/sample 字段；自动作用域 MUST 携带真实 `turn_id` 和 `sample_index`。每项收到同一次已安装语义摘要，即作为可见 generation 投影的原字节。转义后超限 SHALL 以 `hook_input_limit` 跳过，禁止截断或启动。除该摘要外，MUST NOT 附带原生摘要包装或其任务状态、旧会话正文、transcript 路径、Provider 原生或推理数据、待提交输入、未交付 Stop 反馈或凭据。

#### Scenario: Prevent a previously trusted pre hook from reading the summary

- **WHEN** 相同命令同时用于同步 PreCompact 和同步 PostCompact，且仅前者已获信任
- **THEN** 独立审查 PostCompact，拒绝即跳过整个同步后置计划，压缩已保存，无摘要披露

#### Scenario: Use the installed bytes or skip the entire disclosure

- **WHEN** 自动压缩摘要含 Unicode、换行和 JSON 需转义字符
- **THEN** 合法编码的 `compact_summary` 逐字等于已安装摘要，只有实际压缩的身份；若编码超限，零脚本且检查点保留

### Requirement: PostCompact reports observation results independently

检查 SHALL 复用只读禁网和最小环境执行器。同步计划按匹配顺序串行运行。每项执行期限取声明超时与剩余执行预算的较小值，同步计划累计执行预算为 30 秒。异步项的期限和接纳依 `extension/async-hooks` 独立计算。额度到期后仍须等待最终清理，信任与写入等待独立。stdout 与 stderr 的捕获限额各 16 KiB。结果 MUST 按清理不确定、取消、实际超时、输出超限/I/O、退出状态的顺序分类。正常 exit 0 表示通过，其他非零（包括 2）表示 `hook_exit_failed`。限额内输出不解释为控制、异步请求或附加上下文；原始内容和自由文本原因不得进入历史、模型、日志、UI、错误或 artifact。命令清理确认的失败发生后，只要取消、执行额度与写入状态允许，继续同步计划的下一声明。

普通拒绝、已确认清理的错误和跳过只改变检查状态。用户取消 SHALL 停止未准入后缀并等待已接收进程及输入输出清理，保留已安装窗口。已观察且保存的运行结果不因后到取消被改写。后置事实未能写入或清理不确定 SHALL 停止后续接纳，保持已知成功的 checkpoint。取消先于 started 写入接纳且尾部可以正常关闭时，按普通取消处理。当前窗口和宿主投影已成功安装时，公开压缩终态仍是一次成功；自动续写按既有取消、预算准备与 Session 健康状态决定。

#### Scenario: Keep command output local and inert

- **WHEN** 正常退出的命令返回含控制字段和测试哨兵的输出，另一命令返回 exit 2
- **THEN** 第一项按 exit 0 通过，第二项记录退出失败；压缩仍成功，输出不进模型、日志或 Session，续写使用同一已提交窗口

#### Scenario: Wait for confirmation when cancelling an active process

- **WHEN** 已安装窗口，用户在第一个同步 PostCompact 进程中 Ctrl+C
- **THEN** 不准入后缀，保留 worker、writer 和 lease 至有确定清理结果；成功检查点与实际取消分别显示，自动路径不开始下一次普通请求

### Requirement: Background PostCompact preserves the installed summary and its immediate successors

异步 PostCompact SHALL 只使用本实例已预审的有效声明，未受信、已拒绝、无交互或不能满足运行条件时不在触发现场审查或启动相应命令。仅异步匹配不得创建同步 PostCompact 计划、运行或关闭记录。已安装时按真实 checkpoint 序号、修订、作用域和该次可见摘要冻结事件。即使之后窗口增加了 SessionStart 上下文，也只能向合法命令提供原摘要，不能重新提取较新的历史。

后台派发 MUST 位于本次成功 checkpoint 及适用的同步 PostCompact、SessionStart(compact) 连续计划全部收口后的首个安全点。不存在对应同步计划时不伪造占位记录。不得将异步准入和完成插入强相邻的前驱和后继之间。摘要 PostModelRequest 只在实例内观察，不向 journal 写入任何记录。若在此之前已接纳取消、清理不确定或 writer 不可靠，不再派发。离线恢复不补跑。只在独立的 `hook_run_started` 成功 Sync 后才能启动，按实际运行身份独立收口。原操作不等待后台检查完成，不因后台结果改变窗口、摘要、采样、反馈或计量。

#### Scenario: Defer the observer across a synchronous activation

- **WHEN** 已安装手动 checkpoint，仅异步 PostCompact 匹配，同一 checkpoint 须应用同步 SessionStart 上下文
- **THEN** SessionStart 计划紧邻成功记录。后台检查在该计划关闭后的首个安全点才可准入，接收原始已安装摘要，不包含新增的激活上下文。退出或输出不影响已经提交的窗口

#### Scenario: Respect the last cancellation before background admission

- **WHEN** 同步 PostCompact 关闭后紧接着的 SessionStart 正在收口，此时接受取消或发生不可确认的写入
- **THEN** 不启动待派发的后台 PostCompact，不补造独立尝试或恢复重放，已安装 checkpoint 的成功事实不被撤销
