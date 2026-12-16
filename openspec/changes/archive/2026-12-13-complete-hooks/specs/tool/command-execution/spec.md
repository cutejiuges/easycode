## MODIFIED Requirements

### Requirement: Every command is approved as an immutable candidate

合法 ready call durable 后，系统 SHALL 形成包含 capability、规范化 command、workspace 相对 workdir、冻结 timeout、shell profile identity、environment policy revision、sandbox profile、内存/模型预算、保存策略 identity 与每流/调用/thread/root 保存上限的不可变候选。candidate fingerprint MUST 由这些稳定字段的 canonical bytes 派生，不得包含绝对 workspace、实际环境值、随机 identity、时间或 UI 状态。

每个合法 `process.exec` 候选 SHALL 返回 `ask`。执行必须由用户逐次批准，禁止 Hook 代批、自动允许、session grant、持久 allowlist 或按命令字符串推断只读的例外。同步 PermissionRequest 拒绝或失败时不得弹出放行选项，其余有效建议均不得替代人审。approval request MUST 只允许 `allow_once`、`deny` 和 `abort`，并提供完整命令、相对 workdir、timeout、私有输出保存与配额摘要及安全能力摘要；用户不能原地修改命令。批准只证明用户同意候选意图，MUST NOT 扩大 sandbox、环境、网络或路径能力。

#### Scenario: Ask before running a command
- **WHEN** 交互式调用的命令 ready 已 durable，最终候选合法且同步权限检查未拒绝或失败
- **THEN** Runtime 发布绑定 invocation、candidate fingerprint 和完整命令展示的 approval request
- **THEN** approval decision 与 execution started durable 前不得启动目标命令进程

#### Scenario: Keep command approval human after a hook allows
- **WHEN** PreToolUse 改写命令并建议 allow，受信 PermissionRequest 也返回 allow
- **THEN** 用户仍须审查完整的最终命令与冻结执行范围，拒绝或取消时目标进程零启动

#### Scenario: Reject a stale command approval
- **WHEN** response 的 request、invocation 或 candidate fingerprint 与活动命令不匹配
- **THEN** Runtime 在写 approval fact 或启动进程前拒绝 response，活动候选保持不变

#### Scenario: Do not treat approval as sandbox bypass
- **WHEN** 用户批准命令但当前平台不能满足候选声明的 sandbox profile
- **THEN** 命令以 `sandbox_unavailable` 失败且没有 unsandboxed fallback

#### Scenario: Bind output saving to approval
- **WHEN** 审批后保存策略或任一预算改变
- **THEN** 原 candidate fingerprint 不再匹配，系统 MUST 拒绝用旧批准执行新候选

Exec 独占候选 SHALL 在审批前取得本次实际 allowance，将其纳入模型预算与 fingerprint；审批后不可因其他调用预算重新分配而修改。预算不再允许新准入时 MUST 不创建审批或子进程。

### Requirement: Command activity supports Claude-style host presentation

Runtime SHALL 发布强类型的统一 tool ready/started/progress/terminal 活动投影。仅实际请求人审时才发布独立 approval requested/resolved 投影，Hook 审查与运行状态单独呈现。高频 progress 不得写入 JSONL Session。progress MUST 绑定合法 session/thread/turn/invocation identity，携带规范化命令摘要、相对 workdir、elapsed time、累计行/字节、truncated 状态和有界近期输出，不得携带完整环境、绝对路径、PID、Provider wire 或未截断输出。

TUI SHALL 以 Claude Code 风格显示 Shell、紧凑命令、Waiting/Running、至多三行近期输出和最终 exit/timeout/cancelled/truncated 状态；完整命令、相对工作目录、耗时与精确输出规模可在详情查看；普通视图不得显示 ledger、sandbox 内部类型或 invocation ID。无交互headless SHALL按approval契约拒绝Exec；`--print`继续只在turn durable完成后输出最终assistant文本，JSONL模式不输出命令progress或内部RuntimeEvent。

#### Scenario: Render an active command
- **WHEN** 已批准命令正在输出内容
- **THEN** TUI 主线显示命令摘要、Running 和有界近期输出，详情展示相对 workdir、elapsed time 与精确规模
- **THEN** composer 不允许开始并发 turn但定向取消仍可用

#### Scenario: Keep print output clean
- **WHEN** `--print` turn 拒绝一个命令后得到最终 assistant 回答
- **THEN** stdout 只包含 durable 完成的最终回答，不包含 approval、progress、命令输出或内部事件

#### Scenario: Do not persist progress frames
- **WHEN** 长命令产生多个 progress 更新
- **THEN** Session 保存既有 ready、approval、started、最终 result 和适用的 Hook 事实，不保存 spinner、elapsed tick 或输出 delta

terminal SHALL 携带冻结的各流保存状态和授权 descriptor，不携带磁盘路径；用户可通过宿主只读查询获取详情。headless 外部 JSONL v1 MUST 保持原输出边界。

#### Scenario: Omit a prompt for a blocked command
- **WHEN** 同步 PermissionRequest 在命令批准前拒绝该候选
- **THEN** 宿主显示实际拒绝，不出现命令批准弹窗、孤立的 resolved 或虚假 Running

#### Scenario: Present saving separately
- **WHEN** 命令完成且 stdout 仅保存前段
- **THEN** 主线明确显示部分保存，详情展示保存长度；不把保存失败显示为命令执行失败

progress SHALL 是仅对 Exec 合法的有界变体；ready/started/terminal 以对应 durable 事实为依据。显示名 Shell 不随 Provider facade 改变。完整 transcript 快捷键与已实现工具主线遵守 tui/tool-transcript，不维护旧命令浏览入口。
